package ui

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/why"
)

// FlowConfig describes a cleanup flow to a module's liking.
type FlowConfig struct {
	// Title is the screen title.
	Title string
	// Rules are the rules the findings refer to.
	Rules []core.Rule
	// Scan produces the findings. It runs off the interface goroutine.
	Scan func(ctx context.Context, emit func(ScanEvent)) ([]core.Finding, error)
	// Group arranges findings into a tree. Nil groups them by category
	// and rule, see GroupByRule.
	Group func(findings []core.Finding, rules map[string]core.Rule) []*Node

	// RuleFor returns the rule the engine judges a finding by, for a
	// module whose rules are narrowed to each finding at scan time.
	// Nil looks the rule up by the finding's RuleID.
	RuleFor func(f core.Finding) core.Rule
	// InUse is asked, right before the confirmation, which of the
	// checked findings are open in a running process now, by path, with
	// what holds each. One that was not marked in use at the scan is
	// marked now, unchecked and left out, so it is never taken
	// silently. Nil skips the check.
	InUse func(ctx context.Context, findings []core.Finding) (map[string]string, error)
	// Details describes a node for the details pane, a pane of width
	// columns: each line starts after the margin of two cells and ends
	// before the one at the right. Nil, or a nil result, gives the
	// standard pane.
	Details func(n *Node, width int) []string
	// GrowDetails lets the details pane under the tree take the rows the
	// tree does not use, as many as its text needs, where the standard
	// pane has a fixed height. For a flow whose details are long and
	// whose tree is short (the uninstaller's).
	GrowDetails bool

	// ScanRules, when set, is asked after every scan for the rules the
	// findings of that scan refer to; they replace Rules. It is for a
	// module that writes its rules while it scans (the uninstaller
	// declares, per application, exactly the entries the scan matched).
	ScanRules func() []core.Rule
	// Summary, when set, adds lines of the module's own to the summary
	// of a run: what went where, how to bring it back. It gets the
	// results and the number of rows that are free, and what it
	// returns beyond those rows is cut.
	Summary func(results []safedelete.Result, rows int) []string
	// Prepare, when set, gives the module a say of its own about the
	// items the engine accepted, when the confirmation is built. It
	// returns one check per item, in order: with an error for what
	// must stay after all, which the confirmation then names with the
	// reason; and with the item, whose rule it may have given a
	// core.Rule.Guard, for what goes.
	Prepare func(items []safedelete.Item) []safedelete.Check
}

type flowState int

const (
	stateScanning flowState = iota
	stateReview
	stateChecking
	stateConfirm
	// stateFull is the page of the confirmation that shows everything
	// that goes in full: every part of an entry, and every command.
	stateFull
	stateCleaning
	stateSummary
)

// refresh is how often progress on screen is updated.
const refresh = 100 * time.Millisecond

type (
	tickMsg     struct{ run int }
	scanDoneMsg struct {
		run      int
		findings []core.Finding
		err      error
	}
	cleanDoneMsg struct {
		results []safedelete.Result
		err     error
	}
	checkDoneMsg struct {
		run  int
		plan plan
		err  error // the check was stopped
	}
)

// FlowKeys are the bindings of a flow, besides those of its tree.
type FlowKeys struct {
	Filter, Clean, Rescan, Back, Confirm, Decline, Cancel, Again key.Binding
	FilterApply, FilterClear                                     key.Binding
	ListUp, ListDown, ListPageUp, ListPageDown                   key.Binding
	// Full opens, from the confirmation, the page of everything that
	// goes in full; Back closes it.
	Full key.Binding
}

func defaultFlowKeys() FlowKeys {
	return FlowKeys{
		Filter:  key.NewBinding(key.WithKeys("/"), key.WithHelp("/", i18n.T("keys.filter"))),
		Clean:   key.NewBinding(key.WithKeys("c"), key.WithHelp("c", i18n.T("keys.clean_selected"))),
		Rescan:  key.NewBinding(key.WithKeys("r"), key.WithHelp("r", i18n.T("keys.scan_again"))),
		Back:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.back"))),
		Confirm: key.NewBinding(key.WithKeys("y"), key.WithHelp("y", i18n.T("keys.yes_clean"))),
		Decline: key.NewBinding(key.WithKeys("n", "esc"), key.WithHelp("n/esc", i18n.T("keys.go_back"))),
		Cancel:  key.NewBinding(key.WithKeys("esc", "q", "ctrl+c"), key.WithHelp("esc", i18n.T("keys.stop"))),
		Again:   key.NewBinding(key.WithKeys("enter", "r"), key.WithHelp("enter", i18n.T("keys.scan_again"))),

		FilterApply: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.keep_filter"))),
		FilterClear: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.clear_filter"))),

		ListUp:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.scroll_the_list_up"))),
		ListDown:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.scroll_the_list_down"))),
		ListPageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+b"), key.WithHelp("pgup", i18n.T("keys.page_up"))),
		ListPageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+f"), key.WithHelp("pgdn", i18n.T("keys.page_down"))),
		Full:         key.NewBinding(key.WithKeys("v"), key.WithHelp("v", i18n.T("keys.commands.see_all"))),
	}
}

