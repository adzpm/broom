package safedelete

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// TestDryRunRefusesWhatIsLockedInFinder: a file the user locked
// (Finder: Get Info, Locked; people lock a preferences file to keep an
// application from rewriting it) does not move, for anyone. The dry
// run says so, as the real run does.
func TestDryRunRefusesWhatIsLockedInFinder(t *testing.T) {
	f := newFixture(t)
	prefs := f.env.HomePath("Library", "Preferences")

	rule := func(name string) core.Rule {
		return core.Rule{
			ID: "prefs", Disposal: core.DisposalTrash,
			Roots: []core.Root{{Path: prefs, Entries: []string{name}}},
		}
	}

	lock := func(path string) {
		require.NoError(t, unix.Chflags(path, unix.UF_IMMUTABLE))
		t.Cleanup(func() { _ = unix.Chflags(path, 0) })
	}

	t.Run("a locked file", func(t *testing.T) {
		locked := filepath.Join(prefs, "com.example.editor.plist")
		envtest.Write(t, locked, 10)
		lock(locked)

		assert.True(t, Locked(locked))

		item := f.itemFor(rule("com.example.editor.plist"), locked, core.DisposalTrash)

		dry := f.engine.Plan([]Item{item})[0].Err
		require.ErrorIs(t, dry, ErrNotMovable)
		assert.Equal(t, "cannot be moved: it is locked (Finder: Get Info, Locked)", Explain(dry))

		actual := f.run(item)[0]
		assert.Equal(t, OutcomeRefused, actual.Outcome)
		require.ErrorIs(t, actual.Err, ErrNotMovable)
		assert.True(t, envtest.Exists(t, locked))
	})

	t.Run("a locked folder", func(t *testing.T) {
		locked := filepath.Join(prefs, "com.example.folder")
		envtest.Write(t, filepath.Join(locked, "data"), 10)
		lock(locked)

		item := f.itemFor(rule("com.example.folder"), locked, core.DisposalTrash)

		require.ErrorIs(t, f.engine.Plan([]Item{item})[0].Err, ErrNotMovable)
		assert.Equal(t, OutcomeRefused, f.run(item)[0].Outcome)
	})

	t.Run("a file in a locked folder", func(t *testing.T) {
		dir := f.env.HomePath("Library", "HTTPStorages")
		file := filepath.Join(dir, "com.example.editor.binarycookies")
		envtest.Write(t, file, 10)
		lock(dir)

		item := f.itemFor(core.Rule{
			ID: "storages", Disposal: core.DisposalTrash,
			Roots: []core.Root{{Path: dir, Entries: []string{"com.example.editor.binarycookies"}}},
		}, file, core.DisposalTrash)

		dry := f.engine.Plan([]Item{item})[0].Err
		require.ErrorIs(t, dry, ErrNotMovable)
		assert.Equal(t, "cannot be moved: its folder is locked (Finder: Get Info, Locked)", Explain(dry))
		assert.Equal(t, OutcomeRefused, f.run(item)[0].Outcome)
		assert.True(t, envtest.Exists(t, file))
	})

	t.Run("what is not locked moves", func(t *testing.T) {
		free := filepath.Join(prefs, "com.example.free.plist")
		envtest.Write(t, free, 10)

		assert.False(t, Locked(free))
		assert.False(t, Locked(filepath.Join(prefs, "missing.plist")))

		item := f.itemFor(rule("com.example.free.plist"), free, core.DisposalTrash)
		require.NoError(t, f.engine.Plan([]Item{item})[0].Err)
		assert.Equal(t, OutcomeTrashed, f.run(item)[0].Outcome)
	})
}

// A link into a protected tree is refused however the target is
// spelled: letter case, a detour through /var, ".." through a link.
func TestLinkIntoAProtectedTreeHoweverItIsSpelled(t *testing.T) {
	f := newFixture(t)
	apps := f.env.SysPath("Applications")

	envtest.Write(t, f.env.SysPath("System", "Applications", "Safari.app", "Contents", "Info.plist"), 10)
	envtest.Write(t, f.env.SysPath("private", "var", "db", "receipts", "x"), 10)
	envtest.Symlink(t, "private/var", f.env.SysPath("var"))
	envtest.Mkdir(t, apps)

	// Letter case; through the /var link; ".." after a link, which a
	// lexical clean-up gets wrong.
	envtest.Symlink(t, f.env.SysPath("SYSTEM", "applications", "safari.app"), filepath.Join(apps, "Case.app"))
	envtest.Symlink(t, f.env.SysPath("var", "db", "receipts"), filepath.Join(apps, "Var.app"))
	envtest.Symlink(t, f.env.SysPath("var", "..", "var", "db"), filepath.Join(apps, "Dots.app"))

	f.engine.deny.refresh()

	for _, name := range []string{"Case.app", "Var.app", "Dots.app"} {
		item := f.itemFor(appsRule(f, name), filepath.Join(apps, name), core.DisposalTrash)

		require.ErrorIs(t, f.engine.Plan([]Item{item})[0].Err, ErrProtected, name)
		assert.Equal(t, OutcomeRefused, f.run(item)[0].Outcome, name)
		assert.True(t, envtest.Exists(t, filepath.Join(apps, name)), name)
	}
}

