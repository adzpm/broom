package plist

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// jobLimits are the limits the startup module reads a launchd job with.
var jobLimits = Limits{Size: 1 << 20, Depth: 32, Nodes: 10_000}

// wideBinary assembles a binary property list: the objects, then pad
// bytes of nothing, then an offset table of four-byte offsets.
// References are refSize bytes wide.
func wideBinary(refSize, pad int, objects ...[]byte) []byte {
	var b bytes.Buffer

	b.WriteString("bplist00")

	offsets := make([]uint32, 0, len(objects))

	for _, o := range objects {
		offsets = append(offsets, uint32(b.Len()))
		b.Write(o)
	}

	b.Write(make([]byte, pad))

	table := uint64(b.Len())

	for _, off := range offsets {
		var o [4]byte

		binary.BigEndian.PutUint32(o[:], off)
		b.Write(o[:])
	}

	trailer := make([]byte, trailerSize)
	trailer[6], trailer[7] = 4, byte(refSize)
	binary.BigEndian.PutUint64(trailer[8:], uint64(len(objects)))
	binary.BigEndian.PutUint64(trailer[24:], table)
	b.Write(trailer)

	return b.Bytes()
}

// allocated runs fn and returns the bytes it allocated.
func allocated(fn func()) uint64 {
	var before, after runtime.MemStats

	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)

	return after.TotalAlloc - before.TotalAlloc
}

// nestedClaims is a chain of depth arrays. Each one claims as many
// entries as there are bytes after it in the file, and its first
// entry is the next array; the rest of its "entries" are whatever
// bytes follow. Every claim holds against the bytes that are left.
func nestedClaims(depth, size int) []byte {
	const each = 7 // marker, length marker, four bytes of length, one reference

	end := headerSize + depth*each + 1 + size // where the offset table starts

	objects := make([][]byte, 0, depth+1)

	for i := range depth {
		after := headerSize + i*each + each - 1 // where the references start
		claim := uint32(end - after)

		obj := []byte{typeArray<<nibble | lengthAhead, typeInt<<nibble | 2, 0, 0, 0, 0, byte(i + 1)}
		binary.BigEndian.PutUint32(obj[2:], claim)

		objects = append(objects, obj)
	}

	objects = append(objects, []byte{typeArray << nibble})

	return wideBinary(1, size, objects...)
}

// A count is a claim, and a claim costs nothing to make. Room is made
// for entries only after the claim was held against the budget: one
// open container per level of nesting, each with room for as many
// entries as the file has bytes, once cost five hundred times the
// file before the decoder gave up.
func TestNoRoomIsMadeForACountAFileOnlyClaims(t *testing.T) {
	for _, size := range []int{256 << 10, 1<<20 - 4096} {
		data := nestedClaims(jobLimits.Depth, size)
		require.Less(t, len(data), int(jobLimits.Size))

		var err error

		cost := allocated(func() { _, err = Decode(data, jobLimits) })

		require.ErrorIs(t, err, ErrLimit)
		assert.Less(t, cost, uint64(1<<20),
			"deciding that a %d KiB file claims too much allocated %d KiB", len(data)>>10, cost>>10)
	}

	// The same for a dictionary, and for a trailer that claims a million objects.
	dict := wideBinary(1, 200_000, []byte{typeDict<<nibble | lengthAhead, typeInt<<nibble | 2, 0, 1, 0x86, 0xA0})

	var err error

	cost := allocated(func() { _, err = Decode(dict, jobLimits) })

	require.ErrorIs(t, err, ErrLimit)
	assert.Less(t, cost, uint64(1<<20))

	// "bplist00", one object (true), then a table of 900 000 one-byte
	// offsets of which only the first points at something.
	many := append([]byte("bplist00\x09\x08"), make([]byte, 899_999)...)

	trailer := make([]byte, trailerSize)
	trailer[6], trailer[7] = 1, 1
	binary.BigEndian.PutUint64(trailer[8:], 900_000)
	binary.BigEndian.PutUint64(trailer[24:], headerSize+1)
	many = append(many, trailer...)

	var value any

	cost = allocated(func() { value, err = Decode(many, jobLimits) })

	require.NoError(t, err, "the top object is a true, wherever the other offsets point")
	assert.Equal(t, true, value)
	assert.Less(t, cost, uint64(1<<20), "no list of offsets is built for the count the trailer claims")
}

// bend changes one field of a trailer: a width, the number of
// objects, the top object or the place of the offset table.
func bend(rng *rand.Rand, trailer []byte, to uint64) {
	switch rng.IntN(5) {
	case 0:
		trailer[6] = byte(rng.IntN(20))
	case 1:
		trailer[7] = byte(rng.IntN(20))
	case 2:
		binary.BigEndian.PutUint64(trailer[8:], to)
	case 3:
		binary.BigEndian.PutUint64(trailer[16:], to)
	case 4:
		binary.BigEndian.PutUint64(trailer[24:], to)
	}
}

