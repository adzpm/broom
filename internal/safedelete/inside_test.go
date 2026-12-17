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

// These tests come from the independent review of the disk usage
// analyzer: a move to the Trash is one rename, and must not take along
// what the engine would never move on its own.

// planTrash asks the engine about moving path to the Trash.
func planTrash(f *fixture, rule core.Rule, path string) error {
	return f.engine.Plan([]Item{f.itemFor(rule, path, core.DisposalTrash)})[0].Err
}

func TestTrashRefusesAFolderHoldingAProtectedName(t *testing.T) {
	f, rule := trashFixture(t)
	envtest.Mkdir(t, f.env.TrashDir())

	for _, rel := range []string{
		"Pictures/2020/Family.photoslibrary/database/Photos.sqlite",
		"Archive/old/deeper/Music.musiclibrary/x",
		"External/Backups.backupdb/mac/x",
		"Images/disk.sparsebundle/bands/0",
	} {
		envtest.Write(t, f.env.HomePath(filepath.FromSlash(rel)), 100)
	}

	for folder, holds := range map[string]string{
		"Pictures/2020":      "2020/Family.photoslibrary",
		"Archive":            "Archive/old/deeper/Music.musiclibrary",
		"External":           "External/Backups.backupdb",
		"Images":             "Images/disk.sparsebundle",
		"Archive/old/deeper": "deeper/Music.musiclibrary",
	} {
		path := f.env.HomePath(filepath.FromSlash(folder))

		err := planTrash(f, rule, path)
		require.ErrorIs(t, err, ErrProtected, folder)
		assert.Contains(t, Explain(err), "it holds "+holds, "the reason names what is inside")

		results := f.run(f.itemFor(rule, path, core.DisposalTrash))
		assert.Equal(t, OutcomeRefused, results[0].Outcome, folder)
		assert.DirExists(t, path)
	}

	// A file next to the package, and a folder without one, still go.
	envtest.Write(t, f.env.HomePath("Pictures", "2020", "scan.jpg"), 100)
	require.NoError(t, planTrash(f, rule, f.env.HomePath("Pictures", "2020", "scan.jpg")))

	envtest.Write(t, f.env.HomePath("Pictures", "2021", "a.jpg"), 100)
	results := f.run(f.itemFor(rule, f.env.HomePath("Pictures", "2021"), core.DisposalTrash))
	assert.Equal(t, OutcomeTrashed, results[0].Outcome, "%v", results[0].Err)
}

func TestTrashRefusesAFolderItCannotLookThrough(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not stop root")
	}

	f, rule := trashFixture(t)
	envtest.Mkdir(t, f.env.TrashDir())

	locked := f.env.HomePath("Projects", "old", "locked")
	envtest.Write(t, filepath.Join(locked, "unknown"), 100)
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	err := planTrash(f, rule, f.env.HomePath("Projects", "old"))
	require.ErrorIs(t, err, ErrUnchecked)
	assert.Contains(t, Explain(err), "old/locked")
	assert.DirExists(t, locked)
}

func TestTrashRefusesAFolderWithAFilesystemInside(t *testing.T) {
	f, rule := trashFixture(t)
	envtest.Mkdir(t, f.env.TrashDir())

	dir := f.env.HomePath("work")
	mount := filepath.Join(dir, "sub", "mnt")
	envtest.Write(t, filepath.Join(mount, "on-the-volume"), 100)
	pretendMounted(t, f.engine, mount)

	err := planTrash(f, rule, dir)
	require.ErrorIs(t, err, ErrHoldsMount)
	assert.Contains(t, Explain(err), "work/sub/mnt")

	results := f.run(f.itemFor(rule, dir, core.DisposalTrash))
	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	assert.FileExists(t, filepath.Join(mount, "on-the-volume"))
}

