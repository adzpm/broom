package dupes

import (
	"bytes"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

func press(name string) tea.KeyPressMsg {
	switch name {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	default:
		r := []rune(name)

		return tea.KeyPressMsg{Code: r[0], Text: name}
	}
}

// deliver runs a command and everything batched inside it, each on
// its own goroutine, and sends the messages produced to out. Timers
// (the spinner, the progress tick) are among them, so nothing waits
// for all of them.
func deliver(cmd tea.Cmd, out chan<- tea.Msg) {
	if cmd == nil {
		return
	}

	go func() {
		msg := cmd()

		batch, ok := msg.(tea.BatchMsg)
		if !ok {
			out <- msg

			return
		}

		for _, c := range batch {
			deliver(c, out)
		}
	}()
}

// message runs a command and returns the first message of the given
// type it produces.
func message[T any](t *testing.T, cmd tea.Cmd) T {
	t.Helper()

	require.NotNil(t, cmd)

	out := make(chan tea.Msg, 16)
	deliver(cmd, out)

	timeout := time.After(30 * time.Second)

	for {
		select {
		case msg := <-out:
			if v, ok := msg.(T); ok {
				return v
			}
		case <-timeout:
			require.Fail(t, "the command did not produce the message")

			var zero T

			return zero
		}
	}
}

// screenFixture is the screen over a home with three sets of copies:
// a report in three places, a photo in three, and a song in two, one
// of which has a second name.
type screenFixture struct {
	t      *testing.T
	env    env.Env
	screen *Screen
	now    time.Time

	report, photo, song [3]string // the one that stays first
}

func newScreenFixture(t *testing.T) *screenFixture {
	t.Helper()

	e := envtest.New(t)
	x := &screenFixture{t: t, now: envtest.Epoch}

	e.Now = func() time.Time { return x.now }
	x.env = e

	report, photo, song := blob(1, 300_000), blob(2, 200_000), blob(3, 100_000)

	x.report = [3]string{
		put(t, e.HomePath("Documents", "report.pdf"), report),
		put(t, e.HomePath("Desktop", "report copy.pdf"), report),
		put(t, e.HomePath("Downloads", "report (1).pdf"), report),
	}
	x.photo = [3]string{
		put(t, e.HomePath("Pictures", "2023", "cat.jpg"), photo),
		put(t, e.HomePath("Downloads", "cat.jpg"), photo),
		put(t, e.HomePath("Pictures", "unsorted", "cat.jpg"), photo),
	}
	x.song = [3]string{
		put(t, e.HomePath("Music", "backup", "song.flac"), song),
		put(t, e.HomePath("Music", "album", "song.flac"), song),
		e.HomePath("Music", "song (link).flac"),
	}
	require.NoError(t, os.Link(x.song[1], x.song[2]))

	for _, set := range [][3]string{x.report, x.photo, x.song} {
		age(t, set[0], 400)
		age(t, set[1], 20)

		if set[2] != x.song[2] {
			age(t, set[2], 3)
		}
	}

	cfg := config.Config{Duplicates: config.Duplicates{MinSize: 1}}
	x.screen = newScreen(ui.Deps{Env: e, Config: cfg, Engine: safedelete.New(e), Dark: true}, DefaultOptions(e, cfg))

	return x
}

func (x *screenFixture) keys(names ...string) tea.Cmd {
	var cmd tea.Cmd

	for _, name := range names {
		_, cmd = x.screen.Update(press(name))
	}

	return cmd
}

func (x *screenFixture) typeText(text string) {
	for _, r := range text {
		x.screen.Update(press(string(r)))
	}
}

func (x *screenFixture) view() string {
	return ansi.Strip(x.screen.View(80, 20))
}

// searched brings the screen to the review of a finished search.
func (x *screenFixture) searched() *screenFixture {
	x.t.Helper()

	require.Equal(x.t, stateSetup, x.screen.state)

	x.screen.Update(message[searchDoneMsg](x.t, x.keys("enter")))
	require.Equal(x.t, stateReview, x.screen.state)
	require.Len(x.t, x.screen.result.Groups, 3)

	return x
}

// on moves the cursor to the row of a copy.
func (x *screenFixture) on(path string) *screenFixture {
	x.t.Helper()

	x.keys("g")

	for range x.screen.tree.Len() {
		if c := x.screen.current(); c != nil && c.Path == path {
			return x
		}

		x.keys("down")
	}

	require.Fail(x.t, "no row for "+path)

	return x
}

// checked lists the checked copies.
func (x *screenFixture) checked() []string {
	picks := x.screen.picks()
	out := make([]string, 0, len(picks))

	for _, p := range picks {
		out = append(out, p.extra.Path)
	}

	return out
}

// keepers lists the copy that stays in every group.
func (x *screenFixture) keepers() []string {
	out := make([]string, 0, len(x.screen.result.Groups))
	for _, g := range x.screen.result.Groups {
		out = append(out, g.Keeper().Path)
	}

	return out
}

// moved runs the confirmed move and returns the summary.
func (x *screenFixture) moved() string {
	x.t.Helper()

	require.Equal(x.t, stateConfirm, x.screen.state)

	cmd := x.keys("y")
	require.True(x.t, x.screen.Busy())

	x.screen.Update(message[moveDoneMsg](x.t, cmd))
	require.Equal(x.t, stateSummary, x.screen.state)

	return x.view()
}

func TestScreenOpensOnTheChoiceOfFolders(t *testing.T) {
	x := newScreenFixture(t)
	x.screen.opts.MinSize = DefaultMinSize

	assert.Nil(t, x.screen.Init(), "nothing is read before the user asks")
	assert.Equal(t, "Duplicate files", x.screen.Title())
	assert.Equal(t, "choose folders", x.screen.Status())

	view := x.view()
	assert.Contains(t, view, "Folders to search")
	assert.Contains(t, view, "▌ ~")
	assert.Contains(t, view, "1.0 MB and more")

	wide := ansi.Strip(x.screen.View(240, 20))
	assert.Contains(t, wide, "Left out unless you add them: ~/Library, hidden folders, sync folders (Dropbox and "+
		"the like), application folders in Documents, other volumes.")
	assert.Contains(t, wide, "Never searched: the Trash, caches, logs and temporary folders; repositories; "+
		"dependencies and environments of projects; bundles and packages; program code;")

	// The one thing a search changes is said before it is started.
	assert.Contains(t, wide, "Comparing reads the files, so their access times change. Nothing else does.")

	// At 80x20 all of it is on screen, with room for the line a folder
	// is typed on.
	narrow := strings.Split(strings.TrimRight(x.view(), " \n"), "\n")
	assert.Contains(t, x.view(), "access times change")
	assert.LessOrEqual(t, len(narrow), 17, "the texts leave rows for more folders and for the input line")

	// The size steps down and up, and stops at the ends.
	x.keys("-")
	assert.Contains(t, x.view(), "500 kB and more")

	x.keys("+", "+")
	assert.Contains(t, x.view(), "5.0 MB and more")

	for range 20 {
		x.keys("-")
	}

	assert.Contains(t, x.view(), "any size")
	assert.Equal(t, int64(1), x.screen.opts.MinSize)

	for range 20 {
		x.keys("+")
	}

	assert.Equal(t, int64(1_000_000_000), x.screen.opts.MinSize)
}

func TestScreenAddsAndDropsFolders(t *testing.T) {
	x := newScreenFixture(t)

	// A folder that cannot be searched is not taken, and the reason is said.
	x.keys("a")
	require.True(t, x.screen.Capturing())
	assert.Contains(t, x.view(), "Folder: ~/")

	x.typeText("nope")
	x.keys("enter")

	assert.False(t, x.screen.Capturing())
	assert.Contains(t, x.view(), "~/nope: not found")
	assert.Equal(t, []string{x.env.Home}, x.screen.opts.Folders)

	x.keys("a")
	x.typeText(".ssh")
	envtest.Mkdir(t, x.env.HomePath(".ssh"))
	x.keys("enter")
	assert.Contains(t, x.view(), "~/.ssh: protected: holds keys or credentials")

	// A good one is added, once.
	for range 2 {
		x.keys("a")
		x.typeText("Pictures")
		x.keys("enter")
	}

	assert.Equal(t, []string{x.env.Home, x.env.HomePath("Pictures")}, x.screen.opts.Folders)
	assert.Contains(t, x.view(), "▌ ~/Pictures")

	// Escape leaves the list as it was.
	x.keys("a")
	x.typeText("Music")
	x.keys("esc")
	assert.Len(t, x.screen.opts.Folders, 2)

	// Dropping the home directory leaves only the folder: the search
	// then sees the photo, and not the report.
	x.keys("up", "d")
	assert.Equal(t, []string{x.env.HomePath("Pictures")}, x.screen.opts.Folders)

	x.screen.Update(message[searchDoneMsg](t, x.keys("enter")))
	require.Len(t, x.screen.result.Groups, 1)
	assert.Len(t, x.screen.result.Groups[0].Copies, 2)

	// With no folder left there is nothing to search.
	x.keys("esc")
	require.Equal(t, stateSetup, x.screen.state)

	x.keys("d")
	assert.Nil(t, x.keys("enter"))
	assert.Equal(t, stateSetup, x.screen.state)
	assert.Contains(t, x.view(), "Add a folder to search first.")
}

func TestScreenDoesNotSearchWhenTheRuleIsSwitchedOff(t *testing.T) {
	x := newScreenFixture(t)
	x.screen.deps.Config.Rules = map[string]bool{RuleID: false}

	assert.Contains(t, x.view(), "The rule dupes-files is switched off in the configuration")

	assert.Nil(t, x.keys("enter"))
	assert.Equal(t, stateSetup, x.screen.state)
}

func TestScreenSearchesAndShowsProgress(t *testing.T) {
	x := newScreenFixture(t)

	cmd := x.keys("enter")
	assert.Equal(t, stateSearching, x.screen.state)
	assert.Equal(t, "searching", x.screen.Status())
	assert.Contains(t, x.view(), "nothing is changed on disk")

	x.screen.progress.record(Progress{Phase: PhaseList, Files: 4096, Current: x.env.HomePath("Pictures")})
	assert.Contains(t, x.view(), "Step 1 of 3 · listing files: 4096 seen")
	assert.Contains(t, x.view(), "~/Pictures")

	x.screen.progress.record(Progress{Phase: PhaseRead, Done: 2, Total: 8, Bytes: 3_000_000, BytesTotal: 12_000_000})
	x.screen.progress.record(Progress{Phase: PhaseSample, Done: 8, Total: 8}) // a late report of an earlier step
	assert.Contains(t, x.view(), "Step 3 of 3")
	assert.Contains(t, x.view(), "3.0 MB of 12 MB (2 of 8 files)")

	x.screen.Update(message[searchDoneMsg](t, cmd))
	assert.Equal(t, stateReview, x.screen.state)
	assert.Contains(t, x.screen.Status(), "searched in")
}

func TestScreenStopsASearch(t *testing.T) {
	x := newScreenFixture(t)

	cmd := x.keys("enter")
	x.keys("esc")

	assert.Equal(t, stateSetup, x.screen.state)

	// What the stopped search still delivers is ignored.
	done := message[searchDoneMsg](t, cmd)
	x.screen.Update(done)
	assert.Equal(t, stateSetup, x.screen.state)
	assert.Nil(t, x.screen.result)

	// As is the result of a search that was replaced by a newer one.
	first := x.keys("enter")
	x.keys("esc")
	second := x.keys("enter")

	x.screen.Update(message[searchDoneMsg](t, first))
	assert.Equal(t, stateSearching, x.screen.state)

	x.screen.Update(message[searchDoneMsg](t, second))
	assert.Equal(t, stateReview, x.screen.state)
}

func TestReviewShowsGroupsWithTheCopyThatStays(t *testing.T) {
	x := newScreenFixture(t).searched()
	view := x.view()

	assert.Contains(t, view, "report.pdf · 3 copies of 300 kB")
	assert.Contains(t, view, " ·      ~/Documents/report.pdf  stays")
	assert.Contains(t, view, "[ ]     ~/Downloads/report (1).pdf")
	assert.Contains(t, view, "Selected 0 of 5 extra copies · ≈ 0 B")

	// Nothing is selected for the user, and the copy that stays is
	// the oldest of each group.
	assert.Empty(t, x.checked())
	assert.ElementsMatch(t, []string{x.report[0], x.photo[0], x.song[0]}, x.keepers())

	// The details name every copy with its dates.
	x.on(x.report[2])
	view = x.view()

	assert.Contains(t, view, "3 identical copies of 300 kB · moving the others frees ≈ ")
	assert.Contains(t, view, "created     modified    path")

	// The dates are shown in local time. Linux, where the tests also
	// run, records no creation time.
	day := func(daysAgo int) string {
		modified := time.Unix(envtest.Epoch.AddDate(0, 0, -daysAgo).Unix(), 0).Format(dateLayout)
		if runtime.GOOS != "darwin" {
			return "unknown     " + modified
		}

		return modified + "  " + modified
	}

	assert.Contains(t, view, "stays  "+day(400)+"  ~/Documents/report.pdf")
	assert.Contains(t, view, "extra  "+day(20)+"  ~/Desktop/report copy.pdf")
	assert.Contains(t, view, "▸ extra  "+day(3)+"  ~/Downloads/report (1).pdf")
}

func TestTheCopyThatStaysCannotBeSelected(t *testing.T) {
	x := newScreenFixture(t).searched()

	// Pointing at it and pressing space does nothing.
	x.on(x.report[0]).keys("space")
	assert.Empty(t, x.checked())

	// Selecting a whole group takes the others.
	x.keys("g", "space")
	assert.ElementsMatch(t, []string{x.report[1], x.report[2]}, x.checked())
	assert.Contains(t, x.view(), "[-] ▾ report.pdf", "a group is never checked whole")

	// Selecting everything takes every extra copy, never one that
	// stays, and not the name of a file that has another name.
	x.keys("a")
	assert.ElementsMatch(t, []string{x.report[1], x.report[2], x.photo[1], x.photo[2]}, x.checked())
	assert.Contains(t, x.view(), "Selected 4 of 5 extra copies")

	x.keys("n")
	assert.Empty(t, x.checked())
}

func TestACopyWithAnotherNameIsSelectedOnlyOnItsOwnRow(t *testing.T) {
	x := newScreenFixture(t).searched()

	x.on(x.song[1])

	view := ansi.Strip(x.screen.View(140, 24))
	assert.Contains(t, view, "~/Music/album/song.flac  hard link")
	assert.Contains(t, view, "This file has 2 names (hard links), also ~/Music/song (link).flac.")
	assert.Contains(t, view, "Moving this one frees nothing while the others exist")

	// Not through its group.
	x.keys("up", "space")
	assert.Empty(t, x.checked())

	// On its own row it is a decision the user may take; it counts
	// for nothing in what is freed.
	x.on(x.song[1]).keys("space")
	assert.Equal(t, []string{x.song[1]}, x.checked())
	assert.Contains(t, x.view(), "Selected 1 of 5 extra copies · ≈ 0 B")
}

func TestEnterMakesACopyTheOneThatStays(t *testing.T) {
	x := newScreenFixture(t).searched()

	x.keys("a")
	require.Contains(t, x.checked(), x.report[2])

	// The checked copy becomes the one that stays: it is unchecked,
	// and the one that stayed until now is an extra copy, unchecked.
	x.on(x.report[2]).keys("enter")

	assert.Contains(t, x.keepers(), x.report[2])
	assert.NotContains(t, x.checked(), x.report[2])
	assert.NotContains(t, x.checked(), x.report[0])
	assert.Contains(t, x.checked(), x.report[1])
	assert.Contains(t, x.view(), "~/Downloads/report (1).pdf  stays")

	// Enter on a group opens and closes it, as everywhere.
	x.keys("g", "enter")
	assert.NotContains(t, x.view(), "[x]     ~/Desktop/report copy.pdf")
	assert.Contains(t, x.keepers(), x.report[2])
}

func TestSmartSelection(t *testing.T) {
	x := newScreenFixture(t).searched()

	x.keys("s")
	view := x.view()
	assert.Contains(t, view, "Smart selection")
	assert.Contains(t, view, "▌ Keep the oldest copy of each, select the others")
	assert.Contains(t, view, "Keep the newest copy of each, select the others")
	assert.Contains(t, view, "Keep the copies in a folder, select the others…")

	// Closing the menu changes nothing.
	x.keys("esc")
	assert.Empty(t, x.checked())

	// Keep the newest.
	x.keys("s", "down", "enter")
	assert.ElementsMatch(t, []string{x.report[2], x.photo[2], x.song[1]}, x.keepers())
	assert.ElementsMatch(t, []string{x.report[0], x.report[1], x.photo[0], x.photo[1], x.song[0]}, x.checked())
	assert.Contains(t, x.view(), "Selected 5 extra copies in 3 groups.")

	// Keep the oldest again: the name of the file with two names is
	// an extra copy now, and is not checked for the user.
	x.keys("s", "enter")
	assert.ElementsMatch(t, []string{x.report[0], x.photo[0], x.song[0]}, x.keepers())
	assert.ElementsMatch(t, []string{x.report[1], x.report[2], x.photo[1], x.photo[2]}, x.checked())

	// Select nothing keeps what stays, and unchecks.
	x.keys("s", "down", "down", "down", "down", "enter")
	assert.Empty(t, x.checked())
	assert.ElementsMatch(t, []string{x.report[0], x.photo[0], x.song[0]}, x.keepers())
	assert.Contains(t, x.view(), "Nothing is selected.")
}

func TestSmartSelectionKeepsTheCopiesInAFolder(t *testing.T) {
	x := newScreenFixture(t).searched()

	// The folder of the copy under the cursor is offered.
	x.on(x.photo[1]).keys("s", "down", "down", "enter")
	require.True(t, x.screen.Capturing())
	assert.Contains(t, x.view(), "Keep the copies in: ~/Downloads")

	x.keys("enter")
	assert.False(t, x.screen.Capturing())

	// In the groups with a copy in ~/Downloads that copy stays and the
	// others are checked; the group without one is left as it was.
	assert.ElementsMatch(t, []string{x.report[2], x.photo[1], x.song[0]}, x.keepers())
	assert.ElementsMatch(t, []string{x.report[0], x.report[1], x.photo[0], x.photo[2]}, x.checked())
	assert.Contains(t, x.view(), "Kept the copies in ~/Downloads in 2 groups; selected 4 other copies.")

	// Every copy in the folder stays unchecked, not just one: of the
	// two photos below ~/Pictures the older stays, the other is left.
	x.keys("s", "down", "down", "enter")

	for range len("~/Downloads") {
		x.keys("backspace")
	}

	x.typeText("~/Pictures")
	x.keys("enter")

	assert.Contains(t, x.keepers(), x.photo[0])
	assert.NotContains(t, x.checked(), x.photo[2])
	assert.Contains(t, x.checked(), x.photo[1])

	// A folder no copy is in changes nothing, and says so.
	before := x.checked()

	x.keys("s", "down", "down", "enter")

	for range 40 {
		x.keys("backspace")
	}

	x.typeText("~/Nowhere")
	x.keys("enter")

	assert.Equal(t, before, x.checked())
	assert.Contains(t, x.view(), "No group has a copy in ~/Nowhere. Nothing was changed.")

	// Something that is not a path is refused.
	x.keys("s", "down", "down", "enter")

	for range 40 {
		x.keys("backspace")
	}

	x.typeText("Pictures")
	x.keys("enter")
	assert.Contains(t, x.view(), "Not a folder")
	assert.Equal(t, before, x.checked())
}

func TestSmartSelectionUnderAFilterChangesOnlyWhatIsShown(t *testing.T) {
	x := newScreenFixture(t).searched()

	x.keys("/")
	require.True(t, x.screen.Capturing())
	x.typeText("cat")
	x.keys("enter")

	view := x.view()
	assert.Contains(t, view, "cat.jpg · 3 copies")
	assert.NotContains(t, view, "report.pdf")
	assert.Contains(t, view, "filter: cat")

	x.keys("s")
	assert.Contains(t, x.view(), "A filter is active")

	x.keys("down", "enter") // keep the newest

	assert.ElementsMatch(t, []string{x.report[0], x.photo[2], x.song[0]}, x.keepers())
	assert.ElementsMatch(t, []string{x.photo[0], x.photo[1]}, x.checked())

	// Escape clears the filter first, and only then leaves the review.
	x.keys("esc")
	assert.Equal(t, stateReview, x.screen.state)
	assert.Contains(t, x.view(), "report.pdf")

	x.keys("esc")
	assert.Equal(t, stateSetup, x.screen.state)
}

// However the keys fall, what is picked never holds a copy that
// stays, and never every copy of a group: the plan built from the
// picks leaves at least one copy of each group out.
func TestNoSequenceOfKeysSelectsEveryCopyOfAGroup(t *testing.T) {
	x := newScreenFixture(t).searched()

	r := rand.New(rand.NewPCG(42, 42))
	names := []string{
		"space", "space", "enter", "enter", "up", "down", "down", "a", "n", "s", "s", "g", "G", "left", "right",
		"esc", "/", "c", "n", "y",
	}

	for step := range 3000 {
		name := names[r.IntN(len(names))]

		switch {
		case x.screen.state == stateSetup:
			x.screen.Update(message[searchDoneMsg](t, x.keys("enter")))
		case x.screen.state == stateConfirm && name == "y":
			x.keys("n") // moving is for another test
		case x.screen.Capturing() && r.IntN(3) == 0:
			x.typeText([]string{"cat", "Down", "~/Pictures", "x"}[r.IntN(4)])
			x.keys("enter")
		default:
			x.keys(name)
		}

		if x.screen.state != stateReview && x.screen.state != stateConfirm {
			continue
		}

		x.oneCopyAlwaysStays(step)
	}
}

// oneCopyAlwaysStays checks what the screen would hand over right now.
func (x *screenFixture) oneCopyAlwaysStays(step int) {
	x.t.Helper()

	t := x.t
	picked := make(map[*Group]int)

	for _, p := range x.screen.picks() {
		require.NotSame(t, p.group.Keeper(), p.extra, "step %d: the copy that stays is picked", step)
		require.Same(t, p.group.Keeper(), p.keeper)

		picked[p.group]++
	}

	for g, n := range picked {
		require.Less(t, n, len(g.Copies), "step %d: every copy of a group is picked", step)
	}

	keepers := make(map[string]bool)

	for _, g := range x.screen.result.Groups {
		row := x.screen.rows[g.Keeper()]
		require.True(t, row.Disabled, "step %d", step)
		require.False(t, row.Checked, "step %d", step)

		keepers[g.Keeper().Path] = true
	}

	if x.screen.state != stateConfirm {
		return
	}

	for _, it := range x.screen.removal.items {
		require.False(t, keepers[it.Finding.Path], "step %d: a copy that stays is handed over", step)
	}
}

func TestConfirmationNamesWhatGoesAndWhatStays(t *testing.T) {
	x := newScreenFixture(t).searched()

	// With nothing selected there is nothing to confirm.
	x.keys("c")
	assert.Equal(t, stateReview, x.screen.state)
	assert.Contains(t, x.view(), "Nothing is selected.")

	x.keys("a", "c")
	require.Equal(t, stateConfirm, x.screen.state)
	assert.Equal(t, "confirm", x.screen.Status())

	view := ansi.Strip(x.screen.View(100, 30))
	assert.Contains(t, view, "Move 4 extra copies to the Trash · ≈ ")
	assert.Contains(t, view, "One copy of each stays where it is.")
	assert.Contains(t, view, "Right before a copy moves, it is compared with the one that")
	assert.Contains(t, view, "byte for byte")
	assert.Contains(t, view, "stays               ~/Documents/report.pdf")
	assert.Contains(t, view, "~/Desktop/report copy.pdf")
	assert.Contains(t, view, "~/Downloads/report (1).pdf")
	assert.Contains(t, view, "stays               ~/Pictures/2023/cat.jpg")
	assert.Contains(t, view, "~/Downloads/cat.jpg")
	assert.Contains(t, view, "~/Pictures/unsorted/cat.jpg")
	assert.Contains(t, view, "Undo with: broom undo")
	assert.Equal(t, 4, strings.Count(view, "to Trash  "))
	assert.NotContains(t, view, "song.flac")

	// On a small screen the list scrolls, and says where it is.
	small := func() string { return ansi.Strip(x.screen.View(80, 12)) }

	assert.Contains(t, small(), "Lines 1 to 4 of 7. Scroll with the arrow keys")
	assert.NotContains(t, small(), "cat.jpg")

	x.keys("down", "down", "pgdown")
	assert.Contains(t, small(), "Lines 4 to 7 of 7.")
	assert.Contains(t, small(), "~/Pictures/unsorted/cat.jpg")

	// No goes back to the review, with the selection as it was.
	x.keys("n")
	assert.Equal(t, stateReview, x.screen.state)
	assert.Len(t, x.checked(), 4)
}

func TestConfirmationWarnsAboutAnOldSearch(t *testing.T) {
	x := newScreenFixture(t).searched()

	x.keys("a", "c")
	assert.NotContains(t, x.view(), "minutes old")

	x.keys("n")

	x.now = x.now.Add(25 * time.Minute)

	x.keys("c")
	assert.Contains(t, x.view(), "! The search is 25 minutes old.")
}

func TestConfirmedCopiesGoToTheTrash(t *testing.T) {
	x := newScreenFixture(t).searched()

	x.keys("a", "c")

	summary := x.moved()

	assert.Equal(t, "done", x.screen.Status())
	assert.False(t, x.screen.Busy())
	assert.Contains(t, summary, "Done · 4 copies moved to the Trash")
	assert.Contains(t, summary, "To bring them back: broom undo")
	assert.Contains(t, summary, "Freed space is an estimate: APFS clones share blocks.")
	assert.Contains(t, summary, "~/Library/Logs/broom/removals.jsonl")

	for _, gone := range []string{x.report[1], x.report[2], x.photo[1], x.photo[2]} {
		assert.NoFileExists(t, gone)
	}

	for _, stays := range []string{x.report[0], x.photo[0], x.song[0], x.song[1], x.song[2]} {
		assert.FileExists(t, stays)
	}

	trashed, err := os.ReadDir(x.env.TrashDir())
	require.NoError(t, err)
	assert.Len(t, trashed, 4)

	// Enter searches again: the groups that are left are the ones
	// nothing was taken from.
	x.screen.Update(message[searchDoneMsg](t, x.keys("enter")))
	require.Len(t, x.screen.result.Groups, 1)
	assert.Equal(t, x.song[0], x.screen.result.Groups[0].Keeper().Path)
}

// The copy that stays is checked again at the last moment: one that
// vanished or changed while the confirmation was open keeps its
// group where it is, and the summary says why.
func TestAGroupWhoseKeeperChangedIsLeftAlone(t *testing.T) {
	x := newScreenFixture(t).searched()

	x.keys("a", "c")
	require.Equal(t, stateConfirm, x.screen.state)

	require.NoError(t, os.Remove(x.report[0]))

	// Edited, with the same length and the modification time put back.
	edited := blob(9, 200_000)
	require.NoError(t, os.WriteFile(x.photo[0], edited, 0o644))
	age(t, x.photo[0], 400)

	x.moved()

	summary := ansi.Strip(x.screen.View(110, 30))

	assert.Contains(t, summary, "Finished with problems · 0 copies moved to the Trash")
	assert.Contains(t, summary, "Left alone    4 copies")
	assert.Contains(t, summary, "~/Desktop/report copy.pdf · the copy that was to stay is gone")
	assert.Contains(t, summary, "~/Downloads/cat.jpg · no longer identical to the copy that stays")
	assert.NotContains(t, summary, "To bring them back", "nothing went, so there is nothing to bring back")

	for _, path := range []string{x.report[1], x.report[2], x.photo[1], x.photo[2]} {
		assert.FileExists(t, path)
	}

	assert.False(t, envtest.Exists(t, x.env.TrashDir()))
}

func TestWhatTheEngineRefusesIsNamedAndNotHandedOver(t *testing.T) {
	x := newScreenFixture(t)

	// The engine knows an exclusion the search was not told about.
	x.screen.deps.Engine = safedelete.New(x.env, safedelete.WithExclusions([]string{x.env.HomePath("Downloads")}))
	x.searched()

	x.keys("a", "c")
	require.Equal(t, stateConfirm, x.screen.state)

	view := ansi.Strip(x.screen.View(100, 30))
	assert.Contains(t, view, "Move 2 extra copies to the Trash")
	assert.Contains(t, view, "! 2 copies will be left alone: protected: excluded in the broom configuration")
	assert.NotContains(t, view, "to Trash    300 kB  ~/Downloads/report (1).pdf")

	assert.Len(t, x.screen.removal.items, 2)
	assert.Len(t, x.screen.removal.rule.Roots, 2, "the rule declares only what goes")

	x.moved()

	assert.FileExists(t, x.report[2])
	assert.FileExists(t, x.photo[1])
	assert.NoFileExists(t, x.report[1])
}

func TestStoppingAMoveLeavesTheRestUntouched(t *testing.T) {
	x := newScreenFixture(t).searched()

	x.keys("a", "c")

	cmd := x.keys("y")
	require.True(t, x.screen.Busy())
	assert.Contains(t, x.view(), "Moving to the Trash")

	x.keys("esc") // before the engine got to the first copy

	x.screen.Update(message[moveDoneMsg](t, cmd))

	summary := x.view()
	assert.Contains(t, summary, "Finished with problems")
	assert.Contains(t, summary, "Canceled      4 copies")

	for _, path := range []string{x.report[1], x.report[2], x.photo[1], x.photo[2]} {
		assert.FileExists(t, path)
	}
}

func TestFoldersWithoutAccessAreShownWithTheHint(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}

	x := newScreenFixture(t)

	locked := x.env.HomePath("Documents", "private")
	put(t, filepath.Join(locked, "report.pdf"), blob(1, 300_000))
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	x.searched()

	x.keys("G")

	view := x.view()
	assert.Contains(t, view, "Not searched")
	assert.Contains(t, view, "~/Documents/private  no access")
	assert.Contains(t, view, "! 1 folder not searched: no access")
	assert.Contains(t, view, "Grant Full Disk Access to your terminal")

	// A row that stands for a folder cannot be selected.
	x.keys("space", "a")
	assert.Len(t, x.checked(), 4)
}