// Flow is the standard screen of a cleaning module: it scans with
// progress, shows the findings as a checkbox tree with a details pane
// and a running total, asks for confirmation, removes through the
// engine with progress, and ends on a summary.
type Flow struct {
	cfg   FlowConfig
	deps  Deps
	theme Theme
	keys  FlowKeys
	rules map[string]core.Rule

	state         flowState
	width, height int
	spin          spinner.Model
	run           int
	cancel        context.CancelFunc

	// Scanning.
	progress *scanProgress
	started  time.Time
	scanned  time.Time // when the findings on screen were taken
	took     time.Duration
	scanErr  error

	// Review.
	findings  []core.Finding
	tree      *Tree
	filter    textinput.Model
	filtering bool

	// Confirmation and cleaning.
	plan     plan
	listTop  int // first line of the confirmation list on screen
	listRows int // lines of that list that fit, as last drawn
	fullTop  int // first line of the page of everything in full
	fullRows int // lines of that page that fit, as last drawn
	cleaning *cleanProgress
	checking *checkProgress

	// Summary.
	results []safedelete.Result
	runErr  error

	// anim is what moves on the flow's screens.
	anim flowAnim

	// direct is set for a flow that opens on the confirmation of
	// findings another screen chose (NewConfirmFlow): there is no scan
	// and no review to go back to, so going back closes the flow.
	direct bool
}

// NewFlow builds a flow. It starts scanning as soon as it is opened.
func NewFlow(cfg FlowConfig, deps Deps) *Flow {
	rules := make(map[string]core.Rule, len(cfg.Rules))
	for _, r := range cfg.Rules {
		rules[r.ID] = r
	}

	if cfg.Group == nil {
		cfg.Group = GroupByRule
	}

	theme := NewTheme(deps.Dark)

	filter := textinput.New()
	filter.Prompt = "/ "
	filter.Placeholder = i18n.T("flow.filter_placeholder")

	return &Flow{
		cfg:    cfg,
		deps:   deps,
		theme:  theme,
		keys:   defaultFlowKeys(),
		rules:  rules,
		spin:   NewSpinner(theme),
		filter: filter,
		tree:   NewTree(nil, theme),
		anim:   newFlowAnim(),
	}
}

// NewConfirmFlow builds a flow for findings a module's own screen has
// chosen, such as the entry the disk usage analyzer points at. It opens
// on the same confirmation as every other flow (the engine's verdict
// on each finding included), acts through the engine, and ends on the
// same summary. Declining, and leaving the summary, close it with
// Back. scanned is when the findings were measured, for the warning
// about an old scan.
func NewConfirmFlow(cfg FlowConfig, deps Deps, findings []core.Finding, scanned time.Time) *Flow {
	f := NewFlow(cfg, deps)
	f.direct = true
	f.findings = findings
	f.scanned = scanned

	nodes := make([]*Node, 0, len(findings))
	for i := range findings {
		nodes = append(nodes, &Node{Label: findings[i].Label(), Size: findings[i].Size, Data: &findings[i], Checked: true})
	}

	f.tree = NewTree(nodes, f.theme)
	f.state = stateChecking

	return f
}

// Results returns what the last run did, once the flow is on its
// summary.
func (f *Flow) Results() []safedelete.Result { return f.results }

// Refused returns what the engine refused at the last check, with the
// reasons. A confirmation flow whose every finding is refused closes
// without asking; its screen tells why from these.
func (f *Flow) Refused() []safedelete.Check { return f.plan.refused }

// Init starts the first scan; a confirmation flow starts checking
// its findings.
func (f *Flow) Init() tea.Cmd {
	if f.direct {
		return f.startCheck()
	}

	return f.startScan()
}

