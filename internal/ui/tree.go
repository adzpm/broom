package ui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/core"
)

// Tone colors a node's badge.
type Tone int

// Badge tones.
const (
	ToneMuted Tone = iota
	ToneWarn
	ToneBad
)

// Node is one row of a checkbox tree: a group with children, or a
// leaf that can be checked.
type Node struct {
	// Label is the text of the row.
	Label string
	// Search is extra text the filter matches besides the label, for
	// example a full path.
	Search string
	// Size is shown on the right. Groups show the sum of their leaves.
	Size int64
	// Badge is a short remark after the label: "running", "no access".
	Badge string
	Tone  Tone
	// Disabled leaves cannot be checked. A group of nothing but
	// disabled leaves may be marked disabled as well, to show no box.
	Disabled bool
	// Reserved leaves are checked only when the user points at them or
	// at their direct parent, never by "select all" or by toggling a
	// group higher up. Caution findings and findings of running
	// applications are reserved.
	Reserved bool
	// Solo leaves are checked only by pointing at the leaf itself, not
	// even through their direct parent. Entries in use by a running
	// application are solo: taking one is a decision about that entry.
	Solo bool
	// Checked is the state of a leaf.
	Checked bool
	// Expanded tells whether a group shows its children.
	Expanded bool
	// Children makes the node a group.
	Children []*Node
	// Data is whatever the owner of the tree attaches to the node.
	Data any

	parent *Node
}

// IsGroup reports whether the node has children.
func (n *Node) IsGroup() bool { return len(n.Children) > 0 }

// Totals returns the number and size of the checked leaves and of all
// leaves at or below the node.
//
//nolint:nonamedreturns // four values of two types read better named
func (n *Node) Totals() (checked, total int, checkedSize, totalSize int64) {
	n.leaves(func(l *Node) {
		total++
		totalSize += l.Size

		if l.Checked {
			checked++
			checkedSize += l.Size
		}
	})

	return checked, total, checkedSize, totalSize
}

// leaves calls fn for every leaf at or below the node.
func (n *Node) leaves(fn func(*Node)) {
	if !n.IsGroup() {
		fn(n)

		return
	}

	for _, c := range n.Children {
		c.leaves(fn)
	}
}

// TreeKeys are the bindings of a tree.
type TreeKeys struct {
	Up, Down, PageUp, PageDown, Top, Bottom key.Binding
	Toggle, Expand, Open, Close             key.Binding
	All, None                               key.Binding
}

// DefaultTreeKeys returns the arrow and vim bindings.
func DefaultTreeKeys() TreeKeys {
	return TreeKeys{
		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+b"), key.WithHelp("pgup", "page up")),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+f"), key.WithHelp("pgdn", "page down")),
		Top:      key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("g", "top")),
		Bottom:   key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("G", "bottom")),
		Toggle:   key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "select")),
		Expand:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "expand")),
		Open:     key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", "open")),
		Close:    key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", "close")),
		All:      key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "select suggested")),
		None:     key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "select none")),
	}
}

// Tree is a scrolling tree of groups and checkable leaves.
type Tree struct {
	Keys TreeKeys
	// HideSizes leaves the size column out: for a tree of things
	// that are listed, not measured. Groups still show their count.
	HideSizes bool

	roots  []*Node
	rows   []treeRow
	cursor int
	offset int
	width  int
	height int
	filter string
	theme  Theme
}

type treeRow struct {
	node  *Node
	depth int
}

// NewTree builds a tree over the given top-level nodes.
func NewTree(roots []*Node, theme Theme) *Tree {
	t := &Tree{Keys: DefaultTreeKeys(), roots: roots, theme: theme}

	var link func(parent *Node, nodes []*Node)

	link = func(parent *Node, nodes []*Node) {
		for _, n := range nodes {
			n.parent = parent
			link(n, n.Children)
		}
	}

	link(nil, roots)
	t.rebuild()

	return t
}

// SetTheme changes the styles.
func (t *Tree) SetTheme(theme Theme) { t.theme = theme }

// SetSize sets the area the tree draws into.
func (t *Tree) SetSize(width, height int) {
	t.width, t.height = width, height
	t.clamp()
}

// SetFilter shows only leaves whose label or search text contains the
// filter, with the groups that hold them. An empty filter shows all.
func (t *Tree) SetFilter(filter string) {
	t.filter = strings.ToLower(strings.TrimSpace(filter))
	t.rebuild()
}

// Filter returns the active filter.
func (t *Tree) Filter() string { return t.filter }

// Current returns the node under the cursor, or nil in an empty tree.
func (t *Tree) Current() *Node {
	if t.cursor < 0 || t.cursor >= len(t.rows) {
		return nil
	}

	return t.rows[t.cursor].node
}

// Checked returns the checked leaves in display order.
func (t *Tree) Checked() []*Node {
	var out []*Node

	for _, r := range t.roots {
		r.leaves(func(l *Node) {
			if l.Checked {
				out = append(out, l)
			}
		})
	}

	return out
}

