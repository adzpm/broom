package undo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/history"
	"github.com/adzpm/broom/internal/history/historytest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// fixture is the undo screen over a home with a history: a run that
// removed a cache for good and trashed two documents, and a later
// run that trashed a folder.
type fixture struct {
	t                      *testing.T
	env                    env.Env
	engine                 *safedelete.Engine
	screen                 *Screen
	report, photo, project string
	cache                  string
	older, newer           []safedelete.Result
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	e := historytest.Ticking(envtest.New(t))

	x := &fixture{
		t: t, env: e, engine: safedelete.New(e),
		report:  e.HomePath("Documents", "report.pdf"),
		photo:   e.HomePath("Pictures", "photo.jpg"),
		project: e.HomePath("Documents", "project"),
		cache:   e.HomePath("Library", "Caches", "com.example.app"),
	}

	x.put(x.report, "the report")
	x.put(x.photo, "a photo")
	x.put(filepath.Join(x.project, "main.go"), "package main")
	x.put(filepath.Join(x.cache, "blob"), "cache")

	x.older = historytest.Run(t, e, x.engine, []string{x.cache}, []string{x.report, x.photo})[1:]
	x.newer = historytest.Trash(t, e, x.engine, x.project)

	x.screen = NewScreen(ui.Deps{Env: e, Engine: x.engine, Dark: true})

	return x
}

func (x *fixture) put(path, content string) {
	x.t.Helper()

	envtest.Mkdir(x.t, filepath.Dir(path))
	require.NoError(x.t, os.WriteFile(path, []byte(content), 0o644))
}

func (x *fixture) content(path string) string {
	x.t.Helper()

	data, err := os.ReadFile(path)
	require.NoError(x.t, err)

	return string(data)
}

// open brings the screen to the list, as opening it does.
func (x *fixture) open() *fixture {
	x.t.Helper()

	x.deliver(x.screen.Init())
	require.Equal(x.t, stateReview, x.screen.state)

	return x
}

// deliver runs a command, everything batched inside it, and hands
// the messages that matter back to the screen.
func (x *fixture) deliver(cmd tea.Cmd) {
	x.t.Helper()

	for _, msg := range settle(cmd) {
		switch msg.(type) {
		case loadedMsg, restoredMsg:
			x.screen.Update(msg)
		}
	}
}

func settle(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}

	msg := cmd()

	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return []tea.Msg{msg}
	}

	var out []tea.Msg
	for _, c := range batch {
		out = append(out, settle(c)...)
	}

	return out
}

func press(name string) tea.KeyPressMsg {
	switch name {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	default:
		return tea.KeyPressMsg{Code: []rune(name)[0], Text: name}
	}
}

func (x *fixture) keys(names ...string) tea.Cmd {
	var cmd tea.Cmd

	for _, name := range names {
		_, cmd = x.screen.Update(press(name))
	}

	return cmd
}

func (x *fixture) view() string {
	return ansi.Strip(x.screen.View(80, 20))
}

func backs(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}

	_, ok := cmd().(ui.BackMsg)

	return ok
}

func TestModuleRemovesNothing(t *testing.T) {
	m := New()
	e := envtest.New(t)

	assert.Equal(t, module.Info{
		ID: "undo", Title: "Undo", Description: "Put back what broom moved to the Trash", Order: 90,
	}, m.Info())
	assert.Empty(t, m.Rules(e))

	findings, err := m.Scan(context.Background(), module.ScanOptions{Env: e}, func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)

	assert.NotNil(t, m.Screen(ui.Deps{Env: e, Engine: safedelete.New(e), Dark: true}))
}

func TestScreenReadsTheLogWhenOpened(t *testing.T) {
	x := newFixture(t)

	cmd := x.screen.Init()
	assert.Equal(t, stateLoading, x.screen.state)
	assert.Equal(t, "reading the log", x.screen.Status())
	assert.Contains(t, x.view(), "READING THE REMOVAL LOG")
	assert.Contains(t, x.view(), "nothing is changed on disk")
	assert.False(t, x.screen.Busy())
	assert.False(t, x.screen.Capturing())

	x.deliver(cmd)
	assert.Equal(t, stateReview, x.screen.state)
	assert.Equal(t, "2 runs", x.screen.Status())
	assert.Equal(t, "Undo", x.screen.Title())
}

