package startup

import (
	"context"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

type screenState int

const (
	stateScanning screenState = iota
	stateReview
	stateDetails
	stateConfirm
	stateWorking
	stateSummary
)

// refresh is how often progress on screen is updated.
const refresh = 100 * time.Millisecond

type (
	tickMsg     struct{ run int }
	scanDoneMsg struct {
		run int
		inv Inventory
		err error
	}
	workDoneMsg struct {
		results []Result
		err     error
	}
	settingsMsg struct{ err error }
)

// keymap are the bindings of the screen, besides those of its tree.
type keymap struct {
	Disable, Enable, Discard, Settings, Details key.Binding
	Filter, FilterApply, FilterClear            key.Binding
	Rescan, Back, Confirm, Decline, Stop, Done  key.Binding
	Up, Down, PageUp, PageDown                  key.Binding
}

func defaultKeymap() keymap {
	return keymap{
		Disable:  key.NewBinding(key.WithKeys("d"), key.WithHelp("d", i18n.T("keys.disable"))),
		Enable:   key.NewBinding(key.WithKeys("e"), key.WithHelp("e", i18n.T("keys.enable"))),
		Discard:  key.NewBinding(key.WithKeys("x"), key.WithHelp("x", i18n.T("keys.remove_broken_empty"))),
		Settings: key.NewBinding(key.WithKeys("o"), key.WithHelp("o", i18n.T("keys.open_system_settings"))),
		Details:  key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.details"))),

		Filter:      key.NewBinding(key.WithKeys("/"), key.WithHelp("/", i18n.T("keys.filter"))),
		FilterApply: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.keep_filter"))),
		FilterClear: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.clear_filter"))),

		Rescan:  key.NewBinding(key.WithKeys("r"), key.WithHelp("r", i18n.T("keys.scan_again"))),
		Back:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.back"))),
		Confirm: key.NewBinding(key.WithKeys("y"), key.WithHelp("y", i18n.T("keys.yes_run"))),
		Decline: key.NewBinding(key.WithKeys("n", "esc"), key.WithHelp("n/esc", i18n.T("keys.go_back"))),
		Stop:    key.NewBinding(key.WithKeys("esc", "q", "ctrl+c"), key.WithHelp("esc", i18n.T("keys.stop"))),
		Done:    key.NewBinding(key.WithKeys("enter", "esc", "r"), key.WithHelp("enter", i18n.T("keys.back_to_the_list"))),

		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.scroll_up"))),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.scroll_down"))),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+b"), key.WithHelp("pgup", i18n.T("keys.page_up"))),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+f"), key.WithHelp("pgdn", i18n.T("keys.page_down"))),
	}
}

// progress is written by the scan or the work goroutine and read by
// the view.
type progress struct {
	mu          sync.Mutex
	done, total int
	current     string
}

func (p *progress) set(done, total int, current string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.done, p.total = done, max(total, p.total)
	if current != "" {
		p.current = current
	}
}

func (p *progress) get() (int, int, string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.done, p.total, p.current
}

// screen is the startup items view: the inventory as a tree grouped
// by kind with a details pane, and for the user's own agents a
// confirmation that shows the exact commands, their run and a
// summary.
type screen struct {
	mod   Module
	deps  ui.Deps
	work  worker
	theme ui.Theme
	keys  keymap

	state         screenState
	width, height int
	spin          spinner.Model
	run           int
	cancel        context.CancelFunc
	progress      *progress

	// Scanning.
	started time.Time
	took    time.Duration
	scanErr error

	// Review.
	inv       Inventory
	tree      *ui.Tree
	filter    textinput.Model
	filtering bool
	// remark is a line about the last key that could do nothing.
	remark string

	// Details: the lines on screen and where the view starts.
	detail    []string
	detailTop int
	scrollMax int // rows the scrolled view shows, as last drawn

	// Confirmation, work and summary.
	action  Action
	plans   []Plan // everything asked for, refused plans included
	listTop int
	results []Result
	runErr  error
}

func newScreen(m Module, deps ui.Deps) *screen {
	theme := ui.NewTheme(deps.Dark)

	filter := textinput.New()
	filter.Prompt = "/ "
	filter.Placeholder = i18n.T("startup.filter_placeholder")

	return &screen{
		mod:  m,
		deps: deps,
		work: worker{
			env: deps.Env, cfg: deps.Config, client: m.client(deps.Env), engine: deps.Engine,
		},
		theme:    theme,
		keys:     defaultKeymap(),
		spin:     ui.NewSpinner(ui.NewTheme(deps.Dark)),
		filter:   filter,
		tree:     newTree(Inventory{}, theme),
		progress: &progress{},
	}
}

