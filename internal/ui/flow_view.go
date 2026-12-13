package ui

import (
	"errors"
	"fmt"
	"math"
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
	const widest = 72

	return min(f.textWidth(), widest)
}

// roomy reports whether the screen has rows for big digits.
func (f *Flow) roomy() bool {
	const rows = 18

	return f.height >= rows
}

// headline is a state's heading with a quiet remark after it.
func (f *Flow) headline(heading, remark string) string {
	return margin + f.theme.Heading(heading) + "   " + f.theme.Muted.Render(remark)
}

// big draws a size in big digits, or in one bold line on a low screen.
func (f *Flow) big(size string) []string {
	if !f.roomy() {
		return []string{margin + f.theme.Title.Render(size)}
	}

	rows := f.theme.Big(size)

	return []string{margin + rows[0], margin + rows[1], margin + rows[2]}
}

func (f *Flow) viewScanning() []string {
	p := f.progress.snapshot()
	th := f.theme

	pct := ""
	if p.total > 0 {
		pct = fmt.Sprintf("  ·  %d%%", int(math.Round(f.anim.scan.Pos*100))) //nolint:mnd // percent
	}

	found := fmt.Sprintf("Found %s, %s so far", core.Plural(p.found, "item"), core.FormatBytes(p.bytes))

	lines := []string{
		"",
		f.headline("Scanning", "nothing is changed on disk"),
		"",
		margin + th.Lane(f.barWidth(), f.anim.scan.Pos, f.anim.seconds()),
		"",
	}
	lines = append(lines, f.big(core.FormatBytes(int64(f.anim.bytes.Pos)))...)

	return append(lines,
		"",
		margin+th.Title.Render(found)+th.Muted.Render(pct),
		margin+th.Muted.Render(fmt.Sprintf("%d of %d entries measured", p.done, p.total)),
		margin+th.Muted.Render(FitMiddle(p.current, f.textWidth())),
	)
}

func (f *Flow) viewReview() string {
	th := f.theme

	if len(f.findings) == 0 {
		lines := []string{"", margin + th.Heading("Nothing to clean"), margin + th.Muted.Render("All clean here.")}
		if f.scanErr != nil {
			lines = append(lines[:1], margin+th.Label("The scan failed", th.Bad))
			lines = append(lines, wrapped(f.scanErr.Error(), f.textWidth(), th.Text)...)
		}

		return Box(lines, f.width, f.height)
	}

	bottom := f.totalsLines()

	if f.width >= wideLayout {
		// One column for the brand stripe and one for the gap after it.
		const sideText = sideWidth - 2

		treeWidth := f.width - sideWidth - 1
		bodyHeight := f.height - len(bottom)

		f.tree.SetSize(treeWidth, bodyHeight)

		side := strings.Split(Box(f.paneLines(sideText), sideText, bodyHeight), "\n")
		tree := strings.Split(f.tree.View(), "\n")
		lines := make([]string, 0, f.height)

		for i := range bodyHeight {
			stripe := th.Grad("▌", float64(i)/float64(max(bodyHeight, 1))*stripeSpan)
			lines = append(lines, tree[i]+stripe+" "+side[i])
		}

		return Box(append(lines, bottom...), f.width, f.height)
	}

	// The separator and the totals are fixed; the tree and the details
	// share the rest, the tree first.
	const minTree = 3

	avail := max(f.height-len(bottom)-1, 1)
	treeHeight := max(avail-detailRows, min(avail, minTree))
	detailHeight := avail - treeHeight

	f.tree.SetSize(f.width, treeHeight)

	lines := strings.Split(f.tree.View(), "\n")
	lines = append(lines, th.Line(f.width))

	if detailHeight > 0 {
		lines = append(lines, strings.Split(Box(f.paneLines(f.width), f.width, detailHeight), "\n")...)
	}

	return Box(append(lines, bottom...), f.width, f.height)
}

// stripeSpan is how much of the ramp the stripe beside the tree runs
// through, top to bottom.
const stripeSpan = 0.5

// wrapped wraps text into lines after the margin, in one style.
func wrapped(text string, width int, style lipgloss.Style) []string {
	lines := Wrap(text, width)
	out := make([]string, 0, len(lines))

	for _, l := range lines {
		out = append(out, margin+style.Render(l))
	}

	return out
}

