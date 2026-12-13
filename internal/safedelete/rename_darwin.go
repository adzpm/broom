package safedelete

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
)

// renameExcl moves dirFd/name to the absolute path dest and fails with
// EEXIST when dest exists, so nothing in the Trash is ever overwritten.
func renameExcl(dirFd int, name, dest string) error {
	return unix.RenameatxNp(dirFd, name, unix.AT_FDCWD, dest, unix.RENAME_EXCL)
}

// renameExclAt moves fromDir/from to toDir/to, both by descriptor, and
// fails with EEXIST when the destination exists: a restore never
// replaces anything and never merges two directories.
func renameExclAt(fromDir int, from string, toDir int, to string) error {
	return unix.RenameatxNp(fromDir, from, toDir, to, unix.RENAME_EXCL)
}

// openSearchOnly opens the directory name inside dir for passing
// through only, without following a symbolic link. The shared
// .Trashes folder of a volume cannot be read by its users, only
// passed through.
func openSearchOnly(dir int, name string) (int, error) {
	return unix.Openat(dir, name, unix.O_SEARCH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
}

// pcCaseSensitive is _PC_CASE_SENSITIVE of <sys/unistd.h>.
const pcCaseSensitive = 11

// caseSensitive reports whether the volume of the open directory
// tells names apart by letter case. When the volume does not say, it
// is taken not to: that is the default on macOS.
func caseSensitive(dirFd int) bool {
	val, err := unix.Fpathconf(dirFd, pcCaseSensitive)

	return err == nil && val == 1
}

// mountPoint returns where the volume that holds the directory dirFd
// is mounted.
func mountPoint(dirFd int) (string, error) {
	var fs unix.Statfs_t

	err := unix.Fstatfs(dirFd, &fs)
	if err != nil {
		return "", err
	}

	return cString(fs.Mntonname[:]), nil
}

// volumeTrashDir returns the per-user Trash folder of the volume that
// holds the directory dirFd: <mount point>/.Trashes/<uid>.
func volumeTrashDir(dirFd, uid int) (string, error) {
	var fs unix.Statfs_t

	err := unix.Fstatfs(dirFd, &fs)
	if err != nil {
		return "", err
	}

	// Only these are known to rename without replacing; others (ExFAT,
	// FAT, UDF, network and FUSE volumes) may not, and the engine will
	// not rename any other way. Asked before anything is made on the
	// volume, so a refusal leaves no Trash folder behind. See Engine.trash.
	switch cString(fs.Fstypename[:]) {
	case "apfs", "hfs":
	default:
		return "", fmt.Errorf("%w: its filesystem cannot move an entry without risking another", ErrNoTrash)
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
