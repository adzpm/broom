package uninstall

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// memo remembers what the tools said for as long as one screen is
// open, so that opening a second application does not ask Spotlight
// and codesign everything again. Which agents are loaded is asked
// every time: that changes.
type memo struct {
	facts

	mu    sync.Mutex
	sigs  map[string]answer[signature]
	used  map[string]answer[time.Time]
	known *answer[map[string][]string]
	tools *answer[map[string]bool]
	// receipts are read once a screen: there can be hundreds of
	// packages, and their receipts do not change while it is open.
	receipts *answer[[]receipt]
}

type answer[T any] struct {
	value T
	ok    bool
}

func newMemo(f facts) *memo {
	return &memo{facts: f, sigs: make(map[string]answer[signature]), used: make(map[string]answer[time.Time])}
}

func (m *memo) signature(ctx context.Context, bundle string) (signature, bool) {
	m.mu.Lock()
	a, seen := m.sigs[bundle]
	m.mu.Unlock()

	if seen {
		return a.value, a.ok
	}

	sig, ok := m.facts.signature(ctx, bundle)
	if ctx.Err() != nil {
		return sig, ok // an answer cut short is not remembered
	}

	m.mu.Lock()
	m.sigs[bundle] = answer[signature]{sig, ok}
	m.mu.Unlock()

	return sig, ok
}

func (m *memo) lastUsed(ctx context.Context, bundle string) (time.Time, bool) {
	m.mu.Lock()
	a, seen := m.used[bundle]
	m.mu.Unlock()

	if seen {
		return a.value, a.ok
	}

	t, ok := m.facts.lastUsed(ctx, bundle)
	if ctx.Err() != nil {
		return t, ok
	}

	m.mu.Lock()
	m.used[bundle] = answer[time.Time]{t, ok}
	m.mu.Unlock()

	return t, ok
}

func (m *memo) elsewhere(ctx context.Context) (map[string][]string, bool) {
	m.mu.Lock()
	a := m.known
	m.mu.Unlock()

	if a != nil {
		return a.value, a.ok
	}

	known, ok := m.facts.elsewhere(ctx)
	if ctx.Err() != nil {
		return known, ok
	}

	m.mu.Lock()
	m.known = &answer[map[string][]string]{known, ok}
	m.mu.Unlock()

	return known, ok
}

func (m *memo) commands(ctx context.Context) (map[string]bool, bool) {
	m.mu.Lock()
	a := m.tools
	m.mu.Unlock()

	if a != nil {
		return a.value, a.ok
	}

	names, ok := m.facts.commands(ctx)
	if ctx.Err() != nil {
		return names, ok
	}

	m.mu.Lock()
	m.tools = &answer[map[string]bool]{names, ok}
	m.mu.Unlock()

	return names, ok
}

// receiptsOf reads the receipts of the packages that installed
// applications, once for a memo.
func receiptsOf(ctx context.Context, f facts, e env.Env) ([]receipt, bool) {
	m, ok := f.(*memo)
	if !ok {
		return readReceipts(ctx, f, e)
	}

	m.mu.Lock()
	a := m.receipts
	m.mu.Unlock()

	if a != nil {
		return a.value, a.ok
	}

	receipts, read := readReceipts(ctx, m.facts, e)
	if ctx.Err() != nil {
		return receipts, read
	}

	m.mu.Lock()
	m.receipts = &answer[[]receipt]{receipts, read}
	m.mu.Unlock()

	return receipts, read
}

// lastScan holds the plan of the latest scan of a flow. The scan
// writes it from its own goroutine; the flow reads it when the scan
// is done.
type lastScan struct {
	mu   sync.Mutex
	plan plan
}

func (l *lastScan) set(p plan) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.plan = p
}

func (l *lastScan) get() plan {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.plan
}

