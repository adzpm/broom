package startup

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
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
		margin + s.spin.View() + " " + th.Heading(i18n.T("startup.reading")) +
			th.Muted.Render("  "+i18n.T("flow.nothing_changed")),
		"",
		margin + th.Bar(s.barWidth(), fraction),
		margin + th.Muted.Render(i18n.T("startup.looked_at", "done", done, "total", total)),
		"",
		margin + th.Muted.Render(current),
	}
}

func (s *screen) viewReview() string {
	th := s.theme

	if len(s.inv.Items) == 0 {
		lines := []string{"", margin + th.Heading(i18n.T("startup.nothing")), ""}
		if s.scanErr != nil {
			lines = []string{
				"", margin + th.Label(i18n.T("flow.scan_failed"), th.Bad) + " " +
					th.Text.Render(i18n.Text(s.scanErr.Error())), "",
			}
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
			parts = append(parts, kind.short(n))
		}
	}

	line := " " + th.Title.Render(strings.Join(parts, th.Muted.Render(" · ")))

	if checked, _, _, _ := s.tree.Totals(); checked > 0 {
		line += th.Muted.Render("   ") + th.Accent.Render(i18n.N("startup.selected", checked))
	}

	if filter := s.tree.Filter(); filter != "" {
		line += th.Muted.Render("   "+i18n.T("flow.filter")+" ") + filter + th.Muted.Render(" "+i18n.T("flow.esc_clears"))
	}

	return line
}

// short counts the items of a kind in the bottom line.
func (k Kind) short(n int) string {
	switch k {
	case KindUserAgent:
		return i18n.N("startup.short_yours", n)
	case KindLoginItem:
		return i18n.N("startup.short_login", n)
	case KindBackground:
		return i18n.N("startup.short_in_apps", n)
	case KindGlobalAgent:
		return i18n.N("startup.short_agents_for_all", n)
	case KindGlobalDaemon:
		return i18n.N("startup.short_daemons", n)
	default:
		return i18n.N("startup.short_other", n)
	}
}

// one names a single item of the kind.
func (k Kind) one() string {
	switch k {
	case KindUserAgent:
		return i18n.T("startup.one_user_agent")
	case KindLoginItem:
		return i18n.T("startup.one_login_item")
	case KindBackground:
		return i18n.T("startup.one_background")
	case KindGlobalAgent:
		return i18n.T("startup.one_global_agent")
	case KindGlobalDaemon:
		return i18n.T("startup.one_global_daemon")
	default:
		return i18n.T("startup.one_item")
	}
}

// about says what the items of a kind are and who may change them.
func (k Kind) about() string {
	settings, caveat := i18n.T("startup.settings_path"), i18n.T("startup.store_caveat")

	switch k {
	case KindUserAgent:
		return i18n.T("startup.about_user_agents")
	case KindLoginItem:
		return i18n.T("startup.about_login_items", "settings", settings, "caveat", caveat)
	case KindBackground:
		return i18n.T("startup.about_background", "settings", settings, "caveat", caveat)
	case KindGlobalAgent:
		return i18n.T("startup.about_global_agents", "settings", settings)
	case KindGlobalDaemon:
		return i18n.T("startup.about_global_daemons", "settings", settings)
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
		lines = append(lines, th.Title.Render(i18n.Text(data.Title()))+
			th.Muted.Render(" · "+i18n.N("flow.items", len(n.Children))))
		lines = append(lines, ui.Wrap(th.Muted.Render(data.about()), inner)...)
	case string:
		lines = append(lines, th.Warn.Render(i18n.T("startup.not_read")))
		lines = append(lines, ui.Wrap(i18n.Text(data), inner)...)
	default:
		lines = append(lines, th.Title.Render(n.Label))
		lines = append(lines, ui.Wrap(th.Muted.Render(i18n.T("startup.macos_itself", "what", i18n.Text(n.Badge))), inner)...)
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
			return i18n.T("startup.running_pid", "pid", strconv.Itoa(item.State.PID))
		}
	case wordLoaded:
		if exit := item.State.LastExit; exit != "" && exit != "0" && !strings.HasPrefix(exit, "(") {
			return i18n.T("startup.loaded_exit", "code", exit)
		}

		return i18n.T("startup.loaded_not_running")
	}

	return i18n.Text(word)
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
		return i18n.T("startup.part_of", "maker", i18n.Text(it.Maker()), "owner", it.Owner)
	}

	return i18n.Text(it.Maker())
}

