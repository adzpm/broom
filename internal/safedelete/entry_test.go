package safedelete

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// appsRule lets a rule take one name out of the Applications folder,
// the way the uninstaller declares a bundle.
func appsRule(f *fixture, name string) core.Rule {
	return core.Rule{
		ID: "apps", Disposal: core.DisposalTrash,
		Roots: []core.Root{{Path: f.env.SysPath("Applications"), Entries: []string{name}}},
	}
}

// TestLinkIntoAProtectedTreeIsProtected is the case of Safari: macOS
// puts a link to the system volume into /Applications. Whatever a
// rule declares, the link stays.
func TestLinkIntoAProtectedTreeIsProtected(t *testing.T) {
	f := newFixture(t)
	apps := f.env.SysPath("Applications")

	envtest.Write(t, f.env.SysPath("System", "Applications", "Safari.app", "Contents", "Info.plist"), 10)
	envtest.Write(t, f.env.HomePath(".ssh", "id"), 10)
	envtest.Mkdir(t, apps)

	// A relative link, as macOS makes it; an absolute one; one through
	// a second link; one whose target does not exist.
	envtest.Symlink(t, "../System/Applications/Safari.app", filepath.Join(apps, "Safari.app"))
	envtest.Symlink(t, f.env.HomePath(".ssh"), filepath.Join(apps, "Keys.app"))
	envtest.Symlink(t, f.env.SysPath("System"), filepath.Join(f.env.Root, "detour"))
	envtest.Symlink(t, filepath.Join(f.env.Root, "detour", "Applications"), filepath.Join(apps, "Detour.app"))
	envtest.Symlink(t, f.env.SysPath("System", "Gone.app"), filepath.Join(apps, "Gone.app"))

	f.engine.deny.refresh()

	for _, name := range []string{"Safari.app", "Keys.app", "Detour.app", "Gone.app"} {
		for _, disposal := range []core.Disposal{core.DisposalTrash, core.DisposalPermanent} {
			rule := appsRule(f, name)
			rule.Disposal = disposal

			item := f.itemFor(rule, filepath.Join(apps, name), disposal)

			checks := f.engine.Plan([]Item{item})
			require.ErrorIs(t, checks[0].Err, ErrProtected, "%s, %s: a dry run refuses it", name, disposal)

			results := f.run(item)
			assert.Equal(t, OutcomeRefused, results[0].Outcome, name)
			require.ErrorIs(t, results[0].Err, ErrProtected, name)
			assert.True(t, envtest.Exists(t, filepath.Join(apps, name)), "%s is where it was", name)
		}
	}

	item := f.itemFor(appsRule(f, "Safari.app"), filepath.Join(apps, "Safari.app"), core.DisposalTrash)
	assert.Equal(t,
		"protected: a link into "+f.env.SysPath("System")+", which is part of the operating system",
		Explain(f.engine.Plan([]Item{item})[0].Err))
}

func TestLinkIntoAnExcludedPathIsProtected(t *testing.T) {
	f := newFixture(t)

	kept := f.env.HomePath("Projects", "keep")
	envtest.Write(t, filepath.Join(kept, "data"), 10)
	envtest.Symlink(t, kept, filepath.Join(f.root, "link-to-kept"))

	f.engine = New(f.env, WithExclusions([]string{kept}))

	results := f.run(f.item(filepath.Join(f.root, "link-to-kept")))

	require.ErrorIs(t, results[0].Err, ErrProtected)
	assert.True(t, envtest.Exists(t, filepath.Join(f.root, "link-to-kept")))
}

// TestOtherLinksStillGoAsLinks makes sure the protection is about
// trees nothing may enter, and about the entry itself: a link to a
// folder of the user's files goes as a link, and a link into a
// protected tree goes along with the directory that holds it.
func TestOtherLinksStillGoAsLinks(t *testing.T) {
	f := newFixture(t)

	envtest.Write(t, f.env.HomePath("Documents", "thesis.txt"), 10)
	envtest.Write(t, f.env.SysPath("usr", "bin", "python3"), 10)
	f.engine.deny.refresh()

	toDocs := filepath.Join(f.root, "link-to-documents")
	envtest.Symlink(t, f.env.HomePath("Documents"), toDocs)

	venv := filepath.Join(f.root, "venv")
	envtest.Write(t, filepath.Join(venv, "pyvenv.cfg"), 10)
	envtest.Symlink(t, f.env.SysPath("usr", "bin", "python3"), filepath.Join(venv, "bin", "python"))

	results := f.run(f.item(toDocs), f.item(venv))

	assert.Equal(t, OutcomeRemoved, results[0].Outcome)
	assert.Equal(t, OutcomeRemoved, results[1].Outcome, "%v", results[1].Err)
	assert.False(t, envtest.Exists(t, toDocs))
	assert.False(t, envtest.Exists(t, venv))
	assert.FileExists(t, f.env.HomePath("Documents", "thesis.txt"))
	assert.FileExists(t, f.env.SysPath("usr", "bin", "python3"))
}

