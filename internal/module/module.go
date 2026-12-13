// Package module defines what a broom module is: one area of cleanup
// (junk, applications, large files...) with its rules, its scan and
// its screen. Modules register themselves in package registry.
package module

import (
	"context"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/ui"
)

// Info identifies a module.
type Info struct {
	// ID is short, lower-case and stable: "junk". Findings carry it.
	ID string
	// Title is the name on the main screen: "Junk cleanup".
	Title string
	// Description is one line under the title.
	Description string
	// Order sorts modules on the main screen, lowest first.
	Order int
}

// ScanOptions is what a scan works with.
type ScanOptions struct {
	Env    env.Env
	Config config.Config
}

// Module is one area of cleanup.
type Module interface {
	// Info identifies the module.
	Info() Info

	// Rules lists the module's rules for an environment. The engine
	// only removes findings that lie inside the roots of their rule.
	// A module that removes nothing returns nil.
	Rules(e env.Env) []core.Rule

	// Scan looks for findings and changes nothing on disk. It reports
	// progress through emit (never nil), stops early when the context
	// ends, and returns the findings in display order. Trouble reading
	// one path is not an error: it becomes a finding with
	// core.AccessNone or core.AccessPartial.
	Scan(ctx context.Context, opts ScanOptions, emit func(ui.ScanEvent)) ([]core.Finding, error)

	// Screen builds the module's view for the terminal interface.
	Screen(deps ui.Deps) ui.Screen
}
