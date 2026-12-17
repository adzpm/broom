package undo

import (
	"context"
	"errors"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/history"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

type state int

const (
	stateLoading state = iota
	stateReview
	stateConfirm
	stateRestoring
	stateSummary
)

// refresh is how often progress on screen is updated.
const refresh = 100 * time.Millisecond

type (
	tickMsg   struct{ run int }
	loadedMsg struct {
		run      int
		overview history.Overview
		err      error
	}
	restoredMsg struct {
		results []safedelete.RestoreResult
		err     error
	}
)

// keys are the bindings of the screen, besides those of its tree.
type keys struct {
	Restore, Reload, Back, Confirm, Decline, KeepBoth, Cancel, Again key.Binding
	ListUp, ListDown, ListPageUp, ListPageDown                       key.Binding
}

func defaultKeys() keys {
	return keys{
		Restore:  key.NewBinding(key.WithKeys("u"), key.WithHelp("u", i18n.T("keys.restore_selected"))),
		Reload:   key.NewBinding(key.WithKeys("r"), key.WithHelp("r", i18n.T("keys.read_the_log_again"))),
		Back:     key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.back"))),
		Confirm:  key.NewBinding(key.WithKeys("y"), key.WithHelp("y", i18n.T("keys.yes_restore"))),
		Decline:  key.NewBinding(key.WithKeys("n", "esc"), key.WithHelp("n/esc", i18n.T("keys.go_back"))),
		KeepBoth: key.NewBinding(key.WithKeys("b"), key.WithHelp("b", i18n.T("keys.keep_both_leave_in_trash"))),
		Cancel:   key.NewBinding(key.WithKeys("esc", "q", "ctrl+c"), key.WithHelp("esc", i18n.T("keys.stop"))),
		Again:    key.NewBinding(key.WithKeys("enter", "r"), key.WithHelp("enter", i18n.T("keys.back_to_the_list"))),

		ListUp:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.scroll_the_list_up"))),
		ListDown:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.scroll_the_list_down"))),
		ListPageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+b"), key.WithHelp("pgup", i18n.T("keys.page_up"))),
		ListPageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+f"), key.WithHelp("pgdn", i18n.T("keys.page_down"))),
	}
}

// Screen lists the runs that moved entries to the Trash as a checkbox
// tree, asks for confirmation with every entry and its destination
// named, restores through the engine with progress, and ends on a
// summary.
type Screen struct {
	deps  ui.Deps
	theme ui.Theme
	keys  keys

	state         state
	width, height int
	spin          spinner.Model
	run           int
	cancel        context.CancelFunc

	// Review.
	overview history.Overview
	loadErr  error
	tree     *ui.Tree

	// Confirmation.
	chosen   []history.Entry
	keepBoth bool
	planned  history.Plan // what the engine was asked, in restore order
	plan     []safedelete.RestoreCheck
	listTop  int // first line of the confirmation list on screen
	listRows int // lines of that list that fit, as last drawn

	// Restoring.
	progress *progress

	// Summary.
	results []safedelete.RestoreResult
	runErr  error
}

// NewScreen builds the screen. It reads the log as soon as it opens.
func NewScreen(deps ui.Deps) *Screen {
	theme := ui.NewTheme(deps.Dark)

	return &Screen{
		deps:  deps,
		theme: theme,
		keys:  defaultKeys(),
		spin:  ui.NewSpinner(ui.NewTheme(deps.Dark)),
		tree:  ui.NewTree(nil, theme),
	}
}

// Init reads the removal log.
func (s *Screen) Init() tea.Cmd { return s.load() }

// Title is the screen title.
func (s *Screen) Title() string { return i18n.T("undo.title") }

// Capturing is never true: the screen takes no text.
func (s *Screen) Capturing() bool { return false }

// Busy reports whether a restore is running.
func (s *Screen) Busy() bool { return s.state == stateRestoring }

// Status describes the state for the masthead.
func (s *Screen) Status() string {
	switch s.state {
	case stateLoading:
		return i18n.T("undo.status_reading")
	case stateReview:
		return i18n.N("undo.runs", len(s.overview.Runs))
	case stateConfirm:
		return i18n.T("flow.status_confirm")
	case stateRestoring:
		return i18n.T("undo.status_restoring")
	case stateSummary:
		return i18n.T("flow.status_done")
	default:
		return ""
	}
}

// Keys lists the bindings of the current state.
func (s *Screen) Keys() [][]key.Binding {
	t := s.tree.Keys

	switch s.state {
	case stateLoading:
		return [][]key.Binding{{s.keys.Back}}
	case stateReview:
		if s.empty() {
			return [][]key.Binding{{s.keys.Reload, s.keys.Back}}
		}

		return [][]key.Binding{
			{t.Toggle, t.Expand, s.keys.Restore},
			{t.Up, t.Down, t.PageUp, t.PageDown, t.Top, t.Bottom, t.Open, t.Close},
			{t.None, s.keys.Reload, s.keys.Back},
		}
	case stateConfirm:
		first := []key.Binding{s.keys.Confirm, s.keys.Decline}
		if s.conflicts() > 0 {
			first = append(first, s.keys.KeepBoth)
		}

		return [][]key.Binding{
			first,
			{s.keys.ListUp, s.keys.ListDown, s.keys.ListPageUp, s.keys.ListPageDown},
		}
	case stateRestoring:
		return [][]key.Binding{{s.keys.Cancel}}
	case stateSummary:
		return [][]key.Binding{{s.keys.Again, s.keys.Back}}
	default:
		return nil
	}
}

// progress is written by the engine goroutine and read by the view.
type progress struct {
	mu          sync.Mutex
	done, total int
	restored    int64
	last        string
}

func (p *progress) record(res safedelete.RestoreResult) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.done++
	p.last = res.Item.Entry.Path

	if res.Outcome == safedelete.RestoreDone {
		p.restored += res.Item.Entry.Size
	}
}

