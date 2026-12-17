package ui

import (
	"math"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/i18n"
)

// How a tree moves: the cursor's band glides with a hint of overshoot,
// and a checkbox that changed pops, then settles back over flashTime.
const (
	glideFreq, glideDamp = 18.0, 0.85
	flashTime            = 450 * time.Millisecond
	// popShare is the part of a flash during which the box is a star.
	popShare = 0.5
)

// Checkboxes. Each state has its own shape, so that it reads without
// color.
const (
	boxAll     = "◼"
	boxNone    = "◻"
	boxSome    = "◧"
	boxBlocked = "·"
	boxPop     = "✸"
)

// The checkboxes, for a screen that draws rows of its own: one that is
// checked, one that is not, and one that cannot be.
const (
	BoxChecked = boxAll
	BoxEmpty   = boxNone
	BoxBlocked = boxBlocked
)

// Frame advances what moves in the tree. A tree that is never given
// frames does not glide: its band stands on the cursor.
func (t *Tree) Frame(msg FrameMsg) {
	t.driven = true
	t.glide.Step(msg.Steps)

	for n, p := range t.flashes {
		if !p.Running() {
			delete(t.flashes, n)
		}
	}
}

// Activity tells how often the tree needs frames.
func (t *Tree) Activity() Activity {
	if t.glide.Moving() || len(t.flashes) > 0 {
		return Active
	}

	return Still
}

// View renders the visible rows into the tree's area. The row under
// the cursor is a band in the brand gradient.
func (t *Tree) View() string {
	band := t.cursor - t.offset
	if t.driven && Motion() {
		band = int(math.Round(t.glide.Pos))
	}

	lines := make([]string, 0, t.height)
	countWidth := t.countWidth()

	for i := t.offset; i < len(t.rows) && len(lines) < t.height; i++ {
		lines = append(lines, t.renderRow(t.rows[i], i-t.offset == band, countWidth))
	}

	if len(t.rows) == 0 {
		lines = append(lines, margin+t.theme.Muted.Render(i18n.T("tree.nothing_matches")))
	}

	return Box(lines, t.width, t.height)
}

// flash is how much of a node's flash is left, from 1 to 0.
func (t *Tree) flash(n *Node) float64 {
	p, ok := t.flashes[n]
	if !ok || !p.Running() {
		return 0
	}

	return 1 - EaseOut(p.Progress())
}

func (t *Tree) box(n *Node) (string, lipgloss.Style) {
	checked, total, _ := t.shownTotals(n)
	th := t.theme

	switch {
	case n.Disabled && (!n.IsGroup() || checked == 0):
		return boxBlocked, th.Muted
	case checked == 0:
		return boxNone, th.Muted
	case checked == total:
		return boxAll, th.Good.Bold(true)
	default:
		return boxSome, th.Accent.Bold(true)
	}
}

// flashedBox is a node's checkbox, popping while it flashes.
func (t *Tree) flashedBox(n *Node) (string, lipgloss.Style) {
	box, style := t.box(n)

	if f := t.flash(n); f > 0 {
		if f > popShare {
			box = boxPop
		}

		style = lipgloss.NewStyle().Bold(true).Foreground(Mix(style.GetForeground(), t.theme.Ramp[0], f))
	}

	return box, style
}

// marker says whether a group is open.
func (t *Tree) marker(n *Node) string {
	switch {
	case !n.IsGroup():
		return "  "
	case n.Expanded || t.filter != "":
		return "▾ "
	default:
		return "▸ "
	}
}

// measures are what a row says on its right: how many items a group
// holds, and the size.
func (t *Tree) measures(n *Node) (string, string) {
	_, total, size := t.shownTotals(n)

	count := ""
	if n.IsGroup() {
		count = i18n.N("flow.items", total)
	}

	if t.HideSizes {
		return count, ""
	}

	if n.sizeless() {
		return count, PadLeft("", sizeColumn)
	}

	return count, PadLeft(i18n.Bytes(size), sizeColumn)
}

// countWidth is the width of the column of counts: as wide as a count
// of items gets in the language, when the tree has groups, so that the
// badges of groups stand in one column whatever their counts.
func (t *Tree) countWidth() int {
	groups := false

	for _, r := range t.rows {
		if r.node.IsGroup() {
			groups = true

			break
		}
	}

	if !groups {
		return 0
	}

	// Numbers that take every plural form of the languages broom speaks.
	widest := 0
	for _, n := range []int{1, 2, 3, 5, 11, 21, 22, 25, 101, 1000, 9999} {
		widest = max(widest, StringWidth(i18n.N("flow.items", n)))
	}

	return widest
}

func (t *Tree) renderRow(r treeRow, current bool, countWidth int) string {
	n := r.node
	th := t.theme

	box, boxStyle := t.flashedBox(n)
	marker := t.marker(n)
	count, sizeText := t.measures(n)

	// Labels stay as they are written: they are names of folders,
	// applications and files as often as words. Badges are words.
	label, badge := n.Label, ""

	if n.Badge != "" {
		badge = th.Upper(i18n.Text(n.Badge))
	}

	// A row stands between the margins of the screen, as every block
	// does: the checkbox after the margin at the left, the measures
	// before the one at the right. Only the cursor's band runs through
	// them, over the whole width.
	lead := margin + box + " " + strings.Repeat("  ", r.depth) + marker

	// The measures stand at the right margin: the size in its column,
	// and before it the count of a group in a column of its own. The
	// badge stands against them, so that badges line up: a leaf's at
	// the size, a group's at the count.
	if count != "" {
		count = PadLeft(count, countWidth)
	}

	right := count
	if count != "" && sizeText != "" {
		right += "  "
	}

	right += sizeText

	// A space keeps the label from the measures; without them, the
	// badge goes right to the margin.
	sep := ""
	if right != "" {
		sep = " "
	}

	room := t.width - StringWidth(lead) - StringWidth(right) - len(sep) - len(margin)

	// The badge stands at the right edge of the label's room, against
	// the measures; a long label gives way to it.
	labelRoom := room
	if badge != "" {
		badge = Truncate(badge, max(room-badgeGap, 0), "…")
		labelRoom = max(room-StringWidth(badge)-badgeGap, 0)
	}

	if current {
		return th.Selected(lead+Fit(label, labelRoom)+PadLeft(badge, room-labelRoom)+sep+right, t.width)
	}

	labelStyle := th.Text

	switch {
	case r.depth == 0:
		labelStyle = th.Title
	case !n.IsGroup() && n.Disabled:
		labelStyle = th.Muted
	}

	text := labelStyle.Render(Fit(label, labelRoom))
	if badge != "" {
		text += t.tone(n.Tone).Render(PadLeft(badge, room-labelRoom))
	}

	return margin + boxStyle.Render(box) + " " + strings.Repeat("  ", r.depth) + th.Muted.Render(marker) +
		text + sep + th.Muted.Render(count) + strings.Repeat(" ", StringWidth(right)-
		StringWidth(count)-StringWidth(sizeText)) + th.Text.Render(sizeText)
}

// badgeGap is the least room between a label and its badge.
const badgeGap = 2

// sizeColumn is the width of the right-aligned size column.
const sizeColumn = 8

// padLeft right-aligns s in a column of the given width.
func padLeft(s string, width int) string { return PadLeft(s, width) }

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
