package diskusage

import (
	"path/filepath"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

const (
	// margin is the margin of the screen, at the left and the right.
	margin = "  "
	// sizeColumn fits "≥ 999.9 GB".
	sizeColumn = 10
	// percentColumn fits "100.0%".
	percentColumn = 6
	// The bar takes a fifth of the width, within bounds.
	minBar, maxBar = 6, 30
	// headRows are the breadcrumb, the totals and a separator.
	headRows = 3
	// footRows are a separator, the message line and two volume lines.
	footRows = 4
	// messageRows is the most a message may take, the APFS note's line
	// included.
	messageRows = 2
)

// View renders the screen into width by height.
func (s *Screen) View(width, height int) string {
	s.width, s.height = width, height

	if s.snaps != nil {
		return s.snaps.View(width, height)
	}

	if s.child != nil {
		return s.child.View(width, height)
	}

	var lines []string

	switch s.state {
	case statePick:
		lines = s.viewPick()
	case stateScanning:
		lines = s.viewScanning()
	case stateBrowse:
		lines = s.viewBrowse()
	case stateVolume:
		lines = s.viewVolume()
	}

	return ui.Box(lines, width, height)
}

func (s *Screen) textWidth() int { return max(s.width-len(margin)-len(margin), 1) }

func (s *Screen) viewPick() []string {
	th := s.theme
	lines := []string{"", margin + th.Heading(i18n.T("diskusage.choose")), ""}

	if s.scanErr != nil {
		for _, l := range ui.Wrap(i18n.T("diskusage.could_not_measure", "error", i18n.Text(s.scanErr.Error())),
			s.textWidth()) {
			lines = append(lines, margin+th.Bad.Render(l))
		}

		lines = append(lines, "")
	}

	band := s.pickBand.Row(s.pick)

	for i, p := range s.places {
		where := s.deps.Env.Tilde(p.Path)
		if vol, err := VolumeOf(p.Path); err == nil {
			where += "  ·  " + i18n.T("diskusage.available_of", "available", i18n.Bytes(vol.Available),
				"capacity", i18n.Bytes(vol.Capacity))
		}

		// A place's own lines end before the right margin; only the
		// band of the chosen one runs to the edge.
		title := margin + ui.Fit(th.Title.Render(i18n.Text(p.Title))+th.Muted.Render("  "+where), s.textWidth())
		if i == band {
			title = th.Selected(title, s.width)
		}

		lines = append(lines, title)

		for _, l := range ui.Wrap(i18n.Text(p.Note), max(s.textWidth()-len(margin), 1)) {
			lines = append(lines, margin+margin+th.Muted.Render(l))
		}

		lines = append(lines, "")
	}

	return lines
}

func (s *Screen) viewScanning() []string {
	th := s.theme
	p := s.progress

	what := s.deps.Env.Tilde(s.place.Path)
	if s.again != nil && s.res != nil {
		what = s.deps.Env.Tilde(s.again.Path(s.res.Path))
	}

	elapsed := s.deps.Env.Now().Sub(s.started)

	lines := []string{
		"",
		margin + s.spin.View() + " " + th.Heading(i18n.T("diskusage.measuring")) + " " +
			ui.FitMiddle(what, s.textWidth()-ui.StringWidth(s.spin.View()+" "+th.Upper(i18n.T("diskusage.measuring"))+" ")),
		margin + th.Muted.Render(i18n.T("flow.nothing_changed")),
		"",
		margin + i18n.N("diskusage.entries_so_far", p.Entries(), "size", i18n.Bytes(p.Bytes()), "time", seconds(elapsed)),
		margin + th.Muted.Render(ui.FitMiddle(s.deps.Env.Tilde(p.Current()), s.textWidth())),
		"",
		margin + th.Chip("esc") + th.Muted.Render(" "+i18n.T("flow.stops")),
	}

	return lines
}

func (s *Screen) viewBrowse() []string {
	th := s.theme
	d := s.dir

	lines := []string{
		margin + s.breadcrumb(s.textWidth()),
		margin + ui.Fit(th.Band(" "+sizeText(d.Size, d.Unread > 0)+" ", 0)+
			th.Muted.Render(" · "+i18n.T("diskusage.sorted_by", "items", items(d.Items), "order", s.order.String())),
			s.textWidth()),
		th.Line(s.width),
	}

	s.rows = max(s.height-headRows-footRows, 1)

	s.scroll()
	band := s.top + s.band.Row(s.cursor-s.top)

	if len(s.list) == 0 {
		lines = append(lines, margin+th.Muted.Render(i18n.T("diskusage.empty")))
	}

	for i := s.top; i < min(s.top+s.rows, len(s.list)); i++ {
		lines = append(lines, s.renderRow(s.list[i], i == band, d.Size))
	}

	for len(lines) < headRows+s.rows {
		lines = append(lines, "")
	}

	return append(append(lines, th.Line(s.width)), s.footer()...)
}

// footer is the message line and the two volume lines. A message too
// long for its line takes the place of the note under the volume.
func (s *Screen) footer() []string {
	message := s.messageLines()
	if len(message) > 1 {
		return []string{message[0], message[1], s.volumeLine()}
	}

	return []string{message[0], s.volumeLine(), s.noteLine()}
}

// breadcrumb shows where in the measured tree the view is.
func (s *Screen) breadcrumb(width int) string {
	th := s.theme

	var names []string

	for n := s.dir; n.Parent != nil; n = n.Parent {
		names = append(names, n.Name)
	}

	parts := []string{s.deps.Env.Tilde(s.res.Path)}
	for _, name := range slices.Backward(names) {
		parts = append(parts, name)
	}

	sep := th.Muted.Render(" › ")
	line := strings.Join(parts, " › ")

	// Too long: keep the beginning and the end, where the folder is.
	return th.Title.Render(strings.ReplaceAll(ui.FitMiddle(line, width), " › ", sep))
}

func (s *Screen) barWidth() int {
	const share = 5

	return min(max(s.width/share, minBar), maxBar)
}

func (s *Screen) renderRow(r Row, current bool, total int64) string {
	th := s.theme

	size := rowSize(r)
	bar := th.Bar(s.barWidth(), 0)

	if r.Dir == nil || r.Dir.Flags&(flagMount|flagAlias) == 0 {
		if total > 0 {
			bar = th.Bar(s.barWidth(), float64(r.Size)/float64(total))
		}
	}

	pct := ""
	if size != notCounted && size != i18n.T("diskusage.unknown_size") {
		pct = percent(r.Size, total)
	}

	name := r.Name
	if r.Dir != nil {
		name += "/"
	}

	mark := rowMark(r)
	if mark == "" && s.excluded(r) {
		mark = i18n.T("diskusage.excluded")
	}

	left := margin + padLeft(size, sizeColumn) + "  " + padLeft(pct, percentColumn) + "  " + bar + "  "

	room := s.width - ui.StringWidth(left) - len(margin)

	// The mark stands at the right margin; the name gives way to it,
	// and a mark too long for the row keeps its beginning and its end.
	if mark != "" {
		mark = "  " + ui.FitMiddle("["+mark+"]", max(room-minLabel, 1))
		room -= ui.StringWidth(mark)
	}

	label := ui.PadRight(ui.FitMiddle(name, max(room, 1)), room)

	if current {
		return th.Selected(left+label+mark, s.width)
	}

	if mark != "" {
		mark = s.markStyle(r).Render(mark)
	}

	return left + label + mark
}

// minLabel is what the name of a row keeps beside a long mark.
const minLabel = 8

func (s *Screen) markStyle(r Row) lipgloss.Style {
	switch {
	case r.Dir != nil && r.Dir.Flags&flagDenied != 0, r.File != nil && r.File.Flags&fileUnread != 0:
		return s.theme.Bad
	case r.Dir != nil && r.Dir.Unread > 0:
		return s.theme.Warn
	default:
		return s.theme.Muted
	}
}

// excluded reports whether the configuration excludes the entry.
func (s *Screen) excluded(r Row) bool {
	if len(s.deps.Config.Exclude) == 0 {
		return false
	}

	return s.deps.Config.Excludes(filepath.Join(s.dir.Path(s.res.Path), r.Name))
}

// messageLines are the last remark, or what is special about the row
// under the cursor, in at most two lines.
func (s *Screen) messageLines() []string {
	th := s.theme
	style, text := th.Muted, s.message

	switch {
	case text == "":
		row, ok := s.current()
		if !ok {
			return []string{""}
		}

		text = s.rowDetail(row)
	case s.tone == toneGood:
		style = th.Good
	case s.tone == toneWarn:
		style = th.Warn
	case s.tone == toneBad:
		style = th.Bad
	}

	wrapped := ui.Wrap(text, s.textWidth())
	out := make([]string, 0, messageRows)

	for i, l := range wrapped[:min(len(wrapped), messageRows)] {
		if i == messageRows-1 && len(wrapped) > messageRows {
			l = strings.Join(wrapped[i:], " ")
		}

		out = append(out, margin+style.Render(ui.Fit(l, s.textWidth())))
	}

	return out
}

// rowDetail says more about a row than its line does.
func (s *Screen) rowDetail(r Row) string {
	switch {
	case r.Dir == nil:
		return fileDetail(r.File)
	case r.Dir.Flags&flagDenied != 0 && r.Dir.Note() != "":
		return i18n.T("diskusage.detail_unreadable", "why", i18n.Text(r.Dir.Note()))
	case r.Dir.Flags&flagDenied != 0:
		return i18n.T("diskusage.detail_no_access")
	case r.Dir.Flags&flagMount != 0:
		return i18n.T("diskusage.detail_mount")
	case r.Dir.Flags&flagAlias != 0:
		return i18n.T("diskusage.detail_alias", "path", r.Dir.Note())
	case r.Dir.Flags&flagHoldsMount != 0:
		return i18n.T("diskusage.detail_holds_mount")
	case r.Dir.Unread > 0:
		return i18n.N("diskusage.detail_partly", r.Dir.Unread)
	default:
		return i18n.T("diskusage.detail_folder", "items", items(r.Items))
	}
}

func fileDetail(f *File) string {
	switch {
	case f.Flags&fileUnread != 0:
		return i18n.T("diskusage.detail_file_unread")
	case f.Flags&fileShared != 0:
		return i18n.T("diskusage.detail_hard_link")
	case f.Kind() == kindLink:
		return i18n.T("diskusage.detail_symlink")
	default:
		return i18n.T("diskusage.detail_file")
	}
}

// volumeLine sums up the volume of the measured place.
// It starts with the key that opens the page of the volume, so that the
// page is found from what is on screen.
func (s *Screen) volumeLine() string {
	chip := s.theme.Chip(s.keys.Volume.Help().Key) + " "

	return margin + chip + s.theme.Muted.Render(ui.Fit(volumeSummary(s.vol, s.volKnown, s.space),
		max(s.textWidth()-ui.StringWidth(chip), 1)))
}

// noteLine says what Finder counts and how many snapshots there are.
func (s *Screen) noteLine() string {
	note := volumeNote(s.vol, s.volKnown, s.space)
	if note == "" {
		return ""
	}

	return margin + s.theme.Muted.Render(ui.Fit(note, s.textWidth()))
}

// viewVolume is the page of the volume: its totals, its snapshots, and
// the commands that give space back. It scrolls when it does not fit,
// and follows the cursor over the Time Machine snapshots, which can be
// selected and removed.
func (s *Screen) viewVolume() []string {
	th := s.theme
	width := s.textWidth()

	page := volumePage(s.deps.Env.Tilde(s.res.Path), s.vol, s.volKnown, s.space, s.offer)
	offered := s.removable()

	var current string
	if len(offered) > 0 {
		current = snapKey(offered[min(s.snapCursor, len(offered)-1)])
	}

	c := columnsOf(page)
	lines := make([]string, 0, len(page))
	at := -1 // the line of the cursor

	for _, l := range page {
		if l.kind == lineSnapshot && current != "" && snapKey(l.snapshot) == current {
			at = len(lines)
		}

		lines = append(lines, s.pageLine(l, c, width, current)...)
	}

	// A remark about the last key stands at the foot of the page.
	foot := s.pageMessage()

	// What does not fit scrolls, with a line that says so.
	room := max(s.height-1-len(foot), 1)
	if len(lines) <= room {
		s.pageTop = 0

		return append(append([]string{""}, lines...), foot...)
	}

	shown := max(room-2, 1) //nolint:mnd // a gap and the line that says where the page is

	// The cursor stays on screen while it moves.
	if s.snapFollow && at >= 0 {
		if at < s.pageTop {
			s.pageTop = at
		}

		if at >= s.pageTop+shown {
			s.pageTop = at - shown + 1
		}
	}

	s.pageTop = min(s.pageTop, len(lines)-shown)
	end := s.pageTop + shown

	out := append([]string{""}, lines[s.pageTop:end]...)

	out = append(out, "", margin+th.Muted.Render(ui.Fit(i18n.T("diskusage.lines_of",
		"from", s.pageTop+1, "to", end, "total", len(lines)), width)))

	return append(out, foot...)
}

// pageMessage is the remark about the last key on the page of the
// volume, after a blank line, or nothing.
func (s *Screen) pageMessage() []string {
	if s.message == "" {
		return nil
	}

	style := s.theme.Muted

	switch s.tone {
	case toneGood:
		style = s.theme.Good
	case toneWarn:
		style = s.theme.Warn
	case toneBad:
		style = s.theme.Bad
	case toneMuted:
	}

	out := []string{""}

	for _, l := range ui.Wrap(s.message, s.textWidth()) {
		out = append(out, margin+style.Render(l))
	}

	return out
}

// pageLine draws one line of the volume page, wrapped to width. A
// snapshot the page offers has a checkbox, and the band of the cursor
// when its key is current; one it does not offer has the mark of one
// that cannot be selected.
func (s *Screen) pageLine(l pageLine, c columns, width int, current string) []string {
	th := s.theme

	switch l.kind {
	case lineGap:
		return []string{""}
	case lineTitle:
		return []string{margin + th.Title.Render(ui.FitMiddle(l.text, width))}
	case lineHeading:
		return []string{margin + th.Heading(l.text)}
	case lineFact:
		head := th.Muted.Render(ui.PadRight(l.label, c.label)) + "  " + th.Text.Render(padLeft(l.value, sizeColumn)) + "  "
		indent := ui.StringWidth(head)

		// What the value means wraps under itself: it is a sentence,
		// and a sentence cut short says something else.
		wrapped := ui.Wrap(l.text, max(width-indent, 1))
		if len(wrapped) == 0 {
			return []string{margin + head}
		}

		out := make([]string, 0, len(wrapped))
		for i, w := range wrapped {
			if i > 0 {
				head = strings.Repeat(" ", indent)
			}

			out = append(out, margin+head+th.Muted.Render(w))
		}

		return out
	case lineSnapshot:
		return []string{s.snapshotLine(l, c, width, current)}
	case lineCommand:
		return []string{
			margin + margin + th.Title.Render(ui.FitMiddle(l.label, max(width-len(margin), 1))),
			margin + margin + margin + th.Muted.Render(ui.Fit(l.text, max(width-2*len(margin), 1))),
		}
	case lineText:
		style := th.Text
		if l.muted {
			style = th.Muted
		}

		out := make([]string, 0, 2) //nolint:mnd // most sentences take a line or two

		for _, w := range ui.Wrap(l.text, width) {
			out = append(out, margin+style.Render(w))
		}

		return out
	default:
		return nil
	}
}

// snapshotLine draws a snapshot of the page: a box that is checked or
// not for one the page offers, the mark of one that cannot be selected
// for any other, and the band of the cursor on the current one.
func (s *Screen) snapshotLine(l pageLine, c columns, width int, current string) string {
	th := s.theme
	box, boxStyle := ui.BoxBlocked, th.Muted

	switch {
	case !l.offered:
	case s.snapChecked[snapKey(l.snapshot)]:
		box, boxStyle = ui.BoxChecked, th.Good.Bold(true)
	default:
		box = ui.BoxEmpty
	}

	head := boxStyle.Render(box) + " " + th.Text.Render(ui.PadRight(l.label, c.date)) + "  " +
		th.Text.Render(ui.PadRight(l.value, c.kind))
	line := margin + head + s.remark(l.text, width-ui.StringWidth(head))

	if l.offered && snapKey(l.snapshot) == current {
		line = th.Selected(line, s.width)
	}

	return line
}

// remark is what a line of the page says after its columns, in the
// room that is left of width: kept whole as long as it can be, then
// cut in the middle, where a name of a snapshot says least.
func (s *Screen) remark(text string, room int) string {
	const gap = "  "

	if text == "" || room <= len(gap) {
		return ""
	}

	return gap + s.theme.Muted.Render(ui.FitMiddle(text, room-len(gap)))
}

func padLeft(text string, width int) string {
	return strings.Repeat(" ", max(width-ui.StringWidth(text), 0)) + text
}

// items counts entries for display: "1 item", "12,345 items", as the
// language in force writes numbers.
func items(n int64) string { return i18n.N("flow.items", n) }
