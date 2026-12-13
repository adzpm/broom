package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/safedelete"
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
)

// View renders the flow into width by height.
func (f *Flow) View(width, height int) string {
	f.width, f.height = width, height

	var lines []string

	switch f.state {
	case stateScanning:
		lines = f.viewScanning()
	case stateReview:
		return f.viewReview()
	case stateChecking:
		lines = f.viewChecking()
	case stateConfirm:
		lines = f.viewConfirm()
	case stateCleaning:
		lines = f.viewCleaning()
	case stateSummary:
		lines = f.viewSummary()
	}

	return Box(lines, width, height)
}

// textWidth is the width left for text between the margins.
func (f *Flow) textWidth() int {
	return f.width - len(margin) - len(margin)
}

func (f *Flow) barWidth() int {
	const widest = 60

	return min(f.textWidth(), widest)
}

func (f *Flow) viewScanning() []string {
	p := f.progress.snapshot()
	th := f.theme

	fraction := 0.0
	if p.total > 0 {
		fraction = float64(p.done) / float64(p.total)
	}

	return []string{
		"",
		margin + f.spin.View() + " " + th.Title.Render("Scanning") + th.Muted.Render("  nothing is changed on disk"),
		"",
		margin + th.Bar(f.barWidth(), fraction),
		margin + th.Muted.Render(fmt.Sprintf("%d of %d entries measured", p.done, p.total)),
		"",
		margin + fmt.Sprintf("Found %s, %s so far", core.Plural(p.found, "item"), core.FormatBytes(p.bytes)),
		margin + th.Muted.Render(p.current),
	}
}

func (f *Flow) viewReview() string {
	th := f.theme

	if len(f.findings) == 0 {
		lines := []string{"", margin + th.Title.Render("Nothing to clean."), ""}
		if f.scanErr != nil {
			lines = []string{
				"", margin + th.Bad.Render("The scan failed: "+f.scanErr.Error()), "",
			}
		}

		return Box(lines, f.width, f.height)
	}

	bottom := f.totalsLine()

	if f.width >= wideLayout {
		// One column for the separator, one for the gap after it; one
		// row each for the line and the totals below.
		const sideText = sideWidth - 2

		treeWidth := f.width - sideWidth - 1
		bodyHeight := f.height - 1 - 1

		f.tree.SetSize(treeWidth, bodyHeight)

		side := Box(f.paneLines(sideText), sideText, bodyHeight)
		sep := strings.TrimSuffix(strings.Repeat(th.Rule.Render("│")+"\n", bodyHeight), "\n")

		body := lipgloss.JoinHorizontal(lipgloss.Top, f.tree.View(), sep, " ", side)
		lines := append(strings.Split(body, "\n"), th.Line(f.width), bottom)

		return Box(lines, f.width, f.height)
	}

	// Two separators and the totals line are fixed; the tree and the
	// details share the rest, the tree first.
	const (
		fixedRows = 3
		minTree   = 3
	)

	avail := max(f.height-fixedRows, 1)
	treeHeight := max(avail-detailRows, min(avail, minTree))
	detailHeight := avail - treeHeight

	f.tree.SetSize(f.width, treeHeight)

	lines := strings.Split(f.tree.View(), "\n")
	lines = append(lines, th.Line(f.width))

	if detailHeight > 0 {
		lines = append(lines, strings.Split(Box(f.paneLines(f.width), f.width, detailHeight), "\n")...)
	}

	lines = append(lines, th.Line(f.width), bottom)

	return Box(lines, f.width, f.height)
}

// totalsLine is the running total of the selection, or the filter
// while it is being typed.
func (f *Flow) totalsLine() string {
	th := f.theme

	if f.filtering {
		return " " + f.filter.View()
	}

	checked, total, size, _ := f.tree.Totals()

	line := " " + th.Title.Render(fmt.Sprintf("Selected %d of %d", checked, total)) +
		th.Muted.Render(" · ") + th.Accent.Render("≈ "+core.FormatBytes(size))

	if filter := f.tree.Filter(); filter != "" {
		line += th.Muted.Render("   filter: ") + filter + th.Muted.Render(" (esc clears)")
	}

	return line
}

