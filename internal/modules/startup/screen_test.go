package startup

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/launchd"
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
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	default:
		r := []rune(name)

		return tea.KeyPressMsg{Code: r[0], Text: name}
	}
}

// settle runs a command and everything batched inside it, and returns
// the messages produced.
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

func find[T any](msgs []tea.Msg) (T, bool) {
	for _, m := range msgs {
		if v, ok := m.(T); ok {
			return v, true
		}
	}

	var zero T

	return zero, false
}

// screenFixture is the screen over a home like the one of the sandbox.
type screenFixture struct {
	*fixture

	scr *screen
}

func newScreenFixture(t *testing.T) *screenFixture {
	t.Helper()

	f := newFixture(t)

	f.program(exampleApp + "updater")
	f.agent("com.example.updater", exampleApp+"updater", "<key>RunAtLoad</key><true/>")
	f.load("com.example.updater", launchd.SimService{PID: 4711})
	f.sim.Sign(f.real(exampleApp+"updater"), launchd.Signature{
		Identifier: "com.example.updater", TeamID: "EXAMPLE123",
		Authority: "Developer ID Application: Example Inc (EXAMPLE123)",
	})

	f.healthy("com.example.sync")
	f.load("com.example.sync", launchd.SimService{})

	f.healthy("com.vendor.telemetry")
	f.sim.Disable(f.gui, "com.vendor.telemetry")

	f.agent("org.oldtool.helper", "/Applications/OldTool.app/Contents/MacOS/helper")
	f.load("org.oldtool.helper", launchd.SimService{LastExit: "78"})

	f.job(f.env.SysPath("Library", "LaunchAgents", "com.example.menu.plist"), "com.example.menu",
		programKey(exampleApp+"updater"))
	f.job(f.env.SysPath("Library", "LaunchDaemons", "com.example.helperd.plist"), "com.example.helperd",
		programKey(exampleApp+"updater"))
	f.job(f.env.SysPath("System", "Library", "LaunchAgents", "com.apple.x.plist"), "com.apple.x", "")
	f.job(f.env.SysPath("System", "Library", "LaunchDaemons", "com.apple.y.plist"), "com.apple.y", "")

	f.program("/Applications/Example.app/Contents/MacOS/Example")
	f.writeStore(18, userUUID, storeRecord{
		Type: typeApp, Disposition: on, Identifier: "2.com.example.app", Name: "Example",
		Developer: "Example Inc", Team: "EXAMPLE123", URL: "file:///Applications/Example.app/",
	})

	return (&screenFixture{fixture: f}).reopen()
}

// reopen builds the screen anew, as opening the module does.
func (x *screenFixture) reopen() *screenFixture {
	x.scr = newScreen(x.mod, ui.Deps{Env: x.env, Config: x.cfg, Engine: x.engine, Dark: true})

	return x
}

// scanned opens the screen and lets the scan finish.
func (x *screenFixture) scanned() *screenFixture {
	x.t.Helper()
	x.finishScan(x.scr.Init())

	return x
}

func (x *screenFixture) finishScan(cmd tea.Cmd) {
	x.t.Helper()

	done, ok := find[scanDoneMsg](settle(cmd))
	require.True(x.t, ok)

	x.scr.Update(done)
	require.Equal(x.t, stateReview, x.scr.state)
}

func (x *screenFixture) keys(names ...string) tea.Cmd {
	var cmd tea.Cmd

	for _, name := range names {
		_, cmd = x.scr.Update(press(name))
	}

	return cmd
}

// seek moves the cursor onto the row with the label.
func (x *screenFixture) seek(label string) {
	x.t.Helper()

	x.keys("g")

	for range x.scr.tree.Len() {
		if n := x.scr.tree.Current(); n != nil && n.Label == label {
			return
		}

		x.keys("down")
	}

	x.t.Fatalf("no row %q", label)
}

func (x *screenFixture) view() string {
	return ansi.Strip(x.scr.View(80, 20))
}

