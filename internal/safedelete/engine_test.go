package safedelete

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
)

// fixture is a sandbox with one rule rooted at ~/Library/Caches and an
// "outside" directory next to the home that nothing may ever touch.
type fixture struct {
	t       *testing.T
	env     env.Env
	engine  *Engine
	root    string // ~/Library/Caches
	outside string // a directory outside every rule root
	rule    core.Rule
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	e := envtest.New(t)
	root := e.HomePath("Library", "Caches")
	outside := filepath.Join(e.Root, "outside")

	envtest.Mkdir(t, root)
	envtest.Write(t, filepath.Join(outside, "precious.txt"), 4096)

	return &fixture{
		t:       t,
		env:     e,
		engine:  New(e),
		root:    root,
		outside: outside,
		rule: core.Rule{
			ID:       "test-caches",
			Disposal: core.DisposalPermanent,
			Roots:    []core.Root{{Path: root}},
		},
	}
}

// item builds an item for a path as a scan would: with the stamp of
// what is there right now.
func (f *fixture) item(path string) Item {
	f.t.Helper()

	return f.itemFor(f.rule, path, core.DisposalPermanent)
}

func (f *fixture) itemFor(rule core.Rule, path string, disposal core.Disposal) Item {
	f.t.Helper()

	stamp, err := Stamp(path)
	if err != nil {
		// A path that cannot be stamped still needs a non-zero stamp to
		// get past the syntactic checks the test is after.
		stamp = core.Stamp{Dev: 1, Ino: 1}
	}

	return Item{
		Rule: rule,
		Finding: core.Finding{
			Module: "test", RuleID: rule.ID, Path: path, Size: 4096,
			Risk: core.RiskSafe, Disposal: disposal, Stamp: stamp,
		},
	}
}

func (f *fixture) run(items ...Item) []Result {
	f.t.Helper()

	results, err := f.engine.Execute(context.Background(), items, nil)
	require.NoError(f.t, err)
	require.Len(f.t, results, len(items))

	return results
}

func (f *fixture) preciousIntact() {
	f.t.Helper()

	assert.FileExists(f.t, filepath.Join(f.outside, "precious.txt"), "data outside the root was touched")
}

// logRecords returns the outcome records of the removal log, one per
// item the engine was handed.
func (f *fixture) logRecords() []LogRecord {
	f.t.Helper()

	file, err := os.Open(LogPath(f.env))
	require.NoError(f.t, err)

	defer file.Close()

	var records []LogRecord

	sc := bufio.NewScanner(file)
	for sc.Scan() {
		var rec LogRecord

		require.NoError(f.t, json.Unmarshal(sc.Bytes(), &rec))

		if rec.Event == EventDone {
			records = append(records, rec)
		}
	}

	return records
}

func TestRemoveFileAndDirectory(t *testing.T) {
	f := newFixture(t)

	file := filepath.Join(f.root, "a.cache")
	dir := filepath.Join(f.root, "com.example.app")

	envtest.Write(t, file, 8192)
	envtest.Write(t, filepath.Join(dir, "one", "two", "blob"), 8192)
	envtest.Write(t, filepath.Join(dir, "other"), 100)

	results := f.run(f.item(file), f.item(dir))

	for _, r := range results {
		require.NoError(t, r.Err)
		assert.Equal(t, OutcomeRemoved, r.Outcome)
		assert.Positive(t, r.Freed)
	}

	assert.Equal(t, int64(1), results[0].Entries)
	assert.Equal(t, int64(5), results[1].Entries, "two files and three directories")

	assert.NoFileExists(t, file)
	assert.NoDirExists(t, dir)
	assert.DirExists(t, f.root, "the root itself stays")
	f.preciousIntact()

	records := f.logRecords()
	require.Len(t, records, 2)
	assert.Equal(t, file, records[0].Path)
	assert.Equal(t, "test-caches", records[0].Rule)
	assert.Equal(t, "permanent", records[0].Disposal)
	assert.Equal(t, "removed", records[0].Result)
	assert.Equal(t, envtest.Epoch, records[0].Time)
	assert.Equal(t, int64(4096), records[0].Size)
}

