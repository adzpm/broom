package uninstall

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// driver runs the screen the way the shell does: it feeds keys and
// carries every command to its end, so that a test sees what a user
// would after the screen settled.
type driver struct {
	t   *testing.T
	env env.Env
	s   *screen
	// closed is set when the screen asked the shell to close it.
	closed bool
}

func drive(t *testing.T, e env.Env, f facts) *driver {
	t.Helper()

	d := &driver{t: t, env: e}
	d.s = newScreen(ui.Deps{Env: e, Engine: safedelete.New(e), Dark: true}, f)
	// A blinking cursor is a timer that asks for itself again.
	d.s.filter.SetVirtualCursor(false)
	d.run(d.s.Init())

	return d
}

// run executes a command and everything that follows from it. Ticks
// of spinners and progress only repaint, and each one asks for the
// next: they are let go.
func (d *driver) run(cmd tea.Cmd) {
	d.t.Helper()

	for _, msg := range settle(cmd) {
		if _, back := msg.(ui.BackMsg); back {
			d.closed = true

			continue
		}

		name := strings.ToLower(fmt.Sprintf("%T", msg))
		if strings.Contains(name, "tick") || strings.Contains(name, "refresh") {
			continue
		}

		_, next := d.s.Update(msg)
		d.run(next)
	}
}

// settle runs a command and returns the messages it produces, those
// of a batch in the order of its members. The members run at the same
// time, as they do in the program: a timer does not hold up the rest.
func settle(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}

	msg := cmd()

	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		if msg == nil {
			return nil
		}

		return []tea.Msg{msg}
	}

	parts := make([][]tea.Msg, len(batch))

	var wg sync.WaitGroup

	for i, c := range batch {
		wg.Go(func() { parts[i] = settle(c) })
	}

	wg.Wait()

	return slices.Concat(parts...)
}

func (d *driver) keys(names ...string) {
	d.t.Helper()

	for _, name := range names {
		var msg tea.KeyPressMsg

		switch name {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "space":
			msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "up":
			msg = tea.KeyPressMsg{Code: tea.KeyUp}
		default:
			msg = tea.KeyPressMsg{Code: []rune(name)[0], Text: name}
		}

		_, cmd := d.s.Update(msg)
		d.run(cmd)
	}
}

func (d *driver) typed(text string) {
	d.t.Helper()

	for _, r := range text {
		d.keys(string(r))
	}
}

// view is the screen as a terminal without colors shows it.
func (d *driver) view() string {
	return ansi.Strip(d.s.View(80, 20))
}

// rows returns the names of the applications on screen, top to bottom.
func (d *driver) rows() []string {
	out := make([]string, 0, len(d.s.rows))
	for _, a := range d.s.rows {
		out = append(out, a.name)
	}

	return out
}

// goTo moves the cursor of the list onto an application.
func (d *driver) goTo(name string) {
	d.t.Helper()

	for i, a := range d.s.rows {
		if a.name == name {
			d.s.cursor = i

			return
		}
	}

	d.t.Fatalf("no application %q in %v", name, d.rows())
}

// machine is a fixture with one application of every kind.
func machine(t *testing.T) (env.Env, *fake) {
	t.Helper()

	e := envtest.New(t, env.Proc{PID: 9, Path: "/Applications/Browser.app/Contents/MacOS/main", Name: "Browser"})

	editor := editor(t, e)
	browser := install(t, e, "Applications/Browser.app", bundle{id: "com.web.browser", version: "131.0"})
	notes := install(t, e, "Applications/Utilities/Notes Plus.app", bundle{id: "com.vendor.notesplus", store: true})
	install(t, e, "System/Applications/Safari.app", bundle{id: "com.apple.Safari"})
	envtest.Symlink(t, "../System/Applications/Safari.app", e.SysPath("Applications", "Safari.app"))

	envtest.Write(t, e.SysPath("Applications", "Browser.app", "Contents", "Resources", "big"), 900_000)
	envtest.Write(t, e.SysPath("Applications", "Utilities", "Notes Plus.app", "Contents", "Resources", "big"), 300_000)

	leave(t, e,
		"Application Support/Editor", "Caches/com.example.editor", "Preferences/com.example.editor.plist",
		"Caches/com.web.browser", "Caches/com.gone.painter", "Application Support/com.gone.painter",
		"Containers/org.oldtool.player",
	)
	envtest.Write(t, e.SysPath("Library", "Application Support", "Editor", "license"), 100)

	return e, &fake{used: map[string]time.Time{
		editor:  time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		browser: time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC),
		notes:   time.Date(2025, 3, 2, 12, 0, 0, 0, time.UTC),
	}}
}

