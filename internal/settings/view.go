package settings

import (
	"slices"
	"strings"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// View draws the screen into exactly width by height cells.
func (s *Screen) View(width, height int) string {
	var lines []string

	switch s.view {
	case viewExclusions:
		lines = s.viewExclusions(width, height)
	case viewRules:
		lines = s.viewRules(width, height)
	case viewMain:
		lines = s.viewMain(width)
	default:
		lines = s.viewMain(width)
	}

	return ui.Box(lines, width, height)
}

// textWidth is the width of wrapped text.
func textWidth(width int) int { return max(width-2*len(margin), 10) } //nolint:mnd // never narrower

func (s *Screen) wrapped(text string, width int, render func(...string) string) []string {
	parts := ui.Wrap(text, textWidth(width))
	out := make([]string, 0, len(parts))

	for _, l := range parts {
		out = append(out, margin+render(l))
	}

	return out
}

// label is the name of a row, in the language in force.
func (s *Screen) label(r row) string {
	switch r.kind {
	case rowLanguage:
		return i18n.T("settings.language")
	case rowMotion:
		return i18n.T("settings.motion")
	case rowExclusions:
		return i18n.T("settings.exclusions")
	case rowRules:
		return i18n.T("settings.rules")
	case rowLimit:
		return i18n.Text(r.setting.Label)
	default:
		return i18n.Text(r.setting.Label)
	}
}

// value is what a row is set to, in words.
func (s *Screen) value(r row) string {
	switch r.kind {
	case rowLanguage:
		if s.cfg.Language == "" {
			return i18n.T("settings.language_auto", "language", i18n.Name(s.autoLanguage()))
		}

		return i18n.Name(s.cfg.Language)
	case rowMotion:
		switch s.cfg.Motion {
		case config.MotionOn:
			return i18n.T("settings.motion_on")
		case config.MotionOff:
			return i18n.T("settings.motion_off")
		default:
			return i18n.T("settings.motion_auto")
		}
	case rowExclusions:
		return i18n.N("settings.exclusions_count", len(s.cfg.Exclude))
	case rowRules:
		on, all := s.ruleCounts()

		return i18n.N("settings.rules_on", on, "all", all)
	case rowLimit:
		return s.limitText(r)
	default:
		return s.limitText(r)
	}
}

// limitText is the value of a limit in words: a size as the language
// writes sizes, an age as it is typed.
func (s *Screen) limitText(r row) string {
	v := s.limitValue(r)
	if n, err := core.ParseSize(v); err == nil && r.setting.Check != nil && looksLikeSize(v) {
		return i18n.Bytes(n)
	}

	return v
}

// looksLikeSize tells a size ("100 MB") from an age ("1y"), which a
// size parser would take for a hundred bytes or fail on.
func looksLikeSize(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))

	return strings.HasSuffix(v, "b") || strings.HasSuffix(v, "k") || strings.HasSuffix(v, "g") ||
		strings.HasSuffix(v, "t") || strings.TrimLeft(v, "0123456789., ") == ""
}

// autoLanguage is the language the system would choose.
func (s *Screen) autoLanguage() string {
	if s.opts.Speak == nil {
		return i18n.Lang()
	}

	return s.opts.Speak("")
}

func (s *Screen) ruleCounts() (int, int) {
	seen := map[string]bool{}
	on := 0

	for _, m := range s.opts.Modules {
		for _, r := range m.Rules(s.env) {
			if seen[r.ID] {
				continue
			}

			seen[r.ID] = true

			if s.cfg.Enabled(r.ID) {
				on++
			}
		}
	}

	return on, len(seen)
}

// hint explains the current row.
func (s *Screen) hint(r row) string {
	switch r.kind {
	case rowLanguage:
		return i18n.T("settings.language_hint")
	case rowMotion:
		return i18n.T("settings.motion_hint")
	case rowExclusions:
		return i18n.T("settings.exclusions_hint")
	case rowRules:
		return i18n.T("settings.rules_hint")
	case rowLimit:
		return s.limitHint(r)
	default:
		return s.limitHint(r)
	}
}

// limitHint explains a limit.
func (s *Screen) limitHint(r row) string {
	if r.module == "" {
		return i18n.T("settings.dupes_hint")
	}

	return i18n.T("settings.limit_hint", "usage", i18n.Text(r.setting.Usage), "default", r.setting.Default)
}

