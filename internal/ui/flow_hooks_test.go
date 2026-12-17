package ui

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/safedelete"
)

var errNoLsof = errors.New("lsof is missing")

func TestFlowAsksTheModuleForTheRuleOfEachFinding(t *testing.T) {
	x := newFlowFixture(t)

	var asked []string

	// A rule narrowed to the one entry: the engine accepts it.
	x.flow.cfg.RuleFor = func(f core.Finding) core.Rule {
		asked = append(asked, f.Path)
		rule := x.flow.rules[f.RuleID]
		rule.Roots = []core.Root{{Path: x.env.HomePath("Library", "Caches"), Entries: []string{"com.example.one"}}}

		return rule
	}

	x.scanned().keys("c")
	require.Equal(t, stateConfirm, x.flow.state)

	assert.Equal(t, []string{x.findings[0].Path, x.findings[1].Path}, asked)
	require.Len(t, x.flow.plan.items, 1)
	assert.Equal(t, x.findings[0].Path, x.flow.plan.items[0].Finding.Path)

	require.Len(t, x.flow.plan.refused, 1, "the rule of the other entry does not cover it")
	assert.ErrorIs(t, x.flow.plan.refused[0].Err, safedelete.ErrNotDeclared)
}

func TestFlowMarksWhatWasOpenedSinceTheScan(t *testing.T) {
	x := newFlowFixture(t)

	var checked []string

	x.flow.cfg.InUse = func(_ context.Context, findings []core.Finding) (map[string]string, error) {
		for _, f := range findings {
			checked = append(checked, f.Path)
		}

		return map[string]string{x.findings[1].Path: "Preview"}, nil
	}

	x.scanned().keys("c")
	require.Equal(t, stateConfirm, x.flow.state)
	assert.Equal(t, []string{x.findings[0].Path, x.findings[1].Path}, checked, "only the checked entries")

	require.Len(t, x.flow.plan.items, 1)
	assert.Equal(t, x.findings[0].Path, x.flow.plan.items[0].Finding.Path)
	assert.Contains(t, x.view(), "opened by a running process since the scan")

	// Back in the tree the entry is marked, unchecked, and taken only
	// when pointed at on its own.
	x.keys("esc")
	require.Equal(t, stateReview, x.flow.state)
	assert.Equal(t, "Preview", x.flow.findings[1].RunningApp)

	var node *Node

	for _, r := range x.flow.tree.roots {
		r.leaves(func(l *Node) {
			if l.Data == &x.flow.findings[1] {
				node = l
			}
		})
	}

	require.NotNil(t, node)
	assert.False(t, node.Checked)
	assert.True(t, node.Solo)
	assert.Equal(t, "in use", node.Badge)

	// Pointed at, it goes, marked in use on the confirmation.
	node.Checked = true

	x.keys("c")
	require.Len(t, x.flow.plan.items, 2)
	assert.Contains(t, x.view(), "In use right now: Preview")
}

func TestFlowSaysWhenOpenFilesCannotBeChecked(t *testing.T) {
	x := newFlowFixture(t)
	x.flow.cfg.InUse = func(context.Context, []core.Finding) (map[string]string, error) {
		return nil, errNoLsof
	}

	x.scanned().keys("c")
	require.Equal(t, stateConfirm, x.flow.state)
	assert.Contains(t, x.view(), "Could not check which files are open right now: lsof is missing")
	assert.Len(t, x.flow.plan.items, 2)
}

func TestFlowTakesDetailsFromTheModule(t *testing.T) {
	x := newFlowFixture(t)
	x.flow.cfg.Details = func(n *Node, _ int) []string {
		if _, ok := n.Data.(*core.Finding); ok {
			return []string{"  module details"}
		}

		return nil
	}

	x.scanned()
	assert.NotContains(t, x.view(), "module details", "a group row keeps the standard pane")

	x.keys("down", "enter", "down")
	assert.Contains(t, x.view(), "module details")
}

