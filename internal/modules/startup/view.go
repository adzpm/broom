package startup

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

const (
	// wideLayout is the width from which details sit beside the tree.
	wideLayout = 118
	// sideWidth is the least width of the details pane in the wide
	// layout, and sideMax the most: it takes nine twentieths of the
	// screen between the two, paths being long.
	sideWidth = 58
	sideMax   = 96
	// paneRows is the height of the details pane below the tree.
	paneRows = 8
	// margin is the left indent of text blocks.
	margin = "  "
	// sandboxNotice says where the commands of a sandbox run go.
	sandboxNotice = "Sandbox: the commands go to a simulated launchd, not to the real one."
	// storeSource names where login items are read from, and
	// storeCaveat says what that is worth.
	storeSource = "the background items store of macOS (undocumented format)"
	storeCaveat = "The list is read from the store System Settings uses; Apple does not document " +
		"its format, so it may be incomplete."
	// settingsPath is where login items are switched.
	settingsPath = "System Settings > General > Login Items & Extensions"
)

// View renders the screen into width by height.
func (s *screen) View(width, height int) string {
	s.width, s.height = width, height

	var lines []string

	switch s.state {
	case stateScanning:
		lines = s.viewScanning()
	case stateReview:
		return s.viewReview()
	case stateDetails:
		lines = s.viewDetails()
	case stateConfirm:
		lines = s.viewConfirm()
	case stateWorking:
		lines = s.viewWorking()
	case stateSummary:
		lines = s.viewSummary()
	}

	return ui.Box(lines, width, height)
}

// textWidth is the width left for text between the margins.
func (s *screen) textWidth() int {
	return s.width - len(margin) - len(margin)
}

func (s *screen) barWidth() int {
	const widest = 60

	return min(s.textWidth(), widest)
}

func (s *screen) viewScanning() []string {
	th := s.theme
	done, total, current := s.progress.get()

	fraction := 0.0
	if total > 0 {
		fraction = float64(done) / float64(total)
	}

	return []string{
		"",
		margin + s.spin.View() + " " + th.Heading("Reading startup items") +
			th.Muted.Render("  nothing is changed"),
		"",
		margin + th.Bar(s.barWidth(), fraction),
		margin + th.Muted.Render(fmt.Sprintf("%d of %d looked at", done, total)),
		"",
		margin + th.Muted.Render(current),
	}
}

func (s *screen) viewReview() string {
	th := s.theme

	if len(s.inv.Items) == 0 {
		lines := []string{"", margin + th.Heading("Nothing here starts by itself"), ""}
		if s.scanErr != nil {
			lines = []string{"", margin + th.Label("The scan failed", th.Bad) + " " + th.Text.Render(s.scanErr.Error()), ""}
		}

		for _, note := range s.inv.Notes {
			for _, l := range ui.Wrap(note, s.textWidth()) {
				lines = append(lines, margin+th.Warn.Render(l))
			}
		}

		return ui.Box(lines, s.width, s.height)
	}

	bottom := s.bottomLine()

	if s.width >= wideLayout {
		// One column for the separator, one for the gap after it; one
		// row each for the line and the totals below.
		side := min(max(s.width*9/20, sideWidth), sideMax) //nolint:mnd // nine twentieths
		sideText := side - 2                               //nolint:mnd // the separator and the gap

		treeWidth := s.width - side - 1
		bodyHeight := s.height - 1 - 1

		s.tree.SetSize(treeWidth, bodyHeight)

		// The side pane is tall: it shows everything, the property
		// list included, as far as it fits.
		pane := ui.Box(s.pane(sideText, true), sideText, bodyHeight)
		sep := strings.TrimSuffix(strings.Repeat(th.Rule.Render("│")+"\n", bodyHeight), "\n")

		body := lipgloss.JoinHorizontal(lipgloss.Top, s.tree.View(), sep, " ", pane)
		lines := append(strings.Split(body, "\n"), th.Line(s.width), bottom)

		return ui.Box(lines, s.width, s.height)
	}

	// Two separators and the bottom line are fixed; the tree and the
	// details share the rest, the tree first.
	const (
		fixedRows = 3
		minTree   = 3
	)

	avail := max(s.height-fixedRows, 1)
	treeHeight := max(avail-paneRows, min(avail, minTree))
	paneHeight := avail - treeHeight

	s.tree.SetSize(s.width, treeHeight)

	lines := strings.Split(s.tree.View(), "\n")
	lines = append(lines, th.Line(s.width))

	if paneHeight > 0 {
		lines = append(lines, strings.Split(ui.Box(s.pane(s.width, false), s.width, paneHeight), "\n")...)
	}

	lines = append(lines, th.Line(s.width), bottom)

	return ui.Box(lines, s.width, s.height)
}

