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

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// These tests run against a real second filesystem: a small disk image
// created inside the test's temporary directory, mounted there without
// administrator rights, and detached afterwards. They come from the
// independent review of the deletion path.

// volume mounts a fresh disk image with the given filesystem at
// <fixture root>/Volumes/ext and returns the mount point and the image.
func volume(t *testing.T, f *fixture, fs string) (string, string) {
	t.Helper()

	if runtime.GOOS != "darwin" || testing.Short() {
		t.Skip("mounts a disk image with hdiutil")
	}

	mount := filepath.Join(f.env.Root, "Volumes", "ext")
	image := filepath.Join(f.env.Root, "volume.dmg")

	envtest.Mkdir(t, mount)

	out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "create", "-size", "40m", "-fs", fs,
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

	return mount, image
}

// remount detaches the volume and attaches it again with other options.
func remount(t *testing.T, mount, image string, options ...string) {
	t.Helper()

	// Also runs during cleanup, when the test's own context is done.
	ctx := context.Background()

	out, err := exec.CommandContext(ctx, "/usr/bin/hdiutil", "detach", "-force", mount).CombinedOutput()
	envtest.BusyDiag(t, "remount", out, err, true)
	require.NoError(t, err, string(out))

	args := append([]string{"attach", "-nobrowse", "-mountpoint", mount}, options...)

	out, err = exec.CommandContext(ctx, "/usr/bin/hdiutil", append(args, image)...).CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestVolumeTrash(t *testing.T) {
	f := newFixture(t)
	mount, image := volume(t, f, "HFS+")
	uid := strconv.Itoa(os.Getuid())

	rule := core.Rule{ID: "on-volume", Disposal: core.DisposalTrash, Roots: []core.Root{{Path: mount}}}
	shared := filepath.Join(mount, ".Trashes")
	mine := filepath.Join(shared, uid)

	// reset empties the Trash of the test volume between cases.
	reset := func(t *testing.T) {
		t.Helper()

		_ = os.Chmod(shared, 0o700)
		_ = os.Chmod(mine, 0o700)

		require.NoError(t, os.RemoveAll(shared))
	}

	t.Run("created private, nothing copied across volumes", func(t *testing.T) {
		reset(t)

		file := filepath.Join(mount, "data", "a.bin")
		envtest.Write(t, file, 8192)

		it := f.itemFor(rule, file, core.DisposalTrash)

		require.NoError(t, f.engine.Plan([]Item{it})[0].Err)
		assert.NoDirExists(t, shared, "a dry run creates nothing on the volume")

		results := f.run(it)
		require.NoError(t, results[0].Err)
		assert.Equal(t, filepath.Join(mine, "a.bin"), results[0].TrashPath)

		entries, _ := os.ReadDir(f.env.TrashDir())
		assert.Empty(t, entries, "the home Trash is on another volume and received nothing")

		for path, want := range map[string]os.FileMode{shared: 0o333, mine: 0o700} {
			info, err := os.Lstat(path)
			require.NoError(t, err)
			assert.Equal(t, want, info.Mode().Perm(), path)
		}

		info, err := os.Lstat(shared)
		require.NoError(t, err)
		assert.NotZero(t, info.Mode()&os.ModeSticky, ".Trashes is sticky")
	})

	t.Run("a name taken in the volume Trash is never replaced", func(t *testing.T) {
		reset(t)

		envtest.Mkdir(t, mine)
		require.NoError(t, os.WriteFile(filepath.Join(mine, "a.bin"), []byte("first"), 0o600))

		file := filepath.Join(mount, "data", "a.bin")
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
		require.NoError(t, os.WriteFile(file, []byte("second"), 0o600))

		results := f.run(f.itemFor(rule, file, core.DisposalTrash))
		require.NoError(t, results[0].Err)
		assert.Equal(t, filepath.Join(mine, "a 15.04.05.bin"), results[0].TrashPath)

		first, err := os.ReadFile(filepath.Join(mine, "a.bin"))
		require.NoError(t, err)
		assert.Equal(t, "first", string(first))
	})

	t.Run("a directory name taken by a directory that is not empty", func(t *testing.T) {
		reset(t)

		envtest.Write(t, filepath.Join(mine, "folder", "old"), 10)
		envtest.Write(t, filepath.Join(mount, "data", "folder", "new"), 10)

		results := f.run(f.itemFor(rule, filepath.Join(mount, "data", "folder"), core.DisposalTrash))
		require.NoError(t, results[0].Err)
		assert.Equal(t, filepath.Join(mine, "folder 15.04.05"), results[0].TrashPath)
		assert.FileExists(t, filepath.Join(mine, "folder", "old"))
		assert.FileExists(t, filepath.Join(mine, "folder 15.04.05", "new"))
	})

	t.Run("a .Trashes that is a link leads nowhere", func(t *testing.T) {
		reset(t)

		elsewhere := filepath.Join(f.env.Root, "elsewhere")
		envtest.Mkdir(t, elsewhere)
		require.NoError(t, os.Symlink(elsewhere, shared))

		file := filepath.Join(mount, "data", "b.bin")
		envtest.Write(t, file, 10)

		it := f.itemFor(rule, file, core.DisposalTrash)
		require.ErrorIs(t, f.engine.Plan([]Item{it})[0].Err, ErrNoTrash)

		results := f.run(it)
		require.ErrorIs(t, results[0].Err, ErrNoTrash)
		assert.FileExists(t, file)

		entries, err := os.ReadDir(elsewhere)
		require.NoError(t, err)
		assert.Empty(t, entries)

		require.NoError(t, os.Remove(shared))
	})

	t.Run("a per-user folder that is a link leads nowhere", func(t *testing.T) {
		reset(t)

		elsewhere := filepath.Join(f.env.Root, "elsewhere2")
		envtest.Mkdir(t, elsewhere)
		envtest.Mkdir(t, shared)
		require.NoError(t, os.Symlink(elsewhere, mine))

		file := filepath.Join(mount, "data", "c.bin")
		envtest.Write(t, file, 10)

		results := f.run(f.itemFor(rule, file, core.DisposalTrash))
		require.ErrorIs(t, results[0].Err, ErrNoTrash)
		assert.FileExists(t, file)

		require.NoError(t, os.Remove(mine))
	})

	t.Run("a Trash that cannot be written keeps the entry, and the dry run says so", func(t *testing.T) {
		reset(t)

		envtest.Mkdir(t, mine)
		require.NoError(t, os.Chmod(mine, 0o500))

		file := filepath.Join(mount, "data", "d.bin")
		envtest.Write(t, file, 10)

		it := f.itemFor(rule, file, core.DisposalTrash)
		require.ErrorIs(t, f.engine.Plan([]Item{it})[0].Err, ErrNoAccess)

		results := f.run(it)
		assert.Equal(t, OutcomeFailed, results[0].Outcome)
		require.ErrorIs(t, results[0].Err, ErrNoAccess)
		assert.FileExists(t, file, "never a fallback to removal")
	})

	t.Run("a read-only volume: the dry run and the real run agree", func(t *testing.T) {
		reset(t)

		file := filepath.Join(mount, "data", "e.bin")
		envtest.Write(t, file, 10)

		remount(t, mount, image, "-readonly")
		t.Cleanup(func() { remount(t, mount, image) })

		// Stamped after the remount, as a scan of the read-only volume
		// would: the device number of a volume attached again can differ
		// (another test attaching an image meanwhile is enough).
		trashed := f.itemFor(rule, file, core.DisposalTrash)

		removal := core.Rule{ID: "on-volume-permanent", Roots: []core.Root{{Path: mount}}}
		removed := f.itemFor(removal, file, core.DisposalPermanent)

		for _, it := range []Item{trashed, removed} {
			planned := f.engine.Plan([]Item{it})[0].Err
			require.ErrorIs(t, planned, ErrNoAccess, "the dry run knows nothing can leave a read-only volume")

			results := f.run(it)
			require.ErrorIs(t, results[0].Err, ErrNoAccess)
		}

		assert.FileExists(t, file)
	})
}

// A volume whose filesystem cannot rename without replacing (ExFAT,
// the usual format of memory cards and USB sticks) has no Trash the
// engine will use. The dry run says so up front, and nothing is
// removed in its place.
func TestVolumeWithoutExclusiveRenameHasNoTrash(t *testing.T) {
	f := newFixture(t)
	mount, _ := volume(t, f, "ExFAT")

	file := filepath.Join(mount, "data", "a.bin")
	envtest.Write(t, file, 8192)

	rule := core.Rule{ID: "on-volume", Disposal: core.DisposalTrash, Roots: []core.Root{{Path: mount}}}
	it := f.itemFor(rule, file, core.DisposalTrash)

	require.ErrorIs(t, f.engine.Plan([]Item{it})[0].Err, ErrNoTrash)

	results := f.run(it)
	require.ErrorIs(t, results[0].Err, ErrNoTrash)
	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	assert.FileExists(t, file)
	assert.NoDirExists(t, filepath.Join(mount, ".Trashes"))
}

// A permanent removal takes a link to a mounted volume as a link: the
// link goes, the volume and everything on it stay.
func TestLinkToAVolumeIsRemovedAsALink(t *testing.T) {
	f := newFixture(t)

	dir := filepath.Join(f.root, "com.example.mounter")
	envtest.Write(t, filepath.Join(dir, "local.bin"), 10)

	mount, _ := volume(t, f, "HFS+")

	require.NoError(t, os.Symlink(mount, filepath.Join(dir, "mnt")))
	envtest.Write(t, filepath.Join(mount, "precious", "doc.txt"), 10)

	results := f.run(f.item(dir))
	require.NoError(t, results[0].Err)
	assert.Equal(t, OutcomeRemoved, results[0].Outcome)
	assert.FileExists(t, filepath.Join(mount, "precious", "doc.txt"))
}
