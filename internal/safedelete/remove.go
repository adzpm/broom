package safedelete

import (
	"context"
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// tally counts what a removal released.
type tally struct {
	bytes   int64
	entries int64
}

// remove deletes dir/name, which st describes. A directory is emptied
// first, depth first, by descriptor. inside tells whether dir itself
// lies inside the item being removed: only then may its permissions
// be relaxed to let its entries go.
func (e *Engine) remove(
	ctx context.Context, dir int, name string, st *unix.Stat_t, rootDev uint64, inside bool, t *tally,
) error {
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

	err = e.empty(ctx, fd, rootDev, t)
	if err != nil {
		return err
	}

	return unlink(dir, name, st, unix.AT_REMOVEDIR, inside, t)
}

// empty removes every entry of the open directory fd. It keeps going
// after a failure, so that one locked file does not keep the rest, and
// returns the first error.
func (e *Engine) empty(ctx context.Context, fd int, rootDev uint64, t *tally) error {
	names, err := readNames(fd)
	if err != nil {
		return classify(err)
	}

	var first error

	for _, name := range names {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		err := e.removeChild(ctx, fd, name, rootDev, t)
		if err != nil && !errors.Is(err, ErrVanished) && first == nil {
			first = err
		}
	}

	if first != nil {
		return fmt.Errorf("%w: %w", ErrIncomplete, first)
	}

	return nil
}

func (e *Engine) removeChild(ctx context.Context, fd int, name string, rootDev uint64, t *tally) error {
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

	return e.remove(ctx, fd, name, &st, rootDev, true, t)
}

// unlink removes one name. Unlinking never follows a symbolic link:
// the link goes, its target stays.
func unlink(dir int, name string, st *unix.Stat_t, flags int, inside bool, t *tally) error {
	err := unix.Unlinkat(dir, name, flags)

	// A read-only directory (the Go module cache is one) refuses to let
	// its entries go. Inside the item being removed the directory is
	// about to go as well, so make it writable through its descriptor
	// and try once more.
	if errors.Is(err, unix.EACCES) && inside && makeWritable(dir) {
		err = unix.Unlinkat(dir, name, flags)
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

// makeWritable gives the owner write access to an open directory.
func makeWritable(dir int) bool {
	var st unix.Stat_t
	if unix.Fstat(dir, &st) != nil {
		return false
	}

	const (
		permBits = 0o7777
		ownerAll = 0o700
	)

	return unix.Fchmod(dir, (modeOf(&st)&permBits)|ownerAll) == nil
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