func TestScreenWithoutHistory(t *testing.T) {
	e := envtest.New(t)
	engine := safedelete.New(e)

	envtest.Write(t, e.HomePath("Library", "Caches", "x", "blob"), 10)
	historytest.Remove(t, e, engine, e.HomePath("Library", "Caches", "x"))

	x := &fixture{t: t, env: e, screen: NewScreen(ui.Deps{Env: e, Engine: engine, Dark: true})}
	x.open()

	view := x.view()
	assert.Contains(t, view, "NOTHING TO UNDO")
	assert.Contains(t, view, "1 run removed entries permanently. What is removed permanently cannot be")

	assert.Nil(t, x.keys("u", "space", "y"), "nothing to act on")
	assert.Equal(t, stateReview, x.screen.state)
	assert.True(t, backs(x.keys("esc")))
}

func TestScreenListsRunsAndWhereTheirEntriesStand(t *testing.T) {
	x := newFixture(t)

	require.NoError(t, os.Remove(x.older[1].TrashPath))
	x.put(x.report, "a new report")

	x.open()
	x.keys("down", "down", "enter") // open the older run

	view := x.view()
	rows := strings.Split(view, "\n")
	assert.Regexp(t, `^▶?\s*◻ ▾ 2026-01-02 15:04:\d\d · test\s+1 item\s+4\.1 kB$`, strings.TrimRight(rows[0], " "))
	assert.Regexp(t, `◻\s+~/Documents/project\s+4\.1 kB`, rows[1])
	assert.Regexp(t, `◻ ▾ 2026-01-02 15:04:\d\d · test\s+2 items\s+8\.2 kB`, rows[2])
	assert.Regexp(t, `◻\s+~/Documents/report\.pdf\s+PATH IS TAKEN\s+4\.1 kB`, rows[3])
	assert.Regexp(t, ` · \s+~/Pictures/photo\.jpg\s+NOT IN THE TRASH\s+4\.1 kB`, rows[4],
		"an entry that is gone cannot be checked")
	assert.Regexp(t, `▸ Removed permanently\s+CANNOT BE RESTORED\s+1 item`, rows[5])

	assert.Contains(t, view, "≈ 0 B   SELECTED 0 OF 2 THAT CAN BE RESTORED", "nothing is selected for the user")
}

func TestScreenDetails(t *testing.T) {
	x := newFixture(t)

	require.NoError(t, os.Remove(x.older[1].TrashPath))
	x.put(x.report, "a new report")
	x.open()

	view := x.view()
	assert.Contains(t, view, "Run of 2026-01-02 15:04:")
	assert.Contains(t, view, "Moved 1 item to the Trash, 4.1 kB. Still there: 1 item, 4.1 kB.")

	x.keys("down")

	view = x.view()
	assert.Contains(t, view, "In the Trash · can be put back where it was")
	assert.Contains(t, view, "Was at  ~/Documents/project")
	assert.Contains(t, view, "Went to ~/.Trash/project")
	assert.Contains(t, view, "by test (test-trash)")

	x.keys("down", "enter")
	assert.Contains(t, x.view(), "1 item of this run went for good and cannot be restored.")

	x.keys("down")
	assert.Contains(t, x.view(), "something else is at its original path now")

	x.keys("down")
	assert.Contains(t, x.view(), "Cannot be restored · no longer in the Trash")

	x.keys("down", "enter", "down", "enter", "down")

	view = x.view()
	assert.Contains(t, view, "Removed permanently · cannot be restored")
	assert.Contains(t, view, "~/Library/Caches/com.example.app")
}

