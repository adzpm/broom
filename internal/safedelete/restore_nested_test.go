package safedelete

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// These tests come from the independent review of the restore path.

// items builds restore items for entries.
func items(keepBoth bool, entries ...Trashed) []RestoreItem {
	out := make([]RestoreItem, 0, len(entries))
	for _, entry := range entries {
		out = append(out, RestoreItem{Entry: entry, KeepBoth: keepBoth})
	}

	return out
}

// agree runs the dry run and the real run over the same items and
// checks that the real run did what the dry run listed, item by item.
func (u *undoFixture) agree(its []RestoreItem) ([]RestoreCheck, []RestoreResult) {
	u.t.Helper()

	checks := u.engine.PlanRestore(its)
	results := u.restore(its...)

	for i := range its {
		if checks[i].Err == nil {
			require.NoError(u.t, results[i].Err, its[i].Entry.Path)
			assert.Equal(u.t, checks[i].Dest, results[i].Dest, "the path the dry run named")
			assert.Equal(u.t, checks[i].Create, results[i].Created, "the folders the dry run said it would make")
		} else {
			require.Error(u.t, results[i].Err, its[i].Entry.Path)
			assert.Equal(u.t, Explain(checks[i].Err), Explain(results[i].Err), its[i].Entry.Path)
		}
	}

	return checks, results
}

// One run trashed a file and then the folder that held it. The folder
// goes back first and the file into it, whatever order the items are
// handed over in, and the dry run says exactly that.
func TestRestoreAFolderBeforeWhatWasInsideIt(t *testing.T) {
	for _, keepBoth := range []bool{false, true} {
		for _, folderFirst := range []bool{false, true} {
			name := "in the order of the log"
			if folderFirst {
				name = "folder first"
			}

			if keepBoth {
				name += ", keeping both"
			}

			t.Run(name, func(t *testing.T) {
				u := newUndoFixture(t)

				dir := u.env.HomePath("Documents", "proj")
				file := filepath.Join(dir, "sub", "big.bin")
				notes := filepath.Join(dir, "notes.txt")

				write(t, file, "big")
				write(t, notes, "notes")

				results := u.run(
					u.itemFor(u.trashRule, file, core.DisposalTrash),
					u.itemFor(u.trashRule, dir, core.DisposalTrash),
				)
				require.NoError(t, results[0].Err)
				require.NoError(t, results[1].Err)

				run := u.history().Runs[0]
				require.Len(t, run.Trashed, 2)

				its := items(keepBoth, run.Trashed[0], run.Trashed[1])
				if folderFirst {
					its = items(keepBoth, run.Trashed[1], run.Trashed[0])
				}

				checks, restored := u.agree(its)

				for i, check := range checks {
					require.NoError(t, check.Err)
					assert.Equal(t, its[i].Entry.Path, check.Dest, "each at its own path, in the order of the items")
					assert.Empty(t, check.Create, "nothing is made: the real folder comes back")
					assert.False(t, check.Occupied)
					assert.Equal(t, RestoreDone, restored[i].Outcome)
				}

				assert.Equal(t, "big", read(t, file))
				assert.Equal(t, "notes", read(t, notes), "the rest of the folder came back with it")
				assert.False(t, envtest.Exists(t, u.env.HomePath("Documents", "proj 2")), "the folder is not split in two")

				entries, err := os.ReadDir(u.env.TrashDir())
				require.NoError(t, err)
				assert.Empty(t, entries, "nothing is left in the Trash")
			})
		}
	}
}

func TestRestoreOrderPutsFoldersBeforeTheirEntries(t *testing.T) {
	at := func(paths ...string) []RestoreItem {
		its := make([]RestoreItem, 0, len(paths))
		for _, path := range paths {
			its = append(its, RestoreItem{Entry: Trashed{Path: path}})
		}

		return its
	}

	paths := func(its []RestoreItem) []string {
		out := make([]string, 0, len(its))
		for _, it := range its {
			out = append(out, it.Entry.Path)
		}

		return out
	}

	tests := []struct{ give, want []string }{
		{nil, []string{}},
		{[]string{"/h/b", "/h/a"}, []string{"/h/b", "/h/a"}},
		{[]string{"/h/a/x", "/h/a"}, []string{"/h/a", "/h/a/x"}},
		{[]string{"/h/a/b/c/f", "/h/z", "/h/a/b/c", "/h/a/b"}, []string{"/h/a/b", "/h/a/b/c", "/h/a/b/c/f", "/h/z"}},
		{[]string{"/h/a", "/h/a/x", "/h/a"}, []string{"/h/a", "/h/a", "/h/a/x"}},
		{[]string{"/h/ab/x", "/h/a"}, []string{"/h/ab/x", "/h/a"}},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.want, paths(InRestoreOrder(at(tt.give...))), "%v", tt.give)
	}
}

