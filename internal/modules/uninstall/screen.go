package uninstall

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// refresh is how often sizes that are still being measured are
// brought to the screen.
const refresh = 150 * time.Millisecond

// orphansTitle names the screen of the orphans in the title bar.
const orphansTitle = "Leftovers of removed apps"

// sortKey is what the list of applications is sorted by.
type sortKey int

const (
	sortName sortKey = iota
	sortSize
	sortUsed
	sortKeys // how many there are
)

func (k sortKey) String() string {
	switch k {
	case sortSize:
		return "size, largest first"
	case sortUsed:
		return "last used, longest ago first"
	case sortName, sortKeys:
		return "name"
	default:
		return "name"
	}
}

type listKeys struct {
	Up, Down, PageUp, PageDown, Top, Bottom key.Binding
	Open, Filter, Sort, Orphans, Rescan     key.Binding
	Back, FilterApply, FilterClear          key.Binding
}

func defaultListKeys() listKeys {
	return listKeys{
		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.up"))),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.down"))),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+b"), key.WithHelp("pgup", i18n.T("keys.page_up"))),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+f"), key.WithHelp("pgdn", i18n.T("keys.page_down"))),
		Top:      key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("g", i18n.T("keys.top"))),
		Bottom:   key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("G", i18n.T("keys.bottom"))),
		Open:     key.NewBinding(key.WithKeys("enter", "right", "l"), key.WithHelp("enter", i18n.T("keys.open"))),
		Filter:   key.NewBinding(key.WithKeys("/"), key.WithHelp("/", i18n.T("keys.filter"))),
		Sort:     key.NewBinding(key.WithKeys("s"), key.WithHelp("s", i18n.T("keys.sort"))),
		Orphans:  key.NewBinding(key.WithKeys("o"), key.WithHelp("o", i18n.T("keys.orphaned_leftovers"))),
		Rescan:   key.NewBinding(key.WithKeys("r"), key.WithHelp("r", i18n.T("keys.scan_again"))),
		Back:     key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.back"))),

		FilterApply: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.keep_filter"))),
		FilterClear: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.clear_filter"))),
	}
}

type (
	// appsMsg carries the applications a load found.
	appsMsg struct {
		run  int
		apps []*app
		err  error
	}
	// measuredMsg says that every application has its size.
	measuredMsg struct{ run int }
	// refreshMsg brings the sizes measured so far to the screen.
	refreshMsg struct{ run int }
	// closedMsg says that the flow of an application was left.
	closedMsg struct{}
)

// sizes is what is measured about the applications after the list is
// on screen. The measuring goroutines write it; the view reads it.
type sizes struct {
	mu      sync.Mutex
	bytes   map[string]int64
	partial map[string]bool
	used    map[string]time.Time
}

func newSizes() *sizes {
	return &sizes{bytes: make(map[string]int64), partial: make(map[string]bool), used: make(map[string]time.Time)}
}

func (z *sizes) size(path string) (int64, bool) {
	z.mu.Lock()
	defer z.mu.Unlock()

	n, ok := z.bytes[path]

	return n, ok
}

func (z *sizes) lastUsed(path string) (time.Time, bool) {
	z.mu.Lock()
	defer z.mu.Unlock()

	t, ok := z.used[path]

	return t, ok
}

func (z *sizes) measured() int {
	z.mu.Lock()
	defer z.mu.Unlock()

	return len(z.bytes)
}

// screen is the view of the uninstaller: the list of applications,
// and on top of it the flow of one application or of the orphans.
type screen struct {
	deps  ui.Deps
	base  facts
	facts *memo
	theme ui.Theme
	keys  listKeys
	spin  spinner.Model

	run     int
	cancel  context.CancelFunc
	loading bool
	// measuring tells whether sizes are still being taken.
	measuring bool
	err       error

	apps   []*app
	rows   []*app // what the filter shows, sorted
	sizes  *sizes
	sort   sortKey
	cursor int
	offset int
	// band is the cursor's band, gliding between rows.
	band ui.Glide

	filter    textinput.Model
	filtering bool
	// notice is a remark about the last key, shown until the next one.
	notice string

	width, height int

	// sub is the open flow, nil on the list.
	sub      ui.Screen
	subTitle string
}

func newScreen(deps ui.Deps, f facts) *screen {
	filter := textinput.New()
	filter.Prompt = "/ "
	filter.Placeholder = "name or bundle identifier"

	return &screen{
		deps:   deps,
		base:   f,
		facts:  newMemo(f),
		theme:  ui.NewTheme(deps.Dark),
		keys:   defaultListKeys(),
		spin:   ui.NewSpinner(ui.NewTheme(deps.Dark)),
		filter: filter,
		sizes:  newSizes(),
		band:   ui.NewGlide(),
	}
}

