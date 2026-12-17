package safedelete

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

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
	assert.Equal(t, 4, h.Unread, "an event of another operation is not something that could not be read")
	require.Len(t, h.Runs, 1, "a line written by a newer format is not guessed at")
	assert.Equal(t, doc, h.Runs[0].Trashed[0].Path)
}

// The log is shared with other operations, which write their own
// events and may have raised the format version for them. Such lines
// are neither an error nor a removal, whatever fields they carry, and
// lines of every version up to the current one are read.
func TestHistoryReadsEveryVersionAndIgnoresOtherEvents(t *testing.T) {
	u := newUndoFixture(t)

	doc := u.env.HomePath("Documents", "a.txt")
	write(t, doc, "a")

	entry := u.trash(doc)

	// The same run as the oldest format wrote it.
	u.rewriteLog(func(string) bool { return false })

	old := entry
	old.Run = "old-run"

	for _, rec := range []LogRecord{
		{
			Version: 1, Time: old.Time, Event: EventStart, Run: old.Run, Module: "test", Rule: "user-files",
			Path: old.Path, Size: old.Size, Disposal: "trash", Ino: old.Ino, Born: old.Born, TrashPath: old.TrashPath,
		},
		{
			Version: 1, Time: old.Time, Event: EventDone, Run: old.Run, Module: "test", Rule: "user-files",
			Path: old.Path, Size: old.Size, Disposal: "trash", Ino: old.Ino, Born: old.Born, TrashPath: old.TrashPath,
			Result: "trashed",
		},
	} {
		u.appendLog(rec)
	}

	// Events this reader does not know, in every version it reads, made
	// to look as much like removals as they can.
	strangers := []string{"state-start", "state-done", "something-else", ""}

	for version := 1; version <= LogVersion; version++ {
		for i, event := range strangers {
			u.appendLog(LogRecord{
				Version: version, Time: old.Time, Event: event, Run: "state-run", Seq: i,
				Module: "startup", Rule: "startup-items", Path: u.env.HomePath("Library", "LaunchAgents", "x.plist"),
				Disposal: "trash", Result: "trashed", TrashPath: old.TrashPath, Ino: old.Ino, Born: old.Born,
			})
			u.appendLog(LogRecord{
				Version: version, Time: old.Time, Event: event, Run: "state-run", Seq: i,
				Disposal: "permanent", Result: "removed", Freed: 4096, Entries: 1,
			})
			// A stranger that claims to undo the entry does not mark it restored.
			u.appendLog(LogRecord{
				Version: version, Time: old.Time, Event: event, Run: "state-run", Seq: i, Path: old.Path,
				Result: "restored", UndoRun: old.Run, UndoSeq: new(int), RestoredTo: old.Path,
			})
		}
	}

	// A raw line with fields the record does not have.
	file, err := os.OpenFile(LogPath(u.env), os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)

	_, err = file.WriteString(`{"v":` + strconv.Itoa(LogVersion) + `,"event":"state-done","run":"state-run",` +
		`"seq":9,"label":"com.example.agent","was":"enabled","now":"disabled"}` + "\n")
	require.NoError(t, err)
	require.NoError(t, file.Close())

	h := u.history()
	assert.Zero(t, h.Unread, "nothing here is unreadable")
	require.Len(t, h.Runs, 1, "and nothing but the one run took anything off the disk")

	run := h.Runs[0]
	assert.Equal(t, "old-run", run.ID)
	assert.Empty(t, run.Removed)
	require.Len(t, run.Trashed, 1)
	assert.Nil(t, run.Trashed[0].Restored)
	assert.False(t, run.Trashed[0].Superseded)

	// What a version 1 line says is enough to put the entry back.
	res := u.both(nil, RestoreItem{Entry: run.Trashed[0]})
	assert.Equal(t, doc, res.Dest)
	assert.Equal(t, "a", read(t, doc))

	// A later version is not read, whatever its event: not as a
	// removal, and not as a restore either.
	doc2 := u.env.HomePath("Documents", "b.txt")
	write(t, doc2, "b")

	newer := u.trash(doc2)

	for _, rec := range []LogRecord{
		{
			Version: LogVersion + 1, Time: old.Time, Event: EventDone, Run: "newer-run", Path: u.env.HomePath("x"),
			Disposal: "trash", Result: "trashed", TrashPath: newer.TrashPath, Ino: newer.Ino, Born: newer.Born,
		},
		{
			Version: LogVersion + 1, Time: old.Time, Event: EventRestore, Run: "newer-run", Path: newer.Path,
			Result: "restored", UndoRun: newer.Run, UndoSeq: &newer.Seq, RestoredTo: newer.Path,
		},
		{Version: LogVersion + 1, Time: old.Time, Event: "state-done", Run: "newer-run"},
	} {
		u.appendLog(rec)
	}

	h = u.history()
	assert.Equal(t, 3, h.Unread, "lines of a later version are counted, to be told about")
	require.Len(t, h.Runs, 2)
	assert.Equal(t, newer.Run, h.Runs[0].ID)
	assert.Nil(t, h.Runs[0].Trashed[0].Restored)

	u.both(nil, RestoreItem{Entry: h.Runs[0].Trashed[0]})
	assert.Equal(t, "b", read(t, doc2))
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

// A local snapshot removed is a state change: the history lists it as
// gone for good, never as something in the Trash, and reads no other
// state line (a launch agent switched off) as one. A command that did
// not end well is listed as one that may have removed it.
func TestHistoryListsTheSnapshotsRemovedForGood(t *testing.T) {
	stamp := time.Date(2026, 12, 17, 18, 0, 0, 0, time.UTC)
	cmd := []string{"tmutil", "deletelocalsnapshots", "2026-12-14-100512"}
	line := func(event, action, target, result string, seq int) string {
		rec := stateLine{
			Version: LogVersion, Time: stamp.Format(stateTimeLayout), Event: event, Run: "snap-run", Seq: seq,
			Module: "diskusage", Action: action, Target: target, Path: "/System/Volumes/Data", Command: cmd,
			Result: result,
		}

		data, err := json.Marshal(rec)
		require.NoError(t, err)

		return string(data) + "\n"
	}

	const (
		tm      = "com.apple.TimeMachine.2026-12-14-100512.local"
		failing = "com.apple.TimeMachine.2026-12-14-110508.local"
		cut     = "com.apple.TimeMachine.2026-12-14-120000.local"
	)

	log := line(EventStateStart, ActionDeleteSnapshot, tm, "", 0) +
		line(EventStateDone, ActionDeleteSnapshot, tm, StateApplied, 0) +
		line(EventStateStart, ActionDeleteSnapshot, failing, "", 1) +
		line(EventStateDone, ActionDeleteSnapshot, failing, StateFailed, 1) +
		line(EventStateStart, ActionDeleteSnapshot, cut, "", 2) +
		line(EventStateStart, "bootout", "gui/501/com.example.agent", "", 3) +
		line(EventStateDone, "bootout", "gui/501/com.example.agent", StateApplied, 3)

	h, err := parseHistory(strings.NewReader(log))
	require.NoError(t, err)
	assert.Zero(t, h.Unread)
	require.Len(t, h.Runs, 1)

	run := h.Runs[0]
	assert.Empty(t, run.Trashed, "a snapshot is never in the Trash")
	assert.Empty(t, run.Removed, "and not a file removed")
	require.Len(t, run.Snapshots, 3, "a command that ran may have removed it; launchctl is not a removal")

	assert.Equal(t, tm, run.Snapshots[0].Name)
	assert.Equal(t, "/System/Volumes/Data", run.Snapshots[0].Volume)
	assert.Equal(t, cmd, run.Snapshots[0].Command)
	assert.False(t, run.Snapshots[0].Unfinished || run.Snapshots[0].Failed)

	assert.Equal(t, failing, run.Snapshots[1].Name)
	assert.True(t, run.Snapshots[1].Failed, "a tmutil that did not end well has usually removed it")

	assert.Equal(t, cut, run.Snapshots[2].Name)
	assert.True(t, run.Snapshots[2].Unfinished, "started and never ended: it may be gone")
}