func (p *progress) snapshot() progress {
	p.mu.Lock()
	defer p.mu.Unlock()

	return progress{done: p.done, total: p.total, restored: p.restored, last: p.last}
}

// Update handles a message.
func (s *Screen) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case ui.FrameMsg:
		s.frame(msg)

		return s, nil
	case tea.BackgroundColorMsg:
		s.theme = ui.NewTheme(msg.IsDark())
		s.tree.SetTheme(s.theme)
	case spinner.TickMsg:
		if s.state != stateLoading && s.state != stateRestoring {
			return s, nil
		}

		var cmd tea.Cmd

		s.spin, cmd = s.spin.Update(msg)

		return s, cmd
	case tickMsg:
		if msg.run != s.run || s.state != stateRestoring {
			return s, nil
		}

		return s, s.tick()
	case loadedMsg:
		s.loaded(msg)
	case restoredMsg:
		s.results, s.runErr = msg.results, msg.err
		s.state = stateSummary
	case tea.KeyPressMsg:
		return s.key(msg)
	}

	return s, nil
}

func (s *Screen) tick() tea.Cmd {
	run := s.run

	return tea.Tick(refresh, func(time.Time) tea.Msg { return tickMsg{run: run} })
}

// load reads the log and asks the engine about every entry, off the
// interface goroutine. It changes nothing on disk.
func (s *Screen) load() tea.Cmd {
	s.run++
	s.state = stateLoading
	s.loadErr = nil

	run, e, engine := s.run, s.deps.Env, s.deps.Engine

	return tea.Batch(ui.SpinnerTick(s.spin), func() tea.Msg {
		overview, err := history.Load(e, engine)

		return loadedMsg{run: run, overview: overview, err: err}
	})
}

func (s *Screen) loaded(msg loadedMsg) {
	if msg.run != s.run || s.state != stateLoading {
		return // a reading that was replaced, or left behind
	}

	s.overview, s.loadErr = msg.overview, msg.err
	s.tree = ui.NewTree(s.nodes(), s.theme)
	s.state = stateReview
}

func (s *Screen) key(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch s.state {
	case stateLoading:
		if key.Matches(msg, s.keys.Back) {
			return s, ui.Back
		}
	case stateReview:
		return s.reviewKey(msg)
	case stateConfirm:
		return s.confirmKey(msg)
	case stateRestoring:
		if key.Matches(msg, s.keys.Cancel) {
			s.cancel() // the engine finishes the entry in hand, then stops
		}
	case stateSummary:
		switch {
		case key.Matches(msg, s.keys.Again):
			return s, s.load()
		case key.Matches(msg, s.keys.Back):
			return s, ui.Back
		}
	}

	return s, nil
}

