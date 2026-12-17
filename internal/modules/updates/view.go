package updates

import (
	"strings"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// Layout of the list, as the uninstaller's list of applications has it.
const (
	// margin is the left indent of text blocks.
	margin = "  "
	// Widths of the two version columns.
	versionColumn = 12
	// minSourceColumn and minStatusColumn are the least widths of those
	// columns; they widen to the longest word of the language.
	minSourceColumn = 9
	minStatusColumn = 10
	columnGap       = 2
	// minNameColumn is what the name keeps on a narrow terminal.
	minNameColumn = 12
	// detailRows is the height of the pane below the list.
	detailRows = 5
	// fixedRows is everything but the list: the header, two
	// separators, the details and the totals.
	fixedRows = 1 + 1 + detailRows + 1 + 1
	// minListRows is what the list keeps on a low terminal.
	minListRows = 3
	// laneWidth is the width of the progress of a check.
	laneWidth = 16
	// none stands for a value there is none of.
	none = "—"
)

// listRows is how many applications fit on screen.
func (s *screen) listRows() int {
	return max(s.height-fixedRows, min(s.height, minListRows), 1)
}

// View renders the screen into width by height.
func (s *screen) View(width, height int) string {
	s.width, s.height = width, height
	s.clamp()

	th := s.theme

	switch {
	case s.report == nil:
		return ui.Box([]string{
			"",
			margin + s.spin.View() + " " + th.Heading(i18n.T("updates.reading")) +
				th.Muted.Render("  "+i18n.T("updates.nothing_online")),
		}, width, height)
	case len(s.report.Entries) == 0:
		return ui.Box([]string{"", margin + th.Heading(i18n.T("updates.none_found"))}, width, height)
	}

	rows := s.listRows()
	lines := make([]string, 0, height)
	lines = append(lines, s.header())

	band := s.offset + s.band.Row(s.cursor-s.offset)

	for i := s.offset; i < len(s.rows) && i < s.offset+rows; i++ {
		lines = append(lines, s.row(s.rows[i], i == band))
	}

	if len(s.rows) == 0 {
		lines = append(lines, margin+th.Muted.Render(i18n.T("tree.nothing_matches")))
	}

	for len(lines) < 1+rows {
		lines = append(lines, "")
	}

	lines = append(lines, th.Line(width))
	lines = append(lines, strings.Split(ui.Box(s.details(), width, detailRows), "\n")...)
	lines = append(lines, th.Line(width), s.totals())

	return ui.Box(lines, width, height)
}

// sourceColumn is as wide as the widest name of a source, or its head.
func (s *screen) sourceColumn() int {
	widest := max(minSourceColumn, ui.StringWidth(s.theme.Upper(i18n.T("updates.col_source"))))

	for _, src := range []Source{SourceHomebrew, SourceSparkle, SourceAppStore} {
		widest = max(widest, ui.StringWidth(sourceName(src)))
	}

	return widest
}

// statusColumn is as wide as the widest status of the language.
func (s *screen) statusColumn() int {
	up := s.theme.Upper
	widest := max(minStatusColumn, ui.StringWidth(up(i18n.T("updates.col_status"))))

	for _, word := range []string{
		i18n.T("updates.status_update"), i18n.T("updates.status_up_to_date"), i18n.T("updates.status_unknown"),
		i18n.T("updates.status_failed"), i18n.T("updates.status_not_checked"), i18n.T("updates.status_insecure"),
		i18n.T("updates.status_none_known"),
	} {
		widest = max(widest, ui.StringWidth(up(word)))
	}

	return widest
}

// nameColumn is the width the name gets: what the other columns leave.
func (s *screen) nameColumn() int {
	const gaps = 4

	rest := len(margin) + 2*versionColumn + s.sourceColumn() + s.statusColumn() + gaps*columnGap + len(margin)

	return max(s.width-rest, minNameColumn)
}

func (s *screen) header() string {
	gap := strings.Repeat(" ", columnGap)
	up := s.theme.Upper

	return s.theme.Muted.Render(ui.FitRow(margin+ui.Fit(up(i18n.T("updates.col_application")), s.nameColumn())+gap+
		ui.Fit(up(i18n.T("updates.col_installed")), versionColumn)+gap+
		ui.Fit(up(i18n.T("updates.col_available")), versionColumn)+gap+
		ui.Fit(up(i18n.T("updates.col_source")), s.sourceColumn())+gap+
		ui.PadLeft(up(i18n.T("updates.col_status")), s.statusColumn()), s.width))
}

// row draws one application.
func (s *screen) row(en *Entry, current bool) string {
	th := s.theme
	gap := strings.Repeat(" ", columnGap)

	name := ui.Fit(printable(en.App.Name), s.nameColumn())
	if !current && en.Status() == StatusUpToDate {
		name = th.Muted.Render(name)
	}

	installed := shownVersion(en.App.Version())

	available := none
	if v := en.Available(); v != "" {
		available = printable(v)
	}

	line := margin + name + gap + ui.Fit(installed, versionColumn) + gap + ui.Fit(available, versionColumn) + gap +
		ui.Fit(sourceName(en.Source()), s.sourceColumn()) + gap + ui.PadLeft(s.badge(en), s.statusColumn())

	if current {
		return th.Selected(line, s.width)
	}

	return ui.FitRow(line, s.width)
}

// badge is the status at the end of a row. A word says it; the color
// only repeats it.
func (s *screen) badge(en *Entry) string {
	th := s.theme
	word := badgeWord(en)

	switch en.Status() {
	case StatusUpdate:
		return th.Label(word, th.Accent)
	case StatusUpToDate:
		return th.Label(word, th.Good)
	case StatusFailed:
		return th.Label(word, th.Warn)
	case StatusNotChecked, StatusUnknown, StatusNoneKnown:
		return th.Label(word, th.Muted)
	default:
		return th.Label(word, th.Muted)
	}
}

// details describes the application under the cursor.
func (s *screen) details() []string {
	th := s.theme
	width := s.width - len(margin) - len(margin)

	en := s.current()
	if en == nil {
		return nil
	}

	var lines []string

	if s.notice != "" {
		for _, l := range ui.Wrap(s.notice, width) {
			lines = append(lines, margin+th.Warn.Render(l))
		}
	}

	for i, text := range explain(s.deps.Env, en, true) {
		if i == 0 {
			lines = append(lines, margin+th.Muted.Render(ui.FitMiddle(text, width)))

			continue
		}

		for _, l := range ui.Wrap(text, width) {
			lines = append(lines, margin+l)
		}
	}

	return lines[:min(len(lines), detailRows)]
}

// totals is the line below the list: how many updates, what a check
// asks or asked, the sort order; or the filter while it is typed.
func (s *screen) totals() string {
	th := s.theme

	if s.filtering {
		return margin + s.filter.View()
	}

	updates := 0

	for _, en := range s.report.Entries {
		if en.Status() == StatusUpdate {
			updates++
		}
	}

	line := th.Band(" "+i18n.N("updates.updates", updates)+" ", 0) + "  "

	r := s.report

	switch {
	case s.checking:
		total := max(s.progress.total.Load(), 1)
		line += th.Lane(laneWidth, float64(s.progress.done.Load())/float64(total))
	case r.Checked && r.Stopped:
		line += th.Muted.Render(i18n.T("updates.stopped"))
	case r.Checked:
		line += th.Muted.Render(i18n.T("updates.asked", "servers", i18n.N("updates.servers", len(r.servers())),
			"seconds", i18n.Decimal(r.Took.Seconds(), 1)))
	case r.Pending() > 0:
		line += th.Muted.Render(i18n.T("updates.would_ask", "servers", i18n.N("updates.servers", len(r.Hosts())),
			"applications", i18n.N("updates.about_applications", r.Pending())))
	default:
		line += th.Muted.Render(i18n.T("updates.nothing_to_ask"))
	}

	line += th.Muted.Render("   " + i18n.T("updates.sorted_by", "order", s.sort.String()))

	if filter := strings.TrimSpace(s.filter.Value()); filter != "" {
		line += th.Muted.Render("   "+i18n.T("flow.filter")+" ") + filter + th.Muted.Render(" "+i18n.T("flow.esc_clears"))
	}

	return margin + ui.Fit(line, s.width-len(margin)-len(margin))
}
