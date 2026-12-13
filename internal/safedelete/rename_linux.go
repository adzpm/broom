package safedelete

import "golang.org/x/sys/unix"

// renameExcl moves dirFd/name to the absolute path dest and fails with
// EEXIST when dest exists. Linux is supported only so the engine's
// tests run there.
func renameExcl(dirFd int, name, dest string) error {
	return unix.Renameat2(dirFd, name, unix.AT_FDCWD, dest, unix.RENAME_NOREPLACE)
}

// renameExclAt moves fromDir/from to toDir/to, both by descriptor, and
// fails with EEXIST when the destination exists.
func renameExclAt(fromDir int, from string, toDir int, to string) error {
	return unix.Renameat2(fromDir, from, toDir, to, unix.RENAME_NOREPLACE)
}

// openSearchOnly opens the directory name inside dir for passing
// through only, without following a symbolic link.
func openSearchOnly(dir int, name string) (int, error) {
	return unix.Openat(dir, name, unix.O_PATH|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
}

// caseSensitive reports whether the volume of the open directory
// tells names apart by letter case: here, it does.
func caseSensitive(int) bool {
	return true
}

// mountPoint is only asked about per-volume Trash folders, which do
// not exist here.
func mountPoint(int) (string, error) {
	return "", ErrNotMounted
}

// volumeTrashDir is a macOS concept; there is no per-volume Trash here.
func volumeTrashDir(int, int) (string, error) {
	return "", ErrNoTrash
}

// readOnlyVolume reports whether the directory dirFd is on a volume
// mounted read-only.
func readOnlyVolume(dirFd int) bool {
	var fs unix.Statfs_t

	return unix.Fstatfs(dirFd, &fs) == nil && fs.Flags&unix.ST_RDONLY != 0
}