// Two runs: the first trashed a file, a later one the folder the file
// had been in. The file does not go back into an empty folder made in
// place of the real one: the engine says which folder has to go first.
func TestRestoreDoesNotMakeAFolderThatIsInTheTrash(t *testing.T) {
	setup := func(t *testing.T) (*undoFixture, string, string, string, Trashed, Trashed) {
		t.Helper()

		u := newUndoFixture(t)

		dir := u.env.HomePath("Movies", "Project")
		raw := filepath.Join(dir, "raw.mov")
		cut := filepath.Join(dir, "cut.mov")

		write(t, raw, "raw")
		write(t, cut, "cut")

		file := u.trash(raw)   // Monday
		folder := u.trash(dir) // Tuesday

		return u, dir, raw, cut, file, folder
	}

	t.Run("the file alone is refused, and the folder is named", func(t *testing.T) {
		u, dir, raw, cut, file, folder := setup(t)

		for _, check := range [][]RestoreCheck{
			u.engine.PlanRestore(items(false, file)),
			u.engine.Survey([]Trashed{file}),
		} {
			require.ErrorIs(t, check[0].Err, ErrFolderInTrash)
			assert.True(t, check[0].InTrash)
			assert.Empty(t, check[0].Create, "the dry run does not promise a folder of its own making")

			var missing *FolderInTrashError

			require.ErrorAs(t, check[0].Err, &missing)
			assert.Equal(t, folder.Run, missing.Folder.Run)
			assert.Equal(t, dir, missing.Folder.Path)
			assert.Equal(t, "its folder is in the Trash too: restore that first", Explain(check[0].Err))
		}

		res := u.restore(items(true, file)...)[0]
		require.ErrorIs(t, res.Err, ErrFolderInTrash)
		assert.Equal(t, RestoreRefused, res.Outcome)
		assert.NoDirExists(t, dir, "no empty folder stands in the way of the real one")

		// One at a time, the folder first.
		u.both(nil, RestoreItem{Entry: folder})
		u.both(nil, RestoreItem{Entry: file})

		assert.Equal(t, "raw", read(t, raw))
		assert.Equal(t, "cut", read(t, cut))
	})

	t.Run("both in one plan, in either order", func(t *testing.T) {
		for _, fileFirst := range []bool{true, false} {
			u, _, raw, cut, file, folder := setup(t)

			its := items(false, folder, file)
			if fileFirst {
				its = items(false, file, folder)
			}

			checks, _ := u.agree(its)
			require.NoError(t, checks[0].Err)
			require.NoError(t, checks[1].Err)

			assert.Equal(t, "raw", read(t, raw))
			assert.Equal(t, "cut", read(t, cut))
		}
	})

	t.Run("a folder that left the Trash is not waited for", func(t *testing.T) {
		u, dir, raw, _, file, folder := setup(t)

		require.NoError(t, os.RemoveAll(folder.TrashPath))

		res := u.both(nil, RestoreItem{Entry: file})
		assert.Equal(t, []string{dir}, res.Created, "it is truly gone, so it is made again")
		assert.Equal(t, "raw", read(t, raw))
	})

	t.Run("a folder that cannot go back keeps the file in the Trash", func(t *testing.T) {
		u, dir, raw, _, file, folder := setup(t)

		// Something else has the name of the folder now.
		write(t, dir, "a file now")

		checks, _ := u.agree(items(false, file, folder))
		require.ErrorIs(t, checks[1].Err, ErrOccupied)
		require.ErrorIs(t, checks[0].Err, ErrNoParent)
		assert.Equal(t, "a file stands where its folder was", Explain(checks[0].Err))

		assert.Equal(t, "raw", read(t, file.TrashPath))
		assert.Equal(t, "a file now", read(t, dir))
		assert.False(t, envtest.Exists(t, raw))
	})
}