func TestSymlinkEntryIsRemovedAsALink(t *testing.T) {
	f := newFixture(t)

	link := filepath.Join(f.root, "link")
	envtest.Symlink(t, f.outside, link)

	results := f.run(f.item(link))

	require.NoError(t, results[0].Err)
	assert.False(t, envtest.Exists(t, link), "the link is gone")
	f.preciousIntact()
}

func TestSymlinkInsideDirectoryIsNotFollowed(t *testing.T) {
	f := newFixture(t)

	dir := filepath.Join(f.root, "app")
	envtest.Write(t, filepath.Join(dir, "data"), 10)
	envtest.Symlink(t, f.outside, filepath.Join(dir, "escape"))
	envtest.Symlink(t, filepath.Join(f.outside, "precious.txt"), filepath.Join(dir, "file-link"))

	results := f.run(f.item(dir))

	require.NoError(t, results[0].Err)
	assert.NoDirExists(t, dir)
	f.preciousIntact()
}

func TestSymlinkEscapeThroughParentIsRefused(t *testing.T) {
	f := newFixture(t)

	// ~/Library/Caches/redirect -> outside; the item names a file "below" it.
	envtest.Symlink(t, f.outside, filepath.Join(f.root, "redirect"))

	it := f.item(filepath.Join(f.root, "redirect", "precious.txt"))

	checks := f.engine.Plan([]Item{it})
	require.ErrorIs(t, checks[0].Err, ErrSymlinkInPath)

	results := f.run(it)
	require.ErrorIs(t, results[0].Err, ErrSymlinkInPath)
	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	f.preciousIntact()
}

func TestRuleRootThatIsALinkIsNotFollowed(t *testing.T) {
	f := newFixture(t)

	// The folder a rule is rooted at was replaced by a link to
	// somewhere harmless-looking: a project. Nothing there may go.
	project := f.env.HomePath("projects", "important")
	envtest.Write(t, filepath.Join(project, "src", "main.go"), 10)

	linked := f.env.HomePath("Library", "Caches", "pip")
	envtest.Symlink(t, project, linked)

	rule := core.Rule{ID: "linked", Roots: []core.Root{{Path: linked}}}
	it := f.itemFor(rule, filepath.Join(linked, "src"), core.DisposalPermanent)

	require.ErrorIs(t, f.engine.Plan([]Item{it})[0].Err, ErrSymlinkInPath)

	results := f.run(it)
	require.ErrorIs(t, results[0].Err, ErrSymlinkInPath)
	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	assert.FileExists(t, filepath.Join(project, "src", "main.go"))

	// A link higher up, on the way to the root, is not followed either.
	envtest.Symlink(t, f.env.HomePath("projects"), f.env.HomePath("Library", "Tools"))

	rule = core.Rule{ID: "above", Roots: []core.Root{{Path: f.env.HomePath("Library", "Tools", "important")}}}
	results = f.run(f.itemFor(rule, f.env.HomePath("Library", "Tools", "important", "src"), core.DisposalPermanent))
	require.ErrorIs(t, results[0].Err, ErrSymlinkInPath)
	assert.FileExists(t, filepath.Join(project, "src", "main.go"))

	// A link into a protected folder is refused for what it leads to.
	docs := f.env.HomePath("Documents")
	envtest.Write(t, filepath.Join(docs, "thesis.txt"), 10)

	alias := f.env.HomePath("alias")
	envtest.Symlink(t, docs, alias)

	rule = core.Rule{ID: "alias", Roots: []core.Root{{Path: alias}}}
	results = f.run(f.itemFor(rule, filepath.Join(alias, "thesis.txt"), core.DisposalPermanent))
	require.ErrorIs(t, results[0].Err, ErrProtected)
	assert.FileExists(t, filepath.Join(docs, "thesis.txt"))
}

