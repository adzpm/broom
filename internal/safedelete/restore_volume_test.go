package safedelete

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// These tests put entries back on a real second filesystem: a disk
// image mounted inside the test's temporary directory (see volume).

// volumeFixture is an undo fixture with a mounted volume and a rule
// that trashes what is on it.
func volumeFixture(t *testing.T, fs string) (*undoFixture, string, string) {
	t.Helper()

	u := newUndoFixture(t)
	mount, image := volume(t, u.fixture, fs)

	u.trashRule = core.Rule{ID: "on-volume", Disposal: core.DisposalTrash, Roots: []core.Root{{Path: mount}}}

	return u, mount, image
}

func detach(t *testing.T, mount string) {
	t.Helper()

	out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", mount).CombinedOutput()
	envtest.BusyDiag(t, "detach", out, err, true)
	require.NoError(t, err, string(out))
}

func attach(t *testing.T, mount, image string) {
	t.Helper()

	out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "attach", "-nobrowse",
		"-mountpoint", mount, image).CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestRestoreOnAnotherVolume(t *testing.T) {
	for _, fs := range []string{"HFS+", "APFS"} {
		t.Run(fs, func(t *testing.T) {
			u, mount, image := volumeFixture(t, fs)

			file := filepath.Join(mount, "data", "a.bin")
			write(t, file, "on the volume")

			entry := u.trash(file)
			require.Equal(t, filepath.Join(mount, ".Trashes", strconv.Itoa(os.Getuid()), "a.bin"), entry.TrashPath)

			// Taken off and put on again: the device number of the volume
			// may differ now, the inode and the creation time do not.
			detach(t, mount)

			res := u.both(ErrNotMounted, RestoreItem{Entry: entry})
			assert.Equal(t, RestoreRefused, res.Outcome)
			assert.Equal(t, "its volume is not mounted", Explain(res.Err))

			require.NoError(t, os.Remove(mount))
			u.both(ErrNotMounted, RestoreItem{Entry: entry})

			envtest.Mkdir(t, mount)
			attach(t, mount, image)

			res = u.both(nil, RestoreItem{Entry: entry})
			assert.Equal(t, file, res.Dest)
			assert.Equal(t, "on the volume", read(t, file))

			entries, err := os.ReadDir(u.env.TrashDir())
			if err == nil {
				assert.Empty(t, entries, "the home Trash had no part in it")
			}
		})
	}
}

func TestRestoreStaysOnTheVolumeOfTheEntry(t *testing.T) {
	u, mount, image := volumeFixture(t, "HFS+")

	folder := filepath.Join(mount, "data")
	file := filepath.Join(folder, "a.bin")

	t.Run("a folder that is gone is not made again outside the home", func(t *testing.T) {
		write(t, file, "x")

		entry := u.trash(file)

		require.NoError(t, os.RemoveAll(folder))

		u.both(ErrNoParent, RestoreItem{Entry: entry})
		assert.NoDirExists(t, folder)

		envtest.Mkdir(t, folder)
		u.both(nil, RestoreItem{Entry: entry})
		assert.Equal(t, "x", read(t, file))
	})

	t.Run("a name that is taken on the volume", func(t *testing.T) {
		entry := u.trash(file)

		write(t, file, "new")

		u.both(ErrOccupied, RestoreItem{Entry: entry})

		res := u.both(nil, RestoreItem{Entry: entry, KeepBoth: true})
		assert.Equal(t, filepath.Join(folder, "a 2.bin"), res.Dest)
		assert.Equal(t, "x", read(t, res.Dest))
		assert.Equal(t, "new", read(t, file))
	})

	t.Run("an entry never changes volumes", func(t *testing.T) {
		entry := u.trash(file)

		// The log is made to say that the entry came from the home.
		target := u.env.HomePath("Documents", "a.bin")
		envtest.Mkdir(t, filepath.Dir(target))

		data, err := os.ReadFile(LogPath(u.env))
		require.NoError(t, err)

		forged := strings.ReplaceAll(string(data), `"path":"`+file+`"`, `"path":"`+target+`"`)
		require.NoError(t, os.WriteFile(LogPath(u.env), []byte(forged), 0o600))

		res := u.both(ErrCrossDevice, RestoreItem{Entry: u.newest()})
		assert.Equal(t, RestoreRefused, res.Outcome)
		assert.False(t, envtest.Exists(t, target))
		assert.Equal(t, "new", read(t, entry.TrashPath))

		require.NoError(t, os.WriteFile(LogPath(u.env), data, 0o600))
	})

	t.Run("the volume is mounted somewhere else", func(t *testing.T) {
		entry := u.newest()

		elsewhere := filepath.Join(u.env.Root, "Volumes", "other")
		envtest.Mkdir(t, elsewhere)

		detach(t, mount)
		attach(t, elsewhere, image)
		t.Cleanup(func() {
			out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", elsewhere).CombinedOutput()
			envtest.BusyDiag(t, "cleanup elsewhere", out, err, true)
		})

		u.both(ErrNotMounted, RestoreItem{Entry: entry})

		detach(t, elsewhere)
		attach(t, mount, image)
	})

	t.Run("a read-only volume: the dry run and the real run agree", func(t *testing.T) {
		entry := u.newest()

		remount(t, mount, image, "-readonly")
		t.Cleanup(func() { remount(t, mount, image) })

		res := u.both(ErrNoAccess, RestoreItem{Entry: entry})
		assert.Equal(t, RestoreFailed, res.Outcome)
		assert.False(t, envtest.Exists(t, file))
	})
}

// On a case-sensitive volume two entries whose names differ only in
// letter case do not collide, and the dry run does not say they do.
func TestRestorePlanOnACaseSensitiveVolume(t *testing.T) {
	u, mount, _ := volumeFixture(t, "Case-sensitive APFS")

	lower := filepath.Join(mount, "data", "readme.txt")
	upper := filepath.Join(mount, "data", "README.txt")

	write(t, lower, "lower")
	write(t, upper, "upper")
	require.Equal(t, "lower", read(t, lower), "the volume tells the two names apart")

	u.run(
		u.itemFor(u.trashRule, lower, core.DisposalTrash),
		u.itemFor(u.trashRule, upper, core.DisposalTrash),
	)

	run := u.history().Runs[0]
	require.Len(t, run.Trashed, 2)

	checks, _ := u.agree(items(false, run.Trashed[0], run.Trashed[1]))
	require.NoError(t, checks[0].Err)
	require.NoError(t, checks[1].Err)

	assert.Equal(t, "lower", read(t, lower))
	assert.Equal(t, "upper", read(t, upper))
}