// bottomLine counts what is listed and what is selected, or shows the
// filter while it is typed, or the remark of the last key.
func (s *screen) bottomLine() string {
	th := s.theme

	switch {
	case s.filtering:
		return " " + s.filter.View()
	case s.remark != "":
		return " " + th.Warn.Render(s.remark)
	}

	var parts []string

	for _, kind := range kinds {
		if n := s.inv.Count(kind); n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, kind.short()))
		}
	}

	line := " " + th.Title.Render(strings.Join(parts, th.Muted.Render(" · ")))

	if checked, _, _, _ := s.tree.Totals(); checked > 0 {
		line += th.Muted.Render("   ") + th.Accent.Render(fmt.Sprintf("%d selected", checked))
	}

	if filter := s.tree.Filter(); filter != "" {
		line += th.Muted.Render("   filter: ") + filter + th.Muted.Render(" (esc clears)")
	}

	return line
}

// short names the kind in the bottom line.
func (k Kind) short() string {
	switch k {
	case KindUserAgent:
		return "yours"
	case KindLoginItem:
		return "login"
	case KindBackground:
		return "in apps"
	case KindGlobalAgent:
		return "agents for all"
	case KindGlobalDaemon:
		return "daemons"
	default:
		return "other"
	}
}

// one names a single item of the kind.
func (k Kind) one() string {
	switch k {
	case KindUserAgent:
		return "launch agent of yours"
	case KindLoginItem:
		return "login item"
	case KindBackground:
		return "background item of an application"
	case KindGlobalAgent:
		return "launch agent for all users"
	case KindGlobalDaemon:
		return "launch daemon"
	default:
		return "item"
	}
}

// about says what the items of a kind are and who may change them.
func (k Kind) about() string {
	switch k {
	case KindUserAgent:
		return "Programs launchd starts for you, from ~/Library/LaunchAgents. They are yours: " +
			"d switches one off, e on again, x removes one that is broken or empty."
	case KindLoginItem:
		return "Applications and helpers that open when you log in. broom does not change them: " +
			"switch them in " + settingsPath + " (o opens it). " + storeCaveat
	case KindBackground:
		return "Agents and daemons that applications keep inside their own bundle. broom does not " +
			"change them: switch them in " + settingsPath + " (o opens it). " + storeCaveat
	case KindGlobalAgent:
		return "Agents in /Library/LaunchAgents, started for every user of this Mac. They were " +
			"installed with administrator rights; broom does not change them. Switch them in " +
			settingsPath + " (o opens it)."
	case KindGlobalDaemon:
		return "Daemons in /Library/LaunchDaemons, started with the Mac, as root or a system user. " +
			"broom does not change them. Switch them in " + settingsPath + " (o opens it)."
	default:
		return ""
	}
}

// pane describes the node under the cursor, for a pane of the given
// width: in a few lines, or in full when the pane is tall.
func (s *screen) pane(width int, full bool) []string {
	th := s.theme
	inner := width - len(margin)

	n := s.tree.Current()
	if n == nil {
		return nil
	}

	var lines []string

	switch data := n.Data.(type) {
	case *Item:
		lines = s.itemLines(*data, inner, full)
	case Kind:
		lines = append(lines, th.Title.Render(data.Title())+
			th.Muted.Render(" · "+core.Plural(len(n.Children), "item")))
		lines = append(lines, ui.Wrap(th.Muted.Render(data.about()), inner)...)
	case string:
		lines = append(lines, th.Warn.Render("Not read"))
		lines = append(lines, ui.Wrap(data, inner)...)
	default:
		lines = append(lines, th.Title.Render(n.Label))
		lines = append(lines, ui.Wrap(th.Muted.Render(
			"Part of macOS: "+n.Badge+". They cannot be changed and broom does not show them."), inner)...)
	}

	for i := range lines {
		lines[i] = margin + lines[i]
	}

	return lines
}

