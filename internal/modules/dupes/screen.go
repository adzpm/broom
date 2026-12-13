package dupes

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// state is where the screen is in its sequence: choose the folders,
// search, review the groups, confirm, move to the Trash, sum up.
type state int

const (
	stateSetup state = iota
	stateSearching
	stateReview
	stateConfirm
	stateMoving
	stateSummary
)

// typing is what the text field is being used for.
type typing int

const (
	typingNothing typing = iota
	typingFolder         // a folder to search, on the setup screen
	typingFilter         // the filter of the review
	typingKeepIn         // the folder whose copies stay
)

// switchedOff is what the screen says instead of searching when the
// configuration switches the rule off.
const switchedOff = "The rule " + RuleID + " is switched off in the configuration, so nothing is searched."

// refresh is how often progress on screen is updated.
const refresh = 100 * time.Millisecond

type (
	tickMsg       struct{ run int }
	searchDoneMsg struct {
		run    int
		result *Result
		err    error
	}
	moveDoneMsg struct {
		results []safedelete.Result
		err     error
	}
)

// Screen is the view of the duplicate finder.
type Screen struct {
	deps  ui.Deps
	theme ui.Theme
	keys  keys

	state         state
	width, height int
	spin          spinner.Model
	run           int
	cancel        context.CancelFunc

	input  textinput.Model
	typing typing
	// problem is why the text last entered was not taken.
	problem string

	// Setup.
	opts   Options
	cursor int // the folder under the cursor

	// Searching.
	progress *searchProgress
	started  time.Time
	scanned  time.Time // when the groups on screen were found
	took     time.Duration
	scanErr  error

	// Review.
	result *Result
	tree   *ui.Tree
	rows   map[*Copy]*ui.Node
	owner  map[*Copy]*Group
	nodes  map[*Group]*ui.Node
	// labelWidth is the width the path labels were last cut to.
	labelWidth int
	menu       bool
	menuCursor int
	// notice says what the last smart selection did.
	notice string

	// Confirmation and moving.
	removal  removal
	refused  []safedelete.Check
	list     []confirmLine // what goes and what stays, line by line
	listTop  int
	listRows int
	moving   *moveProgress

	// Summary.
	results []safedelete.Result
	runErr  error

	// band is the cursor's band in the list of folders, gliding.
	band ui.Glide
}

func newScreen(deps ui.Deps, opts Options) *Screen {
	theme := ui.NewTheme(deps.Dark)

	return &Screen{
		deps:  deps,
		theme: theme,
		keys:  defaultKeys(),
		spin:  ui.NewSpinner(ui.NewTheme(deps.Dark)),
		band:  ui.NewGlide(),
		input: textinput.New(),
		opts:  opts,
		tree:  ui.NewTree(nil, theme),
	}
}

// Init does nothing: the screen opens on the choice of folders, and
// searches when asked to.
func (*Screen) Init() tea.Cmd { return nil }

// Title is the screen title.
func (*Screen) Title() string { return title }

// Capturing reports whether text is being typed.
func (s *Screen) Capturing() bool { return s.typing != typingNothing }

// Busy reports whether copies are being moved to the Trash.
func (s *Screen) Busy() bool { return s.state == stateMoving }

// Status describes the state for the title bar.
func (s *Screen) Status() string {
	switch s.state {
	case stateSetup:
		return i18n.T("dupes.status_setup")
	case stateSearching:
		return i18n.T("dupes.status_searching")
	case stateReview:
		return i18n.T("dupes.status_searched", "seconds", i18n.Decimal(s.took.Seconds(), 1))
	case stateConfirm:
		return i18n.T("flow.status_confirm")
	case stateMoving:
		return i18n.T("dupes.status_moving")
	case stateSummary:
		return i18n.T("flow.status_done")
	default:
		return ""
	}
}

// searchProgress is written by the search and read by the view.
type searchProgress struct {
	mu sync.Mutex
	at Progress
}

