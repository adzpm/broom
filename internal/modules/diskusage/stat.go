package diskusage

import (
	"io/fs"

	"golang.org/x/sys/unix"
)

// The field types of Stat_t differ between Darwin and Linux, so the
// conversions below are needed on one and redundant on the other.

func devOf(st *unix.Stat_t) uint64 {
	return uint64(st.Dev) //nolint:unconvert,gosec,nolintlint // int32 on Darwin, uint64 on Linux
}

func modeOf(st *unix.Stat_t) uint32 {
	return uint32(st.Mode) //nolint:unconvert,nolintlint // uint16 on Darwin, uint32 on Linux
}

func linksOf(st *unix.Stat_t) uint64 {
	return uint64(st.Nlink) //nolint:unconvert,nolintlint // uint16 on Darwin, uint64 or uint32 on Linux
}

func isDir(st *unix.Stat_t) bool {
	return modeOf(st)&unix.S_IFMT == unix.S_IFDIR
}

func kindOf(st *unix.Stat_t) uint8 {
	switch modeOf(st) & unix.S_IFMT {
	case unix.S_IFREG:
		return kindFile
	case unix.S_IFLNK:
		return kindLink
	default:
		return kindOther
	}
}

func allocated(st *unix.Stat_t) int64 {
	return st.Blocks * blockSize
}

// typeOf maps the system file type onto the fs.FileMode type bits of
// core.Stamp, as the engine does.
func typeOf(st *unix.Stat_t) fs.FileMode {
	switch modeOf(st) & unix.S_IFMT {
	case unix.S_IFDIR:
		return fs.ModeDir
	case unix.S_IFLNK:
		return fs.ModeSymlink
	case unix.S_IFREG:
		return 0
	case unix.S_IFIFO:
		return fs.ModeNamedPipe
	case unix.S_IFSOCK:
		return fs.ModeSocket
	case unix.S_IFCHR:
		return fs.ModeDevice | fs.ModeCharDevice
	case unix.S_IFBLK:
		return fs.ModeDevice
	default:
		return fs.ModeIrregular
	}
}
