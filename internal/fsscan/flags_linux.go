package fsscan

import "syscall"

// lockedSt: Linux keeps its immutable flag out of stat, and broom's
// junk is on macOS.
func lockedSt(*syscall.Stat_t) bool { return false }
