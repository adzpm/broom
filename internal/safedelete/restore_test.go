package safedelete

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// undoFixture trashes entries through the engine and reads them back
// from the removal log, the way an undo does. Its clock moves, so
// every run has its own identifier, as on a real machine.
type undoFixture struct {
	*fixture

	trashRule core.Rule
}

func newUndoFixture(t *testing.T) *undoFixture {
	t.Helper()

	f := newFixture(t)

	tick := 0
	f.env.Now = func() time.Time {
		tick++

		return envtest.Epoch.Add(time.Duration(tick) * time.Second)
	}
	f.engine = New(f.env)

	return &undoFixture{
		fixture: f,
		trashRule: core.Rule{
			ID: "user-files", Disposal: core.DisposalTrash,
			Roots: []core.Root{{Path: f.env.Home}, {Path: filepath.Join(f.env.Root, "Shared")}},
		},
	}
}

// write creates a file with the given content, and its directories.
func write(t *testing.T, path, content string) {
	t.Helper()

	envtest.Mkdir(t, filepath.Dir(path))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func read(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	require.NoError(t, err)

	return string(data)
}

// trash moves a path to the Trash and returns the entry as the log
// has it.
func (u *undoFixture) trash(path string) Trashed {
	u.t.Helper()

	results := u.run(u.itemFor(u.trashRule, path, core.DisposalTrash))
	require.NoError(u.t, results[0].Err)

	entry := u.newest()
	require.Equal(u.t, path, entry.Path)
	require.Equal(u.t, results[0].TrashPath, entry.TrashPath)

	return entry
}

func (u *undoFixture) history() History {
	u.t.Helper()

	h, err := ReadHistory(u.env)
	require.NoError(u.t, err)

	return h
}

// newest returns the last entry of the most recent run.
func (u *undoFixture) newest() Trashed {
	u.t.Helper()

	h := u.history()
	require.NotEmpty(u.t, h.Runs)
	require.NotEmpty(u.t, h.Runs[0].Trashed)

	return h.Runs[0].Trashed[len(h.Runs[0].Trashed)-1]
}

func (u *undoFixture) restore(items ...RestoreItem) []RestoreResult {
	u.t.Helper()

	results, err := u.engine.Restore(context.Background(), items, nil)
	require.NoError(u.t, err)
	require.Len(u.t, results, len(items))

	return results
}

// both runs the dry run and the real run and checks that they agree.
func (u *undoFixture) both(want error, item RestoreItem) RestoreResult {
	u.t.Helper()

	check := u.engine.PlanRestore([]RestoreItem{item})[0]
	res := u.restore(item)[0]

	if want == nil {
		require.NoError(u.t, check.Err)
		require.NoError(u.t, res.Err)
		assert.Equal(u.t, check.Dest, res.Dest, "the dry run named the destination")
		assert.Equal(u.t, check.Create, res.Created, "and the directories to make")
	} else {
		require.ErrorIs(u.t, check.Err, want)
		require.ErrorIs(u.t, res.Err, want)
	}

	return res
}

// records returns every record of the log.
func (u *undoFixture) records() []LogRecord {
	u.t.Helper()

	data, err := os.ReadFile(LogPath(u.env))
	require.NoError(u.t, err)

	var records []LogRecord

	for line := range strings.Lines(string(data)) {
		var rec LogRecord

		require.NoError(u.t, json.Unmarshal([]byte(line), &rec))

		records = append(records, rec)
	}

	return records
}

// rewriteLog keeps the lines of the log that keep accepts.
func (u *undoFixture) rewriteLog(keep func(line string) bool) {
	u.t.Helper()

	data, err := os.ReadFile(LogPath(u.env))
	require.NoError(u.t, err)

	var out bytes.Buffer

	for line := range strings.Lines(string(data)) {
		if keep(line) {
			out.WriteString(line)
		}
	}

	require.NoError(u.t, os.WriteFile(LogPath(u.env), out.Bytes(), 0o600))
}

// appendLog adds a record to the log as if a run had written it.
func (u *undoFixture) appendLog(rec LogRecord) {
	u.t.Helper()

	line, err := json.Marshal(rec)
	require.NoError(u.t, err)

	envtest.Mkdir(u.t, u.env.LogDir())

	file, err := os.OpenFile(LogPath(u.env), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	require.NoError(u.t, err)

	defer file.Close()

	_, err = file.Write(append(line, '\n'))
	require.NoError(u.t, err)
}

func TestRestoreRoundTrip(t *testing.T) {
	u := newUndoFixture(t)

	file := u.env.HomePath("Documents", "work", "report.pdf")
	dir := u.env.HomePath("Movies", "holiday")
	link := u.env.HomePath("Documents", "shortcut")

	write(t, file, "the report")
	write(t, filepath.Join(dir, "day one", "clip.mov"), "a clip")
	envtest.Symlink(t, u.outside, link)

	entries := []Trashed{u.trash(file), u.trash(dir), u.trash(link)}

	for _, path := range []string{file, dir, link} {
		require.False(t, envtest.Exists(t, path))
	}

	items := make([]RestoreItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, RestoreItem{Entry: entry})
	}

	for _, check := range u.engine.PlanRestore(items) {
		require.NoError(t, check.Err)
		assert.True(t, check.InTrash)
		assert.Equal(t, check.Item.Entry.Path, check.Dest)
		assert.False(t, check.Occupied)
		assert.Empty(t, check.Create)
	}

	require.False(t, envtest.Exists(t, file), "a dry run moves nothing")

	for i, res := range u.restore(items...) {
		require.NoError(t, res.Err)
		assert.Equal(t, RestoreDone, res.Outcome)
		assert.Equal(t, entries[i].Path, res.Dest)
		assert.Empty(t, res.Created)
		assert.False(t, envtest.Exists(t, entries[i].TrashPath), "the entry left the Trash")
	}

	assert.Equal(t, "the report", read(t, file))
	assert.Equal(t, "a clip", read(t, filepath.Join(dir, "day one", "clip.mov")), "content travels intact")

	target, err := os.Readlink(link)
	require.NoError(t, err)
	assert.Equal(t, u.outside, target, "a link comes back as a link")
	u.preciousIntact()

	// The same object came back, not a copy.
	var st unix.Stat_t

	require.NoError(t, unix.Lstat(file, &st))
	assert.Equal(t, entries[0].Ino, st.Ino)
}

func TestRestoreIsLogged(t *testing.T) {
	u := newUndoFixture(t)

	file := u.env.HomePath("Documents", "report.pdf")
	write(t, file, "x")

	entry := u.trash(file)
	u.restore(RestoreItem{Entry: entry})

	records := u.records()
	require.Len(t, records, 4)

	start, done := records[2], records[3]

	assert.Equal(t, EventRestoreStart, start.Event)
	assert.Equal(t, EventRestore, done.Event)

	for _, rec := range []LogRecord{start, done} {
		assert.Equal(t, LogVersion, rec.Version)
		assert.Equal(t, 2, rec.Version)
		assert.Equal(t, file, rec.Path, "the original path")
		assert.Equal(t, entry.TrashPath, rec.TrashPath, "where it was taken from")
		assert.Equal(t, file, rec.RestoredTo, "where it went")
		assert.Equal(t, entry.Run, rec.UndoRun, "the item it undoes")
		require.NotNil(t, rec.UndoSeq)
		assert.Equal(t, entry.Seq, *rec.UndoSeq)
		assert.NotEqual(t, entry.Run, rec.Run, "a restore is a run of its own")
		assert.Equal(t, entry.Ino, rec.Ino)
		assert.Equal(t, "test", rec.Module)
		assert.Equal(t, "user-files", rec.Rule)
	}

	assert.Empty(t, start.Result)
	assert.Equal(t, "restored", done.Result)

	// The log now says the entry is back, and it is not offered again.
	again := u.newest()
	require.NotNil(t, again.Restored)
	assert.Equal(t, file, again.Restored.To)

	check := u.engine.PlanRestore([]RestoreItem{{Entry: entry}})[0]
	require.ErrorIs(t, check.Err, ErrRestored)
	assert.False(t, check.InTrash)

	res := u.restore(RestoreItem{Entry: entry})[0]
	require.ErrorIs(t, res.Err, ErrRestored)
	assert.Equal(t, RestoreRefused, res.Outcome)
	assert.Equal(t, "x", read(t, file))
}

// Three files of the same name went to the Trash under three names.
// Each one comes back to its own place with its own content.
func TestRestoreAfterNameCollisionsInTheTrash(t *testing.T) {
	u := newUndoFixture(t)

	write(t, filepath.Join(u.env.TrashDir(), "report.pdf"), "already in the Trash")

	folders := []string{"one", "two", "three"}
	paths := make([]string, 0, len(folders))
	entries := make([]Trashed, 0, len(folders))

	for _, folder := range folders {
		path := u.env.HomePath("Documents", folder, "report.pdf")
		write(t, path, "from "+folder)

		paths = append(paths, path)
		entries = append(entries, u.trash(path))
	}

	names := make(map[string]bool)
	for _, entry := range entries {
		names[entry.TrashPath] = true
	}

	require.Len(t, names, 3, "three different names in the Trash")

	// Out of order, to make sure nothing goes by name alone.
	for _, i := range []int{1, 2, 0} {
		res := u.both(nil, RestoreItem{Entry: entries[i]})
		assert.Equal(t, paths[i], res.Dest)
	}

	for i, folder := range folders {
		assert.Equal(t, "from "+folder, read(t, paths[i]))
	}

	assert.Equal(t, "already in the Trash", read(t, filepath.Join(u.env.TrashDir(), "report.pdf")),
		"what was in the Trash before stays there")
}

func TestRestoreNeverReplacesWhatIsAtTheOriginalPath(t *testing.T) {
	u := newUndoFixture(t)

	file := u.env.HomePath("Documents", "report.pdf")
	write(t, file, "old")

	entry := u.trash(file)

	write(t, file, "new")

	t.Run("left in the Trash unless asked to keep both", func(t *testing.T) {
		check := u.engine.PlanRestore([]RestoreItem{{Entry: entry}})[0]
		require.ErrorIs(t, check.Err, ErrOccupied)
		assert.True(t, check.InTrash)
		assert.True(t, check.Occupied)

		res := u.restore(RestoreItem{Entry: entry})[0]
		require.ErrorIs(t, res.Err, ErrOccupied)
		assert.Equal(t, RestoreSkipped, res.Outcome)

		assert.Equal(t, "new", read(t, file))
		assert.Equal(t, "old", read(t, entry.TrashPath))
	})

	t.Run("put next to it under a new name", func(t *testing.T) {
		second := u.env.HomePath("Documents", "report 2.pdf")
		write(t, second, "also new")

		item := RestoreItem{Entry: entry, KeepBoth: true}

		check := u.engine.PlanRestore([]RestoreItem{item})[0]
		require.NoError(t, check.Err)
		assert.True(t, check.Occupied)
		assert.Equal(t, u.env.HomePath("Documents", "report 3.pdf"), check.Dest)

		res := u.restore(item)[0]
		require.NoError(t, res.Err)
		assert.Equal(t, check.Dest, res.Dest)

		assert.Equal(t, "new", read(t, file))
		assert.Equal(t, "also new", read(t, second))
		assert.Equal(t, "old", read(t, res.Dest))

		last := u.records()
		assert.Equal(t, res.Dest, last[len(last)-1].RestoredTo, "the log names the path the entry got")
	})
}

func TestRestoreNeverMergesDirectories(t *testing.T) {
	u := newUndoFixture(t)

	dir := u.env.HomePath("Pictures", "album")
	write(t, filepath.Join(dir, "old.jpg"), "old")

	entry := u.trash(dir)

	// An empty directory would be replaced by a plain rename.
	envtest.Mkdir(t, dir)

	res := u.both(ErrOccupied, RestoreItem{Entry: entry})
	assert.Equal(t, RestoreSkipped, res.Outcome)
	assert.DirExists(t, dir)
	assert.NoFileExists(t, filepath.Join(dir, "old.jpg"))

	write(t, filepath.Join(dir, "new.jpg"), "new")

	res = u.both(nil, RestoreItem{Entry: entry, KeepBoth: true})
	assert.Equal(t, u.env.HomePath("Pictures", "album 2"), res.Dest)
	assert.Equal(t, "old", read(t, filepath.Join(res.Dest, "old.jpg")))
	assert.Equal(t, "new", read(t, filepath.Join(dir, "new.jpg")))
	assert.NoFileExists(t, filepath.Join(dir, "old.jpg"), "nothing was merged into the directory that is there")
}

func TestRestoreNames(t *testing.T) {
	tests := []struct {
		name    string
		attempt int
		want    string
	}{
		{"file.txt", 1, "file.txt"},
		{"file.txt", 2, "file 2.txt"},
		{"file.txt", 11, "file 11.txt"},
		{"archive.tar.gz", 2, "archive.tar 2.gz"},
		{"folder", 3, "folder 3"},
		{".hidden", 2, ".hidden 2"},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.want, restoreName(tt.name, tt.attempt))
	}
}

