package plist

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	howett "howett.net/plist"
)

// roomy are limits no honest property list comes near.
var roomy = Limits{Size: 1 << 20, Depth: 32, Nodes: 10000}

const xmlHead = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
`

func write(t *testing.T, name string, data []byte) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, data, 0o644))

	return path
}

func TestXMLPropertyList(t *testing.T) {
	doc := xmlHead + `<dict>
	<key>Label</key>
	<string>com.example.agent</string>
	<key>ProgramArguments</key>
	<array>
		<string>/usr/local/bin/tool</string>
		<string>--name=a &amp; b &#60;c&#62;</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>Disabled</key>
	<false></false>
	<key>StartInterval</key>
	<integer> 3600</integer>
	<key>Mask</key>
	<integer>0x1F</integer>
	<key>Huge</key>
	<integer>18446744073709551615</integer>
	<key>Nice</key>
	<real>-1.5</real>
	<key>Since</key>
	<date>2026-12-13T02:41:47Z</date>
	<key>Blob</key>
	<data>
	aGVs
	bG8=
	</data>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<!-- a comment between entries -->
	<key>Empty</key>
	<string></string>
</dict>
</plist>
`

	got, err := ReadDict(write(t, "agent.plist", []byte(doc)), roomy)
	require.NoError(t, err)

	assert.Equal(t, map[string]any{
		"Label":            "com.example.agent",
		"ProgramArguments": []any{"/usr/local/bin/tool", "--name=a & b <c>"},
		"RunAtLoad":        true,
		"Disabled":         false,
		"StartInterval":    int64(3600),
		"Mask":             int64(31),
		"Huge":             uint64(18446744073709551615),
		"Nice":             -1.5,
		"Since":            time.Date(2026, 12, 13, 2, 41, 47, 0, time.UTC),
		"Blob":             []byte("hello"),
		"KeepAlive":        map[string]any{"SuccessfulExit": false},
		"Empty":            "",
	}, got)
}

func TestXMLKeyedArchiveReferences(t *testing.T) {
	doc := xmlHead + `<dict>
	<key>$top</key><dict><key>root</key><dict><key>CF$UID</key><integer>1</integer></dict></dict>
	<key>plain</key><dict><key>CF$UID</key><string>not a number</string></dict>
