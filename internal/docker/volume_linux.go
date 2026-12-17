package docker

import "golang.org/x/sys/unix"

// Magic numbers of the network filesystems of Linux.
const (
	nfsMagic  = 0x6969
	smbMagic  = 0x517B
	cifsMagic = 0xFF534D42
	smb2Magic = 0xFE534D42
)

// localVolume reports whether a path is on a volume of this machine
// rather than a network share (broom runs on macOS; this keeps the
// tests honest on Linux).
func localVolume(path string) bool {
	var fs unix.Statfs_t
	if unix.Statfs(path, &fs) != nil {
		return false
	}

	switch uint32(fs.Type) { //nolint:gosec // a magic number of 32 bits
	case nfsMagic, smbMagic, cifsMagic, smb2Magic:
		return false
	default:
		return true
	}
}