func TestHomeReachedThroughALinkWorks(t *testing.T) {
	// Above the home directory links are ordinary (/var and /tmp on
	// macOS are links): the home itself is resolved once.
	f := newFixture(t)

	alias := filepath.Join(f.env.Root, "home-alias")
	envtest.Symlink(t, f.env.Home, alias)

	e := f.env
	e.Home = alias

	dir := filepath.Join(alias, "Library", "Caches", "com.example.app")
	envtest.Write(t, filepath.Join(dir, "blob"), 10)

	rule := core.Rule{ID: "caches", Roots: []core.Root{{Path: filepath.Join(alias, "Library", "Caches")}}}

	results, err := New(e).Execute(context.Background(), []Item{f.itemFor(rule, dir, core.DisposalPermanent)}, nil)
	require.NoError(t, err)
	require.NoError(t, results[0].Err)
	assert.NoDirExists(t, f.env.HomePath("Library", "Caches", "com.example.app"))
}

func TestTraversalIsRefused(t *testing.T) {
	f := newFixture(t)

	victim := filepath.Join(f.outside, "precious.txt")

	tests := []struct {
		name string
		path string
		want error
	}{
		{"parent reference out of the root", f.root + "/../../../outside/precious.txt", ErrNotClean},
		{"parent reference inside the root", f.root + "/a/../b", ErrNotClean},
		{"trailing slash", f.root + "/a/", ErrNotClean},
		{"double slash", f.root + "//a", ErrNotClean},
		{"relative", "Library/Caches/a", ErrNotClean},
		{"empty", "", ErrNotClean},
		{"nul byte", f.root + "/a\x00b", ErrNotClean},
		{"clean path outside the root", victim, ErrOutsideRoot},
		{"sibling with the root as a name prefix", f.root + "-other/x", ErrOutsideRoot},
		{"parent of the root", filepath.Dir(f.root), ErrOutsideRoot},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := f.item(tt.path)

			require.ErrorIs(t, f.engine.Plan([]Item{it})[0].Err, tt.want)

			results := f.run(it)
			require.ErrorIs(t, results[0].Err, tt.want)
			assert.Equal(t, OutcomeRefused, results[0].Outcome)
			f.preciousIntact()
		})
	}
}

func TestRootItself(t *testing.T) {
	f := newFixture(t)

	dir := f.env.HomePath("scratch")
	envtest.Write(t, filepath.Join(dir, "x"), 10)

	rule := core.Rule{ID: "scratch", Roots: []core.Root{{Path: dir}}}
	results := f.run(f.itemFor(rule, dir, core.DisposalPermanent))
	require.ErrorIs(t, results[0].Err, ErrRootItself)
	assert.DirExists(t, dir)

	rule.Roots[0].AllowSelf = true
	results = f.run(f.itemFor(rule, dir, core.DisposalPermanent))
	require.NoError(t, results[0].Err)
	assert.NoDirExists(t, dir)
	assert.DirExists(t, f.env.Home)
}

