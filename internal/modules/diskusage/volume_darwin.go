package diskusage

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

func volumeFrom(st *unix.Statfs_t) Volume {
	size := int64(st.Bsize)

	return Volume{
		Capacity:  int64(st.Blocks) * size, //nolint:gosec // block counts fit
		Free:      int64(st.Bfree) * size,  //nolint:gosec // block counts fit
		Available: int64(st.Bavail) * size, //nolint:gosec // block counts fit
		Type:      unix.ByteSliceToString(st.Fstypename[:]),
		Mount:     unix.ByteSliceToString(st.Mntonname[:]),
	}
}

// mountedIn returns where volumes are mounted directly inside dir, by
// the table of mounts the system keeps.
//
// The table is asked for without waiting (MNT_NOWAIT): it is what the
// system last knew, and a network volume whose server went away is in
// it like any other, without being asked anything. Looking at the
// mount point itself, which is how this used to be done, waits for
// such a volume, and with it every command of broom would have, undo
// included. When the table cannot be read, the entries are looked at
// after all.
func mountedIn(root, dir string) []string {
	table, err := mountTable()
	if err != nil || len(table) == 0 {
		return statVolumes(root, dir)
	}

	var out []string

	for _, m := range table {
		if filepath.Dir(m.On) == dir && m.On != dir {
			out = append(out, m.On)
		}
	}

	return out
}

// mountTable reads every entry of the table of mounts, without waiting
// for a volume (MNT_NOWAIT).
func mountTable() ([]Mount, error) {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}

	// Room for what is mounted between the two calls.
	const spare = 8

	table := make([]unix.Statfs_t, n+spare)

	n, err = unix.Getfsstat(table, unix.MNT_NOWAIT)
	if err != nil {
		return nil, err
	}

	out := make([]Mount, 0, n)

	for i := range table[:n] {
		out = append(out, Mount{
			On:   unix.ByteSliceToString(table[i].Mntonname[:]),
			From: unix.ByteSliceToString(table[i].Mntfromname[:]),
			Type: unix.ByteSliceToString(table[i].Fstypename[:]),
		})
	}

	return out, nil
}