func TestScreenSaysWhenItCannotLookIntoTheTrash(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	x := newFixture(t)

	require.NoError(t, os.Chmod(x.env.TrashDir(), 0o000))
	t.Cleanup(func() { _ = os.Chmod(x.env.TrashDir(), 0o700) })

	x.open()
	x.keys("down")

	view := x.view()
	assert.Regexp(t, `~/Documents/project\s+CANNOT BE CHECKED`, view)
	assert.Contains(t, view, "Cannot be restored · no access")
	assert.Contains(t, view, "Grant Full Disk Access to your terminal")
	assert.Contains(t, view, "SELECTED 0 OF 0 THAT CAN BE RESTORED")

	x.keys("space", "u")
	assert.Equal(t, stateReview, x.screen.state, "what cannot be checked cannot be selected")
}

func TestScreenOffersOnlyWhatCanBeRestored(t *testing.T) {
	x := newFixture(t)

	require.NoError(t, os.Remove(x.older[1].TrashPath))
	x.open()

	// Open everything and try to check every entry.
	x.keys("down", "down", "enter", "G", "enter", "down", "enter", "g")
	require.Equal(t, 8, x.screen.tree.Len(), "three runs, a heading and four entries")

	for range x.screen.tree.Len() {
		if !x.screen.tree.Current().IsGroup() {
			x.keys("space")
		}

		x.keys("down")
	}

	checked := x.screen.checked()
	paths := make([]string, 0, len(checked))

	for _, entry := range checked {
		paths = append(paths, entry.Path)
	}

	assert.ElementsMatch(t, []string{x.project, x.report}, paths,
		"neither the entry that left the Trash nor the one removed for good")

	// The key that selects what is suggested selects nothing here.
	x.keys("n")
	require.Empty(t, x.screen.checked())

	x.keys("a")
	assert.Empty(t, x.screen.checked())
}

func TestScreenRestoresWhatWasConfirmed(t *testing.T) {
	x := newFixture(t).open()

	assert.Nil(t, x.keys("u"), "nothing selected, nothing to confirm")
	assert.Equal(t, stateReview, x.screen.state)

	// The older run, as a whole.
	x.keys("down", "down", "space", "u")
	require.Equal(t, stateConfirm, x.screen.state)
	assert.Equal(t, "confirm", x.screen.Status())

	view := x.view()
	assert.Contains(t, view, "RESTORE 2 ITEMS · ≈ 8.2 kB")
	assert.Contains(t, view, "4.1 kB  ~/Documents/report.pdf")
	assert.Contains(t, view, "4.1 kB  ~/Pictures/photo.jpg")
	assert.Contains(t, view, "Nothing is replaced. Every restore is written to the log.")
	assert.NotContains(t, view, "project")

	assert.False(t, envtest.Exists(t, x.report), "nothing moves before the answer")

	// No is no.
	x.keys("n")
	require.Equal(t, stateReview, x.screen.state)
	assert.False(t, envtest.Exists(t, x.report))

	x.keys("u")

	cmd := x.keys("y")
	require.Equal(t, stateRestoring, x.screen.state)
	assert.True(t, x.screen.Busy(), "the shell does not quit in the middle of a restore")
	assert.Contains(t, x.view(), "RESTORING")

	x.deliver(cmd)
	require.Equal(t, stateSummary, x.screen.state)
	assert.False(t, x.screen.Busy())

	view = x.view()
	assert.Contains(t, view, "DONE · ≈ 8.2 kB put back")
	assert.Contains(t, view, "Restored   2 items")
	assert.Contains(t, view, "Log: ~/Library/Logs/broom/removals.jsonl")

	assert.Equal(t, "the report", x.content(x.report))
	assert.Equal(t, "a photo", x.content(x.photo))
	assert.False(t, envtest.Exists(t, x.project), "what was not selected stays in the Trash")
	assert.False(t, envtest.Exists(t, x.cache))

	// Back to the list: what came back is no longer offered.
	x.deliver(x.keys("enter"))
	require.Equal(t, stateReview, x.screen.state)

	x.keys("down", "down", "enter")
	assert.Contains(t, x.view(), "NOTHING LEFT IN THE TRASH")
	assert.Regexp(t, `~/Documents/report\.pdf\s+RESTORED`, x.view())
	assert.Contains(t, x.view(), "SELECTED 0 OF 1 THAT CAN BE RESTORED")
}

