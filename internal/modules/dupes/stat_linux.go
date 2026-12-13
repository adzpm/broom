package dupes

import "golang.org/x/sys/unix"

// bornAt reports no creation time: stat does not carry one on Linux,
// which is supported only so the tests run there.
func bornAt(*unix.Stat_t) int64 {
	return 0
}

// dataless reports false: placeholders of a file provider are a macOS
// matter.
func dataless(*unix.Stat_t) bool {
	return false
}

// errNoAttr is what reading an extended attribute that is not there
// reports.
const errNoAttr = unix.ENODATA
