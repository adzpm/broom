package diskusage

import "golang.org/x/sys/unix"

// bornAt is the creation time of an entry in nanoseconds, as the
// engine's stamp has it.
func bornAt(st *unix.Stat_t) int64 {
	return st.Btim.Nano()
}
