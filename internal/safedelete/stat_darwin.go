package safedelete

import "golang.org/x/sys/unix"

// bornAt is the creation time of an entry in nanoseconds. APFS and
// HFS+ record it, and it does not change when the entry is modified.
func bornAt(st *unix.Stat_t) int64 {
	return st.Btim.Nano()
}
