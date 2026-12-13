package dupes

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/core"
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
	// undoHint tells how copies come back.
	undoHint = "To bring them back: broom undo"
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

	lines := s.wrapped("Finds files that are byte for byte identical. One copy of each always stays "+
		"where it is; the others can be moved to the Trash.", th.Text.Render)
	lines = append([]string{""}, lines...)
	lines = append(lines, "", margin+th.Title.Render("Folders to search"))

	for i, folder := range s.opts.Folders {
		cursor, label := margin, s.show(folder)
		if i == s.cursor {
			cursor, label = th.Accent.Render("▌ "), th.Current.Render(label)
		}

		lines = append(lines, cursor+ui.FitMiddle(label, s.textWidth()))
	}

	if len(s.opts.Folders) == 0 {
		lines = append(lines, margin+th.Muted.Render("none: press a to add one"))
	}

	lines = append(lines, "",
		margin+th.Title.Render("Smallest file ")+" "+sizeLabel(s.opts.MinSize)+
			th.Muted.Render("   - and + change it"),
		"")

	lines = append(lines, s.wrapped("Left out unless you add them: "+LeftOut+".", th.Muted.Render)...)
	lines = append(lines, s.wrapped("Never searched: "+NeverSearched+".", th.Muted.Render)...)
	lines = append(lines, s.wrapped(ReadsFiles, th.Muted.Render)...)

	if n := len(s.deps.Config.Exclude); n > 0 {
		lines = append(lines, margin+th.Muted.Render("Also left out: "+core.Plural(n, "exclusion")+
			" from the configuration."))
	}

	lines = append(lines, "")

	switch {
	case s.typing == typingFolder:
		lines = append(lines, margin+s.input.View())
	case s.problem != "":
		lines = append(lines, s.wrapped(s.problem, th.Warn.Render)...)
	case !s.deps.Config.Enabled(RuleID):
		lines = append(lines, s.wrapped(switchedOff, th.Warn.Render)...)
	}

	return lines
}

// sizeLabel words the smallest file compared.
func sizeLabel(size int64) string {
	if size <= 1 {
		return "any size"
	}

	return core.FormatBytes(size) + " and more"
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
		step = fmt.Sprintf("Step 1 of 3 · listing files: %d seen", p.Files)
	case PhaseSample:
		step = fmt.Sprintf("Step 2 of 3 · comparing samples: %d of %d files of equal size", p.Done, p.Total)
		fraction = ratio(p.Done, p.Total)
	case PhaseRead:
		step = fmt.Sprintf("Step 3 of 3 · reading whole files: %s of %s (%d of %d files)",
			core.FormatBytes(p.Bytes), core.FormatBytes(p.BytesTotal), p.Done, p.Total)
		fraction = ratio(p.Bytes, p.BytesTotal)
	}

	return []string{
		"",
		margin + s.spin.View() + " " + th.Title.Render("Searching") + th.Muted.Render("  nothing is changed on disk"),
		"",
		margin + th.Bar(s.barWidth(), fraction),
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

	lines := []string{"", margin + th.Title.Render("No duplicates found."), ""}
	if s.scanErr != nil {
		lines = []string{"", margin + th.Bad.Render("The search failed: "+s.scanErr.Error()), ""}
	}

	st := s.result.Stats
	lines = append(lines, margin+th.Muted.Render(fmt.Sprintf("%s seen, %d large enough to compare (%s).",
		core.Plural(int(st.Files), "file"), st.Compared, sizeLabel(s.result.Options.MinSize))))

	return append(lines, s.unsearchedLines()...)
}

