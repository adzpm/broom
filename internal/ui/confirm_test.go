package ui

import (
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// confirmFixture is a confirmation flow over one entry another screen
// chose, and one the engine refuses.
func confirmFixture(t *testing.T) (env.Env, *Flow, []core.Finding) {
	t.Helper()

	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	rule := core.Rule{
		ID: "picked", Title: "Move to Trash", Category: "Disk usage", Risk: core.RiskCaution,
		Caution: "It goes to the Trash.", Disposal: core.DisposalTrash, Roots: []core.Root{{Path: e.Home}},
	}

	picked := []string{"big.iso", ".ssh/id_ed25519"}
	findings := make([]core.Finding, 0, len(picked))

	for _, rel := range picked {
		path := e.HomePath(rel)
		envtest.Write(t, path, 4096)

		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err)

		findings = append(findings, core.Finding{
			Module: "test", RuleID: rule.ID, Path: path, Size: 4096, Files: 1,
			Risk: core.RiskCaution, Disposal: core.DisposalTrash, Stamp: stamp,
		})
	}

	deps := Deps{Env: e, Engine: safedelete.New(e), Dark: true}
	flow := NewConfirmFlow(FlowConfig{Title: "Disk usage", Rules: []core.Rule{rule}}, deps, findings, e.Now())
	assert.Equal(t, stateChecking, flow.state)

	checked(flow, flow.Init())

	return e, flow, findings
}

func TestConfirmFlowChecksOffTheInterface(t *testing.T) {
	e, _, findings := confirmFixture(t)

	deps := Deps{Env: e, Engine: safedelete.New(e), Dark: true}
	f := NewConfirmFlow(FlowConfig{Title: "Disk usage"}, deps, findings, e.Now())

	cmd := f.Init()
	require.NotNil(t, cmd, "the check runs as a command")
	assert.Equal(t, "checking", f.Status())
	assert.Contains(t, stripANSI(f.View(80, 20)), "Checking 2 items")
	assert.Contains(t, stripANSI(f.View(80, 20)), "esc stops")
	assert.Equal(t, [][]string{{"esc"}}, helpKeys(f.Keys()))

	// Stopped: the flow closes, nothing was asked or done.
	_, _ = f.Update(press("esc"))

	var back tea.Cmd

	for _, msg := range settle(cmd) {
		if done, ok := msg.(checkDoneMsg); ok {
			_, back = f.Update(done)
		}
	}

	require.NotNil(t, back)
	assert.Equal(t, BackMsg{}, back())
	assert.Empty(t, f.Results())
	assert.True(t, envtest.Exists(t, findings[0].Path))
}

func TestConfirmFlowClosesWhenEverythingIsRefused(t *testing.T) {
	e, _, findings := confirmFixture(t)

	deps := Deps{Env: e, Engine: safedelete.New(e), Dark: true}
	rule := core.Rule{ID: "picked", Disposal: core.DisposalTrash, Roots: []core.Root{{Path: e.Home}}}
	f := NewConfirmFlow(FlowConfig{Title: "Disk usage", Rules: []core.Rule{rule}}, deps, findings[1:], e.Now())

	back := checked(f, f.Init())
	require.NotNil(t, back, "nothing to ask")
	assert.Equal(t, BackMsg{}, back())
	require.Len(t, f.Refused(), 1)
	require.ErrorIs(t, f.Refused()[0].Err, safedelete.ErrProtected)
}

func TestConfirmFlowOpensOnTheConfirmation(t *testing.T) {
	_, f, _ := confirmFixture(t)

	assert.Equal(t, stateConfirm, f.state)
	assert.Equal(t, "confirm", f.Status())

	view := stripANSI(f.View(80, 20))
	assert.Contains(t, view, "Clean 1 item")
	assert.Contains(t, view, "Moved to Trash")
	assert.Contains(t, view, "~/big.iso")
	assert.Contains(t, view, "It goes to the Trash.")
	assert.Contains(t, view, "1 item will be left alone: protected", "the engine's refusal, with its reason")
}

func TestConfirmFlowActsAndCloses(t *testing.T) {
	e, f, findings := confirmFixture(t)

	_, cmd := f.Update(press("y"))
	for _, msg := range settle(cmd) {
		if done, ok := msg.(cleanDoneMsg); ok {
			f.Update(done)
		}
	}

	require.Equal(t, stateSummary, f.state)
	require.Len(t, f.Results(), 1)
	assert.Equal(t, safedelete.OutcomeTrashed, f.Results()[0].Outcome)
	assert.False(t, envtest.Exists(t, findings[0].Path))
	assert.True(t, envtest.Exists(t, findings[1].Path), "refused, untouched")
	assert.True(t, envtest.Exists(t, e.HomePath(".Trash", "big.iso")))

	assert.Equal(t, [][]string{{"esc"}}, helpKeys(f.Keys()), "no scan to run again")

	_, cmd = f.Update(press("enter"))
	require.NotNil(t, cmd)
	assert.Equal(t, BackMsg{}, cmd())
}

func TestConfirmFlowDeclineCloses(t *testing.T) {
	_, f, findings := confirmFixture(t)

	_, cmd := f.Update(press("n"))
	require.NotNil(t, cmd)
	assert.Equal(t, BackMsg{}, cmd())
	assert.Empty(t, f.Results())
	assert.True(t, envtest.Exists(t, findings[0].Path))
}

func helpKeys(groups [][]key.Binding) [][]string {
	out := make([][]string, 0, len(groups))

	for _, g := range groups {
		keys := make([]string, 0, len(g))
		for _, b := range g {
			keys = append(keys, b.Help().Key)
		}

		out = append(out, keys)
	}

	return out
}

func TestConfirmationSaysWhenASizeIsALowerBound(t *testing.T) {
	e, _, findings := confirmFixture(t)

	findings = findings[:1]
	findings[0].Access = core.AccessPartial

	rule := core.Rule{
		ID: "picked", Title: "Move to Trash", Risk: core.RiskCaution, Caution: "It goes to the Trash.",
		Disposal: core.DisposalTrash, Roots: []core.Root{{Path: e.Home}},
	}
	deps := Deps{Env: e, Engine: safedelete.New(e), Dark: true}
	f := NewConfirmFlow(FlowConfig{Rules: []core.Rule{rule}}, deps, findings, e.Now())
	checked(f, f.Init())

	view := stripANSI(f.View(80, 20))
	assert.Contains(t, view, "≥ 4.1 kB")
	assert.Contains(t, view, "1 item could not be read in full")
}
