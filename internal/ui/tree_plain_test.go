package ui

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// listed is a tree of things that are shown, not measured: one group
// that can be changed and one that cannot.
func listed() *Tree {
	tree := NewTree([]*Node{
		{Label: "Yours", Expanded: true, Children: []*Node{
			{Label: "one", Badge: "running", Size: 4096},
			{Label: "two", Size: 8192},
		}},
		{Label: "Not yours", Expanded: true, Disabled: true, Children: []*Node{
			{Label: "three", Disabled: true, Size: 1024},
		}},
	}, NewTheme(true))

	tree.SetSize(60, 6)

	return tree
}

func TestTreeWithoutSizes(t *testing.T) {
	tree := listed()

	// As every tree is by default: a size on every row.
	view := stripANSI(tree.View())
	assert.Contains(t, view, "4.1 kB")
	assert.Contains(t, view, "2 items     12 kB")

	tree.HideSizes = true

	view = stripANSI(tree.View())
	assert.NotContains(t, view, "kB")
	assert.Contains(t, view, "2 items", "a group still counts what it holds")
	assert.Regexp(t, `one\s+RUNNING  \n`, view, "badges are words, in capitals, at the right margin")

	for line := range strings.SplitSeq(view, "\n") {
		assert.Len(t, []rune(line), 60, "every row still fills the width")
	}
}

func TestADisabledGroupShowsNoBox(t *testing.T) {
	tree := listed()
	rows := strings.Split(stripANSI(tree.View()), "\n")

	assert.Contains(t, rows[0], "◻ ▾ Yours")
	assert.Contains(t, rows[3], "  · ▾ Not yours", "nothing in it can be checked, so nothing invites to")
	assert.Contains(t, rows[4], "  ·     three")

	// Pointing at it and pressing space changes nothing.
	tree.Update(press("G"))
	tree.Update(press("up"))
	tree.Update(press("space"))
	assert.Empty(t, tree.Checked())

	// A group that was not marked keeps its box, as before.
	tree.Update(press("g"))
	tree.Update(press("space"))
	assert.Len(t, tree.Checked(), 2)
	assert.Contains(t, stripANSI(tree.View()), "◼ ▾ Yours")
}
