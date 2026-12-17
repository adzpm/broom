package diskusage

// The removal of local Time Machine snapshots in the interface: from
// the page of a volume, x looks at the snapshots selected once more
// and shows the confirmation (what it costs, the exact commands, what
// stays and why); y runs the commands, and the summary says what is
// gone by the list read afterwards. It is the startup module's
// confirmation of commands, with the words of snapshots.

import (
	"context"
	"slices"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// snapState is where the removal of snapshots is.
type snapState int

const (
	// snapChecking: the snapshots are looked at before the confirmation.
	snapChecking snapState = iota
	snapConfirm
	snapWorking
	snapSummary
)

type (
	// snapPlannedMsg brings the plans, and whether macOS says that no
	// Time Machine disk is set up.
	snapPlannedMsg struct {
		run    int
		plans  []SnapPlan
		noDisk bool
	}
	// snapDoneMsg brings what the commands did.
	snapDoneMsg struct {
		run     int
		outcome SnapOutcome
		err     error
	}
	snapTickMsg struct{ run int }
	// snapClosedMsg: the removal is over, and the page of the volume
	// is shown again; removed tells whether a command ran.
	snapClosedMsg struct{ ran bool }
)

// snapKeys are the keys of the removal.
type snapKeys struct {
	Confirm, Decline, Stop, Done, Back key.Binding
	Up, Down, PageUp, PageDown         key.Binding
}

func newSnapKeys() snapKeys {
	return snapKeys{
		Confirm: key.NewBinding(key.WithKeys("y"), key.WithHelp("y", i18n.T("keys.yes_remove"))),
		// The answer that is taken without a word is no: enter goes
		// back too.
		Decline: key.NewBinding(key.WithKeys("n", "esc", "enter"), key.WithHelp("n/esc", i18n.T("keys.go_back"))),
		// During a removal, esc, q and Ctrl-C all say that the command
		// that runs is let finish, and stop what would come after it.
		Stop: key.NewBinding(key.WithKeys("esc", "q", "ctrl+c"), key.WithHelp("esc", i18n.T("keys.stop_the_rest"))),
		Done: key.NewBinding(key.WithKeys("enter", "esc"), key.WithHelp("enter", i18n.T("keys.back"))),
		Back: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.back"))),

		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.scroll_up"))),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.scroll_down"))),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+b"), key.WithHelp("pgup", i18n.T("keys.page_up"))),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+f"), key.WithHelp("pgdn", i18n.T("keys.page_down"))),
	}
}

// snapProgress is written by the work and read by the view.
type snapProgress struct {
	mu          sync.Mutex
	done, total int
	current     string
}

func (p *snapProgress) set(done, total int, current string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.done, p.total, p.current = done, total, current
}

func (p *snapProgress) get() (int, int, string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.done, p.total, p.current
}

// snapFlow is the removal of the snapshots selected on the page of a
// volume.
type snapFlow struct {
	deps  ui.Deps
	theme ui.Theme
	keys  snapKeys
	spin  spinner.Model
	work  snapshotWork

	state         snapState
	width, height int
	run           int
	cancel        context.CancelFunc
	progress      *snapProgress

	chosen  []Snapshot
	plans   []SnapPlan
	noDisk  bool
	outcome SnapOutcome
	runErr  error

	listTop   int
	scrollMax int
	// letting tells that a stop was asked during the removal: the
	// command that runs is let finish, and the screen says so.
	letting bool
}

// snapshotWorkFor builds the work of a removal: a variable for tests.
var snapshotWorkFor = newSnapshotWork

// newSnapFlow starts the removal of the snapshots chosen: it looks at
// them first, and shows the confirmation when it has.
func newSnapFlow(deps ui.Deps, theme ui.Theme, chosen []Snapshot) (*snapFlow, tea.Cmd) {
	f := &snapFlow{
		deps:     deps,
		theme:    theme,
		keys:     newSnapKeys(),
		spin:     ui.NewSpinner(theme),
		work:     snapshotWorkFor(deps.Env, deps.Config),
		chosen:   chosen,
		progress: &snapProgress{},
		run:      number(),
	}

	run, work := f.run, f.work

	return f, tea.Batch(ui.SpinnerTick(f.spin), func() tea.Msg {
		ctx := context.Background()
		plans := work.Plan(ctx, chosen)

		return snapPlannedMsg{run: run, plans: plans, noDisk: work.noTimeMachineDisk(ctx)}
	})
}

// Busy reports whether commands are running.
func (f *snapFlow) Busy() bool { return f.state == snapWorking }

