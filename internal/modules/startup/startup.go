// Package startup is the startup items module: everything that
// starts by itself on the Mac (launch agents, launch daemons, login
// items and background items of applications), who made it and
// whether it runs now. The user's own launch agents can be switched
// off and on again, and broken ones removed; everything else is
// shown with where to change it.
package startup

import (
	"context"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

const (
	// ModuleID identifies the module.
	ModuleID = "startup"
	// RuleBroken covers the property lists of the user's launch
	// agents whose program is gone.
	RuleBroken = "startup-broken-agent"
	// RuleEmpty covers the property lists of the user that define
	// nothing.
	RuleEmpty = "startup-empty-agent"

	order = 50
	// title names the module, and the category of its rules.
	title = "Startup items"
)

// Module is the startup items module.
type Module struct {
	// runner gives the way to launchd for an environment. Tests put
	// their own in; everything else gets launchd.For.
	runner func(env.Env) launchd.Runner
}

// New returns the startup items module.
func New() module.Module { return Module{runner: launchd.For} }

// Info identifies the module.
func (Module) Info() module.Info {
	return module.Info{
		ID:          ModuleID,
		Title:       title,
		Description: "What starts by itself: launch agents, daemons and login items",
		Order:       order,
	}
}

// Rules lists what the module hands to the engine: property lists in
// ~/Library/LaunchAgents, to the Trash, never preselected.
func (Module) Rules(e env.Env) []core.Rule {
	return []core.Rule{brokenRule(e), emptyRule(e)}
}

// brokenRule covers the property lists directly inside
// ~/Library/LaunchAgents, and nothing else there.
func brokenRule(e env.Env) core.Rule {
	return core.Rule{
		ID:          RuleBroken,
		Title:       "Broken launch agents",
		Description: "Launch agents of yours whose program no longer exists",
		Category:    title,
		Risk:        core.RiskCaution,
		Caution: "The property list of the agent moves to the Trash; 'broom undo' puts it back. " +
			"Look at what it ran before you let it go.",
		Disposal: core.DisposalTrash,
		Roots: []core.Root{{
			Path:    e.HomePath("Library", "LaunchAgents"),
			Entries: []string{"*.plist"},
		}},
	}
}

// emptyRule covers the same files as brokenRule, for another reason:
// the file defines nothing.
func emptyRule(e env.Env) core.Rule {
	return core.Rule{
		ID:          RuleEmpty,
		Title:       "Empty launch agent files",
		Description: "Property lists of yours that define nothing; launchd ignores them",
		Category:    title,
		Risk:        core.RiskCaution,
		Caution: "Some applications leave an empty file on purpose, so that an old agent is not installed " +
			"again. The file moves to the Trash; 'broom undo' puts it back.",
		Disposal: core.DisposalTrash,
		Roots: []core.Root{{
			Path:    e.HomePath("Library", "LaunchAgents"),
			Entries: []string{"*.plist"},
		}},
	}
}

// Inventory lists everything that starts by itself. It changes
// nothing.
func (m Module) Inventory(
	ctx context.Context, opts module.ScanOptions, emit func(ui.ScanEvent),
) (Inventory, error) {
	return scan(ctx, opts.Env, opts.Config, m.client(opts.Env), emit)
}

// Scan is the part of the inventory the generic scan and clean
// commands can work with: the property lists of broken agents and
// the empty ones, as far as nothing is loaded from them. What is
// loaded has to be unloaded first, which the engine does not do; it
// is left to the interface and to 'broom startup remove'.
func (m Module) Scan(
	ctx context.Context, opts module.ScanOptions, emit func(ui.ScanEvent),
) ([]core.Finding, error) {
	inv, err := m.Inventory(ctx, opts, emit)
	if err != nil {
		return nil, err
	}

	var findings []core.Finding

	for i := range inv.Items {
		item := inv.Items[i]

		if !removable(item) || !item.State.Known || item.State.Loaded || item.Stamp.IsZero() {
			continue
		}

		f := finding(item)
		if !opts.Config.Enabled(f.RuleID) {
			continue
		}

		findings = append(findings, f)

		emit(ui.ScanEvent{Finding: &f})
	}

	return findings, nil
}

// removable reports whether the property list of an item is one the
// module may hand to the engine: a user's own, broken or empty.
func removable(item Item) bool {
	return item.Kind == KindUserAgent && !item.Excluded && item.Problem == "" && !item.Clash() &&
		item.Session == "" && item.Link == "" && !item.HardLinked() && (item.Broken() || item.Empty)
}

// Screen builds the startup items view.
func (m Module) Screen(deps ui.Deps) ui.Screen {
	return newScreen(m, deps)
}

// client builds the way to launchd for an environment.
func (m Module) client(e env.Env) *launchd.Client {
	runner := m.runner
	if runner == nil {
		runner = launchd.For
	}

	return launchd.New(runner(e), e.UID)
}