// Init looks for the applications.
func (s *screen) Init() tea.Cmd { return s.load() }

// Title names the list, or the open application.
func (s *screen) Title() string {
	if s.sub != nil {
		return "Uninstall › " + s.subTitle
	}

	return "Uninstall applications"
}

// Status describes the state for the title bar.
func (s *screen) Status() string {
	switch {
	case s.sub != nil:
		return s.sub.Status()
	case s.loading:
		return "looking for applications"
	case s.measuring:
		return fmt.Sprintf("measuring %d of %d", s.sizes.measured(), s.measurable())
	default:
		return core.Plural(len(s.apps), "application")
	}
}

// Capturing reports whether text is being typed.
func (s *screen) Capturing() bool {
	if s.sub != nil {
		return s.sub.Capturing()
	}

	return s.filtering
}

// Busy reports whether a removal is running.
func (s *screen) Busy() bool { return s.sub != nil && s.sub.Busy() }

// Keys lists the bindings of the current state.
func (s *screen) Keys() [][]key.Binding {
	k := s.keys

	switch {
	case s.sub != nil:
		return s.sub.Keys()
	case s.filtering:
		return [][]key.Binding{{k.FilterApply, k.FilterClear}}
	case s.loading:
		return [][]key.Binding{{k.Back}}
	default:
		return [][]key.Binding{
			{k.Open, k.Filter, k.Sort, k.Orphans},
			{k.Up, k.Down, k.PageUp, k.PageDown, k.Top, k.Bottom},
			{k.Rescan, k.Back},
		}
	}
}

// Update handles a message.
func (s *screen) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	if f, ok := msg.(ui.FrameMsg); ok {
		return s, s.frame(f)
	}

	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		s.theme = ui.NewTheme(msg.IsDark())
		s.deps.Dark = msg.IsDark()
	case appsMsg:
		return s, s.loaded(msg)
	case refreshMsg:
		if msg.run != s.run || !s.measuring {
			return s, nil
		}

		s.arrange()

		return s, s.tick()
	case measuredMsg:
		if msg.run == s.run {
			s.measuring = false
			s.arrange()
		}

		return s, nil
	case closedMsg:
		// Back on the list: what was just removed must not be on it.
		s.sub = nil

		return s, s.load()
	}

	if s.sub != nil {
		var cmd tea.Cmd

		s.sub, cmd = s.sub.Update(msg)

		return s, closing(cmd)
	}

	return s.listUpdate(msg)
}

// load looks for the applications again. Sizes already taken stay.
func (s *screen) load() tea.Cmd {
	if s.cancel != nil {
		s.cancel()
	}

	ctx, cancel := context.WithCancel(context.Background())

	s.cancel = cancel
	s.run++
	s.loading = true
	s.measuring = false
	s.err = nil

	run, deps, f := s.run, s.deps, s.facts

	return tea.Batch(ui.SpinnerTick(s.spin), func() tea.Msg {
		sv, err := newSurvey(ctx, deps.Env, deps.Config, f, withTools)
		if err != nil {
			return appsMsg{run: run, err: err}
		}

		return appsMsg{run: run, apps: sv.apps}
	})
}

// measurable counts the applications that have a size to take.
func (s *screen) measurable() int {
	n := 0

	for _, a := range s.apps {
		if !a.link {
			n++
		}
	}

	return n
}

// measure takes the size and the last use of every application that
// has none yet, several at a time, while the list is already on
// screen.
func (s *screen) measure(ctx context.Context) tea.Cmd {
	run, apps, z, f := s.run, s.apps, s.sizes, s.facts

	return func() tea.Msg {
		var wg sync.WaitGroup

		links := fsscan.NewLinks()
		jobs := make(chan *app)

		for range min(maxWorkers, runtime.NumCPU()) {
			wg.Go(func() {
				for a := range jobs {
					usage, err := fsscan.Measure(ctx, a.path, links)
					used, known := f.lastUsed(ctx, a.path)

					if ctx.Err() != nil {
						continue
					}

					z.mu.Lock()
					z.bytes[a.path] = usage.Bytes
					z.partial[a.path] = err != nil || usage.Denied > 0

					if known {
						z.used[a.path] = used
					}
					z.mu.Unlock()
				}
			})
		}

		for _, a := range apps {
			if _, done := z.size(a.path); a.link || done {
				continue
			}

			jobs <- a
		}

		close(jobs)
		wg.Wait()

		return measuredMsg{run: run}
	}
}