// A flow that asks for it shows details longer than the standard pane
// in the rows its tree does not use; one that does not cuts them.
func TestFlowGrowsTheDetailsWhereTheTreeLeavesRoom(t *testing.T) {
	long := make([]string, 0, 12)
	for i := range 12 {
		long = append(long, "  line "+string(rune('a'+i)))
	}

	for _, grow := range []bool{false, true} {
		x := newFlowFixture(t)
		x.flow.cfg.GrowDetails = grow
		x.flow.cfg.Details = func(*Node, int) []string { return long }

		x.scanned()

		if grow {
			assert.Contains(t, x.view(), "line l", "the last line is shown")
		} else {
			assert.NotContains(t, x.view(), "line l", "the standard pane has its own height")
		}

		assert.Contains(t, x.view(), "line a")
	}
}

// Growing details never take a row of the tree: what the tree shows
// with the standard pane it shows with details of any length.
func TestFlowGrowingDetailsLeaveTheTreeItsRows(t *testing.T) {
	long := make([]string, 0, 40)
	for i := range 40 {
		long = append(long, "  line "+strconv.Itoa(i))
	}

	treeRows := func(grow bool) []string {
		x := newFlowFixture(t)
		x.flow.cfg.GrowDetails = grow
		x.flow.cfg.Details = func(*Node, int) []string { return long }

		x.scanned()

		var rows []string

		for line := range strings.SplitSeq(x.view(), "\n") {
			if strings.HasPrefix(line, "────") {
				break
			}

			if strings.TrimSpace(line) != "" {
				rows = append(rows, line)
			}
		}

		return rows
	}

	standard := treeRows(false)
	require.Greater(t, len(standard), 3, "the fixture's tree is taller than the least a tree keeps")
	assert.Equal(t, standard, treeRows(true))
}

func TestFlowRegroupKeepsTheSelection(t *testing.T) {
	x := newFlowFixture(t)

	flat := false
	x.flow.cfg.Group = func(findings []core.Finding, rules map[string]core.Rule) []*Node {
		if !flat {
			return GroupByRule(findings, rules)
		}

		group := &Node{Label: "Everything", Expanded: true}
		for i := range findings {
			group.Children = append(group.Children, findingNode(&findings[i], rules[findings[i].RuleID]))
			group.Children[i].Checked = false
		}

		return []*Node{group}
	}

	x.scanned()
	assert.True(t, x.flow.Reviewing())
	assert.False(t, x.flow.Scanning())

	// Uncheck the second cache and stay on it.
	x.keys("down", "enter", "down", "down", "space")

	checkedBefore := paths(x.flow.tree.Checked())

	flat = true

	x.flow.Regroup()

	assert.Equal(t, checkedBefore, paths(x.flow.tree.Checked()))
	assert.Contains(t, x.view(), "Everything")

	cur := x.flow.Current()
	require.NotNil(t, cur)
	assert.Equal(t, &x.flow.findings[1], cur.Data, "the cursor stays on the same entry")
}

func TestFlowReviewingIsFalseWhileTypingAFilter(t *testing.T) {
	x := newFlowFixture(t).scanned()
	x.keys("/")
	assert.False(t, x.flow.Reviewing())
}

func TestFlowSummaryPointsToUndoForTrashedEntries(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.flow.results = []safedelete.Result{{Outcome: safedelete.OutcomeTrashed, Freed: 10}}
	x.flow.state = stateSummary
	assert.Contains(t, x.view(), "broom undo moves back from the Trash")

	x.flow.results = []safedelete.Result{{Outcome: safedelete.OutcomeRemoved, Freed: 10}}
	assert.NotContains(t, x.view(), "broom undo")
}

func paths(nodes []*Node) []string {
	var out []string

	for _, n := range nodes {
		if f, ok := n.Data.(*core.Finding); ok {
			out = append(out, f.Path)
		}
	}

	return out
}
