package startup

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// cli runs 'broom startup ...' against the fixture and returns what
// it printed.
func (f *fixture) cli(stdin string, interactive bool, args ...string) (string, error) {
	f.t.Helper()

	var out bytes.Buffer

	cmd := f.mod.CommandLine(module.CommandContext{
		Deps: func() (ui.Deps, error) {
			return ui.Deps{Env: f.env, Config: f.cfg, Engine: f.engine}, nil
		},
		Out:         &out,
		In:          strings.NewReader(stdin),
		Interactive: func() bool { return interactive },
	})
	cmd.Writer, cmd.ErrWriter = &out, &out

	err := cmd.Run(f.t.Context(), append([]string{"startup"}, args...))

	return out.String(), err
}

// commandFixture is a home with one agent of each standing.
func commandFixture(t *testing.T) *fixture {
	t.Helper()

	f := newFixture(t)

	f.healthy("com.example.updater")
	f.load("com.example.updater", launchd.SimService{PID: 4711})

	f.healthy("com.vendor.telemetry")
	f.sim.Disable(f.gui, "com.vendor.telemetry")

	f.agent("org.oldtool.helper", "/Applications/OldTool.app/Contents/MacOS/helper")
	f.load("org.oldtool.helper", launchd.SimService{})

	f.job(f.env.SysPath("Library", "LaunchDaemons", "com.example.helperd.plist"), "com.example.helperd",
		programKey(exampleApp+"com.example.updater"))
	f.job(f.env.SysPath("System", "Library", "LaunchDaemons", "com.apple.y.plist"), "com.apple.y", "")

	f.program("/Applications/Example.app/Contents/MacOS/Example")
	f.writeStore(18, userUUID, storeRecord{
		Type: typeApp, Disposition: on, Identifier: "2.com.example.app", Name: "Example",
		Developer: "Example Inc", Team: "EXAMPLE123", URL: "file:///Applications/Example.app/",
	})

	return f
}

// ran extracts the commands of the lines that start with the word.
func ran(output, word string) []string {
	line := regexp.MustCompile(`(?m)^  ` + word + `\s+(launchctl .*)$`)

	matches := line.FindAllStringSubmatch(output, -1)
	out := make([]string, 0, len(matches))

	for _, m := range matches {
		out = append(out, m[1])
	}

	return out
}

func TestListCommand(t *testing.T) {
	f := commandFixture(t)

	out, err := f.cli("", false)
	require.NoError(t, err)

	assert.Contains(t, out, "Your launch agents (~/Library/LaunchAgents)")
	assert.Regexp(t, `(?m)^  running\s+com\.example\.updater\s+unsigned$`, out)
	assert.Regexp(t, `(?m)^  disabled\s+com\.vendor\.telemetry\s`, out)
	assert.Regexp(t, `(?m)^  broken\s+org\.oldtool\.helper\s`, out)
	assert.Contains(t, out, "the program is gone: /Applications/OldTool.app/Contents/MacOS/helper")
	assert.Contains(t, out, "Login items (System Settings > General > Login Items & Extensions)")
	assert.Regexp(t, `(?m)^  on\s+Example\s+Example Inc \(EXAMPLE123\), recorded by macOS$`, out)
	assert.Contains(t, out, "Launch daemons (/Library/LaunchDaemons)")
	assert.Contains(t, out, "macOS itself: 0 agents and 1 daemon under /System are not listed.")
	assert.Contains(t, out, "5 items: 3 yours, 1 login, 1 daemons. 1 running, 1 not loaded, 1 on, 1 disabled, 1 broken.")
	assert.Contains(t, out, "broom startup disable|enable|remove <label>")

	same, err := f.cli("", false, "list")
	require.NoError(t, err)
	assert.Equal(t, out, same)

	assert.Empty(t, f.sim.Changes(), "listing changes nothing")
	assert.Empty(t, f.log())
}

func TestListCommandJSON(t *testing.T) {
	f := commandFixture(t)

	out, err := f.cli("", false, "--json")
	require.NoError(t, err)

	var got listJSON

	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.Len(t, got.Items, 5)
	assert.Equal(t, 1, got.SystemDaemons)

	byLabel := make(map[string]itemJSON)
	for _, item := range got.Items {
		byLabel[item.Label] = item
	}

	updater := byLabel["com.example.updater"]
	assert.Equal(t, "user-agent", updater.Kind)
	assert.Equal(t, "running", updater.Status)
	assert.True(t, updater.Loaded)
	assert.True(t, updater.Running)
	assert.Equal(t, 4711, updater.PID)
	assert.True(t, updater.Changeable)
	assert.Equal(t, exampleApp+"com.example.updater", updater.Program)

	assert.True(t, byLabel["com.vendor.telemetry"].Disabled)

	broken := byLabel["org.oldtool.helper"]
	assert.True(t, broken.Broken)
	assert.Equal(t, "/Applications/OldTool.app/Contents/MacOS/helper", broken.Gone)

	assert.Equal(t, "login-item", byLabel["Example"].Kind)
	assert.False(t, byLabel["Example"].Changeable)
	assert.Equal(t, "global-daemon", byLabel["com.example.helperd"].Kind)

	sub, err := f.cli("", false, "list", "--json")
	require.NoError(t, err)
	assert.JSONEq(t, out, sub)
}