// TestDryRunRefusesWhatTheUserMayNotMove covers a bundle an installer
// put in place as root: to everyone else it is a directory without
// write permission, in a folder that may be written to. Moving it
// fails, so a dry run must not list it.
func TestDryRunRefusesWhatTheUserMayNotMove(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may move anything")
	}

	f := newFixture(t)
	apps := f.env.SysPath("Applications")
	locked := filepath.Join(apps, "Locked.app")

	envtest.Write(t, filepath.Join(locked, "Contents", "Info.plist"), 10)
	envtest.Write(t, filepath.Join(apps, "Free.app", "Contents", "Info.plist"), 10)
	envtest.Write(t, filepath.Join(apps, "readme.txt"), 10)

	require.NoError(t, os.Chmod(locked, 0o555))
	require.NoError(t, os.Chmod(filepath.Join(apps, "readme.txt"), 0o444))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	item := f.itemFor(appsRule(f, "Locked.app"), locked, core.DisposalTrash)

	check := f.engine.Plan([]Item{item})[0]
	require.ErrorIs(t, check.Err, ErrNotMovable)
	assert.Equal(t, "cannot be moved: it belongs to another user, or is read-only", Explain(check.Err))

	results := f.run(item)
	assert.Equal(t, OutcomeRefused, results[0].Outcome, "the real run says the same as the dry run")
	require.ErrorIs(t, results[0].Err, ErrNotMovable)
	assert.True(t, envtest.Exists(t, locked))

	// A bundle that may be written to, and a read-only file (which has
	// no ".." to change), move as before.
	free := f.itemFor(appsRule(f, "Free.app"), filepath.Join(apps, "Free.app"), core.DisposalTrash)
	file := f.itemFor(appsRule(f, "readme.txt"), filepath.Join(apps, "readme.txt"), core.DisposalTrash)

	for _, check := range f.engine.Plan([]Item{free, file}) {
		require.NoError(t, check.Err, check.Item.Finding.Path)
	}

	for _, res := range f.run(free, file) {
		assert.Equal(t, OutcomeTrashed, res.Outcome, "%s: %v", res.Item.Finding.Path, res.Err)
	}
}

func TestDryRunRefusesToMoveOutOfAFolderTheUserMayNotWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may move anything")
	}

	f := newFixture(t)
	apps := f.env.SysPath("Applications")
	bundle := filepath.Join(apps, "Tool.app")

	envtest.Write(t, filepath.Join(bundle, "Contents", "Info.plist"), 10)
	require.NoError(t, os.Chmod(apps, 0o555))
	t.Cleanup(func() { _ = os.Chmod(apps, 0o755) })

	item := f.itemFor(appsRule(f, "Tool.app"), bundle, core.DisposalTrash)

	require.ErrorIs(t, f.engine.Plan([]Item{item})[0].Err, ErrNotMovable)
	assert.Equal(t, OutcomeRefused, f.run(item)[0].Outcome)
	assert.True(t, envtest.Exists(t, bundle))
}

// TestStickyFolderLetsOnlyOwnersMove covers a folder like /tmp or
// /Users/Shared: writable by everyone, and an entry leaves only with
// its owner or the owner of the folder.
func TestStickyFolderLetsOnlyOwnersMove(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may move anything")
	}

	f := newFixture(t)
	shared := f.env.SysPath("Applications")
	bundle := filepath.Join(shared, "Mine.app")

	envtest.Write(t, filepath.Join(bundle, "Contents", "Info.plist"), 10)
	require.NoError(t, unix.Chmod(shared, 0o1777))

	item := f.itemFor(appsRule(f, "Mine.app"), bundle, core.DisposalTrash)

	// The user owns both: nothing is in the way.
	require.NoError(t, f.engine.Plan([]Item{item})[0].Err)

	// Seen by another user, who owns neither.
	other := f.env
	other.UID = f.env.UID + 1

	require.ErrorIs(t, New(other).Plan([]Item{item})[0].Err, ErrNotMovable)
}

func TestPermanentRemovalIsNotJudgedByTheRightToMove(t *testing.T) {
	f := newFixture(t)

	dir := filepath.Join(f.root, "read-only-cache")
	envtest.Write(t, filepath.Join(dir, "blob"), 10)
	require.NoError(t, os.Chmod(dir, 0o555))

	results := f.run(f.item(dir))

	assert.Equal(t, OutcomeRemoved, results[0].Outcome, "%v", results[0].Err)
	assert.False(t, envtest.Exists(t, dir))
}
