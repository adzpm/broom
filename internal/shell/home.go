package shell

import (
	"fmt"
	"math"
	"strings"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// indent is the left margin of text on the main and help screens.
const indent = "  "

// homeLines draws the main screen into height rows: the introduction,
// the modules, and the configuration in force (what the facts of the
// masthead do not say already). The chosen module is a
// band in the brand gradient two rows high, its description in the
// second; the others take a row each. When that does not fit, the
// introduction goes, and then the list scrolls with the cursor.
func (a *App) homeLines(height int) []string {
	th := a.theme

	lead, note := i18n.T("home.lead"), i18n.T("home.note")

	intro := make([]string, 0, len(a.modules)+1)
	intro = append(intro, "", indent+th.Title.Render(lead)+" "+th.Muted.Render(note), "")

	// The introduction wraps rather than runs off a narrow terminal.
	if ui.StringWidth(intro[1]) > a.width {
		intro = intro[:1]

		for _, l := range ui.Wrap(lead, a.width-len(indent)) {
			intro = append(intro, indent+th.Title.Render(l))
		}

		for _, l := range ui.Wrap(note, a.width-len(indent)) {
			intro = append(intro, indent+th.Muted.Render(l))
		}

		intro = append(intro, "")
	}

	var config []string
	if lines := a.configLines(); len(lines) > 0 {
		config = append([]string{""}, lines...)
	}

	// The chosen module takes two rows, the others one.
	list := len(a.modules) + 1
	if len(intro)+list+len(config) > height {
		intro = intro[:1]
	}

	room := height - len(intro) - len(config)

	return append(append(intro, a.moduleLines(room)...), config...)
}

// moduleLines lists the modules in at most rows rows, scrolling with
// the cursor when they do not all fit.
func (a *App) moduleLines(rows int) []string {
	th := a.theme
	rows = max(rows, 1)
	count := len(a.modules)

	// The chosen module's description takes a row of its own.
	shown := max(rows-1, 1)

	// Keep the cursor on screen, and the screen full.
	a.top = min(a.top, a.cursor)
	a.top = max(a.top, a.cursor-shown+1)
	a.top = max(min(a.top, count-shown), 0)

	end := min(a.top+shown, count)
	lines := make([]string, 0, rows)

	for i := a.top; i < end; i++ {
		info := a.modules[i].Info()
		num := fmt.Sprintf("%02d", i+1)

		var line string

		if i == a.cursor {
			line = a.band(num, i18n.Text(info.Title))
		} else {
			line = indent + th.Faint.Render(num) + "  " + th.Text.Render(i18n.Text(info.Title))
		}

		if more := a.more(i, end); more != "" {
			line = ui.Fit(line, a.width-ui.StringWidth(more)-len(indent)) + " " + th.Muted.Render(more)
		}

		lines = append(lines, line)

		if i == a.cursor && len(lines) < rows {
			lines = append(lines, a.bandUnder(i18n.Text(info.Description)))
		}
	}

	return lines
}

// band draws the chosen module: a band in the brand gradient that
// wipes in from the left when the cursor arrives, with a small
// overshoot, and drifts slowly. The band goes on over the description
// under it (bandUnder). Where colors are off the first cell, the
// margin, is a pointer.
func (a *App) band(num, title string) string {
	text := a.theme.Point(ui.Fit(indent+num+"  "+title+"  ", a.bandWidth()))

	return a.theme.Band(ui.Truncate(text, a.bandReach(), ""), a.drift())
}

// bandUnder is the second row of the chosen module's band: its
// description, under the title, in lighter type.
func (a *App) bandUnder(description string) string {
	text := ui.Fit(bandTitleAt+description, a.bandWidth())

	return a.theme.BandLight(ui.Truncate(text, a.bandReach(), ""), a.drift())
}

// bandTitleAt is how far into the band the title stands: after a
// margin, the number and a gap.
const bandTitleAt = "      "

// bandWidth is the width of the chosen module's band: the screen's,
// as the other lists' bands are.
func (a *App) bandWidth() int {
	return max(a.width, 0)
}

// bandReach is how much of the band the wipe has drawn: all of it,
// once the cursor has arrived. The number always shows.
func (a *App) bandReach() int {
	width := a.bandWidth()

	reach := 1.0
	if a.look.arrived.Running() {
		reach = math.Min(ui.EaseOutBack(a.look.arrived.Progress()), 1)
	}

	return min(max(int(math.Round(reach*float64(width))), len(bandTitleAt)), width)
}

// more says, on the first and the last row of a list that scrolls,
// how many modules are above and below.
func (a *App) more(row, end int) string {
	var parts []string

	if row == a.top && a.top > 0 {
		parts = append(parts, i18n.N("home.more_above", a.top))
	}

	if below := len(a.modules) - end; row == end-1 && below > 0 {
		parts = append(parts, i18n.N("home.more_below", below))
	}

	return strings.Join(parts, "  ")
}

// configLines says which configuration is in force, so that
// exclusions that were not read, or that name nothing, are in plain
// sight before anything is cleaned. Which file it is, or that there is
// none, the facts of the masthead say where they show; then only what
// is wrong with it is said here.
func (a *App) configLines() []string {
	th := a.theme
	cfg := a.deps.Config

	lines := make([]string, 0, 1)

	switch {
	case a.factsOn():
	case cfg.Path == "":
		lines = append(lines, indent+th.Muted.Render(i18n.T("home.config_none")))
	default:
		// The path is long: the line wraps rather than loses its end.
		text := i18n.T("home.config", "path", a.deps.Env.Tilde(cfg.Path),
			"exclusions", i18n.N("home.config_exclusions", len(cfg.Exclude)),
			"rules", i18n.N("home.config_rules_off", cfg.Off()))

		for _, l := range ui.Wrap(text, max(a.width-len(indent), 1)) {
			lines = append(lines, indent+th.Muted.Render(l))
		}
	}

	for _, path := range cfg.Missing() {
		lines = append(lines, indent+th.Warn.Render("! "+i18n.T("home.exclusion_missing", "path", a.deps.Env.Tilde(path))))
	}

	for _, id := range cfg.Absent {
		lines = append(lines, indent+th.Warn.Render("! "+i18n.T("home.rule_absent", "rule", id)))
	}

	// What could not be read of the configuration, in plain sight:
	// each on one line, cut to the width.
	// The file is named above (in the facts, or on the line above):
	// each warning says only what is wrong with it.
	for _, w := range cfg.Warnings() {
		text := strings.TrimPrefix(i18n.Text(w), cfg.Path+": ")
		text = strings.ReplaceAll(text, a.deps.Env.Home+"/", "~/")
		lines = append(lines, indent+th.Warn.Render(ui.Fit("! "+text, max(a.width-len(indent), 1))))
	}

	if cfg.Degraded() {
		lines = append(lines, indent+th.Warn.Render(ui.Fit(i18n.T("home.config_degraded"), max(a.width-len(indent), 1))))
	}

	return lines
}