// confirm answers yes and lets the work finish.
func (x *screenFixture) confirm() {
	x.t.Helper()

	cmd := x.keys("y")
	require.Equal(x.t, stateWorking, x.scr.state)
	assert.True(x.t, x.scr.Busy())

	done, ok := find[workDoneMsg](settle(cmd))
	require.True(x.t, ok)

	x.scr.Update(done)
	require.Equal(x.t, stateSummary, x.scr.state)
}

func TestScreenReadsWhenOpened(t *testing.T) {
	x := newScreenFixture(t)

	cmd := x.scr.Init()
	assert.Equal(t, stateScanning, x.scr.state)
	assert.Equal(t, "scanning", x.scr.Status())
	assert.Contains(t, x.view(), "READING STARTUP ITEMS")
	assert.Contains(t, x.view(), "nothing is changed")
	assert.Equal(t, "Startup items", x.scr.Title())

	x.finishScan(cmd)
	assert.Contains(t, x.scr.Status(), "7 items")
	assert.Empty(t, x.sim.Changes())
}

func TestScreenListsEverythingByKind(t *testing.T) {
	x := newScreenFixture(t).scanned()
	x.keys("G") // the last row, so that the whole list scrolled past

	rows := make([]string, 0, x.scr.tree.Len())

	x.keys("g")

	for range x.scr.tree.Len() {
		n := x.scr.tree.Current()
		rows = append(rows, strings.TrimSpace(n.Label+"  "+n.Badge))

		x.keys("down")
	}

	assert.Equal(t, []string{
		"Your launch agents",
		"com.example.sync  loaded",
		"com.example.updater  running",
		"com.vendor.telemetry  disabled",
		"org.oldtool.helper  broken",
		"Login items",
		"Example  on",
		"Launch agents for all users",
		"Launch daemons",
		"macOS itself  1 agent and 1 daemon under /System, not listed",
	}, rows, "system-wide groups start closed; Apple's own jobs are one line")

	x.keys("g")

	view := x.view()
	assert.Contains(t, view, "◻ ▾ Your launch agents")
	assert.Contains(t, view, " · ▾ Login items", "a group that cannot be changed has no box")
	assert.Contains(t, view, "4 yours · 1 login · 1 agent for all · 1 daemon")
	assert.NotContains(t, view, " B ", "nothing here is measured in bytes")
}

func TestOnlyTheUsersOwnAgentsCanBeSelected(t *testing.T) {
	x := newScreenFixture(t).scanned()

	for _, label := range []string{"Example", "Login items", "macOS itself"} {
		x.seek(label)
		x.keys("space")
	}

	x.seek("Launch daemons")
	x.keys("enter", "down", "space")
	require.Equal(t, "com.example.helperd", x.scr.tree.Current().Label)

	assert.Empty(t, x.scr.tree.Checked())

	x.keys("a")
	assert.Len(t, x.scr.tree.Checked(), 4, "select all takes the user's agents and nothing else")

	for _, n := range x.scr.tree.Checked() {
		item, ok := n.Data.(*Item)
		require.True(t, ok)
		assert.Equal(t, KindUserAgent, item.Kind)
	}

	x.keys("n")
	assert.Empty(t, x.scr.tree.Checked())
}

func TestDetailsPaneSaysWhoRunsWhatAndWhen(t *testing.T) {
	x := newScreenFixture(t).scanned()

	x.seek("com.example.updater")

	view := x.view()
	assert.Contains(t, view, "com.example.updater · launch agent of yours · running (pid 4711)")
	assert.Contains(t, view, "Runs    /Applications/Example.app/Contents/MacOS/updater")
	assert.Contains(t, view, "By      Example Inc (EXAMPLE123), not verified · part of Example")
	assert.Contains(t, view, "When    at login")
	assert.Contains(t, view, "File    ~/Library/LaunchAgents/com.example.updater.plist")
	assert.Contains(t, view, "d disables it")

	x.seek("org.oldtool.helper")

	view = x.view()
	assert.Contains(t, view, "· broken")
	assert.Contains(t, view, "! The program is gone: /Applications/OldTool.app/Contents/MacOS/helper")
	assert.Contains(t, view, "! launchd still has it loaded, and nothing to run.")

	x.seek("com.vendor.telemetry")
	assert.Contains(t, x.view(), "! Disabled: launchd will not load it (launchctl disable).")
	assert.Contains(t, x.view(), "e enables it again.")

	x.seek("Example")

	view = x.view()
	assert.Contains(t, view, "Example · login item · on")
	assert.Contains(t, view, "File    /Applications/Example.app", "shown as on the Mac the fixture stands for")
	assert.Contains(t, view, "broom does not change this one.")
	assert.Contains(t, view, "(o opens it).", "what can be done is never cut short")

	x.seek("Launch daemons")
	assert.Contains(t, x.view(), "Daemons in /Library/LaunchDaemons, started with the Mac")

	x.seek("macOS itself")
	assert.Contains(t, x.view(), "Part of macOS")
}