// Status describes the state for the masthead.
func (f *snapFlow) Status() string {
	switch f.state {
	case snapChecking:
		return i18n.T("diskusage.status_checking")
	case snapConfirm:
		return i18n.T("flow.status_confirm")
	case snapWorking:
		return i18n.T("diskusage.status_removing")
	case snapSummary:
		return i18n.T("flow.done")
	default:
		return ""
	}
}

// Keys lists the bindings of the current state.
func (f *snapFlow) Keys() [][]key.Binding {
	k := f.keys
	scroll := []key.Binding{k.Up, k.Down, k.PageUp, k.PageDown}

	switch f.state {
	case snapChecking:
		return [][]key.Binding{{k.Back}}
	case snapConfirm:
		if len(acceptedSnaps(f.plans)) == 0 {
			return [][]key.Binding{{k.Decline}, scroll}
		}

		return [][]key.Binding{{k.Confirm, k.Decline}, scroll}
	case snapWorking:
		return [][]key.Binding{{k.Stop}}
	case snapSummary:
		return [][]key.Binding{{k.Done}, scroll}
	default:
		return nil
	}
}

// Update handles a message.
func (f *snapFlow) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if f.state != snapChecking && f.state != snapWorking {
			return nil
		}

		var cmd tea.Cmd

		f.spin, cmd = f.spin.Update(msg)

		return cmd
	case snapTickMsg:
		if msg.run != f.run || f.state != snapWorking {
			return nil
		}

		return f.tick()
	case snapPlannedMsg:
		if msg.run == f.run && f.state == snapChecking {
			f.plans, f.noDisk, f.state, f.listTop = msg.plans, msg.noDisk, snapConfirm, 0
		}
	case snapDoneMsg:
		if msg.run == f.run && f.state == snapWorking {
			f.outcome, f.runErr, f.state, f.listTop = msg.outcome, msg.err, snapSummary, 0
		}
	case tea.KeyPressMsg:
		return f.key(msg)
	}

	return nil
}

// View renders the removal into width by height.
func (f *snapFlow) View(width, height int) string {
	f.width, f.height = width, height

	var lines []string

	switch f.state {
	case snapChecking:
		lines = []string{"", margin + f.spin.View() + " " + f.theme.Heading(i18n.T("diskusage.snap_checking")),
			margin + f.theme.Muted.Render(i18n.T("flow.nothing_changed"))}
	case snapConfirm:
		lines = f.viewConfirm()
	case snapWorking:
		lines = f.viewWorking()
	case snapSummary:
		lines = f.viewSummary()
	}

	return ui.Box(lines, width, height)
}

func (f *snapFlow) tick() tea.Cmd {
	run := f.run

	return tea.Tick(refresh, func(time.Time) tea.Msg { return snapTickMsg{run: run} })
}

func (f *snapFlow) key(msg tea.KeyPressMsg) tea.Cmd {
	k := f.keys

	switch f.state {
	case snapChecking:
		if key.Matches(msg, k.Back) {
			f.run = number()

			return closeSnaps(false)
		}
	case snapConfirm:
		switch {
		case key.Matches(msg, k.Confirm) && len(acceptedSnaps(f.plans)) > 0:
			return f.start()
		case key.Matches(msg, k.Decline):
			return closeSnaps(false)
		default:
			f.scroll(msg)
		}
	case snapWorking:
		if key.Matches(msg, k.Stop) && f.cancel != nil {
			// A command that has started is let finish; what would
			// come after it does not run. Said on the screen.
			f.cancel()
			f.letting = true
		}
	case snapSummary:
		if key.Matches(msg, k.Done) {
			return closeSnaps(true)
		}

		f.scroll(msg)
	}

	return nil
}

func closeSnaps(ran bool) tea.Cmd {
	return func() tea.Msg { return snapClosedMsg{ran: ran} }
}

// scroll moves the list of a confirmation or a summary; the view
// clamps it.
func (f *snapFlow) scroll(msg tea.KeyPressMsg) {
	k, page := f.keys, max(f.scrollMax, 1)

	switch {
	case key.Matches(msg, k.Up):
		f.listTop--
	case key.Matches(msg, k.Down):
		f.listTop++
	case key.Matches(msg, k.PageUp):
		f.listTop -= page
	case key.Matches(msg, k.PageDown):
		f.listTop += page
	}

	f.listTop = max(f.listTop, 0)
}