func (s *screen) tick() tea.Cmd {
	run := s.run

	return tea.Tick(refresh, func(time.Time) tea.Msg { return refreshMsg{run: run} })
}

// listUpdate handles a message that is for the list itself.
func (s *screen) listUpdate(msg tea.Msg) (ui.Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		if !s.loading && !s.measuring {
			return s, nil
		}

		var cmd tea.Cmd

		s.spin, cmd = s.spin.Update(msg)

		return s, cmd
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

// loaded puts a list of applications on screen and starts measuring.
func (s *screen) loaded(msg appsMsg) tea.Cmd {
	if msg.run != s.run {
		return nil // a load that was replaced
	}

	current := s.current()

	s.loading = false
	s.err = msg.err
	s.apps = msg.apps
	s.measuring = msg.err == nil && len(msg.apps) > 0
	s.arrange()

	if current != nil {
		s.seek(current.path)
	}

	if !s.measuring {
		return nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel

	return tea.Batch(ui.SpinnerTick(s.spin), s.tick(), s.measure(ctx))
}

// closing turns the flow's wish to close into a return to the list:
// the shell would close the whole module on it.
func closing(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}

	return func() tea.Msg {
		msg := cmd()
		if _, back := msg.(ui.BackMsg); back {
			return closedMsg{}
		}

		return msg
	}
}

func (s *screen) key(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	s.notice = ""

	if s.filtering {
		return s.filterKey(msg)
	}

	switch {
	case key.Matches(msg, s.keys.Back):
		return s.back()
	case key.Matches(msg, s.keys.Rescan):
		// A new look at everything: what the tools said is asked again.
		s.facts = newMemo(s.base)
		s.sizes = newSizes()

		return s, s.load()
	case s.loading, s.navigate(msg):
	case key.Matches(msg, s.keys.Sort):
		s.sort = (s.sort + 1) % sortKeys
		s.arrange()
	case key.Matches(msg, s.keys.Filter):
		s.filtering = true

		return s, s.filter.Focus()
	case key.Matches(msg, s.keys.Orphans):
		// A rule that is switched off offers nothing, here as on the
		// command line.
		if !s.deps.Config.Enabled(orphansID) {
			s.notice = "The rule " + orphansID + " is switched off in the configuration: " +
				"leftovers of removed applications are not looked for."

			return s, nil
		}

		// An application nobody could read holds the orphans back: say
		// so here, where an empty list would say nothing.
		if i := slices.IndexFunc(s.apps, func(a *app) bool { return a.unread }); i >= 0 {
			s.notice = "Leftovers of removed applications are not offered while " + s.apps[i].name +
				" is installed: broom could not read its Info.plist, and one of them may be its own."

			return s, nil
		}

		return s.open(s.orphanFlow(), orphansTitle)
	case key.Matches(msg, s.keys.Open):
		if a := s.current(); a != nil && a.openable() {
			return s.open(s.appFlow(a.path, a.name), a.name)
		}
	}

	return s, nil
}

// navigate moves the cursor. It reports whether the key was one that
// does.
func (s *screen) navigate(msg tea.KeyPressMsg) bool {
	page := max(s.listRows()-1, 1)

	switch {
	case key.Matches(msg, s.keys.Up):
		s.move(-1)
	case key.Matches(msg, s.keys.Down):
		s.move(1)
	case key.Matches(msg, s.keys.PageUp):
		s.move(-page)
	case key.Matches(msg, s.keys.PageDown):
		s.move(page)
	case key.Matches(msg, s.keys.Top):
		s.move(-len(s.rows))
	case key.Matches(msg, s.keys.Bottom):
		s.move(len(s.rows))
	default:
		return false
	}

	return true
}

// back leaves the screen, or first the filter.
func (s *screen) back() (ui.Screen, tea.Cmd) {
	if s.filter.Value() != "" {
		s.filter.SetValue("")
		s.arrange()

		return s, nil
	}

	if s.cancel != nil {
		s.cancel()
	}

	return s, ui.Back
}

// open puts a flow on top of the list.
func (s *screen) open(flow *ui.Flow, title string) (ui.Screen, tea.Cmd) {
	s.sub, s.subTitle = flow, title

	return s, closing(flow.Init())
}

// openable reports whether there is anything to show for the
// application: what ships with macOS, a link, and what the
// configuration excludes have no screen of their own.
func (a *app) openable() bool {
	return a.block == blockNone || a.block == blockRunning || a.block == blockLocked || a.block == blockFlagged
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
		s.arrange()

		return s, nil
	}

	var cmd tea.Cmd

	s.filter, cmd = s.filter.Update(msg)
	s.arrange()

	return s, cmd
}
