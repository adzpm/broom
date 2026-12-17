package diskusage

import (
	"fmt"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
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
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	case "home":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	default:
		return tea.KeyPressMsg{Code: rune(name[0]), Text: name}
	}
}

// settle runs a command and everything batched inside it, and returns
// the messages produced. Ticks are left out: they only redraw.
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

type screenFixture struct {
	t   *testing.T
	env env.Env
	s   *Screen
}

func newScreenFixture(t *testing.T, cfg config.Config) *screenFixture {
	t.Helper()

	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())

	deps := ui.Deps{Env: e, Config: cfg, Engine: safedelete.New(e, safedelete.WithExclusions(cfg.Exclude)), Dark: true}

	return &screenFixture{t: t, env: e, s: newScreen(deps)}
}

// run delivers a command's results to the screen, and theirs in turn,
// leaving out the ticks that only redraw.
func (x *screenFixture) run(cmd tea.Cmd) {
	for _, msg := range settle(cmd) {
		if msg == nil || strings.HasSuffix(strings.ToLower(fmt.Sprintf("%T", msg)), "tickmsg") {
			continue
		}

		_, next := x.s.Update(msg)
		x.run(next)
	}
}

func (x *screenFixture) open() *screenFixture {
	x.t.Helper()

	x.run(x.s.Init())
	require.Equal(x.t, stateBrowse, x.s.state)

	return x
}

func (x *screenFixture) keys(names ...string) tea.Cmd {
	var cmd tea.Cmd

	for _, name := range names {
		_, cmd = x.s.Update(press(name))
	}

	return cmd
}

func (x *screenFixture) view() string {
	return ansi.Strip(x.s.View(80, 20))
}

// at puts the cursor on the entry with the given name.
func (x *screenFixture) at(name string) {
	x.t.Helper()

	for i, r := range x.s.list {
		if r.Name == name {
			x.s.cursor = i

			return
		}
	}

	x.t.Fatalf("no entry %q", name)
}

func TestScreenMeasuresTheHomeFolderWhenOpened(t *testing.T) {
	x := newScreenFixture(t, config.Config{})

	cmd := x.s.Init()
	require.NotNil(t, cmd)
	assert.Equal(t, stateScanning, x.s.state)
	assert.Equal(t, "measuring", x.s.Status())
	assert.Contains(t, x.view(), "MEASURING ~")
	assert.Contains(t, x.view(), "nothing is changed on disk")

	x.run(cmd)

	view := x.view()
	assert.Equal(t, stateBrowse, x.s.state)
	assert.True(t, strings.HasPrefix(x.s.Status(), "measured in "))
	assert.True(t, strings.HasPrefix(view, "  ~ "), "the breadcrumb, after the margin")
	assert.Contains(t, view, "sorted by size")
	assert.Equal(t, "Movies", x.s.list[0].Name, "largest first")
	assert.Contains(t, view, "Movies/")
	assert.Contains(t, view, "%", "each entry has its share")
	assert.Contains(t, view, "━", "and a bar")
	assert.Contains(t, view, "Volume: ")
}

func TestScreenDrillsDownAndBackUp(t *testing.T) {
	x := newScreenFixture(t, config.Config{}).open()

	x.at("Library")
	x.keys("enter")
	assert.Contains(t, x.view(), "~ › Library")
	assert.Equal(t, "Caches", x.s.list[0].Name)

	x.keys("enter")
	assert.Contains(t, x.view(), "~ › Library › Caches")

	x.keys("backspace", "backspace")
	assert.Equal(t, x.s.res.Root, x.s.dir)
	assert.Equal(t, "Library", x.s.list[x.s.cursor].Name, "the cursor is on the folder just left")

	x.keys("backspace")
	assert.Contains(t, x.view(), "top of what was measured")

	x.at("notes.txt")
	x.keys("enter")
	assert.Contains(t, x.view(), "A file: nothing to open")
	assert.Equal(t, x.s.res.Root, x.s.dir)
}

func TestScreenSortsBySizeNameAndCount(t *testing.T) {
	x := newScreenFixture(t, config.Config{}).open()

	x.keys("s")
	assert.Contains(t, x.view(), "sorted by name")
	assert.Equal(t, ".ssh", x.s.list[0].Name)

	x.keys("s")
	assert.Contains(t, x.view(), "sorted by items")
	assert.Equal(t, "Library", x.s.list[0].Name)

	x.keys("s")
	assert.Contains(t, x.view(), "sorted by size")
}

