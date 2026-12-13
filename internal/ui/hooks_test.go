package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/safedelete"
)

// TestFlowTakesTheRulesAScanWrote covers a module that declares what
// its findings may touch only while it scans: the rules of the latest
// scan are the ones the engine is asked with.
func TestFlowTakesTheRulesAScanWrote(t *testing.T) {
	x := newFlowFixture(t)

	// The flow knows no rule beforehand; the scan narrows the cache
	// rule to one entry.
	written := []core.Rule{{
		ID: "caches", Title: "Written by the scan", Category: "System junk",
		Risk: core.RiskSafe, Disposal: core.DisposalPermanent,
		Roots: []core.Root{{Path: x.env.HomePath("Library", "Caches"), Entries: []string{"com.example.one"}}},
	}}

	x.flow = NewFlow(FlowConfig{
		Title:     "Written rules",
		Scan:      x.flow.cfg.Scan,
		ScanRules: func() []core.Rule { return written },
	}, x.flow.deps)

	x.flow.Update(scanDoneMsg{run: x.flow.run, findings: x.findings[:2]})
	require.Equal(t, stateReview, x.flow.state)

	assert.Contains(t, x.view(), "Written by the scan", "the tree is grouped by the rules of the scan")

	x.keys("c")

	require.Len(t, x.flow.plan.items, 1, "the engine accepts what the written rule declares")
	assert.Equal(t, "com.example.one", x.flow.plan.items[0].Finding.Label())

	require.Len(t, x.flow.plan.refused, 1, "and refuses what it does not")
	require.ErrorIs(t, x.flow.plan.refused[0].Err, safedelete.ErrNotDeclared)

	// A second scan may write other rules; they replace the first.
	written = []core.Rule{{
		ID: "caches", Title: "Written again", Category: "System junk",
		Risk: core.RiskSafe, Disposal: core.DisposalPermanent,
		Roots: []core.Root{{Path: x.env.HomePath("Library", "Caches")}},
	}}

	x.keys("n", "r")
	x.flow.Update(scanDoneMsg{run: x.flow.run, findings: x.findings[:2]})
	x.keys("c")

	assert.Len(t, x.flow.plan.items, 2)
	assert.Empty(t, x.flow.plan.refused)
}

// TestFlowSummaryCarriesTheLinesOfTheModule covers what a module adds
// to the summary of a run, and that it cannot push the rest off the
// screen.
func TestFlowSummaryCarriesTheLinesOfTheModule(t *testing.T) {
	x := newFlowFixture(t)

	var (
		got  []safedelete.Result
		room int
	)

	x.flow.cfg.Summary = func(results []safedelete.Result, rows int) []string {
		got, room = results, rows

		lines := make([]string, 0, 40)
		for i := range 40 {
			lines = append(lines, "module line "+string(rune('A'+i%26)))
		}

		return lines
	}

	x.scanned()
	x.keys("c")

	done, ok := find[cleanDoneMsg](settle(x.keys("y")))
	require.True(t, ok)

	x.flow.Update(done)
	require.Equal(t, stateSummary, x.flow.state)

	view := x.view()
	lines := strings.Split(view, "\n")

	require.Len(t, got, len(done.results), "the module gets the results of the run")
	assert.Positive(t, room)
	assert.Equal(t, room, strings.Count(view, "module line"), "no more of its lines than there are free rows")
	assert.Contains(t, view, "  module line A")
	assert.Contains(t, view, "Done")
	assert.Contains(t, lines[len(lines)-1], "Log: ~/Library/Logs/broom/removals.jsonl",
		"the line about the log stays on screen")

	// On a screen with no room, nothing of the module is drawn, and
	// the view still fits.
	small := strings.Split(stripANSI(x.flow.View(80, 4)), "\n")
	assert.Len(t, small, 4)
}

func TestFlowWithoutHooksIsUnchanged(t *testing.T) {
	x := newFlowFixture(t).scanned()

	assert.Nil(t, x.flow.cfg.ScanRules)
	assert.Nil(t, x.flow.cfg.Summary)
	assert.Len(t, x.flow.rules, len(testRules), "the rules given beforehand stand")
}

func TestDetailsSayThatARuleForAdministratorsRemovesNothing(t *testing.T) {
	x := newFlowFixture(t)

	x.flow.rules["trash"] = core.Rule{
		ID: "trash", Title: "System-wide", Category: "System junk", Risk: core.RiskCaution,
		Caution: "Needs administrator rights.", Disposal: core.DisposalTrash, RequiresAdmin: true,
	}

	assert.Equal(t, "not removed", fate(x.flow.rules["trash"], core.DisposalTrash))
	assert.Equal(t, "moved to Trash", fate(core.Rule{}, core.DisposalTrash))
	assert.Equal(t, "removed permanently", fate(core.Rule{}, core.DisposalPermanent))
}

var errHeldBack = errors.New("the application itself stays")

// TestFlowAsksTheModuleAboutWhatTheEngineAccepted covers a module
// with a say of its own: what it holds back is named on the
// confirmation with its reason and does not reach the engine, and
// what it lets go carries the guard it attached.
func TestFlowAsksTheModuleAboutWhatTheEngineAccepted(t *testing.T) {
	x := newFlowFixture(t)

	var (
		given   []string
		guarded int
	)

	x.flow.cfg.Prepare = func(items []safedelete.Item) []safedelete.Check {
		checks := make([]safedelete.Check, 0, len(items))

		for _, it := range items {
			given = append(given, it.Finding.Label())
			check := safedelete.Check{Item: it}

			if it.Finding.Label() == "com.example.two" {
				check.Err = errHeldBack
			} else {
				check.Item.Rule.Guard = func(context.Context, core.Finding) error {
					guarded++

					return nil
				}
			}

			checks = append(checks, check)
		}

		return checks
	}

	x.scanned()
	x.keys("c")

	assert.Equal(t, []string{"com.example.one", "com.example.two"}, given,
		"the module is asked about what the engine accepted; the entry in use was not selected")
	require.Len(t, x.flow.plan.items, 1)
	require.Len(t, x.flow.plan.refused, 1)

	view := x.view()
	assert.Contains(t, view, "Clean 1 item")
	assert.Contains(t, view, "1 item will be left alone: the application itself stays")
	assert.NotContains(t, view, "~/Library/Caches/com.example.two")

	done, ok := find[cleanDoneMsg](settle(x.keys("y")))
	require.True(t, ok)
	require.Len(t, done.results, 1)

	assert.Equal(t, 1, guarded, "the engine asked the guard of the one entry that went")
	assert.Equal(t, safedelete.OutcomeRemoved, done.results[0].Outcome)
	assert.DirExists(t, x.env.HomePath("Library", "Caches", "com.example.two"), "what the module held back stays")
}
