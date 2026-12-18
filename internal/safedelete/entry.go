package safedelete

import (
	"fmt"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// maxLink is the longest target of a symbolic link that is read.
const maxLink = 4096

// checkLink refuses an entry that is a symbolic link into a tree
// nothing may enter. Removing a link never touches its target, but a
// link into such a tree is part of what the tree is: the link
// /Applications/Safari.app is how macOS puts Safari, which lives on
// the system volume, among the applications. parent is the resolved
// path of the directory that holds the entry.
//
// Only the entry itself is judged this way. Links inside a directory
// that goes are removed with it, as before.
func (e *Engine) checkLink(t *target, parent string) error {
	if !isSymlink(&t.st) {
		return nil
	}

	buf := make([]byte, maxLink)

	n, err := unix.Readlinkat(t.dir, t.name, buf)
	if err != nil {
		return classify(err)
	}

	dest := string(buf[:n])
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(parent, dest)
	}

	dest = filepath.Clean(dest)

	// By its spelling first: that also catches a link whose target
	// does not exist.
	err = e.deny.inTree(dest)
	if err != nil {
		return err
	}

	// Then by where it really leads, through any further links.
	resolved, err := filepath.EvalSymlinks(dest)
	if err != nil {
		return nil //nolint:nilerr // a link that leads nowhere leads into nothing protected
	}

	err = e.deny.inTree(resolved)
	if err != nil {
		return err
	}

	return e.deny.treeAbove(resolved)
}

// inTree checks, by spelling, whether a path is a tree nothing may
// enter, or lies inside one.
func (d *denylist) inTree(path string) error {
	comps := splitPath(path)

	for _, e := range d.entries {
		if e.Level == ProtectTree && hasPrefixFold(comps, e.comps) {
			return leadsInto(e.Protected)
		}
	}

	return nil
}

// treeAbove checks, by identity, whether dir or a directory above it
// is a tree nothing may enter.
func (d *denylist) treeAbove(dir string) error {
	for {
		var st unix.Stat_t

		if unix.Stat(dir, &st) == nil {
			if p, ok := d.tree[idOf(&st)]; ok {
				return leadsInto(p)
			}
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}

		dir = parent
	}
}

// leadsInto is the refusal of a link into a protected tree.
func leadsInto(p Protected) error {
	return &DeniedError{Path: p.Path, Reason: "a link into " + p.Path + ", which is " + p.Reason}
}

// checkMove makes a dry run agree with a real one about whether the
// user may move the entry to the Trash at all. Moving an entry out of
// a directory takes the right to write to that directory; moving a
// directory also takes the right to write to the directory itself,
// because its ".." entry changes; in a sticky directory only the
// owner of the entry or of the directory may; and an entry that is
// locked (the box in Finder's Get Info), or lies in a folder that is,
// does not move for anyone. An application that an installer or the
// App Store put in place as root fails the second: without this check
// a dry run would list it, and the real run would fail on it.
func (e *Engine) checkMove(t *target) error {
	var parent unix.Stat_t

	err := unix.Fstat(t.dir, &parent)
	if err != nil {
		return classify(err)
	}

	if lock := moveLock(&t.st, &parent); lock != "" {
		return fmt.Errorf("%w: %s", ErrNotMovable, lock)
	}

	switch {
	case e.env.UID == 0:
		return nil
	case unix.Faccessat(t.dir, ".", unix.W_OK|unix.X_OK, 0) != nil:
		return fmt.Errorf("%w: its folder cannot be written to", ErrNotMovable)
	case isDir(&t.st) && unix.Faccessat(t.dir, t.name, unix.W_OK, 0) != nil:
		return fmt.Errorf("%w: it belongs to another user, or is read-only", ErrNotMovable)
	}

	uid := uint32(e.env.UID) //nolint:gosec // a user id is not negative
	if modeOf(&parent)&unix.S_ISVTX != 0 && parent.Uid != uid && t.st.Uid != uid {
		return fmt.Errorf("%w: its folder lets only the owner of an entry move it", ErrNotMovable)
	}

	return nil
}

// moveLock says which flag keeps an entry from moving, from the stat of
// the entry and of its folder, or is "": one of the entry's own
// (sunlnk included), or one of its folder's that keeps the folder's
// entries in it (sunlnk not: /Applications carries it).
func moveLock(entry, parent *unix.Stat_t) string {
	switch {
	case locked(entry):
		return "it is locked (Finder: Get Info, Locked)"
	case lockedFolder(parent):
		return "its folder is locked (Finder: Get Info, Locked)"
	default:
		return ""
	}
}

// Locked reports whether the entry at a path carries a flag that keeps
// it from being moved (the "Locked" box in Finder's Get Info). A scan
// uses it to say so before the engine is asked.
func Locked(path string) bool {
	var st unix.Stat_t

	return unix.Lstat(path, &st) == nil && locked(&st)
}
