package history_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/history"
	"github.com/adzpm/broom/internal/history/historytest"
	"github.com/adzpm/broom/internal/safedelete"
)

type fixture struct {
	t      *testing.T
	env    env.Env
	engine *safedelete.Engine
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	e := historytest.Ticking(envtest.New(t))

	return &fixture{t: t, env: e, engine: safedelete.New(e)}
}

// file creates a file in the home and returns its path.
func (f *fixture) file(rel string) string {
	f.t.Helper()

	path := f.env.HomePath(filepath.FromSlash(rel))
	envtest.Write(f.t, path, 100)

	return path
}

func (f *fixture) load() history.Overview {
	f.t.Helper()

	o, err := history.Load(f.env, f.engine)
	require.NoError(f.t, err)

	return o
}

func TestOverviewOfNothing(t *testing.T) {
	f := newFixture(t)

	o := f.load()
	assert.Empty(t, o.Runs)
	assert.Zero(t, o.PermanentOnly)

	_, err := o.Find("x")
	require.ErrorIs(t, err, history.ErrNoRun)

	_, ok := o.ByPath(f.env.HomePath("x"))
	assert.False(t, ok)
}

func TestOverviewSaysWhereEachEntryStands(t *testing.T) {
	f := newFixture(t)

	fine := f.file("Documents/fine.txt")
	taken := f.file("Documents/taken.txt")
	gone := f.file("Documents/gone.txt")
	swapped := f.file("Documents/swapped.txt")
	back := f.file("Documents/back.txt")
	orphan := filepath.Join(f.env.Root, "Shared", "project", "orphan.txt")
	cache := f.file("Library/Caches/com.example/blob")

	envtest.Write(t, orphan, 100)

	historytest.Remove(t, f.env, f.engine, cache)
	results := historytest.Trash(t, f.env, f.engine, fine, taken, gone, swapped, back, orphan)

	envtest.Write(t, taken, 1)
	require.NoError(t, os.Remove(results[2].TrashPath))
	require.NoError(t, os.Rename(results[3].TrashPath, f.env.HomePath("elsewhere.txt")))
	envtest.Write(t, results[3].TrashPath, 1)
	require.NoError(t, os.RemoveAll(filepath.Dir(orphan)))

	o := f.load()
	require.Len(t, o.Runs, 1)
	assert.Equal(t, 1, o.PermanentOnly, "the run that only removed for good is counted, not listed")

	run := o.Runs[0]
	require.Len(t, run.Entries, 6)
	assert.Equal(t, historytest.Module, run.Module())
	assert.Equal(t, int64(6*historytest.Size), run.Size())

	_, err := f.engine.Restore(t.Context(), history.Items(run.Entries[4:5], false), nil)
	require.NoError(t, err)

	run = f.load().Runs[0]

	want := []struct {
		state      history.State
		restorable bool
		inTrash    bool
		reason     string
	}{
		{history.StateInTrash, true, true, ""},
		{history.StateOccupied, true, true, "something else is at the original path now"},
		{history.StateGone, false, false, "no longer in the Trash"},
		{history.StateReplaced, false, false, "another entry has its name in the Trash now"},
		{history.StateRestored, false, false, "restored already"},
		{history.StateBlocked, false, true, "in the Trash, cannot be put back: its folder is gone, " +
			"and folders are recreated only inside the home directory"},
	}

	for i, w := range want {
		entry := run.Entries[i]

		assert.Equal(t, w.state, entry.State(), entry.Path)
		assert.Equal(t, w.restorable, entry.Restorable(), entry.Path)
		assert.Equal(t, w.inTrash, entry.InTrash(), entry.Path)
		assert.Equal(t, w.reason, entry.Reason(), entry.Path)
	}

	count, size := run.InTrash()
	assert.Equal(t, 3, count)
	assert.Equal(t, int64(3*historytest.Size), size)
	assert.Len(t, run.Restorable(), 2)
	assert.Empty(t, run.Entries[4].RestoredAs(), "it went back to its own path")

	t.Run("looking an entry up by its original path", func(t *testing.T) {
		o := f.load()

		entry, ok := o.ByPath(fine)
		require.True(t, ok)
		assert.Equal(t, fine, entry.Path)

		entry, ok = o.ByPath(gone)
		require.True(t, ok, "an entry that cannot be restored is still found, to say why")
		assert.Equal(t, history.StateGone, entry.State())

		_, ok = o.ByPath(cache)
		assert.False(t, ok, "what was removed for good was never trashed")

		_, removed := history.RemovedForGood(f.env, cache)
		assert.True(t, removed)

		_, removed = history.RemovedForGood(f.env, fine)
		assert.False(t, removed)
	})
}