func (s *Screen) reviewKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch {
	case key.Matches(msg, s.keys.Back):
		return s, ui.Back
	case key.Matches(msg, s.keys.Reload):
		return s, s.load()
	case key.Matches(msg, s.keys.Restore):
		s.chosen = s.checked()
		if len(s.chosen) == 0 {
			return s, nil
		}

		s.keepBoth = false
		s.listTop = 0
		s.makePlan()
		s.state = stateConfirm

		return s, nil
	case key.Matches(msg, s.tree.Keys.All):
		// Nothing here is suggested: what comes back is the user's choice.
		return s, nil
	}

	s.tree.Update(msg)

	return s, nil
}

// checked returns the entries of the checked leaves, in display order.
func (s *Screen) checked() []history.Entry {
	var entries []history.Entry

	for _, n := range s.tree.Checked() {
		if entry, ok := n.Data.(*history.Entry); ok {
			entries = append(entries, *entry)
		}
	}

	return entries
}

// makePlan asks the engine what a restore of the chosen entries would
// do. The confirmation shows exactly this plan.
func (s *Screen) makePlan() {
	s.planned = s.overview.Plan(s.deps.Engine, s.chosen, s.keepBoth)
	s.plan = s.planned.Checks
}

// pulled returns the folders the plan brings back although nobody
// chose them: a chosen entry was inside, and they are in the Trash.
func (s *Screen) pulled() []string {
	var paths []string

	for i, entry := range s.planned.Entries {
		if entry.Pulled && s.plan[i].Err == nil {
			paths = append(paths, entry.Path)
		}
	}

	return paths
}

// accepted returns the items of the plan the engine would restore.
func (s *Screen) accepted() []safedelete.RestoreItem {
	var items []safedelete.RestoreItem

	for _, c := range s.plan {
		if c.Err == nil {
			items = append(items, c.Item)
		}
	}

	return items
}

// conflicts counts the chosen entries whose original path is taken.
func (s *Screen) conflicts() int {
	n := 0

	for _, c := range s.plan {
		if c.Occupied {
			n++
		}
	}

	return n
}

func (s *Screen) confirmKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	page := max(s.listRows, 1)

	switch {
	case key.Matches(msg, s.keys.Confirm):
		if len(s.accepted()) == 0 {
			return s, nil // nothing to say yes to
		}

		return s, s.restore()
	case key.Matches(msg, s.keys.Decline):
		s.state = stateReview
	case key.Matches(msg, s.keys.KeepBoth):
		if s.conflicts() > 0 {
			s.keepBoth = !s.keepBoth
			s.makePlan()
		}
	case key.Matches(msg, s.keys.ListUp):
		s.listTop--
	case key.Matches(msg, s.keys.ListDown):
		s.listTop++
	case key.Matches(msg, s.keys.ListPageUp):
		s.listTop -= page
	case key.Matches(msg, s.keys.ListPageDown):
		s.listTop += page
	}

	s.listTop = min(max(s.listTop, 0), max(len(s.plan)-page, 0))

	return s, nil
}

// restore hands the accepted items of the plan to the engine.
func (s *Screen) restore() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())

	items := s.accepted()

	s.cancel = cancel
	s.run++
	s.state = stateRestoring
	s.progress = &progress{total: len(items)}

	progress, engine := s.progress, s.deps.Engine

	return tea.Batch(ui.SpinnerTick(s.spin), s.tick(), func() tea.Msg {
		results, err := engine.Restore(ctx, items, progress.record)

		return restoredMsg{results: results, err: err}
	})
}