func TestSwappedForSymlinkAfterScan(t *testing.T) {
	f := newFixture(t)

	t.Run("the entry itself", func(t *testing.T) {
		dir := filepath.Join(f.root, "swapped")
		envtest.Write(t, filepath.Join(dir, "x"), 10)

		it := f.item(dir) // the scan sees a directory

		require.NoError(t, os.RemoveAll(dir))
		envtest.Symlink(t, f.outside, dir)

		results := f.run(it)
		require.ErrorIs(t, results[0].Err, ErrChanged)
		assert.Equal(t, OutcomeRefused, results[0].Outcome)
		assert.True(t, envtest.Exists(t, dir), "the link that replaced it stays")
		f.preciousIntact()
	})

	t.Run("a directory above the entry", func(t *testing.T) {
		parent := filepath.Join(f.root, "parent")
		envtest.Write(t, filepath.Join(parent, "precious.txt"), 10)

		it := f.item(filepath.Join(parent, "precious.txt"))

		require.NoError(t, os.RemoveAll(parent))
		envtest.Symlink(t, f.outside, parent)

		results := f.run(it)
		require.ErrorIs(t, results[0].Err, ErrSymlinkInPath)
		f.preciousIntact()
	})

	t.Run("another directory under the same name", func(t *testing.T) {
		dir := filepath.Join(f.root, "recreated")
		envtest.Write(t, filepath.Join(dir, "old"), 10)

		it := f.item(dir)

		// Keep the old inode alive so the new directory cannot reuse it.
		require.NoError(t, os.Rename(dir, dir+".old"))
		envtest.Write(t, filepath.Join(dir, "new"), 10)

		results := f.run(it)
		require.ErrorIs(t, results[0].Err, ErrChanged)
		assert.FileExists(t, filepath.Join(dir, "new"))
	})

	t.Run("during the removal", func(t *testing.T) {
		// The engine examined a directory; before it opens it, the
		// directory becomes a link. Drive remove directly with the stale
		// stat to hit that window.
		dir := filepath.Join(f.root, "racy")
		envtest.Mkdir(t, dir)

		var st unix.Stat_t
		require.NoError(t, unix.Lstat(dir, &st))

		require.NoError(t, os.Remove(dir))
		envtest.Symlink(t, f.outside, dir)

		rootFd, err := unix.Open(f.root, dirFlags, 0)
		require.NoError(t, err)

		defer unix.Close(rootFd)

		err = f.engine.remove(context.Background(), rootFd, "racy", &st, devOf(&st), "", newTally())
		require.ErrorIs(t, err, ErrSymlinkInPath)
		f.preciousIntact()
	})
}

func TestVanishedEntryIsSkipped(t *testing.T) {
	f := newFixture(t)

	file := filepath.Join(f.root, "gone")
	envtest.Write(t, file, 10)

	it := f.item(file)

	require.NoError(t, os.Remove(file))

	require.ErrorIs(t, f.engine.Plan([]Item{it})[0].Err, ErrVanished)

	results := f.run(it)
	assert.Equal(t, OutcomeSkipped, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrVanished)

	// A whole root that vanished is skipped the same way.
	rule := core.Rule{ID: "gone-root", Roots: []core.Root{{Path: f.env.HomePath("nowhere")}}}
	results = f.run(f.itemFor(rule, f.env.HomePath("nowhere", "x"), core.DisposalPermanent))
	assert.Equal(t, OutcomeSkipped, results[0].Outcome)
}

