package screens

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func held(t *testing.T, path string) int64 {
	t.Helper()

	info, err := os.Stat(path)
	require.NoError(t, err)

	st, ok := info.Sys().(*syscall.Stat_t)
	require.True(t, ok)

	return st.Blocks * blockSize
}

// A file that holds more room than it needs (APFS reserves ahead while
// the disk is busy) is written again in one piece, and is itself again
// in everything else.
func TestAFileThatHoldsMoreThanItNeedsIsTrimmed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.bin")

	// 23.4 MB written into 24 MB that were reserved: the megabyte of
	// slack a busy disk leaves.
	file, err := os.Create(path)
	require.NoError(t, err)

	reserve := unix.Fstore_t{Flags: unix.F_ALLOCATEALL, Posmode: unix.F_PEOFPOSMODE, Length: 24 << 20}
	require.NoError(t, unix.FcntlFstore(file.Fd(), unix.F_PREALLOCATE, &reserve))

	data := make([]byte, 24_576_000)
	for i := range data {
		data[i] = byte(i * 7)
	}

	_, err = file.Write(data)
	require.NoError(t, err)
	require.NoError(t, file.Close())

	require.NoError(t, unix.Setxattr(path, "com.apple.lastuseddate#PS", []byte("tag"), 0))

	old := time.Date(2020, time.January, 15, 12, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(path, old, old))
	require.NoError(t, os.Chmod(path, 0o444))

	if held(t, path) <= int64(len(data)) {
		t.Skip("this disk reserved nothing ahead")
	}

	require.NoError(t, trimAllocation(dir))

	assert.Equal(t, int64(len(data)), held(t, path), "it holds what it needs")

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, data, got)

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o444), info.Mode().Perm(), "still read-only")
	assert.True(t, info.ModTime().Equal(old), "still from 2020")

	tag := make([]byte, 16)
	n, err := unix.Getxattr(path, "com.apple.lastuseddate#PS", tag)
	require.NoError(t, err)
	assert.Equal(t, "tag", string(tag[:n]))
}