// unsearchedLines names the folders the search did not enter.
func (s *Screen) unsearchedLines() []string {
	th := s.theme

	var lines []string

	for _, dir := range s.result.Denied {
		lines = append(lines, margin+th.Bad.Render("no access  ")+
			ui.FitMiddle(s.show(dir), s.textWidth()-len("no access  ")))
	}

	for _, u := range s.result.Unsearched {
		lines = append(lines, margin+ui.FitMiddle(s.show(u.Path)+th.Warn.Render("  "+u.Why), s.textWidth()))
	}

	if len(lines) > 0 {
		lines = append([]string{"", margin + th.Title.Render("Not searched")}, lines...)
	}

	if len(s.result.Denied) > 0 {
		lines = append(lines, "")
		lines = append(lines, s.wrapped(core.FullDiskAccessHint, th.Warn.Render)...)
	}

	return lines
}

// totalsLine is the running total of the selection, or the text
// field while it is in use.
func (s *Screen) totalsLine() string {
	th := s.theme

	if s.typing != typingNothing {
		return " " + s.input.View()
	}

	count, frees := s.selection()
	extras, _ := s.result.Totals()

	line := " " + th.Title.Render(fmt.Sprintf("Selected %d of %s", count, plural(extras, "extra copy", "extra copies"))) +
		th.Muted.Render(" · ") + th.Accent.Render("≈ "+core.FormatBytes(frees))

	// One remark fits beside the total: the filter while there is one,
	// otherwise the folders the search was not let into.
	if filter := s.tree.Filter(); filter != "" {
		line += th.Muted.Render("   filter: ") + filter + th.Muted.Render(" (esc clears)")
	} else if n := len(s.result.Denied); n > 0 {
		line += th.Bad.Render("   ! " + core.Plural(n, "folder") + " not searched: no access")
	}

	return line
}

// details describes the row under the cursor in at most rows lines.
func (s *Screen) details(rows int) []string {
	th := s.theme

	var lines []string

	if s.notice != "" {
		lines = append(lines, s.wrapped(s.notice, th.Accent.Render)...)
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
			lines = append(lines, s.wrapped(core.FullDiskAccessHint, th.Warn.Render)...)
		} else {
			lines = append(lines, margin+th.Warn.Render("Not searched: "+data.why+"."))
		}
	default:
		lines = append(lines, s.wrapped("Folders the search did not enter. Copies in them are not known, "+
			"so a file here may have a twin that is not listed.", th.Muted.Render)...)
	}

	return lines
}

// groupDetails lists every copy of a group with its dates, the one
// under the cursor marked, in at most rows lines.
func (s *Screen) groupDetails(g *Group, current *Copy, rows int) []string {
	th := s.theme

	head := fmt.Sprintf("%s of %s · moving the others frees ≈ %s",
		plural(len(g.Copies), "identical copy", "identical copies"), core.FormatBytes(g.Size),
		core.FormatBytes(g.Frees()))

	// Why it is an estimate is said in full where there is room, and
	// on the confirmation and the summary in any case.
	estimate := " (an estimate: APFS clones share blocks)"
	if lipgloss.Width(head+estimate) > s.textWidth() {
		estimate = " (estimate)"
	}

	lines := []string{margin + ui.Fit(th.Title.Render(head)+th.Muted.Render(estimate), s.textWidth())}

	if current != nil {
		lines = append(lines, s.linkLines(g, current)...)
	}

	lines = append(lines, margin+th.Muted.Render("         created     modified    path"))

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
		lines = append(lines, margin+th.Muted.Render(fmt.Sprintf("         and %d more: move the cursor to see them",
			hidden)))
	}

	return lines
}

// linkLines says what there is to know about a copy that has other
// names: moving one name of a file frees nothing.
func (s *Screen) linkLines(g *Group, c *Copy) []string {
	th := s.theme

	if c.Links <= 1 {
		if g.Marked(c) {
			return s.wrapped("It has Finder tags or a comment that the copy that stays does not have, and "+
				"they would go to the Trash with it. It is not selected for you.", th.Warn.Render)
		}

		return nil
	}

	text := fmt.Sprintf("This file has %d names (hard links)", c.Links)

	if len(c.Others) > 0 {
		names := make([]string, 0, len(c.Others))
		for _, other := range c.Others {
			names = append(names, s.show(other))
		}

		text += ", also " + strings.Join(names, ", ")
	}

	if c == g.Keeper() {
		return s.wrapped(text+".", th.Muted.Render)
	}

	return s.wrapped(text+". Moving this one frees nothing while the others exist, so it is not "+
		"selected for you.", th.Warn.Render)
}