func TestScreenNeverReplacesWhatIsAtTheOriginalPath(t *testing.T) {
	x := newFixture(t)
	x.put(x.report, "a new report")
	x.open()

	x.keys("down", "down", "space", "u")
	require.Equal(t, stateConfirm, x.screen.state)

	view := x.view()
	assert.Contains(t, view, "RESTORE 1 ITEM · ≈ 4.1 kB")
	assert.Contains(t, view, "! 1 item has something else at the original path now and will stay in the")
	assert.Contains(t, view, "Press b to put it next to that under a new")
	assert.NotContains(t, view, "report.pdf")

	x.keys("b")

	view = x.view()
	assert.Contains(t, view, "RESTORE 2 ITEMS · ≈ 8.2 kB")
	assert.Contains(t, view, "will be put next to")
	assert.Contains(t, view, "4.1 kB  new name  ~/Documents/report 2.pdf")

	x.keys("b")
	assert.Contains(t, x.view(), "RESTORE 1 ITEM ")

	x.keys("b")
	x.deliver(x.keys("y"))
	require.Equal(t, stateSummary, x.screen.state)

	view = x.view()
	assert.Contains(t, view, "Restored   2 items")
	assert.Regexp(t, `Renamed\s+1 item\s+the original path is taken; now at\s*\n\s+~/Documents/report 2\.pdf`, view)

	assert.Equal(t, "a new report", x.content(x.report))
	assert.Equal(t, "the report", x.content(x.env.HomePath("Documents", "report 2.pdf")))
}

// A file was trashed, and later the folder it had been in. Selecting
// the file alone brings the folder back first, and the confirmation
// says so before anything moves.
func TestScreenBringsBackTheFolderOfAnEntryFirst(t *testing.T) {
	e := historytest.Ticking(envtest.New(t))
	engine := safedelete.New(e)

	dir := e.HomePath("Movies", "Project")
	raw := filepath.Join(dir, "raw.mov")
	cut := filepath.Join(dir, "cut.mov")

	x := &fixture{t: t, env: e, engine: engine, screen: NewScreen(ui.Deps{Env: e, Engine: engine, Dark: true})}
	x.put(raw, "raw")
	x.put(cut, "cut")

	historytest.Trash(t, e, engine, raw)
	historytest.Trash(t, e, engine, dir)

	x.open()
	x.keys("down", "down", "enter", "down") // the file of the older run

	view := x.view()
	assert.Regexp(t, `~/Movies/Project/raw\.mov\s+WITH ITS FOLDER`, view)
	assert.Contains(t, view, "so is the folder it was in. That folder comes back first")

	x.keys("space", "u")
	require.Equal(t, stateConfirm, x.screen.state)

	view = x.view()
	assert.Contains(t, view, "RESTORE 2 ITEMS · ≈ 8.2 kB")
	assert.Contains(t, view, "! 1 folder is in the Trash too and held what you selected. It comes back")
	assert.Contains(t, view, "first, with everything in it: ~/Movies/Project")
	assert.Regexp(t, `4\.1 kB  ~/Movies/Project\s*\n\s+4\.1 kB  ~/Movies/Project/raw\.mov`, view,
		"the folder first, then the file")
	assert.NotContains(t, view, "made again")

	x.deliver(x.keys("y"))

	view = x.view()
	assert.Contains(t, view, "DONE · ≈ 8.2 kB put back")
	assert.Contains(t, view, "Restored   2 items")
	assert.NotContains(t, view, "Made")

	assert.Equal(t, "raw", x.content(raw))
	assert.Equal(t, "cut", x.content(cut))
}

func TestScreenSaysWhichFoldersItMakesAgain(t *testing.T) {
	x := newFixture(t)

	require.NoError(t, os.RemoveAll(x.env.HomePath("Pictures")))
	x.open()

	x.keys("down", "down", "space", "u")
	assert.Contains(t, x.view(), "! 1 folder is gone and will be made again: ~/Pictures")
	assert.NoDirExists(t, x.env.HomePath("Pictures"))

	x.deliver(x.keys("y"))
	assert.Regexp(t, `Made\s+1 folder\s+that had gone\s*\n\s+~/Pictures`, x.view())
	assert.Equal(t, "a photo", x.content(x.photo))
}