// Title is the screen title.
func (f *Flow) Title() string { return f.cfg.Title }

// Capturing reports whether the filter is being typed.
func (f *Flow) Capturing() bool { return f.filtering }

// Checking reports whether the flow is asking the engine about the
// selection, before the confirmation.
func (f *Flow) Checking() bool { return f.state == stateChecking }

// Busy reports whether a removal is running.
func (f *Flow) Busy() bool { return f.state == stateCleaning }

// Status describes the state for the masthead.
func (f *Flow) Status() string {
	switch f.state {
	case stateScanning:
		return i18n.T("flow.status_scanning")
	case stateReview:
		return i18n.T("flow.status_scanned", "seconds", i18n.Decimal(f.took.Seconds(), 1))
	case stateChecking:
		return i18n.T("flow.status_checking")
	case stateConfirm, stateFull:
		return i18n.T("flow.status_confirm")
	case stateCleaning:
		return i18n.T("flow.status_cleaning")
	case stateSummary:
		return i18n.T("flow.status_done")
	default:
		return ""
	}
}

// Keys lists the bindings of the current state.
func (f *Flow) Keys() [][]key.Binding {
	t := f.tree.Keys

	switch f.state {
	case stateScanning:
		return [][]key.Binding{{f.keys.Back}}
	case stateReview:
		if len(f.findings) == 0 {
			return [][]key.Binding{{f.keys.Rescan, f.keys.Back}}
		}

		if f.filtering {
			return [][]key.Binding{{f.keys.FilterApply, f.keys.FilterClear}}
		}

		return [][]key.Binding{
			{t.Toggle, t.Expand, f.keys.Filter, f.keys.Clean},
			{t.Up, t.Down, t.PageUp, t.PageDown, t.Top, t.Bottom, t.Open, t.Close},
			{t.All, t.None, f.keys.Rescan, f.keys.Back},
		}
	case stateChecking:
		return [][]key.Binding{{f.keys.Cancel}}
	case stateConfirm:
		answers := []key.Binding{f.keys.Confirm, f.keys.Decline}
		if f.cut() {
			answers = append(answers, f.keys.Full)
		}

		return [][]key.Binding{answers, {f.keys.ListUp, f.keys.ListDown, f.keys.ListPageUp, f.keys.ListPageDown}}
	case stateFull:
		return [][]key.Binding{
			{f.keys.Back},
			{f.keys.ListUp, f.keys.ListDown, f.keys.ListPageUp, f.keys.ListPageDown},
		}
	case stateCleaning:
		return [][]key.Binding{{f.keys.Cancel}}
	case stateSummary:
		if f.direct {
			return [][]key.Binding{{f.keys.Back}}
		}

		return [][]key.Binding{{f.keys.Again, f.keys.Back}}
	default:
		return nil
	}
}

// scanProgress is written by the scan goroutine and read by the view.
type scanProgress struct {
	mu          sync.Mutex
	done, total int
	current     string
	found       int
	bytes       int64
}

func (p *scanProgress) record(ev ScanEvent) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.done, p.total = ev.Done, max(ev.Total, p.total)
	if ev.Current != "" {
		p.current = ev.Current
	}

	if ev.Finding != nil {
		p.found++
		p.bytes += ev.Finding.Size
	}
}

func (p *scanProgress) snapshot() scanProgress {
	p.mu.Lock()
	defer p.mu.Unlock()

	return scanProgress{done: p.done, total: p.total, current: p.current, found: p.found, bytes: p.bytes}
}

// cleanProgress is written by the engine goroutine and read by the view.
type cleanProgress struct {
	mu          sync.Mutex
	done, total int
	freed       int64
	last        string
}

func (p *cleanProgress) record(res safedelete.Result) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.done++
	p.freed += res.Freed
	p.last = res.Item.Finding.Path
}

func (p *cleanProgress) snapshot() cleanProgress {
	p.mu.Lock()
	defer p.mu.Unlock()

	return cleanProgress{done: p.done, total: p.total, freed: p.freed, last: p.last}
}