// A file, the folder it was in, and the folder above went to the
// Trash one after another. Asking for the file plans all three: each
// folder comes back before what was inside it, and none is made anew.
func TestPlanBringsBackTheFoldersOfAnEntryFirst(t *testing.T) {
	f := newFixture(t)

	top := f.env.HomePath("Documents", "a", "b")
	mid := filepath.Join(top, "c")
	leaf := f.file("Documents/a/b/c/f.txt")
	other := f.file("Documents/other.txt")

	historytest.Trash(t, f.env, f.engine, leaf)
	historytest.Trash(t, f.env, f.engine, mid)
	historytest.Trash(t, f.env, f.engine, top, other)

	o := f.load()
	require.Len(t, o.Runs, 3)

	file := o.Runs[2].Entries[0]
	assert.Equal(t, history.StateWithFolder, file.State())
	assert.True(t, file.Restorable(), "it is offered: its folder comes with it")
	assert.Equal(t, "its folder is in the Trash too and is restored first", file.Reason())

	plan := o.Plan(f.engine, []history.Entry{file, o.Runs[0].Entries[1], file}, false)

	paths := make([]string, 0, len(plan.Entries))

	for i, entry := range plan.Entries {
		paths = append(paths, entry.Path)

		require.NoError(t, plan.Checks[i].Err, entry.Path)
		assert.Empty(t, plan.Checks[i].Create, entry.Path)
		assert.Equal(t, entry.Path != leaf && entry.Path != other, entry.Pulled, entry.Path)
	}

	assert.Equal(t, []string{top, mid, leaf, other}, paths,
		"folders first, what was chosen once, the rest in the order it was chosen")
	require.Len(t, plan.Items(), 4)

	results, err := f.engine.Restore(t.Context(), plan.Items(), nil)
	require.NoError(t, err)

	for _, r := range results {
		require.NoError(t, r.Err)
		assert.Empty(t, r.Created)
	}

	assert.True(t, envtest.Exists(t, leaf))

	// Nothing chosen, nothing planned.
	empty := o.Plan(f.engine, nil, true)
	assert.Empty(t, empty.Entries)
	assert.Empty(t, empty.Items())
}

func TestNewestRunOfTheLog(t *testing.T) {
	f := newFixture(t)

	assert.Empty(t, f.load().Newest.ID)

	historytest.Trash(t, f.env, f.engine, f.file("Documents/a.txt"))

	o := f.load()
	assert.Equal(t, o.Runs[0].ID, o.Newest.ID)
	assert.True(t, o.Newest.Trashed)

	historytest.Remove(t, f.env, f.engine, f.file("Library/Caches/com.example/blob"))

	o = f.load()
	assert.NotEqual(t, o.Runs[0].ID, o.Newest.ID, "the newest run is the one that only removed for good")
	assert.False(t, o.Newest.Trashed)
	assert.True(t, o.Newest.Time.After(o.Runs[0].Time))
}

func TestByPathPrefersTheEntryThatCanBeRestored(t *testing.T) {
	f := newFixture(t)

	path := f.file("Documents/report.txt")
	older := historytest.Trash(t, f.env, f.engine, path)[0]

	f.file("Documents/report.txt")
	newer := historytest.Trash(t, f.env, f.engine, path)[0]

	entry, ok := f.load().ByPath(path)
	require.True(t, ok)
	assert.Equal(t, newer.TrashPath, entry.TrashPath, "the most recent one")

	require.NoError(t, os.Remove(newer.TrashPath))

	entry, ok = f.load().ByPath(path)
	require.True(t, ok)
	assert.Equal(t, older.TrashPath, entry.TrashPath, "the one that is still in the Trash")
}

func TestFindARunByTheBeginningOfItsIdentifier(t *testing.T) {
	f := newFixture(t)

	historytest.Trash(t, f.env, f.engine, f.file("Documents/a.txt"))
	historytest.Trash(t, f.env, f.engine, f.file("Documents/b.txt"))

	o := f.load()
	require.Len(t, o.Runs, 2)

	newer, older := o.Runs[0], o.Runs[1]
	assert.True(t, newer.Time.After(older.Time), "most recent first")

	run, err := o.Find(older.ID)
	require.NoError(t, err)
	assert.Equal(t, older.ID, run.ID)

	// The identifiers differ in the seconds.
	run, err = o.Find(newer.ID[:15])
	require.NoError(t, err)
	assert.Equal(t, newer.ID, run.ID)

	_, err = o.Find(newer.ID[:8])
	require.ErrorIs(t, err, history.ErrManyRuns)

	_, err = o.Find("nope")
	require.ErrorIs(t, err, history.ErrNoRun)

	_, err = o.Find("")
	require.ErrorIs(t, err, history.ErrNoRun)
}

func TestWhenUsesTheClockOfTheEnvironment(t *testing.T) {
	e := envtest.New(t)

	assert.Equal(t, "2026-01-02 15:04:05", history.When(e, envtest.Epoch))
}