// appFlow is the flow of one application: its bundle and what it left
// behind as a checkbox tree, the confirmation, the move to the Trash
// and the summary. Every scan looks at the application afresh.
func (s *screen) appFlow(path, name string) *ui.Flow {
	last := &lastScan{}

	return ui.NewFlow(ui.FlowConfig{
		Title: name,
		Scan: func(ctx context.Context, emit func(ui.ScanEvent)) ([]core.Finding, error) {
			sv, err := newSurvey(ctx, s.deps.Env, s.deps.Config, s.facts, withPackages)
			if err != nil {
				return nil, err
			}

			var p plan

			// An application that is gone, or that may not be touched,
			// has nothing to show.
			if i := slices.IndexFunc(sv.apps, func(a *app) bool { return a.path == path }); i >= 0 {
				p = sv.appPlan(sv.apps[i])
			}

			last.set(p)

			return measure(ctx, p.items, emit)
		},
		ScanRules: func() []core.Rule { return last.get().rules },
		Group: func(findings []core.Finding, rules map[string]core.Rule) []*ui.Node {
			return groupApp(findings, rules, last.get())
		},
		Prepare: func(items []safedelete.Item) []safedelete.Check {
			return last.get().prepare(s.deps.Env, s.facts, items)
		},
		Summary:     s.summary,
		GrowDetails: true,
	}, s.deps)
}

// orphanFlow is the flow of the leftovers of applications that are
// gone. Nothing in it is selected for the user.
func (s *screen) orphanFlow() *ui.Flow {
	last := &lastScan{}

	return ui.NewFlow(ui.FlowConfig{
		Title: orphansTitle,
		Scan: func(ctx context.Context, emit func(ui.ScanEvent)) ([]core.Finding, error) {
			sv, err := newSurvey(ctx, s.deps.Env, s.deps.Config, s.facts, withSpotlight)
			if err != nil {
				return nil, err
			}

			p := sv.orphanPlan()
			last.set(p)

			return measure(ctx, p.items, emit)
		},
		ScanRules: func() []core.Rule { return last.get().rules },
		Group: func(findings []core.Finding, rules map[string]core.Rule) []*ui.Node {
			return groupOrphans(findings, rules, last.get())
		},
		Summary:     s.summary,
		GrowDetails: true,
	}, s.deps)
}

// states maps the path of every item of a plan to the item.
func (p plan) states() map[string]item {
	out := make(map[string]item, len(p.items))
	for _, it := range p.items {
		out[it.path] = it
	}

	return out
}

// leaf builds the row of a finding. Only what may go can be checked.
func leaf(f *core.Finding, it item) *ui.Node {
	n := &ui.Node{Label: f.Label(), Search: f.Path, Size: f.Size, Data: f}

	switch {
	case !f.Selectable():
		n.Disabled, n.Badge, n.Tone = true, "no access", ui.ToneBad
	case it.state == stateAdmin:
		n.Disabled, n.Badge, n.Tone = true, "needs admin rights", ui.ToneWarn
	case it.state == stateInUse:
		n.Disabled, n.Badge, n.Tone = true, "in use", ui.ToneWarn
	case it.state != stateGoes:
		n.Disabled, n.Badge, n.Tone = true, "stays", ui.ToneMuted
	case f.Access == core.AccessPartial:
		// Everything goes to the Trash, and a move to the Trash refuses
		// a folder it cannot look through in full,
		n.Disabled, n.Badge, n.Tone = true, "partly readable", ui.ToneWarn
	case f.Access == core.AccessHeld:
		// another user's folder,
		n.Disabled, n.Badge, n.Tone = true, "another user's", ui.ToneWarn
	case f.Access == core.AccessLocked:
		// and what is locked.
		n.Disabled, n.Badge, n.Tone = true, "locked", ui.ToneWarn
	}

	return n
}

// bundleBlock is what keeps an application's own bundle where it is,
// for the row of the application, or "".
func bundleBlock(f *core.Finding, it item) string {
	switch {
	case it.state == stateInUse:
		return "running: quit it first"
	case it.state == stateAdmin:
		return "needs admin rights"
	case it.state == stateKept:
		return it.stays
	case f.Access == core.AccessPartial:
		return "partly readable"
	case f.Access == core.AccessHeld:
		return "another user's"
	case f.Access == core.AccessLocked:
		return "locked"
	default:
		return ""
	}
}