// Update handles a message.
func (f *Flow) Update(msg tea.Msg) (Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		f.theme = NewTheme(msg.IsDark())
		f.tree.SetTheme(f.theme)
		f.spin.Style = f.theme.Hot

		return f, nil
	case FrameMsg:
		f.frame(msg)

		return f, nil
	case spinner.TickMsg:
		if !f.waiting() {
			return f, nil
		}

		var cmd tea.Cmd

		f.spin, cmd = f.spin.Update(msg)

		return f, cmd
	case tickMsg:
		if msg.run != f.run || !f.waiting() {
			return f, nil
		}

		f.follow()

		return f, f.tick()
	case scanDoneMsg:
		return f.scanDone(msg)
	case checkDoneMsg:
		return f.checkDone(msg)
	case cleanDoneMsg:
		f.results, f.runErr = msg.results, msg.err
		f.state = stateSummary
		f.summaryStarted()

		return f, nil
	case tea.KeyPressMsg:
		return f.key(msg)
	}

	if f.filtering {
		var cmd tea.Cmd

		f.filter, cmd = f.filter.Update(msg)

		return f, cmd
	}

	return f, nil
}

// waiting reports whether the flow shows progress of work in hand.
func (f *Flow) waiting() bool {
	return f.state == stateScanning || f.state == stateChecking || f.state == stateCleaning
}

func (f *Flow) tick() tea.Cmd {
	run := f.run

	return tea.Tick(refresh, func(time.Time) tea.Msg { return tickMsg{run: run} })
}

func (f *Flow) startScan() tea.Cmd {
	if f.cancel != nil {
		f.cancel()
	}

	ctx, cancel := context.WithCancel(context.Background())

	f.cancel = cancel
	f.run++
	f.state = stateScanning
	f.progress = &scanProgress{}
	f.started = f.deps.Env.Now()
	f.scanErr = nil
	f.filtering = false
	f.filter.SetValue("")

	f.scanStarted()

	run, progress, scan := f.run, f.progress, f.cfg.Scan

	return tea.Batch(SpinnerTick(f.spin), f.tick(), func() tea.Msg {
		findings, err := scan(ctx, paced(progress.record))

		return scanDoneMsg{run: run, findings: findings, err: err}
	})
}

func (f *Flow) startClean() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())

	f.cancel = cancel
	f.run++
	f.state = stateCleaning
	f.cleaning = &cleanProgress{total: len(f.plan.items)}

	items, progress, engine := f.plan.items, f.cleaning, f.deps.Engine
	f.cleanStarted()

	return tea.Batch(SpinnerTick(f.spin), f.tick(), func() tea.Msg {
		results, err := engine.Execute(ctx, items, pacedClean(progress.record))

		return cleanDoneMsg{results: results, err: err}
	})
}

func (f *Flow) scanDone(msg scanDoneMsg) (Screen, tea.Cmd) {
	if msg.run != f.run || f.state != stateScanning {
		return f, nil // a scan that was canceled or replaced
	}

	f.scanned = f.deps.Env.Now()
	f.took = f.scanned.Sub(f.started)
	f.scanErr = msg.err
	f.findings = msg.findings

	if f.cfg.ScanRules != nil {
		f.rules = make(map[string]core.Rule)
		for _, r := range f.cfg.ScanRules() {
			f.rules[r.ID] = r
		}
	}

	f.tree = NewTree(f.cfg.Group(f.findings, f.rules), f.theme)
	f.state = stateReview
	f.reviewStarted()

	return f, nil
}

func (f *Flow) key(msg tea.KeyPressMsg) (Screen, tea.Cmd) {
	switch f.state {
	case stateScanning:
		if key.Matches(msg, f.keys.Back) {
			f.cancel()

			return f, Back
		}
	case stateReview:
		return f.reviewKey(msg)
	case stateChecking:
		if key.Matches(msg, f.keys.Cancel) {
			f.cancel() // the check reports back, stopped
		}
	case stateConfirm:
		return f.confirmKey(msg)
	case stateFull:
		return f.fullKey(msg)
	case stateCleaning:
		if key.Matches(msg, f.keys.Cancel) {
			f.cancel() // the engine finishes the entry in hand, then stops
		}
	case stateSummary:
		return f.summaryKey(msg)
	}

	return f, nil
}

func (f *Flow) summaryKey(msg tea.KeyPressMsg) (Screen, tea.Cmd) {
	switch {
	case f.direct && (key.Matches(msg, f.keys.Back) || key.Matches(msg, f.keys.Again)):
		return f, Back
	case key.Matches(msg, f.keys.Again):
		return f, f.startScan()
	case key.Matches(msg, f.keys.Back):
		return f, Back
	}

	return f, nil
}

