// Package diskusage is the disk usage analyzer: it measures a folder
// or a volume, shows what takes the space folder by folder, and moves
// an entry the user points at to the Trash through the engine.
//
// It never removes a file permanently and never acts on its own: its
// Scan returns no findings, so 'broom clean' has nothing to take from
// it. Entries go one at a time, from the interface, after the same
// confirmation every module uses. The one thing it removes for good is
// a local Time Machine snapshot the user chose on the page of a volume
// or named on the command line (snapremove.go).
package diskusage

import (
	"context"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// ModuleID identifies the module and its findings.
const ModuleID = "diskusage"

// RuleTrash is the one rule of the module: an entry the user chose,
// moved to the Trash.
const RuleTrash = "diskusage-trash"

// title names the module on screen.
const title = "Disk usage"

// Module is the disk usage analyzer.
type Module struct{}

// New returns the disk usage analyzer.
func New() module.Module { return Module{} }

// Info identifies the module.
func (Module) Info() module.Info {
	const order = 60

	return module.Info{
		ID:          ModuleID,
		Title:       title,
		Description: "What takes the space, folder by folder; move what you choose to the Trash",
		Order:       order,
		// Nothing is chosen for the user, on the command line either:
		// 'broom clean' takes only the entries named with --path.
		Explicit: true,
	}
}

// Rules returns the rules of the module: moving an entry to the Trash,
// whose roots are the home folder and every other mounted volume (on
// the system volume outside the home folder the analyzer only
// measures), and removing a local Time Machine snapshot, which
// declares no roots: the engine is never handed a snapshot.
func (Module) Rules(e env.Env) []core.Rule {
	return []core.Rule{trashRule(e), snapshotRule()}
}

func trashRule(e env.Env) core.Rule {
	mounts := volumes(e)

	roots := make([]core.Root, 0, 1+len(mounts))
	roots = append(roots, core.Root{Path: e.Home})

	for _, path := range mounts {
		roots = append(roots, core.Root{Path: path})
	}

	return core.Rule{
		ID:          RuleTrash,
		Title:       "Move to Trash",
		Description: "A file or folder you chose in the disk usage view.",
		Category:    title,
		Risk:        core.RiskCaution,
		Caution: "It goes to the Trash, not away: 'broom undo' puts it back, " +
			"and the space is free once the Trash is emptied.",
		Disposal: core.DisposalTrash,
		Roots:    roots,
	}
}

// Scan returns no findings: the analyzer offers nothing to clean on
// its own. What it measures is a report ('broom scan --module
// diskusage') and a view; what goes, the user picks in the view.
func (Module) Scan(context.Context, module.ScanOptions, func(ui.ScanEvent)) ([]core.Finding, error) {
	return nil, nil
}

// Screen builds the disk usage view.
func (Module) Screen(deps ui.Deps) ui.Screen {
	return newScreen(deps)
}