// Binary property lists made at random around the edges the decoder
// checks (widths, counts, offsets, references), decoded without the
// recover, so that a panic would show.
func TestRandomBinaryPropertyListsDoNotPanic(t *testing.T) {
	limits := Limits{Size: 1 << 16, Depth: 8, Nodes: 500}
	rng := rand.New(rand.NewPCG(6, 2026))

	edge := func() uint64 {
		edges := []uint64{0, 1, 7, 8, 9, 14, 15, 16, 255, 256, 1 << 16, 1 << 31, 1 << 32, 1<<63 - 1, 1 << 63, 1<<64 - 1}

		if rng.IntN(3) == 0 {
			return edges[rng.IntN(len(edges))]
		}

		return rng.Uint64N(64)
	}

	object := func() []byte {
		kinds := []byte{
			typeSimple, typeInt, typeReal, typeDate, typeData, typeASCII, typeUTF16, typeUTF8, typeUID,
			typeArray, typeSet, typeDict, 0x9, 0xB, 0xE, 0xF,
		}

		obj := []byte{kinds[rng.IntN(len(kinds))]<<nibble | byte(rng.IntN(16))}

		if obj[0]&lowNibble == lengthAhead && rng.IntN(4) > 0 {
			width := rng.IntN(5)

			obj = append(obj, typeInt<<nibble|byte(width))

			var n [16]byte

			binary.BigEndian.PutUint64(n[8:], edge())
			obj = append(obj, n[16-(1<<width):]...)
		}

		for range rng.IntN(24) {
			obj = append(obj, byte(rng.IntN(12)))
		}

		return obj
	}

	rounds := 60_000
	if testing.Short() {
		rounds = 5_000
	}

	for range rounds {
		objects := make([][]byte, 1+rng.IntN(10))
		for i := range objects {
			objects[i] = object()
		}

		data := wideBinary(1+rng.IntN(8), rng.IntN(16), objects...)

		if rng.IntN(3) == 0 {
			bend(rng, data[len(data)-trailerSize:], edge())
		}

		if rng.IntN(4) == 0 {
			at := headerSize + rng.IntN(len(data)-headerSize)
			data[at] = byte(rng.IntN(256))
		}

		value, err := decode(data, limits)
		if err != nil {
			require.Nil(t, value)
			require.True(t, isOurs(err), "%v", err)
		}
	}
}

// Integers are read the way Apple's reader reads them. Every line of
// this table was taken from /usr/bin/plutil on macOS 27.2.1, by
// feeding it <integer>...</integer> and asking for the value.
func TestIntegersAreReadLikeApples(t *testing.T) {
	reads := map[string]any{
		"7":                    int64(7),
		"010":                  int64(10), // ten, not eight
		"+5":                   int64(5),
		"-5":                   int64(-5),
		"0x10":                 int64(16),
		"0X1f":                 int64(31),
		"-0x10":                int64(-16),
		"+0x10":                int64(16),
		"\x207":                int64(7), // white space before it: a space,
		"\n7":                  int64(7), // a new line,
		"\t7":                  int64(7), // a tab
		"0":                    int64(0),
		"-0":                   int64(0),
		"9223372036854775807":  int64(math.MaxInt64),
		"9223372036854775808":  uint64(math.MaxInt64) + 1,
		"18446744073709551615": uint64(math.MaxUint64),
		"-9223372036854775808": int64(math.MinInt64),
	}

	refuses := []string{
		"", "7 ", " 7 ", "1_000", "0b11", "0o17", "1e3", "0x", "-", "+", "--5", "0x1G", "00x10", "seven", "1.5",
		"18446744073709551616", "-9223372036854775809", "0x10000000000000000", "٧",
	}

	doc := func(text string) []byte {
		return []byte(xmlHead + "<dict><key>n</key><integer>" + text + "</integer></dict></plist>")
	}

	for text, want := range reads {
		got, err := decode(doc(text), roomy)
		require.NoError(t, err, "%q", text)
		assert.Equal(t, map[string]any{"n": want}, got, "%q", text)
	}

	for _, text := range refuses {
		_, err := decode(doc(text), roomy)
		require.ErrorIs(t, err, ErrMalformed, "%q is not an integer for Apple", text)
	}
}

