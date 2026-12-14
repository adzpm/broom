package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// press builds the message of a key press from its name.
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
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	default:
		r := []rune(name)

		return tea.KeyPressMsg{Code: r[0], Text: name}
	}
}

func TestPressNamesMatchWhatBubbleTeaReports(t *testing.T) {
	for _, name := range []string{
		"enter", "esc", "space", "up", "down", "left", "right", "pgdown", "pgup", "ctrl+c",
		"j", "k", "G", "g", "/", "?", "q", "y",
	} {
		assert.Equal(t, name, press(name).String())
	}
}

// sample is a small tree: two groups, one with a subgroup.
//
//	Alpha
//	  Caches      (a1, a2, a3 reserved, a4 disabled)
//	  Logs        (l1)
//	Beta
//	  Risky       (b1 reserved)
func sample() (*Tree, map[string]*Node) {
	n := map[string]*Node{
		"a1": {Label: "a1", Size: 100, Checked: true, Search: "/home/caches/first"},
		"a2": {Label: "a2", Size: 200, Checked: true},
		"a3": {Label: "a3", Size: 300, Reserved: true, Badge: "in use", Tone: ToneWarn},
		"a4": {Label: "a4", Size: 400, Disabled: true, Reserved: true, Badge: "no access", Tone: ToneBad},
		"l1": {Label: "l1", Size: 10, Checked: true},
		"b1": {Label: "b1", Size: 1000, Reserved: true},
	}

	n["caches"] = &Node{Label: "Caches", Children: []*Node{n["a1"], n["a2"], n["a3"], n["a4"]}}
	n["logs"] = &Node{Label: "Logs", Children: []*Node{n["l1"]}}
	n["risky"] = &Node{Label: "Risky", Badge: "caution", Tone: ToneWarn, Children: []*Node{n["b1"]}}
	n["alpha"] = &Node{Label: "Alpha", Expanded: true, Children: []*Node{n["caches"], n["logs"]}}
	n["beta"] = &Node{Label: "Beta", Expanded: true, Children: []*Node{n["risky"]}}

	tree := NewTree([]*Node{n["alpha"], n["beta"]}, NewTheme(true))
	tree.SetSize(80, 20)

	return tree, n
}

func keys(t *Tree, names ...string) {
	for _, name := range names {
		t.Update(press(name))
	}
}

func labels(t *Tree) []string {
	out := make([]string, 0, len(t.rows))
	for _, r := range t.rows {
		out = append(out, r.node.Label)
	}

	return out
}

func TestTreeShowsCollapsedGroupsFirst(t *testing.T) {
	tree, _ := sample()

	assert.Equal(t, []string{"Alpha", "Caches", "Logs", "Beta", "Risky"}, labels(tree))
	assert.Equal(t, "Alpha", tree.Current().Label)
}

func TestTreeNavigation(t *testing.T) {
	tree, _ := sample()

	keys(tree, "down", "j")
	assert.Equal(t, "Logs", tree.Current().Label)

	keys(tree, "up", "k", "k", "k")
	assert.Equal(t, "Alpha", tree.Current().Label, "the cursor stops at the top")

	keys(tree, "G")
	assert.Equal(t, "Risky", tree.Current().Label)

	keys(tree, "down")
	assert.Equal(t, "Risky", tree.Current().Label, "the cursor stops at the bottom")

	keys(tree, "g")
	assert.Equal(t, "Alpha", tree.Current().Label)

	keys(tree, "pgdown")
	assert.Equal(t, "Risky", tree.Current().Label)
}

func TestTreeExpandAndCollapse(t *testing.T) {
	tree, _ := sample()

	keys(tree, "down", "enter")
	assert.Equal(t, []string{"Alpha", "Caches", "a1", "a2", "a3", "a4", "Logs", "Beta", "Risky"}, labels(tree))
	assert.Equal(t, "Caches", tree.Current().Label, "the cursor stays on the group")

	keys(tree, "enter")
	assert.Equal(t, []string{"Alpha", "Caches", "Logs", "Beta", "Risky"}, labels(tree))

	keys(tree, "right", "right")
	assert.Equal(t, "a1", tree.Current().Label, "right opens, then steps in")

	keys(tree, "left")
	assert.Equal(t, "Caches", tree.Current().Label, "left on a leaf goes to its group")

	keys(tree, "h")
	assert.NotContains(t, labels(tree), "a1", "left on an open group closes it")

	keys(tree, "h")
	assert.Equal(t, "Alpha", tree.Current().Label)
}

func TestTreeToggleLeaf(t *testing.T) {
	tree, n := sample()

	keys(tree, "down", "enter", "down", "space")
	assert.False(t, n["a1"].Checked)

	keys(tree, "space")
	assert.True(t, n["a1"].Checked)

	keys(tree, "down", "down", "space")
	assert.True(t, n["a3"].Checked, "a reserved leaf can be checked by pointing at it")

	keys(tree, "down", "space")
	assert.False(t, n["a4"].Checked, "a disabled leaf cannot be checked")
}

