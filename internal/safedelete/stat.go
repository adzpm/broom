package safedelete

import (
	"io/fs"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
)

// blockSize is the unit of Stat_t.Blocks on every Unix.
const blockSize = 512

// fileID identifies a filesystem object.
type fileID struct {
	dev uint64
	ino uint64
}

// The field types of Stat_t differ between Darwin and Linux, so the
// conversions below are needed on one and redundant on the other.

func devOf(st *unix.Stat_t) uint64 {
	return uint64(st.Dev) //nolint:unconvert,gosec,nolintlint // int32 on Darwin, uint64 on Linux
}

func idOf(st *unix.Stat_t) fileID {
	return fileID{dev: devOf(st), ino: st.Ino}
}

func modeOf(st *unix.Stat_t) uint32 {
	return uint32(st.Mode) //nolint:unconvert,nolintlint // uint16 on Darwin, uint32 on Linux
}

func isDir(st *unix.Stat_t) bool {
	return modeOf(st)&unix.S_IFMT == unix.S_IFDIR
}

func isSymlink(st *unix.Stat_t) bool {
	return modeOf(st)&unix.S_IFMT == unix.S_IFLNK
}

func linksOf(st *unix.Stat_t) uint64 {
	return uint64(st.Nlink) //nolint:unconvert,nolintlint // uint16 on Darwin, uint64 or uint32 on Linux
}

func allocated(st *unix.Stat_t) int64 {
	return st.Blocks * blockSize
}

// typeOf maps the system file type onto the fs.FileMode type bits used
// by core.Stamp.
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

func stampOf(st *unix.Stat_t) core.Stamp {
	stamp := core.Stamp{Dev: devOf(st), Ino: st.Ino, Type: typeOf(st), Born: bornAt(st)}

	switch {
	case isDir(st):
		stamp.Modified = st.Mtim.Nano()
	case modeOf(st)&unix.S_IFMT == unix.S_IFREG:
		stamp.Modified, stamp.Size = st.Mtim.Nano(), st.Size
	}

	return stamp
}

// Stamp takes the identity of a path without following a final
// symbolic link. Scanners call it for every finding they report.
func Stamp(path string) (core.Stamp, error) {
	var st unix.Stat_t

	err := unix.Lstat(path, &st)
	if err != nil {
		return core.Stamp{}, classify(err)
	}

	return stampOf(&st), nil
}
