// Package artifacts is the project-artifacts module: it finds the
// dependency and build folders inside the user's projects
// (node_modules, target, build, .venv and the like) and moves the ones
// the user picks to the Trash.
//
// A folder is offered only when three things hold. Its name is in the
// table (kinds.go) and the project file that explains it lies next to
// it. Inside a git repository, git tracks no file in it: a committed
// vendor or dist folder is source. And it is a real folder of the home
// volume, outside ~/Library, the Trash, bundles and the homes of tools.
// Nothing is preselected, and everything goes to the Trash: a
// dependency folder is not guaranteed to come back the same from a
// lock file.
//
// The rules declare no folders. Each finding gets a rule narrowed to
// it (RuleFor) with a guard that looks again, right before the move,
// whether the folder still fits the table and git still tracks nothing
// in it.
package artifacts

import (
	"context"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
	"github.com/adzpm/broom/internal/userfiles"
)

// ModuleID is the identifier of the module.
const ModuleID = "artifacts"

// Rule IDs.
const (
	RuleDependencies = "artifacts-dependencies"
	RuleBuild        = "artifacts-build"
)

const category = "Project artifacts"

// What the user is told before folders of each rule go.
const (
	cautionDependencies = "A new install may bring other versions. They wait in the Trash, still taking space, " +
		"until it is emptied; 'broom undo' brings them back."
	cautionBuild = "The next build makes them again. They wait in the Trash, still taking space, until it is " +
		"emptied; 'broom undo' brings them back."
)

// Module is the project-artifacts module.
type Module struct {
	// git asks git whether it tracks files in a folder.
	git func(e env.Env) Git
	// openFiles lists what running processes hold open and where they
	// work.
	openFiles func(e env.Env) OpenFiles
	// reveal shows a folder in Finder.
	reveal func(ctx context.Context, path string) error
}

// New returns the module.
func New() module.Module {
	return Module{
		git:       func(env.Env) Git { return systemGit() },
		openFiles: func(e env.Env) OpenFiles { return systemOpenFiles(e.UID) },
		reveal:    revealInFinder,
	}
}

// Info identifies the module.
func (Module) Info() module.Info {
	const order = 70

	return module.Info{
		ID:          ModuleID,
		Title:       "Project artifacts",
		Description: "Dependencies and build output in your projects: node_modules, target, build",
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
			ID:    RuleDependencies,
			Title: "Dependencies of projects",
			Description: "Packages a package manager installed into a project: node_modules, Pods, vendor, " +
				"virtual environments",
			Category: category,
			Risk:     core.RiskCaution,
			Caution:  cautionDependencies,
			Disposal: core.DisposalTrash,
		},
		{
			ID:          RuleBuild,
			Title:       "Build output and caches of projects",
			Description: "What a build or a tool made inside a project: target, build, dist, .next, __pycache__",
			Category:    category,
			Risk:        core.RiskCaution,
			Caution:     cautionBuild,
			Disposal:    core.DisposalTrash,
		},
	}
}

// Scan looks for project artifacts.
func (m Module) Scan(ctx context.Context, opts module.ScanOptions, emit func(ui.ScanEvent)) ([]core.Finding, error) {
	res, err := scan(ctx, opts.Env, opts.Config, m.probes(opts.Env), emit)
	if err != nil {
		return nil, err
	}

	for _, w := range res.warnings {
		opts.Warning(w)
	}

	return res.findings(), nil
}

// RuleFor returns the rule the engine judges a finding by: the rule
// of the finding, narrowed to the one folder in the one project where
// it was found, with a guard that checks it again right before it
// moves. A finding the scan would not report (outside the home folder,
// in a place the scan does not enter, not a folder of the table, of
// another module) gets the rule without folders, which the engine
// refuses.
func (m Module) RuleFor(e env.Env, f core.Finding) core.Rule {
	var rule core.Rule

	for _, r := range m.Rules(e) {
		if r.ID == f.RuleID {
			rule = r
		}
	}

	if rule.ID == "" || f.Module != ModuleID || filepath.Clean(f.Path) != f.Path || !filepath.IsAbs(f.Path) ||
		f.Stamp.IsZero() || f.Stamp.Type != fs.ModeDir {
		return rule
	}

	rel, err := filepath.Rel(e.Home, f.Path)
	if err != nil || !inScope(filepath.ToSlash(rel)) || !ofRule(filepath.Base(f.Path), rule.ID) {
		return rule
	}

	rule.Roots = []core.Root{{Path: filepath.Dir(f.Path), Entries: []string{escapePattern(filepath.Base(f.Path))}}}
	rule.Guard = guard(e, m.git(e), m.openFiles(e))

	return rule
}

// probes are what the scan asks the system in an environment.
func (m Module) probes(e env.Env) Probes {
	return Probes{Git: m.git(e), OpenFiles: m.openFiles(e)}
}

// ofRule reports whether a folder of that name can be a finding of the
// rule.
func ofRule(name, rule string) bool {
	return slices.ContainsFunc(kinds, func(k Kind) bool { return k.Rule == rule && slices.Contains(k.Names, name) })
}

// inScope reports whether a folder, by its path below the home
// directory, lies where the scan looks: no folder on the way is hidden,
// is the Library or the applications at the top of the home folder, a
// tool's home, a bundle, a sync folder, version control's own, or the
// dependencies of a project (a project inside node_modules is not a
// project). Nothing directly in the home folder is an artifact, and
// the folder itself must be one the user owns (see ownFolder).
func inScope(rel string) bool {
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
		return false
	}

	comps := strings.Split(rel, "/")
	if len(comps) < 2 { //nolint:mnd // a folder of a folder of the home folder, at least
		return false
	}

	for i, c := range comps[:len(comps)-1] {
		if c == "" || !enters(strings.Join(comps[:i+1], "/")) {
			return false
		}
	}

	return comps[len(comps)-1] != "" && ownFolder(rel)
}

// ownFolder reports whether a folder that fits the table is the user's
// own to judge, by its own name and place, as the folders on the way to
// it are judged (see enters): never the home of a tool (~/.gradle, with
// its gradle.properties, is Gradle's, whatever lies next to it), a
// folder of a sync client or of an application in Documents, a bundle
// or package, version control's own, or anything directly in the home
// folder.
func ownFolder(rel string) bool {
	name := rel[strings.LastIndexByte(rel, '/')+1:]

	switch {
	case !strings.Contains(rel, "/"):
		return false
	case userfiles.ToolHome(rel), userfiles.AtHome(rel) != userfiles.User:
		return false
	}

	switch userfiles.ByName(name) {
	case userfiles.Package, userfiles.Sync, userfiles.VersionControl:
		return false
	case userfiles.User, userfiles.Project, userfiles.Application, userfiles.Repository, userfiles.ToolCache:
	}

	return true
}

// topLevel are folders directly in the home directory that are never
// entered: the library (caches, application data, synced storage) and
// applications.
var topLevel = []string{"Library", "Applications"}

// enters reports whether the scan goes into a folder, given its path
// below the home directory, by names and places alone.
func enters(rel string) bool {
	comps := strings.Split(rel, "/")
	name := comps[len(comps)-1]

	switch {
	case strings.HasPrefix(name, "."):
		return false
	case userfiles.ByName(name) != userfiles.User, userfiles.AtHome(rel) != userfiles.User, userfiles.ToolHome(rel):
		return false
	case len(comps) == 1 && slices.Contains(topLevel, strings.TrimSuffix(name, ".localized")):
		return false
	}

	return true
}

// escapePattern makes a folder name a pattern that matches only
// itself.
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
