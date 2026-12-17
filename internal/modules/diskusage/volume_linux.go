package diskusage

import (
	"errors"

	"golang.org/x/sys/unix"
)

func volumeFrom(st *unix.Statfs_t) Volume {
	size := st.Bsize

	return Volume{
		Capacity:  int64(st.Blocks) * size, //nolint:gosec // block counts fit
		Free:      int64(st.Bfree) * size,  //nolint:gosec // block counts fit
		Available: int64(st.Bavail) * size, //nolint:gosec // block counts fit
	}
}

// mountedIn returns where volumes are mounted directly inside dir. The
// module is for macOS; here each entry of dir is looked at.
func mountedIn(root, dir string) []string {
	return statVolumes(root, dir)
}

// errNoMountTable: the table of mounts is read on macOS only.
var errNoMountTable = errors.New("the table of mounts is read on macOS only")

// mountTable is not read here: the module is for macOS, and without
// the table nothing is removed.
func mountTable() ([]Mount, error) {
	return nil, errNoMountTable
}
