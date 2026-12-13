package startup

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/ui"
)

// From the integration review of main. A rule switched off in the
// configuration takes nothing: the scan lists nothing under it, and
// the removal that is the same rule at work is refused whichever way
// it is asked for. With both rules of the module off, 'broom startup
// remove' used to move the property lists all the same, and the log
// named the rule that was off.

// switchedOffFixture has a broken agent that is loaded, a broken one
// that is not, and an empty property list, with the rules given
// switched off.
func switchedOffFixture(t *testing.T, off ...string) *fixture {
	t.Helper()

	f := commandFixture(t)

	f.agent("com.acme.backup", "/Applications/Acme.app/Contents/MacOS/backup")
	f.empty("org.updatetool.agent", emptyDict)

	f.cfg = config.Config{Rules: make(map[string]bool)}
	for _, id := range off {
		f.cfg.Rules[id] = false
	}

	return f
}

func TestRemoveHonoursARuleSwitchedOffOnTheCommandLine(t *testing.T) {
	f := switchedOffFixture(t, RuleBroken, RuleEmpty)

	agents := f.env.HomePath("Library", "LaunchAgents")
	loaded := f.target("org.oldtool.helper")

	// The scan says nothing, as before.
	findings, err := f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)

	for _, mode := range []string{"--dry-run", "--yes"} {
		out, err := f.cli("", false, "remove", mode, "org.oldtool.helper", "com.acme.backup", "org.updatetool.agent")
		require.ErrorIs(t, err, ErrNothingDone, mode)

		assert.Contains(t, out,
			"leave alone  org.oldtool.helper: the rule startup-broken-agent is switched off in the broom configuration")
		assert.Contains(t, out,
			"leave alone  com.acme.backup: the rule startup-broken-agent is switched off in the broom configuration")
		assert.Contains(t, out,
			"leave alone  org.updatetool.agent: the rule startup-empty-agent is switched off in the broom configuration")
		assert.NotContains(t, out, "would run", "%s: not even the unloading is planned", mode)
		assert.NotContains(t, out, "would trash", mode)
	}

	for _, name := range []string{"org.oldtool.helper", "com.acme.backup", "org.updatetool.agent"} {
		assert.True(t, envtest.Exists(t, agents+"/"+name+".plist"), name)
	}

	assert.True(t, f.sim.IsLoaded(loaded), "the broken agent was not unloaded for a removal that does not happen")
	assert.Empty(t, f.sim.Changes())
	assert.Empty(t, f.log(), "nothing was written to the removal log")
}

// One rule off, the other on: each is honoured on its own.
func TestRemoveHonoursEachRuleOnItsOwn(t *testing.T) {
	f := switchedOffFixture(t, RuleEmpty)

	agents := f.env.HomePath("Library", "LaunchAgents")

	out, err := f.cli("", false, "remove", "--yes", "com.acme.backup", "org.updatetool.agent")
	require.NoError(t, err, out)

	assert.Contains(t, out, "leave alone  org.updatetool.agent: the rule startup-empty-agent is switched off")
	assert.Contains(t, out, "trashed      ~/Library/LaunchAgents/com.acme.backup.plist")
	assert.False(t, envtest.Exists(t, agents+"/com.acme.backup.plist"))
	assert.True(t, envtest.Exists(t, agents+"/org.updatetool.agent.plist"))

	for _, rec := range f.log() {
		assert.NotEqual(t, RuleEmpty, rec.Rule, "nothing is logged under the rule that is off")
	}
}

// The plan is made anew right before it runs: a rule switched off in
// between holds there as well, and disabling and enabling, which are
// not removals, do not depend on these rules.
func TestThePlanOfARemovalAsksTheSwitch(t *testing.T) {
	f := switchedOffFixture(t, RuleBroken, RuleEmpty)

	for _, label := range []string{"org.oldtool.helper", "com.acme.backup"} {
		p := f.plan(ActRemove, label)
		require.ErrorIs(t, p.Refused, errRuleOff, label)
		assert.Empty(t, p.Steps, label)
		assert.Nil(t, p.Trash, label)
	}

	p := f.plan(ActRemove, "org.updatetool.agent")
	require.ErrorIs(t, p.Refused, errRuleOff)
	assert.Nil(t, p.Trash)

	// The worker itself refuses to hand an entry to the engine under a
	// rule that is off, whatever plan led to it.
	item := f.item("com.acme.backup")
	require.ErrorIs(t, f.worker().trash(t.Context(), &Plan{Action: ActRemove, Item: item}), errRuleOff)

	require.NoError(t, f.plan(ActDisable, "com.example.updater").Refused, "disabling is not one of these rules")
}

// The same on the screen, which goes the same way.
func TestRemoveHonoursARuleSwitchedOffOnScreen(t *testing.T) {
	x := newScreenFixture(t)
	x.cfg = config.Config{Rules: map[string]bool{RuleBroken: false}}
	x.reopen().scanned()

	path := x.env.HomePath("Library", "LaunchAgents", "org.oldtool.helper.plist")

	x.seek("org.oldtool.helper")
	x.keys("x")
	require.Equal(t, stateConfirm, x.scr.state)

	view := flat(x.view())
	assert.Contains(t, view, "Nothing to remove")
	assert.Contains(t, view,
		"Left alone: org.oldtool.helper: the rule startup-broken-agent is switched off in the broom configuration")
	assert.NotContains(t, view, "launchctl bootout")

	assert.True(t, envtest.Exists(t, path))
	assert.True(t, x.sim.IsLoaded(x.target("org.oldtool.helper")))
	assert.Empty(t, x.sim.Changes())
}
