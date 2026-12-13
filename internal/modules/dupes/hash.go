package dupes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"sync"

	"golang.org/x/sys/unix"
)

const (
	// sumSize is the length of the hash of a whole file.
	sumSize = sha256.Size
	// sampleSum is the length of the hash of a sample.
	sampleSum = sha256.Size
	// sampleBlock is how much is read at the beginning, in the middle
	// and at the end of a file for the quick comparison.
	sampleBlock = 16 << 10
	// sampleBlocks is the number of such blocks.
	sampleBlocks = 3
	// chunk is how much of a file is read at a time.
	chunk = 1 << 20
)

// Reasons a file cannot be read as the file the scan saw.
var (
	// errNotRegular: the path is no longer a regular file. A symbolic
	// link in its place is never followed.
	errNotRegular = errors.New("not a regular file")
	// errOffline: the content is not on this Mac, and reading it would
	// download it.
	errOffline = errors.New("its content is not downloaded")
	// errMoved: the path holds another file, or one of another length,
	// than the scan saw.
	errMoved = errors.New("changed since the scan")
)

// chunks lends out read buffers, so that hashing many files does not
// allocate one each.
var chunks = sync.Pool{New: func() any {
	b := make([]byte, chunk)

	return &b
}}

// openFlags open a file for reading only, never through a symbolic
// link in the last component and never waiting on a pipe or a device
// that took the place of a file.
const openFlags = unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC

// open opens the file the scan saw at path: a regular file with that
// identity and length, whose content is on this Mac. The check is
// made first by name, so that a placeholder is never opened, and
// again on the descriptor, so that what is read is what was checked.
func open(path string, dev, ino uint64, size int64) (*os.File, error) {
	var st unix.Stat_t

	err := unix.Lstat(path, &st)
	if err == nil {
		err = sameFile(&st, dev, ino, size)
	}

	if err != nil {
		return nil, err
	}

	fd, err := unix.Open(path, openFlags, 0)
	if err != nil {
		return nil, err
	}

	f := os.NewFile(uintptr(fd), path)

	err = unix.Fstat(fd, &st)
	if err == nil {
		err = sameFile(&st, dev, ino, size)
	}

	if err != nil {
		_ = f.Close()

		return nil, err
	}

	return f, nil
}

// sameFile checks what a stat says against what the scan saw.
func sameFile(st *unix.Stat_t, dev, ino uint64, size int64) error {
	switch {
	case !regular(st):
		return errNotRegular
	case dataless(st):
		return errOffline
	case devOf(st) != dev || st.Ino != ino || st.Size != size:
		return errMoved
	default:
		return nil
	}
}

// sampled reports whether a file of that length is worth sampling:
// a short one is read whole just as fast.
func sampled(size int64) bool { return size > sampleBlocks*sampleBlock }

// sample hashes the beginning, the middle and the end of a file. Two
// files with different samples differ; two with the same sample may
// still differ, and are then read whole.
func sample(f *file) ([sampleSum]byte, error) {
	in, err := open(f.path, f.dev, f.ino, f.size)
	if err != nil {
		return [sampleSum]byte{}, err
	}

	defer func() { _ = in.Close() }()

	h := sha256.New()
	block := make([]byte, sampleBlock)

	for _, offset := range []int64{0, (f.size - sampleBlock) / 2, f.size - sampleBlock} {
		_, err := in.ReadAt(block, offset)
		if err != nil {
			return [sampleSum]byte{}, err
		}

		_, _ = h.Write(block)
	}

	return [sampleSum]byte(h.Sum(nil)), nil
}

// sum hashes a whole file with SHA-256. Every byte is read: the hash
// of a file that differs from another anywhere differs. read is told
// how many bytes went by, for progress.
func sum(ctx context.Context, f *file, read func(int64)) ([sumSize]byte, error) {
	in, err := open(f.path, f.dev, f.ino, f.size)
	if err != nil {
		return [sumSize]byte{}, err
	}

	defer func() { _ = in.Close() }()

	buf, _ := chunks.Get().(*[]byte)
	defer chunks.Put(buf)

	h := sha256.New()

	var total int64

	for {
		if ctx.Err() != nil {
			return [sumSize]byte{}, ctx.Err()
		}

		n, err := in.Read(*buf)
		_, _ = h.Write((*buf)[:n])
		total += int64(n)
		read(int64(n))

		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return [sumSize]byte{}, err
		}
	}

	// A file that grew or shrank while it was read is not the file
	// whose length put it in this group.
	if total != f.size {
		return [sumSize]byte{}, errMoved
	}

	return [sumSize]byte(h.Sum(nil)), nil
}

// identical compares two open files byte for byte, both expected to
// be size bytes long.
func identical(ctx context.Context, a, b io.Reader, size int64) (bool, error) {
	bufA, _ := chunks.Get().(*[]byte)
	defer chunks.Put(bufA)

	bufB, _ := chunks.Get().(*[]byte)
	defer chunks.Put(bufB)

	var total int64

	for {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}

		n, errA := io.ReadFull(a, *bufA)
		m, errB := io.ReadFull(b, *bufB)

		if n != m || !bytes.Equal((*bufA)[:n], (*bufB)[:m]) {
			return false, nil
		}

		total += int64(n)

		endA, endB := ended(errA), ended(errB)

		switch {
		case endA && endB:
			return total == size, nil
		case endA != endB:
			return false, nil
		case errA != nil:
			return false, errA
		case errB != nil:
			return false, errB
		}
	}
}

// ended reports whether a read reached the end of the file.
func ended(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
