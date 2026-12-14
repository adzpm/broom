package shell

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"github.com/charmbracelet/x/ansi"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// The frame: on a terminal with room for it, a masthead (what the Mac
// looks like) under a line of air; otherwise a title bar of one line,
// over a line of air. Key hints sit at the bottom of every screen.

const (
	// mastheadWidth and mastheadHeight are what the masthead needs: the
	// facts and the keys side by side, and room left for the screen.
	mastheadWidth  = 80
	mastheadHeight = 30
	// homeMastheadHeight is the height from which the main screen has
	// the masthead: it has rows to spare.
	homeMastheadHeight = 24
)

func (a *App) render() string {
	if a.width == 0 || a.height == 0 {
		return ""
	}

	if a.width < minWidth || a.height < minHeight {
		return ui.Box(ui.Wrap(i18n.T("shell.too_small", "name", Name), a.width), a.width, a.height)
	}

	var top []string

	bar := !a.mastheadOn()
	if bar {
		top = a.titleBar()
	} else {
		top = a.masthead()
	}

	// The keys are always at the foot, under a line of air.
	bottom := []string{"", a.footer()}
	height := a.height - len(top) - len(bottom)

	body := a.body(height)

	// Under the title bar stands one line of air: a body that does not
	// start with one gets it, and a line less to draw in.
	if bar && len(body) > 0 && !blank(body[0]) {
		body = append([]string{""}, a.body(height-1)...)
	}

	lines := make([]string, 0, a.height)
	lines = append(lines, top...)
	lines = append(lines, strings.Split(ui.Box(body, a.width, height), "\n")...)
	lines = append(lines, bottom...)

	return ui.Box(lines, a.width, a.height)
}

// body is what the frame holds in height lines: the help, the open
// screen or the main screen.
func (a *App) body(height int) []string {
	switch {
	case a.help:
		return a.helpLines(height)
	case a.screen != nil:
		return strings.Split(a.screen.View(a.width, height), "\n")
	default:
		return a.homeLines(height)
	}
}

// blank tells a line that shows nothing.
func blank(line string) bool {
	return strings.TrimSpace(ansi.Strip(line)) == ""
}

// mastheadOn tells whether the masthead fits: always on a tall
// terminal, on the main screen from the usual 80 by 24.
func (a *App) mastheadOn() bool {
	if a.width < mastheadWidth {
		return false
	}

	return a.height >= mastheadHeight || (a.screen == nil && a.height >= homeMastheadHeight)
}

// titleBar is the frame's top on a small terminal: the brand, the
// screen's title and status, each part set apart by a dot. All of it
// is in capitals, as the language writes them. Where the dots leave the
// title too little room, the parts are set apart by blanks, as before.
func (a *App) titleBar() []string {
	th := a.theme
	brand := th.Band(" "+th.Upper(Name)+" ", 0)

	var (
		title  string
		rights []string
	)

	if a.screen != nil {
		title = th.Heading(i18n.Text(a.screen.Title()))
	}

	if a.deps.Env.Sandboxed {
		rights = append(rights, th.Label(i18n.T("shell.sandbox"), th.Warn))
	}

	if a.screen != nil && a.screen.Status() != "" {
		rights = append(rights, th.Muted.Render(th.Upper(a.screen.Status())))
	}

	join := func(sep string) (string, string) {
		left, right := brand, ""
		if title != "" {
			left += sep + title
		}

		if len(rights) > 0 {
			right = strings.Join(rights, sep) + " "
		}

		return left, right
	}

	left, right := join(th.Muted.Render(" " + dot + " "))
	if ui.StringWidth(left)+ui.StringWidth(right) >= a.width {
		left, right = join("  ")
	}

	return []string{spread(left, right, a.width)}
}

// dot sets the parts of the title bar and of the masthead apart.
const dot = "·"

// spread puts a at the start of a line of width w and b at its end;
// when both do not fit, a gives way.
func spread(a, b string, w int) string {
	gap := w - ui.StringWidth(a) - ui.StringWidth(b)
	if gap < 1 {
		return ui.Fit(a, max(w-ui.StringWidth(b)-1, 0)) + " " + b
	}

	return a + strings.Repeat(" ", gap) + b
}

// masthead is the tall top: a line of air, then the facts. The keys
// are at the foot, as on every screen.
func (a *App) masthead() []string {
	return append([]string{""}, mastheadLines(a.factLines(), a.width)...)
}

// factLines are the facts of the masthead: labels in one column as
// wide as the widest of them, whatever the language.
func (a *App) factLines() []string {
	th := a.theme
	f := a.look.facts

	home := th.Text.Render("~")
	if a.deps.Env.Sandboxed {
		home += th.Muted.Render(" "+dot+" ") + th.Label(i18n.T("shell.sandbox"), th.Warn)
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
		widest = max(widest, ui.StringWidth(labels[i]))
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

// mastheadLines lays the masthead out: the facts, a line each, after a
// margin of a cell.
func mastheadLines(facts []string, width int) []string {
	out := make([]string, mastheadRows)

	for r := range mastheadRows {
		line := ""
		if r < len(facts) {
			line = facts[r]
		}

		out[r] = " " + ui.Fit(line, max(width-2, 0)) //nolint:mnd // a margin on each side
	}

	return out
}

// mastheadRows is how many lines the masthead has under its line of
// air: one for each fact.
const mastheadRows = 4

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
		keyColumn = max(keyColumn, ui.StringWidth(th.Chip(e.key)))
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