func TestRestoreRecreatesMissingFoldersInsideTheHome(t *testing.T) {
	u := newUndoFixture(t)

	top := u.env.HomePath("Documents", "projects")
	file := filepath.Join(top, "2026", "plan", "notes.txt")
	write(t, file, "notes")

	entry := u.trash(file)

	require.NoError(t, os.RemoveAll(top))

	want := []string{top, filepath.Join(top, "2026"), filepath.Join(top, "2026", "plan")}

	check := u.engine.PlanRestore([]RestoreItem{{Entry: entry}})[0]
	require.NoError(t, check.Err)
	assert.Equal(t, want, check.Create)
	assert.NoDirExists(t, top, "a dry run makes nothing")

	res := u.restore(RestoreItem{Entry: entry})[0]
	require.NoError(t, res.Err)
	assert.Equal(t, want, res.Created, "what was made is reported")
	assert.Equal(t, "notes", read(t, file))

	umask := unix.Umask(0)
	unix.Umask(umask)

	for _, dir := range want {
		var st unix.Stat_t

		require.NoError(t, unix.Lstat(dir, &st))
		assert.Equal(t, uint32(os.Getuid()), st.Uid, "owned by the user")
		assert.Equal(t, os.FileMode(0o777&^umask), os.FileMode(st.Mode).Perm(), "default permissions")
	}

	records := u.records()
	assert.Equal(t, want, records[len(records)-1].Created, "and logged")
}

