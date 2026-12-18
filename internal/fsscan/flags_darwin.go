package fsscan

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// lockFlags are the file flags that keep an entry in place: the
// "Locked" box in Finder's Get Info sets the first. The engine knows
// the same ones (internal/safedelete).
const lockFlags = unix.UF_IMMUTABLE | unix.UF_APPEND | unix.SF_IMMUTABLE | unix.SF_APPEND

// lockedSt reports whether an entry carries a flag that keeps it from
// being moved or removed.
func lockedSt(st *syscall.Stat_t) bool {
	return st.Flags&lockFlags != 0
}