// The other order of trashing: the folder went first, was made again,
// and a file went from the new one, which is gone now too. The folder
// in the Trash is the only one there is: it goes back, and the file
// into it.
func TestRestoreIntoAFolderThatWasTrashedBeforeItsEntry(t *testing.T) {
	setup := func(t *testing.T) (*undoFixture, string, string, Trashed, Trashed) {
		t.Helper()

		u := newUndoFixture(t)

		dir := u.env.HomePath("Pictures", "album")
		write(t, filepath.Join(dir, "old.jpg"), "old")

		folder := u.trash(dir)

		later := filepath.Join(dir, "later.jpg")
		write(t, later, "later")

		return u, dir, later, folder, u.trash(later)
	}

	t.Run("the new folder is gone", func(t *testing.T) {
		u, dir, later, folder, file := setup(t)

		require.NoError(t, os.Remove(dir))

		check := u.engine.PlanRestore(items(false, file))[0]
		require.ErrorIs(t, check.Err, ErrFolderInTrash)

		checks, _ := u.agree(items(false, file, folder))
		require.NoError(t, checks[0].Err)
		require.NoError(t, checks[1].Err)
		assert.Empty(t, checks[0].Create)

		assert.Equal(t, "later", read(t, later))
		assert.Equal(t, "old", read(t, filepath.Join(dir, "old.jpg")))
	})

	t.Run("the new folder is still there", func(t *testing.T) {
		u, dir, later, folder, file := setup(t)

		checks, _ := u.agree(items(false, file, folder))
		require.NoError(t, checks[0].Err, "the file goes into the folder that is there")
		require.ErrorIs(t, checks[1].Err, ErrOccupied, "and the old folder is not merged into it")

		assert.Equal(t, "later", read(t, later))
		assert.NoFileExists(t, filepath.Join(dir, "old.jpg"))
		assert.Equal(t, "old", read(t, filepath.Join(folder.TrashPath, "old.jpg")))
	})
}

// A file, then its folder, then the folder above: three entries, each
// of which belongs inside the next.
func TestRestoreAChainOfFolders(t *testing.T) {
	u := newUndoFixture(t)

	top := u.env.HomePath("Documents", "a", "b")
	mid := filepath.Join(top, "c")
	leaf := filepath.Join(mid, "f.txt")

	write(t, leaf, "f")
	write(t, filepath.Join(top, "keep.txt"), "keep")

	file, folder, above := u.trash(leaf), u.trash(mid), u.trash(top)

	// With the outer folder in the plan and the inner one not, the
	// engine names the inner one.
	checks := u.engine.PlanRestore(items(false, file, above))
	require.NoError(t, checks[1].Err)

	var missing *FolderInTrashError

	require.ErrorAs(t, checks[0].Err, &missing)
	assert.Equal(t, mid, missing.Folder.Path)

	checks, _ = u.agree(items(false, file, folder, above))
	for _, check := range checks {
		require.NoError(t, check.Err)
		assert.Empty(t, check.Create)
	}

	assert.Equal(t, "f", read(t, leaf))
	assert.Equal(t, "keep", read(t, filepath.Join(top, "keep.txt")))
}

// What an earlier item of a plan does is what a later item finds: a
// folder it makes is there, a file it puts where a folder is needed is
// in the way.
func TestRestorePlanSeesWhatItsEarlierItemsLeave(t *testing.T) {
	t.Run("a folder made for the first item is used by the second", func(t *testing.T) {
		u := newUndoFixture(t)

		dir := u.env.HomePath("Documents", "gone")
		one, two := filepath.Join(dir, "one.txt"), filepath.Join(dir, "two.txt")

		write(t, one, "1")
		write(t, two, "2")

		first, second := u.trash(one), u.trash(two)

		require.NoError(t, os.Remove(dir))

		checks := u.engine.PlanRestore(items(false, first, second))
		require.NoError(t, checks[0].Err)
		require.NoError(t, checks[1].Err)
		assert.Equal(t, []string{dir}, checks[0].Create)
		assert.Empty(t, checks[1].Create, "the folder is made once, for the first of them")

		results := u.restore(items(false, first, second)...)
		assert.Equal(t, []string{dir}, results[0].Created)
		assert.Empty(t, results[1].Created)
		assert.Equal(t, "2", read(t, two))
	})

	t.Run("a file restored where a folder is needed", func(t *testing.T) {
		u := newUndoFixture(t)

		path := u.env.HomePath("Documents", "thing")
		write(t, path, "a file")

		asFile := u.trash(path)

		inside := filepath.Join(path, "inside.txt")
		write(t, inside, "inside")

		entry := u.trash(inside)

		require.NoError(t, os.Remove(path))

		checks, _ := u.agree(items(false, entry, asFile))
		require.NoError(t, checks[1].Err)
		require.ErrorIs(t, checks[0].Err, ErrNoParent)

		assert.Equal(t, "a file", read(t, path))
		assert.Equal(t, "inside", read(t, entry.TrashPath))
	})
}