// A key that stands twice in a dictionary. Apple ships such files
// (EnablePressuredExit twice in a daemon of macOS 27), and its two
// readers disagree: the binary one keeps the first value, the XML one
// the last (both seen with plutil). This reader does the same, and
// reports what the top-level dictionary repeats, with every value: a
// file could otherwise show broom one label and give launchd another.
func TestAKeyThatStandsTwiceIsReadLikeApplesAndReported(t *testing.T) {
	binaryForm := bplist(
		[]byte{0xD3, 1, 4, 1, 2, 5, 3},
		[]byte{0x55, 'L', 'a', 'b', 'e', 'l'},
		[]byte{0x55, 'f', 'i', 'r', 's', 't'},
		[]byte{0x56, 's', 'e', 'c', 'o', 'n', 'd'},
		[]byte{0x51, 'x'},
		[]byte{0x09},
	)

	doc, err := parse(binaryForm, roomy)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"Label": "first", "x": true}, doc.Root, "binary: the first value")
	assert.Equal(t, map[string][]any{"Label": {"first", "second"}}, doc.Repeated)

	xmlForm := xmlHead + "<dict><key>Label</key><string>first</string>" +
		"<key>Program</key><string>/bin/sh</string><key>Label</key><string>second</string>" +
		"<key>Label</key><string>third</string></dict></plist>"

	doc, err = parse([]byte(xmlForm), roomy)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"Label": "third", "Program": "/bin/sh"}, doc.Root, "XML: the last value")
	assert.Equal(t, map[string][]any{"Label": {"first", "second", "third"}}, doc.Repeated)

	// Deeper down it is read the same way and not reported: what the
	// top level says is what names a service.
	nested := xmlHead + "<dict><key>a</key><dict><key>b</key><true/><key>b</key><false/></dict></dict></plist>"

	doc, err = parse([]byte(nested), roomy)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"a": map[string]any{"b": false}}, doc.Root)
	assert.Empty(t, doc.Repeated)

	// Nothing repeated, nothing reported.
	doc, err = Parse([]byte(xmlHead+"<dict><key>a</key><true/></dict></plist>"), roomy)
	require.NoError(t, err)
	assert.Nil(t, doc.Repeated)

	_, err = doc.Dict()
	require.NoError(t, err)

	_, err = Document{Root: []any{}}.Dict()
	require.ErrorIs(t, err, ErrMalformed)
}

// Apple writes the attributes of the XML declaration, of the document
// type and of the plist element without quotes in a file it ships
// (/System/Library/LaunchAgents/com.apple.familycircled.plist on
// macOS 27), and launchd loads it. A strict XML reader refuses that.
func TestThePrologIsReadHoweverItIsWritten(t *testing.T) {
	body := "<dict>\n\t<key>Label</key>\n\t<string>com.apple.familycircled</string>\n</dict>\n</plist>\n"
	want := map[string]any{"Label": "com.apple.familycircled"}

	for name, head := range map[string]string{
		"as Apple ships it": "<?xml version=1.0 encoding=UTF-8?>\n" +
			"<!DOCTYPE plist PUBLIC -//Apple//DTD PLIST 1.0//EN http://www.apple.com/DTDs/PropertyList-1.0.dtd>\n" +
			"<plist version=1.0>\n",
		"quoted":               xmlHead,
		"single quotes":        "<?xml version='1.0' encoding='utf-8'?>\n<plist version='1.0'>",
		"no declaration":       "<plist version=\"1.0\">",
		"no attributes":        "<plist>",
		"a comment first":      "<?xml version=\"1.0\"?>\n<!-- made by hand -->\n<!DOCTYPE plist>\n<!-- twice -->\n<plist>",
		"a byte order mark":    "\xef\xbb\xbf<?xml version=\"1.0\" encoding=\"UTF-8\"?><plist version=\"1.0\">",
		"ASCII":                "<?xml version=\"1.0\" encoding=\"US-ASCII\"?><plist>",
		"space before the end": "<plist version=\"1.0\" >",
	} {
		got, err := decode([]byte(head+body), roomy)
		require.NoError(t, err, name)
		assert.Equal(t, want, got, name)
	}

	// What the prolog may not say, and what is not a prolog at all.
	for name, doc := range map[string]string{
		"another encoding":        `<?xml version="1.0" encoding="ISO-8859-1"?><plist><string>a</string></plist>`,
		"another encoding, bare":  `<?xml version=1.0 encoding=UTF-16?><plist><string>a</string></plist>`,
		"entities":                `<!DOCTYPE plist [<!ENTITY a "aaaa">]><plist><string>&a;</string></plist>`,
		"unfinished declaration":  `<?xml version="1.0"`,
		"unfinished doctype":      `<!DOCTYPE plist PUBLIC`,
		"unfinished comment":      `<!-- <plist><true/></plist>`,
		"unfinished plist":        `<plist version="1.0"`,
		"empty plist":             `<plist version="1.0"/>`,
		"a tag inside the tag":    `<plist <dict/>></plist>`,
		"another root":            `<plistic><true/></plistic>`,
		"attributes further down": xmlHead + `<dict><key>a</key><string lang=en>b</string></dict></plist>`,
		"mismatched end":          xmlHead + `<dict></array></plist>`,
	} {
		_, err := decode([]byte(doc), roomy)
		require.ErrorIs(t, err, ErrMalformed, name)
	}

	// The body is still read strictly, and the limits still hold.
	_, err := decode([]byte("<plist version=1.0>"+strings.Repeat("<array>", 40)), roomy)
	require.ErrorIs(t, err, ErrLimit)
}
