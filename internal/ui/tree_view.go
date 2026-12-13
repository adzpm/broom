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

	for i := t.offset; i < len(t.rows) && len(lines) < t.height; i++ {
		lines = append(lines, t.renderRow(t.rows[i], i-t.offset == band))
	}

	if len(t.rows) == 0 {
		lines = append(lines, t.theme.Muted.Render("  "+i18n.T("tree.nothing_matches")))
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

	return count, PadLeft(i18n.Bytes(size), sizeColumn)
}

func (t *Tree) renderRow(r treeRow, current bool) string {
	n := r.node
	th := t.theme

	box, boxStyle := t.flashedBox(n)
	marker := t.marker(n)
	count, sizeText := t.measures(n)

	// Labels stay as they are written: they are names of folders,
	// applications and files as often as words. Badges are words.
	label, badge := n.Label, ""

	if n.Badge != "" {
		badge = "  " + th.Upper(i18n.Text(n.Badge))
	}

	lead := " " + box + " " + strings.Repeat("  ", r.depth) + marker

	right := count
	if count != "" && sizeText != "" {
		right += "  "
	}

	right += sizeText
	room := t.width - lipgloss.Width(lead) - lipgloss.Width(right) - 1

	if current {
		return th.Selected(lead+Fit(label+badge, room)+" "+right, t.width)
	}

	labelStyle := th.Text

	switch {
	case r.depth == 0:
		labelStyle = th.Title
	case !n.IsGroup() && n.Disabled:
		labelStyle = th.Muted
	}

	// The badge follows the label; a long label gives way to it.
	text := labelStyle.Render(label)
	if lipgloss.Width(label)+lipgloss.Width(badge) > room {
		text = labelStyle.Render(Fit(label, max(room-lipgloss.Width(badge), 0)))
	}

	if badge != "" {
		text += t.tone(n.Tone).Render(badge)
	}

	return " " + boxStyle.Render(box) + " " + strings.Repeat("  ", r.depth) + th.Muted.Render(marker) +
		Fit(text, room) + " " + th.Muted.Render(count) + strings.Repeat(" ", lipgloss.Width(right)-
		lipgloss.Width(count)-lipgloss.Width(sizeText)) + th.Text.Render(sizeText)
}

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
