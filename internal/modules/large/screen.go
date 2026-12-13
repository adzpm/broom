package large

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
	"golang.org/x/sys/unix"
)

// maxListed caps the files the review tree holds, so that a home with
// tens of thousands of old files stays quick to browse. The largest
// (or, sorted by age, the oldest) are listed.
const maxListed = 10000

// topShown is how many of the largest files found so far the scanning
// view keeps.
const topShown = 50

type screenKeys struct {
	Sort, Group, Reveal, Limits key.Binding
	Next, Apply, Cancel         key.Binding
}

func defaultScreenKeys() screenKeys {
	return screenKeys{
		Sort:   key.NewBinding(key.WithKeys("s"), key.WithHelp("s", i18n.T("keys.sort_by_size_or_age"))),
		Group:  key.NewBinding(key.WithKeys("v"), key.WithHelp("v", i18n.T("keys.view_by_type_or_folder"))),
		Reveal: key.NewBinding(key.WithKeys("o"), key.WithHelp("o", i18n.T("keys.show_in_finder"))),
		Limits: key.NewBinding(key.WithKeys("t"), key.WithHelp("t", i18n.T("keys.change_the_limits"))),
		Next: key.NewBinding(key.WithKeys("tab", "down", "shift+tab", "up"),
			key.WithHelp("tab", i18n.T("keys.next_field"))),
		Apply:  key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("keys.scan_again"))),
		Cancel: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.cancel"))),
	}
}

// Screen is the module's view: the standard cleanup flow, with a live
// list while scanning, grouping by type or folder, sorting by size or
// age, limits that can be changed, and a check for open files before
// the confirmation.
type Screen struct {
	m        Module
	deps     ui.Deps
	theme    ui.Theme
	keys     screenKeys
	settings Settings
	flow     *ui.Flow

	byFolder bool
	byAge    bool

	live *live

	// meta describes the files of the last scan, by path; written by
	// the scan goroutine before it returns.
	mu    sync.Mutex
	meta  map[string]*File
	extra scanExtra

	// limit caps the files listed; listed and omitted are set by the
	// last grouping.
	limit           int
	listed, omitted int
	omittedSize     int64

	form    *limitsForm
	message string
}

// scanExtra is what a scan found besides the files.
type scanExtra struct {
	placeholders int
}

// Screen builds the module's view.
func (m Module) Screen(deps ui.Deps) ui.Screen {
	return newScreen(m, deps, FromConfig(deps.Config))
}

func newScreen(m Module, deps ui.Deps, settings Settings) *Screen {
	s := &Screen{
		m: m, deps: deps, theme: ui.NewTheme(deps.Dark), keys: defaultScreenKeys(), settings: settings,
		live: &live{}, limit: maxListed,
	}
	s.flow = s.newFlow()

	return s
}

// Init starts the first scan.
func (s *Screen) Init() tea.Cmd { return s.flow.Init() }

// Title is the screen title.
func (s *Screen) Title() string { return s.flow.Title() }

// Capturing reports whether text is being typed.
func (s *Screen) Capturing() bool { return s.form != nil || s.flow.Capturing() }

// Busy reports whether files are being moved.
func (s *Screen) Busy() bool { return s.flow.Busy() }

// Status describes the state for the title bar.
func (s *Screen) Status() string {
	switch {
	case s.form != nil:
		return i18n.T("large.status_limits")
	case s.message != "":
		return s.message
	case s.flow.Reviewing() && s.omitted > 0:
		return i18n.T("large.status_listed", "listed", s.listed, "total", s.listed+s.omitted,
			"arrangement", s.arrangement())
	case s.flow.Reviewing():
		return s.arrangement()
	default:
		return s.flow.Status()
	}
}

// Keys lists the bindings of the current state.
func (s *Screen) Keys() [][]key.Binding {
	if s.form != nil {
		return [][]key.Binding{{s.keys.Next, s.keys.Apply, s.keys.Cancel}}
	}

	groups := s.flow.Keys()
	if !s.flow.Reviewing() || len(groups) == 0 {
		return groups
	}

	// The footer has room for what is used most; the help overlay
	// lists everything.
	var footer, moved []key.Binding

	sortKey, viewKey := s.keys.Sort, s.keys.Group
	sortKey.SetHelp("s", i18n.T("keys.sort"))
	viewKey.SetHelp("v", i18n.T("keys.view"))

	for _, b := range groups[0] {
		if slices.Contains(b.Keys(), "enter") {
			moved = append(moved, b)

			continue
		}

		footer = append(footer, b)
	}

	footer = append(footer, sortKey, viewKey)
	out := slices.Clone(groups)
	out[0] = footer

	return append(out, append(moved, s.keys.Reveal, s.keys.Limits))
}

