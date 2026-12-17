package undo

import (
	"errors"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/history"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

const (
	// wideLayout is the width from which details sit beside the tree.
	wideLayout = 118
	// sideWidth is the width of the details pane in the wide layout,
	// its margins included.
	sideWidth = 46
	// detailRows is the height of the details pane below the tree.
	detailRows = 6
	// margin is the margin of the screen, at the left and the right.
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
			margin + s.spin.View() + " " + s.theme.Heading(i18n.T("undo.reading")) +
				s.theme.Muted.Render("  "+i18n.T("flow.nothing_changed")),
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
	return strings.Repeat(" ", max(width-ui.StringWidth(text), 0)) + text
}

func (s *Screen) viewEmpty() string {
	th := s.theme
	lines := []string{""}

	switch {
	case s.loadErr != nil:
		lines = s.wrapped(lines, i18n.T("undo.log_unreadable", "error", i18n.Text(s.loadErr.Error())), th.Bad)
	default:
		lines = append(lines, margin+th.Heading(i18n.T("undo.nothing_heading")))
		lines = s.wrapped(lines, i18n.T("undo.nothing"), th.Muted)
	}

	lines = append(lines, "")

	if n := s.overview.PermanentOnly; n > 0 {
		lines = s.wrapped(lines, i18n.N("undo.permanent_runs", n), th.Muted)
	}

	return ui.Box(lines, s.width, s.height)
}

func (s *Screen) viewReview() string {
	th := s.theme

	if s.empty() {
		return s.viewEmpty()
	}

	bottom := s.totalsLine()

	if s.width >= wideLayout {
		// The tree and the details stand side by side, each inside its
		// own margins; one row each for the line and the totals below.
		bodyHeight := s.height - 1 - 1

		s.tree.SetSize(s.width-sideWidth, bodyHeight)

		body := ui.JoinHorizontal(s.tree.View(), ui.Box(s.details(sideWidth), sideWidth, bodyHeight))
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

	return margin + ui.Fit(th.Band(" ≈ "+i18n.Bytes(size)+" ", 0)+"  "+
		th.Label(i18n.N("undo.selected_of", offered, "checked", len(chosen)), th.Title), s.textWidth())
}

// details describes the node under the cursor, for a pane of the
// given width: its lines stand inside the pane's margins.
func (s *Screen) details(width int) []string {
	th := s.theme

	n := s.tree.Current()
	if n == nil {
		return nil
	}

	var lines []string

	add := func(text string) {
		for _, l := range ui.Wrap(text, width-len(margin)-len(margin)) {
			lines = append(lines, margin+l)
		}
	}

	switch data := n.Data.(type) {
	case *history.Entry:
		add(s.standing(data))

		if !data.InTrash() && errors.Is(data.Check.Err, safedelete.ErrNoAccess) {
			add(th.Warn.Render(i18n.Text(core.FullDiskAccessHint)))
		}

		was, went := i18n.T("undo.was_at"), i18n.T("undo.went_to")
		w := max(ui.StringWidth(was), ui.StringWidth(went)) + 1
		add(th.Muted.Render(ui.PadRight(was, w)) + s.deps.Env.Tilde(data.Path))
		add(th.Muted.Render(ui.PadRight(went, w)) + s.deps.Env.Tilde(data.TrashPath))
		add(th.Muted.Render(i18n.T("undo.moved_on", "when", history.When(s.deps.Env, data.Time),
			"module", data.Module, "rule", data.Rule)))

		if data.Unfinished {
			add(th.Muted.Render(i18n.T("undo.cut_short")))
		}
	case *history.Run:
		left, leftSize := data.InTrash()

		add(th.Title.Render(i18n.T("undo.run_of", "when", history.When(s.deps.Env, data.Time))) +
			th.Muted.Render(" · "+data.Module()))
		add(i18n.T("undo.run_details", "moved", i18n.N("flow.items", len(data.Entries)), "size", i18n.Bytes(data.Size()),
			"left", i18n.N("flow.items", left), "left_size", i18n.Bytes(leftSize)))

		if len(data.Removed) > 0 {
			add(th.Muted.Render(i18n.N("undo.went_for_good", len(data.Removed))))
		}

		add(th.Muted.Render(data.ID))
	case *safedelete.Removed:
		add(th.Title.Render(i18n.T("undo.removed_permanently")) + th.Muted.Render(" · "+i18n.T("undo.cannot_restore")))
		add(s.deps.Env.Tilde(data.Path))
		add(th.Muted.Render(i18n.T("undo.not_trashed")))
	case *safedelete.RemovedSnapshot:
		for _, text := range s.snapshotDetails(data) {
			add(text)
		}
	default:
		add(th.Title.Render(n.Label))
		add(th.Muted.Render(i18n.T("undo.removed_hint")))
	}

	return lines
}

// snapshotDetails say what the log has of a local snapshot a run
// removed: for good, and nothing brings it back.
func (s *Screen) snapshotDetails(snap *safedelete.RemovedSnapshot) []string {
	th := s.theme

	out := []string{
		th.Title.Render(i18n.T("undo.snapshot_removed")) + th.Muted.Render(" · "+i18n.T("undo.cannot_restore")),
		core.Visible(snap.Name),
		th.Muted.Render(i18n.T("diskusage.snap_on", "volume", core.Visible(snap.Volume)) + " · " +
			history.When(s.deps.Env, snap.Time)),
		th.Muted.Render(i18n.Text("ran") + ": " + core.OneLine(strings.Join(snap.Command, " "))),
	}

	switch {
	case snap.Unfinished:
		out = append(out, th.Warn.Render(i18n.T("cli.undo.snapshot_unfinished")))
	case snap.Failed:
		out = append(out, th.Warn.Render(i18n.T("cli.undo.snapshot_failed")))
	}

	return append(out, th.Muted.Render(i18n.T("undo.snapshot_gone")))
}

// standing says where an entry stands, in a sentence.
func (s *Screen) standing(entry *history.Entry) string {
	th := s.theme

	switch entry.State() {
	case history.StateInTrash:
		return th.Good.Render(i18n.T("undo.in_trash")) + th.Muted.Render(" · "+i18n.T("undo.can_put_back"))
	case history.StateOccupied:
		return th.Warn.Render(i18n.T("undo.in_trash")) + th.Muted.Render(" · ") + th.Warn.Render(i18n.T("undo.occupied"))
	case history.StateWithFolder:
		return th.Warn.Render(i18n.T("undo.in_trash")) + th.Muted.Render(" · ") + th.Warn.Render(i18n.T("undo.with_folder"))
	case history.StateBlocked:
		return th.Bad.Render(i18n.T("undo.blocked")) + th.Muted.Render(" · ") + ui.Explain(entry.Check.Err)
	case history.StateRestored:
		text := th.Muted.Render(i18n.T("undo.not_offered")+" · ") + entry.Why()
		if as := entry.RestoredAs(); as != "" {
			text = th.Muted.Render(i18n.T("undo.not_offered")+" · ") +
				i18n.T("undo.restored_as", "reason", entry.Why(), "path", s.deps.Env.Tilde(as))
		}

		return text
	case history.StateGone, history.StateReplaced, history.StateNotMounted, history.StateSuperseded,
		history.StateUnknown:
		return th.Bad.Render(i18n.T("undo.cannot_be_restored")) + th.Muted.Render(" · ") + entry.Why()
	default:
		return entry.Why()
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
		margin + th.Heading(i18n.N("undo.restore_heading", len(going))) + th.Muted.Render(" · ") +
			th.Accent.Render("≈ "+i18n.Bytes(size)),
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
		return append(head, "", margin+th.Muted.Render(i18n.T("undo.nothing_left")))
	}

	// Everything that comes back is named, between the summary and the
	// answers.
	const frame = 2 // the blank line above the list and the line below it

	tail := append([]string{""}, th.Answers(s.height, ui.Seconds(), margin, i18n.T("undo.answer_restore"),
		i18n.T("flow.answer_back"))...)
	list := s.confirmList(going, s.height-len(head)-len(tail)-frame)

	return slices.Concat(head, []string{""}, list, tail)
}

// warnings is what the user should know before saying yes.
func (s *Screen) warnings(going []safedelete.RestoreCheck) []string {
	var warnings []string

	switch taken := s.conflicts(); {
	case taken == 0:
	case s.keepBoth:
		warnings = append(warnings, i18n.N("undo.taken_keep_both", taken))
	default:
		warnings = append(warnings, i18n.N("undo.taken_stay", taken))
	}

	if pulled := s.pulled(); len(pulled) > 0 {
		warnings = append(warnings, i18n.N("undo.pulled", len(pulled), "paths", s.tildes(pulled)))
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
		warnings = append(warnings, i18n.N("undo.folders_made", len(folders), "paths", s.tildes(folders)))
	}

	if len(refused) > 0 {
		warnings = append(warnings, i18n.N("flow.left_alone", len(refused), "reasons", reasons(refused)))
	}

	return warnings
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
		if text := ui.Explain(err); !slices.Contains(order, text) {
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
		line := padLeft(i18n.Bytes(c.Item.Entry.Size), sizeColumn) + "  "

		if c.Dest != c.Item.Entry.Path {
			line += th.Warn.Render(i18n.T("undo.new_name") + "  ")
		}

		room := s.textWidth() - ui.StringWidth(line)

		lines = append(lines, margin+line+ui.FitMiddle(s.deps.Env.Tilde(c.Dest), room))
	}

	where := i18n.T("undo.nothing_replaced")
	if len(going) > s.listRows {
		where = i18n.T("flow.showing", "from", s.listTop+1, "to", end, "total", len(going))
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
		margin + s.spin.View() + " " + th.Heading(i18n.T("undo.restoring")),
		"",
		margin + th.Lane(min(s.textWidth(), widest), fraction),
		margin + th.Muted.Render(i18n.N("undo.progress", p.total, "done", p.done)),
		"",
		margin + i18n.T("undo.put_back_so_far", "size", i18n.Bytes(p.restored)),
		margin + th.Muted.Render(s.deps.Env.Tilde(p.last)),
	}
}

func (s *Screen) viewSummary() []string {
	th := s.theme

	if s.runErr != nil {
		return s.wrapped([]string{"", margin + th.Label(i18n.T("undo.nothing_restored"), th.Bad)},
			i18n.Text(s.runErr.Error()), th.Text)
	}

	o := tally(s.results)
	back := th.Muted.Render(" · ") + th.Accent.Render(i18n.T("undo.put_back", "size", i18n.Bytes(o.size)))

	head := th.Heading(i18n.T("flow.done")) + back
	if len(o.failed) > 0 || o.canceled > 0 || o.skipped > 0 {
		head = th.Label(i18n.T("flow.done_with_problems"), th.Warn) + back
	}

	lines := append([]string{"", margin + head, ""}, s.outcomeRows(o)...)

	// Leave room for the access hint and the log line below.
	const reserved = 5

	lines = append(lines, s.problems(append(o.failed, o.left...), max(s.height-len(lines)-reserved, 1))...)
	lines = append(lines, "")

	if noAccess(o.failed) {
		lines = s.wrapped(lines, i18n.Text(core.FullDiskAccessHint), th.Warn)
		lines = append(lines, "")
	}

	if n := history.Forgotten(s.results); n > 0 {
		lines = s.wrapped(lines, i18n.N("undo.simulators.back", n), th.Text)
		lines = append(lines, "")
	}

	log := s.deps.Env.Tilde(safedelete.LogPath(s.deps.Env))

	return append(lines, margin+th.Muted.Render(i18n.T("cli.undo.log", "log", log)))
}

// outcomeRows count what a restore did, one row per outcome that
// happened, with the paths that were renamed or made.
func (s *Screen) outcomeRows(o outcome) []string {
	th := s.theme

	var lines []string

	// The columns are padded by width as it is seen.
	const labelColumn = 10

	row := func(label string, count, note string) {
		lines = append(lines,
			margin+ui.PadRight(label, labelColumn)+" "+ui.PadRight(count, labelColumn)+" "+th.Muted.Render(note))
	}

	if o.restored > 0 {
		row(i18n.T("undo.outcome_restored"), i18n.N("flow.items", o.restored), "")
	}

	if len(o.renamed) > 0 {
		row(i18n.T("undo.outcome_renamed"), i18n.N("flow.items", len(o.renamed)), i18n.T("undo.renamed_note"))
		lines = append(lines, s.paths(o.renamed)...)
	}

	if len(o.created) > 0 {
		row(i18n.T("undo.outcome_made"), i18n.N("undo.folders", len(o.created)), i18n.T("undo.made_note"))
		lines = append(lines, s.paths(o.created)...)
	}

	if o.skipped > 0 {
		row(i18n.T("flow.outcome_skipped"), i18n.N("flow.items", o.skipped), i18n.T("undo.skipped_note"))
	}

	if o.canceled > 0 {
		row(i18n.T("flow.outcome_canceled"), i18n.N("flow.items", o.canceled), i18n.T("flow.outcome_canceled_note"))
	}

	if len(o.failed) > 0 {
		row(i18n.T("flow.outcome_failed"), i18n.N("flow.items", len(o.failed)), "")
	}

	return lines
}

// paths lists a few paths below a row of the summary; the log has
// them all.
func (s *Screen) paths(paths []string) []string {
	const most = 3

	lines := make([]string, 0, most+1)

	for i, path := range paths {
		if i == most {
			lines = append(lines, margin+margin+s.theme.Muted.Render(i18n.N("flow.more_see_log", len(paths)-i)))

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
			return append(lines, margin+th.Muted.Render("  "+i18n.N("flow.more_see_log", len(results)-i)))
		}

		lines = append(lines, ui.Fit(margin+margin+th.Bad.Render(s.deps.Env.Tilde(r.Item.Entry.Path))+
			th.Muted.Render(" · "+ui.Explain(r.Err)), s.width))
	}

	return lines
}
