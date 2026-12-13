package large

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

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
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	default:
		r := []rune(name)

		return tea.KeyPressMsg{Code: r[0], Text: name}
	}
}

// screenFixture is the module's screen over a fixture home.
type screenFixture struct {
	t        *testing.T
	env      env.Env
	screen   *Screen
	open     map[fileKey]string
	revealed []string
}

func newScreenFixture(t *testing.T, settings Settings) *screenFixture {
	t.Helper()

	x := &screenFixture{t: t, env: envtest.New(t), open: map[fileKey]string{}}

	m := Module{
		openFiles: func(env.Env) OpenFiles {
			return func(context.Context) (map[fileKey]string, error) { return x.open, nil }
		},
		spotlight: openedWhenModified,
		reveal: func(_ context.Context, path string) error {
			x.revealed = append(x.revealed, path)

			return nil
		},
	}

	x.screen = newScreen(m, ui.Deps{
		Env: x.env, Config: config.Config{}, Engine: safedelete.New(x.env), Dark: true,
	}, settings)

	return x
}

// run executes a command and feeds what it produces back to the
// screen, once: ticks are delivered but not followed.
func (x *screenFixture) run(cmd tea.Cmd) {
	x.t.Helper()

	for _, msg := range settle(cmd) {
		x.screen.Update(msg)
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

func (x *screenFixture) keys(names ...string) tea.Cmd {
	var cmd tea.Cmd

	for _, name := range names {
		_, cmd = x.screen.Update(press(name))

		// The check before the confirmation runs as a command: wait
		// for it, as the interface does.
		if x.screen.flow.Checking() {
			x.run(cmd)

			cmd = nil
		}
	}

	return cmd
}

func (x *screenFixture) scanned() {
	x.t.Helper()

	x.run(x.screen.Init())
	require.False(x.t, x.screen.flow.Scanning())
}

func (x *screenFixture) view() string {
	return ansi.Strip(x.screen.View(100, 24))
}

func (x *screenFixture) fixtures() {
	x.t.Helper()

	file(x.t, x.env, "Movies/trip.mov", 256*kb, time.Time{})
	file(x.t, x.env, "Movies/old.mov", 96*kb, longAgo.AddDate(-1, 0, 0))
	file(x.t, x.env, "Downloads/tool.dmg", 128*kb, longAgo)
	file(x.t, x.env, "Documents/report.pdf", 32*kb, longAgo)
}

func TestScreenListsByTypeWithNothingSelected(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.scanned()

	view := x.view()
	assert.Contains(t, view, "▾ Video")
	assert.Contains(t, view, "▾ Disk image")
	assert.Contains(t, view, "▾ Other")
	assert.NotContains(t, view, "Archive", "empty types are not shown")
	assert.Regexp(t, `\[ \]\s+today  ~/Movies/trip\.mov\s+\d+ kB`, view, "size, age and path")
	assert.Regexp(t, `\[ \]\s+4y  ~/Movies/old\.mov`, view)
	assert.Contains(t, view, "Selected 0 of 4 · ≈ 0 B", "nothing is preselected")
	assert.Equal(t, "by type, largest first", x.screen.Status())

	// Videos come largest first; select suggested takes nothing.
	assert.Less(t, strings.Index(view, "trip.mov"), strings.Index(view, "old.mov"))

	x.keys("a")
	assert.Contains(t, x.view(), "Selected 0 of 4")
}

func TestScreenSortsAndGroupsByFolder(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.scanned()

	x.keys("s")
	assert.Equal(t, "by type, oldest first", x.screen.Status())

	view := x.view()
	assert.Less(t, strings.Index(view, "old.mov"), strings.Index(view, "trip.mov"))

	x.keys("v")
	assert.Equal(t, "by folder, oldest first", x.screen.Status())

	view = x.view()
	assert.Contains(t, view, "▾ ~/Movies")
	assert.Regexp(t, `4y  video    old\.mov`, view, "the type is shown when the groups do not say it")
	assert.Less(t, strings.Index(view, "~/Movies"), strings.Index(view, "~/Downloads"),
		"the folder of the oldest file first")

	x.keys("s")
	assert.Equal(t, "by folder, largest first", x.screen.Status())
	view = x.view()
	assert.Less(t, strings.Index(view, "~/Movies"), strings.Index(view, "~/Downloads"), "352 kB before 131 kB")

	// The selection survives a change of view.
	x.keys("down", "space")
	x.keys("v")
	assert.Contains(t, x.view(), "Selected 1 of 4")
}

func TestScreenDetails(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.scanned()

	view := x.view()
	assert.Contains(t, view, "Video")
	assert.Contains(t, view, "Files at least 64 kB, or not opened or changed for 1 year and at least 16 kB.")
	assert.Contains(t, view, "Press t to change")

	x.keys("down", "down") // the old video
	view = x.view()
	assert.Contains(t, view, "old.mov")
	assert.Contains(t, view, "~/Movies")
	assert.Regexp(t, `Video · \d+ kB · moved to Trash`, view)
	assert.Contains(t, view, "Last opened 4 years ago")
	assert.Contains(t, view, "Listed as large: at least 64 kB, and old: not opened for 1 year or more.")
}

func TestScreenStreamsWhatItFindsWhileScanning(t *testing.T) {
	x := newScreenFixture(t, small)
	x.screen.Init()
	require.True(t, x.screen.flow.Scanning())

	big := core.Finding{Path: x.env.HomePath("Movies", "big.mov"), Size: 5_000_000}
	small := core.Finding{Path: x.env.HomePath("Movies", "small.mov"), Size: 70_000}

	x.screen.live.record(ui.ScanEvent{Done: 3, Total: 9, Current: "~/Movies"})
	x.screen.live.record(ui.ScanEvent{Done: 3, Total: 9, Finding: &small})
	x.screen.live.record(ui.ScanEvent{Done: 4, Total: 9, Finding: &big})

	view := x.view()
	assert.Contains(t, view, "Scanning your home folder")
	assert.Contains(t, view, "nothing is changed on disk")
	assert.Contains(t, view, "4 of 9 folders read · found 2 files, 5.1 MB")
	assert.Contains(t, view, "Largest so far")
	assert.Less(t, strings.Index(view, "~/Movies/big.mov"), strings.Index(view, "~/Movies/small.mov"))

	// The list keeps the largest only.
	for i := range topShown + 10 {
		x.screen.live.record(ui.ScanEvent{Finding: &core.Finding{Path: "/x", Size: int64(i)}})
	}

	top := x.screen.live.snapshot().top
	assert.Len(t, top, topShown)
	assert.Equal(t, int64(5_000_000), top[0].Size)
	assert.Equal(t, int64(12), top[len(top)-1].Size, "the big one, the small one, and 59 down to 12")
}

func TestScreenCapsTheList(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.screen.limit = 2
	x.scanned()

	assert.Equal(t, "2 of 4 listed · by type, largest first", x.screen.Status())
	assert.Contains(t, x.view(), "Selected 0 of 2")
	assert.Contains(t, x.view(), "Only the first 2 of 4 files are listed; the other 2 take 131 kB.")
}

func TestScreenChangesTheLimits(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.scanned()

	x.keys("t")
	assert.True(t, x.screen.Capturing())
	assert.Equal(t, "limits", x.screen.Status())
	assert.Contains(t, x.view(), "Limits of the scan")
	assert.Contains(t, x.view(), "[64 kB")

	// A bad value is explained and keeps the form open.
	for range len("64 kB") {
		x.keys("backspace")
	}

	x.keys("h", "u", "g", "e", "enter")
	assert.Contains(t, x.view(), `"huge" is not a size like 100MB or 1.5GB`)

	x.screen.Update(struct{}{}) // the cursor blinks
	assert.Contains(t, x.view(), `"huge" is not a size`, "the complaint stays until the user types")

	for range len("huge") {
		x.keys("backspace")
	}

	x.keys("2", "0", "0", "k", "B")

	// Escape leaves everything as it was.
	x.keys("esc")
	assert.False(t, x.screen.Capturing())
	assert.Equal(t, small, x.screen.settings)

	// Enter scans again with the new limits.
	x.keys("t")

	for range len("64 kB") {
		x.keys("backspace")
	}

	x.keys("2", "0", "0", "k", "B")
	x.run(x.keys("enter"))

	assert.Equal(t, int64(200*kb), x.screen.settings.MinSize)
	assert.False(t, x.screen.Capturing())

	view := x.view()
	assert.Contains(t, view, "trip.mov")
	assert.Contains(t, view, "old.mov", "still old")
	assert.Contains(t, view, "tool.dmg", "still old")
	assert.Contains(t, view, "Selected 0 of 4")
}

func TestScreenRevealsInFinder(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.scanned()

	x.run(x.keys("down", "o"))
	assert.Equal(t, []string{x.env.HomePath("Movies", "trip.mov")}, x.revealed)

	x.keys("v")
	x.run(x.keys("up", "o")) // on a folder group
	require.Len(t, x.revealed, 2)
	assert.Equal(t, x.env.HomePath("Movies"), x.revealed[1])
}

func TestScreenTrashesWhatWasConfirmed(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.scanned()

	trip := x.env.HomePath("Movies", "trip.mov")
	old := x.env.HomePath("Movies", "old.mov")

	x.keys("down", "space", "down", "space", "c")

	view := x.view()
	assert.Contains(t, view, "Clean 2 items")
	assert.Contains(t, view, "Moved to Trash")
	assert.Contains(t, view, "~/Movies/trip.mov")
	assert.Contains(t, view, "~/Movies/old.mov")
	assert.Contains(t, view, "broom undo")

	x.run(x.keys("y"))

	view = x.view()
	assert.Contains(t, view, "Done")
	assert.Regexp(t, `Trashed\s+2 items`, view)
	assert.Contains(t, view, "broom undo moves back from the Trash")

	assert.NoFileExists(t, trip)
	assert.NoFileExists(t, old)
	assert.FileExists(t, x.env.HomePath(".Trash", "trip.mov"))
	assert.FileExists(t, x.env.HomePath("Downloads", "tool.dmg"))
}

func TestScreenLeavesAloneWhatWasOpenedSinceTheScan(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.scanned()

	trip := x.env.HomePath("Movies", "trip.mov")

	var st unix.Stat_t
	require.NoError(t, unix.Lstat(trip, &st))

	x.open[fileKey{dev: devOf(&st), ino: st.Ino}] = "QuickTime Player"

	x.keys("down", "space", "c")
	assert.Contains(t, x.view(), "opened by a running process since the scan")
	assert.Contains(t, x.view(), "Nothing left to clean.")

	x.keys("esc")
	view := x.view()
	assert.Contains(t, view, "trip.mov  in use")
	assert.Contains(t, view, "Selected 0 of 4")
	assert.Contains(t, view, "Open in QuickTime Player")
	assert.FileExists(t, trip)
}

func TestScreenMarksFilesOpenAtTheScan(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()

	trip := x.env.HomePath("Movies", "trip.mov")

	var st unix.Stat_t
	require.NoError(t, unix.Lstat(trip, &st))

	x.open[fileKey{dev: devOf(&st), ino: st.Ino}] = "QuickTime Player"
	x.scanned()

	// Toggling the type group leaves the file in use alone.
	x.keys("space")
	assert.Contains(t, x.view(), "Selected 1 of 4")
	assert.Contains(t, x.view(), "trip.mov  in use")

	// Pointed at on its own row, it is taken.
	x.keys("down", "space", "c")
	assert.Contains(t, x.view(), "In use right now: QuickTime Player")
}

func TestScreenShowsWhatItCouldNotRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}

	x := newScreenFixture(t, small)
	x.fixtures()

	locked := x.env.HomePath("Documents", "private")
	envtest.Mkdir(t, locked)
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	x.scanned()

	x.keys("G")
	view := x.view()
	assert.Contains(t, view, "Could not be read")
	assert.Contains(t, view, "~/Documents/private  no access")

	x.keys("up") // the group
	assert.Contains(t, x.view(), "Full Disk Access")
}