// nodes arranges the history as a tree: a group per run with its
// trashed entries, and one group at the end for what went for good.
func (s *Screen) nodes() []*ui.Node {
	roots := make([]*ui.Node, 0, len(s.overview.Runs)+1)
	gone := &ui.Node{Label: i18n.T("undo.removed_permanently"), Badge: "cannot be restored", Tone: ui.ToneMuted}

	for i := range s.overview.Runs {
		run := &s.overview.Runs[i]
		group := &ui.Node{Label: s.runLabel(run), Search: run.ID, Data: run, Expanded: i == 0}

		if left, _ := run.InTrash(); left == 0 {
			group.Badge = "nothing left in the Trash"
		}

		for j := range run.Entries {
			group.Children = append(group.Children, s.entryNode(&run.Entries[j]))
		}

		roots = append(roots, group)

		if len(run.Removed) == 0 {
			continue
		}

		lost := &ui.Node{Label: s.runLabel(run), Data: run}

		for j := range run.Removed {
			removed := &run.Removed[j]

			lost.Children = append(lost.Children, &ui.Node{
				Label: s.label(removed.Path), Search: removed.Path, Size: removed.Size,
				Data: removed, Disabled: true,
			})
		}

		gone.Children = append(gone.Children, lost)
	}

	if len(gone.Children) > 0 {
		roots = append(roots, gone)
	}

	// Local snapshots went for good as well, and nothing brings them
	// back: listed so, with no size, since nobody measured one.
	if len(s.overview.Snapshots) > 0 {
		snaps := &ui.Node{Label: i18n.T("undo.snapshots_removed"), Badge: "cannot be restored", Tone: ui.ToneMuted}

		for i := range s.overview.Snapshots {
			snap := &s.overview.Snapshots[i]

			snaps.Children = append(snaps.Children, &ui.Node{
				Label: ui.FitMiddle(core.Visible(snap.Name), labelWidth), Search: snap.Name,
				Data: snap, Disabled: true, NoSize: true,
			})
		}

		roots = append(roots, snaps)
	}

	return roots
}

// empty reports whether the log holds nothing to list: no run that
// trashed, and no snapshot that was removed.
func (s *Screen) empty() bool {
	return len(s.overview.Runs) == 0 && len(s.overview.Snapshots) == 0
}

func (s *Screen) runLabel(run *history.Run) string {
	return history.When(s.deps.Env, run.Time) + " · " + run.Module()
}

// labelWidth is the room a path gets in a row of the tree. A longer
// path loses its middle: its end is what tells two entries apart,
// and the details pane has it whole.
const labelWidth = 38

// label is the original path of an entry as a row shows it.
func (s *Screen) label(path string) string {
	return ui.FitMiddle(s.deps.Env.Tilde(path), labelWidth)
}

// entryNode is the row of a trashed entry. Only an entry that can be
// put back can be checked, and none is checked for the user.
func (s *Screen) entryNode(entry *history.Entry) *ui.Node {
	n := &ui.Node{
		Label:    s.label(entry.Path),
		Search:   entry.Path,
		Size:     entry.Size,
		Data:     entry,
		Disabled: !entry.Restorable(),
	}

	switch entry.State() {
	case history.StateInTrash:
	case history.StateOccupied:
		n.Badge, n.Tone = "path is taken", ui.ToneWarn
	case history.StateWithFolder:
		n.Badge, n.Tone = "with its folder", ui.ToneWarn
	case history.StateBlocked:
		n.Badge, n.Tone = "cannot be put back", ui.ToneBad
	case history.StateGone:
		n.Badge = "not in the Trash"
	case history.StateReplaced:
		n.Badge, n.Tone = "replaced in Trash", ui.ToneBad
	case history.StateNotMounted:
		n.Badge, n.Tone = "volume not mounted", ui.ToneWarn
	case history.StateRestored:
		n.Badge = "restored"
	case history.StateSuperseded:
		n.Badge = "trashed again"
	case history.StateUnknown:
		n.Badge, n.Tone = "cannot be checked", ui.ToneBad
	}

	return n
}

// outcome counts the results of a restore.
type outcome struct {
	restored, skipped, canceled int
	renamed                     []string // paths given instead of the original ones
	size                        int64
	created                     []string
	failed                      []safedelete.RestoreResult
	left                        []safedelete.RestoreResult // skipped, with the reason
}

func tally(results []safedelete.RestoreResult) outcome {
	var o outcome

	for _, r := range results {
		o.created = append(o.created, r.Created...)

		switch r.Outcome {
		case safedelete.RestoreDone:
			o.restored++
			o.size += r.Item.Entry.Size

			if r.Dest != r.Item.Entry.Path {
				o.renamed = append(o.renamed, r.Dest)
			}
		case safedelete.RestoreSkipped:
			o.skipped++
			o.left = append(o.left, r)
		case safedelete.RestoreCanceled:
			o.canceled++
		case safedelete.RestoreFailed, safedelete.RestoreRefused:
			o.failed = append(o.failed, r)
		}
	}

	return o
}

// noAccess reports whether any result failed for lack of access.
func noAccess(results []safedelete.RestoreResult) bool {
	for _, r := range results {
		if errors.Is(r.Err, safedelete.ErrNoAccess) {
			return true
		}
	}

	return false
}