func TestFullDetailsShowThePropertyList(t *testing.T) {
	x := newScreenFixture(t).scanned()

	x.seek("com.example.updater")
	x.keys("enter")
	require.Equal(t, stateDetails, x.scr.state)

	view := x.view()
	assert.Contains(t, flat(view), "Signed Developer ID Application: Example Inc (EXAMPLE123), as the signature "+
		"says (not verified) · identifier com.example.updater")
	assert.Contains(t, view, "PROPERTY LIST")
	assert.Contains(t, view, "Label: com.example.updater")
	assert.Contains(t, view, "Program: /Applications/Example.app/Contents/MacOS/updater")
	assert.Contains(t, view, "RunAtLoad: true")

	// Too tall for the screen: it scrolls.
	short := ansi.Strip(x.scr.View(80, 8))
	assert.Contains(t, short, "Lines 1 to 5 of")

	x.keys("down", "down")
	assert.Contains(t, ansi.Strip(x.scr.View(80, 8)), "Lines 3 to 7 of")

	x.keys("pgdown", "pgdown", "pgdown", "pgdown")
	assert.Contains(t, ansi.Strip(x.scr.View(80, 8)), "Label: com.example.updater", "the end is reachable")

	x.keys("esc")
	assert.Equal(t, stateReview, x.scr.state)

	// A group has no details view: enter opens and closes it.
	x.seek("Launch daemons")
	x.keys("enter")
	assert.Equal(t, stateReview, x.scr.state)
	assert.True(t, x.scr.tree.Current().Expanded)
}

func TestDisableShowsTheExactCommandsAndRunsThem(t *testing.T) {
	x := newScreenFixture(t).scanned()
	target := x.target("com.example.updater")

	x.seek("com.example.updater")
	x.keys("d")
	require.Equal(t, stateConfirm, x.scr.state)
	assert.Equal(t, "confirm", x.scr.Status())

	view := x.view()
	assert.Contains(t, view, "DISABLE 1 LAUNCH AGENT")
	assert.Contains(t, view, "Nothing is deleted; e enables it again.")
	assert.Contains(t, view, "launchctl disable "+target)
	assert.Contains(t, view, "launchctl bootout "+target)
	assert.Contains(t, view, "Every command is written to the log before it runs.")
	assert.Empty(t, x.sim.Changes(), "nothing ran before the answer")

	x.confirm()
	assert.False(t, x.scr.Busy())

	assert.Equal(t, []string{"launchctl disable " + target, "launchctl bootout " + target}, changes(x.sim),
		"exactly the commands that were shown")

	view = x.view()
	assert.Contains(t, view, "DONE · 1 launch agent disabled")
	assert.Contains(t, view, "ok  com.example.updater  disabled and unloaded")
	assert.Contains(t, view, "ran: launchctl disable "+target)
	assert.Contains(t, view, "ran: launchctl bootout "+target)
	assert.Contains(t, view, "Log: ~/Library/Logs/broom/removals.jsonl")

	// Back to the list: read again, the agent is there, disabled.
	x.finishScan(x.keys("enter"))
	x.seek("com.example.updater")
	assert.Equal(t, wordDisabled, x.scr.tree.Current().Badge)

	// And can be enabled again.
	x.keys("e")
	require.Equal(t, stateConfirm, x.scr.state)

	view = x.view()
	assert.Contains(t, view, "ENABLE 1 LAUNCH AGENT")
	assert.Contains(t, view, "launchctl enable "+target)
	assert.Contains(t, view, "launchctl bootstrap "+x.gui)

	// A command too long for one line continues on the next: what is
	// confirmed is on screen to its last character.
	assert.NotContains(t, view, "…")

	whole := strings.Join(strings.Fields(view), "")
	path := x.env.HomePath("Library", "LaunchAgents", "com.example.updater.plist")
	assert.Contains(t, whole, "launchctlbootstrap"+x.gui+path)

	x.confirm()
	assert.Contains(t, x.view(), "DONE · 1 launch agent enabled")

	x.finishScan(x.keys("enter"))
	x.seek("com.example.updater")
	assert.Equal(t, wordLoaded, x.scr.tree.Current().Badge)
}