func TestRestoreDoesNotRecreateFoldersOutsideTheHome(t *testing.T) {
	u := newUndoFixture(t)

	folder := filepath.Join(u.env.Root, "Shared", "project")
	file := filepath.Join(folder, "data.bin")
	write(t, file, "data")

	entry := u.trash(file)

	t.Run("a folder that is still there is used", func(t *testing.T) {
		u.both(nil, RestoreItem{Entry: entry})
		assert.Equal(t, "data", read(t, file))
	})

	entry = u.trash(file)

	require.NoError(t, os.RemoveAll(folder))

	t.Run("a folder that is gone is not made again", func(t *testing.T) {
		res := u.both(ErrNoParent, RestoreItem{Entry: entry})
		assert.Equal(t, RestoreRefused, res.Outcome)
		assert.Empty(t, res.Created)
		assert.NoDirExists(t, folder)
		assert.Equal(t, "data", read(t, entry.TrashPath), "the entry stays in the Trash")
		assert.Contains(t, Explain(res.Err), "only inside the home directory")
	})
}

func TestRestoreIntoAFolderThatBecameAFile(t *testing.T) {
	u := newUndoFixture(t)

	folder := u.env.HomePath("Documents", "drafts")
	file := filepath.Join(folder, "a.txt")
	write(t, file, "a")

	entry := u.trash(file)

	require.NoError(t, os.RemoveAll(folder))
	write(t, folder, "now a file")

	res := u.both(ErrNoParent, RestoreItem{Entry: entry, KeepBoth: true})
	assert.Equal(t, "a file stands where its folder was", Explain(res.Err))
	assert.Equal(t, "now a file", read(t, folder))
	assert.Equal(t, "a", read(t, entry.TrashPath))
}

