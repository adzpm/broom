package safedelete

import (
	"bytes"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
)

// renameExcl moves dirFd/name to the absolute path dest and fails with
// EEXIST when dest exists, so nothing in the Trash is ever overwritten.
func renameExcl(dirFd int, name, dest string) error {
	return unix.RenameatxNp(dirFd, name, unix.AT_FDCWD, dest, unix.RENAME_EXCL)
}

// volumeTrashDir returns the per-user Trash folder of the volume that
// holds the directory dirFd: <mount point>/.Trashes/<uid>.
func volumeTrashDir(dirFd, uid int) (string, error) {
	var fs unix.Statfs_t

	err := unix.Fstatfs(dirFd, &fs)
	if err != nil {
		return "", err
	}

	// These cannot rename without replacing; see Engine.trash.
	switch cString(fs.Fstypename[:]) {
	case "exfat", "msdos":
		return "", ErrNoTrash
	}

	mount := cString(fs.Mntonname[:])
	if !filepath.IsAbs(mount) {
		return "", ErrNoTrash
	}

	return filepath.Join(mount, ".Trashes", strconv.Itoa(uid)), nil
}

// readOnlyVolume reports whether the directory dirFd is on a volume
// mounted read-only.
func readOnlyVolume(dirFd int) bool {
	var fs unix.Statfs_t

	return unix.Fstatfs(dirFd, &fs) == nil && fs.Flags&unix.MNT_RDONLY != 0
}

// cString cuts a NUL-terminated field.
func cString(b []byte) string {
	before, _, _ := bytes.Cut(b, []byte{0})

	return string(before)
}