// A folder that has to be made again gets the permissions any new
// folder of the user gets: the file creation mask decides, not a fixed
// mode.
func TestRecreatedFoldersFollowTheUmask(t *testing.T) {
	for _, mask := range []int{0o077, 0o027, 0o022} {
		u := newUndoFixture(t)

		dir := u.env.HomePath("Documents", "private", "deeper")
		file := filepath.Join(dir, "diary.txt")
		write(t, file, "x")

		entry := u.trash(file)

		require.NoError(t, os.RemoveAll(filepath.Dir(dir)))

		old := unix.Umask(mask)
		res := u.restore(RestoreItem{Entry: entry})[0]

		unix.Umask(old)

		require.NoError(t, res.Err)
		require.Len(t, res.Created, 2)

		for _, made := range res.Created {
			info, err := os.Stat(made)
			require.NoError(t, err)
			assert.Equal(t, os.FileMode(0o777&^mask), info.Mode().Perm(), "umask %03o: %s", mask, made)
		}
	}
}

// The user excluded a folder from cleaning after broom had trashed
// something from it. An exclusion says "never remove from here": it
// does not keep the user's own entry from coming back. What nothing
// may touch stays out of reach all the same.
func TestRestoreIntoAFolderExcludedSince(t *testing.T) {
	u := newUndoFixture(t)

	keep := u.env.HomePath("Projects", "keep")
	file := filepath.Join(keep, "data.db")
	deep := filepath.Join(keep, "gone", "deep.db")

	write(t, file, "x")
	write(t, deep, "y")

	entries := []Trashed{u.trash(file), u.trash(deep)}

	require.NoError(t, os.RemoveAll(filepath.Dir(deep)))

	// Excluded as the user would: the folder, the Trash for good
	// measure, and a path nothing may touch anyway.
	u.engine = New(u.env, WithExclusions([]string{keep, u.env.TrashDir(), u.env.HomePath(".ssh")}))

	// The exclusion still keeps the engine from removing there.
	other := filepath.Join(keep, "other.db")
	write(t, other, "z")
	require.ErrorIs(t, u.run(u.itemFor(u.trashRule, other, core.DisposalTrash))[0].Err, ErrProtected)

	for _, entry := range entries {
		u.both(nil, RestoreItem{Entry: entry})
	}

	assert.Equal(t, "x", read(t, file))
	assert.Equal(t, "y", read(t, deep), "a folder that had gone is made again there too")

	// The hard list is not the user's to lift, and is not lifted.
	victim := u.env.HomePath("Documents", "key")
	write(t, victim, "k")

	entry := u.trash(victim)

	data, err := os.ReadFile(LogPath(u.env))
	require.NoError(t, err)

	target := u.env.HomePath(".ssh", "authorized_keys")
	forged := strings.ReplaceAll(string(data), `"path":"`+entry.Path+`"`, `"path":"`+target+`"`)
	require.NoError(t, os.WriteFile(LogPath(u.env), []byte(forged), 0o600))

	res := u.both(ErrProtected, RestoreItem{Entry: u.newest()})
	assert.Equal(t, RestoreRefused, res.Outcome)
	assert.False(t, envtest.Exists(t, target))
}

