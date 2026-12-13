// Package plist reads property lists from files broom does not
// trust: anything a process of the user could have put into a
// LaunchAgents folder.
//
// It is small on purpose. It reads the two forms launchd property
// lists and the stores of macOS come in, XML and binary, and nothing
// else. Everything is bounded: the bytes read from the file, the
// depth of nesting and the number of values decoded, and no memory
// is set aside for a count a file merely claims, so that no file
// costs more than a fixed amount of memory or stack, whatever it
// says.
//
// Only a regular file is ever opened for reading: never a named
// pipe, a device or a socket. ReadRegular does not follow a symbolic
// link either; ReadFollowing, for what is read only to be shown,
// resolves a link first and then opens what it leads to under the
// same rule.
//
// A file is read the way Apple's readers read it, as far as that is
// known: integers, the prolog of an XML document, and a key that
// stands twice in a dictionary, which Apple ships in property lists
// of its own (the first value counts in the binary form, the last in
// XML). What launchd itself makes of such a key is not known, so the
// keys of the top-level dictionary that stand more than once are
// reported with all their values (Document.Repeated): a caller for
// whom one of them matters can refuse the file instead of guessing.
package plist

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Why a property list was not read. Compare with errors.Is.
var (
	// ErrSymlink: the path is a symbolic link. Links are not followed:
	// what a link leads to is not the file that was listed.
	ErrSymlink = errors.New("a symbolic link, which is not followed")
	// ErrNotRegular: the path is a named pipe, a device, a socket or a
	// directory. Reading one could wait forever or never end.
	ErrNotRegular = errors.New("not a regular file")
	// ErrTooLarge: the file is larger than Limits.Size.
	ErrTooLarge = errors.New("too large to be a property list")
	// ErrMalformed: the bytes are not a property list in XML or binary
	// form.
	ErrMalformed = errors.New("not a property list")
	// ErrLimit: the property list nests deeper or holds more values
	// than Limits allows.
	ErrLimit = errors.New("nested too deep or too many values for a property list")
)

// UID is a reference inside a keyed archive.
type UID uint64

// Limits bound what reading one property list may cost.
type Limits struct {
	// Size is the largest file read, in bytes.
	Size int64
	// Depth is the deepest nesting of arrays and dictionaries.
	Depth int
	// Nodes is the largest number of values decoded, containers and
	// repeated references included.
	Nodes int
}

// ReadRegular returns the bytes of a regular file of at most limit
// bytes. It looks before it opens, opens without following a link and
// without waiting, and looks again at what it opened: nothing but a
// regular file is ever read, and never more than limit bytes of it.
func ReadRegular(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}

	err = regular(info.Mode())
	if err != nil {
		return nil, err
	}

	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		// Replaced by a link since the look above.
		if errors.Is(err, unix.ELOOP) {
			return nil, ErrSymlink
		}

		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}

	defer func() { _ = unix.Close(fd) }()

	var st unix.Stat_t

	err = unix.Fstat(fd, &st)
	if err != nil {
		return nil, &fs.PathError{Op: "stat", Path: path, Err: err}
	}

	// What was opened is what counts, not what was there a moment ago.
	if uint32(st.Mode)&unix.S_IFMT != unix.S_IFREG { //nolint:unconvert,nolintlint // uint16 on Darwin, uint32 on Linux
		return nil, ErrNotRegular
	}

	if st.Size > limit {
		return nil, ErrTooLarge
	}

	return readAtMost(fd, path, limit, st.Size)
}

// ReadFollowing is ReadRegular for a path that may be a symbolic link
// and is only read to be shown: installers put links to property
// lists inside application bundles into the system-wide folders, and
// launchd follows them. The link is resolved first; what it leads to
// is then opened like any other file, without following and without
// waiting, and read only when it is a regular file. A link to a named
// pipe or to a device is refused like the pipe or the device itself.
func ReadFollowing(path string, limit int64) ([]byte, error) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}

	return ReadRegular(target, limit)
}

// regular tells why a file of the given mode is not read.
func regular(mode fs.FileMode) error {
	switch {
	case mode&fs.ModeSymlink != 0:
		return ErrSymlink
	case !mode.IsRegular():
		return ErrNotRegular
	default:
		return nil
	}
}

// readAtMost reads a descriptor to its end, and fails once it has
// given more than limit bytes: a file that grew after it was measured
// is not read on. expected is the size it was measured at.
func readAtMost(fd int, path string, limit, expected int64) ([]byte, error) {
	const chunk = 32 * 1024

	// Room for the size the file had when it was measured, which is
	// within the limit: the bytes are then copied once, not again and
	// again as the buffer grows.
	var (
		data = make([]byte, 0, min(max(expected, 0), limit)+1)
		buf  = make([]byte, chunk)
	)

	for {
		n, err := unix.Read(fd, buf)

		switch {
		case errors.Is(err, unix.EINTR):
			continue
		case err != nil:
			return nil, &fs.PathError{Op: "read", Path: path, Err: err}
		case n <= 0:
			return data, nil
		}

		data = append(data, buf[:n]...)

		if int64(len(data)) > limit {
			return nil, ErrTooLarge
		}
	}
}

