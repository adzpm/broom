package undo

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/history"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

const (
	// wideLayout is the width from which details sit beside the tree.
	wideLayout = 118
	// sideWidth is the width of the details pane in the wide layout.
	sideWidth = 46
	// detailRows is the height of the details pane below the tree.
	detailRows = 6
	// margin is the left indent of text blocks.
	margin = "  "
	// sizeColumn is the width of the right-aligned size column.
	sizeColumn = 8
	// warnMark starts a warning line.
	warnMark = "! "
)

// View renders the screen into width by height.
func (s *Screen) View(width, height int) string {
	s.width, s.height = width, height

	var lines []string

	switch s.state {
	case stateLoading:
		lines = []string{
			"",
			margin + s.spin.View() + " " + s.theme.Heading("Reading the removal log") +
				s.theme.Muted.Render("  nothing is changed on disk"),
		}
	case stateReview:
		return s.viewReview()
	case stateConfirm:
		lines = s.viewConfirm()
	case stateRestoring:
		lines = s.viewRestoring()
	case stateSummary:
		lines = s.viewSummary()
	}

	return ui.Box(lines, width, height)
}

// textWidth is the width left for text between the margins.
func (s *Screen) textWidth() int {
	return s.width - len(margin) - len(margin)
}

// wrapped adds text to lines, wrapped to the text width and indented.
func (s *Screen) wrapped(lines []string, text string, style lipgloss.Style) []string {
	for _, l := range ui.Wrap(text, s.textWidth()) {
		lines = append(lines, margin+style.Render(l))
	}

	return lines
}

// padLeft right-aligns text in a column of the given width.
func padLeft(text string, width int) string {
	return strings.Repeat(" ", max(width-lipgloss.Width(text), 0)) + text
}

func (s *Screen) viewEmpty() string {
	th := s.theme
	lines := []string{""}

	switch {
	case s.loadErr != nil:
		lines = s.wrapped(lines, "The removal log could not be read: "+s.loadErr.Error(), th.Bad)
	default:
		lines = append(lines, margin+th.Heading("Nothing to undo"))
		lines = s.wrapped(lines, "broom has not moved anything to the Trash.", th.Muted)
	}

	lines = append(lines, "")

	if n := s.overview.PermanentOnly; n > 0 {
		lines = s.wrapped(lines, core.Plural(n, "run")+
			" removed entries permanently. What is removed permanently cannot be restored.", th.Muted)
	}

	return ui.Box(lines, s.width, s.height)
}