// Totals returns the number and size of checked leaves and all leaves.
//
//nolint:nonamedreturns // four values of two types read better named
func (t *Tree) Totals() (checked, total int, checkedSize, totalSize int64) {
	for _, r := range t.roots {
		c, n, cs, ns := r.Totals()
		checked, total, checkedSize, totalSize = checked+c, total+n, checkedSize+cs, totalSize+ns
	}

	return checked, total, checkedSize, totalSize
}

// Len returns the number of visible rows.
func (t *Tree) Len() int { return len(t.rows) }

// Update handles a key. It reports whether the key was the tree's.
func (t *Tree) Update(msg tea.KeyPressMsg) bool {
	page := max(t.height-1, 1)

	switch {
	case key.Matches(msg, t.Keys.Up):
		t.move(-1)
	case key.Matches(msg, t.Keys.Down):
		t.move(1)
	case key.Matches(msg, t.Keys.PageUp):
		t.move(-page)
	case key.Matches(msg, t.Keys.PageDown):
		t.move(page)
	case key.Matches(msg, t.Keys.Top):
		t.move(-len(t.rows))
	case key.Matches(msg, t.Keys.Bottom):
		t.move(len(t.rows))
	case key.Matches(msg, t.Keys.Toggle):
		t.toggle(t.Current())
	case key.Matches(msg, t.Keys.Expand):
		t.expand(t.Current(), nil)
	case key.Matches(msg, t.Keys.Open):
		t.open()
	case key.Matches(msg, t.Keys.Close):
		t.close()
	case key.Matches(msg, t.Keys.All):
		t.SelectSuggested()
	case key.Matches(msg, t.Keys.None):
		t.selectNone()
	default:
		return false
	}

	return true
}

// View renders the visible rows into the tree's area.
func (t *Tree) View() string {
	lines := make([]string, 0, t.height)

	for i := t.offset; i < len(t.rows) && len(lines) < t.height; i++ {
		lines = append(lines, t.renderRow(t.rows[i], i == t.cursor))
	}

	if len(t.rows) == 0 {
		lines = append(lines, t.theme.Muted.Render("  Nothing matches."))
	}

	return Box(lines, t.width, t.height)
}

// SelectSuggested checks every leaf that is neither disabled nor
// reserved, and unchecks the rest. Under a filter it leaves alone what
// the filter hides.
func (t *Tree) SelectSuggested() {
	for _, r := range t.roots {
		r.leaves(func(l *Node) {
			if t.visible(l) {
				l.Checked = !l.Disabled && !l.Reserved
			}
		})
	}
}

func (t *Tree) move(delta int) {
	t.cursor += delta
	t.clamp()
}

func (t *Tree) clamp() {
	t.cursor = min(max(t.cursor, 0), max(len(t.rows)-1, 0))

	if t.cursor < t.offset {
		t.offset = t.cursor
	}

	if t.height > 0 && t.cursor >= t.offset+t.height {
		t.offset = t.cursor - t.height + 1
	}

	t.offset = min(t.offset, max(len(t.rows)-t.height, 0))
	t.offset = max(t.offset, 0)
}

// toggle flips a leaf, or a whole group: a group that is not fully
// checked becomes checked, a fully checked one becomes unchecked.
// Reserved leaves follow only their direct parent, solo leaves only
// themselves. Under a filter a group stands for the leaves the filter
// shows: what is not on screen is never changed.
func (t *Tree) toggle(n *Node) {
	if n == nil {
		return
	}

	if !n.IsGroup() {
		if !n.Disabled {
			n.Checked = !n.Checked
		}

		return
	}

	eligible := func(l *Node) bool {
		return t.visible(l) && !l.Disabled && !l.Solo && (!l.Reserved || l.parent == n)
	}

	candidates, unchecked := 0, 0

	n.leaves(func(l *Node) {
		if eligible(l) {
			candidates++

			if !l.Checked {
				unchecked++
			}
		}
	})

	if candidates == 0 {
		return // nothing here that a group may decide for
	}

	n.leaves(func(l *Node) {
		switch {
		case !t.visible(l):
		case unchecked == 0:
			l.Checked = false
		case eligible(l):
			l.Checked = true
		}
	})
}

// selectNone unchecks every leaf the filter shows.
func (t *Tree) selectNone() {
	for _, r := range t.roots {
		r.leaves(func(l *Node) {
			if t.visible(l) {
				l.Checked = false
			}
		})
	}
}

// visible reports whether a leaf is on screen under the current
// filter, expanded or not: it matches, or a group above it does.
func (t *Tree) visible(l *Node) bool {
	if t.filter == "" {
		return true
	}

	for n := l; n != nil; n = n.parent {
		if t.hit(n) {
			return true
		}
	}

	return false
}

// shownTotals is Totals over the leaves the filter shows: what a row
// says about its group is about what is on screen.
//
//nolint:nonamedreturns // two counts and a size read better named
func (t *Tree) shownTotals(n *Node) (checked, total int, size int64) {
	n.leaves(func(l *Node) {
		if !t.visible(l) {
			return
		}

		total++
		size += l.Size

		if l.Checked {
			checked++
		}
	})

	return checked, total, size
}