// start runs the commands of the plans that were confirmed. The log is
// opened first: without it, nothing runs.
func (f *snapFlow) start() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())

	f.cancel = cancel
	f.run = number()
	f.state = snapWorking
	f.progress = &snapProgress{}

	todo := acceptedSnaps(f.plans)
	run, work, prog, e := f.run, f.work, f.progress, f.deps.Env

	prog.set(0, len(todo), "")

	return tea.Batch(ui.SpinnerTick(f.spin), f.tick(), func() tea.Msg {
		// The program waits for this before it exits, and its end stops
		// only what would come after the command in hand.
		release := ui.Hold(cancel)
		defer release()

		journal, err := safedelete.OpenStateLog(e)
		if err != nil {
			return snapDoneMsg{run: run, err: err}
		}

		defer func() { _ = journal.Close() }()

		outcome := work.Execute(ctx, todo, journal, func(done int, p SnapPlan) {
			prog.set(done, len(todo), snapshotDate(p.Snapshot))
		})

		return snapDoneMsg{run: run, outcome: outcome}
	})
}

func (f *snapFlow) textWidth() int { return max(f.width-len(margin)-len(margin), 1) }

// window is the part of a list that fits in rows, and the line that
// says where it is when it does not all fit.
func (f *snapFlow) window(lines []string, rows int) ([]string, string) {
	rows = max(rows, 1)
	f.scrollMax = rows

	f.listTop = min(max(f.listTop, 0), max(len(lines)-rows, 0))
	end := min(f.listTop+rows, len(lines))

	if len(lines) <= rows {
		return lines, ""
	}

	return lines[f.listTop:end], i18n.T("diskusage.lines_of", "from", f.listTop+1, "to", end, "total", len(lines))
}

// wrapped lays a sentence out in a style, a margin before each line.
func (f *snapFlow) wrapped(text string, width int, render func(...string) string) []string {
	wrapped := ui.Wrap(text, width)
	out := make([]string, 0, len(wrapped))

	for _, l := range wrapped {
		out = append(out, margin+render(l))
	}

	return out
}

func (f *snapFlow) viewConfirm() []string {
	th := f.theme
	todo := acceptedSnaps(f.plans)

	title := i18n.T("diskusage.snap_nothing")
	if len(todo) > 0 {
		title = i18n.N("diskusage.snap_confirm", len(todo))
	}

	head := []string{"", margin + th.Heading(title)}

	if len(todo) > 0 {
		for _, l := range snapWarning(len(todo), f.noDisk) {
			head = append(head, f.wrapped(l, f.textWidth(), th.Warn.Render)...)
		}

		if f.deps.Env.Sandboxed {
			head = append(head, f.wrapped(i18n.T("diskusage.snap_sandbox"), f.textWidth(), th.Muted.Render)...)
		}
	}

	list := make([]string, 0, len(f.plans)*3) //nolint:mnd // a snapshot takes three lines

	for _, p := range todo {
		list = append(list, f.planLines(p)...)
	}

	list = append(list, f.refusedLines()...)

	tail := append([]string{""}, th.Answers(f.height, ui.Seconds(), margin, i18n.T("diskusage.answer_remove"),
		i18n.T("flow.answer_back"))...)
	if len(todo) == 0 {
		tail = []string{"", margin + th.Muted.Render(i18n.T("diskusage.snap_nothing_text"))}
	}

	// The blank line above the list and the line below it.
	const frame = 2

	visible, where := f.window(list, f.height-len(head)-len(tail)-frame)
	if where == "" && len(todo) > 0 {
		where = i18n.T("startup.logged_first")
	}

	lines := slices.Concat(head, []string{""})
	for _, l := range visible {
		lines = append(lines, margin+l)
	}

	if where != "" {
		lines = append(lines, margin+th.Muted.Render(ui.Fit(where, f.textWidth())))
	}

	return slices.Concat(lines, tail)
}

// planLines name a snapshot (when it was taken, the volume, its name)
// and the exact command that removes it, whole: what is confirmed has
// to be readable to the last character.
func (f *snapFlow) planLines(p SnapPlan) []string {
	th := f.theme
	room := max(f.textWidth()-len(margin), 1)

	lines := make([]string, 0, 3) //nolint:mnd // when and where, the name, the command
	lines = append(lines, ui.Fit(th.Title.Render(snapshotDate(p.Snapshot))+
		th.Muted.Render("  "+i18n.T("diskusage.snap_on", "volume", core.Visible(p.Snapshot.Volume))), f.textWidth()))

	for _, piece := range ui.Wrap(core.Visible(p.Snapshot.Name), room) {
		lines = append(lines, margin+th.Text.Render(piece))
	}

	for _, piece := range ui.Wrap(p.String(), room) {
		lines = append(lines, margin+th.Title.Render(piece))
	}

	return lines
}