func TestListShowsTheApplications(t *testing.T) {
	e, f := machine(t)
	d := drive(t, e, f)

	assert.Equal(t, []string{"Browser", "Editor", "Notes Plus", "Safari"}, d.rows())
	assert.Equal(t, "Uninstall applications", d.s.Title())
	assert.Equal(t, "4 applications", d.s.Status())
	assert.False(t, d.s.Busy())

	view := d.view()
	lines := strings.Split(view, "\n")

	assert.Contains(t, lines[0], "APPLICATION")
	assert.Contains(t, lines[0], "LAST USED")
	assert.Regexp(t, `▶ Browser +131\.0 +[\d.]+ [kM]B +2026-12-12 +RUNNING`, lines[1])
	assert.Regexp(t, `  Editor +4\.2 +[\d.]+ [kM]B +2026-11-30 *$`, lines[2])
	assert.Regexp(t, `  Notes Plus +— +[\d.]+ [kM]B +2025-03-02 +App Store`, lines[3])
	assert.Regexp(t, `  Safari +— +— +— +PART OF MACOS`, lines[4])

	assert.Contains(t, view, e.SysPath("Applications", "Browser.app")[len(e.SysPath("Applications")):])
	assert.Contains(t, view, "Browser is running. Quit it first, then scan again.")
	assert.Contains(t, view, "4 APPLICATIONS")
	assert.Contains(t, view, "sorted by name")
}

func TestListSortsAndFilters(t *testing.T) {
	e, f := machine(t)
	d := drive(t, e, f)

	d.keys("s")
	assert.Equal(t, []string{"Browser", "Notes Plus", "Editor", "Safari"}, d.rows(), "by size, largest first")
	assert.Contains(t, d.view(), "sorted by size, largest first")

	d.keys("s")
	assert.Equal(t, []string{"Notes Plus", "Editor", "Browser", "Safari"}, d.rows(),
		"by last use, longest ago first; what has no date comes last")

	d.keys("s")
	assert.Equal(t, []string{"Browser", "Editor", "Notes Plus", "Safari"}, d.rows(), "and by name again")

	d.keys("/")
	assert.True(t, d.s.Capturing(), "letters go to the filter, not to the shell")
	d.typed("note")
	assert.Equal(t, []string{"Notes Plus"}, d.rows())

	d.keys("enter")
	assert.False(t, d.s.Capturing())
	assert.Contains(t, d.view(), "filter: note (esc clears)")
	assert.Contains(t, d.view(), "1 APPLICATION ")

	d.keys("esc")
	assert.Len(t, d.rows(), 4, "the first escape clears the filter")
	assert.False(t, d.closed)

	d.keys("/")
	d.typed("com.web")
	assert.Equal(t, []string{"Browser"}, d.rows(), "the bundle identifier is searched too")
	d.keys("esc")
	assert.Len(t, d.rows(), 4)

	d.keys("/")
	d.typed("zzz")
	assert.Contains(t, d.view(), "Nothing matches.")
	d.keys("esc")

	d.keys("esc")
	assert.True(t, d.closed, "the second one leaves the screen")
}

func TestListMovesAndKeepsItsPlace(t *testing.T) {
	e, f := machine(t)
	d := drive(t, e, f)

	d.keys("j", "down")
	assert.Equal(t, "Notes Plus", d.s.current().name)

	d.keys("s")
	assert.Equal(t, "Notes Plus", d.s.current().name, "sorting keeps the cursor on its application")

	d.keys("G")
	assert.Equal(t, "Safari", d.s.current().name)
	d.keys("g")
	assert.Equal(t, "Browser", d.s.current().name)
	d.keys("k", "up")
	assert.Equal(t, "Browser", d.s.current().name, "the cursor stops at the top")
}