// A locked file inside an entry removed for good stays, and the result
// (and so the removal log) says why: it is locked, not "no access".
func TestALockedFileStaysAsLocked(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.root, "with-locked")
	file := filepath.Join(dir, "kept")

	envtest.Write(t, filepath.Join(dir, "free"), 10)
	envtest.Write(t, file, 10)
	require.NoError(t, unix.Chflags(file, unix.UF_IMMUTABLE))
	t.Cleanup(func() { _ = unix.Chflags(file, 0) })

	results := f.run(f.item(dir))

	assert.Equal(t, OutcomeFailed, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrLocked)
	require.ErrorIs(t, results[0].Err, ErrNoAccess, "the system refused, as before")
	require.Len(t, results[0].Left, 1)
	assert.Equal(t, Left{Path: "kept", Reason: "locked"}, results[0].Left[0])
	assert.FileExists(t, file)
	assert.NoFileExists(t, filepath.Join(dir, "free"))
}

// sunlnk (SF_NOUNLINK) keeps an entry itself in place and not what a
// folder holds: /Applications carries it, and its applications move.
func TestSunlnkPinsTheEntryNotWhatItHolds(t *testing.T) {
	st := unix.Stat_t{Flags: unix.SF_NOUNLINK}
	assert.True(t, locked(&st))
	assert.False(t, lockedFolder(&st))

	st.Flags = unix.UF_IMMUTABLE
	assert.True(t, locked(&st))
	assert.True(t, lockedFolder(&st))
}

// moveLock is the part of checkMove that reads flags: the same answers
// for every combination of the entry's flags and its folder's as the
// checks it replaced (locked(entry), then lockedFolder(parent)). The
// expected answers are spelled out here, not taken from the code.
func TestMoveLock(t *testing.T) {
	const (
		itself = "it is locked (Finder: Get Info, Locked)"
		folder = "its folder is locked (Finder: Get Info, Locked)"
	)

	flags := []uint32{
		0, unix.UF_IMMUTABLE, unix.UF_APPEND, unix.SF_IMMUTABLE, unix.SF_APPEND, unix.SF_NOUNLINK,
		unix.UF_HIDDEN, unix.UF_IMMUTABLE | unix.SF_NOUNLINK, unix.UF_HIDDEN | unix.SF_NOUNLINK,
	}

	// What keeps an entry itself in place, and what keeps a folder's
	// entries in it (sunlnk keeps a folder, not what it holds).
	pins := uint32(unix.UF_IMMUTABLE | unix.UF_APPEND | unix.SF_IMMUTABLE | unix.SF_APPEND | unix.SF_NOUNLINK)
	holds := uint32(unix.UF_IMMUTABLE | unix.UF_APPEND | unix.SF_IMMUTABLE | unix.SF_APPEND)

	for _, ef := range flags {
		for _, pf := range flags {
			want := ""

			switch {
			case ef&pins != 0:
				want = itself
			case pf&holds != 0:
				want = folder
			}

			entry, parent := unix.Stat_t{Flags: ef}, unix.Stat_t{Flags: pf}
			assert.Equal(t, want, moveLock(&entry, &parent), "entry %#x, folder %#x", ef, pf)
		}
	}

	// /Applications carries sunlnk: what is in it moves.
	applications := unix.Stat_t{Flags: unix.SF_NOUNLINK}
	assert.Empty(t, moveLock(&unix.Stat_t{}, &applications))
}

// What a locked folder holds stays, and the result (and so the removal
// log) says why: the folder is locked, so its entries are too.
func TestTheEntriesOfALockedFolderStayAsLocked(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.root, "with-locked-folder")
	shut := filepath.Join(dir, "shut")

	envtest.Write(t, filepath.Join(shut, "kept"), 10)
	require.NoError(t, unix.Chflags(shut, unix.UF_IMMUTABLE))
	t.Cleanup(func() { _ = unix.Chflags(shut, 0) })

	results := f.run(f.item(dir))

	require.ErrorIs(t, results[0].Err, ErrLocked)
	require.Len(t, results[0].Left, 1)
	assert.Equal(t, Left{Path: "shut/kept", Reason: "locked"}, results[0].Left[0])
}
