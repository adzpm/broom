package safedelete

import "golang.org/x/sys/unix"

// locked reports whether an entry carries a flag that keeps it from
// being moved or removed. The flags macOS keeps in the entry itself
// are not part of what Linux reports about a file.
func locked(*unix.Stat_t) bool { return false }

// lockedFolder: see locked.
func lockedFolder(*unix.Stat_t) bool { return false }