func (s *Screen) viewReview() string {
	th := s.theme

	if len(s.overview.Runs) == 0 {
		return s.viewEmpty()
	}

	bottom := s.totalsLine()

	if s.width >= wideLayout {
		// One column for the separator, one for the gap after it; one
		// row each for the line and the totals below.
		const sideText = sideWidth - 2

		treeWidth := s.width - sideWidth - 1
		bodyHeight := s.height - 1 - 1

		s.tree.SetSize(treeWidth, bodyHeight)

		side := ui.Box(s.details(sideText), sideText, bodyHeight)
		sep := strings.TrimSuffix(strings.Repeat(th.Rule.Render("│")+"\n", bodyHeight), "\n")

		body := lipgloss.JoinHorizontal(lipgloss.Top, s.tree.View(), sep, " ", side)
		lines := append(strings.Split(body, "\n"), th.Line(s.width), bottom)

		return ui.Box(lines, s.width, s.height)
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

	s.tree.SetSize(s.width, treeHeight)

	lines := strings.Split(s.tree.View(), "\n")
	lines = append(lines, th.Line(s.width))

	if detailHeight > 0 {
		lines = append(lines, strings.Split(ui.Box(s.details(s.width), s.width, detailHeight), "\n")...)
	}

	lines = append(lines, th.Line(s.width), bottom)

	return ui.Box(lines, s.width, s.height)
}

// totalsLine is the running total of the selection.
func (s *Screen) totalsLine() string {
	th := s.theme

	var (
		offered int
		size    int64
	)

	for _, run := range s.overview.Runs {
		offered += len(run.Restorable())
	}

	chosen := s.checked()
	for _, entry := range chosen {
		size += entry.Size
	}

	return " " + th.Band(" ≈ "+core.FormatBytes(size)+" ", 0) + "  " +
		th.Label(fmt.Sprintf("Selected %d of %d that can be restored", len(chosen), offered), th.Title)
}

// details describes the node under the cursor, for a pane of the
// given width.
func (s *Screen) details(width int) []string {
	th := s.theme

	n := s.tree.Current()
	if n == nil {
		return nil
	}

	var lines []string

	add := func(text string) {
		for _, l := range ui.Wrap(text, width-len(margin)) {
			lines = append(lines, margin+l)
		}
	}

	switch data := n.Data.(type) {
	case *history.Entry:
		add(s.standing(data))

		if !data.InTrash() && errors.Is(data.Check.Err, safedelete.ErrNoAccess) {
			add(th.Warn.Render(core.FullDiskAccessHint))
		}

		add(th.Muted.Render("Was at  ") + s.deps.Env.Tilde(data.Path))
		add(th.Muted.Render("Went to ") + s.deps.Env.Tilde(data.TrashPath))
		add(th.Muted.Render(fmt.Sprintf("Moved to the Trash on %s by %s (%s)",
			history.When(s.deps.Env, data.Time), data.Module, data.Rule)))

		if data.Unfinished {
			add(th.Muted.Render("That run was cut short: the log has where the entry was going, not that it arrived."))
		}
	case *history.Run:
		left, leftSize := data.InTrash()

		add(th.Title.Render("Run of "+history.When(s.deps.Env, data.Time)) + th.Muted.Render(" · "+data.Module()))
		add(fmt.Sprintf("Moved %s to the Trash, %s. Still there: %s, %s.",
			core.Plural(len(data.Entries), "item"), core.FormatBytes(data.Size()),
			core.Plural(left, "item"), core.FormatBytes(leftSize)))

		if len(data.Removed) > 0 {
			add(th.Muted.Render(core.Plural(len(data.Removed), "item") +
				" of this run went for good and cannot be restored."))
		}

		add(th.Muted.Render(data.ID))
	case *safedelete.Removed:
		add(th.Title.Render("Removed permanently") + th.Muted.Render(" · cannot be restored"))
		add(s.deps.Env.Tilde(data.Path))
		add(th.Muted.Render("It did not go to the Trash: there is nothing to put back."))
	default:
		add(th.Title.Render(n.Label))
		add(th.Muted.Render("What broom removed for good. It is listed so that nobody looks for it in the Trash."))
	}

	return lines
}

// standing says where an entry stands, in a sentence.
func (s *Screen) standing(entry *history.Entry) string {
	th := s.theme

	switch entry.State() {
	case history.StateInTrash:
		return th.Good.Render("In the Trash") + th.Muted.Render(" · can be put back where it was")
	case history.StateOccupied:
		return th.Warn.Render("In the Trash") + th.Muted.Render(" · ") +
			th.Warn.Render("something else is at its original path now. It can be put next to that under a new name.")
	case history.StateWithFolder:
		return th.Warn.Render("In the Trash") + th.Muted.Render(" · ") +
			th.Warn.Render("so is the folder it was in. That folder comes back first, with everything in it.")
	case history.StateBlocked:
		return th.Bad.Render("In the Trash, cannot be put back") + th.Muted.Render(" · ") +
			safedelete.Explain(entry.Check.Err)
	case history.StateRestored:
		text := th.Muted.Render("Not offered · ") + entry.Reason()
		if as := entry.RestoredAs(); as != "" {
			text += ", as " + s.deps.Env.Tilde(as)
		}

		return text
	case history.StateGone, history.StateReplaced, history.StateNotMounted, history.StateSuperseded,
		history.StateUnknown:
		return th.Bad.Render("Cannot be restored") + th.Muted.Render(" · ") + entry.Reason()
	default:
		return entry.Reason()
	}
}

// going returns the checks of the plan the engine would act on, and
// the size of what they put back.
func (s *Screen) going() ([]safedelete.RestoreCheck, int64) {
	var (
		checks []safedelete.RestoreCheck
		size   int64
	)

	for _, c := range s.plan {
		if c.Err == nil {
			checks = append(checks, c)
			size += c.Item.Entry.Size
		}
	}

	return checks, size
}

func (s *Screen) viewConfirm() []string {
	th := s.theme
	going, size := s.going()

	head := []string{
		"",
		margin + th.Heading("Restore "+core.Plural(len(going), "item")) + th.Muted.Render(" · ") +
			th.Accent.Render("≈ "+core.FormatBytes(size)),
	}

	for _, warning := range s.warnings(going) {
		for i, l := range ui.Wrap(warning, s.textWidth()-len(warnMark)) {
			prefix := strings.Repeat(" ", len(warnMark))
			if i == 0 {
				prefix = warnMark
			}

			head = append(head, margin+th.Warn.Render(prefix+l))
		}
	}

	if len(going) == 0 {
		return append(head, "", margin+th.Muted.Render("Nothing left to restore. Press n to go back."))
	}

	// Everything that comes back is named, between the summary and the
	// answers.
	const frame = 2 // the blank line above the list and the line below it

	tail := append([]string{""}, th.Answers(s.height, ui.Seconds(), margin, "restore now", "go back")...)
	list := s.confirmList(going, s.height-len(head)-len(tail)-frame)

	return slices.Concat(head, []string{""}, list, tail)
}

// warnings is what the user should know before saying yes.
func (s *Screen) warnings(going []safedelete.RestoreCheck) []string {
	var warnings []string

	switch taken := s.conflicts(); {
	case taken == 0:
	case s.keepBoth:
		warnings = append(warnings, fmt.Sprintf(
			"%s something else at the original path now and will be put next to it under a new name. "+
				"Press b to leave it in the Trash instead.", has(taken)))
	default:
		warnings = append(warnings, fmt.Sprintf(
			"%s something else at the original path now and will stay in the Trash: nothing is replaced. "+
				"Press b to put it next to that under a new name instead.", has(taken)))
	}

	if pulled := s.pulled(); len(pulled) > 0 {
		warnings = append(warnings, fmt.Sprintf(
			"%s in the Trash too and held what you selected. It comes back first, with everything in it: %s",
			isAre(len(pulled), "folder"), s.tildes(pulled)))
	}

	var (
		folders []string
		refused []error
	)

	for _, c := range going {
		for _, dir := range c.Create {
			if !slices.Contains(folders, dir) {
				folders = append(folders, dir)
			}
		}
	}

	for _, c := range s.plan {
		if c.Err != nil && !errors.Is(c.Err, safedelete.ErrOccupied) {
			refused = append(refused, c.Err)
		}
	}

	if len(folders) > 0 {
		warnings = append(warnings, fmt.Sprintf("%s gone and will be made again: %s",
			isAre(len(folders), "folder"), s.tildes(folders)))
	}

	if len(refused) > 0 {
		warnings = append(warnings, fmt.Sprintf("%s will be left alone: %s",
			core.Plural(len(refused), "item"), reasons(refused)))
	}

	return warnings
}

func has(n int) string {
	if n == 1 {
		return "1 item has"
	}

	return fmt.Sprintf("%d items have", n)
}

func isAre(n int, noun string) string {
	if n == 1 {
		return "1 " + noun + " is"
	}

	return fmt.Sprintf("%d %ss are", n, noun)
}

// tildes joins paths for display.
func (s *Screen) tildes(paths []string) string {
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		out = append(out, s.deps.Env.Tilde(path))
	}

	return strings.Join(out, ", ")
}

