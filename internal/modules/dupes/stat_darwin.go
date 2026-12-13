package dupes

import "golang.org/x/sys/unix"

// bornAt is the creation time of a file in nanoseconds.
func bornAt(st *unix.Stat_t) int64 {
	return st.Btim.Nano()
}

// dataless reports whether the content of a file or a folder is not
// on this Mac: a placeholder of iCloud Drive or another file provider.
// Reading one makes macOS download it, so the search never does.
func dataless(st *unix.Stat_t) bool {
	return st.Flags&unix.SF_DATALESS != 0
}

// errNoAttr is what reading an extended attribute that is not there
// reports.
const errNoAttr = unix.ENOATTR
