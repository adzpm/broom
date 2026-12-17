package safedelete

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"golang.org/x/sys/unix"
)

// dataVolume is where macOS mounts the volume of the user's data; its
// folders also appear at the root of the system through firmlinks, so
// a mount point may be listed under either spelling.
const dataVolume = "/System/Volumes/Data"

// inTrash refuses an entry that lies in a Trash folder already: the
// one it would be moved to, the user's, or the .Trashes folder of its
// volume. It compares identities, not spellings, so that another
// letter case or a link does not hide a Trash. A dry run says so as
// well as a real run.
func (e *Engine) inTrash(t *target, trash string) error {
	folders := []string{trash, e.env.TrashDir()}
	if filepath.Base(filepath.Dir(trash)) == ".Trashes" {
		folders = append(folders, filepath.Dir(trash))
	}

	for _, dir := range folders {
		var st unix.Stat_t
		if unix.Stat(dir, &st) != nil {
			continue // no Trash there yet: nothing can lie in it
		}

		id := idOf(&st)
		if idOf(&t.st) == id || slices.Contains(t.above, id) {
			return ErrAlreadyTrashed
		}
	}

	return nil
}

// checkInside makes sure that a directory about to be moved to the
// Trash takes nothing along that the engine would not move on its own.
// A move is one rename: whatever is inside goes with it. So it refuses
// a directory with another volume mounted anywhere inside (the files
// of that volume would then be in the Trash, and emptying the Trash
// would delete them there), one that holds a library package or a
// backup store protected by name, and one it cannot look through in
// full, because then it cannot tell. Permanent removal does not need
// this: it walks the tree and leaves such entries where they are.
func (e *Engine) checkInside(t *target) error {
	if !isDir(&t.st) {
		return nil
	}

	for _, m := range mountPoints() {
		if inside(m, t.path) || e.env.Root == "/" && inside(m, dataVolume+t.path) {
			return fmt.Errorf("%w: %s", ErrHoldsMount, m)
		}
	}

	fd, err := unix.Openat(t.dir, t.name, dirFlags, 0)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnchecked, classify(err))
	}

	defer func() { _ = unix.Close(fd) }()

	return e.lookInside(fd, t.name, e.device(&t.st))
}

// looking is what a look through a directory reports to and stops on:
// the context of the Plan or Execute call, and a progress callback.
type looking struct {
	ctx      context.Context //nolint:containedctx // one call of Plan or Execute
	progress func(entries int)
	entries  int
	// stores are the places below the item being judged where a
	// protected name may go with it (deviceStores), for this item only.
	stores []string
}

// lookInside goes through the directory fd, named rel, and every
// directory below it, never following a link. Besides names and
// devices it checks identities: a protected folder or file reached
// here under another name (~/.ssh is a link to ~/dotfiles/ssh) is
// what the denylist protects, and it would go with the directory.
func (e *Engine) lookInside(fd int, rel string, dev uint64) error {
	names, err := readNames(fd)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrUnchecked, rel)
	}

	for _, name := range names {
		err := e.looked()
		if err != nil {
			return err
		}

		path := rel + "/" + name

		if protectedName(name) && !e.sheltered(fd, name, path, dev) {
			return &DeniedError{Path: path, Reason: "it holds " + path + ", which broom never moves (" +
				reasonLibrary + ")"}
		}

		var st unix.Stat_t

		err = unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)

		switch {
		case errors.Is(err, unix.ENOENT):
			continue
		case err != nil:
			return fmt.Errorf("%w: %s", ErrUnchecked, path)
		}

		if denied := e.deny.itself(idOf(&st)); denied != nil {
			if d, ok := errors.AsType[*DeniedError](denied); ok {
				return &DeniedError{Path: d.Path, Reason: "it holds " + path + ", which is " + d.Path + " (" +
					d.Reason + ")"}
			}

			return denied
		}

		switch {
		case !isDir(&st):
			continue
		case e.device(&st) != dev:
			return fmt.Errorf("%w: %s", ErrHoldsMount, path)
		}

		sub, err := unix.Openat(fd, name, dirFlags, 0)
		if err != nil {
			return fmt.Errorf("%w: %s", ErrUnchecked, path)
		}

		err = e.lookInside(sub, path, dev)
		_ = unix.Close(sub)

		if err != nil {
			return err
		}
	}

	return nil
}

// looked counts one entry, reports progress now and then, and says
// when the caller has stopped waiting.
func (e *Engine) looked() error {
	l := e.look
	if l == nil {
		return nil
	}

	l.entries++

	const every = 256

	if l.entries%every == 0 {
		if l.progress != nil {
			l.progress(l.entries)
		}

		if l.ctx.Err() != nil {
			return l.ctx.Err()
		}
	}

	return nil
}
