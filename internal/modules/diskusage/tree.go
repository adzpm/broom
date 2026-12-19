package diskusage

import (
	"cmp"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/i18n"
)

// Dir is a folder of the measured tree. Sizes are allocated bytes,
// hard links counted once across the whole scan.
type Dir struct {
	Name   string
	Parent *Dir
	Dirs   []*Dir
	Files  []File
	// names holds the names of the files, one after the other: a File
	// says where its own is (FileName).
	names string
	// Size is what the folder and everything below it occupy.
	Size int64
	// Items counts the entries below, the folder itself included.
	Items int64
	// Unread counts the folders and entries at or below that could not
	// be read. When it is not zero, Size is a lower bound.
	Unread int64
	// Dev, Ino, Born and Modified identify the folder as the scan saw
	// it: the stamp the engine checks before it acts.
	Dev      uint64
	Ino      uint64
	Born     int64
	Modified int64
	Flags    uint8

	// extra is what few folders have.
	extra *dirExtra
}

// dirExtra is what few folders have: kept apart, so that the others
// do not carry room for it.
type dirExtra struct {
	// note says where an alias is counted, or why a folder could not
	// be read.
	note string
	// measured and took are set on a folder measured again on its own.
	measured time.Time
	took     time.Duration
}

// Note says where an alias is counted, or why the folder could not be
// read.
func (d *Dir) Note() string {
	if d.extra == nil {
		return ""
	}

	return d.extra.note
}

// FileName is the name of f, a file of d.
func (d *Dir) FileName(f *File) string {
	return d.names[f.name : f.name+uint32(f.nameLen)]
}

// Folder flags.
const (
	// flagDenied: the folder could not be listed; its size is unknown.
	flagDenied uint8 = 1 << iota
	// flagMount: another filesystem is mounted here; it was not entered.
	flagMount
	// flagAlias: the same folder is reachable at another place of the
	// tree (a firmlink of the macOS data volume) and is counted there.
	flagAlias
	// flagHoldsMount: another volume is mounted somewhere below.
	flagHoldsMount
)

// File is an entry that is not a folder: a file, a symbolic link, a
// socket. Symbolic links are never followed: their own size counts.
//
// It holds no pointer, so that the collector of the Go runtime never
// looks into the files of a tree, the most of it: its name is kept by
// its folder (Dir.FileName), its type as a number.
type File struct {
	Size int64
	Ino  uint64
	// Born and the type complete the identity of the file, with the
	// device of its folder.
	Born int64
	// Modified and Length complete the stamp of a regular file: a file
	// written to in place keeps its identity, not these.
	Modified int64
	Length   int64
	// name and nameLen say where the name is in its folder's names.
	name    uint32
	nameLen uint16
	typ     uint8
	Flags   uint8
}

// fileTypes are the types of files, as fs.FileMode type bits, by the
// number a File keeps.
var fileTypes = [...]fs.FileMode{
	0, fs.ModeSymlink, fs.ModeNamedPipe, fs.ModeSocket, fs.ModeDevice | fs.ModeCharDevice, fs.ModeDevice,
	fs.ModeIrregular,
}

// typeNumber is the number a File keeps for a type of fileTypes.
func typeNumber(t fs.FileMode) uint8 {
	for i, ft := range fileTypes {
		if ft == t {
			return uint8(i)
		}
	}

	return typeNumber(fs.ModeIrregular)
}

// Type is the type of the file, as the engine's stamp has it.
func (f *File) Type() fs.FileMode { return fileTypes[f.typ] }

// Kind is the kind of the file: a regular file, a link, or another.
func (f *File) Kind() uint8 {
	switch f.typ {
	case typeRegular:
		return kindFile
	case typeSymlink:
		return kindLink
	default:
		return kindOther
	}
}

// The numbers of the regular files and links in fileTypes.
const (
	typeRegular = 0
	typeSymlink = 1
)

// Kinds of files.
const (
	kindFile uint8 = iota
	kindLink
	kindOther
)

// File flags.
const (
	// fileShared: a hard link whose data is counted at another name.
	fileShared uint8 = 1 << iota
	// fileUnread: the entry could not be examined.
	fileUnread
)