func TestWhatShipsWithMacOSCannotBeOpened(t *testing.T) {
	e, f := machine(t)
	d := drive(t, e, f)

	d.goTo("Safari")
	assert.Contains(t, d.view(), "Part of macOS: it lives on the system volume.")

	d.keys("enter")
	assert.Nil(t, d.s.sub, "there is nothing to show for it")
}

func TestUninstallFromTheInterface(t *testing.T) {
	e, f := machine(t)
	d := drive(t, e, f)

	d.goTo("Editor")
	d.keys("enter")

	require.NotNil(t, d.s.sub)
	assert.Equal(t, "Uninstall › Editor", d.s.Title())

	view := d.view()
	assert.Regexp(t, `◼ ▾ Editor +4 items`, view)
	assert.Regexp(t, `◼ +Editor\.app`, view)
	assert.Regexp(t, `◼ +Application Support/Editor`, view)
	assert.Regexp(t, `◼ +Caches/com\.example\.editor`, view)
	assert.Regexp(t, `◼ +Preferences/com\.example\.editor\.plist`, view)
	assert.Contains(t, view, "Needs administrator rights, not removed")
	assert.Regexp(t, ` · +/Library/Application Support/Editor +NEEDS ADMIN RIGHTS`, view)
	assert.Contains(t, view, "SELECTED 4 OF 5")
	assert.Contains(t, view, "Settings, sign-ins and data stored in these folders go with it.")

	// Why an entry is on the list is on screen with it.
	d.keys("down", "down")
	assert.Contains(t, d.view(), "Named after the application, and no other application has that name.")

	// The confirmation names everything that goes, and nothing else.
	d.keys("c")
	confirm := d.view()
	assert.Contains(t, confirm, "CLEAN 4 ITEMS")
	assert.Contains(t, confirm, "Moved to Trash")
	assert.Contains(t, confirm, "Editor.app")
	assert.Contains(t, confirm, "~/Library/Caches/com.example.editor")
	assert.NotContains(t, confirm, "license")
	assert.NotContains(t, confirm, "com.web.browser")

	d.keys("y")

	summary := d.view()
	assert.Contains(t, summary, "Trashed  4 items")
	assert.Contains(t, summary, "Changed your mind? broom undo moves back from the Trash what this run put")
	assert.Contains(t, summary, "In the Trash now:")
	assert.Contains(t, summary, "~/Library/Application Support/Editor")
	assert.Contains(t, summary, "removals.jsonl")

	assert.False(t, envtest.Exists(t, e.SysPath("Applications", "Editor.app")))
	assert.False(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.example.editor")))
	assert.True(t, envtest.Exists(t, e.HomePath(".Trash", "Editor.app")))
	assert.True(t, envtest.Exists(t, e.SysPath("Library", "Application Support", "Editor", "license")),
		"what needs administrator rights stays")
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.web.browser")))

	// Leaving the summary leads back to the list, without the application.
	d.keys("esc")
	assert.Nil(t, d.s.sub)
	assert.False(t, d.closed, "the module stays open")
	assert.Equal(t, []string{"Browser", "Notes Plus", "Safari"}, d.rows())
}

func TestARunningApplicationCanBeLookedAtAndNotRemoved(t *testing.T) {
	e, f := machine(t)
	d := drive(t, e, f)

	d.goTo("Browser")
	d.keys("enter")

	view := d.view()
	assert.Regexp(t, `Browser\s+RUNNING: QUIT IT FIRST`, view)
	assert.Regexp(t, ` · +Browser\.app +IN USE`, view)
	assert.Regexp(t, ` · +Caches/com\.web\.browser +IN USE`, view)
	assert.Contains(t, view, "SELECTED 0 OF 2")

	// Neither a key on the row, nor one on the group, nor "select
	// suggested" checks anything; there is nothing to confirm.
	d.keys("space", "down", "space", "a", "c")
	assert.Contains(t, d.view(), "SELECTED 0 OF 2")
	assert.NotContains(t, d.view(), "clean now")

	d.keys("esc")
	assert.Nil(t, d.s.sub)
	assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Browser.app")))
}

func TestAnApplicationThatNeedsAdministratorRightsIsShownWithTheReason(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may move anything")
	}

	e, f := machine(t)
	path := e.SysPath("Applications", "Editor.app")

	require.NoError(t, os.Chmod(path, 0o555))
	t.Cleanup(func() { _ = os.Chmod(path, 0o755) })

	d := drive(t, e, f)

	d.goTo("Editor")
	assert.Regexp(t, `Editor +4\.2 .* NEEDS ADMIN RIGHTS`, d.view())
	assert.Contains(t, d.view(), "You have no right to move it")

	d.keys("enter")

	view := d.view()
	assert.Regexp(t, ` · +Editor\.app +NEEDS ADMIN RIGHTS`, view)
	assert.Regexp(t, ` · +Caches/com\.example\.editor +STAYS`, view)
	assert.Contains(t, view, "SELECTED 0 OF 5")

	d.keys("a", "c")
	assert.NotContains(t, d.view(), "clean now")
}