// reasons summarizes why entries are left alone, in order of
// appearance.
func reasons(errs []error) string {
	var order []string

	for _, err := range errs {
		if text := safedelete.Explain(err); !slices.Contains(order, text) {
			order = append(order, text)
		}
	}

	return strings.Join(order, "; ")
}

// confirmList names every entry about to come back with the path it
// gets, in at most rows lines plus one that tells where in the list
// the screen is.
func (s *Screen) confirmList(going []safedelete.RestoreCheck, rows int) []string {
	th := s.theme

	s.listRows = max(rows, 1)
	s.listTop = min(max(s.listTop, 0), max(len(going)-s.listRows, 0))

	end := min(s.listTop+s.listRows, len(going))
	lines := make([]string, 0, s.listRows+1)

	for _, c := range going[s.listTop:end] {
		// What is special about an entry comes before its path, where a
		// long path cannot push it off the screen.
		line := padLeft(core.FormatBytes(c.Item.Entry.Size), sizeColumn) + "  "

		if c.Dest != c.Item.Entry.Path {
			line += th.Warn.Render("new name  ")
		}

		room := s.textWidth() - lipgloss.Width(line)

		lines = append(lines, margin+line+ui.FitMiddle(s.deps.Env.Tilde(c.Dest), room))
	}

	where := "Nothing is replaced. Every restore is written to the log."
	if len(going) > s.listRows {
		where = fmt.Sprintf("Showing %d to %d of %d. Scroll with the arrow keys to see all of them.",
			s.listTop+1, end, len(going))
	}

	return append(lines, margin+th.Muted.Render(where))
}

