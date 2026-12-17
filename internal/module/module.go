// Package module defines what a broom module is: one area of cleanup
// (junk, applications, large files...) with its rules, its scan and
// its screen. Modules register themselves in package registry.
package module

import (
	"context"
	"io"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/safedelete"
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
	// Warn, when set, takes what a scan has to say that is neither a
	// finding nor a reason to fail: a folder the configuration names
	// that was not searched, and why. The command line prints each as
	// a warning, so that "nothing found" is never the answer to a
	// folder that was not looked at. Nobody listens when it is nil;
	// call it through Warning.
	Warn func(text string)
}

// Warning hands a remark about the scan as a whole to whoever listens.
func (o ScanOptions) Warning(text string) {
	if o.Warn != nil {
		o.Warn(text)
	}
}

// RuleScanner is implemented by a module that writes its rules while
// it scans, instead of knowing them beforehand: the uninstaller
// declares, per application, exactly the entries its scan matched.
// The command line then takes the rules from the scan, so that a rule
// and its findings come from the same look at the disk. Rules still
// lists what the module can tell without scanning.
type RuleScanner interface {
	ScanRules(ctx context.Context, opts ScanOptions, emit func(ui.ScanEvent)) ([]core.Finding, []core.Rule, error)
	// RulePrefix starts the IDs of the rules that come and go with
	// what is on disk. A rule switch in the configuration that names
	// such a rule which does not exist right now is a warning, not the
	// error an unknown rule otherwise is.
	RulePrefix() string
}

// ByPath is implemented by a module that chooses by rule and still
// has rules it never chooses from: their findings are taken only as
// paths named with --path, all of them or none, exactly as with an
// Explicit module, and never by naming the rule. The uninstaller's
// leftovers of removed applications are such a rule: each is a
// judgment about one entry.
type ByPath interface {
	// PathRules lists the IDs of those rules.
	PathRules() []string
}

// Preparer is implemented by a module that has a say of its own about
// what goes, after the engine accepted it: the uninstaller leaves what
// an application keeps when the application itself is not on the
// list, and gives the rule of the rest a core.Rule.Guard, which the
// engine asks right before it touches each entry. Prepare returns one
// check per item, in order: with an error for what must stay, and
// with the item, possibly under a guarded rule, for what goes. "broom clean" asks
// it between the engine's dry run and the listing.
type Preparer interface {
	Prepare(opts ScanOptions, items []safedelete.Item) []safedelete.Check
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
	// Label names the setting in a few words, for the settings screen:
	// "Large files: at least". In English, as data (i18n.Text).
	Label string
	// Usage is one line for --help.
	Usage string
	// Default is shown in --help; the module applies it when the
	// setting is not given.
	Default string
	// Check says whether a value can be used, so that the settings
	// screen and 'broom config set' refuse one the scan would.
	Check func(value string) error
}

// Tunable is implemented by a module whose scan takes settings. The
// same settings may be saved in the configuration (config.Config.Modules,
// under the module's ID and the setting's name): a flag given on the
// command line wins over a saved value, and a saved value over the
// default.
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
// Scan returns no findings. out is the output as it is: JSON goes to
// it exactly, and the text of a report through core.TextWriter(out),
// with names from the disk through core.Visible.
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

// CommandContext is what the command line hands to a module's own
// command.
type CommandContext struct {
	// Deps loads the environment, the configuration and the engine of
	// the run, the way the scan and clean commands get them.
	Deps func() (ui.Deps, error)
	// Out is where the command prints, In where it reads an answer.
	// Out is the output as it is, so that JSON written to it stays
	// exact: what the command prints for a person goes through
	// core.TextWriter(Out), and a name from the disk through
	// core.Visible, so that a file name cannot redraw the terminal.
	Out io.Writer
	In  io.Reader
	// Interactive reports whether there is a terminal to ask in.
	Interactive func() bool
}

// Commander is a module that brings a command of its own besides
// scan and clean, for what those two cannot express: 'broom startup
// disable <label>'. The command line mounts it next to the others. A
// module without one simply does not implement this.
//
// It is not the Command() string that the undo module answers with:
// that one names the command to use instead of scan and clean, for a
// module those two refuse. A module with a CommandLine is still
// scanned and cleaned like any other.
type Commander interface {
	CommandLine(c CommandContext) *cli.Command
}

// SnapshotRemover is implemented by a module that removes local
// snapshots named on the command line by their date: 'broom clean
// --module diskusage --snapshot <date>'. A snapshot is not a file, and
// the engine is never handed one: the module plans, asks, runs and
// logs the commands itself, as a change of system state is (see
// docs/ARCHITECTURE.md). The command line hands it the session it
// loaded and the flags, and prints nothing of its own.
type SnapshotRemover interface {
	RemoveSnapshots(ctx context.Context, req SnapshotRequest) error
}

// SnapshotRequest is what 'broom clean --snapshot' asks for.
type SnapshotRequest struct {
	ScanOptions

	// Dates name the snapshots, as tmutil writes them: 2026-12-17-174129.
	Dates []string
	// DryRun lists and changes nothing; Yes removes without asking.
	DryRun, Yes bool
	// Out is the output as it is (what a person reads goes through
	// core.TextWriter(Out)), In where an answer is read, and
	// Interactive whether there is a terminal to ask in.
	Out         io.Writer
	In          io.Reader
	Interactive func() bool
}
