package safedelete

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

func TestHistoryOfAMachineThatNeverRanBroom(t *testing.T) {
	h, err := ReadHistory(envtest.New(t))
	require.NoError(t, err)
	assert.Empty(t, h.Runs)
	assert.Zero(t, h.Unread)
}

func TestHistoryListsRunsMostRecentFirst(t *testing.T) {
	u := newUndoFixture(t)

	cache := filepath.Join(u.root, "com.example.app")
	envtest.Write(t, filepath.Join(cache, "blob"), 8192)

	doc := u.env.HomePath("Documents", "a.txt")
	photo := u.env.HomePath("Pictures", "b.jpg")

	write(t, doc, "a")
	write(t, photo, "b")

	// One run that removes for good and trashes, one that only trashes,
	// and one that does nothing at all.
	u.run(u.item(cache), u.itemFor(u.trashRule, doc, core.DisposalTrash))
	u.run(u.itemFor(u.trashRule, photo, core.DisposalTrash))
	u.run(u.itemFor(u.trashRule, u.env.HomePath("Documents", "missing"), core.DisposalTrash))

	h := u.history()
	require.Len(t, h.Runs, 2, "a run that took nothing is not history")
	assert.Zero(t, h.Unread)

	newer, older := h.Runs[0], h.Runs[1]
	assert.True(t, newer.Time.After(older.Time))
	assert.Equal(t, []string{"test"}, older.Modules)

	require.Len(t, newer.Trashed, 1)
	assert.Equal(t, photo, newer.Trashed[0].Path)
	assert.Empty(t, newer.Removed)

	require.Len(t, older.Trashed, 1)
	require.Len(t, older.Removed, 1)
	assert.Equal(t, cache, older.Removed[0].Path, "what went for good is listed, to say it cannot come back")
	assert.Positive(t, older.Removed[0].Size)
	assert.False(t, older.Removed[0].Partial)

	entry := older.Trashed[0]
	assert.Equal(t, doc, entry.Path)
	assert.Equal(t, filepath.Join(u.env.TrashDir(), "a.txt"), entry.TrashPath)
	assert.Equal(t, older.ID, entry.Run)
	assert.Equal(t, 1, entry.Seq)
	assert.Equal(t, "user-files", entry.Rule)
	assert.Equal(t, int64(4096), entry.Size)
	assert.NotZero(t, entry.Ino)
	assert.False(t, entry.Unfinished)
	assert.Nil(t, entry.Restored)

	found, ok := h.Find(older.ID, 1)
	require.True(t, ok)
	assert.Equal(t, entry, found)

	_, ok = h.Find(older.ID, 0)
	assert.False(t, ok, "the item that was removed for good is not a trashed entry")

	_, ok = h.Find("no-such-run", 0)
	assert.False(t, ok)
}

func TestHistorySkipsWhatItDoesNotUnderstand(t *testing.T) {
	u := newUndoFixture(t)

	doc := u.env.HomePath("Documents", "a.txt")
	write(t, doc, "a")
	u.trash(doc)

	file, err := os.OpenFile(LogPath(u.env), os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)

	defer file.Close()

	_, err = file.WriteString(strings.Join([]string{
		`{"time":"2026-01-01T00:00:00Z","note":"not a record"}`,
		`not JSON at all`,
		`{"v":3,"event":"done","run":"future","seq":0,"path":"/x","disposal":"trash","result":"trashed","trash_path":"/y"}`,
		`{"v":2,"event":"something-new","run":"r","seq":0,"path":"/x"}`,
		``,
		`{"v":1,"event":"done","run":"torn","seq":0,"path":"/x","dispo`,
	}, "\n"))
	require.NoError(t, err)

	h := u.history()
	assert.Equal(t, 5, h.Unread)
	require.Len(t, h.Runs, 1, "a line written by a newer format is not guessed at")
	assert.Equal(t, doc, h.Runs[0].Trashed[0].Path)
}

func TestHistoryOfADirectoryRemovedInPart(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	u := newUndoFixture(t)

	dir := filepath.Join(u.root, "com.example.app")
	locked := filepath.Join(dir, "locked")

	envtest.Write(t, filepath.Join(dir, "free", "blob"), 8192)
	envtest.Write(t, filepath.Join(locked, "blob"), 8192)

	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	results := u.run(u.item(dir))
	require.Equal(t, OutcomeFailed, results[0].Outcome)

	h := u.history()
	require.Len(t, h.Runs, 1)
	require.Len(t, h.Runs[0].Removed, 1)
	assert.True(t, h.Runs[0].Removed[0].Partial)
}

func TestHistoryIgnoresALogThatIsALink(t *testing.T) {
	e := envtest.New(t)

	elsewhere := filepath.Join(e.Root, "elsewhere.jsonl")
	write(t, elsewhere, "")
	envtest.Symlink(t, elsewhere, LogPath(e))

	_, err := ReadHistory(e)
	require.Error(t, err)
}