// The name in the Trash is not the entry: what is restored is the
// object the log describes, or nothing.
func TestRestoreRefusesAnotherObjectUnderTheSameName(t *testing.T) {
	u := newUndoFixture(t)

	file := u.env.HomePath("Documents", "report.pdf")
	write(t, file, "the real one")

	entry := u.trash(file)

	// The user took the entry out of the Trash by hand, and something
	// else of the same name was thrown away later.
	elsewhere := u.env.HomePath("Desktop", "report.pdf")
	envtest.Mkdir(t, filepath.Dir(elsewhere))
	require.NoError(t, os.Rename(entry.TrashPath, elsewhere))
	write(t, entry.TrashPath, "an impostor")

	check := u.engine.PlanRestore([]RestoreItem{{Entry: entry}})[0]
	require.ErrorIs(t, check.Err, ErrReplaced)
	assert.False(t, check.InTrash)

	res := u.restore(RestoreItem{Entry: entry})[0]
	require.ErrorIs(t, res.Err, ErrReplaced)
	assert.Equal(t, RestoreRefused, res.Outcome)

	assert.False(t, envtest.Exists(t, file), "nothing was put at the original path")
	assert.Equal(t, "an impostor", read(t, entry.TrashPath))
	assert.Equal(t, "the real one", read(t, elsewhere))
}

func TestRestoreNeverFollowsALink(t *testing.T) {
	t.Run("the folder of the original path is a link now", func(t *testing.T) {
		u := newUndoFixture(t)

		folder := u.env.HomePath("Documents", "work")
		file := filepath.Join(folder, "report.pdf")
		write(t, file, "x")

		entry := u.trash(file)

		require.NoError(t, os.RemoveAll(folder))
		require.NoError(t, os.Symlink(u.outside, folder))

		res := u.both(ErrSymlinkInPath, RestoreItem{Entry: entry, KeepBoth: true})
		assert.Equal(t, RestoreRefused, res.Outcome)
		assert.NoFileExists(t, filepath.Join(u.outside, "report.pdf"), "nothing went through the link")
		assert.Equal(t, "x", read(t, entry.TrashPath))
		u.preciousIntact()
	})

	t.Run("a folder higher up is a link now", func(t *testing.T) {
		u := newUndoFixture(t)

		file := u.env.HomePath("Documents", "a", "b", "report.pdf")
		write(t, file, "x")

		entry := u.trash(file)

		require.NoError(t, os.RemoveAll(u.env.HomePath("Documents", "a")))
		envtest.Mkdir(t, filepath.Join(u.outside, "b"))
		require.NoError(t, os.Symlink(u.outside, u.env.HomePath("Documents", "a")))

		u.both(ErrSymlinkInPath, RestoreItem{Entry: entry})
		assert.NoFileExists(t, filepath.Join(u.outside, "b", "report.pdf"))
	})

	t.Run("the Trash is a link now", func(t *testing.T) {
		u := newUndoFixture(t)

		file := u.env.HomePath("Documents", "report.pdf")
		write(t, file, "x")

		entry := u.trash(file)

		moved := filepath.Join(u.env.Root, "moved-trash")
		require.NoError(t, os.Rename(u.env.TrashDir(), moved))
		require.NoError(t, os.Symlink(moved, u.env.TrashDir()))

		u.both(ErrSymlinkInPath, RestoreItem{Entry: entry})
		assert.False(t, envtest.Exists(t, file))
		assert.Equal(t, "x", read(t, filepath.Join(moved, "report.pdf")))
	})

	t.Run("a link has the name of the entry in the Trash", func(t *testing.T) {
		u := newUndoFixture(t)

		file := u.env.HomePath("Documents", "report.pdf")
		write(t, file, "x")

		entry := u.trash(file)

		// Moved aside, not removed: an inode number that is free again
		// may be given to the link, and only macOS has a creation time
		// to tell the two apart.
		require.NoError(t, os.Rename(entry.TrashPath, filepath.Join(u.env.TrashDir(), "aside")))
		require.NoError(t, os.Symlink(filepath.Join(u.outside, "precious.txt"), entry.TrashPath))

		u.both(ErrReplaced, RestoreItem{Entry: entry})
		assert.False(t, envtest.Exists(t, file))
		u.preciousIntact()
	})
}