func TestOrphansAreNeverSelectedForTheUser(t *testing.T) {
	e, f := machine(t)
	d := drive(t, e, f)

	d.keys("o")

	require.NotNil(t, d.s.sub)
	assert.Equal(t, "Uninstall › Leftovers of removed apps", d.s.Title())

	view := d.view()
	assert.Regexp(t, `◻ ▾ com\.gone\.painter\s+CHECK FIRST +2 items`, view)
	assert.Regexp(t, `◻ +Application Support/com\.gone\.painter`, view)
	assert.Regexp(t, `◻ ▾ org\.oldtool\.player\s+CHECK FIRST +1 item`, view)
	assert.Contains(t, view, "SELECTED 0 OF 3")
	assert.NotContains(t, view, "com.example.editor", "what belongs to an installed application is not an orphan")

	d.keys("a")
	assert.Contains(t, d.view(), "SELECTED 0 OF 3", "select suggested suggests none of them")

	// The reason is on screen with the entry: as much of it as the six
	// rows of the pane hold between the margins.
	d.keys("down")
	assert.Contains(t, d.view(), "No installed application, and none of their helpers, has the bundle")
	assert.Contains(t, d.view(), "and Spotlight knows nothing with it anywhere on")

	// Pointing at an identifier takes what is named after it.
	d.keys("up", "space")
	assert.Contains(t, d.view(), "SELECTED 2 OF 3")

	d.keys("c")
	confirm := d.view()
	assert.Contains(t, confirm, "CLEAN 2 ITEMS")
	assert.Contains(t, confirm, "! Leftovers of removed applications: If one of these applications is only")

	d.keys("y")
	assert.Contains(t, d.view(), "In the Trash now:")
	assert.Equal(t, 1, strings.Count(d.view(), "broom undo"), "the way back is said once")
	assert.False(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.gone.painter")))
	assert.True(t, envtest.Exists(t, e.HomePath(".Trash", "com.gone.painter")))
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Containers", "org.oldtool.player")))
}

func TestKeysDescribeEachState(t *testing.T) {
	e, f := machine(t)
	d := drive(t, e, f)

	help := func() []string {
		var out []string

		for _, group := range d.s.Keys() {
			for _, b := range group {
				out = append(out, b.Help().Key+" "+b.Help().Desc)
			}
		}

		return out
	}

	assert.Equal(t, []string{"enter open", "/ filter", "s sort", "o orphaned leftovers"}, help()[:4])
	assert.Contains(t, help(), "r scan again")
	assert.Contains(t, help(), "esc back")

	d.keys("/")
	assert.Equal(t, []string{"enter keep filter", "esc clear filter"}, help())
	d.keys("esc")

	d.goTo("Editor")
	d.keys("enter")
	assert.Contains(t, help(), "c clean selected", "an open application has the keys of the flow")
	assert.Equal(t, "scanned in 0.0s", d.s.Status())

	// While it looks for the applications only leaving is on offer.
	fresh := newScreen(ui.Deps{Env: e, Engine: safedelete.New(e)}, f)
	fresh.Init()

	keys := fresh.Keys()
	require.Len(t, keys, 1)
	assert.True(t, key.Matches(tea.KeyPressMsg{Code: tea.KeyEscape}, keys[0][0]))
	assert.Equal(t, "looking for applications", fresh.Status())
	assert.Contains(t, ansi.Strip(fresh.View(80, 20)), "LOOKING FOR APPLICATIONS")
}

func TestScanAgainForgetsWhatTheToolsSaid(t *testing.T) {
	e, f := machine(t)
	d := drive(t, e, f)

	install(t, e, "Applications/Added.app", bundle{id: "com.example.added"})
	f.used[e.SysPath("Applications", "Editor.app")] = time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)

	d.keys("r")

	assert.Contains(t, d.rows(), "Added")
	assert.Contains(t, d.view(), "2026-12-13", "the date is asked again, not remembered")
}