func TestSayingNoRunsNothing(t *testing.T) {
	for _, answer := range []string{"n", "esc"} {
		x := newScreenFixture(t).scanned()

		x.seek("com.example.updater")
		x.keys("d", answer)

		assert.Equal(t, stateReview, x.scr.state)
		assert.Empty(t, x.sim.Changes())
		assert.Empty(t, x.log())
	}
}

func TestAnyOtherKeyOnTheConfirmationRunsNothing(t *testing.T) {
	x := newScreenFixture(t).scanned()

	x.seek("com.example.updater")
	x.keys("d")

	for _, name := range []string{"enter", "space", "d", "x", "Y", "down", "pgdown"} {
		assert.Nil(t, x.keys(name), name)
		assert.Equal(t, stateConfirm, x.scr.state, name)
	}

	assert.Empty(t, x.sim.Changes())
}

func TestRemoveOfABrokenAgentOnScreen(t *testing.T) {
	x := newScreenFixture(t).scanned()

	path := x.env.HomePath("Library", "LaunchAgents", "org.oldtool.helper.plist")
	target := x.target("org.oldtool.helper")

	x.seek("org.oldtool.helper")
	x.keys("x")
	require.Equal(t, stateConfirm, x.scr.state)

	view := x.view()
	assert.Contains(t, view, "MOVE 1 PROPERTY LIST TO THE TRASH")
	assert.Contains(t, view, "A broken agent is unloaded first")
	assert.Contains(t, view, "launchctl bootout "+target)
	assert.Contains(t, view, "move to the Trash: ~/Library/LaunchAgents/org.oldtool.helper.plist")
	assert.True(t, envtest.Exists(t, path))

	x.confirm()

	view = x.view()
	assert.Contains(t, view, "DONE · 1 launch agent moved to the Trash")
	assert.Contains(t, view, "in the Trash: ~/.Trash/org.oldtool.helper.plist")
	assert.False(t, envtest.Exists(t, path))
	assert.True(t, envtest.Exists(t, x.env.HomePath(".Trash", "org.oldtool.helper.plist")))

	x.finishScan(x.keys("enter"))
	assert.Equal(t, 3, x.scr.inv.Count(KindUserAgent))
}

func TestAnActionThatDoesNotApplySaysWhy(t *testing.T) {
	x := newScreenFixture(t).scanned()

	// A healthy agent is not removed.
	x.seek("com.example.updater")
	x.keys("x")
	require.Equal(t, stateConfirm, x.scr.state)

	view := x.view()
	assert.Contains(t, view, "NOTHING TO REMOVE")
	assert.Contains(t, view, "! Left alone: com.example.updater: its program is there; disable it instead")
	assert.Contains(t, view, "Nothing to run. Press n to go back.")

	assert.Nil(t, x.keys("y"), "there is nothing to say yes to")
	assert.Equal(t, stateConfirm, x.scr.state)
	assert.NotContains(t, view, "written to the log", "nothing will run, so nothing is promised about it")

	for _, b := range x.scr.Keys()[0] {
		assert.NotEqual(t, "y", b.Help().Key, "and the footer does not offer a yes")
	}

	x.keys("n")

	// What is not the user's is not changed, and the screen says where to go.
	x.seek("Example")
	x.keys("d")
	assert.Contains(t, x.view(), "! Left alone: Example: broom changes only your own launch agents")
	assert.Contains(t, x.view(), "System Settings", "with where to change it, on the next line if need be")
	x.keys("n")

	// Nothing chosen at all.
	x.seek("Your launch agents")
	x.keys("d")
	assert.Equal(t, stateReview, x.scr.state)
	assert.Contains(t, x.view(), "Point at an item, or select some with space")

	x.keys("down")
	assert.NotContains(t, x.view(), "Point at an item", "the remark goes with the next key")

	assert.Empty(t, x.sim.Changes())
}

