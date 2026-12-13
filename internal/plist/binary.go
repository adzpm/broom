package plist

import (
	"encoding/binary"
	"fmt"
	"math"
	"time"
	"unicode/utf16"
)

const (
	// binaryMagic starts every binary property list; a version
	// follows it.
	binaryMagic = "bplist0"
	headerSize  = 8
	trailerSize = 32
	// maxIntSize is the widest offset or object reference.
	maxIntSize = 8
	// byteBits is the width of a byte, for assembling integers.
	byteBits = 8
	// nibble is the width of each half of the marker byte of an
	// object: its type above, a size or a count below.
	nibble     = 4
	lowNibble  = 0x0F
	float32Len = 4
	float64Len = 8
)

// Object types of a binary property list: the high half of the first
// byte of an object.
const (
	typeSimple  = 0x0
	typeInt     = 0x1
	typeReal    = 0x2
	typeDate    = 0x3
	typeData    = 0x4
	typeASCII   = 0x5
	typeUTF16   = 0x6
	typeUTF8    = 0x7
	typeUID     = 0x8
	typeArray   = 0xA
	typeSet     = 0xC
	typeDict    = 0xD
	lengthAhead = 0xF // the length follows as an integer object
)

// appleEpoch is the moment dates of a property list count from.
var appleEpoch = time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)

// binaryDecoder walks the object table of a binary property list.
// Every length is checked against the bytes that are left before
// anything is sliced or allocated, by division, never by a sum that
// could wrap around.
type binaryDecoder struct {
	data []byte // the objects: everything before the offset table
	// table is the offset table, count entries of offsetSize bytes. It
	// is read where it lies: no list of offsets is built for a count
	// the trailer claims.
	table      []byte
	count      uint64
	offsetSize uint64
	refSize    uint64
	budget     *budget
	// scalars keeps decoded strings and data by object number: an
	// object referred to many times is copied once.
	scalars map[uint64]any
	// open marks the containers being decoded right now: a container
	// that holds itself has no end.
	open map[uint64]bool
}

func malformed(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrMalformed, fmt.Sprintf(format, args...))
}

func decodeBinary(data []byte, b *budget) (any, error) {
	if len(data) < headerSize+trailerSize {
		return nil, malformed("too short for a binary property list")
	}

	trailer := data[len(data)-trailerSize:]
	body := data[:len(data)-trailerSize]

	offsetSize, refSize := int(trailer[6]), int(trailer[7])
	count := binary.BigEndian.Uint64(trailer[8:])
	top := binary.BigEndian.Uint64(trailer[16:])
	table := binary.BigEndian.Uint64(trailer[24:])

	switch {
	case offsetSize < 1 || offsetSize > maxIntSize || refSize < 1 || refSize > maxIntSize:
		return nil, malformed("offsets or references of an impossible width")
	case table < headerSize || table > uint64(len(body)):
		return nil, malformed("the offset table lies outside the file")
	case count > (uint64(len(body))-table)/uint64(offsetSize):
		return nil, malformed("more objects than the offset table holds")
	case top >= count:
		return nil, malformed("the top object does not exist")
	}

	d := &binaryDecoder{
		data:       body[:table],
		table:      body[table:],
		count:      count,
		offsetSize: uint64(offsetSize),
		refSize:    uint64(refSize),
		budget:     b,
		scalars:    make(map[uint64]any),
		open:       make(map[uint64]bool),
	}

	return d.object(top, 1)
}

// bigEndian reads an unsigned integer of one to eight bytes.
func bigEndian(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<byteBits | uint64(c)
	}

	return v
}

// object decodes the object with the given number.
func (d *binaryDecoder) object(index uint64, depth int) (any, error) {
	err := d.budget.spend(depth)
	if err != nil {
		return nil, err
	}

	if index >= d.count {
		return nil, malformed("a reference to an object that does not exist")
	}

	// count was checked against the length of the table: this entry
	// lies inside it.
	entry := index * d.offsetSize

	at := bigEndian(d.table[entry : entry+d.offsetSize])
	if at < headerSize || at >= uint64(len(d.data)) {
		return nil, malformed("an object outside the file")
	}

	rest := d.data[at:]
	kind, info := rest[0]>>nibble, int(rest[0]&lowNibble)
	rest = rest[1:]

	switch kind {
	case typeSimple, typeInt, typeReal, typeDate, typeUID:
		return fixed(kind, info, rest)
	case typeData, typeASCII, typeUTF16, typeUTF8:
		return d.scalar(index, kind, info, rest)
	case typeArray, typeSet, typeDict:
		return d.container(index, kind, info, rest, depth)
	default:
		return nil, malformed("an object of an unknown type")
	}
}

// fixed decodes the objects whose size the marker byte gives.
func fixed(kind byte, info int, rest []byte) (any, error) {
	switch kind {
	case typeSimple:
		return simple(info)
	case typeInt:
		n, err := integer(info, rest)
		if err != nil {
			return nil, err
		}

		return n, nil
	case typeReal:
		f, err := float(info, rest)
		if err != nil {
			return nil, err
		}

		return f, nil
	case typeDate:
		return date(info, rest)
	case typeUID:
		size := info + 1
		if size > maxIntSize || size > len(rest) {
			return nil, malformed("a reference of an impossible width")
		}

		return UID(bigEndian(rest[:size])), nil
	}

	return nil, malformed("an object of an unknown type")
}

// simple decodes null, false and true.
func simple(info int) (any, error) {
	const (
		null   = 0x0
		no     = 0x8
		yes    = 0x9
		filler = 0xF
	)

	switch info {
	case null, filler:
		return nil, nil //nolint:nilnil // a null object is a value
	case no:
		return false, nil
	case yes:
		return true, nil
	default:
		return nil, malformed("an object of an unknown type")
	}
}

