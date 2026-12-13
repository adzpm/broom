package safedelete

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
)

// logLines reads the removal log as generic records, the way a
// reader that knows nothing of the Go types would.
func logLines(t *testing.T, e env.Env) []map[string]any {
	t.Helper()

	file, err := os.Open(LogPath(e))
	require.NoError(t, err)

	defer file.Close()

	var out []map[string]any

	lines := bufio.NewScanner(file)
	for lines.Scan() {
		var rec map[string]any

		require.NoError(t, json.Unmarshal(lines.Bytes(), &rec), "every line is one JSON object")

		out = append(out, rec)
	}

	return out
}

var errCommandFailed = errors.New("launchctl exited with status 5")

var exampleChange = StateChange{
	Module:  "startup",
	Action:  "disable",
	Target:  "gui/501/com.example.agent",
	Path:    "/Users/test/Library/LaunchAgents/com.example.agent.plist",
	Command: []string{"launchctl", "disable", "gui/501/com.example.agent"},
}

func TestStateChangeIsLoggedBeforeAndAfter(t *testing.T) {
	e := envtest.New(t)

	log, err := OpenStateLog(e)
	require.NoError(t, err)

	seq, err := log.Start(exampleChange)
	require.NoError(t, err)

	// The start line is on disk before the command would run.
	lines := logLines(t, e)
	require.Len(t, lines, 1)
	assert.Equal(t, EventStateStart, lines[0]["event"])
	assert.NotContains(t, lines[0], "result")

	require.NoError(t, log.Done(seq, exampleChange, nil))
	require.NoError(t, log.Close())

	lines = logLines(t, e)
	require.Len(t, lines, 2)

	done := lines[1]
	assert.Equal(t, EventStateDone, done["event"])
	assert.Equal(t, StateApplied, done["result"])
	assert.InDelta(t, float64(LogVersion), done["v"], 0)
	assert.Equal(t, "startup", done["module"])
	assert.Equal(t, "disable", done["action"])
	assert.Equal(t, "gui/501/com.example.agent", done["target"])
	assert.Equal(t, exampleChange.Path, done["path"])
	assert.Equal(t, []any{"launchctl", "disable", "gui/501/com.example.agent"}, done["command"])
	assert.Equal(t, lines[0]["run"], done["run"])
	assert.Equal(t, lines[0]["seq"], done["seq"])

	// A state record is not a removal: it has none of its fields.
	for _, field := range []string{"size", "disposal", "dev", "ino", "trash_path"} {
		assert.NotContains(t, done, field)
	}
}

func TestFailedStateChangeSaysWhy(t *testing.T) {
	e := envtest.New(t)

	log, err := OpenStateLog(e)
	require.NoError(t, err)

	first, err := log.Start(exampleChange)
	require.NoError(t, err)
	require.NoError(t, log.Done(first, exampleChange, nil))

	second, err := log.Start(exampleChange)
	require.NoError(t, err)
	require.NoError(t, log.Done(second, exampleChange, errCommandFailed))
	require.NoError(t, log.Close())

	assert.Equal(t, 0, first)
	assert.Equal(t, 1, second, "changes of one run are numbered")

	lines := logLines(t, e)
	require.Len(t, lines, 4)
	assert.Equal(t, StateFailed, lines[3]["result"])
	assert.Equal(t, "launchctl exited with status 5", lines[3]["error"])
}

func TestStateRecordsReadBackAsLogRecords(t *testing.T) {
	e := envtest.New(t)

	log, err := OpenStateLog(e)
	require.NoError(t, err)

	seq, err := log.Start(exampleChange)
	require.NoError(t, err)
	require.NoError(t, log.Done(seq, exampleChange, nil))
	require.NoError(t, log.Close())

	data, err := os.ReadFile(LogPath(e))
	require.NoError(t, err)

	var rec LogRecord

	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		require.NoError(t, json.Unmarshal(lines.Bytes(), &rec))
	}

	assert.Equal(t, EventStateDone, rec.Event)
	assert.Equal(t, StateApplied, rec.Result)
	assert.Equal(t, exampleChange.Action, rec.Action)
	assert.Equal(t, exampleChange.Target, rec.Target)
	assert.Equal(t, exampleChange.Command, rec.Command)
	assert.Equal(t, envtest.Epoch, rec.Time.UTC())
}

