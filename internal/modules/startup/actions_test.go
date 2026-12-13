package startup

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/safedelete"
)

func stepCommands(p Plan) []string {
	out := make([]string, 0, len(p.Steps))
	for _, s := range p.Steps {
		out = append(out, s.Command.String())
	}

	return out
}

func TestDisableUnloadsAndKeepsFromLoadingAgain(t *testing.T) {
	f := newFixture(t)

	path := f.healthy("com.example.agent")
	f.load("com.example.agent", launchd.SimService{PID: 7})

	target := f.target("com.example.agent")

	p := f.plan(ActDisable, "com.example.agent")
	require.NoError(t, p.Refused)
	assert.Equal(t, []string{"launchctl disable " + target, "launchctl bootout " + target}, stepCommands(p))
	assert.Nil(t, p.Trash, "disabling deletes nothing")
	assert.Empty(t, f.sim.Changes(), "planning runs nothing")

	res := f.do(ActDisable, "com.example.agent")
	require.NoError(t, res.Err)
	assert.Equal(t, "disabled and unloaded", res.Outcome())

	assert.True(t, f.sim.IsDisabled(target))
	assert.False(t, f.sim.IsLoaded(target))
	assert.Equal(t, []string{"launchctl disable " + target, "launchctl bootout " + target}, changes(f.sim),
		"what ran is what the plan showed")
	assert.True(t, envtest.Exists(t, path), "the property list stays where it is")

	// Every command is in the log, before it ran and after.
	assert.Equal(t, []string{
		"state-start launchctl disable " + target,
		"state-done launchctl disable " + target + " -> applied",
		"state-start launchctl bootout " + target,
		"state-done launchctl bootout " + target + " -> applied",
	}, f.logged())

	rec := f.log()[1]
	assert.Equal(t, ModuleID, rec.Module)
	assert.Equal(t, launchd.ActionDisable, rec.Action)
	assert.Equal(t, target, rec.Target)
	assert.Equal(t, path, rec.Path, "the log says which property list, so it can be enabled again")

	// It stays listed, as disabled, and can be enabled.
	item := f.item("com.example.agent")
	assert.Equal(t, wordDisabled, item.Standing().Word)
	assert.True(t, changeable(item))
}

func TestDisableOfAnAgentThatIsNotLoadedOnlyDisables(t *testing.T) {
	f := newFixture(t)
	f.healthy("com.example.agent")

	target := f.target("com.example.agent")

	res := f.do(ActDisable, "com.example.agent")
	require.NoError(t, res.Err)
	assert.Equal(t, "disabled", res.Outcome())
	assert.Equal(t, []string{"launchctl disable " + target}, changes(f.sim))
}

func TestEnableUndoesDisable(t *testing.T) {
	f := newFixture(t)

	path := f.healthy("com.example.agent")
	f.load("com.example.agent", launchd.SimService{PID: 7})

	target := f.target("com.example.agent")

	require.NoError(t, f.do(ActDisable, "com.example.agent").Err)

	p := f.plan(ActEnable, "com.example.agent")
	require.NoError(t, p.Refused)
	assert.Equal(t, []string{
		"launchctl enable " + target,
		"launchctl bootstrap " + f.gui + " " + path,
	}, stepCommands(p))

	res := f.do(ActEnable, "com.example.agent")
	require.NoError(t, res.Err)
	assert.Equal(t, "enabled and loaded", res.Outcome())

	assert.False(t, f.sim.IsDisabled(target))
	assert.True(t, f.sim.IsLoaded(target))
	assert.Equal(t, wordLoaded, f.item("com.example.agent").Standing().Word)

	logged := f.logged()
	assert.Equal(t, []string{
		"state-start launchctl enable " + target,
		"state-done launchctl enable " + target + " -> applied",
		"state-start launchctl bootstrap " + f.gui + " " + path,
		"state-done launchctl bootstrap " + f.gui + " " + path + " -> applied",
	}, logged[len(logged)-4:])
}

