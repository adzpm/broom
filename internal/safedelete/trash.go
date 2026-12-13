package safedelete

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// maxTrashNames bounds the search for a free name in the Trash.
const maxTrashNames = 1000

// trash moves a validated entry into the Trash and returns where it
// went. Before each attempt it calls announce with the exact path the
// entry is about to get, and does not move when that fails: the log
// knows the destination before the entry is there.
//
// The move is a rename by descriptor into the Trash folder of the
// entry's volume, refusing to replace anything. That keeps it inside
// the engine's guarantees (no path is resolved again, no symbolic link
// is followed), needs no cgo and no permission prompt, and works
// inside a sandbox root. The price: Finder's "Put Back" does not know
// where the entry came from. The removal log does.
func (e *Engine) trash(t *target, announce func(dest string) error) (string, error) {
	dir, err := e.trashDir(t, true)
	if err != nil {
		return "", err
	}

	var parent, trashSt unix.Stat_t
	if unix.Fstat(t.dir, &parent) == nil && unix.Lstat(dir, &trashSt) == nil &&
		idOf(&parent) == idOf(&trashSt) {
		return "", ErrAlreadyTrashed
	}

	clock := e.env.Now().Format("15.04.05")

	for attempt := range maxTrashNames {
		dest := filepath.Join(dir, trashName(t.name, attempt, clock))

		// A name that is taken is not worth announcing. The rename
		// below still refuses to replace one that appears meanwhile.
		var taken unix.Stat_t
		if unix.Lstat(dest, &taken) == nil {
			continue
		}

		err := announce(dest)
		if err != nil {
			return "", err
		}

		err = renameExcl(t.dir, t.name, dest)

		switch {
		case err == nil:
			return dest, nil
		case errors.Is(err, unix.EEXIST), errors.Is(err, unix.ENOTEMPTY):
			continue
		case errors.Is(err, unix.EXDEV):
			return "", ErrNoTrash
		case errors.Is(err, unix.ENOTSUP):
			// The filesystem cannot rename without replacing (ExFAT and
			// FAT cannot), and the engine will not rename any other way.
			return "", fmt.Errorf("%w: its filesystem cannot move an entry without risking another", ErrNoTrash)
		default:
			return "", classify(err)
		}
	}

	return "", fmt.Errorf("%w: no free name for %q", ErrNoTrash, t.name)
}

// trashDir picks the Trash folder on the volume of the entry: the
// user's Trash when the entry is on the home volume, the volume's own
// per-user Trash (<mount point>/.Trashes/<uid>) otherwise. With create
// unset it only reports whether such a folder exists or could be made
// and written to, and changes nothing.
func (e *Engine) trashDir(t *target, create bool) (string, error) {
	home := e.env.TrashDir()

	st, err := ensureDir(home, ownerOnly, create)
	if err == nil && e.device(st) == e.device(&t.st) {
		return home, writable(home, create)
	}

	vol, verr := volumeTrashDir(t.dir, e.env.UID)

	// A sandbox never reaches a Trash outside its own root.
	if verr != nil || !inside(vol, e.env.Root) || guard(vol) != nil {
		return "", ErrNoTrash
	}

	// The shared folder is writable by everyone and sticky, like the
	// one Finder creates; the per-user folder inside is private.
	_, err = ensureDir(filepath.Dir(vol), sharedSticky, create)
	if err != nil {
		return "", ErrNoTrash
	}

	st, err = ensureDir(vol, ownerOnly, create)
	if err != nil || e.device(st) != e.device(&t.st) {
		return "", ErrNoTrash
	}

	return vol, writable(vol, create)
}

// writable reports, for a dry run, whether the Trash folder (or the
// nearest directory above it that exists, where it would be made) can
// be written to. A real run finds out by doing.
func writable(path string, create bool) error {
	if create {
		return nil
	}

	for {
		err := unix.Access(path, unix.W_OK)
		if !errors.Is(err, unix.ENOENT) || path == filepath.Dir(path) {
			return classify(err)
		}

		path = filepath.Dir(path)
	}
}

const (
	ownerOnly    = 0o700
	sharedSticky = 0o1333
)

// ensureDir makes sure path is a real directory, creating the last
// component with the given mode when it is missing. With create unset
// a missing directory is judged by the nearest directory above it that
// exists, which is where it would be made.
func ensureDir(path string, mode uint32, create bool) (*unix.Stat_t, error) {
	var st unix.Stat_t

	err := unix.Lstat(path, &st)

	for !create && errors.Is(err, unix.ENOENT) && path != filepath.Dir(path) {
		path = filepath.Dir(path)
		err = unix.Lstat(path, &st)
	}

	if create && errors.Is(err, unix.ENOENT) {
		err = unix.Mkdir(path, mode)
		if err == nil {
			// mkdir applies the umask and may drop the sticky bit.
			err = unix.Chmod(path, mode)
		}

		if err == nil || errors.Is(err, unix.EEXIST) {
			err = unix.Lstat(path, &st)
		}
	}

	if err != nil {
		return nil, classify(err)
	}

	if !isDir(&st) {
		return nil, ErrNoTrash
	}

	return &st, nil
}

// trashName returns the name to try in the Trash: the original first,
// then the original with the time of day the way Finder does it, then
// numbered.
func trashName(name string, attempt int, clock string) string {
	if attempt == 0 {
		return name
	}

	ext := filepath.Ext(name)
	if ext == name {
		ext = "" // a dot file has no extension
	}

	stem := strings.TrimSuffix(name, ext)

	if attempt == 1 {
		return fmt.Sprintf("%s %s%s", stem, clock, ext)
	}

	return fmt.Sprintf("%s %s %d%s", stem, clock, attempt, ext)
}
