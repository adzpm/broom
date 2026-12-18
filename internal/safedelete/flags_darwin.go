package safedelete

import "golang.org/x/sys/unix"

// lockFlags are the file flags that keep an entry where it is: the
// "Locked" box in Finder's Get Info sets the first.
const lockFlags = unix.UF_IMMUTABLE | unix.UF_APPEND | unix.SF_IMMUTABLE | unix.SF_APPEND | unix.SF_NOUNLINK

// locked reports whether an entry carries a flag that keeps it from
// being moved or removed.
func locked(st *unix.Stat_t) bool {
	return st.Flags&lockFlags != 0
}
