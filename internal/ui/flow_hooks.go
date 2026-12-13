package ui

import (
	"context"
	"time"

	"github.com/adzpm/broom/internal/core"
)

// What a module's own screen may ask of a flow it wraps.

// Scanning reports whether the flow is scanning.
func (f *Flow) Scanning() bool { return f.state == stateScanning }

// Reviewing reports whether the flow shows findings and takes keys for
// the tree: not while the filter is being typed.
func (f *Flow) Reviewing() bool {
	return f.state == stateReview && len(f.findings) > 0 && !f.filtering
}

// Current returns the node under the cursor of the review tree, or nil.
func (f *Flow) Current() *Node {
	if f.state != stateReview {
		return nil
	}

	return f.tree.Current()
}

// Regroup builds the review tree again with the configured Group, for
// a screen that changed how it groups or sorts. Checked findings stay
// checked, the filter stays, and the cursor stays on the same finding
// when it is still there.
func (f *Flow) Regroup() {
	checked := make(map[*core.Finding]bool)

	for _, n := range f.tree.Checked() {
		if finding, ok := n.Data.(*core.Finding); ok {
			checked[finding] = true
		}
	}

	var current any
	if n := f.tree.Current(); n != nil {
		current = n.Data
	}

	tree := NewTree(f.cfg.Group(f.findings, f.rules), f.theme)

	var cursor *Node

	for _, r := range tree.roots {
		r.leaves(func(l *Node) {
			finding, ok := l.Data.(*core.Finding)
			l.Checked = ok && checked[finding] && !l.Disabled

			if ok && current == l.Data {
				cursor = l
			}
		})
	}

	tree.SetFilter(f.tree.Filter())
	tree.SetSize(f.tree.width, f.tree.height)

	if cursor != nil {
		for p := cursor.parent; p != nil; p = p.parent {
			p.Expanded = true
		}

		tree.rebuild()
		tree.seek(cursor)
	}

	f.tree = tree
}

// ruleFor returns the rule the engine judges a finding by.
func (f *Flow) ruleFor(finding core.Finding) core.Rule {
	if f.cfg.RuleFor != nil {
		return f.cfg.RuleFor(finding)
	}

	return f.rules[finding.RuleID]
}

// InUseTimeout bounds the check for open files before a confirmation.
const InUseTimeout = 2 * time.Second

// openNow asks the module which checked findings are open right now.
// When it cannot tell, the plan says so.
func (f *Flow) openNow(p *plan) map[string]string {
	if f.cfg.InUse == nil {
		return nil
	}

	var findings []core.Finding

	for _, n := range f.tree.Checked() {
		if finding, ok := n.Data.(*core.Finding); ok {
			findings = append(findings, *finding)
		}
	}

	if len(findings) == 0 {
		return nil
	}

	// It runs while the user waits for the confirmation: a check that
	// hangs (lsof on a volume that went away) counts as failed.
	ctx, cancel := context.WithTimeout(context.Background(), InUseTimeout)
	defer cancel()

	open, err := f.cfg.InUse(ctx, findings)
	if err != nil {
		p.notes = append(p.notes, "Could not check which files are open right now: "+err.Error())
	}

	return open
}

// markInUse marks a finding that turned out to be open in a running
// process: from now on it is taken only when pointed at on its own.
func markInUse(n *Node, finding *core.Finding, holder string) {
	finding.RunningApp = holder
	n.Checked = false
	n.Reserved = true
	n.Solo = true
	n.Badge, n.Tone = "in use", ToneWarn
}

// paneLines is the content of the details pane: what the module says
// about the node under the cursor, or the standard description.
func (f *Flow) paneLines(width int) []string {
	if n := f.tree.Current(); n != nil && f.cfg.Details != nil {
		if lines := f.cfg.Details(n, width); lines != nil {
			return lines
		}
	}

	return f.details(width)
}