// The worst moment for a change is after every check and right before
// the move. The move goes by descriptor on both sides, refuses to
// replace, and is verified afterwards.
func TestRestoreWhenTheDiskChangesAtTheLastMoment(t *testing.T) {
	setup := func(t *testing.T) (*undoFixture, string, string, Trashed) {
		t.Helper()

		u := newUndoFixture(t)

		folder := u.env.HomePath("Documents", "work")
		file := filepath.Join(folder, "report.pdf")
		write(t, file, "the real one")

		return u, folder, file, u.trash(file)
	}

	t.Run("a link is swapped in for the folder", func(t *testing.T) {
		u, folder, file, entry := setup(t)

		aside := u.env.HomePath("Documents", "work-moved")

		u.engine.beforeMove = func() {
			require.NoError(t, os.Rename(folder, aside))
			require.NoError(t, os.Symlink(u.outside, folder))
		}

		res := u.restore(RestoreItem{Entry: entry})[0]
		require.NoError(t, res.Err)

		assert.NoFileExists(t, filepath.Join(u.outside, "report.pdf"), "the link was not followed")
		assert.False(t, envtest.Exists(t, file))
		assert.Equal(t, "the real one", read(t, filepath.Join(aside, "report.pdf")),
			"the entry went into the folder that was checked, wherever it is now")
		u.preciousIntact()
	})

	t.Run("another object takes the name in the Trash", func(t *testing.T) {
		u, _, file, entry := setup(t)

		hidden := filepath.Join(u.env.TrashDir(), "hidden")

		u.engine.beforeMove = func() {
			require.NoError(t, os.Rename(entry.TrashPath, hidden))
			require.NoError(t, os.WriteFile(entry.TrashPath, []byte("an impostor"), 0o600))
		}

		res := u.restore(RestoreItem{Entry: entry})[0]
		require.ErrorIs(t, res.Err, ErrReplaced)
		assert.Equal(t, RestoreFailed, res.Outcome)

		assert.False(t, envtest.Exists(t, file), "what was moved by mistake went back")
		assert.Equal(t, "an impostor", read(t, entry.TrashPath))
		assert.Equal(t, "the real one", read(t, hidden))
	})

	t.Run("something appears at the original path", func(t *testing.T) {
		u, _, file, entry := setup(t)

		u.engine.beforeMove = func() {
			if !envtest.Exists(t, file) {
				require.NoError(t, os.WriteFile(file, []byte("new"), 0o600))
			}
		}

		res := u.restore(RestoreItem{Entry: entry})[0]
		require.ErrorIs(t, res.Err, ErrOccupied)
		assert.Equal(t, RestoreSkipped, res.Outcome)
		assert.Equal(t, "new", read(t, file))
		assert.Equal(t, "the real one", read(t, entry.TrashPath))

		res = u.restore(RestoreItem{Entry: entry, KeepBoth: true})[0]
		require.NoError(t, res.Err)
		assert.Equal(t, u.env.HomePath("Documents", "work", "report 2.pdf"), res.Dest)
		assert.Equal(t, "new", read(t, file))
		assert.Equal(t, "the real one", read(t, res.Dest))
	})

	t.Run("the entry leaves the Trash", func(t *testing.T) {
		u, _, file, entry := setup(t)

		u.engine.beforeMove = func() { require.NoError(t, os.Remove(entry.TrashPath)) }

		res := u.restore(RestoreItem{Entry: entry})[0]
		require.ErrorIs(t, res.Err, ErrNotInTrash)
		assert.Equal(t, RestoreSkipped, res.Outcome)
		assert.False(t, envtest.Exists(t, file))
	})

	t.Run("a folder made for the entry is taken away when the entry does not arrive", func(t *testing.T) {
		u, folder, _, entry := setup(t)

		require.NoError(t, os.RemoveAll(folder))

		u.engine.beforeMove = func() { require.NoError(t, os.Remove(entry.TrashPath)) }

		res := u.restore(RestoreItem{Entry: entry})[0]
		require.ErrorIs(t, res.Err, ErrNotInTrash)
		assert.Empty(t, res.Created)
		assert.NoDirExists(t, folder, "no empty folder is left behind")
	})
}

func TestRestoreFromAnEmptiedTrash(t *testing.T) {
	u := newUndoFixture(t)

	kept := u.env.HomePath("Documents", "kept.txt")
	gone := u.env.HomePath("Documents", "gone.txt")

	write(t, kept, "kept")
	write(t, gone, "gone")

	// One run trashes both; the Trash is then emptied in part.
	results := u.run(
		u.itemFor(u.trashRule, kept, core.DisposalTrash),
		u.itemFor(u.trashRule, gone, core.DisposalTrash),
	)
	require.NoError(t, os.Remove(results[1].TrashPath))

	run := u.history().Runs[0]
	require.Len(t, run.Trashed, 2)

	items := []RestoreItem{{Entry: run.Trashed[0]}, {Entry: run.Trashed[1]}}

	checks := u.engine.PlanRestore(items)
	require.NoError(t, checks[0].Err)
	require.ErrorIs(t, checks[1].Err, ErrNotInTrash)
	assert.False(t, checks[1].InTrash)

	restored := u.restore(items...)
	require.NoError(t, restored[0].Err)
	require.ErrorIs(t, restored[1].Err, ErrNotInTrash)
	assert.Equal(t, RestoreSkipped, restored[1].Outcome, "nothing to do is not a failure")

	assert.Equal(t, "kept", read(t, kept))
	assert.False(t, envtest.Exists(t, gone))

	t.Run("the whole Trash is gone", func(t *testing.T) {
		entry := u.trash(kept)

		require.NoError(t, os.RemoveAll(u.env.TrashDir()))

		u.both(ErrNotInTrash, RestoreItem{Entry: entry})
		assert.NoDirExists(t, u.env.TrashDir(), "a restore does not make a Trash")
	})
}