// copyLine is one copy in the details: whether it stays, its dates
// and its path.
func (s *Screen) copyLine(g *Group, c *Copy, current bool) string {
	th := s.theme

	mark, role := "  ", th.Muted.Render("extra")
	if current {
		mark = th.Accent.Render("▸ ")
	}

	if c == g.Keeper() {
		role = th.Good.Render(badgeStays)
	}

	prefix := margin + mark + role + "  " + date(c.Born) + "  " + date(c.Modified) + "  "
	path := ui.FitMiddle(s.show(c.Path), s.width-lipgloss.Width(prefix)-1)

	if current {
		path = th.Current.Render(path)
	}

	return prefix + path
}

func date(t time.Time) string {
	if t.IsZero() {
		return "unknown   "
	}

	return t.Format(dateLayout)
}

// viewMenu is the smart selection menu.
func (s *Screen) viewMenu() []string {
	th := s.theme

	lines := []string{"", margin + th.Title.Render("Smart selection"), ""}
	lines = append(lines, s.wrapped("Chooses which copy stays in every group at once, and checks the others. "+
		"Nothing is moved until you confirm.", th.Muted.Render)...)
	lines = append(lines, "")

	for i, st := range strategies() {
		cursor, label := margin, st.label
		if i == s.menuCursor {
			cursor, label = th.Accent.Render("▌ "), th.Current.Render(label)
		}

		lines = append(lines, cursor+label)
	}

	if s.tree.Filter() != "" {
		lines = append(lines, "")
		lines = append(lines, s.wrapped("A filter is active: only the groups and copies it shows are changed.",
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
		margin + th.Title.Render("Move "+plural(total, "extra copy", "extra copies")+" to the Trash") +
			th.Muted.Render(" · ") + th.Accent.Render("≈ "+core.FormatBytes(size)),
	}

	head = append(head, s.wrapped("One copy of each stays where it is. Right before a copy moves, it is "+
		"compared with the one that stays once more, byte for byte.", th.Muted.Render)...)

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
		return append(head, "", margin+th.Muted.Render("Nothing left to move. Press n to go back."))
	}

	tail := []string{
		"",
		margin + th.Key.Render("y") + "  move to the Trash    " + th.Key.Render("n") + th.Muted.Render(" / ") +
			th.Key.Render("esc") + "  go back",
	}

	// Everything that goes is named, between the summary and the keys,
	// below a blank line.
	list := s.confirmList(s.height - len(head) - len(tail) - 1)

	return slices.Concat(head, []string{""}, list, tail)
}

// warnings is what the user should know before saying yes.
func (s *Screen) warnings() []string {
	var warnings []string

	if n := len(s.refused); n > 0 {
		warnings = append(warnings, fmt.Sprintf("%s will be left alone: %s",
			plural(n, "copy", "copies"), refusedReasons(s.refused)))
	}

	if age := s.deps.Env.Now().Sub(s.scanned); age >= staleAfter {
		warnings = append(warnings, fmt.Sprintf(
			"The search is %d minutes old. Go back and press r to search again if anything may have changed.",
			int(age.Minutes())))
	}

	return warnings
}

// confirmList shows the lines that name what goes and what stays,
// and below them a note, in rows lines altogether. When the list
// does not fit, the note tells where in the list the screen is.
func (s *Screen) confirmList(rows int) []string {
	th := s.theme

	note := s.wrapped("Sizes are estimates: APFS clones share blocks. Undo with: broom undo", th.Muted.Render)

	s.listRows = max(rows-len(note), 1)

	if len(s.list) > s.listRows {
		s.listRows = max(rows-1, 1)
		s.listTop = min(max(s.listTop, 0), len(s.list)-s.listRows)

		note = []string{margin + th.Muted.Render(ui.Fit(fmt.Sprintf(
			"Lines %d to %d of %d. Scroll with the arrow keys to see all of them.",
			s.listTop+1, s.listTop+s.listRows, len(s.list)), s.textWidth()))}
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
			prefix := margin + th.Good.Render("stays     ") + strings.Repeat(" ", sizeColumn) + "  "
			lines = append(lines, prefix+ui.FitMiddle(s.show(l.path), s.width-lipgloss.Width(prefix)-1))
		default:
			prefix := margin + th.Warn.Render("to Trash  ") + padLeft(core.FormatBytes(l.size), sizeColumn) + "  "
			lines = append(lines, prefix+ui.FitMiddle(s.show(l.path), s.width-lipgloss.Width(prefix)-1))
		}
	}

	return append(lines, note...)
}