func TestNothingFound(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}

	e := envtest.New(t)
	put(t, e.HomePath("Documents", "one.pdf"), blob(1, 1000))

	locked := e.HomePath("Pictures")
	envtest.Mkdir(t, locked)
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	cfg := config.Config{Duplicates: config.Duplicates{MinSize: 1}}
	s := newScreen(ui.Deps{Env: e, Config: cfg, Engine: safedelete.New(e)}, DefaultOptions(e, cfg))

	_, cmd := s.Update(press("enter"))
	s.Update(message[searchDoneMsg](t, cmd))

	view := ansi.Strip(s.View(80, 20))
	assert.Contains(t, view, "No duplicates found.")
	assert.Contains(t, view, "1 file seen, 1 large enough to compare (any size).")
	assert.Contains(t, view, "no access  ~/Pictures")
	assert.Contains(t, view, core.FullDiskAccessHint[:40])

	// Nothing to select, nothing to confirm.
	s.Update(press("c"))
	s.Update(press("s"))
	assert.Equal(t, stateReview, s.state)
	assert.False(t, s.menu)
}

func TestViewFillsItsArea(t *testing.T) {
	sizes := [][2]int{{80, 20}, {50, 8}, {120, 40}, {200, 60}, {60, 3}}

	check := func(t *testing.T, s *Screen, state string) {
		t.Helper()

		for _, size := range sizes {
			lines := strings.Split(s.View(size[0], size[1]), "\n")
			require.Len(t, lines, size[1], "%s at %dx%d", state, size[0], size[1])

			for i, line := range lines {
				require.Equal(t, size[0], lipgloss.Width(line), "%s at %dx%d, line %d: %q", state,
					size[0], size[1], i, ansi.Strip(line))
			}
		}
	}

	x := newScreenFixture(t)
	check(t, x.screen, "setup")

	x.keys("a")
	check(t, x.screen, "typing a folder")
	x.keys("esc")

	cmd := x.keys("enter")
	check(t, x.screen, "searching")

	x.screen.Update(message[searchDoneMsg](t, cmd))
	check(t, x.screen, "review")

	x.keys("s")
	check(t, x.screen, "menu")
	x.keys("enter", "/")
	check(t, x.screen, "filter")
	x.keys("esc", "c")
	check(t, x.screen, "confirm")

	cmd = x.keys("y")
	check(t, x.screen, "moving")

	x.screen.Update(message[moveDoneMsg](t, cmd))
	check(t, x.screen, "summary")
}