func (f *Flow) confirmKey(msg tea.KeyPressMsg) (Screen, tea.Cmd) {
	page := max(f.listRows, 1)

	switch {
	case key.Matches(msg, f.keys.Confirm):
		if len(f.plan.items) == 0 {
			return f, nil // everything was refused: nothing to say yes to
		}

		return f, f.startClean()
	case key.Matches(msg, f.keys.Decline):
		if f.direct {
			return f, Back
		}

		f.state = stateReview
	case key.Matches(msg, f.keys.Full) && f.cut():
		f.state, f.fullTop = stateFull, 0

		return f, nil
	case key.Matches(msg, f.keys.ListUp):
		f.listTop--
	case key.Matches(msg, f.keys.ListDown):
		f.listTop++
	case key.Matches(msg, f.keys.ListPageUp):
		f.listTop -= page
	case key.Matches(msg, f.keys.ListPageDown):
		f.listTop += page
	}

	f.listTop = min(max(f.listTop, 0), max(f.planLines()-page, 0))

	return f, nil
}

// fullKey handles the page of everything in full: it scrolls, and goes
// back to the confirmation, where the answer is given.
func (f *Flow) fullKey(msg tea.KeyPressMsg) (Screen, tea.Cmd) {
	page := max(f.fullRows, 1)

	switch {
	case key.Matches(msg, f.keys.Back), key.Matches(msg, f.keys.Full):
		f.state = stateConfirm
	case key.Matches(msg, f.keys.ListUp):
		f.fullTop--
	case key.Matches(msg, f.keys.ListDown):
		f.fullTop++
	case key.Matches(msg, f.keys.ListPageUp):
		f.fullTop -= page
	case key.Matches(msg, f.keys.ListPageDown):
		f.fullTop += page
	}

	f.fullTop = min(max(f.fullTop, 0), max(len(f.fullLines())-page, 0))

	return f, nil
}

func (f *Flow) reviewKey(msg tea.KeyPressMsg) (Screen, tea.Cmd) {
	if f.filtering {
		return f.filterKey(msg)
	}

	switch {
	case key.Matches(msg, f.keys.Back):
		if f.tree.Filter() != "" {
			f.filter.SetValue("")
			f.tree.SetFilter("")

			return f, nil
		}

		return f, Back
	case key.Matches(msg, f.keys.Rescan):
		return f, f.startScan()
	case len(f.findings) == 0:
		return f, nil
	case key.Matches(msg, f.keys.Filter):
		f.filtering = true

		return f, f.filter.Focus()
	case key.Matches(msg, f.keys.Clean):
		if len(f.tree.Checked()) == 0 {
			return f, nil
		}

		return f, f.startCheck()
	}

	f.tree.Update(msg)
	f.totalChanged()

	return f, nil
}

func (f *Flow) filterKey(msg tea.KeyPressMsg) (Screen, tea.Cmd) {
	switch {
	case key.Matches(msg, f.keys.FilterApply):
		f.filtering = false
		f.filter.Blur()

		return f, nil
	case key.Matches(msg, f.keys.FilterClear):
		f.filtering = false
		f.filter.Blur()
		f.filter.SetValue("")
		f.tree.SetFilter("")

		return f, nil
	}

	var cmd tea.Cmd

	f.filter, cmd = f.filter.Update(msg)
	f.tree.SetFilter(f.filter.Value())

	return f, cmd
}

// planLines is how many lines the confirmation's list of the plan
// has: one an entry, and one more for every command that follows a
// move to the Trash.
func (f *Flow) planLines() int {
	return len(f.confirmLines())
}

// plan is what the user is asked to confirm: exactly the items the
// engine will be handed, and the ones it already refuses.
type plan struct {
	items   []safedelete.Item
	refused []safedelete.Check
	// notes are warnings about the plan as a whole.
	notes []string
	// opened are the files a process opened since the scan, with the
	// process: they are marked in use when the check comes back.
	opened map[string]string
}

// errStarted is why an entry is left alone when its application was
// not running at the scan and is now.
var errStarted = errors.New("its application was started since the scan")

// errOpened is why an entry is left alone when a process opened it
// after the scan. It is marked in use now; selecting it again takes it.
var errOpened = errors.New("opened by a running process since the scan, now marked in use")

// checkProgress is written by the check goroutine and read by the view.
type checkProgress struct {
	entries atomic.Int64
	items   int
}

