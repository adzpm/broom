package updates

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// refresh is how often the progress of a check is brought to the
// screen.
const refresh = 150 * time.Millisecond

// sortKey is what the list is sorted by.
type sortKey int

const (
	sortName sortKey = iota
	sortSource
	sortStatus
	sortKeys // how many there are
)

func (k sortKey) String() string {
	switch k {
	case sortSource:
		return i18n.T("updates.sort_source")
	case sortStatus:
		return i18n.T("updates.sort_status")
	case sortName, sortKeys:
		return i18n.T("updates.sort_name")
	default:
		return i18n.T("updates.sort_name")
	}
}

type listKeys struct {
	Up, Down, PageUp, PageDown, Top, Bottom key.Binding
	Check, Store, Filter, Sort, Reread      key.Binding
	Stop, Back, FilterApply, FilterClear    key.Binding
}

func defaultListKeys() listKeys {
	return listKeys{
		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.up"))),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.down"))),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+b"), key.WithHelp("pgup", i18n.T("keys.page_up"))),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+f"), key.WithHelp("pgdn", i18n.T("keys.page_down"))),
		Top:      key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("g", i18n.T("keys.top"))),
		Bottom:   key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("G", i18n.T("keys.bottom"))),
		Check:    key.NewBinding(key.WithKeys("c"), key.WithHelp("c", i18n.T("updates.key_check"))),
		Store:    key.NewBinding(key.WithKeys("a"), key.WithHelp("a", i18n.T("updates.key_app_store"))),
		Filter:   key.NewBinding(key.WithKeys("/"), key.WithHelp("/", i18n.T("keys.filter"))),
		Sort:     key.NewBinding(key.WithKeys("s"), key.WithHelp("s", i18n.T("keys.sort"))),
		Reread:   key.NewBinding(key.WithKeys("r"), key.WithHelp("r", i18n.T("updates.key_reread"))),
		Stop:     key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.stop"))),
		Back:     key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.back"))),

		FilterApply: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.keep_filter"))),
		FilterClear: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.clear_filter"))),
	}
}

type (
	// surveyedMsg carries the list read from disk.
	surveyedMsg struct {
		run    int
		report *Report
	}
	// checkedMsg carries the list after a check.
	checkedMsg struct {
		run    int
		report *Report
	}
	// tickMsg brings the progress of a check to the screen.
	tickMsg struct{ run int }
	// openedMsg says how opening the App Store went.
	openedMsg struct{ err error }
)

// progress is how far a check is; the check writes it, the view reads it.
type progress struct {
	done, total atomic.Int64
}

// screen is the list of applications and what is known of each.
type screen struct {
	mod   Module
	deps  ui.Deps
	theme ui.Theme
	keys  listKeys
	spin  spinner.Model

	run      int
	cancel   context.CancelFunc
	loading  bool
	checking bool
	progress *progress

	report *Report
	rows   []*Entry // what the filter shows, sorted
	sort   sortKey
	cursor int
	offset int
	band   ui.Glide

	filter    textinput.Model
	filtering bool
	// notice is a remark about the last key, shown until the next one.
	notice string

	width, height int
}

func newScreen(m Module, deps ui.Deps) *screen {
	filter := textinput.New()
	filter.Prompt = "/ "
	filter.Placeholder = i18n.T("updates.filter_placeholder")

	th := ui.NewTheme(deps.Dark)

	return &screen{
		mod: m, deps: deps, theme: th, keys: defaultListKeys(), spin: ui.NewSpinner(th),
		filter: filter, band: ui.NewGlide(), progress: &progress{},
	}
}

// Init reads the list from disk. Nothing goes online.
func (s *screen) Init() tea.Cmd { return s.read() }

// Title names the module.
func (s *screen) Title() string { return i18n.Text(title) }

// Status describes the state for the masthead.
func (s *screen) Status() string {
	switch {
	case s.loading:
		return i18n.T("updates.status_reading")
	case s.checking:
		return i18n.T("updates.status_checking", "done", int(s.progress.done.Load()),
			"total", int(s.progress.total.Load()))
	case s.report == nil:
		return ""
	default:
		return i18n.N("updates.applications", len(s.report.Entries))
	}
}

