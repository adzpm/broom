package plist

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

// uidKey is how the XML form writes a reference of a keyed archive:
// a dictionary with this one key and an integer.
const uidKey = "CF$UID"

// xmlDecoder reads the XML form token by token. The tokenizer of
// encoding/xml does not recurse and does not expand entities a
// document defines, so the only depth is the one counted here.
type xmlDecoder struct {
	tokens *xml.Decoder
	budget *budget
}

func decodeXML(data []byte, b *budget) (any, error) {
	// The data is bounded by the caller; the tokenizer neither recurses
	// nor expands entities, and what is built from its tokens is
	// bounded here by depth and by count.
	body, err := prolog(data)
	if err != nil {
		return nil, err
	}

	tokens := xml.NewDecoder(bytes.NewReader(body)) //nolint:gosec // G709: see above
	d := &xmlDecoder{tokens: tokens, budget: b}

	root, err := d.start()
	if err != nil {
		return nil, err
	}

	if root.Name.Local != "plist" {
		return nil, malformed("the document is not a plist")
	}

	first, err := d.start()
	if err != nil {
		return nil, err
	}

	return d.value(first, 1)
}

// prolog reads what stands before the content of a property list (the
// XML declaration, the document type, the opening tag of the plist)
// and returns the document from a bare <plist> on.
//
// These are the only places a property list has attributes, and
// Apple writes them without quotes in files it ships
// (<?xml version=1.0 encoding=UTF-8?>, <plist version=1.0>), which a
// strict XML reader refuses. Nothing in them changes what a property
// list says, so they are stepped over here, and everything after them
// is read strictly. Two things they can say are honoured by refusing:
// an encoding other than UTF-8, and a document type that defines
// entities.
func prolog(data []byte) ([]byte, error) {
	rest := bytes.TrimLeft(data, xmlSpace)

	if bytes.HasPrefix(rest, []byte("<?xml")) {
		end := bytes.Index(rest, []byte("?>"))
		if end < 0 {
			return nil, malformed("an XML declaration without an end")
		}

		if !utf8Declared(rest[:end]) {
			return nil, malformed("an encoding other than UTF-8")
		}

		rest = rest[end+len("?>"):]
	}

	for {
		rest = bytes.TrimLeft(rest, xmlSpace)

		var open, end string

		switch {
		case bytes.HasPrefix(rest, []byte("<!--")):
			open, end = "<!--", "-->"
		case bytes.HasPrefix(rest, []byte("<!DOCTYPE")):
			open, end = "<!DOCTYPE", ">"
		default:
			return plistTag(rest)
		}

		stop := bytes.Index(rest[len(open):], []byte(end))
		if stop < 0 {
			return nil, malformed("a comment or a document type without an end")
		}

		inside := rest[len(open) : len(open)+stop]

		// A document type with a part of its own could define entities.
		if open == "<!DOCTYPE" && bytes.ContainsAny(inside, "[<") {
			return nil, malformed("a document type that defines things of its own")
		}

		rest = rest[len(open)+stop+len(end):]
	}
}

// xmlSpace is the white space of XML.
const xmlSpace = " \t\r\n"

// plistTag replaces the opening tag of the plist element, whatever
// attributes it has and however they are written, by a bare one.
func plistTag(rest []byte) ([]byte, error) {
	const tag = "<plist"

	if !bytes.HasPrefix(rest, []byte(tag)) {
		return rest, nil // not a plist: the reader says so
	}

	after := rest[len(tag):]
	if len(after) == 0 || !strings.ContainsRune(xmlSpace+">/", rune(after[0])) {
		return rest, nil // an element whose name only starts like it
	}

	end := bytes.IndexByte(after, '>')
	if end < 0 || bytes.ContainsRune(after[:end], '<') {
		return nil, malformed("a plist element without an end")
	}

	if end > 0 && after[end-1] == '/' {
		return nil, malformed("an empty plist")
	}

	return append([]byte(tag+">"), after[end+1:]...), nil
}

// utf8Declared reports whether an XML declaration names no encoding,
// or one this reader reads: UTF-8, or ASCII, which is part of it.
func utf8Declared(declaration []byte) bool {
	const key = "encoding="

	_, value, found := bytes.Cut(declaration, []byte(key))
	if !found {
		return true
	}

	if cut := bytes.IndexAny(value, xmlSpace); cut >= 0 {
		value = value[:cut]
	}

	switch strings.ToLower(strings.Trim(string(value), `"'`)) {
	case "utf-8", "utf8", "us-ascii", "ascii":
		return true
	default:
		return false
	}
}

// start returns the next element that opens, skipping text, comments
// and the document type between elements.
func (d *xmlDecoder) start() (xml.StartElement, error) {
	for {
		tok, err := d.token()
		if err != nil {
			return xml.StartElement{}, err
		}

		switch t := tok.(type) {
		case xml.StartElement:
			return t, nil
		case xml.EndElement:
			return xml.StartElement{}, malformed("an element closes where a value should be")
		}
	}
}