// checkInput is what a check works with, taken on the interface
// thread: the checked findings with the rule each goes under, the
// module's question about open files, and the module's say about
// what the engine accepted.
type checkInput struct {
	items   []safedelete.Item
	inUse   func(ctx context.Context, findings []core.Finding) (map[string]string, error)
	prepare func(items []safedelete.Item) []safedelete.Check
}

// startCheck asks the engine about every checked finding, off the
// interface: before a folder is moved to the Trash the engine looks
// through all of it, which takes a while on a large one, and the
// module may ask which files are open. The view shows progress, and
// esc stops it.
func (f *Flow) startCheck() tea.Cmd {
	if f.cancel != nil {
		f.cancel()
	}

	ctx, cancel := context.WithCancel(context.Background())

	f.cancel = cancel
	f.run++
	f.state = stateChecking

	in := checkInput{inUse: f.cfg.InUse, prepare: f.cfg.Prepare}

	for _, n := range f.tree.Checked() {
		if finding, ok := n.Data.(*core.Finding); ok {
			in.items = append(in.items, safedelete.Item{Rule: f.ruleFor(*finding), Finding: *finding})
		}
	}

	f.checking = &checkProgress{items: len(in.items)}

	run, progress, env, engine := f.run, f.checking, f.deps.Env, f.deps.Engine

	return tea.Batch(SpinnerTick(f.spin), f.tick(), func() tea.Msg {
		p := makePlan(ctx, env, engine, in, func(n int) { progress.entries.Store(int64(n)) })

		return checkDoneMsg{run: run, plan: p, err: ctx.Err()}
	})
}

func (f *Flow) checkDone(msg checkDoneMsg) (Screen, tea.Cmd) {
	if msg.run != f.run || f.state != stateChecking {
		return f, nil
	}

	f.listTop = 0

	// Files opened since the scan are marked in use, here on the
	// interface thread: from now on they are taken only on their own.
	for _, n := range f.tree.Checked() {
		if finding, ok := n.Data.(*core.Finding); ok && msg.plan.opened[finding.Path] != "" {
			markInUse(n, finding, msg.plan.opened[finding.Path])
		}
	}

	switch {
	case msg.err != nil && f.direct:
		f.plan = plan{}

		return f, Back
	case msg.err != nil:
		f.state = stateReview
	case f.direct && len(msg.plan.items) == 0:
		// Everything was refused: nothing to ask. The screen that opened
		// the flow says why (Refused).
		f.plan = msg.plan

		return f, Back
	default:
		f.plan = msg.plan
		f.state = stateConfirm
	}

	return f, nil
}

// makePlan asks the engine about the findings. Entries whose
// application started after the scan are left alone: the user never
// saw them marked as in use. So are files a process opened since.
func makePlan(ctx context.Context, e env.Env, engine *safedelete.Engine, in checkInput, progress func(int)) plan {
	var (
		p     plan
		items []safedelete.Item
	)

	// Without a process list there is nothing to compare with; the
	// marks of the scan stand.
	running, _ := e.Running(ctx)
	p.opened = openNow(ctx, in, &p)

	for _, item := range in.items {
		finding := item.Finding

		if finding.RunningApp == "" && startedSince(running, item) {
			p.refused = append(p.refused, safedelete.Check{Item: item, Err: errStarted})

			continue
		}

		if holder := p.opened[finding.Path]; holder != "" && finding.RunningApp == "" {
			p.refused = append(p.refused, safedelete.Check{Item: item, Err: errOpened})

			continue
		}

		items = append(items, item)
	}

	for _, check := range engine.PlanWith(ctx, items, progress) {
		if check.Err != nil {
			p.refused = append(p.refused, check)

			continue
		}

		p.items = append(p.items, check.Item)
	}

	// The module's own say comes last, about what the engine accepted:
	// what it holds back is named on the confirmation with its reason.
	if in.prepare != nil && ctx.Err() == nil {
		accepted := p.items
		p.items = nil

		for _, check := range in.prepare(accepted) {
			if check.Err != nil {
				p.refused = append(p.refused, check)
			} else {
				p.items = append(p.items, check.Item)
			}
		}
	}

	return p
}