func TestSelectedAgentsAreChangedTogether(t *testing.T) {
	x := newScreenFixture(t).scanned()

	for _, label := range []string{"com.example.sync", "com.example.updater", "com.vendor.telemetry"} {
		x.seek(label)
		x.keys("space")
	}

	assert.Contains(t, x.view(), "3 selected")

	// The cursor is elsewhere: what is selected counts, not where it is.
	x.seek("Example")
	x.keys("d")

	view := x.view()
	assert.Contains(t, view, "DISABLE 2 LAUNCH AGENTS")
	assert.Contains(t, view, "launchctl disable "+x.target("com.example.sync"))
	assert.Contains(t, view, "launchctl disable "+x.target("com.example.updater"))
	assert.Contains(t, view, "! Left alone: com.vendor.telemetry: already disabled")
	assert.NotContains(t, view, "launchctl disable "+x.target("com.vendor.telemetry"))

	x.confirm()

	assert.Contains(t, x.view(), "DONE · 2 launch agents disabled")
	assert.Len(t, x.sim.Changes(), 4)
	assert.True(t, x.sim.IsDisabled(x.target("com.example.sync")))
	assert.True(t, x.sim.IsDisabled(x.target("com.example.updater")))
}

func TestAFailureIsShownWithTheCommandThatFailed(t *testing.T) {
	x := newScreenFixture(t).scanned()
	x.sim.Fail("bootout", 5)

	target := x.target("com.example.updater")

	x.seek("com.example.updater")
	x.keys("d")
	x.confirm()

	view := x.view()
	assert.Contains(t, view, "FINISHED WITH PROBLEMS · 0 launch agents disabled, 1 failed")
	assert.Contains(t, view, "failed  com.example.updater")
	assert.Contains(t, view, "ran: launchctl disable "+target)
	assert.Contains(t, view, "failed: launchctl bootout "+target)
}

func TestNothingChangesWhenTheLogCannotBeOpened(t *testing.T) {
	x := newScreenFixture(t).scanned()

	envtest.Write(t, x.env.LogDir(), 1) // a file where the log directory should be

	x.seek("com.example.updater")
	x.keys("d")
	x.confirm()

	assert.Contains(t, x.view(), "NOTHING WAS CHANGED")
	assert.Empty(t, x.sim.Changes())
}

func TestStoppingARunLeavesTheRestAlone(t *testing.T) {
	x := newScreenFixture(t).scanned()

	x.seek("com.example.updater")
	x.keys("d")

	cmd := x.keys("y")
	require.True(t, x.scr.Busy())

	x.keys("esc") // stop before anything started

	done, ok := find[workDoneMsg](settle(cmd))
	require.True(t, ok)
	x.scr.Update(done)

	assert.Contains(t, x.view(), "FINISHED WITH PROBLEMS")
	assert.Empty(t, x.sim.Changes())
}