func (s *Screen) viewMain(width int) []string {
	th := s.theme
	lines := []string{"", margin + th.Heading(i18n.T("settings.heading")),
		margin + th.Muted.Render(ui.FitMiddle(i18n.T("settings.saved_in", "path", s.env.Tilde(s.env.ConfigPath())),
			textWidth(width))), ""}

	for _, w := range s.cfg.Warnings() {
		text := strings.ReplaceAll(i18n.Text(w), s.env.Home+"/", "~/")
		lines = append(lines, s.wrapped("! "+text, width, th.Warn.Render)...)
	}

	if len(s.cfg.Problems) > 0 {
		lines = append(lines, "")
	}

	// Labels take the width of the widest, as it is seen: a longer
	// label in another language moves the values, it is not cut.
	labelWidth := 0
	for _, r := range s.rows {
		labelWidth = max(labelWidth, ui.StringWidth(s.label(r))+3) //nolint:mnd // a gap
	}

	labelWidth = min(labelWidth, max(width/2, 20)) //nolint:mnd // the value keeps half the row
	band := s.band.Row(s.cursor)

	for i, r := range s.rows {
		value := s.value(r)

		if i == s.cursor && s.editing != nil {
			// The field ends before the right margin: on a narrow
			// screen it is as wide as the row leaves it.
			s.editing.SetWidth(max(min(inputWidth, textWidth(width)-len(margin)-labelWidth-fieldFrame), 1))

			value = "[" + s.editing.View() + "]"
		} else if (r.kind == rowLanguage || r.kind == rowMotion) && i == s.cursor {
			value = "‹ " + value + " ›"
		}

		line := margin + "  " + ui.Fit(s.label(r), labelWidth) + value

		switch {
		case i == band && s.editing == nil:
			line = th.Selected(line, width)
		case i == s.cursor:
			// The row being edited has no band; its bold label and the
			// field's brackets say where it is.
			line = th.Point(margin + "  " + th.Current.Render(ui.Fit(s.label(r), labelWidth)) + value)
		}

		lines = append(lines, line)
	}

	lines = append(lines, "")
	lines = append(lines, s.wrapped(s.hint(s.current()), width, th.Muted.Render)...)

	return append(lines, s.feedback(width)...)
}

// fieldFrame is what a field takes besides its text: its two brackets
// and the cell of the cursor after the text.
const fieldFrame = 3

// feedback is the line under the screen: why a change was not made.
func (s *Screen) feedback(width int) []string {
	if s.problem == "" {
		return nil
	}

	return append([]string{""}, s.wrapped(s.problem, width, s.theme.Bad.Render)...)
}

func (s *Screen) viewExclusions(width, height int) []string {
	th := s.theme
	lines := []string{"", margin + th.Heading(i18n.T("settings.exclusions")), ""}
	lines = append(lines, s.wrapped(i18n.T("settings.exclusions_hint"), width, th.Muted.Render)...)
	lines = append(lines, "")

	if len(s.cfg.Exclude) == 0 {
		lines = append(lines, margin+th.Muted.Render(i18n.T("settings.no_exclusions")))
	}

	band := s.exBand.Row(s.excluded)

	for i, path := range s.cfg.Exclude {
		room := textWidth(width) - 2 //nolint:mnd // the indent of the list
		text := ui.FitMiddle(core.Visible(s.env.Tilde(path)), room)

		// The badge stands at the right edge; the path gives way to it.
		if slices.Contains(s.cfg.Inherited.Exclude, path) {
			badge := th.Label(i18n.T("settings.badge_old_file"), th.Muted)
			text = ui.PadRight(ui.FitMiddle(core.Visible(s.env.Tilde(path)), room-ui.StringWidth(badge)-2), //nolint:mnd // a gap
				room-ui.StringWidth(badge)) + badge
		}

		line := margin + "  " + text
		if i == band && s.removing == "" {
			line = th.Selected(line, width)
		}

		lines = append(lines, line)
	}

	switch {
	case s.removing != "":
		lines = append(lines, "")
		lines = append(lines, s.wrapped(i18n.T("settings.remove_question",
			"path", core.Visible(s.env.Tilde(s.removing))), width, th.Title.Render)...)
		lines = append(lines, "")
		lines = append(lines, th.Answers(height, ui.Seconds(), margin, i18n.T("settings.answer_stop_protecting"),
			i18n.T("settings.answer_keep"))...)
	case s.editing != nil:
		lines = append(lines, "", margin+th.Title.Render(i18n.T("settings.add_prompt")),
			margin+"["+s.editing.View()+"]")
	}

	return append(lines, s.feedback(width)...)
}

func (s *Screen) viewRules(width, height int) []string {
	th := s.theme
	head := []string{"", margin + th.Heading(i18n.T("settings.rules")), ""}
	head = append(head, s.wrapped(i18n.T("settings.rules_hint"), width, th.Muted.Render)...)
	head = append(head, "")

	foot := s.feedback(width)
	room := max(height-len(head)-len(foot), 1)

	s.rules.SetSize(width, room)

	return append(append(head, strings.Split(s.rules.View(), "\n")...), foot...)
}
