// Package large is the large and old files module: it finds the
// biggest files in the home directory and the ones nobody has opened
// for a long time, and moves the ones the user picks to the Trash.
//
// Its rules declare no folders. The scan narrows them to each finding
// (see RuleFor): the engine accepts exactly the file that was found,
// in the folder it was found in, and refuses everything else.
package large

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// ModuleID is the identifier of the module.
const ModuleID = "large"

// Rule IDs.
const (
	RuleLarge = "large-files"
	RuleOld   = "large-old"
)

const category = "Large and old files"

// What the user is told before files of each rule go.
const (
	cautionLarge = "Your own files. They go to the Trash, and 'broom undo' can move them back from there " +
		"while they are still in it."
	cautionOld = "Old is not unneeded: look at each one. They go to the Trash, and 'broom undo' can move " +
		"them back from there while they are still in it."
)

// warnOpenFilesUnknown is the warning of a scan that could not read
// which files are open (lsof failed, was stopped at its time limit, or
// its output was cut short): every file is marked as possibly open, and
// a file named with --path is refused unless --include-running is
// given. Without a final period: warnings add one.
const warnOpenFilesUnknown = "broom could not read which files are open, so every file is marked as " +
	"possibly open and is taken only with --include-running"

// Module is the large and old files module.
type Module struct {
	// openFiles lists open files, to mark findings in use.
	openFiles func(e env.Env) OpenFiles
	// spotlight asks Spotlight about files.
	spotlight Spotlight
	// reveal shows a file in Finder.
	reveal func(ctx context.Context, path string) error
}

// New returns the module.
func New() module.Module {
	return Module{
		openFiles: func(e env.Env) OpenFiles { return systemOpenFiles(e.UID) },
		spotlight: spotlightRecords,
		reveal:    revealInFinder,
	}
}

// Info identifies the module.
func (Module) Info() module.Info {
	const order = 30

	return module.Info{
		ID:          ModuleID,
		Title:       "Large and old files",
		Description: "Biggest files in your home folder, and ones not opened or changed for long",
		Order:       order,
		Explicit:    true,
	}
}

// Rules lists the rules. They declare no folders: each finding gets
// its own narrow rule from RuleFor, and the engine refuses anything
// handed to it under these as they are.
func (Module) Rules(env.Env) []core.Rule {
	return []core.Rule{
		{
			ID:          RuleLarge,
			Title:       "Large files",
			Description: "Files in your home folder of at least the minimum size (100 MB unless set otherwise)",
			Category:    category,
			Risk:        core.RiskCaution,
			Caution:     cautionLarge,
			Disposal:    core.DisposalTrash,
		},
		{
			ID:    RuleOld,
			Title: "Old files",
			Description: "Files in your home folder not opened (as macOS recorded) or changed for a long time " +
				"(one year unless set otherwise), of at least 10 MB",
			Category: category,
			Risk:     core.RiskCaution,
			Caution:  cautionOld,
			Disposal: core.DisposalTrash,
		},
	}
}

// Settings lists what the scan can be told from the command line.
func (Module) Settings() []module.Setting {
	d := Defaults()

	return []module.Setting{
		{
			Name: settingMinSize, Label: labelMinSize, Usage: "files at least this size are large",
			Default: core.FormatBytes(d.MinSize), Check: checkSize,
		},
		{
			Name: settingOlderThan, Label: labelOlderThan,
			Usage:   "files not opened or changed this long are old: 1y, 18m (months), 6w, 90d",
			Default: "1y", Check: checkAge,
		},
		{
			Name: settingOldMinSize, Label: labelOldMinSize, Usage: "old files smaller than this are left out",
			Default: core.FormatBytes(d.OldMinSize), Check: checkSize,
		},
	}
}

// Scan looks for large and old files.
func (m Module) Scan(ctx context.Context, opts module.ScanOptions, emit func(ui.ScanEvent)) ([]core.Finding, error) {
	settings, err := FromConfig(opts.Config).Apply(opts.Values)
	if err != nil {
		return nil, err
	}

	res, err := scan(ctx, opts.Env, opts.Config, settings, m.probes(opts.Env), emit)
	if err != nil {
		return nil, err
	}

	if res.openUnknown {
		opts.Warning(warnOpenFilesUnknown)
	}

	return res.findings(), nil
}

// RuleFor returns the rule the engine judges a finding by: the rule
// of the finding, narrowed to the one file in the one folder where it
// was found. A finding the scan would not report (outside the home
// folder, in a folder the scan does not enter, of another module) gets
// the rule without folders, which the engine refuses.
func (m Module) RuleFor(e env.Env, f core.Finding) core.Rule {
	var rule core.Rule

	for _, r := range m.Rules(e) {
		if r.ID == f.RuleID {
			rule = r
		}
	}

	// Only a regular file: a folder in its place would go whole.
	if rule.ID == "" || f.Module != ModuleID || filepath.Clean(f.Path) != f.Path || f.Stamp.Type != 0 ||
		f.Stamp.IsZero() {
		return rule
	}

	rel, err := filepath.Rel(e.Home, f.Path)
	if err != nil || !inScopeOnDisk(e.Home, filepath.ToSlash(rel)) {
		return rule
	}

	rule.Roots = []core.Root{{Path: filepath.Dir(f.Path), Entries: []string{escapePattern(filepath.Base(f.Path))}}}

	return rule
}

// probes are what the scan asks the system in an environment.
func (m Module) probes(e env.Env) Probes {
	return Probes{OpenFiles: m.openFiles(e), Spotlight: m.spotlight}
}

// escapePattern makes a file name a pattern that matches only itself.
func escapePattern(name string) string {
	var b strings.Builder

	for _, r := range name {
		if strings.ContainsRune(`*?[]\`, r) {
			b.WriteByte('\\')
		}

		b.WriteRune(r)
	}

	return b.String()
}
