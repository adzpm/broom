package safedelete

import "golang.org/x/sys/unix"

// lockFlags are the file flags that keep an entry where it is, and
// what a locked folder holds in it: the "Locked" box in Finder's Get
// Info sets the first.
const lockFlags = unix.UF_IMMUTABLE | unix.UF_APPEND | unix.SF_IMMUTABLE | unix.SF_APPEND

// pinFlags keep the entry itself where it is. SF_NOUNLINK (sunlnk)
// keeps a folder from being removed or moved, and not what it holds:
// /Applications carries it.
const pinFlags = lockFlags | unix.SF_NOUNLINK

// locked reports whether an entry carries a flag that keeps it from
// being moved or removed.
func locked(st *unix.Stat_t) bool {
	return st.Flags&pinFlags != 0
}

// lockedFolder reports whether a folder carries a flag that keeps its
// entries in it.
func lockedFolder(st *unix.Stat_t) bool {
	return st.Flags&lockFlags != 0
}