// record keeps the furthest point reported: reports come from several
// goroutines and may arrive out of order.
func (p *searchProgress) record(now Progress) {
	p.mu.Lock()
	defer p.mu.Unlock()

	switch {
	case now.Phase < p.at.Phase:
		return
	case now.Phase > p.at.Phase:
		p.at = now
	default:
		p.at.Files = max(p.at.Files, now.Files)
		p.at.Done, p.at.Total = max(p.at.Done, now.Done), max(p.at.Total, now.Total)
		p.at.Bytes, p.at.BytesTotal = max(p.at.Bytes, now.Bytes), max(p.at.BytesTotal, now.BytesTotal)
		p.at.Current = now.Current
	}
}

func (p *searchProgress) snapshot() Progress {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.at
}

// moveProgress is written by the engine and read by the view.
type moveProgress struct {
	mu          sync.Mutex
	done, total int
	moved       int64
	last        string
}

func (p *moveProgress) record(res safedelete.Result) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.done++
	p.last = res.Item.Finding.Path

	if res.Outcome == safedelete.OutcomeTrashed {
		p.moved += res.Freed
	}
}

func (p *moveProgress) snapshot() (int, int, int64, string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.done, p.total, p.moved, p.last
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

		return s, nil
	case spinner.TickMsg:
		if s.state != stateSearching && s.state != stateMoving {
			return s, nil
		}

		var cmd tea.Cmd

		s.spin, cmd = s.spin.Update(msg)

		return s, cmd
	case tickMsg:
		if msg.run != s.run || (s.state != stateSearching && s.state != stateMoving) {
			return s, nil
		}

		return s, s.tick()
	case searchDoneMsg:
		return s.searchDone(msg)
	case moveDoneMsg:
		s.results, s.runErr = msg.results, msg.err
		s.state = stateSummary

		return s, nil
	case tea.KeyPressMsg:
		return s.key(msg)
	}

	if s.typing != typingNothing {
		var cmd tea.Cmd

		s.input, cmd = s.input.Update(msg)

		return s, cmd
	}

	return s, nil
}

func (s *Screen) tick() tea.Cmd {
	run := s.run

	return tea.Tick(refresh, func(time.Time) tea.Msg { return tickMsg{run: run} })
}

// startSearch searches the chosen folders off the interface goroutine.
func (s *Screen) startSearch() tea.Cmd {
	if s.cancel != nil {
		s.cancel()
	}

	ctx, cancel := context.WithCancel(context.Background())

	s.cancel = cancel
	s.run++
	s.state = stateSearching
	s.progress = &searchProgress{}
	s.started = s.deps.Env.Now()
	s.scanErr = nil
	s.typing = typingNothing
	s.menu = false
	s.notice = ""

	run, progress, opts, deps := s.run, s.progress, s.opts, s.deps
	opts.Folders = slices.Clone(opts.Folders)

	return tea.Batch(ui.SpinnerTick(s.spin), s.tick(), func() tea.Msg {
		result, err := search(ctx, deps.Env, deps.Config, opts, progress.record)

		return searchDoneMsg{run: run, result: result, err: err}
	})
}

func (s *Screen) searchDone(msg searchDoneMsg) (ui.Screen, tea.Cmd) {
	if msg.run != s.run || s.state != stateSearching {
		return s, nil // a search that was stopped or replaced
	}

	s.scanned = s.deps.Env.Now()
	s.took = s.scanned.Sub(s.started)
	s.scanErr = msg.err
	s.result = msg.result

	if s.result == nil {
		s.result = &Result{Options: s.opts}
	}

	s.buildTree()
	s.state = stateReview

	return s, nil
}

// startMove hands the confirmed removal to the engine.
func (s *Screen) startMove() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())

	s.cancel = cancel
	s.run++
	s.state = stateMoving
	s.moving = &moveProgress{total: len(s.removal.items)}

	items, progress, engine := s.removal.items, s.moving, s.deps.Engine

	return tea.Batch(ui.SpinnerTick(s.spin), s.tick(), func() tea.Msg {
		results, err := engine.Execute(ctx, items, progress.record)

		return moveDoneMsg{results: results, err: err}
	})
}