func TestViewsFitTheirAreaExactly(t *testing.T) {
	e, f := machine(t)

	for _, size := range [][2]int{{80, 20}, {50, 8}, {120, 40}, {200, 12}, {64, 5}} {
		d := drive(t, e, f)

		check := func(state string) {
			t.Helper()

			lines := strings.Split(d.s.View(size[0], size[1]), "\n")
			require.Len(t, lines, size[1], "%s at %dx%d", state, size[0], size[1])

			for i, line := range lines {
				require.Equal(t, size[0], ui.StringWidth(line), "%s at %dx%d, line %d: %q",
					state, size[0], size[1], i, ansi.Strip(line))
			}
		}

		check("list")
		d.keys("/")
		check("filter")
		d.keys("esc")
		d.goTo("Editor")
		d.keys("enter")
		check("application")
		d.keys("esc", "o")
		check("orphans")
	}
}

func TestEmptyMachine(t *testing.T) {
	d := drive(t, envtest.New(t), &fake{})

	assert.Contains(t, d.view(), "NO APPLICATIONS FOUND")
	assert.Equal(t, "0 applications", d.s.Status())

	d.keys("enter", "j", "s")
	assert.Nil(t, d.s.sub)
}

func TestScreenFollowsTheTerminalBackground(t *testing.T) {
	e, f := machine(t)
	d := drive(t, e, f)

	assert.True(t, d.s.theme.Dark)

	d.s.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	assert.False(t, d.s.theme.Dark)

	// An open flow is told as well: it draws with its own theme.
	d.goTo("Editor")
	d.keys("enter")

	sub := d.s.sub
	d.s.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#000000")})
	assert.True(t, d.s.theme.Dark)
	assert.Same(t, sub, d.s.sub)
}

// lateProcesses is a process list that changes while a screen is open.
type lateProcesses struct{ list []env.Proc }

func (s *lateProcesses) Processes(context.Context) ([]env.Proc, error) { return s.list, nil }

// From the integration review of pull request 8. Leftovers of a
// removed application are named after its bundle identifier, and the
// scan holds one back while a process with that identifier runs. The
// flow asks the same right before its confirmation, so an application
// started after the scan (from a disk image, where neither broom nor
// Spotlight looks) keeps its data. The flow asks by name only for a
// rule that declares core.Rule.OwnerByName: the orphan rule does.
func TestAnOrphanStaysWhenItsApplicationStartedAfterTheScan(t *testing.T) {
	e, f := machine(t)

	procs := &lateProcesses{list: []env.Proc{
		{PID: 9, Path: "/Applications/Browser.app/Contents/MacOS/main", Name: "Browser"},
	}}
	e.Procs = procs

	d := drive(t, e, f)
	d.keys("o")
	require.Regexp(t, `◻ ▾ com\.gone\.painter\s+CHECK FIRST +2 items`, d.view())

	// The application starts now, from a disk image.
	procs.list = append(procs.list, env.Proc{
		PID: 77, Path: "/Volumes/Painter/Painter.app/Contents/MacOS/Painter", Name: "Painter",
		BundleID: "com.gone.painter",
	})

	d.keys("space", "c")

	confirm := strings.Join(strings.Fields(d.view()), " ")
	assert.Contains(t, confirm, "its application was started since the scan", "the confirmation says why they stay")

	d.keys("y")

	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Application Support", "com.gone.painter")),
		"the data of the application that runs now was moved to the Trash; the confirmation said:\n%s", confirm)
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.gone.painter")))
	assert.False(t, envtest.Exists(t, e.HomePath(".Trash", "com.gone.painter")))

	// The rule says so wherever it is handed out: by the scan, to the
	// interface, and narrowed to a path named on the command line.
	for name, rule := range map[string]core.Rule{
		"listed": orphanRule(nil, false), "declared": orphanRule(nil, true),
	} {
		assert.True(t, rule.OwnerByName, name)
	}
}