func TestKeysFollowTheState(t *testing.T) {
	x := newScreenFixture(t)

	help := func() string {
		var parts []string

		for _, group := range x.screen.Keys() {
			for _, b := range group {
				parts = append(parts, b.Help().Key+" "+b.Help().Desc)
			}
		}

		return strings.Join(parts, " | ")
	}

	assert.Contains(t, help(), "enter search")
	assert.Contains(t, help(), "a add folder")

	x.keys("a")
	assert.Equal(t, "enter accept | esc cancel", help())
	x.keys("esc")

	x.searched()
	assert.Contains(t, help(), "enter open/close")
	assert.Contains(t, help(), "s smart select")
	assert.Contains(t, help(), "c to Trash")
	assert.Contains(t, help(), "a select every extra copy")

	x.keys("down")
	assert.Contains(t, help(), "enter keep this")

	x.keys("s")
	assert.Contains(t, help(), "enter apply")
	x.keys("enter", "c")
	assert.Contains(t, help(), "y yes, move to Trash")

	cmd := x.keys("y")

	assert.Equal(t, "esc stop", help())

	x.screen.Update(message[moveDoneMsg](t, cmd))

	assert.Contains(t, help(), "enter search again")

	message[ui.BackMsg](t, x.keys("esc"))
}

// Random keys again, this time with every confirmation answered yes
// and every summary followed by a new search: whatever was moved,
// each of the three contents still has a copy outside the Trash.
// (From the independent review of the module.)
func TestRandomKeysWithRealMovesNeverLoseTheLastCopy(t *testing.T) {
	names := []string{
		"space", "space", "enter", "enter", "up", "down", "down", "a", "n", "s", "s", "g", "G", "left", "right",
		"esc", "/", "c", "c", "y", "y", "r",
	}

	total := 0

	for seed := range uint64(10) {
		x := newScreenFixture(t)
		r := rand.New(rand.NewPCG(seed, 7))

		contents := make([][]byte, 0, 3)

		for _, set := range [][3]string{x.report, x.photo, x.song} {
			b, err := os.ReadFile(set[0])
			require.NoError(t, err)

			contents = append(contents, b)
		}

		for step := range 400 {
			total += x.randomStep(r, names)

			for i, want := range contents {
				require.True(t, liveCopy(t, x.env.Home, x.env.TrashDir(), want),
					"seed %d, step %d: content %d has no copy outside the Trash", seed, step, i)
			}
		}
	}

	// The check means something only if copies really went.
	require.Greater(t, total, 8, "confirmed moves over all seeds")
}

