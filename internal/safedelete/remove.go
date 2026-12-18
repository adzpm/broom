package safedelete

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"

	"golang.org/x/sys/unix"
)

// maxNamed caps the entries a result names when a directory went only
// in part; the rest are counted.
const maxNamed = 100

// tally counts what a removal released, and remembers what a partial
// removal took and left.
type tally struct {
	bytes   int64
	entries int64

	removed     []string
	removedMore int
	left        []Left
	leftMore    int

	// relaxed holds the original mode of directories that were made
	// writable to let their entries go, by descriptor.
	relaxed map[int]uint32
}

func newTally() *tally {
	return &tally{relaxed: make(map[int]uint32)}
}

// took records an entry directly inside the item that is gone.
func (t *tally) took(rel string) {
	if len(t.removed) < maxNamed {
		t.removed = append(t.removed, rel)

		return
	}

	t.removedMore++
}

// kept records an entry inside the item that stayed, and why.
func (t *tally) kept(rel string, err error) {
	if len(t.left) < maxNamed {
		t.left = append(t.left, Left{Path: rel, Reason: Explain(err)})

		return
	}

	t.leftMore++
}

// remove deletes dir/name, which st describes. A directory is emptied
// first, depth first, by descriptor. rel is the path of the entry
// inside the item being removed, empty for the item itself: only
// directories inside the item may have their permissions relaxed to
// let their entries go.
func (e *Engine) remove(
	ctx context.Context, dir int, name string, st *unix.Stat_t, rootDev uint64, rel string, t *tally,
) error {
	inside := rel != ""

	if !isDir(st) {
		return unlink(dir, name, st, 0, inside, t)
	}

	fd, err := openDir(dir, name)
	if err != nil {
		return err
	}

	defer func() { _ = unix.Close(fd) }()

	var opened unix.Stat_t

	err = unix.Fstat(fd, &opened)
	if err != nil {
		return classify(err)
	}

	// The directory opened must be the one that was examined, on the
	// filesystem of the rule root, and not a protected one.
	switch {
	case idOf(&opened) != idOf(st):
		return ErrChanged
	case e.device(&opened) != rootDev:
		return ErrCrossDevice
	}

	err = e.deny.itself(idOf(&opened))
	if err != nil {
		return err
	}

	err = e.empty(ctx, fd, rootDev, rel, t)

	// A directory that stays gets back the permissions it had.
	if mode, relaxed := t.relaxed[fd]; relaxed {
		delete(t.relaxed, fd)

		if err != nil {
			_ = unix.Fchmod(fd, mode)
		}
	}

	if err != nil {
		return err
	}

	return unlink(dir, name, st, unix.AT_REMOVEDIR, inside, t)
}

// empty removes every entry of the open directory fd, whose path
// inside the item is rel. It keeps going after a failure, so that one
// locked file does not keep the rest, and returns the first error.
func (e *Engine) empty(ctx context.Context, fd int, rootDev uint64, rel string, t *tally) error {
	names, err := readNames(fd)
	if err != nil {
		return classify(err)
	}

	var first error

	for _, name := range names {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		child := path.Join(rel, name)

		err := e.removeChild(ctx, fd, name, rootDev, child, t)

		switch {
		case err == nil:
			if rel == "" {
				t.took(name)
			}
		case errors.Is(err, ErrVanished):
		default:
			// Name the entry that failed, not every directory above it.
			if !errors.Is(err, ErrIncomplete) {
				t.kept(child, err)
			}

			if first == nil {
				first = err
			}
		}
	}

	if first != nil {
		if errors.Is(first, ErrIncomplete) {
			return first
		}

		return fmt.Errorf("%w: %w", ErrIncomplete, first)
	}

	return nil
}

func (e *Engine) removeChild(ctx context.Context, fd int, name string, rootDev uint64, rel string, t *tally) error {
	if protectedName(name) {
		return &DeniedError{Path: name, Reason: reasonLibrary}
	}

	var st unix.Stat_t

	err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	if err != nil {
		return classify(err)
	}

	// A mount point inside the tree stays, with everything on it.
	if e.device(&st) != rootDev {
		return ErrCrossDevice
	}

	return e.remove(ctx, fd, name, &st, rootDev, rel, t)
}

// unlink removes one name. Unlinking never follows a symbolic link:
// the link goes, its target stays.
func unlink(dir int, name string, st *unix.Stat_t, flags int, inside bool, t *tally) error {
	err := unix.Unlinkat(dir, name, flags)

	// A read-only directory (the Go module cache is one) refuses to let
	// its entries go. Inside the item being removed the directory is
	// about to go as well, so make it writable through its descriptor
	// and try once more. Should it stay after all, remove restores it.
	if errors.Is(err, unix.EACCES) && inside && makeWritable(dir, t) {
		err = unix.Unlinkat(dir, name, flags)
	}

	if err != nil && (locked(st) || folderLocked(dir)) {
		return fmt.Errorf("%w: %w", ErrLocked, classify(err))
	}

	if err != nil {
		return classify(err)
	}

	t.entries++

	// Blocks are released when the last link goes. Other links inside
	// the same tree are counted when their turn comes.
	if isDir(st) || linksOf(st) <= 1 {
		t.bytes += allocated(st)
	}

	return nil
}

// folderLocked reports whether the open directory dir carries a flag
// that keeps its entries in it.
func folderLocked(dir int) bool {
	var st unix.Stat_t

	return unix.Fstat(dir, &st) == nil && lockedFolder(&st)
}

// makeWritable gives the owner write access to an open directory and
// remembers the mode it had.
func makeWritable(dir int, t *tally) bool {
	var st unix.Stat_t
	if unix.Fstat(dir, &st) != nil {
		return false
	}

	const (
		permBits = 0o7777
		ownerAll = 0o700
	)

	mode := modeOf(&st) & permBits
	if unix.Fchmod(dir, mode|ownerAll) != nil {
		return false
	}

	if _, known := t.relaxed[dir]; !known {
		t.relaxed[dir] = mode
	}

	return true
}

// readNames lists the entries of an open directory.
func readNames(fd int) ([]string, error) {
	dup, err := unix.Dup(fd)
	if err != nil {
		return nil, err
	}

	f := os.NewFile(uintptr(dup), "dir")
	defer func() { _ = f.Close() }()

	return f.Readdirnames(-1)
}