</dict></plist>`

	got, err := Decode([]byte(doc), roomy)
	require.NoError(t, err)

	assert.Equal(t, map[string]any{
		"$top":  map[string]any{"root": UID(1)},
		"plain": map[string]any{"CF$UID": "not a number"},
	}, got)
}

// What the reference library writes, this package reads back the
// same: in both forms, for every type a property list has.
func TestReadsWhatTheReferenceLibraryWrites(t *testing.T) {
	when := time.Date(2026, 12, 13, 2, 41, 47, 0, time.UTC)

	doc := map[string]any{
		"Label":     "com.example.agent",
		"Unicode":   "Погода ☂ \u5929\u6c17",
		"Long":      strings.Repeat("0123456789", 30), // a length that does not fit the marker
		"Args":      []any{"/bin/sh", "-c", "exit 0", strings.Repeat("x", 15)},
		"True":      true,
		"False":     false,
		"Byte":      int64(7),
		"Word":      int64(40000),
		"Long32":    int64(3000000000),
		"Negative":  int64(-5),
		"Real":      3.25,
		"When":      when,
		"NoBytes":   []byte{},
		"Blob":      []byte{0, 1, 2, 254, 255},
		"Nested":    map[string]any{"Deeper": map[string]any{"Deepest": []any{int64(1), "two"}}},
		"EmptyList": []any{},
		"EmptyDict": map[string]any{},
		"Wide":      wide(40), // more entries than the marker holds
	}

	for name, format := range map[string]int{"binary": howett.BinaryFormat, "xml": howett.XMLFormat} {
		t.Run(name, func(t *testing.T) {
			data, err := howett.Marshal(doc, format)
			require.NoError(t, err)

			got, err := decode(data, roomy)
			require.NoError(t, err)
			assert.Equal(t, doc, got)
		})
	}
}

// Preference files hold dates two thousand years away (the "distant
// future" of Foundation): farther than a duration reaches.
func TestBinaryDates(t *testing.T) {
	date := func(seconds float64) []byte {
		object := make([]byte, 9)
		object[0] = 0x33
		binary.BigEndian.PutUint64(object[1:], math.Float64bits(seconds))

		return bplist(object)
	}

	got, err := decode(date(63113904000), roomy)
	require.NoError(t, err)
	assert.Equal(t, time.Date(4001, time.January, 1, 0, 0, 0, 0, time.UTC), got)

	got, err = decode(date(-0.5), roomy)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2000, time.December, 31, 23, 59, 59, 500_000_000, time.UTC), got)

	for _, seconds := range []float64{math.NaN(), math.Inf(1), 1e300, -1e300} {
		_, err = decode(date(seconds), roomy)
		require.ErrorIs(t, err, ErrMalformed)
	}
}

func wide(n int) []any {
	list := make([]any, n)
	for i := range list {
		list[i] = int64(i)
	}

	return list
}

func TestBinaryKeyedArchive(t *testing.T) {
	data, err := howett.Marshal(map[string]any{
		"$archiver": "NSKeyedArchiver",
		"$objects":  []any{"$null", map[string]any{"name": howett.UID(2)}, "Example"},
		"$top":      map[string]any{"root": howett.UID(1)},
	}, howett.BinaryFormat)
	require.NoError(t, err)

	got, err := Decode(data, roomy)
	require.NoError(t, err)

	assert.Equal(t, map[string]any{
		"$archiver": "NSKeyedArchiver",
		"$objects":  []any{"$null", map[string]any{"name": UID(2)}, "Example"},
		"$top":      map[string]any{"root": UID(1)},
	}, got)
}

// bplist assembles a binary property list from raw objects; object
// references and offsets are one byte wide. The first object is the
// top one.
func bplist(objects ...[]byte) []byte {
	var b bytes.Buffer

	b.WriteString("bplist00")

	offsets := make([]byte, 0, len(objects))

	for _, o := range objects {
		offsets = append(offsets, byte(b.Len()))
		b.Write(o)
	}

	table := uint64(b.Len())
	b.Write(offsets)

	trailer := make([]byte, trailerSize)
	trailer[6], trailer[7] = 1, 1 // offset size, object reference size
	binary.BigEndian.PutUint64(trailer[8:], uint64(len(objects)))
	binary.BigEndian.PutUint64(trailer[24:], table)
	b.Write(trailer)

	return b.Bytes()
}

// fanout is {"a": A1} where every Ai is an array of 14 references
// to the one array Ai+1: a few bytes per level, 14 times the values
// per level once it is unfolded.
func fanout(depth int) []byte {
	const width = 14

	objects := [][]byte{{0xD1, 1, 2}, {0x51, 'a'}}

	for i := range depth {
		arr := make([]byte, 0, 1+width)
		arr = append(arr, 0xA0|byte(width))

		for range width {
			arr = append(arr, byte(3+i))
		}

		objects = append(objects, arr)
	}

	return bplist(append(objects, []byte{0xA0})...)
}

// Files of a few dozen bytes that brought the first version of the
// startup module down, through the library it used then: lengths that
// wrap a bounds check around, and containers shared so that 129 bytes
// unfold into 92 MiB (and every 16 bytes more into 14 times that).
func TestHostileBinaryPropertyLists(t *testing.T) {
	cases := map[string][]byte{
		"data length that wraps around":   bplist([]byte{0x4F, 0x13, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xF8}),
		"string of 2^63 characters":       bplist([]byte{0x6F, 0x13, 0x80, 0, 0, 0, 0, 0, 0, 0}),
		"array of 2^64-1 entries":         bplist([]byte{0xAF, 0x13, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}),
		"dictionary with half its values": bplist([]byte{0xD2, 1, 1, 1}, []byte{0x51, 'a'}),
		"array that holds itself":         bplist([]byte{0xA1, 0}),
		"two arrays that hold each other": bplist([]byte{0xA1, 1}, []byte{0xA1, 0}),
		"reference to no object":          bplist([]byte{0xA1, 9}),
		"key that is not a string":        bplist([]byte{0xD1, 1, 1}, []byte{0x10, 7}),
		"length that is not an integer":   bplist([]byte{0x5F, 0x51, 'a'}),
		"integer of 32 bytes":             bplist([]byte{0x15, 1, 2, 3}),
		"unknown type":                    bplist([]byte{0xB0}),
		"date that is not a number":       bplist([]byte{0x33, 0x7F, 0xF8, 0, 0, 0, 0, 0, 1}),
		"shared containers, 5 levels":     fanout(5),
		"shared containers, 12 levels":    fanout(12), // 14^12 values if unfolded
		"nothing but the magic":           []byte("bplist00"),
		"truncated trailer":               bplist([]byte{0x09})[:20],
	}

	// An offset table that claims more objects than there are bytes.
	lying := bplist([]byte{0x09})
	binary.BigEndian.PutUint64(lying[len(lying)-trailerSize+8:], 1<<40)
	cases["a trillion objects"] = lying

	elsewhere := bplist([]byte{0x09})
	binary.BigEndian.PutUint64(elsewhere[len(elsewhere)-trailerSize+24:], 1<<62)
	cases["offset table outside the file"] = elsewhere

	zeroWidth := bplist([]byte{0x09})
	zeroWidth[len(zeroWidth)-trailerSize+6] = 0
	cases["offsets of no width"] = zeroWidth

	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			var before, after runtime.MemStats

			runtime.GC()
			runtime.ReadMemStats(&before)

			// Without the net of Decode: the decoder itself must not panic.
			value, err := decode(data, roomy)

			runtime.ReadMemStats(&after)

			require.Error(t, err, "decoded as %v", value)
			assert.True(t, isOurs(err), "%v", err)
			assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(8<<20),
				"%d bytes on disk cost %d MiB", len(data), (after.TotalAlloc-before.TotalAlloc)>>20)
		})
	}
}

func isOurs(err error) bool {
	return errors.Is(err, ErrMalformed) || errors.Is(err, ErrLimit)
}

func TestLimitsOnDepthAndCount(t *testing.T) {
	deep := xmlHead + strings.Repeat("<array>", 40) + strings.Repeat("</array>", 40) + "</plist>"

	_, err := Decode([]byte(deep), roomy)
	require.ErrorIs(t, err, ErrLimit)

	fits := xmlHead + strings.Repeat("<array>", 32) + strings.Repeat("</array>", 32) + "</plist>"

	_, err = Decode([]byte(fits), roomy)
	require.NoError(t, err)

	// A megabyte of opening brackets: the cost is the depth limit, not the megabyte.
	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)

	_, err = Decode([]byte(xmlHead+strings.Repeat("<array>", 140000)), roomy)

	runtime.ReadMemStats(&after)
	require.ErrorIs(t, err, ErrLimit)
	assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(8<<20))

	many := xmlHead + "<array>" + strings.Repeat("<true/>", 20000) + "</array></plist>"

	_, err = Decode([]byte(many), roomy)
	require.ErrorIs(t, err, ErrLimit, "more values than the limit")

	// The same in binary form: nesting, then count.
	nested := make([][]byte, 0, 41)
	for i := range 40 {
		nested = append(nested, []byte{0xA1, byte(i + 1)})
	}

	_, err = Decode(bplist(append(nested, []byte{0xA0})...), roomy)
	require.ErrorIs(t, err, ErrLimit)

	_, err = Decode(fanout(4), Limits{Size: 1 << 20, Depth: 32, Nodes: 1000})
	require.ErrorIs(t, err, ErrLimit)
}

func TestWhatIsNotAPropertyList(t *testing.T) {
	for name, doc := range map[string]string{
		"nothing":                   "",
		"text":                      "not a property list",
		"old text form":             `{ Label = "com.example.agent"; }`,
		"another document":          `<html><body/></html>`,
		"no value":                  xmlHead + "</plist>",
		"unknown element":           xmlHead + "<dict><key>a</key><banana/></dict></plist>",
		"value without key":         xmlHead + "<dict><string>a</string></dict></plist>",
		"key without value":         xmlHead + "<dict><key>a</key></dict></plist>",
		"element in a string":       xmlHead + "<string>a<b/></string></plist>",
		"unclosed":                  xmlHead + "<dict><key>a</key><string>b",
		"mismatched":                xmlHead + "<dict></array></plist>",
		"not an integer":            xmlHead + "<integer>seven</integer></plist>",
		"not a real":                xmlHead + "<real>much</real></plist>",
		"not a date":                xmlHead + "<date>yesterday</date></plist>",
		"not base64":                xmlHead + "<data>!!!</data></plist>",
		"entity the document makes": `<!DOCTYPE plist [<!ENTITY a "aaaaaaaaaa">]><plist><string>&a;&a;</string></plist>`,
		"another encoding":          `<?xml version="1.0" encoding="UTF-16"?><plist><string>a</string></plist>`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := decode([]byte(doc), roomy)
			require.ErrorIs(t, err, ErrMalformed)
		})
	}

	_, err := ReadDict(write(t, "array.plist", []byte(xmlHead+"<array/></plist>")), roomy)
	require.ErrorIs(t, err, ErrMalformed, "a launchd property list is a dictionary")
}

// A panic in a decoder, should there ever be one, costs an error.
func TestDecodeNeverPanics(t *testing.T) {
	var d *binaryDecoder

	assert.Panics(t, func() { _, _ = d.object(0, 1) }, "the decoder this test abuses does panic")

	value, err := guarded(func() (any, error) { return d.object(0, 1) })
	require.ErrorIs(t, err, ErrMalformed)
	assert.Nil(t, value)
}

func TestOnlyRegularFilesAreRead(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.plist")
	require.NoError(t, os.WriteFile(good, []byte(xmlHead+"<dict/></plist>"), 0o644))

	_, err := ReadFile(good, roomy)
	require.NoError(t, err)

	// A link, even to a good file: what it leads to is not what was listed.
	link := filepath.Join(dir, "link.plist")
	require.NoError(t, os.Symlink(good, link))

	_, err = ReadFile(link, roomy)
	require.ErrorIs(t, err, ErrSymlink)

	// A named pipe nobody writes to: opening it for reading would wait forever.
	pipe := filepath.Join(dir, "pipe.plist")
	require.NoError(t, syscall.Mkfifo(pipe, 0o644))

	done := make(chan error, 1)

	go func() {
		_, err := ReadFile(pipe, roomy)
		done <- err
	}()

	select {
	case err := <-done:
		require.ErrorIs(t, err, ErrNotRegular)
	case <-time.After(3 * time.Second):
		// Let the reader go, so that the test can end.
		if w, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
		}

		t.Fatal("reading a named pipe waits for a writer")
	}

	// A pipe somebody does write to: it is still not read.
	fed := filepath.Join(dir, "fed.plist")
	require.NoError(t, syscall.Mkfifo(fed, 0o644))

	writer, err := os.OpenFile(fed, os.O_RDWR, 0)
	require.NoError(t, err)

	defer writer.Close()

	_, err = writer.WriteString(xmlHead + "<dict/></plist>")
	require.NoError(t, err)

	_, err = ReadFile(fed, roomy)
	require.ErrorIs(t, err, ErrNotRegular)

	// A link to a device that never ends, a device, a directory, nothing.
	zero := filepath.Join(dir, "zero.plist")
	require.NoError(t, os.Symlink("/dev/zero", zero))

	_, err = ReadFile(zero, roomy)
	require.ErrorIs(t, err, ErrSymlink)

	_, err = ReadFile("/dev/null", roomy)
	require.ErrorIs(t, err, ErrNotRegular)

	_, err = ReadFile(dir, roomy)
	require.ErrorIs(t, err, ErrNotRegular)

	_, err = ReadFile(filepath.Join(dir, "absent.plist"), roomy)
	require.ErrorIs(t, err, os.ErrNotExist)
}

// For showing, a link is resolved first and its target opened like
// any other file: a link to a regular file is read, a link to
// anything else is refused like the thing itself.
func TestFollowingALinkReadsOnlyARegularFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.plist")
	require.NoError(t, os.WriteFile(good, []byte(xmlHead+"<dict><key>a</key><true/></dict></plist>"), 0o644))

	link := func(target, name string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.Symlink(target, path))

		return path
	}

	read := func(path string) error {
		done := make(chan error, 1)

		go func() {
			_, err := ReadFollowing(path, roomy.Size)
			done <- err
		}()

		select {
		case err := <-done:
			return err
		case <-time.After(3 * time.Second):
			t.Fatalf("reading %s waits", filepath.Base(path))

			return nil
		}
	}

	data, err := ReadFollowing(link(good, "link.plist"), roomy.Size)
	require.NoError(t, err)

	doc, err := DecodeDict(data, roomy)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"a": true}, doc)

	// Through two links, and a file that is no link at all.
	require.NoError(t, read(link(filepath.Join(dir, "link.plist"), "twice.plist")))
	require.NoError(t, read(good))

	pipe := filepath.Join(dir, "pipe")
	require.NoError(t, syscall.Mkfifo(pipe, 0o644))

	require.ErrorIs(t, read(link(pipe, "pipe.plist")), ErrNotRegular)
	require.ErrorIs(t, read(link("/dev/zero", "zero.plist")), ErrNotRegular)
	require.ErrorIs(t, read(link(dir, "dir.plist")), ErrNotRegular)
	require.ErrorIs(t, read(link(filepath.Join(dir, "nothing"), "dangling.plist")), os.ErrNotExist)

	require.NoError(t, os.Symlink("b.plist", filepath.Join(dir, "a.plist")))
	require.Error(t, read(link("a.plist", "b.plist")), "links in a circle")

	big := filepath.Join(dir, "big.plist")
	require.NoError(t, os.WriteFile(big, bytes.Repeat([]byte("x"), int(roomy.Size)+1), 0o644))
	require.ErrorIs(t, read(link(big, "biglink.plist")), ErrTooLarge)
}

func TestTheSizeLimitHolds(t *testing.T) {
	limits := Limits{Size: 1000, Depth: 8, Nodes: 100}
	pad := func(n int) []byte {
		doc := xmlHead + "<string>"

		return []byte(doc + strings.Repeat("x", n-len(doc)-len("</string></plist>")) + "</string></plist>")
	}

	_, err := ReadFile(write(t, "fits.plist", pad(1000)), limits)
	require.NoError(t, err)

	_, err = ReadFile(write(t, "over.plist", pad(1001)), limits)
	require.ErrorIs(t, err, ErrTooLarge)

	// A file that grows after it was measured is not read on.
	read, wr, err := os.Pipe()
	require.NoError(t, err)

	defer read.Close()

	go func() {
		_, _ = wr.Write(bytes.Repeat([]byte("x"), 5000))
		_ = wr.Close()
	}()

	_, err = readAtMost(int(read.Fd()), "pipe", 1000, 10)
	require.ErrorIs(t, err, ErrTooLarge)
}

// FuzzDecode looks for a panic or a runaway in the decoders. The
// seeds run with every 'go test'.
func FuzzDecode(f *testing.F) {
	binaryDoc, err := howett.Marshal(map[string]any{
		"Label": "com.example.agent", "Args": []any{"a", int64(1), true, 2.5, []byte{1}},
	}, howett.BinaryFormat)
	require.NoError(f, err)

	f.Add(binaryDoc)
	f.Add([]byte(xmlHead + "<dict><key>Label</key><string>a</string><key>n</key><integer>1</integer></dict></plist>"))
	f.Add(fanout(5))
	f.Add(bplist([]byte{0x4F, 0x13, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xF8}))
	f.Add(bplist([]byte{0xD1, 1, 2}, []byte{0x51, 'a'}, []byte{0x6F, 0x11, 0x01, 0x00}))

	limits := Limits{Size: 1 << 16, Depth: 16, Nodes: 2000}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > int(limits.Size) {
			return
		}

		value, err := decode(data, limits)
		if err != nil {
			assert.Nil(t, value)
		}
	})
}

// corpusVar names folders of real property lists to read with this
// package and with the reference library, and compare. It is for a
// check by hand on a real Mac; it only reads.
//
//	BROOM_PLIST_CORPUS=/System/Library/LaunchAgents:/Library/LaunchDaemons go test ./internal/plist/ -run Corpus -v
const corpusVar = "BROOM_PLIST_CORPUS"

func TestCorpusReadsLikeTheReferenceLibrary(t *testing.T) {
	dirs := os.Getenv(corpusVar)
	if dirs == "" {
		t.Skipf("set %s to folders of property lists to compare the two readers on real files", corpusVar)
	}

	limits := Limits{Size: 8 << 20, Depth: 64, Nodes: 1 << 20}
	read, differ := 0, 0

	for _, dir := range filepath.SplitList(dirs) {
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)

		for _, entry := range entries {
			path := filepath.Join(dir, entry.Name())

			if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
				continue
			}

			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}

			var want any

			_, wantErr := howett.Unmarshal(data, &want)
			got, gotErr := ReadFile(path, limits)

			if _, isLink := gotErr.(interface{ Unwrap() error }); errors.Is(gotErr, ErrSymlink) || isLink && wantErr != nil {
				continue
			}

			read++

			if (wantErr == nil) != (gotErr == nil) || !assert.ObjectsAreEqual(canonical(want), canonical(got)) {
				differ++

				t.Errorf("%s: the readers differ (reference: %v, this package: %v)", entry.Name(), wantErr, gotErr)
			}
		}
	}

	t.Logf("%d property lists read by both, %d differ", read, differ)
}

// canonical brings the values of both readers to one shape.
func canonical(v any) any {
	switch value := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for k, item := range value {
			out[k] = canonical(item)
		}

		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = canonical(item)
		}

		return out
	case uint64:
		return int64(value)
	case float32:
		return float64(value)
	case howett.UID:
		return UID(value)
	case time.Time:
		return value.UTC().Unix()
	default:
		return v
	}
}