// A run that was killed, or ran out of disk, between the line that
// announces a move and the line with the outcome.
func TestRestoreFromAStartLineWithoutAnOutcome(t *testing.T) {
	notDone := func(line string) bool { return !strings.Contains(line, `"event":"done"`) }

	t.Run("the entry was moved", func(t *testing.T) {
		u := newUndoFixture(t)

		// The name is taken, so the entry goes under another one: the
		// start line is all that says which.
		write(t, filepath.Join(u.env.TrashDir(), "report.pdf"), "older")

		file := u.env.HomePath("Documents", "report.pdf")
		write(t, file, "x")

		moved := u.trash(file).TrashPath
		u.rewriteLog(notDone)

		entry := u.newest()
		assert.True(t, entry.Unfinished)
		assert.Equal(t, moved, entry.TrashPath)
		assert.NotEqual(t, filepath.Join(u.env.TrashDir(), "report.pdf"), moved)

		u.both(nil, RestoreItem{Entry: entry})
		assert.Equal(t, "x", read(t, file))
		assert.Equal(t, "older", read(t, filepath.Join(u.env.TrashDir(), "report.pdf")))
	})

	t.Run("the entry was never moved", func(t *testing.T) {
		u := newUndoFixture(t)

		file := u.env.HomePath("Documents", "report.pdf")
		write(t, file, "x")

		entry := u.trash(file)
		u.rewriteLog(notDone)

		// As if the run had died right after announcing the move.
		require.NoError(t, os.Rename(entry.TrashPath, file))

		res := u.both(ErrNotInTrash, RestoreItem{Entry: u.newest()})
		assert.Equal(t, RestoreSkipped, res.Outcome)
		assert.Equal(t, "x", read(t, file))
	})

	t.Run("the entry was never moved and the name went to something else", func(t *testing.T) {
		u := newUndoFixture(t)

		file := u.env.HomePath("Documents", "report.pdf")
		write(t, file, "x")

		entry := u.trash(file)
		u.rewriteLog(notDone)

		require.NoError(t, os.Rename(entry.TrashPath, file))
		write(t, entry.TrashPath, "something else")

		u.both(ErrReplaced, RestoreItem{Entry: u.newest()})
		assert.Equal(t, "x", read(t, file))
		assert.Equal(t, "something else", read(t, entry.TrashPath))
	})
}

func TestRestoreChecksTheDenylistAgain(t *testing.T) {
	t.Run("the original path was excluded since", func(t *testing.T) {
		u := newUndoFixture(t)

		file := u.env.HomePath("Documents", "private", "diary.txt")
		write(t, file, "x")

		entry := u.trash(file)

		u.engine = New(u.env, WithExclusions([]string{u.env.HomePath("Documents", "private")}))

		res := u.both(ErrProtected, RestoreItem{Entry: entry})
		assert.Equal(t, RestoreRefused, res.Outcome)
		assert.False(t, envtest.Exists(t, file))
	})

	t.Run("a log that names a path nothing may touch", func(t *testing.T) {
		u := newUndoFixture(t)

		file := u.env.HomePath("Documents", "key")
		write(t, file, "x")

		entry := u.trash(file)
		envtest.Mkdir(t, u.env.HomePath(".ssh"))

		// The same entry, with another original path.
		for _, target := range []string{
			u.env.HomePath(".ssh", "authorized_keys"),
			u.env.HomePath("Library", "Keychains", "login.keychain-db"),
			u.env.HomePath("Library", "Logs", "broom", "removals.jsonl.bak"),
			u.env.HomePath("Pictures", "Photos Library.photoslibrary", "database", "x"),
			u.env.HomePath("Documents"),
			u.env.Home,
		} {
			data, err := os.ReadFile(LogPath(u.env))
			require.NoError(t, err)

			forged := strings.ReplaceAll(string(data), `"path":"`+entry.Path+`"`, `"path":"`+target+`"`)
			require.NoError(t, os.WriteFile(LogPath(u.env), []byte(forged), 0o600))

			entry = u.newest()
			require.Equal(t, target, entry.Path)

			res := u.both(ErrProtected, RestoreItem{Entry: entry, KeepBoth: true})
			assert.Equal(t, RestoreRefused, res.Outcome, target)
		}

		assert.NoFileExists(t, u.env.HomePath(".ssh", "authorized_keys"))
		assert.Equal(t, "x", read(t, entry.TrashPath))
	})
}

