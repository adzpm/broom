package safedelete

import "golang.org/x/sys/unix"

// bornAt reports no creation time: stat does not carry one on Linux,
// which is supported only so the engine's tests run there.
func bornAt(*unix.Stat_t) int64 {
	return 0
}
