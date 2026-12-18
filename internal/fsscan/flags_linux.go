package fsscan

import "syscall"

// lockedSt: Linux keeps its immutable flag out of stat, and broom's
// junk is on macOS.
func lockedSt(*syscall.Stat_t) bool { return false }

// accessFlags: Linux's faccessat takes no flag without faccessat2.
const accessFlags = 0

// mayDelete: on Linux, writing to a folder is removing its entries (the
// sticky bit aside, which holdingOf judges).
func mayDelete(string) bool { return true }
