// Package module defines what a broom module is: one area of cleanup
// (junk, applications, large files...) with its rules, its scan and
// its screen. Modules register themselves in package registry.
package module

import (
	"context"
	"io"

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
	// Explicit marks a module that never chooses for the user: none of
	// its findings is preselected, and "broom clean" takes only the
	// paths named with --path, never a whole rule.
	Explicit bool
}

// ScanOptions is what a scan works with.
type ScanOptions struct {
	Env    env.Env
	Config config.Config
	// Values are the settings given on the command line, by name (see
	// Tunable). Empty means the module's defaults.
	Values map[string]string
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

// Setting is a value a module's scan can be given from the command
// line, as a flag of scan and clean: "broom scan --module large
// --min-size 1GB". The module parses and checks the value itself.
type Setting struct {
	// Name is the flag name without dashes: "min-size".
	Name string
	// Usage is one line for --help.
	Usage string
	// Default is shown in --help; the module applies it when the
	// setting is not given.
	Default string
}

// Tunable is implemented by a module whose scan takes settings.
type Tunable interface {
	Settings() []Setting
}

// Scoped is implemented by a module whose rules are narrowed to each
// finding at scan time instead of covering fixed folders: the rules
// that Rules returns declare no roots, so the engine refuses anything
// handed to it under them, and RuleFor returns, for one finding, the
// rule with the single root and entry that finding needs. A module
// returns its rule without roots for a finding it would not report,
// so the engine refuses it.
type Scoped interface {
	RuleFor(e env.Env, f core.Finding) core.Rule
}

// Reporter is implemented by a module whose scan is a report to read
// rather than a list of findings to clean: the disk usage analyzer.
// 'broom scan' prints the report instead of findings; such a module's
// Scan returns no findings.
type Reporter interface {
	Report(ctx context.Context, opts ReportOptions, out io.Writer) error
}

// ReportOptions is what a report works with.
type ReportOptions struct {
	ScanOptions

	// Path is the folder or volume to report on; empty means the
	// module's default.
	Path string
	// Depth is how many levels below Path the report lists.
	Depth int
	// JSON asks for machine-readable output.
	JSON bool
}

// Resolver is implemented by an Explicit module that also takes, on
// the command line, entries its scan does not list (the disk usage
// analyzer lists none, and any entry of what it measures may be
// named): 'broom clean' asks it about each path named with --path that
// is not a finding of the scan. Resolve returns the finding the path
// stands for, with the rule it goes under, or why it cannot be taken.
// It changes nothing on disk.
type Resolver interface {
	Resolve(ctx context.Context, opts ScanOptions, path string) (core.Finding, core.Rule, error)
}
