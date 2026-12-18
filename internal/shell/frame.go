package shell

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"github.com/charmbracelet/x/ansi"

	"github.com/adzpm/broom/internal/demo"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// The frame: the masthead on top of every screen, the key hints at
// the foot. The masthead has two parts: its top row (the brand chip at
// the left, the sandbox chip at the right, the open screen's title and
// status between them) and its facts (what the Mac looks like), under
// the top row where there is room for them.

const (
	// factsWidth is the width from which the masthead has its facts.
	factsWidth = 80
	// homeFactsHeight is the height from which the main screen has
	// the facts: it has rows to spare from the usual 80 by 24.
	homeFactsHeight = 24
	// factsHeight is the height from which the other screens have them,
	// where they have them at all (factsOnEveryScreen).
	factsHeight = 30
	// airHeight is the height from which the frame has a row of air
	// over the masthead and under the keys.
	airHeight = 24
	// margin is the margin of the frame at the left and the right, in
	// cells: the chips, the facts and the keys stand in from the edge.
	margin = 2
)

// factsOnEveryScreen says where the masthead has its facts: on the
// main screen only (false), or on every screen that has room for them
// (true). Elsewhere the masthead is its top row alone.
const factsOnEveryScreen = false

func (a *App) render() string {
	if a.width == 0 || a.height == 0 {
		return ""
	}

	if a.width < minWidth || a.height < minHeight {
		return ui.Box(ui.Wrap(i18n.T("shell.too_small", "name", Name), a.width), a.width, a.height)
	}

	top := a.masthead()

	// The keys are at the foot, under a line of air (and over one,
	// where there are rows enough).
	bottom := []string{"", a.footer()}
	if a.airy() {
		bottom = append(bottom, "")
	}

	height := a.height - len(top) - len(bottom)

	body := a.body(height)

	// Under the masthead stands one line of air: a body that does not
	// start with one gets it, and a line less to draw in.
	if len(body) > 0 && !blank(body[0]) {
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

// airy tells whether the terminal has the rows for a line of air over
// the masthead and under the keys: from the usual 24 rows on.
func (a *App) airy() bool {
	return a.height >= airHeight
}

// factsOn tells whether the masthead has its facts: on the main screen
// from the usual 80 by 24, elsewhere on a tall terminal if at all.
func (a *App) factsOn() bool {
	if a.width < factsWidth {
		return false
	}

	if a.screen == nil {
		return a.height >= homeFactsHeight
	}

	return factsOnEveryScreen && a.height >= factsHeight
}

// masthead is the top of every screen: a line of air, its top row,
// and, where there is room, a line of air and the facts.
func (a *App) masthead() []string {
	var lines []string

	if a.airy() {
		lines = append(lines, "")
	}

	lines = append(lines, a.topRow())

	if a.factsOn() {
		lines = append(lines, "")
		lines = append(lines, a.facts()...)
	}

	return lines
}

// topRow is the top row of the masthead: the brand chip at the left,
// the screen's title after it; the sandbox chip at the right, the
// screen's status before it; each part set apart by a dot. All of it
// is in capitals, as the language writes them.
func (a *App) topRow() string {
	th := a.theme

	var title, status string

	if a.screen != nil {
		title = th.Heading(i18n.Text(a.screen.Title()))

		if s := a.screen.Status(); s != "" {
			status = th.Muted.Render(th.Upper(s))
		}
	}

	// A recording (a build with the demo tag, in a sandbox) is drawn as
	// a user sees broom; every other sandbox carries its chip.
	sandbox := ""
	if a.deps.Env.Sandboxed && !demo.Build {
		sandbox = th.Upper(i18n.T("shell.sandbox"))
	}

	return topRow(th, title, status, sandbox, a.width)
}

// rowFit is one way of setting the top row: its margins, what sets
// its parts apart, and whether the sandbox chip has a cell of padding
// at each side as the brand chip has.
type rowFit struct {
	left, right int
	dotted      bool
	padded      bool
}

// rowFits are the ways of setting the top row, the roomiest first:
// where the title does not fit one way, the next way gives it more
// room. The last is the tightest: the brand at the edge, the parts set
// apart by blanks, the sandbox chip without padding.
var rowFits = []rowFit{
	{left: margin, right: margin, dotted: true, padded: true},
	{left: margin, right: margin, padded: true},
	{left: 1, right: 1, padded: true},
	{left: 0, right: 1, padded: true},
	{left: 0, right: 1},
}

// topRow sets the parts of the top row in width cells: the first of
// rowFits that has room for all of them, or, when none has, the last,
// where the title gives way.
func topRow(th ui.Theme, title, status, sandbox string, width int) string {
	brand := th.Band(" "+th.Upper(Name)+" ", 0)

	var line string

	for _, f := range rowFits {
		sep := "  "
		if f.dotted {
			sep = th.Muted.Render(" " + dot + " ")
		}

		left := brand
		if title != "" {
			left += sep + title
		}

		var rights []string

		if status != "" {
			rights = append(rights, status)
		}

		if sandbox != "" {
			chip := sandbox
			if f.padded {
				chip = " " + chip + " "
			}

			rights = append(rights, th.Band(chip, 0))
		}

		// The right margin keeps the chips off the edge: with nothing
		// at the right, the title may have it.
		right, rightMargin := strings.Join(rights, sep), f.right
		if right == "" {
			rightMargin = 0
		}

		inner := width - f.left - rightMargin
		line = strings.Repeat(" ", f.left) + spread(left, right, inner) + strings.Repeat(" ", rightMargin)

		if ui.StringWidth(left)+ui.StringWidth(right) < inner {
			break
		}
	}

	return line
}

// dot sets the parts of the top row and of a fact apart.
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

// facts are the facts of the masthead, a line each, inside the
// margins: labels in one column as wide as the widest of them,
// whatever the language.
func (a *App) facts() []string {
	th := a.theme
	f := a.look.facts

	volume := th.Muted.Render("…")
	if f.loaded && f.size > 0 {
		volume = th.Text.Render(i18n.T("shell.free_of", "free", i18n.Bytes(int64(a.look.disk.Pos)),
			"size", i18n.Bytes(f.size)))
	}

	last := th.Text.Render(i18n.T("shell.last_run_none"))
	if !f.lastRun.IsZero() {
		last = th.Text.Render(ago(a.deps.Env.Now().Sub(f.lastRun)) + " " + dot + " " + f.lastModules)
	}

	pairs := [][2]string{
		{i18n.T("shell.fact_home"), th.Text.Render("~")},
		{i18n.T("shell.fact_volume"), volume},
		{i18n.T("shell.fact_last_run"), last},
		{i18n.T("shell.fact_config"), th.Text.Render(a.configName())},
	}

	labels := make([]string, len(pairs))
	widest := 0

	for i, p := range pairs {
		labels[i] = th.Label(p[0], th.Hot)
		widest = max(widest, ui.StringWidth(labels[i]))
	}

	pad := strings.Repeat(" ", margin)
	out := make([]string, len(pairs))

	for i, p := range pairs {
		out[i] = pad + ui.Fit(ui.PadRight(labels[i], widest+1)+p[1], max(a.width-2*margin, 0))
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
		return strings.Repeat(" ", margin) + th.Chip("?") + th.Muted.Render(" "+i18n.T("shell.or")+" ") + th.Chip("esc") +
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

	return strings.Repeat(" ", margin) + ui.Fit(strings.Join(parts, "  "), max(a.width-2*margin, 0))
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
