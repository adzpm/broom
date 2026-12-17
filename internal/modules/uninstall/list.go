package uninstall

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// Layout of the list of applications.
const (
	// margin is the left indent of text blocks.
	margin = "  "
	// Widths of the columns after the name.
	versionColumn = 12
	sizeColumn    = 8
	usedColumn    = 10
	// minStatusColumn is the least width of the status column; it
	// widens to the longest status of the language.
	minStatusColumn = 12
	columnGap       = 2
	// minNameColumn is what the name keeps on a narrow terminal.
	minNameColumn = 12
	// detailRows is the height of the pane below the list.
	detailRows = 3
	// fixedRows is everything but the list: the header, two
	// separators, the details and the totals.
	fixedRows = 1 + 1 + detailRows + 1 + 1
	// minListRows is what the list keeps on a low terminal.
	minListRows = 3
	// unknown stands for a value there is none of.
	unknown = "—"
)

// arrange applies the filter and the sort order, and keeps the cursor
// on the application it was on.
func (s *screen) arrange() {
	current := s.current()
	needle := strings.ToLower(strings.TrimSpace(s.filter.Value()))

	s.rows = s.rows[:0]

	for _, a := range s.apps {
		if needle == "" || strings.Contains(strings.ToLower(a.name), needle) ||
			strings.Contains(strings.ToLower(a.id), needle) {
			s.rows = append(s.rows, a)
		}
	}

	slices.SortStableFunc(s.rows, s.less)

	if current != nil {
		s.seek(current.path)
	}

	s.clamp()
}

// less orders two applications by the current sort key. The list
// arrives sorted by name, which breaks every tie.
func (s *screen) less(a, b *app) int {
	switch s.sort {
	case sortSize:
		sizeA, _ := s.sizes.size(a.path)
		sizeB, _ := s.sizes.size(b.path)

		return cmp.Compare(sizeB, sizeA)
	case sortUsed:
		// What was never opened, as far as macOS recorded, comes last:
		// that says less than a date does.
		usedA, okA := s.sizes.lastUsed(a.path)
		usedB, okB := s.sizes.lastUsed(b.path)

		switch {
		case okA && okB:
			return usedA.Compare(usedB)
		case okA:
			return -1
		case okB:
			return 1
		}
	case sortName, sortKeys:
	}

	return 0
}

func (s *screen) current() *app {
	if s.cursor < 0 || s.cursor >= len(s.rows) {
		return nil
	}

	return s.rows[s.cursor]
}

func (s *screen) seek(path string) {
	if i := slices.IndexFunc(s.rows, func(a *app) bool { return a.path == path }); i >= 0 {
		s.cursor = i
	}
}

func (s *screen) move(delta int) {
	s.cursor += delta
	s.clamp()
}

func (s *screen) clamp() {
	rows := s.listRows()

	s.cursor = min(max(s.cursor, 0), max(len(s.rows)-1, 0))

	if s.cursor < s.offset {
		s.offset = s.cursor
	}

	if s.cursor >= s.offset+rows {
		s.offset = s.cursor - rows + 1
	}

	s.offset = max(min(s.offset, len(s.rows)-rows), 0)
	s.band.To(s.cursor - s.offset)
}

// listRows is how many applications fit on screen.
func (s *screen) listRows() int {
	return max(s.height-fixedRows, min(s.height, minListRows), 1)
}