func TestScreenMovesAnEntryToTheTrash(t *testing.T) {
	x := newScreenFixture(t, config.Config{}).open()
	total := x.s.res.Root.Size

	x.at("Movies")
	x.keys("enter")
	x.at("film.mov")
	x.run(x.keys("t"))

	require.NotNil(t, x.s.child, "the confirmation is open")
	view := x.view()
	assert.Contains(t, view, "CLEAN 1 ITEM")
	assert.Contains(t, view, "Moved to Trash")
	assert.Contains(t, view, "~/Movies/film.mov")
	assert.Contains(t, view, "broom undo")
	assert.Equal(t, "confirm", x.s.Status())
	assert.False(t, x.s.Busy())

	x.run(x.keys("y"))
	assert.Contains(t, x.view(), "Trashed")

	x.run(x.keys("esc"))
	require.Nil(t, x.s.child, "back in the view")

	assert.False(t, envtest.Exists(t, x.env.HomePath("Movies", "film.mov")))
	assert.True(t, envtest.Exists(t, x.env.HomePath(".Trash", "film.mov")))
	assert.Contains(t, x.view(), "Moved film.mov to the Trash")
	assert.Contains(t, x.view(), "broom undo")
	assert.Empty(t, x.s.list, "the folder is empty now")
	assert.Contains(t, x.view(), "This folder is empty.")
	assert.Equal(t, total, x.s.res.Root.Size, "in the Trash, still on the disk")

	x.keys("backspace")
	x.at(".Trash")
	x.keys("enter")
	assert.Contains(t, x.view(), "film.mov", "the Trash shows what went into it")
}

func TestScreenDeclineMovesNothing(t *testing.T) {
	x := newScreenFixture(t, config.Config{}).open()

	x.at("notes.txt")
	x.run(x.keys("t"))
	require.NotNil(t, x.s.child)

	x.run(x.keys("n"))
	assert.Nil(t, x.s.child)
	assert.Contains(t, x.view(), "Nothing was moved.")
	assert.True(t, envtest.Exists(t, x.env.HomePath("notes.txt")))
}

func TestScreenShowsRefusalsWithTheirReason(t *testing.T) {
	x := newScreenFixture(t, config.Config{Exclude: []string{}}).open()

	x.at(".ssh")
	x.run(x.keys("t"))
	assert.Nil(t, x.s.child, "no confirmation for what is refused")
	assert.Regexp(t, `\n  Not moved: broom does not move hidden entries at the top of your home +\n  folder:`, x.view(),
		"the message stands after the margin, and wraps before the one at the right")

	x.at("Library")
	x.run(x.keys("t"))
	assert.Contains(t, x.view(), "Not moved: broom does not move what is in ~/Library")

	x.at("Documents")
	x.run(x.keys("t"))
	assert.Contains(t, x.view(), "Not moved: protected: holds the user's own files.")

	envtest.Write(t, x.env.HomePath("Projects", "logs", "late.log"), 10)
	x.at("Projects")
	x.keys("enter")
	x.at("logs")
	x.run(x.keys("t"))
	assert.Contains(t, x.view(), "changed since the scan: press r")

	assert.True(t, envtest.Exists(t, x.env.HomePath(".ssh", "id_ed25519")))
}

func TestScreenHonorsTheConfiguration(t *testing.T) {
	x := newScreenFixture(t, config.Config{})
	notes := x.env.HomePath("notes.txt")

	x = &screenFixture{t: t, env: x.env, s: newScreen(ui.Deps{
		Env: x.env, Config: config.Config{Exclude: []string{notes}},
		Engine: safedelete.New(x.env, safedelete.WithExclusions([]string{notes})), Dark: true,
	})}
	x.open()

	assert.Regexp(t, `notes\.txt\s+\[excluded\]  \n`, x.view(), "the mark stands at the right margin")

	x.at("notes.txt")
	x.run(x.keys("t"))
	assert.Contains(t, x.view(), "Not moved: protected: excluded in the broom configuration.")

	off := newScreenFixture(t, config.Config{Rules: map[string]bool{RuleTrash: false}}).open()
	off.at("notes.txt")
	off.run(off.keys("t"))
	assert.Contains(t, off.view(), "switched off in the configuration")
}

func TestScreenMeasuresAFolderAgain(t *testing.T) {
	x := newScreenFixture(t, config.Config{}).open()

	x.at("Library")
	x.keys("enter")

	before := x.s.dir.Size
	envtest.Write(t, x.env.HomePath("Library", "big.bin"), 2<<20)

	x.run(x.keys("r"))
	assert.Equal(t, stateBrowse, x.s.state)
	assert.Greater(t, x.s.dir.Size, before)
	assert.Equal(t, "big.bin", x.s.list[0].Name)
	assert.Contains(t, x.view(), "Measured again in")
	assert.Same(t, x.s.dir, x.s.res.Root.Dirs[indexOf(x.s.res.Root, "Library")])
}

func indexOf(d *Dir, name string) int {
	for i, c := range d.Dirs {
		if c.Name == name {
			return i
		}
	}

	return -1
}

func TestScreenStopsAScan(t *testing.T) {
	x := newScreenFixture(t, config.Config{})

	x.s.Init()
	_, cmd := x.s.Update(press("esc"))
	require.NotNil(t, cmd)
	assert.Equal(t, ui.BackMsg{}, cmd(), "nothing measured yet: back to the main screen")

	x = newScreenFixture(t, config.Config{}).open()
	x.keys("r")
	assert.Equal(t, stateScanning, x.s.state)

	_, cmd = x.s.Update(press("esc"))
	assert.Nil(t, cmd)
	assert.Equal(t, stateBrowse, x.s.state)
	assert.Contains(t, x.view(), "Stopped. The earlier measure stays.")

	// What the stopped run reports later is ignored.
	x.s.Update(measureDoneMsg{run: x.s.run - 1})
	assert.Equal(t, stateBrowse, x.s.state)
}

