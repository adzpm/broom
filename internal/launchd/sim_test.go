package launchd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

const agentPlist = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
	<key>Label</key><string>com.example.agent</string>
	<key>Program</key><string>/usr/local/bin/agent</string>
</dict></plist>`

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func run(t *testing.T, sim *Sim, argv ...string) Output {
	t.Helper()

	out, err := sim.Run(t.Context(), argv)
	require.NoError(t, err)

	return out
}

func TestSimBehavesLikeLaunchd(t *testing.T) {
	plist := filepath.Join(t.TempDir(), "com.example.agent.plist")
	writeFile(t, plist, agentPlist)

	sim := NewSim(501)
	target := "gui/501/com.example.agent"

	// Not loaded: print says so with the exit status of launchctl.
	out := run(t, sim, "launchctl", "print", target)
	assert.Equal(t, 113, out.Exit)
	assert.Contains(t, out.Stderr, `Could not find service "com.example.agent" in domain for gui/501`)

	// Nothing to boot out.
	out = run(t, sim, "launchctl", "bootout", target)
	assert.Equal(t, 3, out.Exit)
	assert.Contains(t, out.Stderr, "Boot-out failed: 3: No such process")

	assert.Zero(t, run(t, sim, "launchctl", "bootstrap", "gui/501", plist).Exit)
	assert.True(t, sim.IsLoaded(target))
	assert.Zero(t, run(t, sim, "launchctl", "print", target).Exit)

	// Loaded already.
	assert.Equal(t, 5, run(t, sim, "launchctl", "bootstrap", "gui/501", plist).Exit)

	assert.Zero(t, run(t, sim, "launchctl", "disable", target).Exit)
	assert.True(t, sim.IsLoaded(target), "disabling does not unload")
	assert.Zero(t, run(t, sim, "launchctl", "bootout", target).Exit)

	// A disabled service cannot be loaded until it is enabled again.
	out = run(t, sim, "launchctl", "bootstrap", "gui/501", plist)
	assert.Equal(t, 5, out.Exit)
	assert.Contains(t, out.Stderr, "Bootstrap failed: 5: Input/output error")

	assert.Zero(t, run(t, sim, "launchctl", "enable", target).Exit)
	assert.Zero(t, run(t, sim, "launchctl", "bootstrap", "gui/501", plist).Exit)
	assert.True(t, sim.IsLoaded(target))
	assert.False(t, sim.IsDisabled(target))

	// What it does not know, it refuses like the real one.
	assert.Equal(t, 64, run(t, sim, "launchctl", "kickstart", target).Exit)
	assert.Equal(t, 64, run(t, sim, "launchctl").Exit)
	assert.Equal(t, 5, run(t, sim, "launchctl", "bootstrap", "gui/501", "/nonexistent.plist").Exit)

	_, err := sim.Run(t.Context(), []string{"rm", "-rf", "/"})
	require.ErrorIs(t, err, ErrNotAllowed)
}

func TestSimSignatures(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "tool")
	writeFile(t, tool, "x")

	sim := NewSim(501)
	client := New(sim, 501)

	assert.Equal(t, SignUnsigned, client.Signature(t.Context(), tool).Status)
	assert.Equal(t, SignMissing, client.Signature(t.Context(), filepath.Join(dir, "gone")).Status)

	sim.Sign(tool, Signature{
		Identifier: "com.example.tool", TeamID: "EXAMPLE123",
		Authority: "Developer ID Application: Example Inc (EXAMPLE123)",
	})

	sig := client.Signature(t.Context(), tool)
	assert.Equal(t, SignSigned, sig.Status)
	assert.Equal(t, "Example Inc", sig.Developer())
	assert.Equal(t, "EXAMPLE123", sig.TeamID)
	assert.Equal(t, "com.example.tool", sig.Identifier)

	sim.Sign(tool, Signature{Identifier: "tool", Adhoc: true})
	assert.True(t, client.Signature(t.Context(), tool).Adhoc)
}

func TestSandboxesAndTestsNeverGetTheRealLaunchd(t *testing.T) {
	e := envtest.New(t)
	assert.IsType(t, &Sim{}, For(e))

	// A root that is not "/" is not the real machine, flagged or not.
	e.Sandboxed = false
	assert.IsType(t, &Sim{}, For(e))

	sandbox, err := env.Sandbox(t.TempDir())
	require.NoError(t, err)
	assert.IsType(t, &Sim{}, For(sandbox))

	assert.IsType(t, System{}, For(env.Env{Root: "/", Home: "/Users/someone"}))
}

func TestSandboxStateComesFromItsFileAndItsLog(t *testing.T) {
	e := envtest.New(t)
	gui := New(nil, e.UID).GUIDomain()
	plist := e.HomePath("Library", "LaunchAgents", "com.example.agent.plist")

	writeFile(t, plist, agentPlist)
	writeFile(t, filepath.Join(e.Root, SimFile), `{
		"user_uuid": "5A5A5A5A-0000-4000-8000-000000000501",
		"gui": {"com.example.agent": {"pid": 7, "path": "/Users/test/Library/LaunchAgents/com.example.agent.plist"},
			"com.example.other": {}},
		"user": {"com.example.background": {"path": "/Users/test/Library/LaunchAgents/b.plist"}},
		"system": {"com.example.daemon": {"pid": 8}},
		"disabled": ["com.example.off"],
		"signatures": {"/Applications/Example.app/Contents/MacOS/x": {"team_id": "EXAMPLE123",
			"authority": "Developer ID Application: Example Inc (EXAMPLE123)"},
			"/Users/test/bin/forged": {"authority": "Software Signing", "chain": ["Software Signing"]}}
	}`)

	sim := SandboxSim(e)
	assert.True(t, sim.IsLoaded(gui+"/com.example.agent"))
	assert.True(t, sim.IsLoaded("system/com.example.daemon"))
	assert.True(t, sim.IsDisabled(gui+"/com.example.off"))

	// Where a service was loaded from is reported as where the file
	// really is, the way launchd reports it.
	assert.Equal(t, plist, New(sim, e.UID).State(t.Context(), gui+"/com.example.agent").Path)
	assert.Empty(t, New(sim, e.UID).State(t.Context(), gui+"/com.example.other").Path)
	assert.True(t, New(sim, e.UID).State(t.Context(), New(sim, e.UID).UserDomain()+"/com.example.background").Loaded)

	// A signature whose chain is given is reported with that chain.
	forged := New(sim, e.UID).Signature(t.Context(), filepath.Join(e.Root, "Users/test/bin/forged"))
	assert.Equal(t, []string{"Software Signing"}, forged.Chain)
	assert.False(t, forged.Apple())

	// Paths in the file are those of the machine the sandbox stands for.
	sig := New(sim, e.UID).Signature(t.Context(), filepath.Join(e.Root, "Applications/Example.app/Contents/MacOS/x"))
	assert.Equal(t, "EXAMPLE123", sig.TeamID)

	// What broom does is in the log; the next run reads it back.
	log, err := safedelete.OpenStateLog(e)
	require.NoError(t, err)

	client := New(sim, e.UID)

	steps, err := client.DisableSteps("com.example.agent", plist, true)
	require.NoError(t, err)

	for _, r := range client.Apply(t.Context(), "startup", steps, log) {
		require.NoError(t, r.Err)
	}

	// A command that failed changed nothing, and replays as nothing.
	sim.Fail("bootout", 5)

	failing, err := client.UnloadSteps("com.example.other", plist)
	require.NoError(t, err)
	require.Error(t, client.Apply(t.Context(), "startup", failing, log)[0].Err)
	require.NoError(t, log.Close())

	again := SandboxSim(e)
	assert.True(t, again.IsDisabled(gui+"/com.example.agent"))
	assert.False(t, again.IsLoaded(gui+"/com.example.agent"))
	assert.True(t, again.IsLoaded(gui+"/com.example.other"))
	assert.Empty(t, again.Calls(), "replaying runs nothing")

	// Enabling it again is replayed as well.
	log, err = safedelete.OpenStateLog(e)
	require.NoError(t, err)

	steps, err = New(again, e.UID).EnableSteps("com.example.agent", plist, false)
	require.NoError(t, err)

	for _, r := range New(again, e.UID).Apply(t.Context(), "startup", steps, log) {
		require.NoError(t, r.Err)
	}

	require.NoError(t, log.Close())

	third := SandboxSim(e)
	assert.False(t, third.IsDisabled(gui+"/com.example.agent"))
	assert.True(t, third.IsLoaded(gui+"/com.example.agent"))
}

func TestSandboxWithoutAFileHasNothingLoaded(t *testing.T) {
	e := envtest.New(t)

	sim := SandboxSim(e)
	assert.False(t, sim.IsLoaded(New(nil, e.UID).GUIDomain()+"/com.example.agent"))

	// A broken file is no reason to fail: nothing is loaded.
	writeFile(t, filepath.Join(e.Root, SimFile), "{not json")
	assert.NotNil(t, SandboxSim(e))
}

// From the integration review of main: in a sandbox the uninstaller
// read what launchd "has loaded" from a file of its own and the
// startup items from launchd.json, and the two could disagree about
// one agent. The simulation answers 'launchctl list' now, in the
// words of the tool, and both ask it.
func TestSimListsWhatIsLoadedInTheSessionOfTheUser(t *testing.T) {
	sim := NewSim(501)

	sim.Load("gui/501", "com.example.updater", SimService{PID: 4711})
	sim.Load("gui/501", "com.example.sync", SimService{LastExit: "78"})
	sim.Load("gui/501", "com.example.idle", SimService{})
	sim.Load("system", "com.example.daemon", SimService{PID: 1})
	sim.Load("user/501", "com.example.background", SimService{PID: 9})

	assert.Equal(t, "PID\tStatus\tLabel\n"+
		"-\t0\tcom.example.idle\n"+
		"-\t78\tcom.example.sync\n"+
		"4711\t0\tcom.example.updater\n", sim.List(), "the session of the user, and nothing of the others")

	out, err := sim.Run(t.Context(), []string{toolLaunchctl, VerbList})
	require.NoError(t, err)
	assert.Equal(t, sim.List(), out.Stdout)
	assert.Zero(t, out.Exit)
	assert.Empty(t, sim.Changes(), "listing changes nothing")

	// What was unloaded is no longer listed.
	_, err = sim.Run(t.Context(), []string{toolLaunchctl, ActionBootout, "gui/501/com.example.sync"})
	require.NoError(t, err)
	assert.NotContains(t, sim.List(), "com.example.sync")

	// With an argument it is not the command that lists.
	out, err = sim.Run(t.Context(), []string{toolLaunchctl, VerbList, "extra", "words"})
	require.NoError(t, err)
	assert.NotZero(t, out.Exit)
}