// A file left a folder, another file took its name there, and then the
// folder went to the Trash. Asking for the first file pulls the folder
// in; the file cannot go back into it (its name is taken there), so
// the folder is not restored for it alone.
func TestPlanDoesNotBringBackAFolderForAnEntryThatCannotFollow(t *testing.T) {
	setup := func(t *testing.T) (*fixture, history.Overview, history.Entry, string, string) {
		t.Helper()

		f := newFixture(t)

		dir := f.env.HomePath("Movies", "Project")
		raw := f.file("Movies/Project/raw.mov")
		f.file("Movies/Project/cut.mov")

		historytest.Trash(t, f.env, f.engine, raw)
		f.file("Movies/Project/raw.mov") // a new take under the old name
		historytest.Trash(t, f.env, f.engine, dir)

		o := f.load()
		require.Len(t, o.Runs, 2)

		return f, o, o.Runs[1].Entries[0], dir, raw
	}

	t.Run("the folder stays in the Trash, with the reason", func(t *testing.T) {
		f, o, file, dir, raw := setup(t)

		plan := o.Plan(f.engine, []history.Entry{file}, false)
		require.Len(t, plan.Entries, 2)

		assert.Equal(t, dir, plan.Entries[0].Path)
		assert.True(t, plan.Entries[0].Pulled)
		require.ErrorIs(t, plan.Checks[0].Err, history.ErrPulledForNothing)

		assert.Equal(t, raw, plan.Entries[1].Path)
		require.ErrorIs(t, plan.Checks[1].Err, safedelete.ErrOccupied, "the reason it has even with its folder back")

		assert.Empty(t, plan.Items(), "nothing is restored")
		assert.Empty(t, plan.Alone(func(history.Entry) bool { return true }),
			"asked about a run in which everything came back, the plan knows the folder was needed")
	})

	t.Run("with a new name for the entry the folder is of use again", func(t *testing.T) {
		f, o, file, dir, _ := setup(t)

		plan := o.Plan(f.engine, []history.Entry{file}, true)
		require.Len(t, plan.Entries, 2)
		require.NoError(t, plan.Checks[0].Err)
		require.NoError(t, plan.Checks[1].Err)
		assert.Equal(t, filepath.Join(dir, "raw 2.mov"), plan.Checks[1].Dest)
		assert.Len(t, plan.Items(), 2)
	})

	t.Run("another entry of the plan is restored without it", func(t *testing.T) {
		f, _, file, dir, _ := setup(t)

		other := f.file("Documents/other.txt")
		historytest.Trash(t, f.env, f.engine, other)

		o := f.load()

		plan := o.Plan(f.engine, []history.Entry{file, o.Runs[0].Entries[0]}, false)
		require.Len(t, plan.Entries, 3)

		items := plan.Items()
		require.Len(t, items, 1)
		assert.Equal(t, other, items[0].Entry.Path)

		for i, entry := range plan.Entries {
			if entry.Path == dir {
				require.ErrorIs(t, plan.Checks[i].Err, history.ErrPulledForNothing)
			}
		}
	})

	t.Run("a folder that came back while its entry did not is named after the run", func(t *testing.T) {
		f, o, _, dir, _ := setup(t)

		// The plan of a restore that has both; in the run the entry is
		// then refused.
		leaf := o.Runs[1].Entries[0]
		plan := o.Plan(f.engine, []history.Entry{leaf}, true)
		require.Len(t, plan.Items(), 2)

		alone := plan.Alone(func(entry history.Entry) bool { return entry.Path == dir })
		require.Len(t, alone, 1)
		assert.Equal(t, dir, alone[0].Path)

		assert.Empty(t, plan.Alone(func(history.Entry) bool { return false }), "nothing came back, nothing is alone")
	})
}

// Two folders were at the same path one after the other, and both are
// in the Trash. An entry that left the first brings the first back.
func TestPlanBringsBackTheFolderTheEntryWasIn(t *testing.T) {
	f := newFixture(t)

	dir := f.env.HomePath("Pictures", "album")
	first := f.file("Pictures/album/first.jpg")
	kept := f.file("Pictures/album/kept.jpg")

	historytest.Trash(t, f.env, f.engine, first)
	historytest.Trash(t, f.env, f.engine, dir)

	second := f.file("Pictures/album/second.jpg")
	historytest.Trash(t, f.env, f.engine, dir)

	o := f.load()
	require.Len(t, o.Runs, 3)

	plan := o.Plan(f.engine, []history.Entry{o.Runs[2].Entries[0]}, false)
	require.Len(t, plan.Entries, 2)
	assert.True(t, plan.Entries[0].Pulled)
	assert.Equal(t, o.Runs[1].ID, plan.Entries[0].Run, "the run that trashed the folder the file was in")

	results, err := f.engine.Restore(t.Context(), plan.Items(), nil)
	require.NoError(t, err)

	for _, r := range results {
		require.NoError(t, r.Err)
	}

	assert.True(t, envtest.Exists(t, first))
	assert.True(t, envtest.Exists(t, kept), "the folder it was in, with what else was there")
	assert.False(t, envtest.Exists(t, second), "the later folder is still in the Trash")
}
