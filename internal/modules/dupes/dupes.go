// Package dupes is the duplicate finder: files that are byte for byte
// identical. One copy of each set always stays; the others can be
// moved to the Trash.
//
// What makes that safe is in four places. The search (search.go)
// tells files apart by size, by a sample and by the SHA-256 of their
// whole content, follows no link, reads no placeholder, and never
// looks in the Trash or another place that gets emptied, so the copy
// that stays is a live one. The plan (plan.go) hands the engine a
// rule that declares only the extra copies the user chose, by folder
// and name, so the copy that stays is not a path the engine would
// touch. The rule's guard compares each extra copy with the copy
// that stays, byte for byte, right before the engine moves it. And
// the engine checks once more, after the guard, that the entry is
// still the one it validated.
package dupes

import (
	"context"
	"sync"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// Module is the duplicate finder.
type Module struct {
	// swept lists the folders other parts of broom empty, see Swept;
	// taken those of them things are taken from to the Trash, see Taken.
	swept, taken func(env.Env) []string

	// last is what the last Scan offered, for RuleFor.
	mu   sync.Mutex
	last *offered
}

// offered is the outcome of a scan run through the Module interface:
// the extra copies it reported, each with the copy that stays.
type offered struct {
	env   env.Env
	picks map[string]pick
}

// Option adjusts the module.
type Option func(*Module)

// Swept tells the module which folders the rest of broom empties: the
// roots of the rules of the other modules. The registry passes them.
// The duplicate finder never searches such a folder, so that the copy
// it keeps is never one that another module would remove.
func Swept(folders func(env.Env) []string) Option {
	return func(m *Module) { m.swept = folders }
}

// Taken tells the module which of the swept folders are not emptied:
// another module takes single entries from them to the Trash. They
// are left out like the rest, and a folder the user chose there is
// told so in words of its own.
func Taken(folders func(env.Env) []string) Option {
	return func(m *Module) { m.taken = folders }
}

// New returns the duplicate finder.
func New(opts ...Option) module.Module {
	m := &Module{}

	for _, opt := range opts {
		opt(m)
	}

	return m
}

// Info identifies the module.
func (*Module) Info() module.Info {
	const order = 40

	return module.Info{
		ID:          ModuleID,
		Title:       title,
		Description: "Identical files; one copy of each stays, the others go to the Trash",
		Order:       order,
		// Which copies go is never chosen for the user: the command
		// line takes only the copies named with --path.
		Explicit: true,
	}
}

// Rules returns the one rule of the module, without roots: it covers
// no path, and the engine refuses whatever it is handed under it.
// The rule that lets a copy go is made for that copy alone: in the
// interface from what the user chose (see plan), on the command line
// by RuleFor for a copy the user named.
func (*Module) Rules(env.Env) []core.Rule {
	return []core.Rule{baseRule()}
}

// RuleFor returns the rule for one finding: for an extra copy the
// last scan of this environment reported, still the file that scan
// saw, the rule that declares that copy alone, with the guard that
// compares it with the copy that stays right before it moves. For
// anything else (the copy that stays, a path the scan did not report,
// a finding made up or out of date) it returns the rule without
// roots, and the engine refuses it.
//
// The copy that stays is the oldest of its set and is not a finding,
// so it cannot be named; and with it out of reach, no naming of paths
// takes every copy of a set.
func (m *Module) RuleFor(e env.Env, f core.Finding) core.Rule {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.last == nil || m.last.env.Root != e.Root || m.last.env.Home != e.Home {
		return baseRule()
	}

	p, ok := m.last.picks[f.Path]
	if !ok || f.RuleID != RuleID || f.Stamp != p.extra.Stamp {
		return baseRule()
	}

	return plan(e, []pick{p}).rule
}

// Scan searches the folders the configuration names, or the home
// directory. Its findings are the extra copies there are if the
// oldest copy of each set stays: the copy that stays is not a
// finding. The scan is remembered for RuleFor.
func (m *Module) Scan(
	ctx context.Context, opts module.ScanOptions, emit func(ui.ScanEvent),
) ([]core.Finding, error) {
	if !opts.Config.Enabled(RuleID) {
		return nil, nil
	}

	res, err := search(ctx, opts.Env, opts.Config, m.options(opts.Env, opts.Config), func(p Progress) {
		emit(scanEvent(p))
	})
	if err != nil {
		return nil, err
	}

	picks := suggested(res.Groups)
	out := plan(opts.Env, picks)

	// What the plan kept of the picks is what is reported, and what
	// may be named afterwards.
	reported := make(map[string]bool, len(out.items))
	for _, it := range out.items {
		reported[it.Finding.Path] = true
	}

	last := &offered{env: opts.Env, picks: make(map[string]pick, len(out.items))}

	for _, p := range picks {
		if reported[p.extra.Path] {
			last.picks[p.extra.Path] = p
		}
	}

	m.mu.Lock()
	m.last = last
	m.mu.Unlock()

	findings := make([]core.Finding, 0, len(out.items)+len(res.Denied))

	for _, it := range out.items {
		findings = append(findings, it.Finding)

		emit(ui.ScanEvent{Finding: &it.Finding})
	}

	for _, dir := range res.Denied {
		findings = append(findings, deniedFinding(dir))
	}

	// A folder the configuration names and the search did not enter is
	// said, with the reason: a mistyped path must not read as "nothing
	// to clean".
	for _, u := range res.Unsearched {
		opts.Warning("the folder " + opts.Env.Tilde(u.Path) + " was not searched: " + u.Why)
	}

	return findings, nil
}

// deniedFinding stands for a folder the search was not let into.
func deniedFinding(dir string) core.Finding {
	return core.Finding{
		Module:   ModuleID,
		RuleID:   RuleID,
		Path:     dir,
		Risk:     core.RiskCaution,
		Disposal: core.DisposalTrash,
		Access:   core.AccessNone,
		Note:     core.FullDiskAccessHint,
	}
}

// scanEvent puts the progress of a search into the terms of the
// shared scan event.
func scanEvent(p Progress) ui.ScanEvent {
	switch p.Phase {
	case PhaseList:
		return ui.ScanEvent{Current: i18n.T("dupes.current_list", "path", p.Current)}
	case PhaseSample:
		return ui.ScanEvent{
			Done: int(p.Done), Total: int(p.Total), Current: i18n.T("dupes.current_sample", "path", p.Current),
		}
	case PhaseRead:
		return ui.ScanEvent{Done: int(p.Done), Total: int(p.Total), Current: i18n.T("dupes.current_read", "path", p.Current)}
	default:
		return ui.ScanEvent{}
	}
}

// Screen builds the view of the module.
func (m *Module) Screen(deps ui.Deps) ui.Screen {
	return newScreen(deps, m.options(deps.Env, deps.Config))
}

// options are what a search of this module runs with.
func (m *Module) options(e env.Env, cfg config.Config) Options {
	opts := DefaultOptions(e, cfg)

	if m.swept != nil {
		opts.Swept = m.swept(e)
	}

	if m.taken != nil {
		opts.Taken = m.taken(e)
	}

	return opts
}
