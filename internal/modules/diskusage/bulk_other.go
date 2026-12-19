//go:build !darwin

package diskusage

import (
	"errors"

	"golang.org/x/sys/unix"
)

// errBulkUnsupported: only macOS lists a folder with the attributes of
// its entries in one call; elsewhere each entry is examined on its own.
var errBulkUnsupported = errors.New("getattrlistbulk is not supported here")

// listsInBulk reports whether the folders of the filesystem of path
// are listed in bulk: never here.
func listsInBulk(string) bool { return false }

// bulkBufSize is the buffer of a bulk listing: none here.
const bulkBufSize = 0

func readBulk(int, []byte, func(name []byte, st *unix.Stat_t, full bool)) error {
	return errBulkUnsupported
}

// entryStat would keep what a bulk listing gave: nothing here.
type entryStat struct{}

func (*entryStat) set(*unix.Stat_t)  {}
func (*entryStat) stat(*unix.Stat_t) {}