func (s *Screen) key(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch s.state {
	case stateSetup:
		return s.setupKey(msg)
	case stateSearching:
		if key.Matches(msg, s.keys.Stop) {
			s.cancel()
			s.state = stateSetup
		}
	case stateReview:
		return s.reviewKey(msg)
	case stateConfirm:
		return s.confirmKey(msg)
	case stateMoving:
		if key.Matches(msg, s.keys.Cancel) {
			s.cancel() // the engine finishes the copy in hand, then stops
		}
	case stateSummary:
		switch {
		case key.Matches(msg, s.keys.Again):
			return s, s.startSearch()
		case key.Matches(msg, s.keys.Back):
			return s, ui.Back
		}
	}

	return s, nil
}

// ask opens the text field for something.
func (s *Screen) ask(what typing, prompt, value string) tea.Cmd {
	s.typing = what
	s.problem = ""
	s.input.Prompt = prompt
	s.input.SetValue(value)
	s.input.CursorEnd()

	return s.input.Focus()
}

// answered closes the text field and returns what was typed.
func (s *Screen) answered() string {
	s.typing = typingNothing
	s.input.Blur()

	return strings.TrimSpace(s.input.Value())
}

func (s *Screen) setupKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	if s.typing == typingFolder {
		return s.folderKey(msg)
	}

	switch {
	case key.Matches(msg, s.keys.Back):
		return s, ui.Back
	case key.Matches(msg, s.keys.Search):
		switch {
		case !s.deps.Config.Enabled(RuleID):
			s.problem = switchedOff

			return s, nil
		case len(s.opts.Folders) == 0:
			s.problem = i18n.T("dupes.add_folder_first")

			return s, nil
		}

		return s, s.startSearch()
	case key.Matches(msg, s.keys.Up):
		s.cursor = max(s.cursor-1, 0)
		s.band.To(s.cursor)
	case key.Matches(msg, s.keys.Down):
		s.cursor = min(s.cursor+1, max(len(s.opts.Folders)-1, 0))
		s.band.To(s.cursor)
	case key.Matches(msg, s.keys.Add):
		return s, s.ask(typingFolder, i18n.T("dupes.prompt_folder")+" ", "~/")
	case key.Matches(msg, s.keys.Drop):
		if s.cursor < len(s.opts.Folders) {
			s.opts.Folders = slices.Delete(s.opts.Folders, s.cursor, s.cursor+1)
			s.cursor = min(s.cursor, max(len(s.opts.Folders)-1, 0))
		}
	case key.Matches(msg, s.keys.Smaller):
		s.opts.MinSize = stepSize(s.opts.MinSize, -1)
	case key.Matches(msg, s.keys.Larger):
		s.opts.MinSize = stepSize(s.opts.MinSize, 1)
	}

	s.problem = ""

	return s, nil
}

// folderKey handles a key while a folder to search is being typed.
func (s *Screen) folderKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch {
	case key.Matches(msg, s.keys.InputCancel):
		s.answered()

		return s, nil
	case key.Matches(msg, s.keys.InputApply):
		typed := s.answered()
		if typed == "" {
			return s, nil
		}

		folder := s.deps.Env.Expand(typed)

		path, why := resolveFolder(s.deps.Env, newSkipper(s.deps.Env, s.deps.Config, s.opts.Swept, s.opts.Taken), folder)
		if why != "" {
			s.problem = s.show(folder) + ": " + why

			return s, nil
		}

		if !slices.Contains(s.opts.Folders, path) {
			s.opts.Folders = append(s.opts.Folders, path)
		}

		s.cursor = slices.Index(s.opts.Folders, path)

		return s, nil
	}

	var cmd tea.Cmd

	s.input, cmd = s.input.Update(msg)

	return s, cmd
}