type revealedMsg struct{ err error }

// Update handles a message.
func (s *Screen) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	if f, ok := msg.(ui.FrameMsg); ok {
		return s, s.frame(f)
	}

	if bg, ok := msg.(tea.BackgroundColorMsg); ok {
		s.theme = ui.NewTheme(bg.IsDark())
	}

	if done, ok := msg.(revealedMsg); ok {
		s.message = ""
		if done.err != nil {
			s.message = i18n.T("large.finder_error", "error", i18n.Text(done.err.Error()))
		}

		return s, nil
	}

	if s.form != nil {
		return s.formUpdate(msg)
	}

	if press, ok := msg.(tea.KeyPressMsg); ok && s.flow.Reviewing() {
		s.message = ""

		switch {
		case key.Matches(press, s.keys.Sort):
			s.byAge = !s.byAge
			s.flow.Regroup()

			return s, nil
		case key.Matches(press, s.keys.Group):
			s.byFolder = !s.byFolder
			s.flow.Regroup()

			return s, nil
		case key.Matches(press, s.keys.Reveal):
			return s, s.reveal()
		case key.Matches(press, s.keys.Limits):
			s.form = newLimitsForm(s.settings)

			return s, s.form.focusCmd()
		}
	}

	_, cmd := s.flow.Update(msg)

	return s, cmd
}

// View renders the screen.
func (s *Screen) View(width, height int) string {
	switch {
	case s.form != nil:
		return ui.Box(s.form.view(s.theme, width), width, height)
	case s.flow.Scanning():
		return ui.Box(s.scanningView(width, height), width, height)
	default:
		return s.flow.View(width, height)
	}
}

func (s *Screen) newFlow() *ui.Flow {
	return ui.NewFlow(ui.FlowConfig{
		Title:   s.m.Info().Title,
		Rules:   s.m.Rules(s.deps.Env),
		Scan:    s.scan,
		Group:   s.group,
		RuleFor: func(f core.Finding) core.Rule { return s.m.RuleFor(s.deps.Env, f) },
		InUse:   s.inUse,
		Details: s.details,
	}, s.deps)
}

// scan runs on the flow's scan goroutine.
func (s *Screen) scan(ctx context.Context, emit func(ui.ScanEvent)) ([]core.Finding, error) {
	s.live.reset()

	res, err := scan(ctx, s.deps.Env, s.deps.Config, s.settings, s.m.probes(s.deps.Env),
		func(ev ui.ScanEvent) {
			s.live.record(ev)
			emit(ev)
		})
	if err != nil {
		return nil, err
	}

	meta := make(map[string]*File, len(res.files))
	for i := range res.files {
		meta[res.files[i].Finding.Path] = &res.files[i]
	}

	s.mu.Lock()
	s.meta, s.extra = meta, scanExtra{placeholders: res.placeholders}
	s.mu.Unlock()

	return res.findings(), nil
}

// file returns what the scan knows about a finding.
func (s *Screen) file(f *core.Finding) *File {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.meta[f.Path]
}

// inUse asks which of the checked files are open right now.
func (s *Screen) inUse(ctx context.Context, findings []core.Finding) (map[string]string, error) {
	open, err := s.m.openFiles(s.deps.Env)(ctx)
	if err != nil {
		return nil, err
	}

	holders := make(map[string]string)

	for _, f := range findings {
		var st unix.Stat_t
		if unix.Lstat(f.Path, &st) != nil {
			continue // gone: the engine skips it
		}

		if holder := open[fileKey{dev: devOf(&st), ino: st.Ino}]; holder != "" {
			holders[f.Path] = holder
		}
	}

	return holders, nil
}

// arrangement says how the list is grouped and sorted.
func (s *Screen) arrangement() string {
	switch {
	case s.byFolder && s.byAge:
		return i18n.T("large.by_folder_oldest")
	case s.byFolder:
		return i18n.T("large.by_folder_largest")
	case s.byAge:
		return i18n.T("large.by_type_oldest")
	default:
		return i18n.T("large.by_type_largest")
	}
}