// groupApp arranges the findings of one application: the application
// with its bundle and leftovers, checked, and below it what needs
// administrator rights, which cannot be checked.
func groupApp(findings []core.Finding, rules map[string]core.Rule, p plan) []*ui.Node {
	var (
		own, admin []*ui.Node
		ownRule    core.Rule
		blocked    string
	)

	states := p.states()

	for i := range findings {
		f := &findings[i]
		it := states[f.Path]
		n := leaf(f, it)

		if it.bundle {
			blocked = cmp.Or(bundleBlock(f, it), blocked)
		}

		if f.RuleID == adminID {
			admin = append(admin, n)

			continue
		}

		ownRule = rules[f.RuleID]
		n.Checked = !n.Disabled
		own = append(own, n)
	}

	var roots []*ui.Node

	if len(own) > 0 {
		root := &ui.Node{Label: i18n.Text(ownRule.Title), Expanded: true, Children: own, Data: &ownRule}
		if blocked != "" {
			root.Badge, root.Tone = blocked, ui.ToneWarn
		}

		roots = append(roots, root)
	}

	if len(admin) > 0 {
		rule := rules[adminID]
		roots = append(roots, &ui.Node{Label: i18n.Text(catAdmin), Expanded: true, Children: admin, Data: &rule})
	}

	return roots
}

// caskGroups are the records of Homebrew whose application broom did
// not find, shown and left to Homebrew: those whose application is
// gone, then those broom cannot judge (no command).
func caskGroups(gone, unsure []*ui.Node, rule *core.Rule) []*ui.Node {
	var groups []*ui.Node

	for _, g := range []struct {
		label    string
		children []*ui.Node
	}{{i18n.T("uninstall.cask_records"), gone}, {i18n.T("uninstall.cask_unsure"), unsure}} {
		if len(g.children) > 0 {
			groups = append(groups, &ui.Node{
				Label: g.label, Expanded: true, Children: g.children, Data: rule, Disabled: true,
			})
		}
	}

	return groups
}

// groupOrphans arranges orphans by the bundle identifier they are
// named after, largest first. Nothing is checked, and "select
// suggested" checks nothing: an orphan is taken by pointing at it or
// at its identifier.
func groupOrphans(findings []core.Finding, rules map[string]core.Rule, p plan) []*ui.Node {
	var (
		roots  []*ui.Node
		denied []*ui.Node
		casks  []*ui.Node
		unsure []*ui.Node
	)

	states := p.states()
	groups := make(map[string]*ui.Node)
	rule := rules[orphansID]

	for i := range findings {
		f := &findings[i]
		it := states[f.Path]
		n := leaf(f, it)
		n.Reserved = true

		switch {
		case it.state == stateDenied:
			denied = append(denied, n)

			continue
		case it.cask && it.unsure:
			unsure = append(unsure, n)

			continue
		case it.cask:
			casks = append(casks, n)

			continue
		}

		// Letter case does not tell two identifiers apart.
		id := strings.ToLower(it.id)

		group, ok := groups[id]
		if !ok {
			group = &ui.Node{Label: it.id, Expanded: true, Data: &rule, Badge: "check first", Tone: ui.ToneWarn}
			groups[id] = group
			roots = append(roots, group)
		}

		group.Children = append(group.Children, n)
	}

	slices.SortStableFunc(roots, func(a, b *ui.Node) int {
		_, _, _, sizeA := a.Totals()
		_, _, _, sizeB := b.Totals()

		return cmp.Or(cmp.Compare(sizeB, sizeA), cmp.Compare(a.Label, b.Label))
	})

	roots = append(roots, caskGroups(casks, unsure, &rule)...)

	if len(denied) > 0 {
		roots = append(roots, &ui.Node{
			Label: i18n.T("uninstall.unreadable_folders"), Expanded: true, Children: denied, Data: &rule,
		})
	}

	return roots
}

// summary is what the uninstaller adds to the summary of a run: how
// to bring back what went, and what went.
func (s *screen) summary(results []safedelete.Result, rows int) []string {
	var paths []string

	for _, r := range results {
		if r.Outcome == safedelete.OutcomeTrashed {
			paths = append(paths, s.deps.Env.Tilde(r.Item.Finding.Path))
		}
	}

	// The hint and at least one entry, or nothing.
	const least = 2
	if len(paths) == 0 || rows < least {
		return nil
	}

	lines := []string{s.theme.Title.Render(i18n.T("uninstall.in_trash_now"))}

	for i, path := range paths {
		if len(lines) == rows-1 && len(paths)-i > 1 {
			return append(lines, s.theme.Muted.Render("  "+i18n.N("flow.more_see_log", len(paths)-i)))
		}

		lines = append(lines, "  "+path)
	}

	return lines
}
