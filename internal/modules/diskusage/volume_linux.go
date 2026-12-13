package diskusage

import "golang.org/x/sys/unix"

func volumeFrom(st *unix.Statfs_t) Volume {
	size := st.Bsize

	return Volume{
		Capacity:  int64(st.Blocks) * size, //nolint:gosec // block counts fit
		Free:      int64(st.Bfree) * size,  //nolint:gosec // block counts fit
		Available: int64(st.Bavail) * size, //nolint:gosec // block counts fit
	}
}