func (s *Screen) viewRestoring() []string {
	const widest = 60

	p := s.progress.snapshot()
	th := s.theme

	fraction := 0.0
	if p.total > 0 {
		fraction = float64(p.done) / float64(p.total)
	}

	return []string{
		"",
		margin + s.spin.View() + " " + th.Heading("Restoring"),
		"",
		margin + th.Bar(min(s.textWidth(), widest), fraction),
		margin + th.Muted.Render(fmt.Sprintf("%d of %d items", p.done, p.total)),
		"",
		margin + "Put back so far ≈ " + core.FormatBytes(p.restored),
		margin + th.Muted.Render(s.deps.Env.Tilde(p.last)),
	}
}

func (s *Screen) viewSummary() []string {
	th := s.theme

	if s.runErr != nil {
		return s.wrapped([]string{"", margin + th.Label("Nothing was restored", th.Bad)}, s.runErr.Error(), th.Text)
	}

	o := tally(s.results)
	back := th.Muted.Render(" · ") + th.Accent.Render("≈ "+core.FormatBytes(o.size)+" put back")

	head := th.Heading("Done") + back
	if len(o.failed) > 0 || o.canceled > 0 || o.skipped > 0 {
		head = th.Label("Finished with problems", th.Warn) + back
	}

	lines := []string{"", margin + head, ""}

	// The columns are padded by width as it is seen.
	const labelColumn = 10

	row := func(label string, n int, noun, note string) {
		if n > 0 {
			lines = append(lines,
				margin+ui.PadRight(label, labelColumn)+" "+ui.PadRight(core.Plural(n, noun), labelColumn)+" "+
					th.Muted.Render(note))
		}
	}

	row("Restored", o.restored, "item", "")
	row("Renamed", len(o.renamed), "item", "the original path is taken; now at")
	lines = append(lines, s.paths(o.renamed)...)
	row("Made", len(o.created), "folder", "that had gone")
	lines = append(lines, s.paths(o.created)...)
	row("Skipped", o.skipped, "item", "still in the Trash, or gone from it")
	row("Canceled", o.canceled, "item", "not touched")
	row("Failed", len(o.failed), "item", "")

	// Leave room for the access hint and the log line below.
	const reserved = 5

	lines = append(lines, s.problems(append(o.failed, o.left...), max(s.height-len(lines)-reserved, 1))...)
	lines = append(lines, "")

	if noAccess(o.failed) {
		lines = s.wrapped(lines, core.FullDiskAccessHint, th.Warn)
		lines = append(lines, "")
	}

	return append(lines, margin+th.Muted.Render("Log: "+s.deps.Env.Tilde(safedelete.LogPath(s.deps.Env))))
}

// paths lists a few paths below a row of the summary; the log has
// them all.
func (s *Screen) paths(paths []string) []string {
	const most = 3

	lines := make([]string, 0, most+1)

	for i, path := range paths {
		if i == most {
			lines = append(lines, margin+margin+s.theme.Muted.Render(fmt.Sprintf("and %d more, see the log", len(paths)-i)))

			break
		}

		lines = append(lines, margin+margin+ui.FitMiddle(s.deps.Env.Tilde(path), s.textWidth()-len(margin)))
	}

	return lines
}

// problems lists what was not restored and why, in at most room lines.
func (s *Screen) problems(results []safedelete.RestoreResult, room int) []string {
	th := s.theme
	lines := make([]string, 0, min(len(results), room))

	for i, r := range results {
		if i == room-1 && len(results) > room {
			return append(lines, margin+th.Muted.Render(fmt.Sprintf("  and %d more, see the log", len(results)-i)))
		}

		lines = append(lines, ui.Fit(margin+margin+th.Bad.Render(s.deps.Env.Tilde(r.Item.Entry.Path))+
			th.Muted.Render(" · "+safedelete.Explain(r.Err)), s.width))
	}

	return lines
}
