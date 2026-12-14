package screens

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// blockSize is the size of the unit of st_blocks.
const (
	blockSize = 512
	pageSize  = 4096
)

// trimAllocation gives every file the room it needs and no more. The
// size broom shows for a file is what the disk holds for it, and APFS
// holds more than the file when the file was written in many small
// pieces while the disk was busy (it reserves ahead, a megabyte at a
// time: a file of 23.4 MB holds 24 MB): the same sandbox would then
// come out a few megabytes larger on one machine, or in one run, than
// in another. A file that holds more is written again in one piece,
// which holds what it needs; its inode, names, attributes and times stay.
func trimAllocation(root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return nil
		}

		if st.Blocks*blockSize <= roomFor(info.Size()) {
			return nil
		}

		return writeAgain(path, info, st)
	})
}

// writeAgain writes a file again in one piece.
func writeAgain(path string, info fs.FileInfo, st *syscall.Stat_t) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	if mode := info.Mode().Perm(); mode&0o200 == 0 {
		if err := os.Chmod(path, mode|0o200); err != nil {
			return err
		}

		defer func() { _ = os.Chmod(path, mode) }()
	}

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}

	if _, err := file.Write(data); err != nil {
		_ = file.Close()

		return err
	}

	if err := file.Close(); err != nil {
		return err
	}

	if err := os.Chtimes(path, time.Unix(st.Atimespec.Unix()), info.ModTime()); err != nil {
		return err
	}

	again, err := os.Lstat(path)
	if err != nil {
		return err
	}

	if held, ok := again.Sys().(*syscall.Stat_t); ok && held.Blocks*blockSize > roomFor(info.Size()) {
		return fmt.Errorf("%w: %s", ErrAllocation, path)
	}

	return nil
}

// roomFor is the room a file of a size needs: whole pages.
func roomFor(size int64) int64 { return (size + pageSize - 1) / pageSize * pageSize }

// ErrAllocation is returned when a file holds more room than it needs
// and cannot be made to hold less.
var ErrAllocation = errors.New("the disk holds more for a file than it needs")