// A line that was cut short (a full disk, a run killed in the middle
// of a write) has no end. The next record is not glued to it and lost.
func TestLogRecordAfterATornLine(t *testing.T) {
	u := newUndoFixture(t)

	envtest.Mkdir(t, u.env.LogDir())
	require.NoError(t, os.WriteFile(LogPath(u.env), []byte(`{"v":2,"time":"2026-01-01T00:00:00Z","event":"sta`), 0o600))

	doc := u.env.HomePath("Documents", "a.txt")
	write(t, doc, "a")

	results := u.run(u.itemFor(u.trashRule, doc, core.DisposalTrash))
	require.NoError(t, results[0].Err)

	// The run is killed before it writes the outcome.
	u.rewriteLog(func(line string) bool { return !strings.Contains(line, `"event":"done"`) })

	h := u.history()
	assert.Equal(t, 1, h.Unread, "the torn line is the only one lost")
	require.Len(t, h.Runs, 1, "the line that announced the move is whole")
	require.Len(t, h.Runs[0].Trashed, 1)

	u.both(nil, RestoreItem{Entry: h.Runs[0].Trashed[0]})
	assert.Equal(t, "a", read(t, doc))

	// A log that ends as it should is left as it is.
	before, err := os.ReadFile(LogPath(u.env))
	require.NoError(t, err)

	log, err := openLog(u.env)
	require.NoError(t, err)
	require.NoError(t, log.Close())

	after, err := os.ReadFile(LogPath(u.env))
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
}

// Two names that differ only in letter case are two entries where the
// volume tells them apart, and the dry run knows it.
func TestRestorePlanWhereLetterCaseMatters(t *testing.T) {
	u := newUndoFixture(t)

	lower := u.env.HomePath("Documents", "readme.txt")
	upper := u.env.HomePath("Documents", "README.txt")

	write(t, lower, "lower")
	write(t, upper, "upper")

	if read(t, lower) != "lower" {
		t.Skip("this volume takes the two names for one")
	}

	results := u.run(
		u.itemFor(u.trashRule, lower, core.DisposalTrash),
		u.itemFor(u.trashRule, upper, core.DisposalTrash),
	)
	require.NoError(t, results[0].Err)
	require.NoError(t, results[1].Err)

	run := u.history().Runs[0]

	checks, _ := u.agree(items(false, run.Trashed[0], run.Trashed[1]))
	require.NoError(t, checks[0].Err)
	require.NoError(t, checks[1].Err)

	assert.Equal(t, "lower", read(t, lower))
	assert.Equal(t, "upper", read(t, upper))
}

// Where the volume does not tell them apart, the dry run does not
// promise two entries the same place: the second finds it taken.
func TestRestorePlanWhereLetterCaseDoesNotMatter(t *testing.T) {
	u := newUndoFixture(t)

	lower := u.env.HomePath("Documents", "readme.txt")
	upper := u.env.HomePath("Documents", "README.txt")

	write(t, lower, "lower")

	if !envtest.Exists(t, upper) {
		t.Skip("this volume tells the two names apart")
	}

	first := u.trash(lower)

	write(t, upper, "upper")

	second := u.trash(upper)

	checks, _ := u.agree(items(false, first, second))
	require.NoError(t, checks[0].Err)
	require.ErrorIs(t, checks[1].Err, ErrOccupied)

	assert.Equal(t, "lower", read(t, lower))
	assert.Equal(t, "upper", read(t, second.TrashPath))
}

// The log names an object by inode and creation time. A line without
// a creation time, where the filesystem records one, leaves the inode
// number alone to tell: not enough to move anything on.
func TestRestoreNeedsTheCreationTimeOfTheLog(t *testing.T) {
	u := newUndoFixture(t)

	doc := u.env.HomePath("Documents", "a.txt")
	write(t, doc, "a")

	entry := u.trash(doc)
	if entry.Born == 0 {
		t.Skip("this filesystem records no creation time")
	}

	data, err := os.ReadFile(LogPath(u.env))
	require.NoError(t, err)

	forged := strings.ReplaceAll(string(data), `"born":`+strconv.FormatInt(entry.Born, 10)+`,`, ``)
	require.NotEqual(t, string(data), forged)
	require.NoError(t, os.WriteFile(LogPath(u.env), []byte(forged), 0o600))

	now := u.newest()
	require.Zero(t, now.Born)

	check := u.engine.PlanRestore(items(false, now))[0]
	require.ErrorIs(t, check.Err, ErrNoIdentity)
	assert.False(t, check.InTrash)
	assert.Equal(t, "the log has no creation time to recognize it by", Explain(check.Err))

	res := u.restore(items(true, now)...)[0]
	require.ErrorIs(t, res.Err, ErrNoIdentity)
	assert.Equal(t, RestoreRefused, res.Outcome)
	assert.False(t, envtest.Exists(t, doc))
	assert.Equal(t, "a", read(t, entry.TrashPath))
}