func TestDryRunShowsExactlyWhatARealRunRuns(t *testing.T) {
	f := commandFixture(t)
	target := f.target("com.example.updater")

	dry, err := f.cli("", false, "disable", "--dry-run", "com.example.updater")
	require.NoError(t, err)

	assert.Equal(t, []string{"launchctl disable " + target, "launchctl bootout " + target}, ran(dry, "would run"))
	assert.Contains(t, dry, "Dry run: 2 steps for 1 launch agent would run. Nothing was changed.")

	assert.Empty(t, f.sim.Changes(), "a dry run runs nothing")
	assert.Empty(t, f.log(), "and writes nothing")
	assert.True(t, f.sim.IsLoaded(target))
	assert.False(t, f.sim.IsDisabled(target))

	out, err := f.cli("", false, "disable", "--yes", "com.example.updater")
	require.NoError(t, err)

	assert.Equal(t, ran(dry, "would run"), ran(out, "ran"), "the real run ran what the dry run listed")
	assert.Equal(t, ran(dry, "would run"), changes(f.sim))
	assert.Contains(t, out, "1 launch agent disabled. Log: ~/Library/Logs/broom/removals.jsonl")

	assert.True(t, f.sim.IsDisabled(target))
	assert.False(t, f.sim.IsLoaded(target))
	assert.Len(t, f.log(), 4)
}

func TestEnableCommand(t *testing.T) {
	f := commandFixture(t)
	target := f.target("com.vendor.telemetry")
	path := f.env.HomePath("Library", "LaunchAgents", "com.vendor.telemetry.plist")

	dry, err := f.cli("", false, "enable", "-n", "com.vendor.telemetry")
	require.NoError(t, err)
	assert.Equal(t, []string{"launchctl enable " + target, "launchctl bootstrap " + f.gui + " " + path},
		ran(dry, "would run"))
	assert.True(t, f.sim.IsDisabled(target))

	out, err := f.cli("", false, "enable", "-y", "com.vendor.telemetry")
	require.NoError(t, err)
	assert.Contains(t, out, "1 launch agent enabled.")
	assert.False(t, f.sim.IsDisabled(target))
	assert.True(t, f.sim.IsLoaded(target))
}

func TestRemoveCommand(t *testing.T) {
	f := commandFixture(t)
	target := f.target("org.oldtool.helper")
	path := f.env.HomePath("Library", "LaunchAgents", "org.oldtool.helper.plist")

	dry, err := f.cli("", false, "remove", "--dry-run", "org.oldtool.helper")
	require.NoError(t, err)
	assert.Equal(t, []string{"launchctl bootout " + target}, ran(dry, "would run"))
	assert.Contains(t, dry, "would trash  ~/Library/LaunchAgents/org.oldtool.helper.plist")
	assert.Contains(t, dry, "Dry run: 2 steps for 1 launch agent would run. Nothing was changed.")
	assert.True(t, envtest.Exists(t, path))
	assert.Empty(t, f.sim.Changes())

	out, err := f.cli("", false, "remove", "--yes", "org.oldtool.helper")
	require.NoError(t, err)
	assert.Equal(t, []string{"launchctl bootout " + target}, ran(out, "ran"))
	assert.Contains(t, out, "trashed      ~/Library/LaunchAgents/org.oldtool.helper.plist")
	assert.Contains(t, out, "1 launch agent moved to the Trash.")

	assert.False(t, envtest.Exists(t, path))
	assert.True(t, envtest.Exists(t, f.env.HomePath(".Trash", "org.oldtool.helper.plist")))
	assert.False(t, f.sim.IsLoaded(target))

	// A healthy agent is not removed, with or without --yes.
	out, err = f.cli("", false, "remove", "--yes", "com.example.updater")
	require.ErrorIs(t, err, ErrNothingDone)
	assert.Contains(t, out, "leave alone  com.example.updater: its program is there; disable it instead")
	assert.True(t, envtest.Exists(t, f.env.HomePath("Library", "LaunchAgents", "com.example.updater.plist")))
}

