package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
)

// Errors of cleaning by path.
var (
	// ErrNeedPaths is returned when a module that never chooses for the
	// user is asked to clean without --path.
	ErrNeedPaths = errors.New("nothing was cleaned: this module takes only the entries you name with --path")
	// ErrPathsRefused is returned when a named path cannot be cleaned.
	ErrPathsRefused = errors.New("nothing was cleaned: a path named with --path was refused, see the reason above")
	// ErrPathNotHere is returned for --path with a module that chooses
	// by rule.
	ErrPathNotHere = errors.New("--path is for modules that never choose for you (see --help); use --rule")
)

// pathRules are the rules of a module that chooses by rule which are
// never taken by rule, only by path (module.ByPath).
func pathRules(m module.Module) []string {
	if bp, ok := m.(module.ByPath); ok {
		return bp.PathRules()
	}

	return nil
}

// keep returns the findings a test holds for.
func keep(findings []core.Finding, test func(core.Finding) bool) []core.Finding {
	var out []core.Finding

	for _, f := range findings {
		if test(f) {
			out = append(out, f)
		}
	}

	return out
}

// notByPath refuses, with the reason, the named paths that are
// findings of a rule the module takes by rule: naming the path of an
// application is not how it is uninstalled. One such path, and
// nothing is taken.
func (a *App) notByPath(
	s session, findings []core.Finding, rules map[string]core.Rule, byPath func(core.Finding) bool, cmd *cli.Command,
) error {
	refused := 0

	for _, p := range cmd.StringSlice(pathFlag.Name) {
		for _, f := range findings {
			if f.Path == trimSlash(p) && !byPath(f) {
				refused++

				fmt.Fprint(a.out, planLine(i18n.T("cli.refused"), "", "", s.shown(f.Path),
					core.OneLine(notByPathReason(f, rules[f.RuleID]))))
			}
		}
	}

	if refused > 0 {
		fmt.Fprintln(a.out)

		return ErrPathsRefused
	}

	return nil
}

// notByPathReason says why a finding of a rule that goes by rule is not
// taken by path. Pointing at the rule is only right when the rule
// takes the entry: what needs administrator rights, and what a scan
// lists as staying, goes neither way, and saying "--rule" there would
// send the user to a command that takes nothing.
func notByPathReason(f core.Finding, rule core.Rule) string {
	switch {
	case rule.RequiresAdmin:
		return i18n.T("cli.paths.needs_admin")
	case !f.Selectable():
		// The rule does not take it either.
		return i18n.T("cli.paths.unreadable")
	case f.Stays != "":
		return i18n.T("cli.paths.stays", "why", i18n.Text(f.Stays))
	case heldBack(f, rule):
		// Held back by the scan: --rule does not take it either.
		return i18n.T("cli.paths.held_back")
	default:
		return i18n.T("cli.paths.by_rule", "rule", f.RuleID)
	}
}

var pathFlag = &cli.StringSliceFlag{
	Name:    pathName,
	Aliases: []string{"p"},
	Usage: "clean exactly this entry, by absolute path or by the name broom scan prints " +
		"(docker:image/...); repeat for several. Required by modules that never choose for you " +
		"(large, dupes, diskusage, artifacts), for the leftovers of removed applications the uninstaller finds, " +
		"and for Docker images and simulator devices. Also for local AI models, macOS installers and the " +
		"entries of ~/.cache in the junk cleanup",
}

// ruleIDs are the rules named with --rule. The clean command does not
// split flag values at commas, so that a path with a comma in it can
// be named; rules still may be given as "--rule a,b".
func ruleIDs(cmd *cli.Command) []string {
	var ids []string

	for _, v := range cmd.StringSlice(ruleFlag.Name) {
		for id := range strings.SplitSeq(v, ",") {
			if id = strings.TrimSpace(id); id != "" {
				ids = append(ids, id)
			}
		}
	}

	return ids
}

// named picks the findings the user named with --path, for a module
// that never chooses for the user. Nothing is taken implicitly: no
// path, no item. A path that is not absolute and clean, is not a
// finding of this scan (nor, for a module.Resolver, something the
// module can take), cannot be read, is in use (without
// --include-running), lies outside the named rules, or lies inside
// another named path is refused with the reason, and then nothing is
// taken.
func (a *App) named(
	ctx context.Context, s session, findings []core.Finding, rules map[string]core.Rule, cmd *cli.Command,
) ([]safedelete.Item, error) {
	paths := cmd.StringSlice(pathFlag.Name)
	if len(paths) == 0 {
		return nil, a.needPaths(s)
	}

	only := ruleIDs(cmd)
	includeRunning := cmd.Bool(includeRunningFlag.Name)

	byPath := make(map[string]core.Finding, len(findings))
	for _, f := range findings {
		byPath[f.Path] = f
	}

	var (
		items   []safedelete.Item
		refused int
		seen    = make(map[string]bool)
	)

	for _, p := range paths {
		it, reason := a.pickNamed(ctx, s, p, byPath, rules, only, includeRunning)
		if reason == "" && seen[it.Finding.Path] {
			continue // named twice, maybe in another spelling
		}

		if reason != "" {
			refused++

			fmt.Fprint(a.out, planLine(i18n.T("cli.refused"), "", "", core.Visible(p), core.OneLine(reason)))

			continue
		}

		seen[it.Finding.Path] = true
		items = append(items, it)
	}

	refused += a.nested(s, items)

	if refused > 0 {
		fmt.Fprintln(a.out)

		return nil, ErrPathsRefused
	}

	return items, nil
}