// The Trash holds two folders that were at the same path one after
// the other. A file that left the first one before it was trashed
// waits for that one, not for the most recent folder of the name: the
// log tells them apart by where the file's own line stands.
func TestRestoreWaitsForTheFolderTheEntryWasIn(t *testing.T) {
	setup := func(t *testing.T) (*undoFixture, string, Trashed, Trashed, Trashed) {
		t.Helper()

		u := newUndoFixture(t)

		dir := u.env.HomePath("Pictures", "album")
		write(t, filepath.Join(dir, "first.jpg"), "first")
		write(t, filepath.Join(dir, "kept.jpg"), "kept")

		file := u.trash(filepath.Join(dir, "first.jpg"))
		first := u.trash(dir)

		// Another folder takes the name, and goes to the Trash as well.
		write(t, filepath.Join(dir, "second.jpg"), "second")

		return u, dir, file, first, u.trash(dir)
	}

	t.Run("the folder it was in, not the most recent one", func(t *testing.T) {
		u, dir, file, first, second := setup(t)

		check := u.engine.PlanRestore(items(false, file))[0]

		var missing *FolderInTrashError

		require.ErrorAs(t, check.Err, &missing)
		assert.Equal(t, first.TrashPath, missing.Folder.TrashPath, "the folder the file was in")
		assert.NotEqual(t, second.TrashPath, missing.Folder.TrashPath, "not the one trashed last")

		checks, _ := u.agree(items(false, file, first))
		require.NoError(t, checks[0].Err)
		require.NoError(t, checks[1].Err)

		assert.Equal(t, "first", read(t, filepath.Join(dir, "first.jpg")))
		assert.Equal(t, "kept", read(t, filepath.Join(dir, "kept.jpg")), "what else was in its folder is back")
		assert.NoFileExists(t, filepath.Join(dir, "second.jpg"), "the later folder stays where it is")
		assert.Equal(t, "second", read(t, filepath.Join(second.TrashPath, "second.jpg")))
	})

	t.Run("put back and trashed again, it is still that folder", func(t *testing.T) {
		u := newUndoFixture(t)

		dir := u.env.HomePath("Pictures", "album")
		write(t, filepath.Join(dir, "first.jpg"), "first")
		write(t, filepath.Join(dir, "kept.jpg"), "kept")

		file := u.trash(filepath.Join(dir, "first.jpg"))
		first := u.trash(dir)

		// The folder goes back and into the Trash once more: a new entry
		// of the log, and the same folder.
		require.NoError(t, u.restore(items(false, first)...)[0].Err)

		again := u.trash(dir)
		require.Equal(t, first.Ino, again.Ino)

		// Then another folder takes the name and is trashed last of all.
		write(t, filepath.Join(dir, "second.jpg"), "second")

		second := u.trash(dir)

		check := u.engine.PlanRestore(items(false, file))[0]

		var missing *FolderInTrashError

		require.ErrorAs(t, check.Err, &missing)
		assert.Equal(t, again.Run, missing.Folder.Run, "the entry of the log that has the folder now")
		assert.Equal(t, again.TrashPath, missing.Folder.TrashPath)
		assert.NotEqual(t, second.TrashPath, missing.Folder.TrashPath)
	})

	t.Run("its own folder is gone from the Trash: the other one still stands in the way", func(t *testing.T) {
		u, dir, file, first, second := setup(t)

		require.NoError(t, os.RemoveAll(first.TrashPath))

		check := u.engine.PlanRestore(items(false, file))[0]

		var missing *FolderInTrashError

		require.ErrorAs(t, check.Err, &missing, "an empty folder is not made in place of one in the Trash")
		assert.Equal(t, second.TrashPath, missing.Folder.TrashPath)
		assert.NoDirExists(t, dir)
	})
}
