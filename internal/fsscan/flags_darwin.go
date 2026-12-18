package fsscan

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// lockFlags are the file flags that keep an entry in place: the
// "Locked" box in Finder's Get Info sets the first. SF_NOUNLINK
// (sunlnk) keeps the entry itself, not what a folder holds; an entry
// that carries it cannot go whole either. The engine knows the same
// ones (internal/safedelete: pinFlags).
const lockFlags = unix.UF_IMMUTABLE | unix.UF_APPEND | unix.SF_IMMUTABLE | unix.SF_APPEND | unix.SF_NOUNLINK

// lockedSt reports whether an entry carries a flag that keeps it from
// being moved or removed.
func lockedSt(st *syscall.Stat_t) bool {
	return st.Flags&lockFlags != 0
}

// accessFlags: the system is asked about the entry the walk met, not
// about what a link put there in between would lead to.
const accessFlags = unix.AT_SYMLINK_NOFOLLOW

// deleteOK is _DELETE_OK of <sys/unistd.h>, which x/sys/unix does not
// name: access(2) then asks whether the entry may be deleted, which
// takes delete_child on its folder (or delete on itself) and no lock.
const deleteOK = 1 << 12

// mayDelete asks the system whether this process may delete the entry
// at path.
func mayDelete(path string) bool {
	return unix.Faccessat(unix.AT_FDCWD, path, deleteOK, accessFlags) == nil
}