// when is what makes a launchd job run; empty for anything else.
func (it Item) when() string {
	switch {
	case !it.Kind.launchdJob() || it.Problem != "" || it.Empty:
		return ""
	case it.Kind == KindGlobalDaemon:
		return i18n.Text(it.Job.When("at startup"))
	default:
		return i18n.Text(it.Job.When("at login"))
	}
}

// fieldNames are the names of the fields of the details, and
// fieldWidth the column they take: the widest of them as it is seen,
// and a gap, so that a longer name in another language still fits.
func fieldNames() []string {
	return []string{
		i18n.T("startup.field_runs"), i18n.T("startup.field_by"), i18n.T("startup.field_when"),
		i18n.T("startup.field_file"), i18n.T("startup.field_from"), i18n.T("startup.field_signed"),
		i18n.T("startup.field_says"), i18n.T("startup.field_shown"),
	}
}

func fieldWidth() int {
	const gap = 2

	widest := 0
	for _, n := range fieldNames() {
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

	sh.field(i18n.T("startup.field_runs"), i18n.Text(item.runs()))

	// Who made it is never cut: "not verified" must not be what a
	// narrow pane leaves out.
	if by := item.by(); by != "" {
		for i, l := range ui.Wrap(by, width-fieldWidth()) {
			name := i18n.T("startup.field_by")
			if i > 0 {
				name = ""
			}

			sh.lines = append(sh.lines, th.Muted.Render(ui.Fit(name, fieldWidth()))+l)
		}
	}

	sh.field(i18n.T("startup.field_when"), item.when())
	sh.field(i18n.T("startup.field_file"), file)

	// Where the item is known from, when that is not a property list
	// anyone can read: the reader should know how far to trust it.
	if !item.Kind.launchdJob() {
		sh.field(i18n.T("startup.field_from"), i18n.T("startup.store_source"))
	}

	if full {
		signatureFields(item, sh.field)
	}

	// What can be done is said in full, even in the short form.
	for _, l := range ui.Wrap(hint(item), width) {
		sh.lines = append(sh.lines, th.Muted.Render(l))
	}

	if full && len(item.Job.Raw) > 0 {
		sh.lines = append(sh.lines, "", th.Heading(i18n.T("startup.property_list")))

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
		signed := i18n.T("startup.signed_by", "authority", printable(sig.Authority))

		switch {
		case sig.Adhoc:
			signed = i18n.T("startup.signed_adhoc")
		case !sig.Issued():
			signed = i18n.T("startup.signed_not_apple", "authority", printable(sig.Authority))
		}

		if sig.Identifier != "" {
			signed = i18n.T("startup.signed_identifier", "signed", signed, "identifier", printable(sig.Identifier))
		}

		field(i18n.T("startup.field_signed"), signed)
	case launchd.SignUnsigned:
		field(i18n.T("startup.field_signed"), i18n.T("startup.not_signed"))
	case launchd.SignMissing, launchd.SignUnknown:
	}

	if len(item.Job.Associated) > 0 {
		field(i18n.T("startup.field_says"), i18n.T("startup.belongs_to",
			"ids", printable(strings.Join(item.Job.Associated, ", "))))
	}

	if item.InSettings && item.Kind.launchdJob() {
		state := i18n.T("startup.shown_on")
		if item.SettingsOff {
			state = i18n.T("startup.shown_off")
		}

		field(i18n.T("startup.field_shown"), i18n.T("startup.shown", "state", state,
			"source", i18n.T("startup.store_source")))
	}
}

// alerts are the things about an item that stop it from running, or
// broom from changing it.
func alerts(item Item, show func(string) string) []string {
	var out []string

	if item.Problem != "" {
		out = append(out, i18n.T("startup.problem", "problem", capital(i18n.Text(item.Problem))))
	}

	if item.Empty {
		out = append(out, i18n.T("startup.empty"))

		switch {
		case item.State.Loaded:
			out = append(out, i18n.T("startup.empty_loaded"))
		case !item.State.Known:
			out = append(out, i18n.T("startup.empty_unknown"))
		}
	}

	out = append(out, clashAlerts(item, show)...)

	if item.Broken() {
		out = append(out, i18n.T("startup.gone", "what", i18n.Text(item.GoneWhat), "path", printable(item.Gone)))

		if item.State.Running {
			out = append(out, i18n.T("startup.still_runs", "pid", strconv.Itoa(item.State.PID)))
		} else if item.State.Loaded {
			out = append(out, i18n.T("startup.still_loaded"))
		}
	}

	if item.Disabled {
		out = append(out, i18n.T("startup.disabled"))
	}

	if item.SettingsOff {
		out = append(out, i18n.T("startup.switched_off_in", "settings", i18n.T("startup.settings_path")))
	}

	if item.Excluded {
		out = append(out, i18n.T("startup.excluded"))
	}

	if item.HardLinked() {
		out = append(out, i18n.N("startup.hard_links", item.Names))
	}

	if item.Link != "" && item.Kind == KindUserAgent && item.Problem == "" {
		out = append(out, i18n.T("startup.symlink"))
	}

	return out
}

// clashAlerts say whose service the label of an item really names.
// show shortens a path for display.
func clashAlerts(item Item, show func(string) string) []string {
	var out []string

	switch {
	case item.Foreign != "":
		out = append(out, i18n.T("startup.foreign", "path", show(item.Foreign)))
	case item.Unsourced:
		out = append(out, i18n.T("startup.unsourced"))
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
			also = i18n.N("startup.and_more", n-1, "path", also)
		}

		out = append(out, i18n.T("startup.also_defined", "path", also))
	}

	if item.Session != "" && !item.Clash() {
		out = append(out, i18n.T("startup.background_session", "session", item.Session))
	}

	return out
}

