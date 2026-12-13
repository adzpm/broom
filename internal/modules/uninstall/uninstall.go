// Package uninstall is the application uninstaller: it moves an
// application and what it left in the user's Library to the Trash,
// after showing exactly what goes and why each entry is on the list.
// It also finds leftovers of applications that are gone already.
//
// The rules of this module are written by its scan: one per
// application, declaring folder by folder exactly the entries that
// were matched, so that the engine refuses anything else. What broom
// must not touch (applications of macOS, running applications,
// anything that needs administrator rights) is listed with the reason
// and declared by no rule.
package uninstall

import (
	"context"
	"slices"
	"sync"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// Module is the application uninstaller.
type Module struct {
	// facts says where the things only macOS can tell come from. Nil
	// picks the tools of the machine, or the fixture file of a sandbox.
	facts func(env.Env) facts

	// last is the plan of the latest scan: Prepare judges the items
	// of that scan by it.
	mu   sync.Mutex
	last plan
}

// New returns the application uninstaller.
func New() module.Module { return &Module{} }

// Info identifies the module.
func (*Module) Info() module.Info {
	const order = 20

	return module.Info{
		ID:          ModuleID,
		Title:       "Uninstall applications",
		Description: "An application and everything it left in your Library, moved to the Trash",
		Order:       order,
	}
}

// Rules lists one rule per installed application, and the two rules
// that stand for none. It is what the disk alone tells: no tool is
// run, so it is cheap enough for every start. A scan writes the rules
// again, with what the tools add (see ScanRules).
func (*Module) Rules(e env.Env) []core.Rule {
	s, err := newSurvey(context.Background(), e, config.Config{}, noFacts{}, onDisk)
	if err != nil {
		return nil
	}

	return s.everything().rules
}

// Scan lists every application with what belongs to it, what needs
// administrator rights, and the leftovers of applications that are
// gone. It changes nothing.
func (m *Module) Scan(
	ctx context.Context, opts module.ScanOptions, emit func(ui.ScanEvent),
) ([]core.Finding, error) {
	findings, _, err := m.ScanRules(ctx, opts, emit)

	return findings, err
}

// ScanRules is Scan together with the rules it wrote: the same look
// at the disk decides what is found and what each rule declares.
func (m *Module) ScanRules(
	ctx context.Context, opts module.ScanOptions, emit func(ui.ScanEvent),
) ([]core.Finding, []core.Rule, error) {
	s, err := newSurvey(ctx, opts.Env, opts.Config, m.factsFor(opts.Env), withSpotlight)
	if err != nil {
		return nil, nil, err
	}

	p := s.everything()

	findings, err := measure(ctx, p.items, emit)
	if err != nil {
		return nil, nil, err
	}

	m.mu.Lock()
	m.last = p
	m.mu.Unlock()

	return findings, p.rules, nil
}

// Prepare is the module's say about the items of the latest scan that
// the engine accepted: what an application keeps does not go without
// the application, the list of a loaded launch agent does not go, and
// the rest goes with a guard that looks again right before the move.
func (m *Module) Prepare(opts module.ScanOptions, items []safedelete.Item) []safedelete.Check {
	m.mu.Lock()
	p := m.last
	m.mu.Unlock()

	return p.prepare(opts.Env, m.factsFor(opts.Env), items)
}

// PathRules names the rule that is never taken by rule: a leftover of
// an application that is gone is a judgment about one entry, and goes
// only when its path is named.
func (*Module) PathRules() []string { return []string{orphansID} }

// RuleFor returns the rule the engine judges a finding of the latest
// scan by. For an orphan that is a rule which declares exactly that
// entry (the rule the scan hands out for orphans declares none, so
// nothing takes them all at once); for everything else it is the rule
// the scan wrote.
func (m *Module) RuleFor(_ env.Env, f core.Finding) core.Rule {
	m.mu.Lock()
	p := m.last
	m.mu.Unlock()

	if f.RuleID == orphansID {
		named := slices.DeleteFunc(slices.Clone(p.items), func(it item) bool {
			return it.path != f.Path || it.ruleID != orphansID
		})

		return orphanRule(named, true)
	}

	for _, r := range p.rules {
		if r.ID == f.RuleID {
			return r
		}
	}

	return core.Rule{ID: f.RuleID} // nothing the scan wrote: nothing is declared
}

// RulePrefix starts the IDs of the rules of applications. They come
// and go with the applications, so a switch in the configuration for
// one that is not installed is a warning, not an error.
func (*Module) RulePrefix() string { return rulePrefix }

// Screen builds the view: the list of applications, and from there
// one application or the orphans in the standard flow.
func (m *Module) Screen(deps ui.Deps) ui.Screen {
	return newScreen(deps, m.factsFor(deps.Env))
}

func (m *Module) factsFor(e env.Env) facts {
	if m.facts != nil {
		return m.facts(e)
	}

	return factsFor(e)
}
