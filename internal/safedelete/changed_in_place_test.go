package safedelete

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// A file written to since the scan is not what the user saw: its size
// or its modification time differs, and it stays.
func TestFileChangedInPlaceAfterTheScan(t *testing.T) {
	cases := map[string]func(t *testing.T, path string){
		"appended to": func(t *testing.T, path string) {
			t.Helper()

			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			require.NoError(t, err)

			_, err = f.WriteString("more")
			require.NoError(t, err)
			require.NoError(t, f.Close())
		},
		"same size, written later": func(t *testing.T, path string) {
			t.Helper()
			require.NoError(t, os.WriteFile(path, make([]byte, 10), 0o644))

			later := time.Now().Add(time.Hour)
			require.NoError(t, os.Chtimes(path, later, later))
		},
		"written, time put back": func(t *testing.T, path string) {
			t.Helper()

			st, err := os.Stat(path)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, make([]byte, 20), 0o644))
			require.NoError(t, os.Chtimes(path, st.ModTime(), st.ModTime()))
		},
	}

	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)

			path := filepath.Join(f.root, "file.bin")
			envtest.Write(t, path, 10)

			it := f.itemFor(core.Rule{ID: "files", Roots: []core.Root{{Path: f.root}}}, path, core.DisposalPermanent)
			assert.NotZero(t, it.Finding.Stamp.Modified)
			assert.Equal(t, int64(10), it.Finding.Stamp.Size)

			change(t, path)

			results := f.run(it)
			require.ErrorIs(t, results[0].Err, ErrChanged)
			assert.FileExists(t, path)
		})
	}
}

// What a stamp holds besides the identity: the modification time of a
// directory or a file, the size of a file only.
func TestStampOfEachKind(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	link := filepath.Join(dir, "l")

	envtest.Write(t, file, 123)
	envtest.Symlink(t, file, link)

	s, err := Stamp(file)
	require.NoError(t, err)
	assert.Equal(t, int64(123), s.Size)
	assert.NotZero(t, s.Modified)

	s, err = Stamp(dir)
	require.NoError(t, err)
	assert.Zero(t, s.Size)
	assert.NotZero(t, s.Modified)

	s, err = Stamp(link)
	require.NoError(t, err)
	assert.Zero(t, s.Size)
	assert.Zero(t, s.Modified)
}