func TestWhatIsRefused(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.example.running")
	f.load("com.example.running", launchd.SimService{PID: 1})

	f.healthy("com.example.off")
	f.sim.Disable(f.gui, "com.example.off")

	f.agent("org.gone.helper", "/Applications/Gone.app/Contents/MacOS/helper")

	f.program("/Library/PrivilegedHelperTools/helperd")
	f.job(f.env.SysPath("Library", "LaunchAgents", "com.example.menu.plist"), "com.example.menu",
		programKey(exampleApp+"com.example.running"))
	f.job(f.env.SysPath("Library", "LaunchDaemons", "com.example.helperd.plist"), "com.example.helperd",
		programKey("/Library/PrivilegedHelperTools/helperd"))

	cases := []struct {
		action Action
		label  string
		why    error
	}{
		{ActDisable, "com.example.off", errAlreadyOff},
		{ActEnable, "com.example.running", errNotDisabled},
		{ActRemove, "com.example.running", errNotBroken},
		{ActRemove, "com.example.off", errNotBroken},
		{ActDisable, "com.example.menu", errNotYours},
		{ActEnable, "com.example.menu", errNotYours},
		{ActRemove, "com.example.menu", errNotYours},
		{ActDisable, "com.example.helperd", errNotYours},
		{ActRemove, "com.example.helperd", errNotYours},
	}

	for _, c := range cases {
		p := f.plan(c.action, c.label)
		require.ErrorIs(t, p.Refused, c.why, "%s %s", c.action.Verb(), c.label)
		assert.Empty(t, p.Steps)
		assert.Nil(t, p.Trash)

		// A refused plan does nothing even when it is executed.
		results, err := f.worker().execute(t.Context(), []Plan{p}, nil)
		require.NoError(t, err)
		require.ErrorIs(t, results[0].Err, c.why)
	}

	assert.Empty(t, f.sim.Changes())
	assert.Empty(t, f.log(), "nothing ran, nothing to log")
}

func TestPlanLooksAtTheSystemAgain(t *testing.T) {
	f := newFixture(t)

	path := f.healthy("com.example.agent")
	f.load("com.example.agent", launchd.SimService{PID: 1})

	item := f.item("com.example.agent")
	work := f.worker()
	target := f.target("com.example.agent")

	plan := func(action Action) Plan {
		return work.planAll(t.Context(), action, []Item{item})[0]
	}

	// Unloaded by someone since the scan: nothing to boot out.
	f.sim.Fail("print", 0)
	_, err := f.sim.Run(t.Context(), []string{"launchctl", "bootout", target})
	require.NoError(t, err)

	assert.Equal(t, []string{"launchctl disable " + target}, stepCommands(plan(ActDisable)))

	// launchd cannot be asked: nothing is planned on a guess.
	f.sim.Fail("print", 1)
	require.ErrorIs(t, plan(ActDisable).Refused, errStateUnknown)
	f.sim.Fail("print", 0)

	f.sim.Fail("print-disabled", 1)
	require.ErrorIs(t, plan(ActDisable).Refused, errStateUnknown)
	f.sim.Fail("print-disabled", 0)

	// The property list now says another label: not what was listed.
	f.job(path, "com.example.other", programKey(exampleApp+"com.example.agent"))
	require.ErrorIs(t, plan(ActDisable).Refused, errChanged)

	// Replaced by another file with the same content as before.
	require.NoError(t, os.Remove(path))
	f.healthy("com.example.agent")

	if stamp, err := safedelete.Stamp(path); err == nil && stamp != item.Stamp {
		require.ErrorIs(t, plan(ActDisable).Refused, errChanged)
	}

	// Gone.
	require.NoError(t, os.Remove(path))
	require.ErrorIs(t, plan(ActDisable).Refused, errChanged)
}

func TestDisabledButStillLoadedIsFinished(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.example.agent")
	f.load("com.example.agent", launchd.SimService{PID: 1})
	f.sim.Disable(f.gui, "com.example.agent")

	p := f.plan(ActDisable, "com.example.agent")
	require.NoError(t, p.Refused)
	assert.Equal(t, []string{"launchctl bootout " + f.target("com.example.agent")}, stepCommands(p))
	assert.NotEmpty(t, p.Note)
}

