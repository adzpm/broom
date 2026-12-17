package artifacts

import "golang.org/x/sys/unix"

func devOf(st *unix.Stat_t) uint64 { return uint64(st.Dev) } //nolint:gosec // device numbers are not negative

// dataless reports whether an entry's content lives only in the cloud
// (an iCloud placeholder): listing such a folder would download it.
func dataless(st *unix.Stat_t) bool { return st.Flags&unix.SF_DATALESS != 0 }