// expand flips a group open or closed, or forces it when to is set.
func (t *Tree) expand(n *Node, to *bool) {
	if n == nil || !n.IsGroup() {
		return
	}

	if to == nil {
		n.Expanded = !n.Expanded
	} else {
		n.Expanded = *to
	}

	t.rebuild()
	t.seek(n)
}

// open expands the group under the cursor, or steps into it.
func (t *Tree) open() {
	n := t.Current()
	if n == nil || !n.IsGroup() {
		return
	}

	if n.Expanded {
		t.move(1)

		return
	}

	yes := true
	t.expand(n, &yes)
}

// close collapses the group under the cursor, or jumps to the parent.
func (t *Tree) close() {
	n := t.Current()
	if n == nil {
		return
	}

	if n.IsGroup() && n.Expanded {
		no := false
		t.expand(n, &no)

		return
	}

	if n.parent != nil {
		t.seek(n.parent)
	}
}

func (t *Tree) seek(n *Node) {
	for i, r := range t.rows {
		if r.node == n {
			t.cursor = i

			break
		}
	}

	t.clamp()
}

// rebuild flattens the visible part of the tree into rows.
func (t *Tree) rebuild() {
	current := t.Current()
	t.rows = t.rows[:0]

	var walk func(nodes []*Node, depth int, forced bool)

	walk = func(nodes []*Node, depth int, forced bool) {
		for _, n := range nodes {
			if !t.shown(n, forced) {
				continue
			}

			t.rows = append(t.rows, treeRow{node: n, depth: depth})

			if n.IsGroup() && (n.Expanded || t.filter != "") {
				// A group that matches by name shows everything below it.
				walk(n.Children, depth+1, forced || (t.filter != "" && t.hit(n)))
			}
		}
	}

	walk(t.roots, 0, false)

	if current != nil {
		t.seek(current)
	}

	t.clamp()
}

// hit reports whether the node itself matches the filter.
func (t *Tree) hit(n *Node) bool {
	return strings.Contains(strings.ToLower(n.Label), t.filter) ||
		strings.Contains(strings.ToLower(n.Search), t.filter)
}

// shown reports whether the node is visible under the filter: it
// matches, something below it matches, or a group above it matched.
func (t *Tree) shown(n *Node, forced bool) bool {
	if t.filter == "" || forced || t.hit(n) {
		return true
	}

	for _, c := range n.Children {
		if t.shown(c, false) {
			return true
		}
	}

	return false
}

const (
	boxAll     = "[x]"
	boxNone    = "[ ]"
	boxSome    = "[-]"
	boxBlocked = " · "
)

func (t *Tree) box(n *Node) string {
	checked, total, _ := t.shownTotals(n)

	switch {
	case n.Disabled && (!n.IsGroup() || checked == 0):
		return t.theme.Muted.Render(boxBlocked)
	case checked == 0:
		return t.theme.Muted.Render(boxNone)
	case checked == total:
		return t.theme.Good.Render(boxAll)
	default:
		return t.theme.Accent.Render(boxSome)
	}
}

func (t *Tree) renderRow(r treeRow, current bool) string {
	n := r.node
	th := t.theme

	cursor := "  "
	if current {
		cursor = th.Accent.Render("▌ ")
	}

	marker := "  "
	if n.IsGroup() {
		marker = "▸ "
		if n.Expanded || t.filter != "" {
			marker = "▾ "
		}
	}

	left := cursor + t.box(n) + " " + strings.Repeat("  ", r.depth) + th.Muted.Render(marker)

	_, total, size := t.shownTotals(n)

	right := core.FormatBytes(size)
	if n.IsGroup() {
		right = th.Muted.Render(core.Plural(total, "item")) + "  " + padLeft(right, sizeColumn)
	} else {
		right = padLeft(right, sizeColumn)
	}

	label := n.Label

	switch {
	case current:
		label = th.Current.Render(label)
	case r.depth == 0:
		label = th.Title.Render(label)
	case !n.IsGroup() && n.Disabled:
		label = th.Muted.Render(label)
	}

	if n.Badge != "" {
		label += "  " + t.tone(n.Tone).Render(n.Badge)
	}

	if t.HideSizes {
		right = ""
		if n.IsGroup() {
			right = th.Muted.Render(core.Plural(total, "item"))
		}
	}

	room := t.width - lipgloss.Width(left) - lipgloss.Width(right) - 1

	return left + Fit(label, room) + " " + right
}

// sizeColumn is the width of the right-aligned size column.
const sizeColumn = 8

// padLeft right-aligns s in a column of the given width.
func padLeft(s string, width int) string {
	return strings.Repeat(" ", max(width-lipgloss.Width(s), 0)) + s
}

func (t *Tree) tone(tone Tone) lipgloss.Style {
	switch tone {
	case ToneWarn:
		return t.theme.Warn
	case ToneBad:
		return t.theme.Bad
	case ToneMuted:
		return t.theme.Muted
	default:
		return t.theme.Muted
	}
}
