package ui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Theme is the set of styles every screen draws with. Colors are
// chosen for the terminal background; meaning never depends on color
// alone, so the interface reads the same with NO_COLOR.
type Theme struct {
	Dark bool

	Brand   lipgloss.Style // the application name
	Title   lipgloss.Style // headings
	Text    lipgloss.Style // ordinary text
	Muted   lipgloss.Style // secondary text
	Accent  lipgloss.Style // the cursor and highlights
	Good    lipgloss.Style // safe, done
	Warn    lipgloss.Style // caution, in use
	Bad     lipgloss.Style // failed, no access
	Key     lipgloss.Style // a key name in hints
	Rule    lipgloss.Style // separator lines
	Current lipgloss.Style // the row under the cursor
}

// NewTheme builds the theme for a dark or a light background.
func NewTheme(dark bool) Theme {
	pick := lipgloss.LightDark(dark)
	c := func(light, dark string) color.Color {
		return pick(lipgloss.Color(light), lipgloss.Color(dark))
	}

	straw := c("#7A5200", "#E3B55C")
	plain := lipgloss.NewStyle()

	return Theme{
		Dark:    dark,
		Brand:   plain.Bold(true).Foreground(straw),
		Title:   plain.Bold(true),
		Text:    plain,
		Muted:   plain.Foreground(c("#62676F", "#8B919A")),
		Accent:  plain.Foreground(straw),
		Good:    plain.Foreground(c("#2C6E3F", "#8CC28F")),
		Warn:    plain.Foreground(c("#9A4A12", "#E59A62")),
		Bad:     plain.Foreground(c("#A32A2A", "#EE7B74")),
		Key:     plain.Bold(true),
		Rule:    plain.Foreground(c("#B9BDC4", "#4A4F57")),
		Current: plain.Bold(true),
	}
}

// Line draws a horizontal separator.
func (t Theme) Line(width int) string {
	return t.Rule.Render(strings.Repeat("─", max(width, 0)))
}

// Fit cuts or pads a single line to exactly width columns.
func Fit(s string, width int) string {
	if width <= 0 {
		return ""
	}

	w := lipgloss.Width(s)
	if w > width {
		return ansi.Truncate(s, width, "…")
	}

	return s + strings.Repeat(" ", width-w)
}

// FitMiddle shortens a single line to at most width columns by
// cutting out its middle, so that both its beginning and its end stay
// readable. Paths are shortened this way: what tells two long paths
// apart is usually at the end.
func FitMiddle(s string, width int) string {
	total := lipgloss.Width(s)
	if total <= width {
		return s
	}

	const ellipsis = "…"

	room := width - lipgloss.Width(ellipsis)
	if room < 2 { //nolint:mnd // not even a character on each side
		return ansi.Truncate(s, max(width, 0), "")
	}

	// The end gets the larger share; the beginning keeps something.
	head := max(room*2/5, 1) //nolint:mnd // two fifths for the beginning
	tail := room - head

	return ansi.Truncate(s, head, "") + ellipsis + ansi.TruncateLeft(s, total-tail, "")
}

// Box cuts or pads a block of lines to exactly width by height.
func Box(lines []string, width, height int) string {
	out := make([]string, 0, max(height, 0))

	for i := range max(height, 0) {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}

		out = append(out, Fit(line, width))
	}

	return strings.Join(out, "\n")
}

// Wrap breaks text into lines of at most width columns.
func Wrap(text string, width int) []string {
	if width <= 0 {
		return nil
	}

	return strings.Split(lipgloss.Wrap(text, width, ""), "\n")
}

// Bar draws a progress bar of the given width for a fraction 0..1.
func (t Theme) Bar(width int, fraction float64) string {
	if width <= 0 {
		return ""
	}

	fraction = min(max(fraction, 0), 1)
	full := int(float64(width) * fraction)

	return t.Accent.Render(strings.Repeat("━", full)) + t.Rule.Render(strings.Repeat("─", width-full))
}
