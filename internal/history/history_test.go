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