// details describes the node under the cursor, for a pane of the
// given width.
func (f *Flow) details(width int) []string {
	th := f.theme

	n := f.tree.Current()
	if n == nil {
		return nil
	}

	var lines []string

	add := func(text string) {
		for _, l := range Wrap(text, width-len(margin)) {
			lines = append(lines, margin+l)
		}
	}

	switch data := n.Data.(type) {
	case *core.Finding:
		rule := f.rules[data.RuleID]

		add(th.Title.Render(rule.Title) + th.Muted.Render(" · ") + f.riskLabel(data.Risk) +
			th.Muted.Render(" · "+fate(rule, data.Disposal)))
		add(f.deps.Env.Tilde(data.Path))

		if rule.Risk == core.RiskCaution {
			add(th.Warn.Render(rule.Caution))
		}

		switch {
		case data.Note != "":
			add(th.Warn.Render(data.Note))
		case data.RunningApp != "":
			add(th.Warn.Render(data.RunningApp + " is running and may be using this. It is not selected for you."))
		case data.Risk != core.RiskCaution:
			add(th.Muted.Render(rule.Description))
		}
	case *core.Rule:
		add(th.Title.Render(data.Title) + th.Muted.Render(" · ") + f.riskLabel(data.Risk) +
			th.Muted.Render(" · "+fate(*data, data.Disposal)))
		add(data.Description)

		if data.Risk == core.RiskCaution {
			add(th.Warn.Render(data.Caution))
		}

		for _, root := range data.Roots {
			add(th.Muted.Render(f.deps.Env.Tilde(root.Path)))
		}
	default:
		_, total, _, size := n.Totals()

		add(th.Title.Render(n.Label))
		add(th.Muted.Render(fmt.Sprintf("%s, %s in %s", core.Plural(total, "item"), core.FormatBytes(size),
			core.Plural(len(n.Children), "rule"))))
	}

	return lines
}

func (f *Flow) riskLabel(risk core.Risk) string {
	if risk == core.RiskCaution {
		return f.theme.Warn.Render("caution")
	}

	return f.theme.Good.Render("safe")
}

// fate says what happens to the findings of a rule: where they go,
// or that they stay, for a rule the engine never executes.
func fate(rule core.Rule, d core.Disposal) string {
	if rule.RequiresAdmin {
		return "not removed"
	}

	return disposalPhrase(d)
}

func disposalPhrase(d core.Disposal) string {
	if d == core.DisposalTrash {
		return "moved to Trash"
	}

	return "removed permanently"
}

// confirmation is what the confirmation screen says about a plan.
type confirmation struct {
	permanent, trashed       int
	permanentSize, trashSize int64
	// cautions are the loss sentences of the caution rules involved.
	cautions []string
	// running are the applications in use whose data is involved.
	running []string
}

func summarize(items []safedelete.Item) confirmation {
	var c confirmation

	seen := make(map[string]bool)

	for _, it := range items {
		if it.Finding.Disposal == core.DisposalTrash {
			c.trashed++
			c.trashSize += it.Finding.Size
		} else {
			c.permanent++
			c.permanentSize += it.Finding.Size
		}

		if it.Finding.Risk == core.RiskCaution && !seen["rule:"+it.Rule.ID] {
			seen["rule:"+it.Rule.ID] = true

			c.cautions = append(c.cautions, it.Rule.Title+": "+it.Rule.Caution)
		}

		if app := it.Finding.RunningApp; app != "" && !seen["app:"+app] {
			seen["app:"+app] = true

			c.running = append(c.running, app)
		}
	}

	return c
}

// staleAfter is the age from which the confirmation says that the
// scan is old: entries keep changing while the interface stays open.
const staleAfter = 10 * time.Minute

func (f *Flow) viewConfirm() []string {
	th := f.theme
	c := summarize(f.plan.items)
	total := c.permanent + c.trashed

	head := []string{
		"",
		margin + th.Title.Render("Clean "+core.Plural(total, "item")) + th.Muted.Render(" · ") +
			th.Accent.Render("≈ "+core.FormatBytes(c.permanentSize+c.trashSize)),
	}

	if c.permanent > 0 {
		head = append(head, margin+fmt.Sprintf("%-22s %-11s ≈ %s", "Removed permanently",
			core.Plural(c.permanent, "item"), core.FormatBytes(c.permanentSize)))
	}

	if c.trashed > 0 {
		head = append(head, margin+fmt.Sprintf("%-22s %-11s ≈ %s", "Moved to Trash",
			core.Plural(c.trashed, "item"), core.FormatBytes(c.trashSize)))
	}

	for _, warning := range f.warnings(c) {
		for i, l := range Wrap(warning, f.textWidth()-len(warnMark)) {
			prefix := strings.Repeat(" ", len(warnMark))
			if i == 0 {
				prefix = warnMark
			}

			head = append(head, margin+th.Warn.Render(prefix+l))
		}
	}

	if total == 0 {
		return append(head, "", margin+th.Muted.Render("Nothing left to clean. Press n to go back."))
	}

	tail := []string{
		"",
		margin + th.Key.Render("y") + "  clean now    " + th.Key.Render("n") + th.Muted.Render(" / ") +
			th.Key.Render("esc") + "  go back",
	}

	// Everything that goes is named, between the summary and the keys.
	const frame = 2 // the blank line above the list and the line below it

	list := f.confirmList(f.height - len(head) - len(tail) - frame)

	return slices.Concat(head, []string{""}, list, tail)
}