func TestScreenKeys(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()

	x.screen.Init()
	assert.Len(t, x.screen.Keys(), 1, "while scanning: back only")

	x.scanned()

	keys := x.screen.Keys()
	footer := helps(keys[0])
	assert.Contains(t, footer, "s sort")
	assert.Contains(t, footer, "v view")
	assert.NotContains(t, footer, "enter expand", "moved to the help, to leave room")

	all := helps(keys...)
	assert.Contains(t, all, "o show in Finder")
	assert.Contains(t, all, "t change the limits")
	assert.Contains(t, all, "enter expand")

	x.keys("t")
	assert.Equal(t, "tab next field enter scan again esc cancel", helps(x.screen.Keys()...))
}

func TestScreenFitsItsArea(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.screen.Init()

	check := func() {
		for _, size := range [][2]int{{80, 20}, {50, 8}, {140, 40}} {
			view := x.screen.View(size[0], size[1])
			lines := strings.Split(view, "\n")
			assert.Len(t, lines, size[1])

			for _, l := range lines {
				assert.Equal(t, size[0], lipgloss.Width(l))
			}
		}
	}

	check() // scanning
	x.scanned()
	check() // review
	x.keys("t")
	check() // limits
}

func TestScreenFollowsTheBackground(t *testing.T) {
	x := newScreenFixture(t, small)
	x.screen.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	assert.False(t, x.screen.theme.Dark)
}

func helps(groups ...[]key.Binding) string {
	var parts []string

	for _, g := range groups {
		for _, b := range g {
			parts = append(parts, b.Help().Key+" "+b.Help().Desc)
		}
	}

	return strings.Join(parts, " ")
}

// A file judged by its last change says so, not "unused".
func TestScreenSaysWhenTheAgeIsTheLastChange(t *testing.T) {
	x := newScreenFixture(t, small)
	x.screen.m.spotlight = nil
	x.screen.deps.Env.Now = func() time.Time { return time.Now().AddDate(2, 0, 0) }

	file(t, x.env, "Documents/report.pdf", 32*kb, time.Now().AddDate(-1, 0, 0))
	x.scanned()

	x.keys("down")

	view := x.view()
	assert.Contains(t, view, "Last changed 3 years ago")
	assert.Contains(t, view, "old: last changed 1 year or more ago")
	assert.NotContains(t, view, "unused")
}