// Init starts the first scan.
func (s *screen) Init() tea.Cmd { return s.startScan() }

// Title is the screen title.
func (s *screen) Title() string { return s.mod.Info().Title }

// Capturing reports whether the filter is being typed.
func (s *screen) Capturing() bool { return s.filtering }

// Busy reports whether commands are running.
func (s *screen) Busy() bool { return s.state == stateWorking }

// Status describes the state for the title bar.
func (s *screen) Status() string {
	switch s.state {
	case stateScanning:
		return i18n.T("flow.status_scanning")
	case stateReview, stateDetails:
		return i18n.T("startup.status_read", "items", i18n.N("flow.items", len(s.inv.Items)),
			"seconds", i18n.Decimal(s.took.Seconds(), 1))
	case stateConfirm:
		return i18n.T("flow.status_confirm")
	case stateWorking:
		return i18n.T("startup.status_working")
	case stateSummary:
		return i18n.T("flow.status_done")
	default:
		return ""
	}
}

// Keys lists the bindings of the current state.
func (s *screen) Keys() [][]key.Binding {
	t := s.tree.Keys
	scroll := []key.Binding{s.keys.Up, s.keys.Down, s.keys.PageUp, s.keys.PageDown}

	switch s.state {
	case stateScanning:
		return [][]key.Binding{{s.keys.Back}}
	case stateReview:
		if s.filtering {
			return [][]key.Binding{{s.keys.FilterApply, s.keys.FilterClear}}
		}

		if len(s.inv.Items) == 0 {
			return [][]key.Binding{{s.keys.Rescan, s.keys.Back}}
		}

		return [][]key.Binding{
			// The footer has room for four and the help key.
			{s.keys.Disable, s.keys.Enable, s.keys.Discard, s.keys.Details},
			{t.Up, t.Down, t.PageUp, t.PageDown, t.Top, t.Bottom, t.Open, t.Close},
			{t.Toggle, t.All, t.None, s.keys.Filter, s.keys.Settings, s.keys.Rescan, s.keys.Back},
		}
	case stateDetails:
		return [][]key.Binding{{s.keys.Back}, scroll}
	case stateConfirm:
		if len(accepted(s.plans)) == 0 {
			return [][]key.Binding{{s.keys.Decline}, scroll}
		}

		return [][]key.Binding{{s.keys.Confirm, s.keys.Decline}, scroll}
	case stateWorking:
		return [][]key.Binding{{s.keys.Stop}}
	case stateSummary:
		return [][]key.Binding{{s.keys.Done}, scroll}
	default:
		return nil
	}
}

// Update handles a message.
func (s *screen) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	if f, ok := msg.(ui.FrameMsg); ok {
		s.frame(f)

		return s, nil
	}

	return s.update(msg)
}

// update handles a message other than a frame.
func (s *screen) update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		s.theme = ui.NewTheme(msg.IsDark())
		s.tree.SetTheme(s.theme)

		return s, nil
	case spinner.TickMsg:
		if s.state != stateScanning && s.state != stateWorking {
			return s, nil
		}

		var cmd tea.Cmd

		s.spin, cmd = s.spin.Update(msg)

		return s, cmd
	case tickMsg:
		if msg.run != s.run || (s.state != stateScanning && s.state != stateWorking) {
			return s, nil
		}

		return s, s.tick()
	case scanDoneMsg:
		return s.scanDone(msg)
	case workDoneMsg:
		s.results, s.runErr = msg.results, msg.err
		s.state = stateSummary
		s.listTop = 0

		return s, nil
	case settingsMsg:
		s.remark = i18n.T("startup.settings_opened")
		if msg.err != nil {
			s.remark = i18n.T("startup.settings_not_opened", "error", i18n.Text(msg.err.Error()))
		}

		return s, nil
	case tea.KeyPressMsg:
		return s.key(msg)
	}

	if s.filtering {
		var cmd tea.Cmd

		s.filter, cmd = s.filter.Update(msg)

		return s, cmd
	}

	return s, nil
}

func (s *screen) tick() tea.Cmd {
	run := s.run

	return tea.Tick(refresh, func(time.Time) tea.Msg { return tickMsg{run: run} })
}