func TestEnableOfAnAgentSwitchedOffInSystemSettings(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.example.agent")
	f.sim.Disable(f.gui, "com.example.agent")
	f.writeStore(18, userUUID, storeRecord{
		Type: typeLegacyAgent, Disposition: switchedOf, Identifier: "8.com.example.agent", Name: "Example",
		URL: "file:///Users/test/Library/LaunchAgents/com.example.agent.plist",
	})

	p := f.plan(ActEnable, "com.example.agent")
	require.NoError(t, p.Refused)
	assert.Equal(t, []string{"launchctl enable " + f.target("com.example.agent")}, stepCommands(p),
		"macOS would refuse to load it: only broom's part is lifted")
	assert.Contains(t, p.Note, "System Settings")
}

func TestAFailedCommandIsReportedAndStopsTheRest(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.example.agent")
	f.load("com.example.agent", launchd.SimService{PID: 1})
	f.sim.Fail("bootout", 5)

	target := f.target("com.example.agent")

	res := f.do(ActDisable, "com.example.agent")
	require.ErrorIs(t, res.Err, errNotAllRan)
	assert.Contains(t, res.Outcome(), "failed")
	assert.Contains(t, res.Err.Error(), "launchctl exited with status 5")

	require.Len(t, res.Steps, 2)
	require.NoError(t, res.Steps[0].Err)
	require.Error(t, res.Steps[1].Err)

	assert.Equal(t, []string{
		"state-start launchctl disable " + target,
		"state-done launchctl disable " + target + " -> applied",
		"state-start launchctl bootout " + target,
		"state-done launchctl bootout " + target + " -> failed",
	}, f.logged(), "the log says what ran and what failed")

	// What the system says now is what the list shows: disabled, and
	// still loaded.
	item := f.item("com.example.agent")
	assert.True(t, item.Disabled)
	assert.True(t, item.State.Loaded)
}

func TestRemoveUnloadsABrokenAgentAndTrashesItsPropertyList(t *testing.T) {
	f := newFixture(t)

	path := f.agent("org.gone.helper", "/Applications/Gone.app/Contents/MacOS/helper")
	f.load("org.gone.helper", launchd.SimService{LastExit: "78"})

	keep := f.healthy("com.example.keep")
	target := f.target("org.gone.helper")

	p := f.plan(ActRemove, "org.gone.helper")
	require.NoError(t, p.Refused)
	assert.Equal(t, []string{"launchctl bootout " + target}, stepCommands(p))
	require.NotNil(t, p.Trash)
	assert.Equal(t, path, p.Trash.Finding.Path)

	res := f.do(ActRemove, "org.gone.helper")
	require.NoError(t, res.Err)
	assert.Equal(t, "unloaded and moved to the Trash", res.Outcome())

	assert.False(t, f.sim.IsLoaded(target))
	assert.False(t, f.sim.IsDisabled(target), "removing does not leave a disabled entry behind")
	assert.False(t, envtest.Exists(t, path))
	assert.True(t, envtest.Exists(t, keep))

	require.NotNil(t, res.Trash)
	assert.Equal(t, safedelete.OutcomeTrashed, res.Trash.Outcome)
	assert.Equal(t, f.env.TrashDir(), filepath.Dir(res.Trash.TrashPath), "to the Trash, never removed for good")
	assert.True(t, envtest.Exists(t, res.Trash.TrashPath))

	// Unloaded first, then moved: in that order, all in the log.
	assert.Equal(t, []string{
		"state-start launchctl bootout " + target,
		"state-done launchctl bootout " + target + " -> applied",
		"start ~/Library/LaunchAgents/org.gone.helper.plist",
		"done ~/Library/LaunchAgents/org.gone.helper.plist -> trashed",
	}, f.logged())

	done := f.log()[3]
	assert.Equal(t, ModuleID, done.Module)
	assert.Equal(t, RuleBroken, done.Rule)
	assert.Equal(t, res.Trash.TrashPath, done.TrashPath, "what an undo needs")

	assert.NotContains(t, labels(f.scan()), "org.gone.helper")
}

func TestRemoveOfAnAgentThatIsNotLoadedRunsNoCommand(t *testing.T) {
	f := newFixture(t)

	path := f.agent("org.gone.helper", "/Applications/Gone.app/Contents/MacOS/helper")

	p := f.plan(ActRemove, "org.gone.helper")
	require.NoError(t, p.Refused)
	assert.Empty(t, p.Steps)
	require.NotNil(t, p.Trash)

	res := f.do(ActRemove, "org.gone.helper")
	require.NoError(t, res.Err)
	assert.Equal(t, "moved to the Trash", res.Outcome())
	assert.Empty(t, f.sim.Changes())
	assert.False(t, envtest.Exists(t, path))
}