func (d *xmlDecoder) token() (xml.Token, error) {
	tok, err := d.tokens.Token()
	if errors.Is(err, io.EOF) {
		return nil, malformed("the document ends early")
	}

	if err != nil {
		return nil, malformed("%v", err)
	}

	return tok, nil
}

// value decodes the element that just opened.
func (d *xmlDecoder) value(el xml.StartElement, depth int) (any, error) {
	err := d.budget.spend(depth)
	if err != nil {
		return nil, err
	}

	switch el.Name.Local {
	case "dict":
		return d.dict(depth)
	case "array":
		return d.array(depth)
	case "true", "false":
		_, err := d.text()

		return el.Name.Local == "true", err
	}

	text, err := d.text()
	if err != nil {
		return nil, err
	}

	switch el.Name.Local {
	case "string":
		return text, nil
	case "integer":
		return number(text)
	case "real":
		f, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err != nil {
			return nil, malformed("a real that is not a number")
		}

		return f, nil
	case "date":
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(text))
		if err != nil {
			return nil, malformed("a date that is not a date")
		}

		return t, nil
	case "data":
		raw, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(text), ""))
		if err != nil {
			return nil, malformed("data that is not base64")
		}

		return raw, nil
	default:
		return nil, malformed("an element that is not part of a property list")
	}
}

// number reads an integer the way Apple's reader does: white space
// may come before it and nothing after; a sign; then decimal digits,
// where leading zeros mean nothing (010 is ten, not eight), or 0x
// and hexadecimal digits. Anything else is not an integer: no
// underscores, no other bases, no exponent.
func number(text string) (any, error) {
	const (
		decimal     = 10
		hexadecimal = 16
		bits        = 64
	)

	digits := strings.TrimLeft(text, xmlSpace)

	negative := strings.HasPrefix(digits, "-")
	if negative || strings.HasPrefix(digits, "+") {
		digits = digits[1:]
	}

	base := decimal
	if strings.HasPrefix(digits, "0x") || strings.HasPrefix(digits, "0X") {
		base, digits = hexadecimal, digits[2:]
	}

	// ParseUint with a base takes digits only: no sign, no underscore,
	// no prefix. Too large a number is an error, as it is for Apple.
	n, err := strconv.ParseUint(digits, base, bits)
	if err != nil {
		return nil, malformed("an integer that is not a number")
	}

	switch {
	case negative && n > math.MaxInt64+1:
		return nil, malformed("an integer too far below zero")
	case negative:
		return -int64(n-1) - 1, nil
	case n > math.MaxInt64:
		return n, nil // past the largest signed integer: kept as it is
	default:
		return int64(n), nil
	}
}

// text reads the text of the element that just opened, up to where
// it closes. An element inside is not text.
func (d *xmlDecoder) text() (string, error) {
	var b strings.Builder

	for {
		tok, err := d.token()
		if err != nil {
			return "", err
		}

		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.EndElement:
			return b.String(), nil
		case xml.StartElement:
			return "", malformed("an element inside a simple value")
		}
	}
}

func (d *xmlDecoder) array(depth int) (any, error) {
	list := []any{}

	for {
		tok, err := d.token()
		if err != nil {
			return nil, err
		}

		switch t := tok.(type) {
		case xml.EndElement:
			return list, nil
		case xml.StartElement:
			v, err := d.value(t, depth+1)
			if err != nil {
				return nil, err
			}

			list = append(list, v)
		}
	}
}

func (d *xmlDecoder) dict(depth int) (any, error) {
	dict := make(map[string]any)

	for {
		tok, err := d.token()
		if err != nil {
			return nil, err
		}

		switch t := tok.(type) {
		case xml.EndElement:
			return reference(dict), nil
		case xml.StartElement:
			if t.Name.Local != "key" {
				return nil, malformed("a dictionary entry without a key")
			}

			key, err := d.text()
			if err != nil {
				return nil, err
			}

			el, err := d.start()
			if err != nil {
				return nil, err
			}

			v, err := d.value(el, depth+1)
			if err != nil {
				return nil, err
			}

			// A key that stands twice: Apple's reader of this form
			// keeps the last value. In the top-level dictionary it is
			// noted.
			if before, twice := dict[key]; twice && depth == 1 {
				d.budget.again(key, before, v)
			}

			dict[key] = v
		}
	}
}

// reference turns the dictionary the XML form writes for a reference
// of a keyed archive into the reference.
func reference(dict map[string]any) any {
	if len(dict) != 1 {
		return dict
	}

	switch n := dict[uidKey].(type) {
	case int64:
		if n >= 0 {
			return UID(n)
		}
	case uint64:
		return UID(n)
	}

	return dict
}