// refusedLines name what was chosen and stays, with the reason in full.
func (f *snapFlow) refusedLines() []string {
	var lines []string

	for _, p := range f.plans {
		if p.Refused == nil {
			continue
		}

		text := i18n.T("diskusage.snap_left_alone", "snapshot", snapshotDate(p.Snapshot),
			"reason", core.OneLine(i18n.Text(p.Refused.Error())))

		for i, l := range ui.Wrap(text, f.textWidth()-len(margin)) {
			mark := margin
			if i == 0 {
				mark = "! "
			}

			lines = append(lines, f.theme.Warn.Render(mark+l))
		}
	}

	return lines
}

func (f *snapFlow) viewWorking() []string {
	th := f.theme
	done, total, current := f.progress.get()

	fraction := 0.0
	if total > 0 {
		fraction = float64(done) / float64(total)
	}

	const share = 2 // the bar takes half the width

	lines := make([]string, 0, 12) //nolint:mnd // the lines of progress and the note
	lines = append(lines,
		"",
		margin+f.spin.View()+" "+th.Heading(i18n.T("diskusage.snap_working")),
		"",
		margin+th.Lane(max(f.textWidth()/share, 1), fraction),
		margin+th.Muted.Render(i18n.N("diskusage.snap_progress", total, "done", done)),
		"",
		margin+th.Muted.Render(current),
		"",
	)

	// tmutil takes 5 to 30 s, at most ten minutes, and is let finish:
	// said all along, and more firmly once a stop was asked.
	note, style := i18n.T("diskusage.snap_let_finish"), th.Muted
	if f.letting {
		note, style = i18n.T("diskusage.snap_letting_finish"), th.Warn
	}

	return append(lines, f.wrapped(note, f.textWidth(), style.Render)...)
}

// resultLines say what became of one snapshot: the command that ran,
// and whether the list read afterwards still has it.
func (f *snapFlow) resultLines(r SnapResult) []string {
	th := f.theme
	room := f.textWidth() - len(margin)

	style := th.Good

	switch {
	case snapRemoved(r):
	case r.Ran && !r.GoneKnown:
		style = th.Warn
	default:
		style = th.Bad
	}

	word, text := resultWords(r)
	text = core.OneLine(text)

	lines := []string{ui.Fit(style.Render(word)+"  "+th.Title.Render(snapshotDate(r.Plan.Snapshot))+"  "+
		th.Text.Render(core.Visible(r.Plan.Snapshot.Name)), f.textWidth())}

	for _, l := range ui.Wrap(text, max(room, 1)) {
		lines = append(lines, margin+th.Muted.Render(l))
	}

	if r.Ran {
		for _, l := range ui.Wrap(i18n.Text("ran")+": "+r.Plan.String(), max(room, 1)) {
			lines = append(lines, margin+th.Muted.Render(l))
		}
	}

	return lines
}

func (f *snapFlow) viewSummary() []string {
	th := f.theme

	if f.runErr != nil {
		lines := make([]string, 0, 3) //nolint:mnd // a gap, the heading, the reason
		lines = append(lines, "", margin+th.Label(i18n.T("startup.nothing_changed"), th.Bad))

		return append(lines, f.wrapped(i18n.Text(errLogOpen.Error())+": "+core.OneLine(f.runErr.Error()),
			f.textWidth(), th.Text.Render)...)
	}

	var list []string

	for _, r := range f.outcome.Results {
		list = append(list, f.resultLines(r)...)
	}

	c := countResults(f.outcome)

	head := th.Heading(i18n.T("flow.done")) + th.Muted.Render(" · ") + th.Accent.Render(c.sentence())
	if c.failed+c.unchecked > 0 {
		head = th.Label(i18n.T("flow.done_with_problems"), th.Warn) + th.Muted.Render(" · ") +
			th.Accent.Render(c.sentence())
	}

	var free []string

	if c.partly {
		free = append(free, f.wrapped(i18n.T("diskusage.snap_partly"), f.textWidth(), th.Warn.Render)...)
	}

	for _, line := range freeLines(f.outcome) {
		free = append(free, f.wrapped(line, f.textWidth(), th.Muted.Render)...)
	}

	tail := make([]string, 0, len(free)+2) //nolint:mnd // a gap and the log
	tail = append(tail, "")
	tail = append(tail, free...)
	tail = append(tail, margin+th.Muted.Render(ui.Fit(i18n.T("cli.undo.log",
		"log", f.deps.Env.Tilde(safedelete.LogPath(f.deps.Env))), f.textWidth())))

	// The blank lines around the heading and the position line.
	const frame = 4

	visible, where := f.window(list, f.height-len(tail)-frame)

	lines := []string{"", margin + head, ""}
	for _, l := range visible {
		lines = append(lines, margin+l)
	}

	if where != "" {
		lines = append(lines, margin+th.Muted.Render(ui.Fit(where, f.textWidth())))
	}

	return append(lines, tail...)
}
