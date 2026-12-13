package large

import (
	"time"

	"golang.org/x/sys/unix"
)

func modTime(st *unix.Stat_t) time.Time { return time.Unix(st.Mtim.Unix()) }

func changeTime(st *unix.Stat_t) time.Time { return time.Unix(st.Ctim.Unix()) }

func devOf(st *unix.Stat_t) uint64 { return st.Dev }

func linksOf(st *unix.Stat_t) uint64 {
	return uint64(st.Nlink) //nolint:unconvert,nolintlint // uint16 on Darwin, uint64 or uint32 on Linux
}

// dataless is a macOS notion; Linux has no cloud placeholders.
func dataless(*unix.Stat_t) bool { return false }

// lastOpened is a macOS notion.
func lastOpened(string) (time.Time, bool) { return time.Time{}, false }

// bundleBit is a macOS notion.
func bundleBit(string) bool { return false }