// startedSince reports whether an application that owns the entry is
// running now: one the rule names or, for a rule whose entries are
// named after their owner (core.Rule.OwnerByName), one the entry, or
// the folder the rule says (core.Rule.OwnerFolder), is named after;
// or a process that what is on disk says holds it (core.Rule.HeldBy),
// asked by the same function the scan asked.
//
// Who owns an entry is the rule's to say. A name alone is not
// ownership: a folder of the user's that happens to be called like a
// running application (~/orca while Orca runs) is nobody's cache, and
// the flow of a module that works on the user's own files must not
// refuse it with a reason that is not true.
func startedSince(running env.Snapshot, it safedelete.Item) bool {
	if running.AnyApp(it.Rule.Apps) != "" {
		return true
	}

	if it.Rule.HeldBy != nil && it.Rule.HeldBy(it.Finding.Path, running.Process) != "" {
		return true
	}

	return it.Rule.OwnerByName && running.Owner(it.Rule.OwnerName(it.Finding.Path)) != ""
}

// GroupByRule arranges findings as category, rule, finding. Categories
// and rules keep the order in which the findings arrive. Caution
// findings and findings of running applications are reserved: nothing
// checks them unless the user points at them.
func GroupByRule(findings []core.Finding, rules map[string]core.Rule) []*Node {
	var roots []*Node

	categories := make(map[string]*Node)
	groups := make(map[string]*Node)

	for i := range findings {
		finding := &findings[i]
		rule := rules[finding.RuleID]

		cat, ok := categories[rule.Category]
		if !ok {
			cat = &Node{Label: i18n.Text(rule.Category), Expanded: true}
			categories[rule.Category] = cat
			roots = append(roots, cat)
		}

		group, ok := groups[rule.ID]
		if !ok {
			group = &Node{Label: i18n.Text(rule.Title), Data: &rule}

			switch {
			case rule.Disposal == core.DisposalNone:
				group.Badge, group.Tone = "listed only", ToneMuted
			case rule.Risk == core.RiskCaution:
				group.Badge, group.Tone = "caution", ToneWarn
			}

			groups[rule.ID] = group
			cat.Children = append(cat.Children, group)
		}

		group.Children = append(group.Children, findingNode(finding, rule))
	}

	return roots
}

func findingNode(f *core.Finding, rule core.Rule) *Node {
	// What another program keeps is named by broom: a text, said in
	// the language in force; a name it has (a tag) stays as it is.
	label := f.Label()
	if !f.OnDisk() || f.Stays != "" {
		label = i18n.Text(label)
	}

	n := &Node{
		Label:    label,
		Search:   f.Path,
		Size:     f.Size,
		Data:     f,
		Disabled: !f.Selectable(),
		Reserved: !f.Preselected(),
		// In use, or held back by the scan inside a rule that is
		// otherwise safe: a decision about this entry alone.
		// A rule of entries that are each a judgment of their own
		// (rule.Separately) never takes them together either.
		Solo:    f.RunningApp != "" || f.Risk != rule.Risk || rule.Separately,
		Checked: f.Preselected(),
	}

	switch {
	case f.Stays != "":
		// Listed for the user to see, and never taken: a row, not a
		// convention. What a rule only lists is not something found to
		// clean, and counts toward no total.
		n.Disabled, n.Checked, n.Reserved = true, false, true
		n.Badge, n.Tone = f.Stays, ToneMuted
		n.Uncounted = rule.Disposal == core.DisposalNone
	case f.RunningApp != "":
		// Before "no access": what is in use is not taken anyway, and
		// a macOS service's cache is always in use.
		n.Badge, n.Tone = "in use", ToneWarn
	case f.Access == core.AccessNone:
		n.Badge, n.Tone = "no access", ToneBad
	case f.Risk != rule.Risk:
		n.Badge, n.Tone = "check first", ToneWarn
	case f.Access == core.AccessPartial:
		// A move to the Trash refuses what it cannot look through.
		n.Badge, n.Tone = why.MarkPartlyReadable, ToneWarn
		n.Disabled = n.Disabled || f.Disposal == core.DisposalTrash
	case f.Access == core.AccessHeld:
		// Another user's folder that would go to the Trash cannot move.
		n.Badge, n.Tone = why.MarkHeld, ToneWarn
		n.Disabled = n.Disabled || f.Disposal == core.DisposalTrash
	case f.Access == core.AccessLocked:
		// Nor can an entry that is locked itself.
		n.Badge, n.Tone = why.MarkLocked, ToneWarn
		n.Disabled = n.Disabled || f.Disposal == core.DisposalTrash
	}

	return n
}