// date decodes a moment: seconds, with a fraction, since 2001.
func date(info int, rest []byte) (any, error) {
	// Three thousand years either way: farther than any file means.
	const farthest = 1e11

	seconds, err := float(info, rest)
	if err != nil {
		return nil, err
	}

	if math.IsNaN(seconds) || math.Abs(seconds) > farthest {
		return nil, malformed("a date out of range")
	}

	// By whole seconds and the rest: a duration cannot span the two
	// thousand years to the "distant future" some files hold.
	whole, part := math.Modf(seconds)

	return time.Unix(appleEpoch.Unix()+int64(whole), int64(part*float64(time.Second))).UTC(), nil
}

// integer decodes an integer of 2^info bytes. Eight bytes are signed;
// of sixteen, the low eight count.
func integer(info int, rest []byte) (int64, error) {
	const widest = 4 // 2^4 = 16 bytes

	if info > widest {
		return 0, malformed("an integer of an impossible width")
	}

	size := 1 << info
	if size > len(rest) {
		return 0, malformed("an integer cut short")
	}

	raw := rest[:size]
	if size > maxIntSize {
		raw = raw[size-maxIntSize:]
	}

	return int64(bigEndian(raw)), nil //nolint:gosec // eight bytes are a signed integer by definition
}

func float(info int, rest []byte) (float64, error) {
	const (
		single = 2 // 2^2 = 4 bytes
		double = 3 // 2^3 = 8 bytes
	)

	switch {
	case info == single && len(rest) >= float32Len:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(rest))), nil
	case info == double && len(rest) >= float64Len:
		return math.Float64frombits(binary.BigEndian.Uint64(rest)), nil
	default:
		return 0, malformed("a number of an impossible width")
	}
}

// length reads the count of an object: the low half of the marker,
// or, when that is 0xF, an integer object that follows. It returns
// what is left after the count.
func length(info int, rest []byte) (uint64, []byte, error) {
	if info != lengthAhead {
		return uint64(info), rest, nil //nolint:gosec // 0..14
	}

	if len(rest) == 0 || rest[0]>>nibble != typeInt {
		return 0, nil, malformed("a length that is not an integer")
	}

	size := 1 << (rest[0] & lowNibble)
	rest = rest[1:]

	if size > maxIntSize || size > len(rest) {
		return 0, nil, malformed("a length of an impossible width")
	}

	return bigEndian(rest[:size]), rest[size:], nil
}

// scalar decodes data and strings, once per object.
func (d *binaryDecoder) scalar(index uint64, kind byte, info int, rest []byte) (any, error) {
	if v, ok := d.scalars[index]; ok {
		return v, nil
	}

	n, rest, err := length(info, rest)
	if err != nil {
		return nil, err
	}

	unit := uint64(1)
	if kind == typeUTF16 {
		unit = 2
	}

	// By division: n*unit could wrap around, n > len/unit cannot.
	if n > uint64(len(rest))/unit {
		return nil, malformed("a string or data longer than the file")
	}

	raw := rest[:n*unit]

	var v any

	switch kind {
	case typeData:
		v = append(make([]byte, 0, len(raw)), raw...)
	case typeUTF16:
		units := make([]uint16, n)
		for i := range units {
			units[i] = binary.BigEndian.Uint16(raw[2*i:])
		}

		v = string(utf16.Decode(units))
	default:
		v = string(raw)
	}

	d.scalars[index] = v

	return v, nil
}

// container decodes an array, a set or a dictionary.
func (d *binaryDecoder) container(index uint64, kind byte, info int, rest []byte, depth int) (any, error) {
	if d.open[index] {
		return nil, malformed("a container that holds itself")
	}

	d.open[index] = true
	defer delete(d.open, index)

	n, rest, err := length(info, rest)
	if err != nil {
		return nil, err
	}

	refs := uint64(1)
	if kind == typeDict {
		refs = 2 // keys, then values
	}

	// By division, as everywhere: n times the width could wrap around.
	if n > uint64(len(rest))/(refs*d.refSize) {
		return nil, malformed("a container with more entries than the file holds")
	}

	// Every entry is at least one value. A container that claims more
	// than the budget has left is refused here, before any room is
	// made for its entries: otherwise each level of nesting could
	// reserve as much as the whole file claims, and give up only then.
	if !d.budget.affords(n * refs) {
		return nil, ErrLimit
	}

	if kind == typeDict {
		return d.dict(n, rest, depth)
	}

	list := make([]any, 0, n)

	for i := range n {
		v, err := d.object(d.ref(rest, i), depth+1)
		if err != nil {
			return nil, err
		}

		list = append(list, v)
	}

	return list, nil
}

// ref reads the i-th object reference of a container.
func (d *binaryDecoder) ref(rest []byte, i uint64) uint64 {
	at := i * d.refSize

	return bigEndian(rest[at : at+d.refSize])
}

// dict decodes the n keys and n values of a dictionary.
func (d *binaryDecoder) dict(n uint64, rest []byte, depth int) (any, error) {
	dict := make(map[string]any, n)

	for i := range n {
		k, err := d.object(d.ref(rest, i), depth+1)
		if err != nil {
			return nil, err
		}

		key, ok := k.(string)
		if !ok {
			return nil, malformed("a dictionary key that is not a string")
		}

		v, err := d.object(d.ref(rest, n+i), depth+1)
		if err != nil {
			return nil, err
		}

		// A key that stands twice: Apple's reader of this form keeps
		// the first value. In the top-level dictionary it is noted.
		if first, twice := dict[key]; twice {
			if depth == 1 {
				d.budget.again(key, first, v)
			}

			continue
		}

		dict[key] = v
	}

	return dict, nil
}