// warnings is what the user should know before saying yes.
func (f *Flow) warnings(c confirmation) []string {
	warnings := append(append([]string{}, c.cautions...), f.plan.notes...)

	if len(c.running) > 0 {
		warnings = append(warnings,
			"In use right now: "+strings.Join(c.running, ", ")+". Quit first for a clean result.")
	}

	if n := partlyRead(f.plan.items); n > 0 {
		warnings = append(warnings,
			core.Plural(n, "item")+" could not be read in full: they hold more than the size says (marked ≥).")
	}

	if n := len(f.plan.refused); n > 0 {
		warnings = append(warnings,
			fmt.Sprintf("%s will be left alone: %s", core.Plural(n, "item"), reasons(f.plan.refused)))
	}

	if age := f.deps.Env.Now().Sub(f.scanned); age >= staleAfter {
		warnings = append(warnings, fmt.Sprintf(
			"The scan is %d minutes old. Go back and press r to scan again if anything may have changed.",
			int(age.Minutes())))
	}

	return warnings
}

// confirmList names every entry about to go, in at most rows lines
// plus one that tells where in the list the screen is.
func (f *Flow) confirmList(rows int) []string {
	th := f.theme
	items := f.plan.items

	f.listRows = max(rows, 1)
	f.listTop = min(max(f.listTop, 0), max(len(items)-f.listRows, 0))

	end := min(f.listTop+f.listRows, len(items))
	lines := make([]string, 0, f.listRows+1)

	for _, it := range items[f.listTop:end] {
		// What is special about an entry comes before its path, where a
		// long path cannot push it off the screen.
		size := core.FormatBytes(it.Finding.Size)
		if it.Finding.Access == core.AccessPartial {
			size = "≥ " + size // parts could not be read
		}

		line := padLeft(size, sizeColumn) + "  "

		if it.Finding.Disposal == core.DisposalTrash {
			line += th.Muted.Render("to Trash  ")
		}

		if it.Finding.RunningApp != "" {
			line += th.Warn.Render("in use  ")
		}

		// A path too long for the line loses its middle, not its end:
		// the end is what tells two entries apart.
		room := f.textWidth() - lipgloss.Width(line)

		lines = append(lines, margin+line+FitMiddle(f.deps.Env.Tilde(it.Finding.Path), room))
	}

	where := "Sizes are estimates. Every removal is written to the log."
	if len(items) > f.listRows {
		where = fmt.Sprintf("Showing %d to %d of %d. Scroll with the arrow keys to see all of them.",
			f.listTop+1, end, len(items))
	}

	return append(lines, margin+th.Muted.Render(where))
}

// partlyRead counts the items whose size is a lower bound.
func partlyRead(items []safedelete.Item) int {
	n := 0

	for _, it := range items {
		if it.Finding.Access == core.AccessPartial {
			n++
		}
	}

	return n
}

// warnMark starts a warning line.
const warnMark = "! "

// reasons summarizes why checks failed, most common first.
func reasons(checks []safedelete.Check) string {
	counts := make(map[string]int)

	var order []string

	for _, c := range checks {
		text := safedelete.Explain(c.Err)
		if counts[text] == 0 {
			order = append(order, text)
		}

		counts[text]++
	}

	return strings.Join(order, "; ")
}

func (f *Flow) viewChecking() []string {
	th := f.theme

	return []string{
		"",
		margin + f.spin.View() + " " + th.Title.Render("Checking ") + core.Plural(f.checking.items, "item") +
			th.Muted.Render("  nothing is changed on disk"),
		"",
		margin + th.Muted.Render(fmt.Sprintf("%d entries looked at inside, for what must not go with them",
			f.checking.entries.Load())),
		"",
		margin + th.Muted.Render("esc stops"),
	}
}

func (f *Flow) viewCleaning() []string {
	p := f.cleaning.snapshot()
	th := f.theme

	fraction := 0.0
	if p.total > 0 {
		fraction = float64(p.done) / float64(p.total)
	}

	return []string{
		"",
		margin + f.spin.View() + " " + th.Title.Render("Cleaning"),
		"",
		margin + th.Bar(f.barWidth(), fraction),
		margin + th.Muted.Render(fmt.Sprintf("%d of %d items", p.done, p.total)),
		"",
		margin + "Freed so far ≈ " + core.FormatBytes(p.freed),
		margin + th.Muted.Render(f.deps.Env.Tilde(p.last)),
	}
}

