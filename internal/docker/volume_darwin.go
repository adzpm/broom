package docker

import "golang.org/x/sys/unix"

// localVolume reports whether a path is on a volume of this Mac: not a
// network volume, which macOS marks by leaving out MNT_LOCAL.
func localVolume(path string) bool {
	var fs unix.Statfs_t

	return unix.Statfs(path, &fs) == nil && fs.Flags&unix.MNT_LOCAL != 0
}