func TestPermissionDenied(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	f := newFixture(t)

	t.Run("an unreadable directory inside the entry", func(t *testing.T) {
		dir := filepath.Join(f.root, "locked-inside")
		locked := filepath.Join(dir, "locked")

		envtest.Write(t, filepath.Join(dir, "free"), 10)
		envtest.Write(t, filepath.Join(locked, "secret"), 10)
		require.NoError(t, os.Chmod(locked, 0))

		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

		results := f.run(f.item(dir))

		assert.Equal(t, OutcomeFailed, results[0].Outcome)
		require.ErrorIs(t, results[0].Err, ErrNoAccess)
		require.ErrorIs(t, results[0].Err, ErrIncomplete)
		assert.NoFileExists(t, filepath.Join(dir, "free"), "what could be removed was removed")
		assert.DirExists(t, locked)
		assert.Equal(t, int64(1), results[0].Entries)
	})

	t.Run("a read-only directory inside the entry", func(t *testing.T) {
		// The Go module cache is made of read-only directories.
		dir := filepath.Join(f.root, "readonly-inside")
		ro := filepath.Join(dir, "pkg@v1.0.0")

		envtest.Write(t, filepath.Join(ro, "sub", "go.mod"), 10)
		require.NoError(t, os.Chmod(filepath.Join(ro, "sub"), 0o555))
		require.NoError(t, os.Chmod(ro, 0o555))

		t.Cleanup(func() {
			_ = os.Chmod(ro, 0o700)
			_ = os.Chmod(filepath.Join(ro, "sub"), 0o700)
		})

		results := f.run(f.item(dir))

		require.NoError(t, results[0].Err)
		assert.NoDirExists(t, dir)
	})

	t.Run("a read-only directory holding the entry", func(t *testing.T) {
		parent := filepath.Join(f.root, "readonly-parent")
		file := filepath.Join(parent, "file")

		envtest.Write(t, file, 10)
		require.NoError(t, os.Chmod(parent, 0o555))

		t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })

		results := f.run(f.item(file))

		assert.Equal(t, OutcomeFailed, results[0].Outcome)
		require.ErrorIs(t, results[0].Err, ErrNoAccess)
		assert.FileExists(t, file)

		info, err := os.Stat(parent)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o555), info.Mode().Perm(), "permissions outside the entry are never changed")
	})

	t.Run("an unreadable root", func(t *testing.T) {
		root := f.env.HomePath("sealed")
		envtest.Write(t, filepath.Join(root, "x"), 10)

		rule := core.Rule{ID: "sealed", Roots: []core.Root{{Path: root}}}
		it := f.itemFor(rule, filepath.Join(root, "x"), core.DisposalPermanent)

		require.NoError(t, os.Chmod(root, 0))

		t.Cleanup(func() { _ = os.Chmod(root, 0o700) })

		require.ErrorIs(t, f.engine.Plan([]Item{it})[0].Err, ErrNoAccess)

		results := f.run(it)
		assert.Equal(t, OutcomeFailed, results[0].Outcome)
		require.ErrorIs(t, results[0].Err, ErrNoAccess)
	})
}

func TestHardLinksAreCountedOnce(t *testing.T) {
	f := newFixture(t)

	dir := filepath.Join(f.root, "links")
	envtest.Write(t, filepath.Join(dir, "a"), 64*1024)
	require.NoError(t, os.Link(filepath.Join(dir, "a"), filepath.Join(dir, "b")))

	var st unix.Stat_t
	require.NoError(t, unix.Lstat(filepath.Join(dir, "a"), &st))

	var dirSt unix.Stat_t
	require.NoError(t, unix.Lstat(dir, &dirSt))

	results := f.run(f.item(dir))
	require.NoError(t, results[0].Err)
	assert.Equal(t, allocated(&st)+allocated(&dirSt), results[0].Freed)

	// A file with another link outside the entry frees nothing.
	inside := filepath.Join(f.root, "shared")
	envtest.Write(t, inside, 64*1024)
	require.NoError(t, os.Link(inside, filepath.Join(f.outside, "kept")))

	results = f.run(f.item(inside))
	require.NoError(t, results[0].Err)
	assert.Zero(t, results[0].Freed)
	assert.FileExists(t, filepath.Join(f.outside, "kept"))
}

func TestPlanMatchesExecute(t *testing.T) {
	f := newFixture(t)

	good := filepath.Join(f.root, "good")
	gone := filepath.Join(f.root, "gone")

	envtest.Write(t, good, 10)
	envtest.Write(t, gone, 10)
	envtest.Symlink(t, f.outside, filepath.Join(f.root, "redirect"))

	items := []Item{
		f.item(good),
		f.item(gone),
		f.item(filepath.Join(f.root, "redirect", "precious.txt")),
		f.item(f.root),
		f.item(filepath.Join(f.outside, "precious.txt")),
	}

	require.NoError(t, os.Remove(gone))

	checks := f.engine.Plan(items)

	assert.FileExists(t, good, "a plan changes nothing")
	assert.NoFileExists(t, LogPath(f.env), "a plan writes no log")

	results := f.run(items...)

	for i, check := range checks {
		assert.Equal(t, check.Err, results[i].Err, "item %d: the plan and the run disagree", i)
	}

	assert.Equal(t, OutcomeRemoved, results[0].Outcome)
	assert.Equal(t, OutcomeSkipped, results[1].Outcome)
	assert.Equal(t, OutcomeRefused, results[2].Outcome)
	assert.Equal(t, OutcomeRefused, results[3].Outcome)
	assert.Equal(t, OutcomeRefused, results[4].Outcome)

	assert.Len(t, f.logRecords(), len(items), "every outcome is logged")
}