// standingPhrase is the standing with what launchd adds to it.
func standingPhrase(item Item) string {
	word := item.Standing().Word

	switch word {
	case wordRunning:
		if item.State.PID > 0 {
			return fmt.Sprintf("running (pid %d)", item.State.PID)
		}
	case wordLoaded:
		phrase := "loaded, not running now"
		if exit := item.State.LastExit; exit != "" && exit != "0" && !strings.HasPrefix(exit, "(") {
			phrase += ", last exit code " + exit
		}

		return phrase
	}

	return word
}

func (s *screen) tone(tone ui.Tone) lipgloss.Style {
	switch tone {
	case ui.ToneWarn:
		return s.theme.Warn
	case ui.ToneBad:
		return s.theme.Bad
	case ui.ToneMuted:
		return s.theme.Text
	default:
		return s.theme.Text
	}
}

// sheet collects the lines of a description: in the short form every
// entry is one line, cut to fit; in the full form entries wrap.
type sheet struct {
	lines []string
	width int
	full  bool
	name  lipgloss.Style
}

// text adds a line of running text.
func (sh *sheet) text(styled string) {
	if sh.full {
		sh.lines = append(sh.lines, ui.Wrap(styled, sh.width)...)

		return
	}

	sh.lines = append(sh.lines, ui.Fit(styled, sh.width))
}

// field adds a named value; an empty one is left out.
func (sh *sheet) field(name, value string) {
	if value == "" {
		return
	}

	room := sh.width - fieldWidth()
	head := sh.name.Render(ui.Fit(name, fieldWidth()))

	if !sh.full {
		sh.lines = append(sh.lines, head+ui.FitMiddle(value, room))

		return
	}

	for i, l := range ui.Wrap(value, room) {
		if i > 0 {
			head = strings.Repeat(" ", fieldWidth())
		}

		sh.lines = append(sh.lines, head+l)
	}
}

// runs is what the item runs, as one line.
func (it Item) runs() string {
	if line := it.Job.CommandLine(); line != "" {
		return printable(line)
	}

	return printable(it.Program)
}

// by is who made the item and what it belongs to. An empty file has
// no maker to name.
func (it Item) by() string {
	if it.Empty || it.Problem != "" {
		return ""
	}

	if it.Owner != "" {
		return it.Maker() + " · part of " + it.Owner
	}

	return it.Maker()
}

// when is what makes a launchd job run; empty for anything else.
func (it Item) when() string {
	switch {
	case !it.Kind.launchdJob() || it.Problem != "" || it.Empty:
		return ""
	case it.Kind == KindGlobalDaemon:
		return it.Job.When("at startup")
	default:
		return it.Job.When("at login")
	}
}

// fieldNames are the names of the fields of the details, and
// fieldWidth the column they take: the widest of them as it is seen,
// and a gap, so that a longer name in another language still fits.
var fieldNames = []string{"Runs", "By", "When", "File", "From", "Signed", "Says", "Shown"}

func fieldWidth() int {
	const gap = 2

	widest := 0
	for _, n := range fieldNames {
		widest = max(widest, ui.StringWidth(n))
	}

	return widest + gap
}

