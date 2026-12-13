package safedelete

import "golang.org/x/sys/unix"

// mountPoints lists where filesystems are mounted now. An error yields
// what could be read: the walk of checkInside still notices a mount
// point by its device.
func mountPoints() []string {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil || n == 0 {
		return nil
	}

	all := make([]unix.Statfs_t, n)

	n, err = unix.Getfsstat(all, unix.MNT_NOWAIT)
	if err != nil {
		return nil
	}

	out := make([]string, 0, n)
	for i := range all[:n] {
		out = append(out, cString(all[i].Mntonname[:]))
	}

	return out
}