// randomStep presses one key, or finishes what a key started, and
// reports how many moves were confirmed.
func (x *screenFixture) randomStep(r *rand.Rand, names []string) int {
	x.t.Helper()

	name := names[r.IntN(len(names))]

	switch {
	case x.screen.state == stateSetup:
		x.screen.Update(message[searchDoneMsg](x.t, x.keys("enter")))
	case x.screen.state == stateSearching:
	case x.screen.state == stateConfirm && name == "y" && len(x.screen.removal.items) > 0:
		x.screen.Update(message[moveDoneMsg](x.t, x.keys("y")))

		return 1
	case x.screen.state == stateSummary:
		x.screen.Update(message[searchDoneMsg](x.t, x.keys("enter")))
	case x.screen.state == stateReview && name == "r" && !x.screen.Capturing() && !x.screen.menu:
		x.screen.Update(message[searchDoneMsg](x.t, x.keys("r")))
	case x.screen.Capturing() && r.IntN(3) == 0:
		x.typeText([]string{"cat", "Down", "~/Pictures", "~/Music", "x", "report"}[r.IntN(6)])
		x.keys("enter")
	default:
		x.keys(name)
	}

	return 0
}

// liveCopy reports whether a file with that content exists below home
// and outside the Trash.
func liveCopy(t *testing.T, home, trash string, want []byte) bool {
	t.Helper()

	found := false

	err := filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if err != nil || found {
			return err
		}

		if d.IsDir() {
			if path == trash || strings.HasSuffix(path, "/Library") {
				return filepath.SkipDir
			}

			return nil
		}

		if info, err := d.Info(); err == nil && info.Size() == int64(len(want)) {
			got, err := os.ReadFile(path)
			found = err == nil && bytes.Equal(got, want)
		}

		return nil
	})
	require.NoError(t, err)

	return found
}