func TestStateLogSharesTheFileWithRemovals(t *testing.T) {
	f := newFixture(t)
	path := filepath.Join(f.root, "junk")
	envtest.Write(t, path, 10)

	log, err := OpenStateLog(f.env)
	require.NoError(t, err)

	seq, err := log.Start(exampleChange)
	require.NoError(t, err)
	require.NoError(t, log.Done(seq, exampleChange, nil))

	results, err := f.engine.Execute(t.Context(), []Item{f.item(path)}, nil)
	require.NoError(t, err)
	require.Equal(t, OutcomeRemoved, results[0].Outcome)

	require.NoError(t, log.Close())

	lines := logLines(t, f.env)
	events := make([]any, 0, len(lines))

	for _, line := range lines {
		events = append(events, line["event"])
	}

	assert.Equal(t, []any{EventStateStart, EventStateDone, EventStart, EventDone}, events)
}

func TestStateLogRefusesTheRealHomeInATest(t *testing.T) {
	home, err := os.UserHomeDir()
	require.NoError(t, err)

	machine := envtest.New(t)
	machine.Home = home

	_, err = OpenStateLog(machine)
	require.ErrorIs(t, err, ErrTestGuard)
}

func TestStateChangeThatCannotBeRecordedIsAnError(t *testing.T) {
	e := envtest.New(t)

	// A log that cannot be opened: its directory is a file.
	envtest.Write(t, e.HomePath("Library", "Logs", "broom"), 1)

	_, err := OpenStateLog(e)
	require.Error(t, err)

	// A log that cannot be written: the file was closed under it.
	e = envtest.New(t)

	log, err := OpenStateLog(e)
	require.NoError(t, err)
	require.NoError(t, log.Close())

	_, err = log.Start(exampleChange)
	require.ErrorIs(t, err, ErrLog)
}

// The log is one file for everything broom does. The reader of the
// history that undo works from takes removals and moves to the Trash
// and nothing else: the lines of a state change are read, skipped,
// and not counted as lines it could not understand.
func TestTheUndoReaderSkipsStateChanges(t *testing.T) {
	f := newFixture(t)

	rule := f.rule
	rule.Disposal = core.DisposalTrash

	plist := filepath.Join(f.root, "com.example.agent.plist")
	envtest.Write(t, plist, 100)

	// A state change about the very file that is trashed next, as when
	// a broken launch agent is unloaded and its property list removed.
	change := exampleChange
	change.Action, change.Path = "bootout", plist
	change.Command = []string{"launchctl", "bootout", "gui/501/com.example.agent"}

	log, err := OpenStateLog(f.env)
	require.NoError(t, err)

	seq, err := log.Start(change)
	require.NoError(t, err)
	require.NoError(t, log.Done(seq, change, nil))

	results, err := f.engine.Execute(t.Context(), []Item{f.itemFor(rule, plist, core.DisposalTrash)}, nil)
	require.NoError(t, err)
	require.Equal(t, OutcomeTrashed, results[0].Outcome)

	// More state changes after it: one that failed, one that started
	// and never finished.
	seq, err = log.Start(exampleChange)
	require.NoError(t, err)
	require.NoError(t, log.Done(seq, exampleChange, errCommandFailed))

	_, err = log.Start(exampleChange)
	require.NoError(t, err)
	require.NoError(t, log.Close())

	lines := logLines(t, f.env)

	events := make([]any, 0, len(lines))
	for _, line := range lines {
		events = append(events, line["event"])
		assert.InDelta(t, float64(LogVersion), line["v"], 0, "one version for every kind of line")
	}

	assert.Equal(t, []any{
		EventStateStart, EventStateDone, EventStart, EventDone, EventStateStart, EventStateDone, EventStateStart,
	}, events)

	history, err := ReadHistory(f.env)
	require.NoError(t, err)

	assert.Zero(t, history.Unread, "a state change is not a line the reader failed to understand")
	require.Len(t, history.Runs, 1, "and it is not a run that removed anything")
	assert.Empty(t, history.Runs[0].Removed)
	require.Len(t, history.Runs[0].Trashed, 1)

	trashed := history.Runs[0].Trashed[0]
	assert.Equal(t, plist, trashed.Path)
	assert.Equal(t, results[0].TrashPath, trashed.TrashPath)

	// What undo needs is all there: the entry can be found and put back.
	found, ok := history.Find(history.Runs[0].ID, trashed.Seq)
	require.True(t, ok)

	restored, err := f.engine.Restore(t.Context(), []RestoreItem{{Entry: found}}, nil)
	require.NoError(t, err)
	require.Len(t, restored, 1)
	require.NoError(t, restored[0].Err)
	assert.True(t, envtest.Exists(t, plist))

	// A log of nothing but state changes is an empty history.
	e := envtest.New(t)

	only, err := OpenStateLog(e)
	require.NoError(t, err)

	seq, err = only.Start(exampleChange)
	require.NoError(t, err)
	require.NoError(t, only.Done(seq, exampleChange, nil))
	require.NoError(t, only.Close())

	history, err = ReadHistory(e)
	require.NoError(t, err)
	assert.Empty(t, history.Runs)
	assert.Zero(t, history.Unread)
}
