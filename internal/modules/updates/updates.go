// Package updates is the list of outdated applications: for every
// application the uninstaller lists, whether a newer version exists,
// where that answer comes from, and how to get it. It installs nothing
// and changes nothing.
//
// What is known from disk (Homebrew's records and its cask data) is
// shown at once; the feeds of Sparkle and the App Store's lookup are
// asked only when the user asks for a check (c in the interface,
// 'broom updates --check'). It is the one part of broom that goes
// online, through web.go and nowhere else.
package updates

import (
	"context"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

const (
	// ModuleID identifies the module, and names its command.
	ModuleID = "updates"
	// order puts the module after those that clean, before undo.
	order = 80
	// title names the module.
	title = "Application updates"
)

// Module is the list of outdated applications.
type Module struct {
	inventory Inventory
	// fetcher gives the way online for an environment. Tests put their
	// own in; everything else gets fetcherFor.
	fetcher func(env.Env) Fetcher
	// opener opens a page of the App Store; tests put their own in.
	opener func(ctx context.Context, page string) error
}

// Option sets up the module.
type Option func(*Module)

// WithFetcher replaces the way online: tests use it.
func WithFetcher(f func(env.Env) Fetcher) Option { return func(m *Module) { m.fetcher = f } }

// New returns the module, given the inventory of applications (the
// uninstaller's, through the registry).
func New(inventory Inventory, options ...Option) module.Module {
	m := Module{inventory: inventory, fetcher: fetcherFor, opener: openStorePage}
	for _, o := range options {
		o(&m)
	}

	return m
}

// Info identifies the module.
func (Module) Info() module.Info {
	return module.Info{
		ID:          ModuleID,
		Title:       title,
		Description: "Which applications have a newer version, and how to get it",
		Order:       order,
	}
}

// Rules is empty: the module removes nothing.
func (Module) Rules(env.Env) []core.Rule { return nil }

// Command names the command that does on the command line what the
// screen does: 'broom updates'. The scan, clean and rules commands
// refuse this module and point there, so that none of them goes online.
func (Module) Command() string { return ModuleID }

// Scan finds nothing: there is nothing here to clean.
func (Module) Scan(context.Context, module.ScanOptions, func(ui.ScanEvent)) ([]core.Finding, error) {
	return nil, nil
}

// Screen builds the list.
func (m Module) Screen(deps ui.Deps) ui.Screen { return newScreen(m, deps) }

// survey reads the list from disk.
func (m Module) survey(e env.Env) *Report {
	var apps []App
	if m.inventory != nil {
		apps = m.inventory(e)
	}

	return survey(e, apps, readSandbox(e))
}

// fetcherOf is the way online for an environment.
func (m Module) fetcherOf(e env.Env) Fetcher {
	if m.fetcher == nil {
		return fetcherFor(e)
	}

	return m.fetcher(e)
}