// sizeSteps are the smallest-file sizes the setup screen steps through.
var sizeSteps = []int64{
	1, 1_000, 10_000, 100_000, 500_000, 1_000_000, 5_000_000, 10_000_000, 50_000_000,
	100_000_000, 500_000_000, 1_000_000_000,
}

// stepSize moves a size to the next step up or down.
func stepSize(size int64, direction int) int64 {
	if direction > 0 {
		for _, step := range sizeSteps {
			if step > size {
				return step
			}
		}

		return size
	}

	for _, step := range slices.Backward(sizeSteps) {
		if step < size {
			return step
		}
	}

	return size
}

func (s *Screen) reviewKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch {
	case s.typing == typingFilter:
		return s.filterKey(msg)
	case s.typing == typingKeepIn:
		return s.keepInKey(msg)
	case s.menu:
		return s.menuKey(msg)
	}

	switch {
	case key.Matches(msg, s.keys.Back):
		if s.tree.Filter() != "" {
			s.tree.SetFilter("")

			return s, nil
		}

		// Back to the choice of folders; from there, out.
		s.state = stateSetup

		return s, nil
	case key.Matches(msg, s.keys.Rescan):
		return s, s.startSearch()
	case len(s.result.Groups) == 0:
		return s, nil
	case key.Matches(msg, s.keys.Filter):
		return s, s.ask(typingFilter, "/ ", s.tree.Filter())
	case key.Matches(msg, s.keys.Smart):
		s.menu, s.menuCursor = true, 0

		return s, nil
	case key.Matches(msg, s.keys.Keep):
		if c := s.current(); c != nil {
			s.keep(c)
			s.notice = ""

			return s, nil
		}
	case key.Matches(msg, s.keys.Move):
		s.makePlan()

		return s, nil
	}

	if s.tree.Update(msg) {
		s.notice = ""
	}

	return s, nil
}

func (s *Screen) filterKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch {
	case key.Matches(msg, s.keys.InputApply):
		s.answered()

		return s, nil
	case key.Matches(msg, s.keys.InputCancel):
		s.answered()
		s.tree.SetFilter("")

		return s, nil
	}

	var cmd tea.Cmd

	s.input, cmd = s.input.Update(msg)
	s.tree.SetFilter(s.input.Value())

	return s, cmd
}

func (s *Screen) confirmKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	page := max(s.listRows, 1)

	switch {
	case key.Matches(msg, s.keys.Confirm):
		if len(s.removal.items) == 0 {
			return s, nil // everything was refused: nothing to say yes to
		}

		return s, s.startMove()
	case key.Matches(msg, s.keys.Decline):
		s.state = stateReview
	case key.Matches(msg, s.keys.ListUp):
		s.listTop--
	case key.Matches(msg, s.keys.ListDown):
		s.listTop++
	case key.Matches(msg, s.keys.ListPageUp):
		s.listTop -= page
	case key.Matches(msg, s.keys.ListPageDown):
		s.listTop += page
	}

	s.listTop = min(max(s.listTop, 0), max(len(s.list)-page, 0))

	return s, nil
}

// current is the copy under the cursor, or nil on any other row.
func (s *Screen) current() *Copy {
	n := s.tree.Current()
	if n == nil {
		return nil
	}

	c, _ := n.Data.(*Copy)

	return c
}

// folderOf is the folder of the copy under the cursor, as a start for
// "keep the copies in a folder".
func (s *Screen) folderOf() string {
	if c := s.current(); c != nil {
		return s.show(filepath.Dir(c.Path))
	}

	if n := s.tree.Current(); n != nil {
		if g, ok := n.Data.(*Group); ok {
			return s.show(filepath.Dir(g.Keeper().Path))
		}
	}

	return "~/"
}

// show is a path as the screen prints it: short, and free of
// characters that would draw anything but themselves.
func (s *Screen) show(path string) string {
	return printable(s.deps.Env.Tilde(path))
}