// hint says what can be done about an item.
func hint(item Item) string {
	switch {
	case item.Kind != KindUserAgent:
		return i18n.T("startup.hint_not_yours", "settings", i18n.T("startup.settings_path"))
	case item.Clash():
		return i18n.T("startup.hint_clash")
	case !changeable(item):
		return i18n.T("startup.hint_alone")
	case item.Empty && item.State.Known && !item.State.Loaded:
		return i18n.T("startup.hint_empty")
	case item.Empty:
		return i18n.T("startup.hint_alone")
	case item.Disabled && item.Broken():
		return i18n.T("startup.hint_disabled_broken")
	case item.Disabled:
		return i18n.T("startup.hint_disabled")
	case item.Broken():
		return i18n.T("startup.hint_broken")
	case item.SettingsOff:
		return i18n.T("startup.hint_settings_off", "settings", i18n.T("startup.settings_path"))
	default:
		return i18n.T("startup.hint_default")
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

	return lines[*top:end], i18n.T("startup.lines_of", "from", *top+1, "to", end, "total", len(lines))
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
	case n == 0 && action == ActDisable:
		return i18n.T("startup.nothing_to_disable")
	case n == 0 && action == ActEnable:
		return i18n.T("startup.nothing_to_enable")
	case n == 0:
		return i18n.T("startup.nothing_to_remove")
	case action == ActRemove:
		return i18n.N("startup.confirm_remove", n)
	case action == ActEnable:
		return i18n.N("startup.confirm_enable", n)
	default:
		return i18n.N("startup.confirm_disable", n)
	}
}