// padLeft right-aligns s in a column of the given width.
func padLeft(text string, width int) string {
	return strings.Repeat(" ", max(width-lipgloss.Width(text), 0)) + text
}

func (s *Screen) viewMoving() []string {
	th := s.theme
	done, total, moved, last := s.moving.snapshot()

	return []string{
		"",
		margin + s.spin.View() + " " + th.Title.Render("Moving to the Trash"),
		"",
		margin + th.Bar(s.barWidth(), ratio(int64(done), int64(total))),
		margin + th.Muted.Render(fmt.Sprintf("%d of %s compared with the one that stays and dealt with",
			done, plural(total, "copy", "copies"))),
		"",
		margin + "Moved so far ≈ " + core.FormatBytes(moved),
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
			margin + th.Bad.Render("Nothing was moved."),
			margin + s.runErr.Error(),
		}
	}

	o := tally(s.results)

	head := th.Good.Render("Done")
	if len(o.left) > 0 || o.canceled > 0 {
		head = th.Warn.Render("Finished with problems")
	}

	lines := []string{
		"",
		margin + head + th.Muted.Render(" · ") +
			th.Accent.Render(plural(o.moved, "copy", "copies")+" moved to the Trash, ≈ "+core.FormatBytes(o.movedSize)),
		"",
	}

	row := func(label string, n int, note string) {
		if n > 0 {
			lines = append(lines, margin+fmt.Sprintf("%-13s %-10s %s", label, plural(n, "copy", "copies"),
				th.Muted.Render(note)))
		}
	}

	row("In the Trash", o.moved, "the space is free once the Trash is emptied")
	row("Skipped", o.skipped, "already gone")
	row("Canceled", o.canceled, "not touched")
	row("Left alone", len(o.left), "still where they were")

	// Leave room for the hints below.
	const reserved = 6

	lines = append(lines, s.leftAlone(o.left, max(s.height-len(lines)-reserved, 1))...)
	lines = append(lines, "")

	if noAccess(o.left) {
		lines = append(lines, s.wrapped(core.FullDiskAccessHint, th.Warn.Render)...)
		lines = append(lines, "")
	}

	if o.moved > 0 {
		lines = append(lines, margin+th.Title.Render(undoHint))
	}

	return append(lines, s.wrapped("Freed space is an estimate: APFS clones share blocks. Log: "+
		s.deps.Env.Tilde(safedelete.LogPath(s.deps.Env)), th.Muted.Render)...)
}

// leftAlone lists the copies that stayed where they were and why, in
// at most room lines.
func (s *Screen) leftAlone(left []safedelete.Result, room int) []string {
	th := s.theme
	lines := make([]string, 0, min(len(left), room))

	for i, r := range left {
		if i == room-1 && len(left) > room {
			return append(lines, margin+th.Muted.Render(fmt.Sprintf("  and %d more, see the log", len(left)-i)))
		}

		why := " · " + safedelete.Explain(r.Err)
		path := ui.FitMiddle(s.show(r.Item.Finding.Path), s.textWidth()-len(margin)-lipgloss.Width(why))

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