// outcome counts the results of a run.
type outcome struct {
	freed, trashedSize                  int64
	removed, trashed, skipped, canceled int
	failed                              []safedelete.Result
}

func tally(results []safedelete.Result) outcome {
	var o outcome

	for _, r := range results {
		switch r.Outcome {
		case safedelete.OutcomeRemoved:
			o.removed++
			o.freed += r.Freed
		case safedelete.OutcomeTrashed:
			o.trashed++
			o.trashedSize += r.Freed
		case safedelete.OutcomeSkipped:
			o.skipped++
		case safedelete.OutcomeCanceled:
			o.canceled++
		case safedelete.OutcomeFailed, safedelete.OutcomeRefused:
			o.failed = append(o.failed, r)
			o.freed += r.Freed // a directory that went only in part
		}
	}

	return o
}

func (f *Flow) viewSummary() []string {
	th := f.theme

	if f.runErr != nil {
		return []string{
			"",
			margin + th.Bad.Render("Nothing was removed."),
			margin + f.runErr.Error(),
		}
	}

	o := tally(f.results)
	freed := th.Muted.Render(" · ") + th.Accent.Render("≈ "+core.FormatBytes(o.freed)+" freed")

	head := th.Good.Render("Done") + freed
	if len(o.failed) > 0 || o.canceled > 0 {
		head = th.Warn.Render("Finished with problems") + freed
	}

	lines := []string{"", margin + head, ""}

	row := func(label string, n int, note string) {
		if n > 0 {
			lines = append(lines,
				margin+fmt.Sprintf("%-10s %-10s %s", label, core.Plural(n, "item"), th.Muted.Render(note)))
		}
	}

	row("Removed", o.removed, "")
	row("Trashed", o.trashed, "≈ "+core.FormatBytes(o.trashedSize)+" now in the Trash")
	row("Skipped", o.skipped, "already gone")
	row("Canceled", o.canceled, "not touched")
	row("Failed", len(o.failed), "")

	// Leave room for the access hint and the log line below.
	const reserved = 5

	lines = append(lines, f.failures(o.failed, max(f.height-len(lines)-reserved, 1))...)
	lines = append(lines, "")

	if noAccess(o.failed) {
		for _, l := range Wrap(core.FullDiskAccessHint, f.textWidth()) {
			lines = append(lines, margin+th.Warn.Render(l))
		}

		lines = append(lines, "")
	}

	if o.trashed > 0 {
		for _, l := range Wrap("Changed your mind? broom undo moves back from the Trash what this run put "+
			"there, while it is still in it.", f.textWidth()) {
			lines = append(lines, margin+l)
		}

		lines = append(lines, "")
	}

	return append(f.moduleSummary(lines),
		margin+th.Muted.Render("Freed space is an estimate. Log: "+f.deps.Env.Tilde(safedelete.LogPath(f.deps.Env))),
	)
}

// moduleSummary appends what the module adds to the summary, in the
// rows that are free.
func (f *Flow) moduleSummary(lines []string) []string {
	if f.cfg.Summary == nil {
		return lines
	}

	// One row stays for the line about the log, one for the blank
	// line after the module's own.
	const kept = 2

	rows := max(f.height-len(lines)-kept, 0)
	extra := f.cfg.Summary(f.results, rows)

	for _, l := range extra[:min(len(extra), rows)] {
		lines = append(lines, margin+l)
	}

	if len(extra) > 0 && rows > 0 {
		lines = append(lines, "")
	}

	return lines
}

// failures lists what failed and why, in at most room lines.
func (f *Flow) failures(failed []safedelete.Result, room int) []string {
	th := f.theme
	lines := make([]string, 0, min(len(failed), room))

	for i, r := range failed {
		if i == room-1 && len(failed) > room {
			return append(lines, margin+th.Muted.Render(fmt.Sprintf("  and %d more, see the log", len(failed)-i)))
		}

		lines = append(lines, margin+margin+th.Bad.Render(f.deps.Env.Tilde(r.Item.Finding.Path))+
			th.Muted.Render(" · "+safedelete.Explain(r.Err)))
	}

	return lines
}

// noAccess reports whether any result failed for lack of access.
func noAccess(results []safedelete.Result) bool {
	for _, r := range results {
		if errors.Is(r.Err, safedelete.ErrNoAccess) {
			return true
		}
	}

	return false
}