func TestTrashRefusesWhatIsInTheTrashAlready(t *testing.T) {
	f, rule := trashFixture(t)

	envtest.Write(t, filepath.Join(f.env.TrashDir(), "old", "inner.bin"), 100)

	for _, path := range []string{
		filepath.Join(f.env.TrashDir(), "old"),
		filepath.Join(f.env.TrashDir(), "old", "inner.bin"),
	} {
		require.ErrorIs(t, planTrash(f, rule, path), ErrAlreadyTrashed, "the dry run says so: %s", path)

		results := f.run(f.itemFor(rule, path, core.DisposalTrash))
		assert.Equal(t, OutcomeRefused, results[0].Outcome)
	}

	assert.FileExists(t, filepath.Join(f.env.TrashDir(), "old", "inner.bin"), "not pulled out of its folder")
}

// mountAt mounts a fresh disk image with the given filesystem at mount.
func mountAt(t *testing.T, f *fixture, mount, fs string) {
	t.Helper()

	if runtime.GOOS != "darwin" || testing.Short() {
		t.Skip("mounts a disk image with hdiutil")
	}

	image := filepath.Join(f.env.Root, filepath.Base(mount)+".dmg")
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
		out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", mount).CombinedOutput()
		envtest.BusyDiag(t, "cleanup", out, err, true)
	})
}

func TestTrashRefusesAFolderWithARealVolumeInside(t *testing.T) {
	for _, fs := range []string{"HFS+", "APFS"} {
		t.Run(fs, func(t *testing.T) {
			f, rule := trashFixture(t)
			envtest.Mkdir(t, f.env.TrashDir())

			dir := f.env.HomePath("work")
			envtest.Write(t, filepath.Join(dir, "notes.txt"), 100)

			mount := filepath.Join(dir, "deeper", "mnt")
			mountAt(t, f, mount, fs)

			onVolume := filepath.Join(mount, "on-the-volume")
			envtest.Write(t, onVolume, 100)

			for _, path := range []string{dir, filepath.Join(dir, "deeper")} {
				err := planTrash(f, rule, path)
				require.ErrorIs(t, err, ErrHoldsMount, path)
				assert.Contains(t, Explain(err), "mnt")

				results := f.run(f.itemFor(rule, path, core.DisposalTrash))
				assert.Equal(t, OutcomeRefused, results[0].Outcome)
			}

			assert.FileExists(t, onVolume)
			assert.FileExists(t, filepath.Join(dir, "notes.txt"))

			// Next to the mount point, a sibling still goes.
			results := f.run(f.itemFor(rule, filepath.Join(dir, "notes.txt"), core.DisposalTrash))
			assert.Equal(t, OutcomeTrashed, results[0].Outcome, "%v", results[0].Err)
		})
	}
}

func TestTrashOnAVolumeRefusesItsOwnTrash(t *testing.T) {
	f := newFixture(t)
	mount, _ := volume(t, f, "HFS+")

	rule := core.Rule{ID: "on-volume", Disposal: core.DisposalTrash, Roots: []core.Root{{Path: mount}}}
	inTrash := filepath.Join(mount, ".Trashes", strconv.Itoa(os.Getuid()), "old", "x")
	envtest.Write(t, inTrash, 100)

	for _, path := range []string{inTrash, filepath.Dir(inTrash)} {
		require.ErrorIs(t, planTrash(f, rule, path), ErrAlreadyTrashed, path)
	}
}

// Only volumes known to rename without replacing get a Trash; the
// others are refused up front, before anything is made on them.
func TestTrashOnlyOnFilesystemsThatRenameSafely(t *testing.T) {
	f := newFixture(t)
	mount, _ := volume(t, f, "UDF")

	target := filepath.Join(mount, "data", "a.bin")
	if os.MkdirAll(filepath.Dir(target), 0o755) != nil || os.WriteFile(target, make([]byte, 100), 0o600) != nil {
		t.Skip("cannot write to the UDF volume")
	}

	rule := core.Rule{ID: "on-volume", Disposal: core.DisposalTrash, Roots: []core.Root{{Path: mount}}}

	require.ErrorIs(t, planTrash(f, rule, target), ErrNoTrash)

	results := f.run(f.itemFor(rule, target, core.DisposalTrash))
	assert.NotEqual(t, OutcomeTrashed, results[0].Outcome)
	assert.FileExists(t, target)
	assert.NoDirExists(t, filepath.Join(mount, ".Trashes"), "nothing was made on the volume")
}

