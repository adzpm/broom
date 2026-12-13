package core

import (
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A file name may hold any byte but a slash and a zero: a line feed,
// a carriage return, an escape sequence that moves the cursor or
// erases a line, a mark that turns the direction of the text after
// it. Printed as it is, such a name can make a terminal say something
// else than what a command is about to do. Visible and TextWriter are
// what the command line prints names through; JSON output goes
// around both and stays exact.

// Visible returns a name, a path or any other text taken from the
// disk as it can stand in a line of plain output. Text that is all
// printable comes back as it is. Anything else comes back as a
// double-quoted Go string with the characters that do not draw
// written as escapes ("a\nb", "\x1b[2J"), so that it stays one line,
// cannot be taken for output of the program, and still tells one
// name from another: with the quotes a backslash in a name cannot be
// mistaken for an escape.
func Visible(s string) string {
	if plainText(s) {
		return s
	}

	return strconv.Quote(s)
}

// plainText reports whether every character of s draws in its own
// cell and does nothing else.
func plainText(s string) bool {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size <= 1) || !drawn(r) {
			return false
		}

		i += size
	}

	return true
}

// drawn reports whether a character is printed as it is: letters,
// marks, digits, punctuation, symbols, and the spaces that only leave
// a gap (macOS itself puts a narrow no-break space into the names of
// screenshots). Control characters, characters that only format
// (direction marks and overrides, joiners, characters without width),
// line and paragraph separators, and characters nobody has assigned
// are not.
func drawn(r rune) bool {
	return unicode.IsPrint(r) || unicode.Is(unicode.Zs, r)
}

// TextWriter returns a writer for human-readable output that lets no
// character through that could change what a terminal shows beyond
// its own cell: each is written as an escape (\x1b, \r, \u202e). Line
// feeds and tabs pass, since the program's own output is made of
// them; that is why a name is printed through Visible, which escapes
// those too. The writer is the net under it: whatever reaches the
// terminal by a way nobody thought of (the text of an error, a name
// from a property list) cannot move the cursor or recolour the
// screen.
//
// Never wrap what JSON is written to.
func TextWriter(w io.Writer) io.Writer {
	if _, already := w.(*textWriter); already {
		return w
	}

	return &textWriter{out: w}
}

type textWriter struct {
	out io.Writer
	// held are the first bytes of a character whose rest has not been
	// written yet.
	held []byte
}

func (t *textWriter) Write(p []byte) (int, error) {
	data := p
	if len(t.held) > 0 {
		data = slices.Concat(t.held, p)
		t.held = nil
	}

	var b strings.Builder

	b.Grow(len(data))

	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)

		switch {
		case r == utf8.RuneError && size <= 1 && !utf8.FullRune(data):
			// The beginning of a character: the rest comes with the
			// next write.
			t.held = append(t.held, data...)
			data = nil

			continue
		case r == utf8.RuneError && size <= 1:
			b.WriteString(`\x`)
			b.WriteString(hexByte(data[0]))
		case r == '\n' || r == '\t' || drawn(r):
			b.Write(data[:size])
		default:
			b.WriteString(escaped(r))
		}

		data = data[size:]
	}

	_, err := io.WriteString(t.out, b.String())
	if err != nil {
		return 0, err
	}

	return len(p), nil
}

// escaped writes a character that does not draw the way a quoted Go
// string does, without the quotes.
func escaped(r rune) string {
	quoted := strconv.QuoteRune(r)

	return quoted[1 : len(quoted)-1]
}

func hexByte(c byte) string {
	const digits = "0123456789abcdef"

	return string([]byte{digits[c>>4], digits[c&0xf]})
}

// OneLine returns a sentence that may hold names from the disk (the
// reason of a refusal, the title of a rule written from an
// application's name) as one line of plain text: every character that
// does not draw is written as an escape, line feeds and tabs
// included. Unlike Visible it adds no quotes: the text is the
// program's own, with a name somewhere in it.
func OneLine(s string) string {
	if plainText(s) {
		return s
	}

	var b strings.Builder

	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])

		switch {
		case r == utf8.RuneError && size <= 1:
			b.WriteString(`\x`)
			b.WriteString(hexByte(s[i]))
		case drawn(r):
			b.WriteString(s[i : i+size])
		default:
			b.WriteString(escaped(r))
		}

		i += max(size, 1)
	}

	return b.String()
}
