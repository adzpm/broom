package safedelete

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// pretendMounted makes the engine believe that the given directories
// are the roots of other filesystems.
func pretendMounted(t *testing.T, e *Engine, dirs ...string) {
	t.Helper()

	other := make(map[uint64]bool, len(dirs))

	for _, dir := range dirs {
		var st unix.Stat_t
		require.NoError(t, unix.Lstat(dir, &st))

		other[st.Ino] = true
	}

	e.device = func(st *unix.Stat_t) uint64 {
		if other[st.Ino] {
			return devOf(st) + 1
		}

		return devOf(st)
	}
}

func TestFilesystemBoundary(t *testing.T) {
	f := newFixture(t)

	t.Run("a mount point inside the entry stays with its content", func(t *testing.T) {
		dir := filepath.Join(f.root, "holds-a-mount")
		mount := filepath.Join(dir, "sub", "mnt")

		envtest.Write(t, filepath.Join(dir, "local"), 10)
		envtest.Write(t, filepath.Join(mount, "on-other-volume"), 10)

		it := f.item(dir)

		pretendMounted(t, f.engine, mount)

		results := f.run(it)

		assert.Equal(t, OutcomeFailed, results[0].Outcome)
		require.ErrorIs(t, results[0].Err, ErrCrossDevice)
		assert.NoFileExists(t, filepath.Join(dir, "local"))
		assert.FileExists(t, filepath.Join(mount, "on-other-volume"))
	})

	t.Run("an entry that is a mount point is refused", func(t *testing.T) {
		mount := filepath.Join(f.root, "is-a-mount")
		envtest.Write(t, filepath.Join(mount, "file"), 10)

		it := f.item(mount)

		pretendMounted(t, f.engine, mount)

		results := f.run(it)

		assert.Equal(t, OutcomeRefused, results[0].Outcome)
		require.ErrorIs(t, results[0].Err, ErrCrossDevice)
		assert.FileExists(t, filepath.Join(mount, "file"))
	})

	t.Run("an entry below a mount point is refused", func(t *testing.T) {
		mount := filepath.Join(f.root, "above-is-a-mount")
		file := filepath.Join(mount, "deep", "file")
		envtest.Write(t, file, 10)

		it := f.item(file)

		pretendMounted(t, f.engine, mount)

		results := f.run(it)

		assert.Equal(t, OutcomeRefused, results[0].Outcome)
		require.ErrorIs(t, results[0].Err, ErrCrossDevice)
		assert.FileExists(t, file)
	})

	t.Run("the Trash of another volume is not used for this one", func(t *testing.T) {
		file := filepath.Join(f.root, "to-trash")
		envtest.Write(t, file, 10)
		envtest.Mkdir(t, f.env.TrashDir())

		it := f.itemFor(f.rule, file, core.DisposalTrash)

		pretendMounted(t, f.engine, f.env.TrashDir())

		results := f.run(it)

		// The entry's own volume has its Trash outside the sandbox root,
		// which a sandbox never reaches. Nothing moves, nothing is lost.
		assert.Equal(t, OutcomeRefused, results[0].Outcome)
		require.ErrorIs(t, results[0].Err, ErrNoTrash)
		assert.FileExists(t, file)
	})
}

// TestRealMountPoint repeats the boundary check against a real second
// filesystem: a small disk image mounted inside the fixture.
func TestRealMountPoint(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("needs hdiutil")
	}

	if testing.Short() {
		t.Skip("mounts a disk image")
	}

	f := newFixture(t)

	dir := filepath.Join(f.root, "with-real-mount")
	mount := filepath.Join(dir, "mnt")
	image := filepath.Join(f.env.Root, "volume.dmg")

	envtest.Write(t, filepath.Join(dir, "local"), 10)
	envtest.Mkdir(t, mount)

	out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "create", "-size", "4m", "-fs", "HFS+",
		"-volname", "broomtest", image).CombinedOutput()
	if err != nil {
		t.Skipf("cannot create a disk image: %v: %s", err, out)
	}

	out, err = exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "attach", "-nobrowse",
		"-mountpoint", mount, image).CombinedOutput()
	if err != nil {
		t.Skipf("cannot mount a disk image: %v: %s", err, out)
	}

	t.Cleanup(func() {
		// The test's context is already canceled during cleanup.
		out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", mount).CombinedOutput()
		envtest.BusyDiag(t, "cleanup", out, err, true)
	})

	onVolume := filepath.Join(mount, "on-the-volume")
	require.NoError(t, os.WriteFile(onVolume, []byte("data"), 0o600))

	results := f.run(f.item(dir))

	assert.Equal(t, OutcomeFailed, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrCrossDevice)
	assert.NoFileExists(t, filepath.Join(dir, "local"))
	assert.FileExists(t, onVolume, "the mounted volume was entered")

	// An entry on the mounted volume, reached through a root on the
	// other side of the mount point, is refused outright.
	results = f.run(f.item(onVolume))
	require.ErrorIs(t, results[0].Err, ErrCrossDevice)
	assert.FileExists(t, onVolume)

	// A rule rooted on the volume itself may trash there, and the entry
	// goes to the volume's own Trash instead of crossing to the home's.
	rule := core.Rule{ID: "on-volume", Roots: []core.Root{{Path: mount}}}
	results = f.run(f.itemFor(rule, onVolume, core.DisposalTrash))

	require.NoError(t, results[0].Err)
	assert.Equal(t, OutcomeTrashed, results[0].Outcome)
	assert.Equal(t, filepath.Join(mount, ".Trashes", strconv.Itoa(os.Getuid()), "on-the-volume"), results[0].TrashPath)
	assert.FileExists(t, results[0].TrashPath)
	assert.NoFileExists(t, onVolume)
}