func TestTreeToggleGroup(t *testing.T) {
	tree, n := sample()

	// The cursor is on Alpha, two levels above the leaves.
	keys(tree, "space")
	assert.False(t, n["a1"].Checked, "a fully checked group becomes unchecked")
	assert.False(t, n["l1"].Checked)

	keys(tree, "space")
	assert.True(t, n["a1"].Checked)
	assert.True(t, n["a2"].Checked)
	assert.True(t, n["l1"].Checked)
	assert.False(t, n["a3"].Checked, "a group higher up does not check reserved leaves")
	assert.False(t, n["a4"].Checked)

	// The direct parent does.
	keys(tree, "down", "space")
	assert.True(t, n["a3"].Checked, "the direct parent checks its reserved leaves")
	assert.False(t, n["a4"].Checked, "but never disabled ones")

	keys(tree, "space")
	assert.False(t, n["a1"].Checked)
	assert.False(t, n["a3"].Checked)
}

func TestTreeSelectSuggestedAndNone(t *testing.T) {
	tree, n := sample()

	keys(tree, "n")

	checked, total, size, _ := tree.Totals()
	assert.Zero(t, checked)
	assert.Zero(t, size)
	assert.Equal(t, 6, total)

	keys(tree, "a")

	checked, _, size, totalSize := tree.Totals()
	assert.Equal(t, 3, checked)
	assert.Equal(t, int64(310), size)
	assert.Equal(t, int64(2010), totalSize)
	assert.False(t, n["a3"].Checked)
	assert.False(t, n["b1"].Checked)

	names := make([]string, 0, checked)
	for _, c := range tree.Checked() {
		names = append(names, c.Label)
	}

	assert.Equal(t, []string{"a1", "a2", "l1"}, names, "in display order")
}

func TestTreeFilter(t *testing.T) {
	tree, _ := sample()

	tree.SetFilter("A2")
	assert.Equal(t, []string{"Alpha", "Caches", "a2"}, labels(tree), "matching leaves with their groups, opened")

	tree.SetFilter("caches/first")
	assert.Equal(t, []string{"Alpha", "Caches", "a1"}, labels(tree), "the search text matches too")

	tree.SetFilter("logs")
	assert.Equal(t, []string{"Alpha", "Logs", "l1"}, labels(tree),
		"a group matches by its own name and shows what it holds")

	tree.SetFilter("zzz")
	assert.Empty(t, labels(tree))
	assert.Nil(t, tree.Current())
	assert.Contains(t, stripANSI(tree.View()), "Nothing matches.")

	tree.SetFilter("")
	assert.Equal(t, []string{"Alpha", "Caches", "Logs", "Beta", "Risky"}, labels(tree))
}

func TestTreeScrollsToKeepTheCursorVisible(t *testing.T) {
	tree, _ := sample()

	keys(tree, "down", "enter")
	tree.SetSize(80, 3)

	keys(tree, "G")

	view := stripANSI(tree.View())
	assert.Contains(t, view, "Risky")
	assert.NotContains(t, view, "Alpha")
	assert.Equal(t, 3, lipgloss.Height(view))

	keys(tree, "g")
	assert.Contains(t, stripANSI(tree.View()), "Alpha")
}

func TestTreeViewFitsItsAreaExactly(t *testing.T) {
	for _, width := range []int{40, 80, 200} {
		tree, _ := sample()

		keys(tree, "down", "enter")
		tree.SetSize(width, 12)

		lines := strings.Split(tree.View(), "\n")
		require.Len(t, lines, 12)

		for _, line := range lines {
			assert.Equal(t, width, StringWidth(line), "width %d: %q", width, line)
		}
	}
}

func TestTreeViewReadsWithoutColor(t *testing.T) {
	// Everything a color says is also said in characters.
	SetMonochrome(true)
	t.Cleanup(func() { SetMonochrome(false) })

	tree, n := sample()

	keys(tree, "down", "enter")

	n["a2"].Checked = false

	lines := strings.Split(stripANSI(tree.View()), "\n")

	assert.True(t, strings.HasPrefix(lines[0], "  ◧ ▾ Alpha"), "a row starts after the margin of two cells: %q", lines[0])
	assert.True(t, strings.HasPrefix(lines[1], "▶ ◧   ▾ Caches"),
		"the cursor is a mark in the margin, a mixed group a half box: %q", lines[1])
	assert.True(t, strings.HasPrefix(lines[2], "  ◼       a1"), lines[2])
	assert.True(t, strings.HasPrefix(lines[3], "  ◻       a2"), lines[3])
	assert.Regexp(t, `a3\s+IN USE    300 B$`, strings.TrimRight(lines[4], " "), "a badge stands against the size")
	assert.Regexp(t, `^  ·       a4\s+NO ACCESS    400 B$`, strings.TrimRight(lines[5], " "), "a disabled leaf has no box")
	assert.True(t, strings.HasPrefix(lines[6], "  ◼   ▸ Logs"), lines[6])
	assert.Regexp(t, `Caches\s+4 items\s+1\.0 kB$`, strings.TrimRight(lines[1], " "))
	assert.Regexp(t, `a1\s+100 B$`, strings.TrimRight(lines[2], " "))
}

func TestEmptyTree(t *testing.T) {
	tree := NewTree(nil, NewTheme(false))
	tree.SetSize(40, 5)

	keys(tree, "down", "space", "enter", "right", "left", "a")

	assert.Nil(t, tree.Current())
	assert.Empty(t, tree.Checked())
	assert.Equal(t, 5, lipgloss.Height(tree.View()))
}