func TestNothingChangesWithoutYesOrATerminal(t *testing.T) {
	f := commandFixture(t)

	out, err := f.cli("", false, "disable", "com.example.updater")
	require.ErrorIs(t, err, ErrNeedYes)
	assert.Contains(t, out, "would run    launchctl disable", "it still says what it would do")

	// In a terminal it asks, and takes only a yes.
	for _, answer := range []string{"n\n", "\n", "", "maybe\n"} {
		out, err = f.cli(answer, true, "disable", "com.example.updater")
		require.ErrorIs(t, err, ErrDeclined, "%q", answer)
		assert.Contains(t, out, "Disable: run 2 steps for 1 launch agent? [y/N]")
	}

	assert.Empty(t, f.sim.Changes())
	assert.Empty(t, f.log())

	_, err = f.cli("y\n", true, "disable", "com.example.updater")
	require.NoError(t, err)
	assert.Len(t, f.sim.Changes(), 2)
}

func TestSeveralLabelsAndTheOnesLeftAlone(t *testing.T) {
	f := commandFixture(t)
	f.healthy("com.example.sync")

	out, err := f.cli("", false, "disable", "--yes", "com.example.updater", "com.vendor.telemetry", "com.example.sync")
	require.NoError(t, err)

	assert.Contains(t, out, "leave alone  com.vendor.telemetry: already disabled")
	assert.Contains(t, out, "2 launch agents disabled.")
	assert.Equal(t, []string{
		"launchctl disable " + f.target("com.example.updater"),
		"launchctl bootout " + f.target("com.example.updater"),
		"launchctl disable " + f.target("com.example.sync"),
	}, changes(f.sim))
}

func TestWhatTheCommandRefuses(t *testing.T) {
	f := commandFixture(t)

	_, err := f.cli("", false, "disable", "--yes")
	require.ErrorIs(t, err, ErrNoLabel)

	_, err = f.cli("", false, "disable", "--yes", "com.example.nosuch")
	require.ErrorIs(t, err, errNoSuchAgent)

	// One wrong label stops the whole command: nothing is done by halves.
	_, err = f.cli("", false, "disable", "--yes", "com.example.updater", "com.example.nosuch")
	require.ErrorIs(t, err, errNoSuchAgent)

	// System-wide items and login items are not broom's to change.
	for _, label := range []string{"com.example.helperd", "Example"} {
		_, err = f.cli("", false, "disable", "--yes", label)
		require.ErrorIs(t, err, errNotYours, label)
		assert.Contains(t, err.Error(), "System Settings")
	}

	_, err = f.cli("", false, "enable", "--yes", "com.example.updater")
	require.ErrorIs(t, err, ErrNothingDone)

	_, err = f.cli("", false, "bogus")
	require.Error(t, err)

	assert.Empty(t, f.sim.Changes())
	assert.Empty(t, f.log())
}

func TestTwoPropertyListsWithOneLabelAreNotGuessedBetween(t *testing.T) {
	f := commandFixture(t)
	f.job(f.env.HomePath("Library", "LaunchAgents", "copy.plist"), "com.example.updater",
		programKey(exampleApp+"com.example.updater"))

	_, err := f.cli("", false, "disable", "--yes", "com.example.updater")
	require.ErrorIs(t, err, errAmbiguousAgent)
	assert.Empty(t, f.sim.Changes())
}

func TestAFailedCommandMakesTheCommandFail(t *testing.T) {
	f := commandFixture(t)
	f.sim.Fail("bootout", 5)

	out, err := f.cli("", false, "disable", "--yes", "com.example.updater")
	require.ErrorIs(t, err, ErrSomeFailed)

	assert.Equal(t, []string{"launchctl disable " + f.target("com.example.updater")}, ran(out, "ran"))
	assert.Equal(t, []string{"launchctl bootout " + f.target("com.example.updater")}, ran(out, "failed"))
	assert.Contains(t, out, "launchctl exited with status 5")
	assert.Contains(t, out, "0 launch agents disabled.")
}

func TestHelpSaysWhatCanBeChanged(t *testing.T) {
	f := commandFixture(t)

	out, err := f.cli("", false, "--help")
	require.NoError(t, err)

	for _, want := range []string{"list", "disable", "enable", "remove", "~/Library/LaunchAgents", "System Settings"} {
		assert.Contains(t, out, want)
	}

	out, err = f.cli("", false, "disable", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "--dry-run")
	assert.Contains(t, out, "launchctl bootout")

	assert.Empty(t, f.sim.Calls())
	assert.False(t, envtest.Exists(t, safedelete.LogPath(f.env)))
}
