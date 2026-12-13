package safedelete

import "golang.org/x/sys/unix"

// renameExcl moves dirFd/name to the absolute path dest and fails with
// EEXIST when dest exists. Linux is supported only so the engine's
// tests run there.
func renameExcl(dirFd int, name, dest string) error {
	return unix.Renameat2(dirFd, name, unix.AT_FDCWD, dest, unix.RENAME_NOREPLACE)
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
