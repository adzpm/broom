package updates

import "golang.org/x/sys/unix"

// translated reports whether the program runs under Rosetta: an Intel
// program on Apple silicon.
func translated() bool {
	v, err := unix.SysctlUint32("sysctl.proc_translated")

	return err == nil && v == 1
}