func TestScreenReportsWhatChangedSinceTheListWasRead(t *testing.T) {
	x := newFixture(t).open()

	x.keys("down", "down", "space")

	// The Trash is emptied in part while the list is on screen.
	require.NoError(t, os.Remove(x.older[0].TrashPath))

	x.keys("u")

	view := x.view()
	assert.Contains(t, view, "RESTORE 1 ITEM · ≈ 4.1 kB")
	assert.Contains(t, view, "! 1 item will be left alone: no longer in the Trash")

	// And once more between the confirmation and the restore.
	require.NoError(t, os.Remove(x.older[1].TrashPath))

	x.deliver(x.keys("y"))

	view = x.view()
	assert.Contains(t, view, "FINISHED WITH PROBLEMS · ≈ 0 B put back")
	assert.Contains(t, view, "Skipped    1 item")
	assert.Contains(t, view, "~/Pictures/photo.jpg · no longer in the Trash")
}

func TestScreenWithNothingLeftToConfirm(t *testing.T) {
	x := newFixture(t).open()

	x.keys("down", "space")
	require.NoError(t, os.RemoveAll(x.newer[0].TrashPath))
	x.keys("u")

	require.Equal(t, stateConfirm, x.screen.state)
	assert.Contains(t, x.view(), "Nothing left to restore. Press n to go back.")
	assert.Nil(t, x.keys("y"))
	assert.Equal(t, stateConfirm, x.screen.state)

	x.keys("esc")
	assert.Equal(t, stateReview, x.screen.state)
}

func TestScreenRestoreCanBeStopped(t *testing.T) {
	x := newFixture(t).open()

	x.keys("down", "down", "space", "u")

	cmd := x.keys("y")
	x.keys("esc") // before the engine has started: everything is canceled
	x.deliver(cmd)

	view := x.view()
	assert.Contains(t, view, "FINISHED WITH PROBLEMS")
	assert.Regexp(t, `Canceled\s+2 items\s+not touched`, view)
	assert.False(t, envtest.Exists(t, x.report))
}

func TestScreenReadsTheLogAgain(t *testing.T) {
	x := newFixture(t).open()

	extra := x.env.HomePath("Music", "song.mp3")
	x.put(extra, "a song")
	historytest.Trash(t, x.env, x.engine, extra)

	assert.Equal(t, "2 runs", x.screen.Status())

	x.deliver(x.keys("r"))
	assert.Equal(t, "3 runs", x.screen.Status())
	assert.Contains(t, x.view(), "~/Music/song.mp3")
}

func TestScreenLeaves(t *testing.T) {
	x := newFixture(t)

	x.screen.Init()
	assert.True(t, backs(x.keys("esc")), "while the log is read")

	x.open()
	assert.True(t, backs(x.keys("esc")), "from the list")

	x.keys("down", "space", "u")
	assert.False(t, backs(x.keys("esc")), "from the confirmation, back to the list first")
	assert.Equal(t, stateReview, x.screen.state)

	x.keys("u")
	x.deliver(x.keys("y"))
	assert.True(t, backs(x.keys("esc")), "from the summary")
}

func TestScreenKeysFollowTheState(t *testing.T) {
	x := newFixture(t)
	x.put(x.report, "a new report")

	help := func() string {
		var keys []string

		for _, group := range x.screen.Keys() {
			for _, b := range group {
				keys = append(keys, b.Help().Key+" "+b.Help().Desc)
			}
		}

		return strings.Join(keys, "; ")
	}

	x.screen.Init()
	assert.Equal(t, "esc back", help())

	x.open()
	assert.Contains(t, help(), "space select; enter expand; u restore selected")
	assert.Contains(t, help(), "r read the log again")
	assert.NotContains(t, help(), "select suggested")

	x.keys("down", "space", "u")
	assert.Contains(t, help(), "y yes, restore; n/esc go back")
	assert.NotContains(t, help(), "keep both", "nothing in the way of this entry")

	x.keys("n", "space", "down", "space", "u")
	assert.Contains(t, help(), "b keep both / leave in Trash")

	cmd := x.keys("y")

	assert.Equal(t, "esc stop", help())

	x.deliver(cmd)
	assert.Equal(t, "enter back to the list; esc back", help())
}

