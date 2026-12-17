package artifacts

import "golang.org/x/sys/unix"

func devOf(st *unix.Stat_t) uint64 { return st.Dev }

// dataless is a macOS notion; Linux has no cloud placeholders.
func dataless(*unix.Stat_t) bool { return false }
