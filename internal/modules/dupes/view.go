package dupes

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

const (
	// margin is the left indent of text blocks.
	margin = "  "
	// detailRows is the height of the details pane below the tree.
	detailRows = 7
	// sizeColumn is the width of a right-aligned size.
	sizeColumn = 8
	// dateLayout is how creation and modification dates are shown.
	dateLayout = "2006-01-02"
)

// View renders the screen into width by height.
func (s *Screen) View(width, height int) string {
	s.width, s.height = width, height

	var lines []string

	switch s.state {
	case stateSetup:
		lines = s.viewSetup()
	case stateSearching:
		lines = s.viewSearching()
	case stateReview:
		lines = s.viewReview()
	case stateConfirm:
		lines = s.viewConfirm()
	case stateMoving:
		lines = s.viewMoving()
	case stateSummary:
		lines = s.viewSummary()
	}

	return ui.Box(lines, width, height)
}

// textWidth is the width left for text between the margins.
func (s *Screen) textWidth() int {
	return s.width - len(margin) - len(margin)
}

func (s *Screen) barWidth() int {
	const widest = 60

	return min(s.textWidth(), widest)
}

// wrapped breaks text into margin-indented lines, styled by render.
func (s *Screen) wrapped(text string, render func(...string) string) []string {
	parts := ui.Wrap(text, s.textWidth())
	lines := make([]string, 0, len(parts))

	for _, l := range parts {
		lines = append(lines, margin+render(l))
	}

	return lines
}

func (s *Screen) viewSetup() []string {
	th := s.theme

	lines := s.wrapped(i18n.T("dupes.intro"), th.Text.Render)
	lines = append([]string{""}, lines...)
	lines = append(lines, "", margin+th.Heading(i18n.T("dupes.folders_to_search")))

	band := s.band.Row(s.cursor)

	for i, folder := range s.opts.Folders {
		line := margin + ui.FitMiddle(s.show(folder), s.textWidth())
		if i == band {
			line = th.Selected(line, s.width)
		}

		lines = append(lines, line)
	}

	if len(s.opts.Folders) == 0 {
		lines = append(lines, margin+th.Muted.Render(i18n.T("dupes.no_folders")))
	}

	lines = append(lines, "",
		margin+th.Title.Render(i18n.T("dupes.smallest_file"))+"  "+sizeLabel(s.opts.MinSize)+
			th.Muted.Render("   "+i18n.T("dupes.change_size")),
		"")

	lines = append(lines, s.wrapped(i18n.T("dupes.left_out", "what", i18n.Text(LeftOut)), th.Muted.Render)...)
	lines = append(lines, s.wrapped(i18n.T("dupes.never_searched", "what", i18n.Text(NeverSearched)), th.Muted.Render)...)
	lines = append(lines, s.wrapped(i18n.Text(ReadsFiles), th.Muted.Render)...)

	if n := len(s.deps.Config.Exclude); n > 0 {
		lines = append(lines, margin+th.Muted.Render(i18n.N("dupes.also_left_out", n)))
	}

	lines = append(lines, "")

	switch {
	case s.typing == typingFolder:
		lines = append(lines, margin+s.input.View())
	case s.problem != "":
		lines = append(lines, s.wrapped(i18n.Text(s.problem), th.Warn.Render)...)
	case !s.deps.Config.Enabled(RuleID):
		lines = append(lines, s.wrapped(i18n.T("dupes.switched_off", "rule", RuleID), th.Warn.Render)...)
	}

	return lines
}

// sizeLabel words the smallest file compared.
func sizeLabel(size int64) string {
	if size <= 1 {
		return i18n.T("dupes.any_size")
	}

	return i18n.T("dupes.and_more", "size", i18n.Bytes(size))
}

