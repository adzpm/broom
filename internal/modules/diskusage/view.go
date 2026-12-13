package diskusage

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/ui"
)

const (
	// margin is the left indent of text blocks.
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

// shortHint is the Full Disk Access hint in a form that fits the
// message line.
const shortHint = "Full Disk Access for your terminal (System Settings > Privacy & Security) may help."

// View renders the screen into width by height.
func (s *Screen) View(width, height int) string {
	s.width, s.height = width, height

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
	}

	return ui.Box(lines, width, height)
}

func (s *Screen) textWidth() int { return max(s.width-len(margin)-len(margin), 1) }

func (s *Screen) viewPick() []string {
	th := s.theme
	lines := []string{"", margin + th.Title.Render("Choose what to measure"), ""}

	if s.scanErr != nil {
		for _, l := range ui.Wrap("Could not measure it: "+s.scanErr.Error(), s.textWidth()) {
			lines = append(lines, margin+th.Bad.Render(l))
		}

		lines = append(lines, "")
	}

	for i, p := range s.places {
		cursor, title := margin, th.Title.Render(p.Title)
		if i == s.pick {
			cursor, title = th.Accent.Render("▌ "), th.Current.Render(p.Title)
		}

		where := s.deps.Env.Tilde(p.Path)
		if vol, err := VolumeOf(p.Path); err == nil {
			where += "  ·  " + core.FormatBytes(vol.Available) + " available of " + core.FormatBytes(vol.Capacity)
		}

		lines = append(lines,
			cursor+title+th.Muted.Render("  "+where),
			margin+margin+th.Muted.Render(p.Note),
			"",
		)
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
		margin + s.spin.View() + " " + th.Title.Render("Measuring ") + ui.FitMiddle(what, s.textWidth()-len("⠋ Measuring ")),
		margin + th.Muted.Render("nothing is changed on disk"),
		"",
		margin + fmt.Sprintf("%s entries · %s so far · %s", grouped(p.Entries()), core.FormatBytes(p.Bytes()),
			seconds(elapsed)),
		margin + th.Muted.Render(ui.FitMiddle(s.deps.Env.Tilde(p.Current()), s.textWidth())),
		"",
		margin + th.Muted.Render("esc stops"),
	}

	return lines
}

func (s *Screen) viewBrowse() []string {
	th := s.theme
	d := s.dir

	lines := []string{
		" " + s.breadcrumb(s.width-len(margin)),
		" " + th.Title.Render(sizeText(d.Size, d.Unread > 0)) +
			th.Muted.Render(fmt.Sprintf(" · %s · sorted by %s", items(d.Items), s.order)),
		th.Line(s.width),
	}

	s.rows = max(s.height-headRows-footRows, 1)

	// Keep the cursor on screen.
	if s.cursor < s.top {
		s.top = s.cursor
	}

	if s.cursor >= s.top+s.rows {
		s.top = s.cursor - s.rows + 1
	}

	s.top = min(max(s.top, 0), max(len(s.list)-s.rows, 0))

	if len(s.list) == 0 {
		lines = append(lines, margin+th.Muted.Render("This folder is empty."))
	}

	for i := s.top; i < min(s.top+s.rows, len(s.list)); i++ {
		lines = append(lines, s.renderRow(s.list[i], i == s.cursor, d.Size))
	}

	for len(lines) < headRows+s.rows {
		lines = append(lines, "")
	}

	return append(append(lines, th.Line(s.width)), s.footer()...)
}

// footer is the message line and the two volume lines. A message too
// long for its line takes the place of the APFS note.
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

	cursor := "  "
	if current {
		cursor = th.Accent.Render("▌ ")
	}

	size := rowSize(r)
	bar := th.Bar(s.barWidth(), 0)

	if r.Dir == nil || r.Dir.Flags&(flagMount|flagAlias) == 0 {
		if total > 0 {
			bar = th.Bar(s.barWidth(), float64(r.Size)/float64(total))
		}
	}

	pct := ""
	if size != notCounted && size != unknownSize {
		pct = percent(r.Size, total)
	}

	name := r.Name
	if r.Dir != nil {
		name += "/"
	}

	mark := rowMark(r)
	if mark == "" && s.excluded(r) {
		mark = "excluded"
	}

	left := cursor + padLeft(size, sizeColumn) + "  " + padLeft(pct, percentColumn) + "  " + bar + "  "

	room := s.width - lipgloss.Width(left)

	if mark != "" {
		mark = "  [" + mark + "]"
		room -= lipgloss.Width(mark)
	}

	label := ui.FitMiddle(name, max(room, 1))
	if current {
		label = th.Current.Render(label)
	}

	if mark != "" {
		mark = s.markStyle(r).Render(mark)
	}

	return left + label + mark
}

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

	wrapped := ui.Wrap(text, s.width-1)
	out := make([]string, 0, messageRows)

	for i, l := range wrapped[:min(len(wrapped), messageRows)] {
		if i == messageRows-1 && len(wrapped) > messageRows {
			l = strings.Join(wrapped[i:], " ")
		}

		out = append(out, " "+style.Render(ui.Fit(l, s.width-1)))
	}

	return out
}

// rowDetail says more about a row than its line does.
func (s *Screen) rowDetail(r Row) string {
	switch {
	case r.Dir == nil:
		return fileDetail(r.File)
	case r.Dir.Flags&flagDenied != 0 && r.Dir.Note != "":
		return "Could not be read: " + r.Dir.Note
	case r.Dir.Flags&flagDenied != 0:
		return "Size unknown: no access. " + shortHint
	case r.Dir.Flags&flagMount != 0:
		return "Another volume is mounted here; it is not counted. Press o to measure it."
	case r.Dir.Flags&flagAlias != 0:
		return "The same folder as " + r.Dir.Note + ", counted there."
	case r.Dir.Flags&flagHoldsMount != 0:
		return "Another volume is mounted inside; it is not counted, and the folder cannot go to the Trash."
	case r.Dir.Unread > 0:
		return fmt.Sprintf("%s inside could not be read: the size is a lower bound. %s",
			core.Plural(int(r.Dir.Unread), "location"), shortHint)
	default:
		return items(r.Items) + " · enter opens it"
	}
}

func fileDetail(f *File) string {
	switch {
	case f.Flags&fileUnread != 0:
		return "Could not be examined. " + shortHint
	case f.Flags&fileShared != 0:
		return "A hard link: its data is counted once, at another name."
	case f.Kind == kindLink:
		return "A symbolic link: its own size counts; what it points to is not followed."
	default:
		return "A file · t moves it to the Trash"
	}
}

// volumeLine sums up the volume of the measured place.
func (s *Screen) volumeLine() string {
	if s.vol.Capacity == 0 {
		return ""
	}

	return " " + s.theme.Muted.Render(ui.Fit(volumeLine(s.vol), s.width-1))
}

func (s *Screen) noteLine() string {
	if !s.vol.APFS() {
		return ""
	}

	return " " + s.theme.Muted.Render(ui.Fit(
		"APFS: approximate totals. Purgeable space and snapshots are not shown.", s.width-1))
}

func padLeft(text string, width int) string {
	return strings.Repeat(" ", max(width-lipgloss.Width(text), 0)) + text
}

// grouped writes a count with thousands separators.
func grouped(n int64) string {
	digits := strconv.FormatInt(n, 10)

	var b strings.Builder

	for i, c := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}

		b.WriteRune(c)
	}

	return b.String()
}

// items counts entries for display: "1 item", "12,345 items".
func items(n int64) string {
	if n == 1 {
		return "1 item"
	}

	return grouped(n) + " items"
}