// From the second round of the review: a protected folder or file
// reached under another name (a link elsewhere leads to it) is
// protected, and the folder around it does not go to the Trash.
func TestTrashRefusesAFolderHoldingWhatAProtectedLinkLeadsTo(t *testing.T) {
	f, rule := trashFixture(t)
	envtest.Mkdir(t, f.env.TrashDir())

	envtest.Write(t, f.env.HomePath("dotfiles", "ssh", "id_ed25519"), 100)
	envtest.Write(t, f.env.HomePath("dotfiles", "npmrc"), 100)
	envtest.Write(t, f.env.HomePath("dotfiles", "zshrc"), 100)
	envtest.Write(t, f.env.HomePath("Keep", "important", "x"), 100)
	envtest.Symlink(t, f.env.HomePath("dotfiles", "ssh"), f.env.HomePath(".ssh"))
	envtest.Symlink(t, f.env.HomePath("dotfiles", "npmrc"), f.env.HomePath(".npmrc"))
	envtest.Symlink(t, f.env.HomePath("Keep", "important"), f.env.HomePath("excluded-link"))

	f.engine = New(f.env, WithExclusions([]string{f.env.HomePath("excluded-link")}))
	f.engine.deny.refresh()

	err := planTrash(f, rule, f.env.HomePath("dotfiles"))
	require.ErrorIs(t, err, ErrProtected)
	assert.Contains(t, Explain(err), "it holds dotfiles/")
	assert.Contains(t, Explain(err), reasonCredentials)

	err = planTrash(f, rule, f.env.HomePath("Keep"))
	require.ErrorIs(t, err, ErrProtected, "an exclusion given through a link protects where it leads")
	assert.Contains(t, Explain(err), reasonExcluded)

	results := f.run(f.itemFor(rule, f.env.HomePath("dotfiles"), core.DisposalTrash))
	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	assert.FileExists(t, f.env.HomePath("dotfiles", "ssh", "id_ed25519"))

	// What the links do not lead to still goes.
	results = f.run(f.itemFor(rule, f.env.HomePath("dotfiles", "zshrc"), core.DisposalTrash))
	assert.Equal(t, OutcomeTrashed, results[0].Outcome, "%v", results[0].Err)
}

func TestTrashKnowsTheTrashInAnyLetterCase(t *testing.T) {
	f, rule := trashFixture(t)
	envtest.Write(t, filepath.Join(f.env.TrashDir(), "old", "inner.bin"), 100)

	lower := f.env.HomePath(".trash", "old", "inner.bin")

	a, errA := os.Stat(filepath.Join(f.env.TrashDir(), "old", "inner.bin"))
	b, errB := os.Stat(lower)

	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Skip("this volume tells letter case apart")
	}

	require.ErrorIs(t, planTrash(f, rule, lower), ErrAlreadyTrashed)
	require.ErrorIs(t, planTrash(f, rule, filepath.Dir(lower)), ErrAlreadyTrashed)
}

func TestTheLookThroughReportsProgressAndStops(t *testing.T) {
	f, rule := trashFixture(t)
	envtest.Mkdir(t, f.env.TrashDir())

	dir := f.env.HomePath("Many")
	for i := range 1500 {
		envtest.Write(t, filepath.Join(dir, strconv.Itoa(i/100), strconv.Itoa(i)), 1)
	}

	item := f.itemFor(rule, dir, core.DisposalTrash)

	seen := 0
	checks := f.engine.PlanWith(context.Background(), []Item{item}, func(n int) { seen = n })
	require.NoError(t, checks[0].Err)
	assert.Greater(t, seen, 1000, "progress counts the entries looked at")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	checks = f.engine.PlanWith(ctx, []Item{item, item}, nil)
	require.ErrorIs(t, checks[0].Err, context.Canceled)
	require.ErrorIs(t, checks[1].Err, context.Canceled)
	assert.Equal(t, "stopped before it was checked", Explain(checks[0].Err))

	// Execute stops the same way: the item is canceled, not moved.
	results, err := f.engine.Execute(ctx, []Item{item}, nil)
	require.NoError(t, err)
	assert.Equal(t, OutcomeCanceled, results[0].Outcome)
	assert.DirExists(t, dir)
}