// itemLines describes one item in lines of at most width columns:
// the short form for the pane, or everything with the property list.
func (s *screen) itemLines(item Item, width int, full bool) []string {
	th := s.theme
	sh := &sheet{width: width, full: full, name: th.Muted}

	sh.text(th.Title.Render(item.Label) + th.Muted.Render(" · "+item.Kind.one()+" · ") +
		s.tone(item.Standing().Tone).Render(standingPhrase(item)))

	// What stops it is said in full, even in the short form: a path
	// cut in the middle does not say whose service it is.
	for _, alert := range alerts(item, s.show) {
		for i, l := range ui.Wrap(alert, width-len(margin)) {
			mark := margin
			if i == 0 {
				mark = "! "
			}

			sh.lines = append(sh.lines, th.Warn.Render(mark+l))
		}
	}

	file := s.show(item.Path)
	if item.Link != "" {
		file += " -> " + item.Link
	}

	sh.field("Runs", item.runs())

	// Who made it is never cut: "not verified" must not be what a
	// narrow pane leaves out.
	if by := item.by(); by != "" {
		for i, l := range ui.Wrap(by, width-fieldWidth()) {
			name := "By"
			if i > 0 {
				name = ""
			}

			sh.lines = append(sh.lines, th.Muted.Render(ui.Fit(name, fieldWidth()))+l)
		}
	}

	sh.field("When", item.when())
	sh.field("File", file)

	// Where the item is known from, when that is not a property list
	// anyone can read: the reader should know how far to trust it.
	if !item.Kind.launchdJob() {
		sh.field("From", storeSource)
	}

	if full {
		signatureFields(item, sh.field)
	}

	// What can be done is said in full, even in the short form.
	for _, l := range ui.Wrap(hint(item), width) {
		sh.lines = append(sh.lines, th.Muted.Render(l))
	}

	if full && len(item.Job.Raw) > 0 {
		sh.lines = append(sh.lines, "", th.Heading("Property list"))

		for _, raw := range item.Job.Raw {
			sh.lines = append(sh.lines, ui.Wrap(raw, width)...)
		}
	}

	return sh.lines
}

// show shortens a path for display.
func (s *screen) show(path string) string { return showPath(s.deps.Env, path) }

// showPath shortens a path for display: ~ for the home directory, and
// in a sandbox the path as it would be on the Mac the sandbox stands
// for. What it returns is safe to print.
func showPath(e env.Env, path string) string {
	if short := e.Tilde(path); short != path || e.Root == "/" {
		return printable(short)
	}

	if rest, ok := strings.CutPrefix(path, e.Root); ok && strings.HasPrefix(rest, "/") {
		return printable(rest)
	}

	return printable(path)
}

// signatureFields adds what the full view says beyond the pane.
func signatureFields(item Item, field func(name, value string)) {
	sig := item.Signer

	switch sig.Status {
	case launchd.SignSigned:
		// The names are what the signature says. codesign displays
		// them and checks nothing, and neither does broom.
		signed := printable(sig.Authority) + ", as the signature says (not verified)"

		switch {
		case sig.Adhoc:
			signed = "ad hoc (no certificate)"
		case !sig.Issued():
			signed = "with a certificate Apple did not issue, named " + printable(sig.Authority) +
				": anybody can make one of any name"
		}

		if sig.Identifier != "" {
			signed += " · identifier " + printable(sig.Identifier)
		}

		field("Signed", signed)
	case launchd.SignUnsigned:
		field("Signed", "not signed")
	case launchd.SignMissing, launchd.SignUnknown:
	}

	if len(item.Job.Associated) > 0 {
		field("Says", "it belongs to "+printable(strings.Join(item.Job.Associated, ", ")))
	}

	if item.InSettings && item.Kind.launchdJob() {
		state := "listed in System Settings, switch on"
		if item.SettingsOff {
			state = "listed in System Settings, switch off"
		}

		field("Shown", state+"; read from "+storeSource)
	}
}