func TestFilterNarrowsTheList(t *testing.T) {
	x := newScreenFixture(t).scanned()

	x.keys("/")
	assert.True(t, x.scr.Capturing())
	x.keys("o", "l", "d", "t", "o", "o", "l")

	view := x.view()
	assert.Contains(t, view, "org.oldtool.helper")
	assert.NotContains(t, view, "com.example.updater")

	x.keys("enter")
	assert.False(t, x.scr.Capturing())
	assert.Contains(t, x.view(), "filter: oldtool")

	// The standing is searchable too.
	x.keys("esc", "/", "b", "r", "o", "k", "e", "n", "enter")
	assert.Contains(t, x.view(), "org.oldtool.helper")
	assert.NotContains(t, x.view(), "com.example.sync")

	x.keys("esc")
	assert.Contains(t, x.view(), "com.example.updater")
	assert.Equal(t, stateReview, x.scr.state, "the first esc clears the filter, it does not leave")

	_, cmd := x.scr.Update(press("esc"))
	require.NotNil(t, cmd)
	assert.IsType(t, ui.BackMsg{}, cmd())
}

func TestOpeningSystemSettings(t *testing.T) {
	x := newScreenFixture(t).scanned()

	// A sandbox has no System Settings to open: it says what would run.
	assert.Nil(t, x.keys("o"))
	assert.Contains(t, x.view(), "Sandbox: System Settings is not opened from here.")

	for _, call := range x.sim.Calls() {
		assert.NotEqual(t, "open", call[0])
	}

	// On a real Mac the command runs, through the runner.
	x.env.Sandboxed = false
	x.reopen().scanned()

	cmd := x.keys("o")
	require.NotNil(t, cmd)

	x.scr.Update(cmd())
	assert.Contains(t, x.view(), "System Settings is open at Login Items & Extensions.")

	calls := x.sim.Calls()
	assert.Equal(t, launchd.OpenLoginItemsCommand(), calls[len(calls)-1])
}

func TestAnEmptyHome(t *testing.T) {
	f := newFixture(t)
	f.writeStore(18, userUUID, storeRecord{Type: typeDeveloper, Disposition: registered, Identifier: "x", Name: "x"})

	x := (&screenFixture{fixture: f}).reopen().scanned()

	assert.Contains(t, x.view(), "NOTHING HERE STARTS BY ITSELF")

	x.keys("d", "x", "enter")
	assert.Equal(t, stateReview, x.scr.state, "nothing to act on")

	x.finishScan(x.keys("r"))
}

func TestWhatCouldNotBeReadIsOnTheList(t *testing.T) {
	f := newFixture(t)
	f.healthy("com.example.agent")

	// No background items store in this home.
	x := (&screenFixture{fixture: f}).reopen().scanned()

	x.seek("Not read")
	x.keys("down")

	view := x.view()
	assert.Contains(t, view, "Login items could not be read (the background items store was not found).")
	assert.Contains(t, view, "them in System Settings > General > Login Items & Extensions.")
}

func TestLeavingWhileReadingStopsTheScan(t *testing.T) {
	x := newScreenFixture(t)
	x.scr.Init()

	_, cmd := x.scr.Update(press("esc"))
	require.NotNil(t, cmd)
	assert.IsType(t, ui.BackMsg{}, cmd())

	// The scan that was underway reports to nobody.
	x.scr.Update(scanDoneMsg{run: x.scr.run - 1})
	assert.Equal(t, stateScanning, x.scr.state)
}

func TestTheScreenFillsExactlyTheSpaceItIsGiven(t *testing.T) {
	sizes := [][2]int{{80, 20}, {50, 8}, {118, 30}, {200, 50}, {64, 3}, {80, 1}}

	check := func(t *testing.T, x *screenFixture, state string) {
		t.Helper()

		for _, size := range sizes {
			width, height := size[0], size[1]
			lines := strings.Split(x.scr.View(width, height), "\n")

			require.Len(t, lines, height, "%s at %dx%d", state, width, height)

			for i, line := range lines {
				require.Equal(t, width, ui.StringWidth(line), "%s at %dx%d, line %d: %q", state, width, height, i, line)
			}
		}
	}

	x := newScreenFixture(t)
	x.scr.Init()
	check(t, x, "scanning")

	x.scanned()
	check(t, x, "review")

	x.seek("com.example.updater")
	check(t, x, "review on an item")

	x.keys("enter")
	check(t, x, "details")
	x.keys("esc")

	x.keys("a", "d")
	check(t, x, "confirmation")

	cmd := x.keys("y")
	check(t, x, "working")

	done, ok := find[workDoneMsg](settle(cmd))
	require.True(t, ok)
	x.scr.Update(done)
	check(t, x, "summary")
}