func (s *screen) startScan() tea.Cmd {
	if s.cancel != nil {
		s.cancel()
	}

	ctx, cancel := context.WithCancel(context.Background())

	s.cancel = cancel
	s.run++
	s.state = stateScanning
	s.progress = &progress{}
	s.started = s.deps.Env.Now()
	s.scanErr = nil
	s.remark = ""
	s.filtering = false
	s.filter.SetValue("")

	run, prog, mod := s.run, s.progress, s.mod
	opts := module.ScanOptions{Env: s.deps.Env, Config: s.deps.Config}

	return tea.Batch(ui.SpinnerTick(s.spin), s.tick(), func() tea.Msg {
		inv, err := mod.Inventory(ctx, opts, func(ev ui.ScanEvent) {
			prog.set(ev.Done, ev.Total, ev.Current)
		})

		return scanDoneMsg{run: run, inv: inv, err: err}
	})
}

func (s *screen) scanDone(msg scanDoneMsg) (ui.Screen, tea.Cmd) {
	if msg.run != s.run || s.state != stateScanning {
		return s, nil // a scan that was canceled or replaced
	}

	s.took = s.deps.Env.Now().Sub(s.started)
	s.scanErr = msg.err
	s.inv = msg.inv
	s.tree = newTree(s.inv, s.theme)
	s.state = stateReview

	return s, nil
}

func (s *screen) startWork() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())

	s.cancel = cancel
	s.run++
	s.state = stateWorking
	s.progress = &progress{}

	plans := accepted(s.plans)
	prog, work := s.progress, s.work

	prog.set(0, len(plans), "")

	return tea.Batch(ui.SpinnerTick(s.spin), s.tick(), func() tea.Msg {
		done := 0

		results, err := work.execute(ctx, plans, func(r Result) {
			done++
			prog.set(done, len(plans), r.Plan.Item.Label)
		})

		return workDoneMsg{results: results, err: err}
	})
}

// accepted returns the plans that will do something.
func accepted(plans []Plan) []Plan {
	var out []Plan

	for _, p := range plans {
		if p.Refused == nil {
			out = append(out, p)
		}
	}

	return out
}

func (s *screen) key(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch s.state {
	case stateScanning:
		if key.Matches(msg, s.keys.Back) {
			s.cancel()

			return s, ui.Back
		}
	case stateReview:
		return s.reviewKey(msg)
	case stateDetails:
		if key.Matches(msg, s.keys.Back) {
			s.state = stateReview

			return s, nil
		}

		s.scroll(msg, &s.detailTop)
	case stateConfirm:
		switch {
		case key.Matches(msg, s.keys.Confirm):
			if len(accepted(s.plans)) > 0 {
				return s, s.startWork()
			}
		case key.Matches(msg, s.keys.Decline):
			s.state = stateReview
		default:
			s.scroll(msg, &s.listTop)
		}
	case stateWorking:
		if key.Matches(msg, s.keys.Stop) {
			// A command that has started is not interrupted (launchd.Apply);
			// what would come after it is not run.
			s.cancel()
		}
	case stateSummary:
		if key.Matches(msg, s.keys.Done) {
			// What launchd says now is what counts: read it again.
			return s, s.startScan()
		}

		s.scroll(msg, &s.listTop)
	}

	return s, nil
}

// scroll moves a scrolled view. The views clamp the position when
// they draw.
func (s *screen) scroll(msg tea.KeyPressMsg, top *int) {
	page := max(s.scrollMax, 1)

	switch {
	case key.Matches(msg, s.keys.Up):
		*top--
	case key.Matches(msg, s.keys.Down):
		*top++
	case key.Matches(msg, s.keys.PageUp):
		*top -= page
	case key.Matches(msg, s.keys.PageDown):
		*top += page
	}

	*top = max(*top, 0)
}

func (s *screen) reviewKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	if s.filtering {
		return s.filterKey(msg)
	}

	s.remark = ""

	switch {
	case key.Matches(msg, s.keys.Back):
		if s.tree.Filter() != "" {
			s.filter.SetValue("")
			s.tree.SetFilter("")

			return s, nil
		}

		return s, ui.Back
	case key.Matches(msg, s.keys.Rescan):
		return s, s.startScan()
	case len(s.inv.Items) == 0:
		return s, nil
	case key.Matches(msg, s.keys.Filter):
		s.filtering = true

		return s, s.filter.Focus()
	case key.Matches(msg, s.keys.Disable):
		s.ask(ActDisable)
	case key.Matches(msg, s.keys.Enable):
		s.ask(ActEnable)
	case key.Matches(msg, s.keys.Discard):
		s.ask(ActRemove)
	case key.Matches(msg, s.keys.Settings):
		return s, s.openSettings()
	case key.Matches(msg, s.keys.Details) && s.current() != nil:
		s.detail = nil
		s.detailTop = 0
		s.state = stateDetails
	default:
		s.tree.Update(msg)
	}

	return s, nil
}