func (s *Screen) viewSearching() []string {
	th := s.theme
	p := s.progress.snapshot()

	var (
		fraction float64
		step     string
	)

	switch p.Phase {
	case PhaseList:
		step = i18n.N("dupes.step_list", p.Files)
	case PhaseSample:
		step = i18n.N("dupes.step_sample", p.Total, "done", p.Done)
		fraction = ratio(p.Done, p.Total)
	case PhaseRead:
		step = i18n.N("dupes.step_read", p.Total, "done", p.Done, "bytes", i18n.Bytes(p.Bytes),
			"bytes_total", i18n.Bytes(p.BytesTotal))
		fraction = ratio(p.Bytes, p.BytesTotal)
	}

	return []string{
		"",
		margin + s.spin.View() + " " + th.Heading(i18n.T("dupes.searching")) +
			th.Muted.Render("   "+i18n.T("flow.nothing_changed")),
		"",
		margin + th.Lane(s.barWidth(), fraction),
		margin + ui.Fit(step, s.textWidth()),
		"",
		margin + th.Muted.Render(ui.FitMiddle(s.show(p.Current), s.textWidth())),
	}
}

func ratio(done, total int64) float64 {
	if total <= 0 {
		return 0
	}

	return float64(done) / float64(total)
}

func (s *Screen) viewReview() []string {
	th := s.theme

	switch {
	case s.menu:
		return s.viewMenu()
	case len(s.result.Groups) == 0:
		return s.viewNothing()
	}

	// Two separators and the totals line are fixed; the tree and the
	// details share the rest, the tree first.
	const (
		fixedRows = 3
		minTree   = 3
	)

	avail := max(s.height-fixedRows, 1)
	treeHeight := max(avail-detailRows, min(avail, minTree))
	detailHeight := avail - treeHeight

	s.relabel(s.width)
	s.tree.SetSize(s.width, treeHeight)

	lines := strings.Split(s.tree.View(), "\n")
	lines = append(lines, th.Line(s.width))

	if detailHeight > 0 {
		lines = append(lines, strings.Split(ui.Box(s.details(detailHeight), s.width, detailHeight), "\n")...)
	}

	return append(lines, th.Line(s.width), s.totalsLine())
}

// viewNothing is the review of a search that found no duplicates.
func (s *Screen) viewNothing() []string {
	th := s.theme

	lines := []string{"", margin + th.Heading(i18n.T("dupes.none_found")), ""}
	if s.scanErr != nil {
		lines = []string{
			"", margin + th.Label(i18n.T("dupes.search_failed"), th.Bad) + " " +
				th.Text.Render(i18n.Text(s.scanErr.Error())), "",
		}
	}

	st := s.result.Stats
	lines = append(lines, margin+th.Muted.Render(i18n.N("dupes.seen", st.Files, "compared", st.Compared,
		"size", sizeLabel(s.result.Options.MinSize))))

	return append(lines, s.unsearchedLines()...)
}

// unsearchedLines names the folders the search did not enter.
func (s *Screen) unsearchedLines() []string {
	th := s.theme

	var lines []string

	for _, dir := range s.result.Denied {
		mark := i18n.T("dupes.no_access") + "  "
		lines = append(lines, margin+th.Bad.Render(mark)+
			ui.FitMiddle(s.show(dir), s.textWidth()-ui.StringWidth(mark)))
	}

	for _, u := range s.result.Unsearched {
		lines = append(lines, margin+ui.FitMiddle(s.show(u.Path)+th.Warn.Render("  "+i18n.Text(u.Why)), s.textWidth()))
	}

	if len(lines) > 0 {
		lines = append([]string{"", margin + th.Heading(i18n.T("dupes.not_searched"))}, lines...)
	}

	if len(s.result.Denied) > 0 {
		lines = append(lines, "")
		lines = append(lines, s.wrapped(i18n.Text(core.FullDiskAccessHint), th.Warn.Render)...)
	}

	return lines
}

// totalsLine is the running total of the selection, or the text
// field while it is in use.
func (s *Screen) totalsLine() string {
	th := s.theme

	if s.typing != typingNothing {
		return margin + s.input.View()
	}

	count, frees := s.selection()
	extras, _ := s.result.Totals()

	line := th.Band(" ≈ "+i18n.Bytes(frees)+" ", 0) + "  " +
		th.Label(i18n.N("dupes.selected_of", extras, "checked", count), th.Title)

	// One remark fits beside the total: the filter while there is one,
	// otherwise the folders the search was not let into.
	if filter := s.tree.Filter(); filter != "" {
		line += th.Muted.Render("   "+i18n.T("flow.filter")+" ") + filter + th.Muted.Render(" "+i18n.T("flow.esc_clears"))
	} else if n := len(s.result.Denied); n > 0 {
		line += th.Bad.Render("   ! " + i18n.N("dupes.folders_no_access", n))
	}

	return margin + ui.Fit(line, s.textWidth())
}