func TestWideLayoutPutsTheDetailsBesideTheList(t *testing.T) {
	x := newScreenFixture(t).scanned()
	x.seek("com.example.updater")

	lines := strings.Split(ansi.Strip(x.scr.View(140, 30)), "\n")

	var row string

	for _, line := range lines {
		if strings.Contains(line, "com.example.sync") {
			row = line
		}
	}

	assert.Regexp(t, `^  ◻     com\.example\.sync\s+LOADED    \S`, row,
		"the list and the details share the rows, each inside its margins of two cells")
	assert.NotContains(t, strings.Join(lines, "\n"), "│", "no line is drawn between them")

	wide := strings.Join(lines, "\n")
	assert.Contains(t, wide, "Runs    /Applications/Example.app/Contents/MacOS/updater")
	assert.Contains(t, wide, "PROPERTY LIST", "a tall pane has room for all of it")
	assert.Contains(t, wide, "RunAtLoad: true")
}

func TestKeysOfEveryState(t *testing.T) {
	x := newScreenFixture(t)
	x.scr.Init()

	footer := func() string {
		groups := x.scr.Keys()
		require.NotEmpty(t, groups)

		parts := make([]string, 0, len(groups[0])+1)
		for _, b := range groups[0] {
			parts = append(parts, b.Help().Key+" "+b.Help().Desc)
		}

		// The shell adds the help key to the first group.
		return " " + strings.Join(append(parts, "? help"), "  ·  ")
	}

	fits := func(state string) {
		t.Helper()
		assert.LessOrEqual(t, ui.StringWidth(footer()), 80, "%s: %q", state, footer())
	}

	fits("scanning")

	x.scanned()
	fits("review")
	assert.Contains(t, footer(), "d disable")
	assert.Contains(t, footer(), "e enable")
	assert.Contains(t, footer(), "x remove broken/empty")
	assert.Len(t, x.scr.Keys(), 3)

	x.keys("/")
	fits("filter")
	x.keys("esc")

	x.seek("com.example.updater")
	x.keys("enter")
	fits("details")
	x.keys("esc", "d")
	fits("confirmation")
	assert.Contains(t, footer(), "y yes, run")

	cmd := x.keys("y")

	fits("working")

	done, _ := find[workDoneMsg](settle(cmd))
	x.scr.Update(done)
	fits("summary")
}

func TestThemeFollowsTheTerminalBackground(t *testing.T) {
	x := newScreenFixture(t).scanned()

	x.scr.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	assert.False(t, x.scr.theme.Dark)

	x.scr.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#000000")})
	assert.True(t, x.scr.theme.Dark)
}

func TestProgressIsDrawnWhileReadingAndWorking(t *testing.T) {
	x := newScreenFixture(t)
	x.scr.Init()

	x.scr.progress.set(3, 7, "com.example.updater")

	view := x.view()
	assert.Contains(t, view, "3 of 7 looked at")
	assert.Contains(t, view, "com.example.updater")

	// The ticks of this run keep the screen moving; those of a run
	// that is over do not.
	_, cmd := x.scr.Update(tickMsg{run: x.scr.run})
	assert.NotNil(t, cmd)

	_, cmd = x.scr.Update(tickMsg{run: x.scr.run - 1})
	assert.Nil(t, cmd)

	_, cmd = x.scr.Update(x.scr.spin.Tick())
	assert.NotNil(t, cmd)

	x.finishScan(x.scr.Init())

	_, cmd = x.scr.Update(tickMsg{run: x.scr.run})
	assert.Nil(t, cmd, "nothing moves on the list")

	_, cmd = x.scr.Update(x.scr.spin.Tick())
	assert.Nil(t, cmd)

	x.seek("com.example.updater")
	x.keys("d", "y")
	x.scr.progress.set(1, 2, "com.example.updater")

	assert.Contains(t, x.view(), "1 of 2 agents")
	assert.Equal(t, "working", x.scr.Status())
}
