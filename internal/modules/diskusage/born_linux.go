package diskusage

import "golang.org/x/sys/unix"

// bornAt reports no creation time, as the engine's stamp does on Linux.
func bornAt(*unix.Stat_t) int64 {
	return 0
}
