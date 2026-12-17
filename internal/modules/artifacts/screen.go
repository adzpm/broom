package artifacts

import (
	"context"
	"slices"
	"sync"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

type screenKeys struct {
	Sort, Group, Reveal key.Binding
}

func defaultScreenKeys() screenKeys {
	return screenKeys{
		Sort:   key.NewBinding(key.WithKeys("s"), key.WithHelp("s", i18n.T("keys.sort_by_size_or_age"))),
		Group:  key.NewBinding(key.WithKeys("v"), key.WithHelp("v", i18n.T("keys.view_by_project_or_kind"))),
		Reveal: key.NewBinding(key.WithKeys("o"), key.WithHelp("o", i18n.T("keys.show_in_finder"))),
	}
}

// Screen is the module's view: the standard cleanup flow, grouped by
// project or by kind, sorted by size or by how long ago the project
// last changed, with a check for open files before the confirmation.
type Screen struct {
	m     Module
	deps  ui.Deps
	theme ui.Theme
	keys  screenKeys
	flow  *ui.Flow

	byKind bool
	byAge  bool

	// meta describes the artifacts of the last scan, by path, and
	// warnings is what that scan said besides; written by the scan
	// goroutine before it returns.
	mu       sync.Mutex
	meta     map[string]*Artifact
	warnings []string
	// unsearched are the folders of the configuration that were not
	// searched, with the reason.
	unsearched map[string]string

	message string
}

// Screen builds the module's view.
func (m Module) Screen(deps ui.Deps) ui.Screen {
	s := &Screen{m: m, deps: deps, theme: ui.NewTheme(deps.Dark), keys: defaultScreenKeys()}
	s.flow = s.newFlow()

	return s
}

// Init starts the first scan.
func (s *Screen) Init() tea.Cmd { return s.flow.Init() }

// Title is the screen title.
func (s *Screen) Title() string { return s.flow.Title() }

// Capturing reports whether text is being typed.
func (s *Screen) Capturing() bool { return s.flow.Capturing() }

// Busy reports whether folders are being moved.
func (s *Screen) Busy() bool { return s.flow.Busy() }

// Status describes the state for the masthead.
func (s *Screen) Status() string {
	switch {
	case s.message != "":
		return s.message
	case s.flow.Reviewing():
		return s.arrangement()
	default:
		return s.flow.Status()
	}
}

// Keys lists the bindings of the current state.
func (s *Screen) Keys() [][]key.Binding {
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

	return append(out, append(moved, s.keys.Reveal))
}

type revealedMsg struct{ err error }

// Update handles a message.
func (s *Screen) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	if f, ok := msg.(ui.FrameMsg); ok {
		_, cmd := s.flow.Update(f)

		return s, cmd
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

	if press, ok := msg.(tea.KeyPressMsg); ok && s.flow.Reviewing() {
		s.message = ""

		switch {
		case key.Matches(press, s.keys.Sort):
			s.byAge = !s.byAge
			s.flow.Regroup()

			return s, nil
		case key.Matches(press, s.keys.Group):
			s.byKind = !s.byKind
			s.flow.Regroup()

			return s, nil
		case key.Matches(press, s.keys.Reveal):
			return s, s.reveal()
		}
	}

	_, cmd := s.flow.Update(msg)

	return s, cmd
}

// View renders the screen.
func (s *Screen) View(width, height int) string { return s.flow.View(width, height) }

// Activity tells the frame how often this screen needs frames.
func (s *Screen) Activity() ui.Activity { return s.flow.Activity() }

// Working reports whether the flow is at work.
func (s *Screen) Working() bool { return s.flow.Working() }

func (s *Screen) newFlow() *ui.Flow {
	return ui.NewFlow(ui.FlowConfig{
		Title:   s.m.Info().Title,
		Rules:   s.m.Rules(s.deps.Env),
		Scan:    s.scan,
		Group:   s.group,
		RuleFor: func(f core.Finding) core.Rule { return s.m.RuleFor(s.deps.Env, f) },
		InUse:   s.inUse,
		Details: s.details,
		Summary: s.summary,
	}, s.deps)
}

// scan runs on the flow's scan goroutine.
func (s *Screen) scan(ctx context.Context, emit func(ui.ScanEvent)) ([]core.Finding, error) {
	res, err := scan(ctx, s.deps.Env, s.deps.Config, s.m.probes(s.deps.Env), emit)
	if err != nil {
		return nil, err
	}

	meta := make(map[string]*Artifact, len(res.artifacts))
	for i := range res.artifacts {
		meta[res.artifacts[i].Finding.Path] = &res.artifacts[i]
	}

	unsearched := make(map[string]string, len(res.unsearched))
	findings := res.findings()

	// A folder of the configuration that was not searched is listed,
	// with the reason, so that an empty list is never the answer to
	// a folder nobody looked in. It cannot be selected.
	for _, u := range res.unsearched {
		unsearched[u.path] = u.why
		findings = append(findings, core.Finding{
			Module: ModuleID, RuleID: RuleBuild, Path: u.path, Name: s.deps.Env.Tilde(u.path),
			Risk: core.RiskCaution, Disposal: core.DisposalTrash, Access: core.AccessNone,
		})
	}

	s.mu.Lock()
	s.meta, s.warnings, s.unsearched = meta, res.warnings, unsearched
	s.mu.Unlock()

	return findings, nil
}

// artifact returns what the scan knows about a finding.
func (s *Screen) artifact(f *core.Finding) *Artifact {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.meta[f.Path]
}

// inUse asks which of the checked folders a process has open now, or
// works in the project of.
func (s *Screen) inUse(ctx context.Context, findings []core.Finding) (map[string]string, error) {
	opens, err := s.m.openFiles(s.deps.Env)(ctx)
	index := newOpenIndex(opens)
	holders := make(map[string]string)

	// When the list cannot be had, every folder may be in use: each is
	// marked so and left out, and the error is said on the
	// confirmation. "Could not be checked" is never "not in use".
	if err != nil {
		for _, f := range findings {
			holders[f.Path] = unknownHolder
		}

		return holders, err
	}

	for i := range findings {
		f := &findings[i]

		project := f.Path
		if a := s.artifact(f); a != nil {
			project = a.Project
		}

		if holder, _ := index.holder(f.Path, project); holder != "" {
			holders[f.Path] = holder
		}
	}

	return holders, nil
}

// summary adds to the summary of a run where the space is.
func (s *Screen) summary(results []safedelete.Result, rows int) []string {
	if rows < 1 || !slices.ContainsFunc(results, func(r safedelete.Result) bool {
		return r.Outcome == safedelete.OutcomeTrashed
	}) {
		return nil
	}

	return []string{s.theme.Title.Render(i18n.T("artifacts.space_when_emptied"))}
}

// arrangement says how the list is grouped and sorted.
func (s *Screen) arrangement() string {
	switch {
	case s.byKind && s.byAge:
		return i18n.T("artifacts.by_kind_oldest")
	case s.byKind:
		return i18n.T("artifacts.by_kind_largest")
	case s.byAge:
		return i18n.T("artifacts.by_project_oldest")
	default:
		return i18n.T("artifacts.by_project_largest")
	}
}

// reveal shows the folder under the cursor in Finder, or the project
// of a group.
func (s *Screen) reveal() tea.Cmd {
	n := s.flow.Current()
	if n == nil {
		return nil
	}

	var path string

	switch data := n.Data.(type) {
	case *core.Finding:
		path = data.Path
	case projectGroup:
		path = string(data)
	default:
		return nil
	}

	reveal := s.m.reveal

	return func() tea.Msg { return revealedMsg{err: reveal(context.Background(), path)} }
}

const margin = "  "