// details describes the row under the cursor in at most rows lines.
func (s *Screen) details(rows int) []string {
	th := s.theme

	var lines []string

	if s.notice != "" {
		lines = append(lines, s.wrapped(i18n.Text(s.notice), th.Accent.Render)...)
	}

	n := s.tree.Current()
	if n == nil {
		return lines
	}

	switch data := n.Data.(type) {
	case *Group:
		lines = append(lines, s.groupDetails(data, nil, rows-len(lines))...)
	case *Copy:
		lines = append(lines, s.groupDetails(s.owner[data], data, rows-len(lines))...)
	case *unsearched:
		lines = append(lines, margin+th.Title.Render(s.show(data.path)))

		if data.denied {
			lines = append(lines, s.wrapped(i18n.Text(core.FullDiskAccessHint), th.Warn.Render)...)
		} else {
			lines = append(lines, margin+th.Warn.Render(i18n.T("dupes.not_searched_why", "why", i18n.Text(data.why))))
		}
	default:
		lines = append(lines, s.wrapped(i18n.T("dupes.not_searched_hint"), th.Muted.Render)...)
	}

	return lines
}

// groupDetails lists every copy of a group with its dates, the one
// under the cursor marked, in at most rows lines.
func (s *Screen) groupDetails(g *Group, current *Copy, rows int) []string {
	th := s.theme

	head := i18n.N("dupes.group_head", len(g.Copies), "size", i18n.Bytes(g.Size), "frees", i18n.Bytes(g.Frees()))

	// Why it is an estimate is said in full where there is room, and
	// on the confirmation and the summary in any case.
	estimate := " " + i18n.T("dupes.estimate_long")
	if ui.StringWidth(head+estimate) > s.textWidth() {
		estimate = " " + i18n.T("dupes.estimate_short")
	}

	lines := []string{margin + ui.Fit(th.Title.Render(head)+th.Muted.Render(estimate), s.textWidth())}

	if current != nil {
		lines = append(lines, s.linkLines(g, current)...)
	}

	lines = append(lines, margin+th.Muted.Render(strings.Repeat(" ", roleWidth()+copyIndent)+
		ui.PadRight(i18n.T("dupes.col_created"), dateWidth+dateGap)+
		ui.PadRight(i18n.T("dupes.col_modified"), dateWidth+dateGap)+i18n.T("dupes.col_path")))

	// When the copies do not all fit, the window follows the cursor.
	room := max(rows-len(lines), 1)
	first := 0

	if len(g.Copies) > room {
		room--
		first = min(max(slices.Index(g.Copies, current)-room/2, 0), len(g.Copies)-room)
	}

	last := min(first+room, len(g.Copies))

	for _, c := range g.Copies[first:last] {
		lines = append(lines, s.copyLine(g, c, c == current))
	}

	if hidden := len(g.Copies) - (last - first); hidden > 0 {
		lines = append(lines, margin+th.Muted.Render(strings.Repeat(" ", roleWidth()+copyIndent)+
			i18n.N("dupes.more_copies", hidden)))
	}

	return lines
}

// linkLines says what there is to know about a copy that has other
// names: moving one name of a file frees nothing.
func (s *Screen) linkLines(g *Group, c *Copy) []string {
	th := s.theme

	if c.Links <= 1 {
		if g.Marked(c) {
			return s.wrapped(i18n.T("dupes.marked"), th.Warn.Render)
		}

		return nil
	}

	text := i18n.N("dupes.links", c.Links)

	if len(c.Others) > 0 {
		names := make([]string, 0, len(c.Others))
		for _, other := range c.Others {
			names = append(names, s.show(other))
		}

		text = i18n.N("dupes.links_also", c.Links, "names", strings.Join(names, ", "))
	}

	if c == g.Keeper() {
		return s.wrapped(i18n.T("dupes.sentence", "text", text), th.Muted.Render)
	}

	return s.wrapped(i18n.T("dupes.links_frees_nothing", "text", text), th.Warn.Render)
}