func TestItemChecks(t *testing.T) {
	f := newFixture(t)

	file := filepath.Join(f.root, "file")
	envtest.Write(t, file, 10)

	t.Run("no stamp", func(t *testing.T) {
		it := f.item(file)
		it.Finding.Stamp = core.Stamp{}
		require.ErrorIs(t, f.run(it)[0].Err, ErrNoStamp)
	})

	t.Run("unknown disposal", func(t *testing.T) {
		it := f.item(file)
		it.Finding.Disposal = "shred"
		require.ErrorIs(t, f.run(it)[0].Err, ErrBadDisposal)
	})

	t.Run("requires admin", func(t *testing.T) {
		it := f.item(file)
		it.Rule.RequiresAdmin = true
		require.ErrorIs(t, f.run(it)[0].Err, ErrRequiresAdmin)
	})

	t.Run("unclean root", func(t *testing.T) {
		it := f.item(file)
		it.Rule.Roots = []core.Root{{Path: f.root + "/"}}
		require.ErrorIs(t, f.run(it)[0].Err, ErrBadRoot)
	})

	assert.FileExists(t, file)
}

func TestCanceledRunTouchesNothing(t *testing.T) {
	f := newFixture(t)

	file := filepath.Join(f.root, "file")
	envtest.Write(t, file, 10)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	results, err := f.engine.Execute(ctx, []Item{f.item(file)}, nil)
	require.NoError(t, err)
	assert.Equal(t, OutcomeCanceled, results[0].Outcome)
	assert.FileExists(t, file)
}

func TestNothingIsRemovedWithoutALog(t *testing.T) {
	f := newFixture(t)

	file := filepath.Join(f.root, "file")
	envtest.Write(t, file, 10)

	// Something that is not a directory sits where the log directory goes.
	envtest.Write(t, f.env.LogDir(), 1)

	_, err := f.engine.Execute(context.Background(), []Item{f.item(file)}, nil)
	require.Error(t, err)
	assert.FileExists(t, file)
}

func TestProgressIsReportedPerItem(t *testing.T) {
	f := newFixture(t)

	a, b := filepath.Join(f.root, "a"), filepath.Join(f.root, "b")
	envtest.Write(t, a, 10)
	envtest.Write(t, b, 10)

	var seen []string

	_, err := f.engine.Execute(context.Background(), []Item{f.item(a), f.item(b)}, func(r Result) {
		seen = append(seen, r.Item.Finding.Path)
	})
	require.NoError(t, err)
	assert.Equal(t, []string{a, b}, seen)
}

func TestTestBinaryNeverActsOutsideTheTemporaryDirectory(t *testing.T) {
	// Even a correct-looking rule over a real directory is refused when
	// the code runs inside a test binary. Plan only: nothing is at stake.
	home, err := os.UserHomeDir()
	require.NoError(t, err)

	e := envtest.New(t)
	rule := core.Rule{ID: "real", Roots: []core.Root{{Path: filepath.Join(home, "Library", "Caches")}}}
	it := Item{
		Rule: rule,
		Finding: core.Finding{
			Path:     filepath.Join(home, "Library", "Caches", "com.example"),
			Disposal: core.DisposalPermanent,
			Stamp:    core.Stamp{Dev: 1, Ino: 1},
		},
	}

	require.ErrorIs(t, New(e).Plan([]Item{it})[0].Err, ErrTestGuard)

	// And an engine whose environment is the real home refuses to run at all.
	machine := e
	machine.Root, machine.Home = "/", home

	_, err = New(machine).Execute(context.Background(), nil, nil)
	require.ErrorIs(t, err, ErrTestGuard)
}
