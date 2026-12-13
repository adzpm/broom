package uninstall

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/core"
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
	statusColumn  = 20
	columnGap     = 2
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
			margin + s.spin.View() + " " + th.Heading("Looking for applications") +
				th.Muted.Render("  nothing is changed on disk"),
		}, width, height)
	case s.err != nil:
		lines := []string{"", margin + th.Label("The scan failed", th.Bad)}
		for _, l := range ui.Wrap(s.err.Error(), width-2*len(margin)) {
			lines = append(lines, margin+th.Text.Render(l))
		}

		return ui.Box(lines, width, height)
	case len(s.apps) == 0:
		return ui.Box([]string{
			"", margin + th.Heading("No applications found"),
			margin + th.Muted.Render("Press o for what applications that are gone left behind."),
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
		lines = append(lines, margin+th.Muted.Render("Nothing matches."))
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
	rest := len(margin) + versionColumn + sizeColumn + usedColumn + statusColumn + 4*columnGap //nolint:mnd // four gaps

	return max(s.width-rest, minNameColumn)
}

func (s *screen) header() string {
	gap := strings.Repeat(" ", columnGap)

	up := s.theme.Upper

	return s.theme.Muted.Render(ui.Fit(margin+ui.Fit(up("Application"), s.nameColumn())+gap+
		ui.Fit(up("Version"), versionColumn)+gap+padLeft(up("Size"), sizeColumn)+gap+
		ui.Fit(up("Last used"), usedColumn)+gap+up("Status"), s.width))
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
		size = core.FormatBytes(n)
	} else if !a.link {
		size = "…"
	}

	used := unknown
	if t, ok := s.sizes.lastUsed(a.path); ok {
		// In the time zone of the environment's clock: the user's.
		used = t.In(s.deps.Env.Now().Location()).Format(time.DateOnly)
	}

	line := margin + name + gap + ui.Fit(cmp.Or(a.version, unknown), versionColumn) + gap +
		padLeft(size, sizeColumn) + gap + ui.Fit(used, usedColumn) + gap + s.status(a)

	if current {
		return th.Selected(line, s.width)
	}

	return ui.Fit(line, s.width)
}

// status is the short remark at the end of a row. A word says it; the
// color only repeats it.
func (s *screen) status(a *app) string {
	th := s.theme

	switch a.block {
	case blockSystem:
		return th.Label("part of macOS", th.Muted)
	case blockLink:
		return th.Label("a link", th.Muted)
	case blockConfig:
		return th.Label("off in configuration", th.Muted)
	case blockRunning:
		return th.Label("running", th.Warn)
	case blockLocked:
		return th.Label("needs admin rights", th.Warn)
	case blockFlagged:
		return th.Label("locked in Finder", th.Warn)
	case blockUnread:
		return th.Warn.Render("Info.plist not read")
	case blockNone:
	}

	if a.store {
		return th.Muted.Render("App Store")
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

	remark := "Press enter to see what would go to the Trash. Nothing is removed before you confirm."

	switch {
	case s.notice != "":
		remark = th.Warn.Render(s.notice)
	case a.block != blockNone:
		remark = th.Warn.Render(a.reason)
	case a.store:
		remark = "From the App Store, which can install it again. " + remark
	}

	lines := []string{margin + ui.FitMiddle(where, s.width-len(margin))}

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
		return " " + s.filter.View()
	}

	var total int64

	for _, a := range s.rows {
		n, _ := s.sizes.size(a.path)
		total += n
	}

	line := " " + th.Band(" ≈ "+core.FormatBytes(total)+" ", 0) + "  " +
		th.Label(core.Plural(len(s.rows), "application"), th.Title)

	if s.measuring {
		line += th.Muted.Render(" so far")
	}

	line += th.Muted.Render("   sorted by " + s.sort.String())

	if filter := strings.TrimSpace(s.filter.Value()); filter != "" {
		line += th.Muted.Render("   filter: ") + filter + th.Muted.Render(" (esc clears)")
	}

	return line
}

// padLeft right-aligns s in a column of the given width.
func padLeft(s string, width int) string {
	return strings.Repeat(" ", max(width-lipgloss.Width(s), 0)) + s
}
