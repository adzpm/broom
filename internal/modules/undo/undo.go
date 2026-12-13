// Package undo is the screen that puts back what broom moved to the
// Trash. It is a module only to be listed on the main screen: it has
// no rules and finds nothing to clean, and the scan, clean and rules
// commands refuse it in favor of 'broom undo'. What it shows comes from the
// removal log (package history), and what it does is done by the
// engine (safedelete.Engine.Restore).
package undo

import (
	"context"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// ID is the module identifier.
const ID = "undo"

// order puts the module last on the main screen, after the modules
// that clean.
const order = 90

// Module lists the undo screen among the modules.
type Module struct{}

// New returns the module.
func New() module.Module { return Module{} }

// Info identifies the module.
func (Module) Info() module.Info {
	return module.Info{
		ID:          ID,
		Title:       "Undo",
		Description: "Put back what broom moved to the Trash",
		Order:       order,
	}
}

// Rules is empty: the module removes nothing.
func (Module) Rules(env.Env) []core.Rule { return nil }

// Command names the command that does on the command line what the
// screen does: 'broom undo'. The scan, clean and rules commands refuse
// this module and point there.
func (Module) Command() string { return ID }

// Scan finds nothing: there is nothing here to clean.
func (Module) Scan(context.Context, module.ScanOptions, func(ui.ScanEvent)) ([]core.Finding, error) {
	return nil, nil
}

// Screen builds the undo screen.
func (Module) Screen(deps ui.Deps) ui.Screen {
	return NewScreen(deps)
}