func TestAPropertyListIsNeverTrashedWhileItsAgentCouldNotBeUnloaded(t *testing.T) {
	f := newFixture(t)

	path := f.agent("org.gone.helper", "/Applications/Gone.app/Contents/MacOS/helper")
	f.load("org.gone.helper", launchd.SimService{})
	f.sim.Fail("bootout", 5)

	res := f.do(ActRemove, "org.gone.helper")
	require.ErrorIs(t, res.Err, errNotAllRan)
	assert.Nil(t, res.Trash)
	assert.True(t, envtest.Exists(t, path), "the property list stays")
	assert.True(t, f.sim.IsLoaded(f.target("org.gone.helper")))

	for _, rec := range f.log() {
		assert.NotEqual(t, safedelete.EventStart, rec.Event, "the engine was never asked")
	}
}

func TestRemoveLeavesAnAgentWhoseProgramCameBack(t *testing.T) {
	f := newFixture(t)

	path := f.agent("org.back.helper", "/Applications/Back.app/Contents/MacOS/helper")
	item := f.item("org.back.helper")
	require.True(t, item.Broken())

	// Reinstalled between the scan and the action.
	f.program("/Applications/Back.app/Contents/MacOS/helper")

	p := f.worker().planAll(t.Context(), ActRemove, []Item{item})[0]
	require.ErrorIs(t, p.Refused, errNotBroken)
	assert.True(t, envtest.Exists(t, path))
}

func TestNothingRunsWhenTheLogCannotBeOpened(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.example.agent")
	f.load("com.example.agent", launchd.SimService{PID: 1})

	p := f.plan(ActDisable, "com.example.agent")
	require.NoError(t, p.Refused)

	// The directory of the log is a file: the log cannot be opened.
	envtest.Write(t, f.env.LogDir(), 1)

	results, err := f.worker().execute(t.Context(), []Plan{p}, nil)
	require.Error(t, err)
	assert.Nil(t, results)
	assert.Empty(t, f.sim.Changes(), "what cannot be recorded is not done")
	assert.True(t, f.sim.IsLoaded(f.target("com.example.agent")))
}

func TestSeveralAgentsAtOnce(t *testing.T) {
	f := newFixture(t)

	for _, label := range []string{"com.example.a", "com.example.b", "com.example.c"} {
		f.healthy(label)
		f.load(label, launchd.SimService{PID: 1})
	}

	f.sim.Disable(f.gui, "com.example.b")
	_, err := f.sim.Run(t.Context(), []string{"launchctl", "bootout", f.target("com.example.b")})
	require.NoError(t, err)

	inv := f.scan()
	plans := f.worker().planAll(t.Context(), ActDisable, inv.Items)
	require.Len(t, plans, 3)
	require.NoError(t, plans[0].Refused)
	require.ErrorIs(t, plans[1].Refused, errAlreadyOff)
	require.NoError(t, plans[2].Refused)

	var seen []string

	results, err := f.worker().execute(t.Context(), accepted(plans), func(r Result) {
		seen = append(seen, r.Plan.Item.Label)
	})
	require.NoError(t, err)
	require.Len(t, results, 2)
	assert.Equal(t, []string{"com.example.a", "com.example.c"}, seen)

	for _, label := range []string{"com.example.a", "com.example.b", "com.example.c"} {
		assert.True(t, f.sim.IsDisabled(f.target(label)), label)
		assert.False(t, f.sim.IsLoaded(f.target(label)), label)
	}
}

func TestACanceledRunLeavesTheRestAlone(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.example.a")
	f.healthy("com.example.b")

	plans := f.worker().planAll(t.Context(), ActDisable, f.scan().Items)

	ctx, cancel := context.WithCancel(t.Context())

	results, err := f.worker().execute(ctx, plans, func(Result) { cancel() })
	require.NoError(t, err)
	require.Len(t, results, 2)
	require.NoError(t, results[0].Err)
	require.ErrorIs(t, results[1].Err, context.Canceled)

	assert.True(t, f.sim.IsDisabled(f.target("com.example.a")))
	assert.False(t, f.sim.IsDisabled(f.target("com.example.b")))
}