// totalsLines are the brand's rule and the running total of the
// selection: the size as a chip that counts to its new value and kicks
// when it changes, or the filter while it is being typed.
func (f *Flow) totalsLines() []string {
	th := f.theme
	rule := th.Faint.Render(strings.Repeat("▔", max(f.width, 0)))

	if f.filtering {
		return []string{rule, " " + f.filter.View()}
	}

	checked, total, _, _ := f.tree.Totals()

	bump := 0.0
	if f.anim.bump.Running() {
		bump = 1 - f.anim.bump.Progress()
	}

	chip := th.Band(" ≈ "+core.FormatBytes(int64(math.Round(f.anim.size.Pos)))+" ", bump*bumpShift)
	if bump > 0 {
		chip += th.Hot.Render(strings.Repeat("◂", int(math.Ceil(bump*bumpKicks))))
	}

	line := " " + chip + "  " + th.Label(fmt.Sprintf("Selected %d of %d", checked, total), th.Title)

	if filter := f.tree.Filter(); filter != "" {
		line += th.Muted.Render("   filter: ") + filter + th.Muted.Render(" (esc clears)")
	}

	return []string{rule, line}
}

// How the chip of the total kicks when the selection changes: its
// gradient shifts, and arrows point at it.
const (
	bumpShift = 0.5
	bumpKicks = 3
)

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
	size := core.FormatBytes(c.permanentSize + c.trashSize)

	// The size is said in words too, for whoever reads the screen
	// aloud or copies it; the big digits are for the eye.
	head := []string{"", margin + th.Heading("Clean "+core.Plural(total, "item")) + th.Muted.Render(" · ") +
		th.Title.Render("≈ "+size)}
	head = append(head, f.big("≈ "+size)...)
	head = append(head, "")

	// The label column is as wide as its widest label, as it is seen.
	type row struct{ label, count, size string }

	var rows []row

	if c.permanent > 0 {
		rows = append(rows, row{"Removed permanently", core.Plural(c.permanent, "item"), core.FormatBytes(c.permanentSize)})
	}

	if c.trashed > 0 {
		rows = append(rows, row{"Moved to Trash", core.Plural(c.trashed, "item"), core.FormatBytes(c.trashSize)})
	}

	labels, counts := 0, 0
	for _, r := range rows {
		labels, counts = max(labels, StringWidth(r.label)), max(counts, StringWidth(r.count))
	}

	for _, r := range rows {
		head = append(head, margin+th.Muted.Render(PadRight(r.label, labels+2))+ //nolint:mnd // a gap
			th.Text.Render(PadRight(r.count, counts+2)+"≈ "+r.size)) //nolint:mnd // a gap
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

	tail := append([]string{""}, f.buttons()...)

	// Everything that goes is named, between the summary and the keys.
	const frame = 2 // the blank line above the list and the line below it

	list := f.confirmList(f.height - len(head) - len(tail) - frame)

	return slices.Concat(head, []string{""}, list, tail)
}

// buttons are the answers of the confirmation.
func (f *Flow) buttons() []string {
	if !f.roomy() {
		return []string{margin + f.theme.KeyLine("y", "clean now", "go back")}
	}

	out := f.theme.Buttons("y", "Clean now", "n", "Go back", f.anim.seconds())
	for i := range out {
		out[i] = margin + out[i]
	}

	return out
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

	// The broom goes to and fro: how long a check takes is not known.
	at := (1 - math.Cos(f.anim.seconds()*math.Pi/2)) / 2 //nolint:mnd // there and back in four seconds

	return []string{
		"",
		f.headline("Checking "+core.Plural(f.checking.items, "item"), "nothing is changed on disk"),
		"",
		margin + th.Lane(f.barWidth(), at, f.anim.seconds()),
		"",
		margin + th.Muted.Render(fmt.Sprintf("%d entries looked at inside, for what must not go with them",
			f.checking.entries.Load())),
		"",
		margin + th.Chip("esc") + th.Muted.Render(" stops"),
	}
}