// ReadFile reads and decodes the property list in a regular file.
func ReadFile(path string, lim Limits) (any, error) {
	data, err := ReadRegular(path, lim.Size)
	if err != nil {
		return nil, err
	}

	return Decode(data, lim)
}

// ReadDict reads a property list whose top level is a dictionary
// from a regular file.
func ReadDict(path string, lim Limits) (map[string]any, error) {
	data, err := ReadRegular(path, lim.Size)
	if err != nil {
		return nil, err
	}

	return DecodeDict(data, lim)
}

// DecodeDict decodes a property list whose top level is a dictionary.
func DecodeDict(data []byte, lim Limits) (map[string]any, error) {
	doc, err := Parse(data, lim)
	if err != nil {
		return nil, err
	}

	return doc.Dict()
}

// Document is a decoded property list.
type Document struct {
	// Root is the top-level value.
	Root any
	// Repeated holds every key that stands more than once in the
	// top-level dictionary, with all the values it was given, in the
	// order of the file. Root has the one Apple's reader keeps.
	Repeated map[string][]any
}

// Dict returns the top-level value as a dictionary.
func (d Document) Dict() (map[string]any, error) {
	dict, ok := d.Root.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: its top level is not a dictionary", ErrMalformed)
	}

	return dict, nil
}

// Decode decodes a property list in XML or binary form and returns
// its top-level value. See Parse.
func Decode(data []byte, lim Limits) (any, error) {
	doc, err := Parse(data, lim)

	return doc.Root, err
}

// Parse decodes a property list in XML or binary form. Whatever the
// bytes are, it returns a document or an error: it does not panic and
// it stays within the limits.
//
// The decoders check every length and every index; should one of them
// be wrong all the same, a hostile file must cost the user one
// unreadable item, not the program: a panic becomes an error.
func Parse(data []byte, lim Limits) (doc Document, err error) { //nolint:nonamedreturns // set by the deferred recover
	defer func() {
		if r := recover(); r != nil {
			doc, err = Document{}, fmt.Errorf("%w: %v", ErrMalformed, r)
		}
	}()

	return parse(data, lim)
}

// guarded runs a decoder and turns a panic into an error, as Parse
// does. Tests use it to see that the net holds.
func guarded(run func() (any, error)) (value any, err error) { //nolint:nonamedreturns // set by the deferred recover
	defer func() {
		if r := recover(); r != nil {
			value, err = nil, fmt.Errorf("%w: %v", ErrMalformed, r)
		}
	}()

	return run()
}

// decode is Decode without the net: tests and the fuzzer call it, so
// that a mistake in a decoder shows instead of being caught.
func decode(data []byte, lim Limits) (any, error) {
	doc, err := parse(data, lim)

	return doc.Root, err
}

// parse is Parse without the net.
func parse(data []byte, lim Limits) (Document, error) {
	b := &budget{lim: lim}

	var (
		root any
		err  error
	)

	text := bytes.TrimLeft(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), " \t\r\n")

	switch {
	case bytes.HasPrefix(data, []byte(binaryMagic)):
		root, err = decodeBinary(data, b)
	case bytes.HasPrefix(text, []byte("<")):
		root, err = decodeXML(text, b)
	default:
		err = fmt.Errorf("%w: neither XML nor binary", ErrMalformed)
	}

	if err != nil {
		return Document{}, err
	}

	return Document{Root: root, Repeated: b.repeated}, nil
}

// budget counts the values decoded so far against the limits.
type budget struct {
	lim   Limits
	nodes int
	// repeated collects the keys the top-level dictionary gives more
	// than once, with every value given.
	repeated map[string][]any
}

// again notes that a key of the top-level dictionary stands once
// more: before is the value it had, now the one it is given.
func (b *budget) again(key string, before, now any) {
	if b.repeated == nil {
		b.repeated = make(map[string][]any)
	}

	if len(b.repeated[key]) == 0 {
		b.repeated[key] = []any{before}
	}

	b.repeated[key] = append(b.repeated[key], now)
}

// spend accounts for one more value at the given depth.
func (b *budget) spend(depth int) error {
	b.nodes++

	if b.nodes > b.lim.Nodes || depth > b.lim.Depth {
		return ErrLimit
	}

	return nil
}

// affords reports whether n more values fit the budget. A container
// asks before it sets memory aside for the entries it claims to have:
// a claim costs nothing to make, and room for it must not either.
func (b *budget) affords(n uint64) bool {
	left := b.lim.Nodes - b.nodes

	return left >= 0 && n <= uint64(left)
}