// The engine acts on what the log says, not on what it is handed.
func TestRestoreOnlyWhatTheLogSays(t *testing.T) {
	u := newUndoFixture(t)

	file := u.env.HomePath("Documents", "report.pdf")
	write(t, file, "x")

	entry := u.trash(file)

	t.Run("an item the log does not have", func(t *testing.T) {
		stranger := filepath.Join(u.env.TrashDir(), "stranger.txt")
		write(t, stranger, "not broom's")

		stamp, err := Stamp(stranger)
		require.NoError(t, err)

		invented := Trashed{
			Run: "invented", Path: u.env.HomePath("Documents", "stranger.txt"),
			TrashPath: stranger, Ino: stamp.Ino, Born: stamp.Born,
		}

		u.both(ErrNotLogged, RestoreItem{Entry: invented})
		assert.Equal(t, "not broom's", read(t, stranger))
	})

	t.Run("an item of the log with another destination", func(t *testing.T) {
		altered := entry
		altered.Path = u.env.HomePath("Desktop", "report.pdf")

		u.both(ErrNotLogged, RestoreItem{Entry: altered})
		assert.False(t, envtest.Exists(t, altered.Path))
	})

	t.Run("an item of the log with another source", func(t *testing.T) {
		other := filepath.Join(u.env.TrashDir(), "other.txt")
		write(t, other, "other")

		altered := entry
		altered.TrashPath = other

		u.both(ErrNotLogged, RestoreItem{Entry: altered})
	})

	t.Run("a log that names a source outside the Trash", func(t *testing.T) {
		victim := u.env.HomePath("Documents", "thesis.docx")
		write(t, victim, "thesis")

		stamp, err := Stamp(victim)
		require.NoError(t, err)

		u.appendLog(LogRecord{
			Version: 1, Time: u.env.Now(), Event: EventDone, Run: "forged", Seq: 0,
			Module: "test", Rule: "x", Path: u.env.HomePath("Desktop", "thesis.docx"),
			Disposal: "trash", Result: "trashed", TrashPath: victim, Ino: stamp.Ino, Born: stamp.Born,
		})

		forged := u.newest()
		require.Equal(t, victim, forged.TrashPath)

		u.both(ErrNotTrash, RestoreItem{Entry: forged})
		assert.Equal(t, "thesis", read(t, victim), "a restore moves nothing that is not in a Trash")
	})

	t.Run("a log that names a folder inside the Trash as the Trash", func(t *testing.T) {
		inner := filepath.Join(u.env.TrashDir(), "folder", "inner.txt")
		write(t, inner, "inner")

		stamp, err := Stamp(inner)
		require.NoError(t, err)

		u.appendLog(LogRecord{
			Version: 1, Time: u.env.Now(), Event: EventDone, Run: "forged-2", Seq: 0,
			Path: u.env.HomePath("Desktop", "inner.txt"), Disposal: "trash", Result: "trashed",
			TrashPath: inner, Ino: stamp.Ino, Born: stamp.Born,
		})

		u.both(ErrNotTrash, RestoreItem{Entry: u.newest()})
	})

	u.both(nil, RestoreItem{Entry: entry})
}

// An entry that was taken out of the Trash by hand and trashed again
// is in the log twice, at the same place, as the same object. Only
// the last record is the one to undo.
func TestRestoreOfAnEntryTrashedTwice(t *testing.T) {
	u := newUndoFixture(t)

	first := u.env.HomePath("Documents", "report.pdf")
	write(t, first, "x")

	older := u.trash(first)

	second := u.env.HomePath("Desktop", "report.pdf")
	envtest.Mkdir(t, filepath.Dir(second))
	require.NoError(t, os.Rename(older.TrashPath, second))

	newer := u.trash(second)
	require.Equal(t, older.TrashPath, newer.TrashPath)
	require.Equal(t, older.Ino, newer.Ino)

	h := u.history()
	require.Len(t, h.Runs, 2)
	assert.False(t, h.Runs[0].Trashed[0].Superseded)
	assert.True(t, h.Runs[1].Trashed[0].Superseded, "the older record no longer stands for the entry")

	res := u.both(ErrSuperseded, RestoreItem{Entry: older})
	assert.Equal(t, RestoreRefused, res.Outcome)
	assert.False(t, envtest.Exists(t, first))

	u.both(nil, RestoreItem{Entry: newer})
	assert.Equal(t, "x", read(t, second), "it goes back to where it was last")
}

// Two entries of one plan that want the same path: the dry run knows
// that the second finds it taken.
func TestRestorePlanSeesItsOwnEarlierItems(t *testing.T) {
	u := newUndoFixture(t)

	file := u.env.HomePath("Documents", "report.pdf")

	write(t, file, "first")
	first := u.trash(file)

	write(t, file, "second")
	second := u.trash(file)

	items := []RestoreItem{{Entry: second, KeepBoth: true}, {Entry: first, KeepBoth: true}}

	checks := u.engine.PlanRestore(items)
	require.NoError(t, checks[0].Err)
	require.NoError(t, checks[1].Err)
	assert.Equal(t, file, checks[0].Dest)
	assert.Equal(t, u.env.HomePath("Documents", "report 2.pdf"), checks[1].Dest)
	assert.True(t, checks[1].Occupied)

	results := u.restore(items...)
	assert.Equal(t, checks[0].Dest, results[0].Dest)
	assert.Equal(t, checks[1].Dest, results[1].Dest)
	assert.Equal(t, "second", read(t, file))
	assert.Equal(t, "first", read(t, results[1].Dest))

	t.Run("and leaves the second in the Trash when not asked to keep both", func(t *testing.T) {
		write(t, filepath.Join(u.env.HomePath("Music"), "song.mp3"), "a")
		a := u.trash(u.env.HomePath("Music", "song.mp3"))

		write(t, filepath.Join(u.env.HomePath("Music"), "song.mp3"), "b")
		b := u.trash(u.env.HomePath("Music", "song.mp3"))

		items := []RestoreItem{{Entry: b}, {Entry: a}}

		checks := u.engine.PlanRestore(items)
		require.NoError(t, checks[0].Err)
		require.ErrorIs(t, checks[1].Err, ErrOccupied)

		results := u.restore(items...)
		require.NoError(t, results[0].Err)
		require.ErrorIs(t, results[1].Err, ErrOccupied)
		assert.Equal(t, "a", read(t, a.TrashPath))
	})
}