// copyLine is one copy in the details: whether it stays, its dates
// and its path.
func (s *Screen) copyLine(g *Group, c *Copy, current bool) string {
	th := s.theme

	mark, role := "  ", th.Muted.Render(ui.PadRight(i18n.T("dupes.role_extra"), roleWidth()))
	if current {
		mark = th.Accent.Render("▸ ")
	}

	if c == g.Keeper() {
		role = th.Good.Render(ui.PadRight(i18n.Text(badgeStays), roleWidth()))
	}

	prefix := margin + mark + role + "  " + date(c.Born) + "  " + date(c.Modified) + "  "
	path := ui.FitMiddle(s.show(c.Path), s.width-ui.StringWidth(prefix)-len(margin))

	if current {
		path = th.Current.Render(path)
	}

	return prefix + path
}

func date(t time.Time) string {
	if t.IsZero() {
		return ui.PadRight(i18n.T("dupes.date_unknown"), dateWidth)
	}

	return t.Format(dateLayout)
}

// viewMenu is the smart selection menu.
func (s *Screen) viewMenu() []string {
	th := s.theme

	lines := []string{"", margin + th.Heading(i18n.T("dupes.smart_heading")), ""}
	lines = append(lines, s.wrapped(i18n.T("dupes.smart_intro"), th.Muted.Render)...)
	lines = append(lines, "")

	for i, st := range strategies() {
		line := margin + st.label
		if i == s.menuCursor {
			line = th.Selected(line, s.width)
		}

		lines = append(lines, line)
	}

	if s.tree.Filter() != "" {
		lines = append(lines, "")
		lines = append(lines, s.wrapped(i18n.T("dupes.smart_filter"),
			th.Warn.Render)...)
	}

	return lines
}

// confirmLine is one line of the list on the confirmation screen.
type confirmLine struct {
	// stays is set for the copy that stays; the lines after it, up to
	// the next blank one, are the copies of its group that go.
	stays bool
	blank bool
	path  string
	size  int64
}

// confirmLines names, group by group, the copy that stays and the
// copies that go.
func (s *Screen) confirmLines(picks []pick) []confirmLine {
	var (
		lines []confirmLine
		last  *Group
	)

	for _, p := range picks {
		if p.group != last {
			if last != nil {
				lines = append(lines, confirmLine{blank: true})
			}

			lines = append(lines, confirmLine{stays: true, path: p.keeper.Path})
			last = p.group
		}

		lines = append(lines, confirmLine{path: p.extra.Path, size: p.extra.Frees()})
	}

	return lines
}

// staleAfter is the age from which the confirmation says that the
// search is old.
const staleAfter = 10 * time.Minute

// warnMark starts a warning line.
const warnMark = "! "

func (s *Screen) viewConfirm() []string {
	th := s.theme
	total := len(s.removal.items)

	var size int64
	for _, it := range s.removal.items {
		size += it.Finding.Size
	}

	head := []string{
		"",
		margin + th.Heading(i18n.N("dupes.confirm_heading", total)) +
			th.Muted.Render(" · ") + th.Accent.Render("≈ "+i18n.Bytes(size)),
	}

	head = append(head, s.wrapped(i18n.T("dupes.confirm_intro"), th.Muted.Render)...)

	for _, warning := range s.warnings() {
		for i, l := range ui.Wrap(warning, s.textWidth()-len(warnMark)) {
			prefix := strings.Repeat(" ", len(warnMark))
			if i == 0 {
				prefix = warnMark
			}

			head = append(head, margin+th.Warn.Render(prefix+l))
		}
	}

	if total == 0 {
		return append(head, "", margin+th.Muted.Render(i18n.T("dupes.nothing_left")))
	}

	tail := append([]string{""}, th.Answers(s.height, ui.Seconds(), margin, i18n.T("dupes.answer_move"),
		i18n.T("flow.answer_back"))...)

	// Everything that goes is named, between the summary and the keys,
	// below a blank line.
	list := s.confirmList(s.height - len(head) - len(tail) - 1)

	return slices.Concat(head, []string{""}, list, tail)
}