func (f *Flow) viewCleaning() []string {
	p := f.cleaning.snapshot()
	th := f.theme

	lines := []string{
		"",
		f.headline("Cleaning", "esc stops after the entry in hand"),
		"",
		margin + th.Lane(f.barWidth(), f.anim.clean.Pos, f.anim.seconds()),
		"",
	}
	lines = append(lines, f.big(core.FormatBytes(int64(f.anim.freed.Pos)))...)

	return append(lines,
		"",
		margin+th.Title.Render(fmt.Sprintf("%d of %d", p.done, p.total))+th.Muted.Render(" items · freed so far"),
		margin+th.Muted.Render(FitMiddle(f.deps.Env.Tilde(p.last), f.textWidth())),
	)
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
		return append([]string{"", margin + th.Label("Nothing was removed", th.Bad)},
			wrapped(f.runErr.Error(), f.textWidth(), th.Text)...)
	}

	o := tally(f.results)

	head := th.Heading("Done")
	if len(o.failed) > 0 || o.canceled > 0 {
		head = th.Label("Finished with problems", th.Warn)
	}

	// The freed space is said in words, and counts up in big digits
	// for the eye; dust bursts out of them.
	freed := th.Title.Render(freedWords(o))
	lines := []string{"", margin + head + th.Muted.Render(" · ") + freed}
	digits := f.big("≈ " + core.FormatBytes(int64(math.Round(f.anim.freed.Pos))))
	origin := len(lines) + len(digits)/2 //nolint:mnd // the middle of the digits
	lines = append(append(lines, digits...), "")

	lines = append(lines, f.outcomeRows(o)...)

	// Leave room for the access hint and the log line below.
	const reserved = 5

	lines = append(lines, f.failures(o.failed, max(f.height-len(lines)-reserved, 1))...)
	lines = append(lines, "")

	if noAccess(o.failed) {
		lines = append(append(lines, wrapped(core.FullDiskAccessHint, f.textWidth(), th.Warn)...), "")
	}

	if o.trashed > 0 {
		lines = append(append(lines, wrapped("Changed your mind? broom undo moves back from the Trash what this run put "+
			"there, while it is still in it.", f.textWidth(), th.Text)...), "")
	}

	lines = append(f.moduleSummary(lines),
		margin+th.Muted.Render("Freed space is an estimate. Log: "+f.deps.Env.Tilde(safedelete.LogPath(f.deps.Env))),
	)

	return f.dust(lines, origin, len(margin)+lipgloss.Width(digits[len(digits)/2])/2)
}

// outcomeRows count what a run did, one row per outcome that
// happened, the labels in a column as wide as the widest of them.
func (f *Flow) outcomeRows(o outcome) []string {
	th := f.theme

	type row struct {
		label string
		n     int
		note  string
	}

	rows := []row{
		{"Removed", o.removed, ""},
		{"Trashed", o.trashed, "≈ " + core.FormatBytes(o.trashedSize) + " now in the Trash"},
		{"Skipped", o.skipped, "already gone"},
		{"Canceled", o.canceled, "not touched"},
		{"Failed", len(o.failed), ""},
	}

	labels, counts := 0, 0

	for _, r := range rows {
		if r.n > 0 {
			labels = max(labels, StringWidth(r.label))
			counts = max(counts, StringWidth(core.Plural(r.n, "item")))
		}
	}

	var lines []string

	for _, r := range rows {
		if r.n > 0 {
			lines = append(lines, margin+th.Muted.Render(PadRight(r.label, labels+2))+ //nolint:mnd // a gap
				th.Title.Render(PadRight(core.Plural(r.n, "item"), counts+2))+th.Muted.Render(r.note)) //nolint:mnd // a gap
		}
	}

	return lines
}

// freedWords says what a run freed: removed for good, and moved to the
// Trash, where the space is free once the Trash is emptied.
func freedWords(o outcome) string {
	var parts []string

	if o.freed > 0 || o.trashedSize == 0 {
		parts = append(parts, "≈ "+core.FormatBytes(o.freed)+" freed")
	}

	if o.trashedSize > 0 {
		parts = append(parts, "≈ "+core.FormatBytes(o.trashedSize)+" to the Trash")
	}

	return strings.Join(parts, ", ")
}

// dust draws the burst of the summary over its lines, around the
// text and never over it, fading as it falls.
func (f *Flow) dust(lines []string, oy, ox int) []string {
	if !f.anim.burst.Running() {
		return lines
	}

	th := f.theme
	life := 1 - f.anim.burst.Progress()
	colors := blend(16, th.Ramp...) //nolint:mnd // a few hues

	for len(lines) < f.height {
		lines = append(lines, "")
	}

	for _, d := range f.anim.dust {
		pos := d.p.Position()
		x, y := ox+int(math.Round(pos.X)), oy+int(math.Round(pos.Y))

		if y < 0 || y >= len(lines) || x < 0 || x >= f.width || !blankAt(lines[y], x) {
			continue
		}

		c := Mix(th.Faint.GetForeground(), colors[int(d.hue*float64(len(colors)-1))], math.Min(life*fadeLate, 1))
		lines[y] = Splice(lines[y], x, lipgloss.NewStyle().Foreground(c).Bold(true).Render(d.glyph))
	}

	return lines
}

// fadeLate keeps the dust bright for the first part of its life.
const fadeLate = 1.5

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