func TestRestoreStopsWhenTheLogCannotBeWritten(t *testing.T) {
	u := newUndoFixture(t)

	items := make([]RestoreItem, 0, 3)

	for _, name := range []string{"a", "b", "c"} {
		path := u.env.HomePath("Documents", name)
		write(t, path, name)

		items = append(items, RestoreItem{Entry: u.trash(path)})
	}

	history := u.history()

	t.Run("the line before an entry", func(t *testing.T) {
		// The first item gets both its lines; the start of the second fails.
		file := &failingLog{failAfter: 2}
		results := u.engine.restore(context.Background(), items, nil, history, &removalLog{file: file, run: "test"})

		assert.Equal(t, RestoreDone, results[0].Outcome)
		assert.Equal(t, "a", read(t, items[0].Entry.Path))

		require.ErrorIs(t, results[1].Err, ErrLog)
		assert.Equal(t, RestoreFailed, results[1].Outcome)
		assert.Equal(t, "b", read(t, items[1].Entry.TrashPath), "an entry whose move cannot be recorded stays")

		require.ErrorIs(t, results[2].Err, ErrLog)
		assert.Equal(t, RestoreCanceled, results[2].Outcome)
		assert.Equal(t, "c", read(t, items[2].Entry.TrashPath), "and the run stops there")

		assert.Equal(t, 2, strings.Count(file.String(), "\n"))
	})

	t.Run("the line after an entry", func(t *testing.T) {
		file := &failingLog{failAfter: 1}
		results := u.engine.restore(context.Background(), items[1:], nil, history, &removalLog{file: file, run: "test"})

		assert.Equal(t, RestoreDone, results[0].Outcome)
		assert.Contains(t, file.String(), `"event":"restore_start"`)
		assert.Contains(t, file.String(), items[1].Entry.Path)

		require.ErrorIs(t, results[1].Err, ErrLog)
		assert.Equal(t, RestoreCanceled, results[1].Outcome)
		assert.Equal(t, "c", read(t, items[2].Entry.TrashPath))
	})
}

func TestRestoreCanBeCanceled(t *testing.T) {
	u := newUndoFixture(t)

	file := u.env.HomePath("Documents", "report.pdf")
	write(t, file, "x")

	entry := u.trash(file)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	results, err := u.engine.Restore(ctx, []RestoreItem{{Entry: entry}}, nil)
	require.NoError(t, err)
	assert.Equal(t, RestoreCanceled, results[0].Outcome)
	assert.Equal(t, "x", read(t, entry.TrashPath))

	records := u.records()
	assert.Equal(t, "canceled", records[len(records)-1].Result, "the outcome is logged all the same")
}

func TestRestoreReportsProgress(t *testing.T) {
	u := newUndoFixture(t)

	file := u.env.HomePath("Documents", "report.pdf")
	write(t, file, "x")

	var seen []RestoreOutcome

	_, err := u.engine.Restore(context.Background(), []RestoreItem{{Entry: u.trash(file)}},
		func(r RestoreResult) { seen = append(seen, r.Outcome) })
	require.NoError(t, err)
	assert.Equal(t, []RestoreOutcome{RestoreDone}, seen)
}

func TestRestoreWithoutWriteAccess(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	u := newUndoFixture(t)

	folder := u.env.HomePath("Documents", "locked")
	file := filepath.Join(folder, "report.pdf")
	write(t, file, "x")

	entry := u.trash(file)

	require.NoError(t, os.Chmod(folder, 0o500))
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })

	res := u.both(ErrNoAccess, RestoreItem{Entry: entry})
	assert.Equal(t, RestoreFailed, res.Outcome)
	assert.Equal(t, "x", read(t, entry.TrashPath))
}

// A test binary never acts outside the temporary directory, whatever
// the log says.
func TestRestoreIsBehindTheTestGuard(t *testing.T) {
	u := newUndoFixture(t)

	file := filepath.Join(u.env.TrashDir(), "report.pdf")
	write(t, file, "x")

	stamp, err := Stamp(file)
	require.NoError(t, err)

	home, err := os.UserHomeDir()
	require.NoError(t, err)

	target := filepath.Join(home, "broom-test-must-never-exist.pdf")

	u.appendLog(LogRecord{
		Version: 1, Time: u.env.Now(), Event: EventDone, Run: "forged", Path: target,
		Disposal: "trash", Result: "trashed", TrashPath: file, Ino: stamp.Ino, Born: stamp.Born,
	})

	check := u.engine.PlanRestore([]RestoreItem{{Entry: u.newest()}})[0]
	require.Error(t, check.Err)

	res := u.restore(RestoreItem{Entry: u.newest()})[0]
	require.Error(t, res.Err)
	assert.Equal(t, "x", read(t, file))
	assert.False(t, envtest.Exists(t, target))
}