// View renders the screen into width by height.
func (s *screen) View(width, height int) string {
	if s.sub != nil {
		return s.sub.View(width, height)
	}

	s.width, s.height = width, height
	s.clamp()

	th := s.theme

	switch {
	case s.loading:
		return ui.Box([]string{
			"",
			margin + s.spin.View() + " " + th.Heading(i18n.T("uninstall.looking")) +
				th.Muted.Render("  "+i18n.T("flow.nothing_changed")),
		}, width, height)
	case s.err != nil:
		lines := []string{"", margin + th.Label(i18n.T("flow.scan_failed"), th.Bad)}
		for _, l := range ui.Wrap(i18n.Text(s.err.Error()), width-2*len(margin)) {
			lines = append(lines, margin+th.Text.Render(l))
		}

		return ui.Box(lines, width, height)
	case len(s.apps) == 0:
		return ui.Box([]string{
			"", margin + th.Heading(i18n.T("uninstall.none_found")),
			margin + th.Muted.Render(i18n.T("uninstall.press_o")),
		}, width, height)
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

// nameColumn is the width the name gets: what the other columns leave.
func (s *screen) nameColumn() int {
	const gaps = 4

	// A margin at each side: the status ends where the right one starts.
	rest := len(margin) + versionColumn + sizeColumn + usedColumn + s.statusColumn() + gaps*columnGap + len(margin)

	return max(s.width-rest, minNameColumn)
}

func (s *screen) header() string {
	gap := strings.Repeat(" ", columnGap)

	up := s.theme.Upper

	return s.theme.Muted.Render(ui.FitRow(margin+ui.Fit(up(i18n.T("uninstall.col_application")), s.nameColumn())+gap+
		ui.Fit(up(i18n.T("uninstall.col_version")), versionColumn)+gap+
		padLeft(up(i18n.T("uninstall.col_size")), sizeColumn)+gap+
		ui.Fit(up(i18n.T("uninstall.col_last_used")), usedColumn)+gap+
		padLeft(up(i18n.T("uninstall.col_status")), s.statusColumn()), s.width))
}

// statusColumn is the width of the status column, at the right margin:
// as wide as the longest status of the language, so that none is cut.
func (s *screen) statusColumn() int {
	up := s.theme.Upper
	widest := max(minStatusColumn, ui.StringWidth(up(i18n.T("uninstall.col_status"))))

	for _, status := range []string{
		up(i18n.T("uninstall.status_system")), up(i18n.T("uninstall.status_link")),
		up(i18n.T("uninstall.status_config")), up(i18n.T("uninstall.status_running")),
		up(i18n.T("uninstall.status_admin")), up(i18n.T("uninstall.status_locked")),
		i18n.T("uninstall.status_unread"), i18n.T("uninstall.status_app_store"),
	} {
		widest = max(widest, ui.StringWidth(status))
	}

	return widest
}

// row draws one application.
func (s *screen) row(a *app, current bool) string {
	th := s.theme
	gap := strings.Repeat(" ", columnGap)

	name := ui.Fit(a.name, s.nameColumn())
	if !current && !a.openable() {
		name = th.Muted.Render(name)
	}

	size := unknown
	if n, ok := s.sizes.size(a.path); ok {
		size = i18n.Bytes(n)
	} else if !a.link {
		size = "…"
	}

	used := unknown
	if t, ok := s.sizes.lastUsed(a.path); ok {
		// In the time zone of the environment's clock: the user's.
		used = t.In(s.deps.Env.Now().Location()).Format(time.DateOnly)
	}

	// The status stands at the right margin.
	line := margin + name + gap + ui.Fit(cmp.Or(a.version, unknown), versionColumn) + gap +
		padLeft(size, sizeColumn) + gap + ui.Fit(used, usedColumn) + gap + padLeft(s.status(a), s.statusColumn())

	if current {
		return th.Selected(line, s.width)
	}

	return ui.FitRow(line, s.width)
}

// status is the short remark at the end of a row. A word says it; the
// color only repeats it.
func (s *screen) status(a *app) string {
	th := s.theme

	switch a.block {
	case blockSystem:
		return th.Label(i18n.T("uninstall.status_system"), th.Muted)
	case blockLink:
		return th.Label(i18n.T("uninstall.status_link"), th.Muted)
	case blockConfig:
		return th.Label(i18n.T("uninstall.status_config"), th.Muted)
	case blockRunning:
		return th.Label(i18n.T("uninstall.status_running"), th.Warn)
	case blockLocked:
		return th.Label(i18n.T("uninstall.status_admin"), th.Warn)
	case blockFlagged:
		return th.Label(i18n.T("uninstall.status_locked"), th.Warn)
	case blockUnread:
		return th.Warn.Render(i18n.T("uninstall.status_unread"))
	case blockNone:
	}

	if a.store {
		return th.Muted.Render(i18n.T("uninstall.status_app_store"))
	}

	if len(a.casks) > 0 {
		// A token can be long: it gives way to the column.
		return th.Muted.Render(ui.Truncate(i18n.T("uninstall.status_cask", "token", a.casks[0].token),
			s.statusColumn(), "…"))
	}

	return ""
}

// details describes the application under the cursor.
func (s *screen) details() []string {
	th := s.theme

	a := s.current()
	if a == nil {
		return nil
	}

	where := s.deps.Env.Tilde(a.path)
	if a.id != "" {
		where += th.Muted.Render(" · " + a.id)
	}

	remark := i18n.T("uninstall.remark")

	switch {
	case s.notice != "":
		remark = th.Warn.Render(i18n.Text(s.notice))
	case a.block != blockNone:
		remark = th.Warn.Render(i18n.Text(a.reason))
	case a.store:
		remark = i18n.T("uninstall.remark_app_store")
	case len(a.casks) > 0:
		remark = s.caskRemark(a)
	}

	lines := []string{margin + ui.FitMiddle(where, s.width-len(margin)-len(margin))}

	for _, l := range ui.Wrap(remark, s.width-len(margin)-len(margin)) {
		lines = append(lines, margin+l)
	}

	return lines
}

// totals is the line below the list: how many applications, how much
// they take, the sort order; or the filter while it is typed.
func (s *screen) totals() string {
	th := s.theme

	if s.filtering {
		return margin + s.filter.View()
	}

	var total int64

	for _, a := range s.rows {
		n, _ := s.sizes.size(a.path)
		total += n
	}

	line := th.Band(" ≈ "+i18n.Bytes(total)+" ", 0) + "  " +
		th.Label(i18n.N("uninstall.applications", len(s.rows)), th.Title)

	if s.measuring {
		line += th.Muted.Render(" " + i18n.T("uninstall.so_far"))
	}

	line += th.Muted.Render("   " + i18n.T("uninstall.sorted_by", "order", s.sort.String()))

	if filter := strings.TrimSpace(s.filter.Value()); filter != "" {
		line += th.Muted.Render("   "+i18n.T("flow.filter")+" ") + filter + th.Muted.Render(" "+i18n.T("flow.esc_clears"))
	}

	return margin + ui.Fit(line, s.width-len(margin)-len(margin))
}

// padLeft right-aligns s in a column of the given width.
func padLeft(s string, width int) string {
	return strings.Repeat(" ", max(width-ui.StringWidth(s), 0)) + s
}

// caskRemark says of an application of a cask what its screen then
// does with Homebrew's record: it goes with the application; it stays
// because the cask put more in place, with the command that removes
// all of it; or it stays for another reason, which the screen gives.
func (s *screen) caskRemark(a *app) string {
	c := a.casks[0]

	switch {
	case s.deps.Config.Excludes(c.record):
		return i18n.T("uninstall.remark_cask_stays", "token", c.token)
	case recordFate(a, c) == recordGoes:
		return i18n.T("uninstall.remark_cask", "token", c.token)
	case recordFate(a, c) == recordMore && len(a.casks) == 1:
		return i18n.T("uninstall.remark_cask_more", "token", c.token, "command", c.command(false))
	default:
		return i18n.T("uninstall.remark_cask_stays", "token", c.token)
	}
}
