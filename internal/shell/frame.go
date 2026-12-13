package shell

import (
	"math"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// The frame: on a terminal with room for it, a masthead (what the Mac
// looks like, the keys, the logo) over a brand rule; otherwise a title
// bar of one line over the rule. Key hints sit at the bottom unless the
// masthead has them.

const (
	// mastheadWidth and mastheadHeight are what the masthead needs: the
	// logo and the facts side by side, and room left for the screen.
	mastheadWidth  = 80
	mastheadHeight = 30
	// homeMastheadHeight is the height from which the main screen has
	// the masthead: it has rows to spare.
	homeMastheadHeight = 24
	// enterShift is how far, as a share of the width, a new screen
	// starts to the right of its place.
	enterShift = 0.3
)

func (a *App) render() string {
	if a.width == 0 || a.height == 0 {
		return ""
	}

	if a.width < minWidth || a.height < minHeight {
		return ui.Box(ui.Wrap(i18n.T("shell.too_small", "name", Name), a.width), a.width, a.height)
	}

	var top, bottom []string

	inTop := false

	if a.mastheadOn() {
		top, inTop = a.masthead()
	} else {
		top = a.titleBar()
	}

	if !inTop || a.help {
		bottom = []string{"", a.footer()}
	}

	height := a.height - len(top) - len(bottom)

	var body []string

	switch {
	case a.help:
		body = a.helpLines(height)
	case a.screen != nil:
		body = strings.Split(a.screen.View(a.width, height), "\n")
	default:
		body = a.homeLines(height)
	}

	if a.look.enter.Moving() {
		body = a.entering(body)
	}

	lines := make([]string, 0, a.height)
	lines = append(lines, top...)
	lines = append(lines, strings.Split(ui.Box(body, a.width, height), "\n")...)
	lines = append(lines, bottom...)

	return ui.Box(lines, a.width, a.height)
}

// mastheadOn tells whether the masthead fits: always on a tall
// terminal, on the main screen from the usual 80 by 24.
func (a *App) mastheadOn() bool {
	if a.width < mastheadWidth {
		return false
	}

	return a.height >= mastheadHeight || (a.screen == nil && a.height >= homeMastheadHeight)
}

// entering slides a screen that is still arriving in from the right;
// its spring overshoots, so it lands with a small bounce.
func (a *App) entering(lines []string) []string {
	off := int(math.Round((1 - a.look.enter.Pos) * float64(a.width) * enterShift))
	out := make([]string, len(lines))

	for i, l := range lines {
		switch {
		case off > 0:
			out[i] = ansi.Truncate(strings.Repeat(" ", off)+l, a.width, "")
		case off < 0:
			out[i] = ansi.TruncateLeft(l, -off, "")
		default:
			out[i] = l
		}
	}

	return out
}

// shimmer is the phase of the brand rule: it runs while the screen
// works.
func (a *App) shimmer() float64 {
	if !a.busy() || !ui.Motion() {
		return 0
	}

	return a.look.seconds() * shimmerRate
}

// titleBar is the frame's top on a small terminal: the brand, the
// screen's title and status, over the rule.
func (a *App) titleBar() []string {
	th := a.theme
	left := th.Band(" ╱╱ "+Name+" ", 0) + " "
	right := ""

	if a.screen != nil {
		left += " " + th.Heading(i18n.Text(a.screen.Title()))
		right = th.Muted.Render(a.screen.Status()) + " "
	}

	if a.deps.Env.Sandboxed {
		right = th.Label(i18n.T("shell.sandbox"), th.Warn) + "  " + right
	}

	return []string{spread(left, right, a.width), th.BrandRule(a.width, a.shimmer())}
}

// spread puts a at the start of a line of width w and b at its end;
// when both do not fit, a gives way.
func spread(a, b string, w int) string {
	gap := w - lipgloss.Width(a) - lipgloss.Width(b)
	if gap < 1 {
		return ui.Fit(a, max(w-lipgloss.Width(b)-1, 0)) + " " + b
	}

	return a + strings.Repeat(" ", gap) + b
}

// masthead is the tall top: facts on the left, the keys in columns
// when there is room, the logo on the right, over the rule. It reports
// whether the keys found a place in it.
func (a *App) masthead() ([]string, bool) {
	th := a.theme
	logo := th.Logo(a.drift(), a.look.greet.Progress())

	var keys []string

	if groups := a.bindings(); len(groups) > 0 && !a.help {
		for _, b := range groups[0] {
			keys = append(keys, th.Chip(b.Help().Key)+" "+th.Muted.Render(b.Help().Desc))
		}
	}

	lines, fits := mastheadLines(a.factLines(), keys, logo, a.width)

	return append(lines, th.BrandRule(a.width, a.shimmer())), fits
}

// factLines are the facts of the masthead: labels in one column as
// wide as the widest of them, whatever the language.
func (a *App) factLines() []string {
	th := a.theme
	f := a.look.facts

	home := th.Text.Render("~")
	if a.deps.Env.Sandboxed {
		home += "  " + th.Label(i18n.T("shell.sandbox"), th.Warn)
	}

	volume := th.Muted.Render("…")
	if f.loaded && f.size > 0 {
		volume = th.Text.Render(i18n.T("shell.free_of", "free", i18n.Bytes(int64(a.look.disk.Pos)),
			"size", i18n.Bytes(f.size)))
	}

	last := th.Text.Render(i18n.T("shell.last_run_none"))
	if !f.lastRun.IsZero() {
		last = th.Text.Render(ago(a.deps.Env.Now().Sub(f.lastRun)) + " · " + f.lastModules)
	}

	pairs := [][2]string{
		{i18n.T("shell.fact_home"), home}, {i18n.T("shell.fact_volume"), volume}, {i18n.T("shell.fact_last_run"), last},
	}

	if a.screen != nil {
		pairs = append(pairs, [2]string{
			i18n.T("shell.fact_now"),
			th.Text.Render(i18n.Text(a.screen.Title())) + th.Muted.Render(" · "+a.screen.Status()),
		})
	} else {
		pairs = append(pairs, [2]string{i18n.T("shell.fact_config"), th.Text.Render(a.configName())})
	}

	labels := make([]string, len(pairs))
	widest := 0

	for i, p := range pairs {
		labels[i] = th.Label(p[0], th.Hot)
		widest = max(widest, lipgloss.Width(labels[i]))
	}

	out := make([]string, len(pairs))
	for i, p := range pairs {
		out[i] = ui.PadRight(labels[i], widest+1) + p[1]
	}

	return out
}

// configName names the configuration in force, briefly.
func (a *App) configName() string {
	if a.deps.Config.Path == "" {
		return i18n.T("shell.config_none")
	}

	return a.deps.Env.Tilde(a.deps.Config.Path)
}

// mastheadLines lays the masthead out: facts on the left, keys in
// columns in the middle when they fit, the logo on the right. Facts
// that do not fit are cut; the logo never is.
func mastheadLines(facts, keys, logo []string, width int) ([]string, bool) {
	const gap = 3

	rows := len(logo)
	lw := 0

	for _, l := range logo {
		lw = max(lw, lipgloss.Width(l))
	}

	fw := 0
	for _, f := range facts {
		fw = max(fw, lipgloss.Width(f))
	}

	fw = min(fw, max(width-lw-gap-1, 0))

	// Keys fill columns of rows entries each, between the facts and
	// the logo.
	colW, used := keyColumns(keys, rows, gap)
	cols := len(colW)
	fits := len(keys) > 0 && used <= width-1-fw-lw-gap-gap
	out := make([]string, rows)

	for r := range rows {
		line := " "
		if r < len(facts) {
			line += ui.Fit(facts[r], fw)
		} else {
			line += strings.Repeat(" ", fw)
		}

		var b strings.Builder

		b.WriteString(line + strings.Repeat(" ", gap))

		if fits {
			for c := range cols {
				entry := ""
				if i := c*rows + r; i < len(keys) {
					entry = keys[i]
				}

				b.WriteString(ui.Fit(entry, colW[c]))
			}
		}

		line = b.String()
		out[r] = line + strings.Repeat(" ", max(width-lipgloss.Width(line)-lw, 1)) + logo[r]
	}

	return out, fits
}

// keyColumns lays keys out in columns of rows entries, each as wide as
// its widest entry and a gap; it returns the widths and their sum.
func keyColumns(keys []string, rows, gap int) ([]int, int) {
	cols := (len(keys) + rows - 1) / max(rows, 1)
	widths := make([]int, cols)
	used := 0

	for c := range cols {
		for r := range rows {
			if i := c*rows + r; i < len(keys) {
				widths[c] = max(widths[c], lipgloss.Width(keys[i])+gap)
			}
		}

		used += widths[c]
	}

	return widths, used
}

// bindings returns the groups of keys available right now, the
// shell's own included.
func (a *App) bindings() [][]key.Binding {
	if a.screen == nil {
		return [][]key.Binding{{a.keys.Up, a.keys.Down, a.keys.Open, a.keys.Settings, a.keys.Help, a.keys.Quit}}
	}

	groups := a.screen.Keys()
	if a.screen.Capturing() || len(groups) == 0 {
		return groups
	}

	out := make([][]key.Binding, len(groups), len(groups)+1)
	copy(out, groups)
	out[0] = append(append([]key.Binding{}, groups[0]...), a.keys.Help)

	if !a.screen.Busy() {
		out = append(out, []key.Binding{a.keys.Quit})
	}

	return out
}

// footer is the line of key hints at the bottom.
func (a *App) footer() string {
	th := a.theme

	if a.help {
		return " " + th.Chip("?") + th.Muted.Render(" "+i18n.T("shell.or")+" ") + th.Chip("esc") +
			th.Muted.Render(" "+i18n.T("shell.closes_help"))
	}

	groups := a.bindings()
	if len(groups) == 0 {
		return ""
	}

	parts := make([]string, 0, len(groups[0]))
	for _, b := range groups[0] {
		parts = append(parts, th.Chip(b.Help().Key)+" "+th.Muted.Render(b.Help().Desc))
	}

	return ui.Fit(" "+strings.Join(parts, "  "), a.width)
}

// helpLines is the help overlay: every key of the screen, in as many
// columns as the height takes.
func (a *App) helpLines(height int) []string {
	th := a.theme

	const (
		columnGap   = 4
		headingRows = 3
	)

	type entry struct{ key, desc string }

	var entries []entry

	for _, group := range a.bindings() {
		for _, b := range group {
			entries = append(entries, entry{b.Help().Key, b.Help().Desc})
		}

		entries = append(entries, entry{})
	}

	entries = append(entries, entry{"ctrl+c", i18n.T("shell.quit_any_time")})

	// The key column is as wide as the widest key, as the eye sees it.
	keyColumn := 0
	for _, e := range entries {
		keyColumn = max(keyColumn, lipgloss.Width(th.Chip(e.key)))
	}

	rows := max(height-headingRows, 1)
	columns := (len(entries) + rows - 1) / rows
	rows = min(rows, len(entries))
	width := (a.width - len(indent)) / max(columns, 1)

	lines := make([]string, 0, headingRows+rows)
	lines = append(lines, "", indent+th.Heading(i18n.T("shell.keys")), "")

	for r := range rows {
		var line strings.Builder

		line.WriteString(indent)

		for c := range columns {
			i := c*rows + r
			if i >= len(entries) {
				continue
			}

			cell := ""
			if e := entries[i]; e.key != "" {
				cell = ui.PadRight(th.Chip(e.key), keyColumn) + " " + th.Text.Render(e.desc)
			}

			line.WriteString(ui.Fit(cell, width-columnGap) + strings.Repeat(" ", columnGap))
		}

		lines = append(lines, line.String())
	}

	return lines
}
