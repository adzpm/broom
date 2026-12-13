package cli

import (
	"io/fs"
	"syscall"
	"time"
)

// atime is when a file was last read, as the system has it.
func atime(info fs.FileInfo) time.Time {
	st, _ := info.Sys().(*syscall.Stat_t)

	return time.Unix(st.Atimespec.Unix())
}