// Capturing reports whether text is being typed.
func (s *screen) Capturing() bool { return s.filtering }

// Busy is false: the module changes nothing on disk. A check is let go
// when the interface quits.
func (s *screen) Busy() bool { return false }

// Keys lists the bindings of the current state.
func (s *screen) Keys() [][]key.Binding {
	k := s.keys

	switch {
	case s.filtering:
		return [][]key.Binding{{k.FilterApply, k.FilterClear}}
	case s.loading:
		return [][]key.Binding{{k.Back}}
	case s.checking:
		return [][]key.Binding{{k.Stop, k.Filter, k.Sort}, {k.Up, k.Down, k.PageUp, k.PageDown, k.Top, k.Bottom}}
	default:
		return [][]key.Binding{
			{k.Check, k.Filter, k.Sort},
			{k.Up, k.Down, k.PageUp, k.PageDown, k.Top, k.Bottom},
			{k.Store, k.Reread, k.Back},
		}
	}
}

// Update handles a message.
func (s *screen) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case ui.FrameMsg:
		s.band.Frame(msg)
	case tea.BackgroundColorMsg:
		s.theme = ui.NewTheme(msg.IsDark())
		s.deps.Dark = msg.IsDark()
	case surveyedMsg, checkedMsg, tickMsg, openedMsg:
		return s, s.result(msg)
	case spinner.TickMsg:
		if !s.loading && !s.checking {
			return s, nil
		}

		var cmd tea.Cmd

		s.spin, cmd = s.spin.Update(msg)

		return s, cmd
	case tea.KeyPressMsg:
		return s.key(msg)
	default:
		if s.filtering {
			var cmd tea.Cmd

			s.filter, cmd = s.filter.Update(msg)

			return s, cmd
		}
	}

	return s, nil
}

// Activity tells the frame how often this screen needs frames.
func (s *screen) Activity() ui.Activity { return s.band.Activity() }

// Working reports whether the list is being read or checked.
func (s *screen) Working() bool { return s.loading || s.checking }

// result takes what work started by the screen brought back.
func (s *screen) result(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case surveyedMsg:
		if msg.run == s.run {
			s.loading = false
			s.show(msg.report)
		}
	case checkedMsg:
		if msg.run == s.run {
			s.checking = false
			s.show(msg.report)
		}
	case tickMsg:
		if msg.run == s.run && s.checking {
			return s.tick()
		}
	case openedMsg:
		if msg.err != nil {
			s.notice = i18n.T("updates.store_not_opened")
		}
	}

	return nil
}

// show puts a list on screen, keeping the cursor where it was.
func (s *screen) show(r *Report) {
	current := s.current()
	s.report = r
	s.arrange()

	if current != nil {
		s.seek(current.App.Path)
	}
}

// read reads the list from disk again: what the last check said goes.
func (s *screen) read() tea.Cmd {
	s.stop()

	s.run++
	s.loading = true

	run, m, e := s.run, s.mod, s.deps.Env

	return tea.Batch(ui.SpinnerTick(s.spin), func() tea.Msg {
		return surveyedMsg{run: run, report: m.survey(e)}
	})
}

// check reads the list from disk again and asks what is online.
func (s *screen) check() tea.Cmd {
	s.stop()

	ctx, cancel := context.WithCancel(context.Background())

	s.cancel = cancel
	s.run++
	s.checking = true
	s.progress = &progress{}

	run, m, e, p := s.run, s.mod, s.deps.Env, s.progress

	return tea.Batch(ui.SpinnerTick(s.spin), s.tick(), func() tea.Msg {
		r := m.survey(e)
		p.total.Store(int64(len(r.addresses())))
		r.check(ctx, m.fetcherOf(e), e.Now, func(done, total int) {
			p.done.Store(int64(done))
			p.total.Store(int64(total))
		})

		return checkedMsg{run: run, report: r}
	})
}

// stop ends a check under way; what it asked so far is kept.
func (s *screen) stop() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
}

func (s *screen) tick() tea.Cmd {
	run := s.run

	return tea.Tick(refresh, func(time.Time) tea.Msg { return tickMsg{run: run} })
}