// alerts are the things about an item that stop it from running, or
// broom from changing it.
func alerts(item Item, show func(string) string) []string {
	var out []string

	if item.Problem != "" {
		out = append(out, strings.ToUpper(item.Problem[:1])+item.Problem[1:]+".")
	}

	if item.Empty {
		out = append(out, "Empty: the file defines nothing, and launchd ignores it.")

		switch {
		case item.State.Loaded:
			out = append(out, "A job of this name is loaded all the same: the file is left alone.")
		case !item.State.Known:
			out = append(out, "launchd could not be asked whether a job of this name is loaded.")
		}
	}

	out = append(out, clashAlerts(item, show)...)

	if item.Broken() {
		out = append(out, "The "+item.GoneWhat+" is gone: "+printable(item.Gone))

		if item.State.Running {
			out = append(out, fmt.Sprintf("It still runs (pid %d): the process outlived its file.", item.State.PID))
		} else if item.State.Loaded {
			out = append(out, "launchd still has it loaded, and nothing to run.")
		}
	}

	if item.Disabled {
		out = append(out, "Disabled: launchd will not load it (launchctl disable).")
	}

	if item.SettingsOff {
		out = append(out, "Switched off in "+settingsPath+".")
	}

	if item.Excluded {
		out = append(out, "Excluded in the broom configuration: broom leaves it alone.")
	}

	if item.HardLinked() {
		out = append(out, fmt.Sprintf("The file has %d names (hard links): it may be another service's property "+
			"list under a second name, so broom leaves it alone.", item.Names))
	}

	if item.Link != "" && item.Kind == KindUserAgent && item.Problem == "" {
		out = append(out, "A symbolic link: shown as what it leads to, and not changed through it.")
	}

	return out
}

// clashAlerts say whose service the label of an item really names.
// show shortens a path for display.
func clashAlerts(item Item, show func(string) string) []string {
	var out []string

	switch {
	case item.Foreign != "":
		out = append(out, "The service loaded under its label comes from "+show(item.Foreign)+".")
	case item.Unsourced:
		out = append(out, "A service is loaded under its label, and launchd does not say from which file.")
	}

	// The file the loaded service comes from is named already.
	var others []string

	for _, rival := range item.Rivals {
		if item.Foreign == "" || !sameFile(rival, item.Foreign) {
			others = append(others, rival)
		}
	}

	if n := len(others); n > 0 {
		also := show(others[0])
		if n > 1 {
			also += fmt.Sprintf(" and %d more", n-1)
		}

		out = append(out, "Its label is also defined by "+also+".")
	}

	if item.Session != "" && !item.Clash() {
		out = append(out, "Loaded in the background session ("+item.Session+"), which broom does not change.")
	}

	return out
}

// hint says what can be done about an item.
func hint(item Item) string {
	switch {
	case item.Kind != KindUserAgent:
		return "broom does not change this one. Switch it in " + settingsPath + " (o opens it)."
	case item.Clash():
		return "broom leaves it alone: a launchctl command names a label, not a file."
	case !changeable(item):
		return "broom leaves this one alone."
	case item.Empty && item.State.Known && !item.State.Loaded:
		return "x moves it to the Trash. Some applications leave an empty file on purpose, " +
			"so that an old agent is not installed again."
	case item.Empty:
		return "broom leaves this one alone."
	case item.Disabled && item.Broken():
		return "e enables it again. x moves its property list to the Trash."
	case item.Disabled:
		return "e enables it again."
	case item.Broken():
		return "x unloads it and moves its property list to the Trash. d only disables it."
	case item.SettingsOff:
		return "Switch it on in " + settingsPath + " (o opens it)."
	default:
		return "d disables it: unloads it now and keeps it from loading again. e undoes that."
	}
}

// window cuts a list of lines to the rows that fit, from the scroll
// position, and says where in the list the screen is. An empty answer
// means everything fits.
func (s *screen) window(lines []string, top *int, rows int) ([]string, string) {
	rows = max(rows, 1)
	s.scrollMax = rows

	*top = min(max(*top, 0), max(len(lines)-rows, 0))
	end := min(*top+rows, len(lines))

	if len(lines) <= rows {
		return lines, ""
	}

	return lines[*top:end], fmt.Sprintf("Lines %d to %d of %d. Scroll with the arrow keys.", *top+1, end, len(lines))
}

