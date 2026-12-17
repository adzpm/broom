package ui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
)

// The confirmation is where the user says yes to a command. On a
// terminal of 80 columns the list has about 66 columns for it, and a
// command longer than that used to lose its middle: for an image of
// several tags, the tags in the middle were not shown, and they were
// removed. A command now wraps: every character of it is on the
// screen, and no line is wider than the room.
func TestTheConfirmationShowsEveryWordOfACommand(t *testing.T) {
	argv := []string{
		"docker", "image", "rm", "registry.example.com/team/landing:0", "registry.example.com/team/landing:0.3",
		"registry.example.com/team/landing:0.3.3", "registry.example.com/team/landing:latest",
		// One word longer than the room breaks, and is still all there.
		"--filter=" + strings.Repeat("x", 90),
	}

	const room = 66 // 80 columns less the margins, the size and the gap

	lead := "  " + padLeft("1 MB", sizeColumn) + "  "
	lines := wrappedCommand(lead, argv, room)
	require.Greater(t, len(lines), 1, "a long command wraps")

	var shown strings.Builder

	for i, line := range lines {
		assert.LessOrEqual(t, StringWidth(line), StringWidth(lead)+room, "line %d is wider than the room", i)
		assert.True(t, strings.HasPrefix(line, strings.Repeat(" ", StringWidth(lead))) || i == 0,
			"line %d is indented under the first", i)
		assert.NotContains(t, line, "…", "a command is never shortened")
		shown.WriteString(strings.TrimSpace(strings.TrimPrefix(line, lead)))
	}

	want := strings.ReplaceAll("$ "+core.CommandLine(argv), " ", "")
	assert.Equal(t, want, strings.ReplaceAll(shown.String(), " ", ""), "every character of the command is shown")
}

// On the command line, naming the rule of unused images or of simulator
// devices takes nothing: each is taken only when named by itself. In the
// interface one press of the space bar on the rule's row used to check
// all of them, like any caution rule. The real rules say Separately
// (pinned in the tests of the junk module), and a row of such a rule is
// checked only by pointing at it.
func TestOnePressOnARuleDoesNotTakeEveryDeviceAndImage(t *testing.T) {
	rules := map[string]core.Rule{
		"simulator-devices": {
			ID: "simulator-devices", Title: "Simulator devices", Category: "dev", Risk: core.RiskCaution,
			Disposal: core.DisposalTrash, Separately: true,
		},
		"docker-unused-images": {
			ID: "docker-unused-images", Title: "Unused Docker images", Category: "dev", Risk: core.RiskCaution,
			Disposal: core.DisposalCommand, Separately: true,
		},
	}

	finding := func(rule, path, name string, disposal core.Disposal) core.Finding {
		return core.Finding{RuleID: rule, Path: path, Name: name, Size: 1, Risk: core.RiskCaution, Disposal: disposal}
	}

	findings := []core.Finding{
		finding("simulator-devices", "/h/Devices/A", "iPhone", core.DisposalTrash),
		finding("simulator-devices", "/h/Devices/B", "iPad", core.DisposalTrash),
		finding("docker-unused-images", "docker:image/a", "a:1", core.DisposalCommand),
		finding("docker-unused-images", "docker:image/b", "b:1", core.DisposalCommand),
	}

	tree := NewTree(GroupByRule(findings, rules), NewTheme(false))

	var rows, leaves []*Node

	var walk func(nodes []*Node)

	walk = func(nodes []*Node) {
		for _, n := range nodes {
			if n.IsGroup() && len(n.Children) > 0 && !n.Children[0].IsGroup() {
				rows = append(rows, n) // the row of a rule
			}

			if !n.IsGroup() {
				leaves = append(leaves, n)
			}

			walk(n.Children)
		}
	}

	walk(tree.roots)
	require.Len(t, rows, 2)

	for _, row := range rows {
		tree.toggle(row)
	}

	assert.Empty(t, tree.Checked(), "one press on the row of a rule checked every device and every image")

	// Pointing at one entry still takes it, and only it.
	require.Len(t, leaves, 4)
	tree.toggle(leaves[0])
	assert.Len(t, tree.Checked(), 1)
}