// reveal shows the file under the cursor in Finder, or the folder of
// a group.
func (s *Screen) reveal() tea.Cmd {
	n := s.flow.Current()
	if n == nil {
		return nil
	}

	var path string

	switch data := n.Data.(type) {
	case *core.Finding:
		path = data.Path
	case string:
		path = data
	default:
		return nil
	}

	reveal := s.m.reveal

	return func() tea.Msg { return revealedMsg{err: reveal(context.Background(), path)} }
}

func (s *Screen) formUpdate(msg tea.Msg) (ui.Screen, tea.Cmd) {
	press, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return s, s.form.update(msg)
	}

	switch {
	case key.Matches(press, s.keys.Cancel):
		s.form = nil

		return s, nil
	case key.Matches(press, s.keys.Apply):
		settings, err := s.form.settings()
		if err != nil {
			s.form.err = strings.TrimPrefix(err.Error(), ErrBadSetting.Error()+": ")

			return s, s.form.focusCmd()
		}

		s.form = nil
		s.settings = settings
		s.flow = s.newFlow()

		return s, s.flow.Init()
	case key.Matches(press, s.keys.Next):
		return s, s.form.next(press.String() == "shift+tab" || press.String() == "up")
	}

	return s, s.form.update(msg)
}

func (s *Screen) scanningView(width, height int) []string {
	p := s.live.snapshot()
	th := s.theme
	text := width - len(margin+margin)

	lines := []string{
		"",
		margin + th.Heading(i18n.T("large.scanning")) + th.Muted.Render("   "+i18n.T("flow.nothing_changed")),
		margin + th.Muted.Render(ui.Fit(i18n.T("large.files_matching", "describe", s.settings.Describe()), text)),
		"",
		margin + th.Lane(min(text, laneWidth), ratio(p.done, p.total), laneClock()),
		"",
		margin + i18n.N("large.folders_read", p.total, "done", p.done, "found", i18n.N("large.files", p.found),
			"size", i18n.Bytes(p.bytes)),
		margin + th.Muted.Render(ui.FitMiddle(p.current, text)),
		"",
	}

	if len(p.top) == 0 {
		return lines
	}

	lines = append(lines, margin+th.Heading(i18n.T("large.largest_so_far")))

	const sizeColumn = 8

	for _, f := range p.top {
		if len(lines) >= height {
			break
		}

		size := core.FormatBytes(f.Size)
		size = strings.Repeat(" ", max(sizeColumn-len(size), 0)) + size
		lines = append(lines, margin+size+gap+ui.FitMiddle(s.deps.Env.Tilde(f.Path), text-sizeColumn-len(gap)))
	}

	return lines
}

// live is what the scan has found so far, for the scanning view.
type live struct {
	mu          sync.Mutex
	done, total int
	current     string
	found       int
	bytes       int64
	top         []core.Finding
}

func (l *live) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.done, l.total, l.current, l.found, l.bytes, l.top = 0, 0, "", 0, 0, nil
}

func (l *live) record(ev ui.ScanEvent) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.done, l.total = max(l.done, ev.Done), max(l.total, ev.Total)
	if ev.Current != "" {
		l.current = ev.Current
	}

	if ev.Finding == nil {
		return
	}

	l.found++
	l.bytes += ev.Finding.Size

	if len(l.top) == topShown && ev.Finding.Size <= l.top[len(l.top)-1].Size {
		return
	}

	i, _ := slices.BinarySearchFunc(l.top, ev.Finding.Size, func(f core.Finding, size int64) int {
		switch {
		case f.Size > size:
			return -1
		case f.Size < size:
			return 1
		default:
			return 0
		}
	})
	l.top = slices.Insert(l.top, i, *ev.Finding)

	if len(l.top) > topShown {
		l.top = l.top[:topShown]
	}
}

func (l *live) snapshot() live {
	l.mu.Lock()
	defer l.mu.Unlock()

	return live{
		done: l.done, total: l.total, current: l.current, found: l.found, bytes: l.bytes,
		top: slices.Clone(l.top),
	}
}

// laneWidth is the widest the lane of the scan gets.
const laneWidth = 72

// laneClock is the time in seconds for the dust of the lane, which
// needs nothing but a moment that moves.
func laneClock() float64 {
	return float64(time.Now().UnixMilli()) / float64(time.Second/time.Millisecond)
}

// ratio is done of total as a fraction, 0 while the total is unknown.
func ratio(done, total int) float64 {
	if total <= 0 {
		return 0
	}

	return float64(done) / float64(total)
}

const (
	margin = "  "
	gap    = "  "
)
