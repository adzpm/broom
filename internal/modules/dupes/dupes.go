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

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// Module is the duplicate finder.
type Module struct {
	// swept lists the folders other parts of broom empty, see Swept.
	swept func(env.Env) []string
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
	}
}

// Rules returns the one rule of the module, without roots: it covers
// no path, and the engine refuses whatever it is handed under it.
// Which copy of a set stays is the user's choice, and the rule that
// lets copies go is built from that choice in the interface, with
// exactly the chosen copies as its entries (see plan). So nothing
// moves on a choice the user did not make: the command line lists the
// extra copies and cleans none.
func (*Module) Rules(env.Env) []core.Rule {
	return []core.Rule{baseRule()}
}

// Scan searches the folders the configuration names, or the home
// directory. Its findings are the extra copies if the oldest copy of
// each set stayed. They are for listing: see Rules.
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

	out := plan(opts.Env, suggested(res.Groups))

	findings := make([]core.Finding, 0, len(out.items)+len(res.Denied))

	for _, it := range out.items {
		findings = append(findings, it.Finding)

		emit(ui.ScanEvent{Finding: &it.Finding})
	}

	for _, dir := range res.Denied {
		findings = append(findings, deniedFinding(dir))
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
		return ui.ScanEvent{Current: "Listing files: " + p.Current}
	case PhaseSample:
		return ui.ScanEvent{Done: int(p.Done), Total: int(p.Total), Current: "Comparing samples: " + p.Current}
	case PhaseRead:
		return ui.ScanEvent{Done: int(p.Done), Total: int(p.Total), Current: "Reading whole files: " + p.Current}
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

	return opts
}