func (s *screen) viewDetails() []string {
	th := s.theme

	item := s.current()
	if item == nil {
		return nil
	}

	if s.detail == nil {
		s.detail = s.itemLines(*item, s.textWidth(), true)
	}

	const frame = 3 // a blank line above, a blank line and the position below

	visible, where := s.window(s.detail, &s.detailTop, s.height-frame)

	lines := make([]string, 0, len(visible)+frame)
	lines = append(lines, "")

	for _, l := range visible {
		lines = append(lines, margin+l)
	}

	return append(lines, "", margin+th.Muted.Render(where))
}

// confirmTitle names what is about to happen.
func confirmTitle(action Action, n int) string {
	switch {
	case n == 0:
		return "Nothing to " + strings.ToLower(action.Verb())
	case action == ActRemove:
		return "Move " + core.Plural(n, "property list") + " to the Trash"
	default:
		return action.Verb() + " " + core.Plural(n, "launch agent")
	}
}

// promise says what the action does and how it is taken back.
func promise(action Action) string {
	switch action {
	case ActDisable:
		return "Tells launchd not to load each agent again, and unloads it from this session. " +
			"Nothing is deleted; e enables it again."
	case ActEnable:
		return "Lets launchd load each agent again, and loads it now."
	case ActRemove:
		return "A broken agent is unloaded first; an empty file has nothing to unload. " +
			"Nothing is deleted: 'broom undo' puts a property list back."
	default:
		return ""
	}
}

// planLines names one plan with the exact commands it runs.
func (s *screen) planLines(p Plan) []string {
	th := s.theme
	room := s.textWidth() - len(margin) - len(margin)

	head := th.Title.Render(p.Item.Label)
	if p.Note != "" {
		head += th.Muted.Render("  " + p.Note)
	}

	lines := []string{ui.Fit(head, s.textWidth())}

	for _, step := range p.Steps {
		lines = append(lines, whole(step.Command.String(), room)...)
	}

	if p.Trash != nil {
		lines = append(lines, whole("move to the Trash: "+s.show(p.Trash.Finding.Path), room)...)
	}

	return lines
}

// whole lays a command out under its agent without leaving any of it
// out: what is confirmed has to be readable to the last character, so
// a long one continues on the next line instead of being cut. The
// break is by width alone, never at a word: a wrapper that breaks at
// white space swallows it, and a path may hold any number of spaces.
func whole(text string, room int) []string {
	const hang = "  "

	pieces := cut(text, max(room-len(hang), 1))
	lines := make([]string, 0, len(pieces))

	for i, piece := range pieces {
		if i > 0 {
			piece = hang + piece
		}

		lines = append(lines, margin+margin+piece)
	}

	return lines
}

// cut splits text into pieces of at most width columns and drops
// nothing: the pieces joined are the text.
func cut(text string, width int) []string {
	var (
		pieces []string
		piece  strings.Builder
		used   int
	)

	for _, r := range text {
		w := lipgloss.Width(string(r))

		if used+w > width && used > 0 {
			pieces = append(pieces, piece.String())
			piece.Reset()

			used = 0
		}

		piece.WriteRune(r)

		used += w
	}

	return append(pieces, piece.String())
}

// refusedLines names what was asked for and will not be done, with
// the reason in full.
func (s *screen) refusedLines() []string {
	var lines []string

	for _, p := range s.plans {
		if p.Refused == nil {
			continue
		}

		for i, l := range ui.Wrap("Left alone: "+p.Item.Label+": "+p.Refused.Error(), s.textWidth()-len(margin)) {
			mark := margin
			if i == 0 {
				mark = "! "
			}

			lines = append(lines, s.theme.Warn.Render(mark+l))
		}
	}

	return lines
}