func TestScreenMeasuresAnotherLocation(t *testing.T) {
	x := newScreenFixture(t, config.Config{}).open()
	tree(t, x.env.Root, map[string]int{"opt/tool/bin": 50_000})

	x.keys("o")
	view := x.view()
	assert.Contains(t, view, "CHOOSE WHAT TO MEASURE")
	assert.Contains(t, view, "Home folder")
	assert.Contains(t, view, "Whole disk")
	assert.Contains(t, view, "read-only")

	x.keys("esc")
	assert.Equal(t, stateBrowse, x.s.state, "esc returns to what was measured")

	x.keys("o", "down")
	x.run(x.keys("enter"))
	require.Equal(t, stateBrowse, x.s.state)
	assert.Equal(t, x.env.Root, x.s.res.Path)

	x.at("opt")
	x.keys("enter")
	x.at("tool")
	x.run(x.keys("t"))
	assert.Contains(t, x.view(), "outside your home folder and other volumes broom only measures")
}

func TestScreenShowsWhatItCouldNotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not stop root")
	}

	x := newScreenFixture(t, config.Config{})
	locked := x.env.HomePath("Locked")
	tree(t, locked, map[string]int{"x": 10})
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	x.open()

	view := x.view()
	assert.Contains(t, view, "unknown")
	assert.Regexp(t, `Locked/\s+\[no access\]  \n`, view)
	assert.Contains(t, view, "≥ ", "the total is a lower bound")

	x.at("Locked")
	assert.Contains(t, x.view(), "Full Disk Access")

	x.keys("enter")
	assert.Contains(t, x.view(), "could not read this folder")
}

func TestScreenViewsFitTheirAreaExactly(t *testing.T) {
	x := newScreenFixture(t, config.Config{})

	check := func(state string) {
		t.Helper()

		for _, size := range [][2]int{{80, 20}, {50, 8}, {160, 40}} {
			view := x.s.View(size[0], size[1])
			lines := strings.Split(view, "\n")

			require.Len(t, lines, size[1], "%s at %v", state, size)

			for _, l := range lines {
				assert.Equal(t, size[0], ui.StringWidth(l), "%s at %v: %q", state, size, ansi.Strip(l))
			}
		}
	}

	x.s.Init()
	check("scanning")

	x.open()
	check("browsing")

	x.s.say(toneGood, strings.Repeat("a long message that wraps ", 20))
	check("with a long message")

	x.keys("v")
	check("the volume")

	x.s.space = Space{SnapshotsKnown: true, Snapshots: []Snapshot{{Name: strings.Repeat("a long name ", 20)}}}

	check("the volume, scrolled")
	x.keys("esc")

	x.keys("o")
	check("choosing")

	x.keys("esc")
	x.at("notes.txt")
	x.run(x.keys("t"))
	check("confirming")
}

func TestScreenKeysDescribeEachState(t *testing.T) {
	x := newScreenFixture(t, config.Config{})

	names := func() []string {
		var out []string

		for _, group := range x.s.Keys() {
			for _, b := range group {
				out = append(out, b.Help().Desc)
			}
		}

		return out
	}

	x.s.Init()
	assert.Equal(t, []string{"stop"}, names())

	x.open()
	assert.Subset(t, names(),
		[]string{"open folder", "up a folder", "move to Trash", "sort", "volume", "measure again", "other location"})

	x.keys("v")
	assert.Equal(t, []string{"back", "up", "down", "measure again"}, names())
	x.keys("esc")
	assert.False(t, x.s.Capturing())

	x.keys("o")
	assert.Subset(t, names(), []string{"measure", "back"})
}

func TestScreenFollowsTheTerminalBackground(t *testing.T) {
	x := newScreenFixture(t, config.Config{}).open()

	x.s.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	assert.False(t, x.s.theme.Dark)
}

// From the second round of the review: the engine's look through a
// folder runs once, off the interface, with progress, and esc stops it.
func TestScreenChecksOffTheInterface(t *testing.T) {
	x := newScreenFixture(t, config.Config{}).open()

	x.at("Projects")
	cmd := x.keys("t")

	require.NotNil(t, cmd, "the check is a command, not a wait")
	require.NotNil(t, x.s.child)
	assert.Equal(t, "checking", x.s.Status())
	assert.Contains(t, x.view(), "CHECKING 1 ITEM")
	assert.Contains(t, x.view(), "stops")

	x.keys("esc")
	x.run(cmd)

	assert.Nil(t, x.s.child)
	assert.Contains(t, x.view(), "Nothing was moved.")
	assert.True(t, envtest.Exists(t, x.env.HomePath("Projects", "app")))

	// Run to the end, the check opens the confirmation.
	x.at("Projects")
	x.run(x.keys("t"))
	require.NotNil(t, x.s.child)
	assert.Contains(t, x.view(), "CLEAN 1 ITEM")
}