// needPaths says how a module that never chooses for the user is told
// what to take, and returns ErrNeedPaths.
func (a *App) needPaths(s session) error {
	fmt.Fprintln(a.out, i18n.T("cli.paths.need_paths", "module", s.module.Info().ID))

	return ErrNeedPaths
}

// pickNamed finds what a named path stands for: a finding of the scan
// or, for a module.Resolver, what the module makes of the path.
func (a *App) pickNamed(
	ctx context.Context, s session, p string, byPath map[string]core.Finding, rules map[string]core.Rule,
	only []string, includeRunning bool,
) (safedelete.Item, string) {
	// An entry another program removes is named by what broom calls
	// it ("docker:image/sha256:..."), exactly; every other name is a
	// path, taken as it is written.
	if f, named := byPath[p]; !named || f.OnDisk() {
		if !named && schemed(p) {
			return safedelete.Item{}, i18n.T("cli.paths.not_found") // a name like broom's, of nothing it found
		}

		if reason := unnamed(p); reason != "" {
			return safedelete.Item{}, reason
		}

		p = trimSlash(p)
	}

	f, reason := pick(p, byPath, only, includeRunning)
	if reason == "" {
		return safedelete.Item{Rule: rules[f.RuleID], Finding: f}, ""
	}

	r, ok := s.module.(module.Resolver)
	if _, found := byPath[p]; found || !ok {
		return safedelete.Item{}, reason
	}

	f, rule, err := r.Resolve(ctx, module.ScanOptions{Env: s.env, Config: s.cfg, Values: s.values}, p)
	if err != nil {
		return safedelete.Item{}, why(err)
	}

	if len(only) > 0 && !slices.Contains(only, f.RuleID) {
		return safedelete.Item{}, i18n.T("cli.paths.not_in_rules")
	}

	return safedelete.Item{Rule: rule, Finding: f}, ""
}

// unnamed says why a path cannot be taken as it is written, or "".
// It is never rewritten: with a link on the way, "a/link/../b" is not
// "a/b" to the system, and taking "a/b" would take what was not named.
func unnamed(p string) string {
	switch {
	case !filepath.IsAbs(p):
		return i18n.T("cli.paths.not_absolute")
	case filepath.Clean(trimSlash(p)) != trimSlash(p):
		return i18n.T("cli.paths.not_clean")
	default:
		return ""
	}
}

// schemed reports whether a name is written the way broom names what
// another program keeps ("docker:image/...", "simctl:runtime/..."):
// a word and a colon before any slash.
func schemed(p string) bool {
	colon := strings.Index(p, ":")

	return colon > 0 && !strings.Contains(p[:colon], "/")
}

// trimSlash drops the slashes a shell's completion leaves at the end.
func trimSlash(p string) string {
	for len(p) > 1 && strings.HasSuffix(p, "/") {
		p = strings.TrimSuffix(p, "/")
	}

	return p
}

// nested refuses, and counts, every named path that lies inside
// another one: taking the inner one first changes the outer one, which
// the engine then refuses, and the run would be neither all nor none,
// nor what a dry run said.
func (a *App) nested(s session, items []safedelete.Item) int {
	n := 0

	for i, inner := range items {
		for j, outer := range items {
			if i != j && within(inner.Finding, outer.Finding) {
				n++

				fmt.Fprint(a.out, planLine(i18n.T("cli.refused"), "", "", s.shown(inner.Finding.Path),
					i18n.T("cli.paths.inside_also_named", "path", s.shown(outer.Finding.Path))))

				break
			}
		}
	}

	return n
}

// within reports whether the entry inner lies inside the folder outer.
//
// The spellings are compared first. They do not settle it: a volume
// finds a folder under more than one spelling (in another letter
// case, with an accented letter written as one character or as two),
// and "Café/notes" is inside "Café" whichever way each was typed. So
// the folders above inner are also compared with outer by what they
// are, the same object on disk, which no spelling can hide.
func within(inner, outer core.Finding) bool {
	if !inner.OnDisk() || !outer.OnDisk() {
		return false // no file of this Mac: nothing lies inside it
	}

	if strings.HasPrefix(inner.Path, outer.Path+"/") {
		return true
	}

	folder, err := os.Lstat(outer.Path)
	if err != nil || !folder.IsDir() {
		return false
	}

	for dir := filepath.Dir(inner.Path); ; dir = filepath.Dir(dir) {
		above, err := os.Stat(dir)
		if err == nil && os.SameFile(above, folder) {
			return true
		}

		if dir == filepath.Dir(dir) {
			return false
		}
	}
}

// pick finds the finding a named path stands for, or says why there is
// none to take.
func pick(p string, byPath map[string]core.Finding, only []string, includeRunning bool) (core.Finding, string) {
	f, ok := byPath[p]

	switch {
	case ok && !f.OnDisk():
	case !filepath.IsAbs(p):
		return core.Finding{}, i18n.T("cli.paths.not_absolute")
	default:
		f, ok = byPath[filepath.Clean(p)]
	}

	switch {
	case !ok:
		return f, i18n.T("cli.paths.not_found")
	case f.Stays != "":
		// Listed for the user to see, and declared by no rule.
		return f, i18n.T("cli.paths.stays", "why", i18n.Text(f.Stays))
	case !f.Selectable():
		return f, i18n.T("cli.paths.unreadable")
	case f.RunningApp != "" && !includeRunning:
		return f, i18n.T("cli.paths.in_use", "app", core.OneLine(f.RunningApp))
	case len(only) > 0 && !slices.Contains(only, f.RuleID):
		return f, i18n.T("cli.paths.not_in_rules")
	}

	return f, ""
}