// promise says what the action does and how it is taken back.
func promise(action Action) string {
	switch action {
	case ActDisable:
		return i18n.T("startup.promise_disable")
	case ActEnable:
		return i18n.T("startup.promise_enable")
	case ActRemove:
		return i18n.T("startup.promise_remove")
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
		head += th.Muted.Render("  " + i18n.Text(p.Note))
	}

	lines := []string{ui.Fit(head, s.textWidth())}

	for _, step := range p.Steps {
		lines = append(lines, whole(step.Command.String(), room)...)
	}

	if p.Trash != nil {
		lines = append(lines, whole(i18n.T("startup.move_to_trash", "path", s.show(p.Trash.Finding.Path)), room)...)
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

		for i, l := range ui.Wrap(i18n.T("startup.left_alone", "label", p.Item.Label, "reason", i18n.Text(p.Refused.Error())),
			s.textWidth()-len(margin)) {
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
			head = append(head, margin+th.Warn.Render(i18n.T("startup.sandbox_notice")))
		}
	}

	list := make([]string, 0, len(s.plans))

	for _, p := range plans {
		list = append(list, s.planLines(p)...)
	}

	list = append(list, s.refusedLines()...)

	tail := append([]string{""}, th.Answers(s.height, ui.Seconds(), margin, i18n.T("startup.answer_run"),
		i18n.T("flow.answer_back"))...)
	if len(plans) == 0 {
		tail = []string{"", margin + th.Muted.Render(i18n.T("startup.nothing_to_run"))}
	}

	// The blank line above the list and the line below it.
	const frame = 2

	visible, where := s.window(list, &s.listTop, s.height-len(head)-len(tail)-frame)
	if where == "" && len(plans) > 0 {
		where = i18n.T("startup.logged_first")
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
		margin + s.spin.View() + " " + th.Heading(i18n.T("startup.working")),
		"",
		margin + th.Bar(s.barWidth(), fraction),
		margin + th.Muted.Render(i18n.N("startup.agents_progress", total, "done", done)),
		"",
		margin + th.Muted.Render(current),
	}
}

// resultLines names one result with what each command did.
func (s *screen) resultLines(r Result) []string {
	th := s.theme
	room := s.textWidth() - len(margin) - len(margin)

	mark, style := i18n.T("startup.ok"), th.Good
	if r.Err != nil {
		mark, style = i18n.Text(wordFailed), th.Bad
	}

	head := style.Render(mark) + "  " + th.Title.Render(r.Plan.Item.Label)

	var lines []string

	if r.Err == nil {
		lines = append(lines, ui.Fit(head+th.Muted.Render("  "+i18n.Text(r.Outcome())), s.textWidth()))
	} else {
		lines = append(lines, ui.Fit(head, s.textWidth()))

		// Why it failed is said in full, on as many lines as it takes.
		for _, l := range ui.Wrap(i18n.Text(r.Err.Error()), room) {
			lines = append(lines, margin+margin+th.Warn.Render(l))
		}
	}

	for _, step := range r.Steps {
		lines = append(lines, whole(i18n.Text(stepWord(step))+": "+step.Step.Command.String(), room)...)
	}

	if r.Trash != nil && r.Trash.Outcome == safedelete.OutcomeTrashed {
		lines = append(lines, whole(i18n.T("startup.in_the_trash", "path", s.show(r.Trash.TrashPath)), room)...)
	}

	return lines
}

func (s *screen) viewSummary() []string {
	th := s.theme

	if s.runErr != nil {
		return []string{
			"",
			margin + th.Label(i18n.T("startup.nothing_changed"), th.Bad),
			margin + i18n.Text(s.runErr.Error()),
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

	head := th.Heading(i18n.T("flow.done")) + th.Muted.Render(" · ") + th.Accent.Render(s.action.done(done))
	if failed > 0 {
		head = th.Label(i18n.T("flow.done_with_problems"), th.Warn) + th.Muted.Render(" · ") +
			th.Accent.Render(i18n.N("startup.done_failed", failed, "done", s.action.done(done)))
	}

	tail := []string{
		"",
		margin + th.Muted.Render(i18n.T("cli.undo.log", "log", s.deps.Env.Tilde(safedelete.LogPath(s.deps.Env)))),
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

// capital puts the first letter of a text in capitals, the way the
// language in force does.
func capital(text string) string {
	for i, r := range text {
		if i == 0 {
			size := utf8.RuneLen(r)

			return i18n.Upper(i18n.Lang(), text[:size]) + text[size:]
		}
	}

	return text
}