func (s *screen) key(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	s.notice = ""

	if s.filtering {
		return s.filterKey(msg)
	}

	switch {
	case s.checking && key.Matches(msg, s.keys.Stop):
		s.stop()

		return s, nil
	case key.Matches(msg, s.keys.Back):
		return s.back()
	case s.loading:
	case s.navigate(msg):
	case key.Matches(msg, s.keys.Sort):
		s.sort = (s.sort + 1) % sortKeys
		s.arrange()
	case key.Matches(msg, s.keys.Filter):
		s.filtering = true

		return s, s.filter.Focus()
	case s.checking:
	case key.Matches(msg, s.keys.Check):
		return s, s.check()
	case key.Matches(msg, s.keys.Reread):
		return s, s.read()
	case key.Matches(msg, s.keys.Store):
		return s, s.openStore()
	}

	return s, nil
}

// openStore opens the App Store's page of the application under the
// cursor: only on this key, and only for an application from there
// whose page a check has learned.
func (s *screen) openStore() tea.Cmd {
	en := s.current()
	if en == nil || en.Manager != ManagedByAppStore {
		s.notice = i18n.T("updates.store_not_from")

		return nil
	}

	i := slices.IndexFunc(en.Answers, func(a Answer) bool { return a.Source == SourceAppStore && a.TrackID > 0 })
	if i < 0 {
		s.notice = i18n.T("updates.store_check_first")

		return nil
	}

	if s.deps.Env.Sandboxed || s.deps.Env.Root != "/" {
		s.notice = i18n.T("updates.store_sandbox")

		return nil
	}

	page, open := storePage(en.Answers[i].TrackID), s.mod.opener

	return func() tea.Msg { return openedMsg{err: open(context.Background(), page)} }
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

	s.stop()

	return s, ui.Back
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

// arrange applies the filter and the sort order.
func (s *screen) arrange() {
	current := s.current()
	needle := strings.ToLower(strings.TrimSpace(s.filter.Value()))

	s.rows = s.rows[:0]

	if s.report != nil {
		for _, en := range s.report.Entries {
			if needle == "" || strings.Contains(strings.ToLower(en.App.Name), needle) ||
				strings.Contains(strings.ToLower(en.App.ID), needle) ||
				strings.Contains(strings.ToLower(sourceName(en.Source())), needle) {
				s.rows = append(s.rows, en)
			}
		}
	}

	slices.SortStableFunc(s.rows, s.less)

	if current != nil {
		s.seek(current.App.Path)
	}

	s.clamp()
}

// sourceOrder orders the sources; what has none comes last.
var sourceOrder = []Source{SourceHomebrew, SourceAppStore, SourceSparkle, ""}

// statusOrder puts what needs doing first.
var statusOrder = []Status{
	StatusUpdate, StatusFailed, StatusNotChecked, StatusUnknown, StatusNoneKnown, StatusUpToDate,
}

// less orders two applications by the current sort key. The list
// arrives sorted by name, which breaks every tie.
func (s *screen) less(a, b *Entry) int {
	switch s.sort {
	case sortSource:
		return slices.Index(sourceOrder, a.Source()) - slices.Index(sourceOrder, b.Source())
	case sortStatus:
		return slices.Index(statusOrder, a.Status()) - slices.Index(statusOrder, b.Status())
	case sortName, sortKeys:
	}

	return 0
}

func (s *screen) current() *Entry {
	if s.cursor < 0 || s.cursor >= len(s.rows) {
		return nil
	}

	return s.rows[s.cursor]
}

func (s *screen) seek(path string) {
	if i := slices.IndexFunc(s.rows, func(en *Entry) bool { return en.App.Path == path }); i >= 0 {
		s.cursor = i
	}
}

func (s *screen) move(delta int) {
	s.cursor += delta
	s.clamp()
}

func (s *screen) clamp() {
	rows := s.listRows()

	s.cursor = min(max(s.cursor, 0), max(len(s.rows)-1, 0))

	if s.cursor < s.offset {
		s.offset = s.cursor
	}

	if s.cursor >= s.offset+rows {
		s.offset = s.cursor - rows + 1
	}

	s.offset = max(min(s.offset, len(s.rows)-rows), 0)
	s.band.To(s.cursor - s.offset)
}