func (s *screen) filterKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch {
	case key.Matches(msg, s.keys.FilterApply):
		s.filtering = false
		s.filter.Blur()

		return s, nil
	case key.Matches(msg, s.keys.FilterClear):
		s.filtering = false
		s.filter.Blur()
		s.filter.SetValue("")
		s.tree.SetFilter("")

		return s, nil
	}

	var cmd tea.Cmd

	s.filter, cmd = s.filter.Update(msg)
	s.tree.SetFilter(s.filter.Value())

	return s, cmd
}

// current returns the item under the cursor, or nil on a group.
func (s *screen) current() *Item {
	n := s.tree.Current()
	if n == nil {
		return nil
	}

	item, _ := n.Data.(*Item)

	return item
}

// chosen returns the items an action is about: the checked ones, or
// the one under the cursor when nothing is checked.
func (s *screen) chosen() []Item {
	var items []Item

	for _, n := range s.tree.Checked() {
		if item, ok := n.Data.(*Item); ok {
			items = append(items, *item)
		}
	}

	if len(items) == 0 {
		if item := s.current(); item != nil {
			items = append(items, *item)
		}
	}

	return items
}

// ask plans an action for the chosen items and opens the
// confirmation. Planning looks at the system again, so the commands
// shown fit what is there now.
func (s *screen) ask(action Action) {
	items := s.chosen()
	if len(items) == 0 {
		s.remark = i18n.T("startup.point_at")

		return
	}

	s.action = action
	s.plans = s.work.planAll(context.Background(), action, items)
	s.listTop = 0
	s.state = stateConfirm
}

// openSettings opens the pane where login items and system-wide
// items are switched. A sandbox is not the Mac it runs on: it opens
// nothing and says so.
func (s *screen) openSettings() tea.Cmd {
	if s.deps.Env.Sandboxed {
		s.remark = i18n.T("startup.sandbox_settings")

		return nil
	}

	client := s.work.client

	return func() tea.Msg {
		return settingsMsg{err: client.OpenLoginItems(context.Background())}
	}
}

// newTree arranges the inventory as one group per kind. Only the
// user's own agents can be checked; everything else is listed and
// untouchable.
func newTree(inv Inventory, theme ui.Theme) *ui.Tree {
	var roots []*ui.Node

	for _, kind := range kinds {
		group := &ui.Node{
			Label:    i18n.Text(kind.Title()),
			Expanded: kind == KindUserAgent || kind == KindLoginItem,
			Disabled: kind != KindUserAgent,
			Data:     kind,
		}

		for i := range inv.Items {
			item := &inv.Items[i]
			if item.Kind != kind {
				continue
			}

			standing := item.Standing()

			group.Children = append(group.Children, &ui.Node{
				Label:    item.Label,
				Search:   item.Path + " " + item.Program + " " + item.Maker() + " " + item.Owner + " " + standing.Word,
				Badge:    standing.Word,
				Tone:     standing.Tone,
				Disabled: !changeable(*item),
				Data:     item,
			})
		}

		if len(group.Children) > 0 {
			roots = append(roots, group)
		}
	}

	if len(inv.Notes) > 0 {
		group := &ui.Node{Label: i18n.T("startup.not_read"), Tone: ui.ToneWarn, Expanded: true, Disabled: true}

		for _, note := range inv.Notes {
			group.Children = append(group.Children, &ui.Node{Label: i18n.Text(note), Disabled: true, Data: note})
		}

		roots = append(roots, group)
	}

	if inv.SystemAgents+inv.SystemDaemons > 0 {
		roots = append(roots, &ui.Node{
			Label: i18n.T("startup.macos_itself_label"),
			Badge: i18n.T("startup.macos_itself_badge", "agents", i18n.N("startup.agents", inv.SystemAgents),
				"daemons", i18n.N("startup.daemons", inv.SystemDaemons)),
			Disabled: true,
		})
	}

	tree := ui.NewTree(roots, theme)
	tree.HideSizes = true
	tree.Keys.All.SetHelp("a", i18n.T("keys.select_all_of_yours"))

	return tree
}

// changeable reports whether broom can act on the item at all.
func changeable(item Item) bool {
	return item.Kind == KindUserAgent && !item.Excluded && item.Problem == "" && !item.Clash() &&
		item.Session == "" && item.Link == "" && !item.HardLinked() && (item.actionable != "" || item.Empty)
}