// Path returns the absolute path of the folder, given the path of the
// scan root.
func (d *Dir) Path(root string) string {
	var names []string

	for n := d; n.Parent != nil; n = n.Parent {
		names = append(names, n.Name)
	}

	slices.Reverse(names)

	return filepath.Join(append([]string{root}, names...)...)
}

// Contains reports whether d is other or lies below it.
func (d *Dir) Contains(other *Dir) bool {
	for n := other; n != nil; n = n.Parent {
		if n == d {
			return true
		}
	}

	return false
}

// Unknown reports whether the size of the folder is not known at all.
func (d *Dir) Unknown() bool { return d.Flags&(flagDenied) != 0 }

func (d *Dir) setNote(note string) {
	d.more().note = note
}

// measuredAgain is when a folder measured again on its own was, and
// how long it took; both zero for the others.
func (d *Dir) measuredAgain() (time.Time, time.Duration) {
	if d.extra == nil {
		return time.Time{}, 0
	}

	return d.extra.measured, d.extra.took
}

func (d *Dir) more() *dirExtra {
	if d.extra == nil {
		d.extra = &dirExtra{}
	}

	return d.extra
}

// addFile adds the file f to d under name.
func (d *Dir) addFile(name string, f File) {
	f.name, f.nameLen = uint32(len(d.names)), uint16(len(name)) //nolint:gosec // a name is short, its folder's names few
	d.names += name
	d.Files = append(d.Files, f)
}

// total adds up the folder after its subfolders were measured: its
// Size and Items, what the folder itself and its files hold until then,
// get what is below added, and so does Unread.
func (d *Dir) total() {
	if d.Flags&flagDenied != 0 {
		d.Unread = max(d.Unread, 1)
	}

	for _, c := range d.Dirs {
		c.total()

		if c.Flags&(flagMount|flagHoldsMount) != 0 {
			d.Flags |= flagHoldsMount
		}

		d.Size += c.Size
		d.Items += c.Items
		d.Unread += c.Unread
	}
}

// mountsChanged marks again, from d up, which folders have a volume
// mounted below, after a folder below d was replaced or taken out.
func (d *Dir) mountsChanged() {
	for n := d; n != nil; n = n.Parent {
		n.Flags &^= flagHoldsMount

		for _, c := range n.Dirs {
			if c.Flags&(flagMount|flagHoldsMount) != 0 {
				n.Flags |= flagHoldsMount

				break
			}
		}
	}
}

// adjust adds a change of size below d to d and every folder above.
func (d *Dir) adjust(size, items, unread int64) {
	for n := d; n != nil; n = n.Parent {
		n.Size += size
		n.Items += items
		n.Unread += unread
	}
}

// Sort orders of a listing.
type order int

const (
	bySize order = iota
	byName
	byCount
	orders
)

func (o order) String() string {
	switch o {
	case byName:
		return i18n.T("diskusage.order_name")
	case byCount:
		return i18n.T("diskusage.order_items")
	case bySize, orders:
		return i18n.T("diskusage.order_size")
	}

	return i18n.T("diskusage.order_size")
}

// Row is one line of a folder listing: a subfolder or a file.
type Row struct {
	Name  string
	Size  int64
	Items int64
	Dir   *Dir  // nil for a file
	File  *File // nil for a folder
}

// rows lists the content of d in the given order.
func rows(d *Dir, o order) []Row {
	out := make([]Row, 0, len(d.Dirs)+len(d.Files))

	for _, c := range d.Dirs {
		out = append(out, Row{Name: c.Name, Size: c.Size, Items: c.Items, Dir: c})
	}

	for i := range d.Files {
		f := &d.Files[i]
		out = append(out, Row{Name: d.FileName(f), Size: f.Size, Items: 1, File: f})
	}

	byNameCmp := func(a, b Row) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
	}

	slices.SortStableFunc(out, func(a, b Row) int {
		switch o {
		case byName:
			return byNameCmp(a, b)
		case byCount:
			return cmp.Or(cmp.Compare(b.Items, a.Items), cmp.Compare(b.Size, a.Size), byNameCmp(a, b))
		case bySize, orders:
		}

		return cmp.Or(cmp.Compare(b.Size, a.Size), byNameCmp(a, b))
	})

	return out
}