func (s *screen) viewConfirm() []string {
	th := s.theme
	plans := accepted(s.plans)

	head := []string{"", margin + th.Heading(confirmTitle(s.action, len(plans)))}

	if len(plans) > 0 {
		for _, l := range ui.Wrap(promise(s.action), s.textWidth()) {
			head = append(head, margin+th.Muted.Render(l))
		}

		if s.deps.Env.Sandboxed {
			head = append(head, margin+th.Warn.Render(sandboxNotice))
		}
	}

	list := make([]string, 0, len(s.plans))

	for _, p := range plans {
		list = append(list, s.planLines(p)...)
	}

	list = append(list, s.refusedLines()...)

	tail := append([]string{""}, th.Answers(s.height, ui.Seconds(), margin, "run now", "go back")...)
	if len(plans) == 0 {
		tail = []string{"", margin + th.Muted.Render("Nothing to run. Press n to go back.")}
	}

	// The blank line above the list and the line below it.
	const frame = 2

	visible, where := s.window(list, &s.listTop, s.height-len(head)-len(tail)-frame)
	if where == "" && len(plans) > 0 {
		where = "Every command is written to the log before it runs."
	}

	lines := slices.Concat(head, []string{""})
	for _, l := range visible {
		lines = append(lines, margin+l)
	}

	if where != "" {
		lines = append(lines, margin+th.Muted.Render(where))
	}

	return slices.Concat(lines, tail)
}

func (s *screen) viewWorking() []string {
	th := s.theme
	done, total, current := s.progress.get()

	fraction := 0.0
	if total > 0 {
		fraction = float64(done) / float64(total)
	}

	return []string{
		"",
		margin + s.spin.View() + " " + th.Heading("Working"),
		"",
		margin + th.Bar(s.barWidth(), fraction),
		margin + th.Muted.Render(fmt.Sprintf("%d of %d agents", done, total)),
		"",
		margin + th.Muted.Render(current),
	}
}

// resultLines names one result with what each command did.
func (s *screen) resultLines(r Result) []string {
	th := s.theme
	room := s.textWidth() - len(margin) - len(margin)

	mark, style := "ok", th.Good
	if r.Err != nil {
		mark, style = wordFailed, th.Bad
	}

	head := style.Render(mark) + "  " + th.Title.Render(r.Plan.Item.Label)

	var lines []string

	if r.Err == nil {
		lines = append(lines, ui.Fit(head+th.Muted.Render("  "+r.Outcome()), s.textWidth()))
	} else {
		lines = append(lines, ui.Fit(head, s.textWidth()))

		// Why it failed is said in full, on as many lines as it takes.
		for _, l := range ui.Wrap(r.Err.Error(), room) {
			lines = append(lines, margin+margin+th.Warn.Render(l))
		}
	}

	for _, step := range r.Steps {
		lines = append(lines, whole(stepWord(step)+": "+step.Step.Command.String(), room)...)
	}

	if r.Trash != nil && r.Trash.Outcome == safedelete.OutcomeTrashed {
		lines = append(lines, whole("in the Trash: "+s.show(r.Trash.TrashPath), room)...)
	}

	return lines
}

func (s *screen) viewSummary() []string {
	th := s.theme

	if s.runErr != nil {
		return []string{
			"",
			margin + th.Label("Nothing was changed", th.Bad),
			margin + s.runErr.Error(),
		}
	}

	done, failed := 0, 0

	var list []string

	for _, r := range s.results {
		if r.Err != nil {
			failed++
		} else {
			done++
		}

		list = append(list, s.resultLines(r)...)
	}

	head := th.Heading("Done") + th.Muted.Render(" · ") +
		th.Accent.Render(fmt.Sprintf("%d %s", done, s.action.Past()))
	if failed > 0 {
		head = th.Label("Finished with problems", th.Warn) + th.Muted.Render(" · ") +
			th.Accent.Render(fmt.Sprintf("%d %s, %d failed", done, s.action.Past(), failed))
	}

	tail := []string{
		"",
		margin + th.Muted.Render("Log: "+s.deps.Env.Tilde(safedelete.LogPath(s.deps.Env))),
	}

	// The blank lines around the heading and the position line.
	const frame = 4

	visible, where := s.window(list, &s.listTop, s.height-len(tail)-frame)

	lines := []string{"", margin + head, ""}
	for _, l := range visible {
		lines = append(lines, margin+l)
	}

	if where != "" {
		lines = append(lines, margin+th.Muted.Render(where))
	}

	return append(lines, tail...)
}