func TestScreenFillsItsAreaExactly(t *testing.T) {
	x := newFixture(t)
	x.put(x.report, "a new report")

	check := func(name string) {
		t.Helper()

		for _, size := range [][2]int{{80, 20}, {50, 8}, {120, 40}, {200, 12}, {64, 3}} {
			width, height := size[0], size[1]

			lines := strings.Split(x.screen.View(width, height), "\n")
			require.Len(t, lines, height, "%s at %dx%d", name, width, height)

			for i, line := range lines {
				require.Equal(t, width, ui.StringWidth(line), "%s at %dx%d, line %d: %q", name, width, height, i, line)
			}
		}
	}

	x.screen.Init()
	check("loading")

	x.open()
	check("list")

	x.keys("down", "space", "down", "enter", "down", "space", "u")
	check("confirmation")

	x.keys("b")
	check("confirmation, keeping both")

	cmd := x.keys("y")

	check("restoring")

	x.deliver(cmd)
	check("summary")
}

func TestScreenFollowsTheTerminalBackground(t *testing.T) {
	x := newFixture(t).open()

	require.True(t, x.screen.theme.Dark)

	x.screen.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	assert.False(t, x.screen.theme.Dark)
}

func TestScreenLongConfirmationScrolls(t *testing.T) {
	e := historytest.Ticking(envtest.New(t))
	engine := safedelete.New(e)

	paths := make([]string, 0, 30)

	for i := range 30 {
		path := e.HomePath("Documents", "notes", string(rune('a'+i%26))+strings.Repeat("x", i/26)+".txt")
		envtest.Write(t, path, 10)

		paths = append(paths, path)
	}

	historytest.Trash(t, e, engine, paths...)

	x := &fixture{t: t, env: e, engine: engine, screen: NewScreen(ui.Deps{Env: e, Engine: engine, Dark: true})}
	x.open()
	x.keys("space", "u")

	view := x.view()
	assert.Contains(t, view, "RESTORE 30 ITEMS")
	assert.Contains(t, view, "Showing 1 to ")
	assert.Contains(t, view, "~/Documents/notes/a.txt")

	x.keys("pgdown", "pgdown", "pgdown", "pgdown")

	view = x.view()
	assert.Contains(t, view, " to 30 of 30.")
	assert.NotContains(t, view, "~/Documents/notes/a.txt")

	x.deliver(x.keys("y"))
	assert.Contains(t, x.view(), "Restored   30 items")

	o, err := history.Load(e, engine)
	require.NoError(t, err)
	assert.Empty(t, o.Runs[0].Restorable())
}

// The details of a snapshot whose command did not end well, or whose
// outcome was never written, say that it may have been removed.
func TestTheUndoScreenSaysASnapshotMayHaveBeenRemoved(t *testing.T) {
	s := NewScreen(ui.Deps{Env: envtest.New(t)})

	snap := safedelete.RemovedSnapshot{
		Name: "com.apple.TimeMachine.2026-12-14-100512.local", Volume: "/System/Volumes/Data",
		Command: []string{"tmutil", "deletelocalsnapshots", "2026-12-14-100512"},
	}

	text := func(snap safedelete.RemovedSnapshot) string {
		return ansi.Strip(strings.Join(s.snapshotDetails(&snap), "\n"))
	}

	plain := text(snap)
	assert.Contains(t, plain, "Local snapshot removed for good · cannot be restored")
	assert.NotContains(t, plain, "may have been removed")

	snap.Failed = true
	assert.Contains(t, text(snap), "tmutil did not end well: it may have been removed")

	snap.Failed, snap.Unfinished = false, true
	assert.Contains(t, text(snap), "the outcome was not written: it may still be there")
}
