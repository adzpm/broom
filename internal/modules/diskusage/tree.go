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
	// Note says where an alias is counted.
	Note string

	// own is what the folder itself and its files occupy, before the
	// subfolders are added up.
	own      int64
	ownItems int64

	// measured and took are set on a folder measured again on its own.
	measured time.Time
	took     time.Duration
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
type File struct {
	Name string
	Size int64
	Ino  uint64
	// Born and Type complete the identity of the file, with the device
	// of its folder.
	Born int64
	Type fs.FileMode
	// Modified and Length complete the stamp of a regular file: a file
	// written to in place keeps its identity, not these.
	Modified int64
	Length   int64
	Kind     uint8
	Flags    uint8
}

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

// total adds up the folder after its subfolders were measured, and
// returns its size, items and unread count.
func (d *Dir) total() {
	d.Size, d.Items = d.own, d.ownItems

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
		out = append(out, Row{Name: f.Name, Size: f.Size, Items: 1, File: f})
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