// warnings is what the user should know before saying yes.
func (s *Screen) warnings() []string {
	var warnings []string

	if n := len(s.refused); n > 0 {
		warnings = append(warnings, i18n.N("dupes.left_alone", n, "reasons", refusedReasons(s.refused)))
	}

	if age := s.deps.Env.Now().Sub(s.scanned); age >= staleAfter {
		warnings = append(warnings, i18n.N("dupes.stale", int(age.Minutes())))
	}

	return warnings
}

// confirmList shows the lines that name what goes and what stays,
// and below them a note, in rows lines altogether. When the list
// does not fit, the note tells where in the list the screen is.
func (s *Screen) confirmList(rows int) []string {
	th := s.theme

	note := s.wrapped(i18n.T("dupes.confirm_note"), th.Muted.Render)

	s.listRows = max(rows-len(note), 1)

	if len(s.list) > s.listRows {
		s.listRows = max(rows-1, 1)
		s.listTop = min(max(s.listTop, 0), len(s.list)-s.listRows)

		note = []string{margin + th.Muted.Render(ui.Fit(i18n.T("dupes.lines_of",
			"from", s.listTop+1, "to", s.listTop+s.listRows, "total", len(s.list)), s.textWidth()))}
	} else {
		s.listTop = 0
	}

	end := min(s.listTop+s.listRows, len(s.list))
	lines := make([]string, 0, s.listRows+len(note))

	for _, l := range s.list[s.listTop:end] {
		switch {
		case l.blank:
			lines = append(lines, "")
		case l.stays:
			prefix := margin + th.Good.Render(ui.PadRight(i18n.Text(badgeStays), markWidth())) +
				strings.Repeat(" ", sizeColumn) + "  "
			lines = append(lines, prefix+ui.FitMiddle(s.show(l.path), s.width-ui.StringWidth(prefix)-len(margin)))
		default:
			prefix := margin + th.Warn.Render(ui.PadRight(i18n.T("flow.to_trash"), markWidth())) +
				padLeft(i18n.Bytes(l.size), sizeColumn) + "  "
			lines = append(lines, prefix+ui.FitMiddle(s.show(l.path), s.width-ui.StringWidth(prefix)-len(margin)))
		}
	}

	return append(lines, note...)
}

// The columns of the copies of a group: a date in dateLayout and the
// gap after it, and what comes before the role (the margin's mark and
// the gap after the role).
const (
	dateWidth  = 10
	dateGap    = 2
	copyIndent = 4
)

// roleWidth is the width of the column that says whether a copy stays,
// as wide as the wider of the two words in the language in force.
func roleWidth() int {
	return max(ui.StringWidth(i18n.T("dupes.role_extra")), ui.StringWidth(i18n.Text(badgeStays)))
}

// markWidth is the width of the mark before a line of the
// confirmation: it stays, or it goes to the Trash.
func markWidth() int {
	return max(ui.StringWidth(i18n.T("flow.to_trash")), ui.StringWidth(i18n.Text(badgeStays))) + 2 //nolint:mnd // a gap
}

// padLeft right-aligns s in a column of the given width.
func padLeft(text string, width int) string {
	return strings.Repeat(" ", max(width-ui.StringWidth(text), 0)) + text
}

func (s *Screen) viewMoving() []string {
	th := s.theme
	done, total, moved, last := s.moving.snapshot()

	return []string{
		"",
		margin + s.spin.View() + " " + th.Heading(i18n.T("dupes.moving")),
		"",
		margin + th.Lane(s.barWidth(), ratio(int64(done), int64(total))),
		margin + th.Muted.Render(i18n.N("dupes.moving_progress", total, "done", done)),
		"",
		margin + i18n.T("dupes.moved_so_far", "size", i18n.Bytes(moved)),
		margin + th.Muted.Render(ui.FitMiddle(s.show(last), s.textWidth())),
	}
}

