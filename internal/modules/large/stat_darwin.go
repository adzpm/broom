package large

import (
	"encoding/binary"
	"time"

	"golang.org/x/sys/unix"
)

// lastUsedAttr is where macOS records when a file was last opened in
// Finder or an application; Spotlight's kMDItemLastUsedDate comes from it.
const lastUsedAttr = "com.apple.lastuseddate#PS"

// finderInfoAttr holds the Finder flags of a folder.
const finderInfoAttr = "com.apple.FinderInfo"

func modTime(st *unix.Stat_t) time.Time { return time.Unix(st.Mtim.Unix()) }

func changeTime(st *unix.Stat_t) time.Time { return time.Unix(st.Ctim.Unix()) }

func devOf(st *unix.Stat_t) uint64 { return uint64(st.Dev) } //nolint:gosec // device numbers are not negative

func linksOf(st *unix.Stat_t) uint64 {
	return uint64(st.Nlink) //nolint:unconvert,nolintlint // uint16 on Darwin, uint64 or uint32 on Linux
}

// dataless reports whether an entry's content lives only in the cloud
// (an iCloud placeholder): it occupies nothing here, and reading it
// would download it.
func dataless(st *unix.Stat_t) bool { return st.Flags&unix.SF_DATALESS != 0 }

// lastOpened reads the date macOS recorded when the file was last
// opened, without following a symbolic link and without opening it.
func lastOpened(path string) (time.Time, bool) {
	const size = 16 // struct timespec: seconds and nanoseconds

	buf := make([]byte, size)

	n, err := unix.Lgetxattr(path, lastUsedAttr, buf)
	if err != nil || n < size {
		return time.Time{}, false
	}

	sec := int64(binary.LittleEndian.Uint64(buf[:8]))  //nolint:gosec // a timestamp
	nsec := int64(binary.LittleEndian.Uint64(buf[8:])) //nolint:gosec // a timestamp

	return time.Unix(sec, nsec), true
}

// bundleBit reports whether Finder shows a folder as a single item (a
// package), by the "has bundle" Finder flag.
func bundleBit(path string) bool {
	const (
		size      = 32     // FinderInfo
		flags     = 8      // offset of the Finder flags of a folder
		hasBundle = 0x2000 // kHasBundle
	)

	buf := make([]byte, size)

	n, err := unix.Lgetxattr(path, finderInfoAttr, buf)
	if err != nil || n < flags+2 {
		return false
	}

	return binary.BigEndian.Uint16(buf[flags:flags+2])&hasBundle != 0
}