// outcome counts the results of a run.
type outcome struct {
	moved             int
	movedSize         int64
	skipped, canceled int
	left              []safedelete.Result
}

func tally(results []safedelete.Result) outcome {
	var o outcome

	for _, r := range results {
		switch r.Outcome {
		case safedelete.OutcomeTrashed, safedelete.OutcomeRemoved:
			o.moved++
			o.movedSize += r.Freed
		case safedelete.OutcomeSkipped:
			o.skipped++
		case safedelete.OutcomeCanceled:
			o.canceled++
		case safedelete.OutcomeFailed, safedelete.OutcomeRefused:
			o.left = append(o.left, r)
		}
	}

	return o
}

func (s *Screen) viewSummary() []string {
	th := s.theme

	if s.runErr != nil {
		return []string{
			"",
			margin + th.Label(i18n.T("dupes.nothing_moved"), th.Bad),
			margin + i18n.Text(s.runErr.Error()),
		}
	}

	o := tally(s.results)

	head := th.Heading(i18n.T("flow.done"))
	if len(o.left) > 0 || o.canceled > 0 {
		head = th.Label(i18n.T("flow.done_with_problems"), th.Warn)
	}

	lines := []string{
		"",
		margin + head + th.Muted.Render(" · ") +
			th.Accent.Render(i18n.N("dupes.moved", o.moved, "size", i18n.Bytes(o.movedSize))),
		"",
	}

	const labelColumn, countColumn = 13, 10

	row := func(label string, n int, note string) {
		if n > 0 {
			// The columns are padded by width as it is seen.
			lines = append(lines, margin+ui.PadRight(label, labelColumn)+" "+
				ui.PadRight(i18n.N("dupes.copies", n), countColumn)+" "+th.Muted.Render(note))
		}
	}

	row(i18n.T("dupes.in_the_trash"), o.moved, i18n.T("dupes.in_the_trash_note"))
	row(i18n.T("flow.outcome_skipped"), o.skipped, i18n.T("flow.outcome_skipped_note"))
	row(i18n.T("flow.outcome_canceled"), o.canceled, i18n.T("flow.outcome_canceled_note"))
	row(i18n.T("dupes.left_alone_label"), len(o.left), i18n.T("dupes.left_alone_note"))

	// Leave room for the hints below.
	const reserved = 6

	lines = append(lines, s.leftAlone(o.left, max(s.height-len(lines)-reserved, 1))...)
	lines = append(lines, "")

	if noAccess(o.left) {
		lines = append(lines, s.wrapped(i18n.Text(core.FullDiskAccessHint), th.Warn.Render)...)
		lines = append(lines, "")
	}

	if o.moved > 0 {
		lines = append(lines, margin+th.Title.Render(i18n.T("dupes.undo_hint")))
	}

	return append(lines, s.wrapped(i18n.T("dupes.freed_estimate", "log",
		s.deps.Env.Tilde(safedelete.LogPath(s.deps.Env))), th.Muted.Render)...)
}

// leftAlone lists the copies that stayed where they were and why, in
// at most room lines.
func (s *Screen) leftAlone(left []safedelete.Result, room int) []string {
	th := s.theme
	lines := make([]string, 0, min(len(left), room))

	for i, r := range left {
		if i == room-1 && len(left) > room {
			return append(lines, margin+th.Muted.Render("  "+i18n.N("flow.more_see_log", len(left)-i)))
		}

		why := " · " + ui.Explain(r.Err)
		path := ui.FitMiddle(s.show(r.Item.Finding.Path), s.textWidth()-len(margin)-ui.StringWidth(why))

		lines = append(lines, margin+margin+th.Bad.Render(path)+th.Muted.Render(why))
	}

	return lines
}

// noAccess reports whether any copy stayed for lack of access.
func noAccess(results []safedelete.Result) bool {
	for _, r := range results {
		if errors.Is(r.Err, safedelete.ErrNoAccess) {
			return true
		}
	}

	return false
}
