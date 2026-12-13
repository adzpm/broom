package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
)

// Errors of cleaning by path.
var (
	// ErrNeedPaths is returned when a module that never chooses for the
	// user is asked to clean without --path.
	ErrNeedPaths = errors.New("nothing was cleaned: this module takes only the files you name with --path")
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
func (a *App) notByPath(s session, findings []core.Finding, byPath func(core.Finding) bool, cmd *cli.Command) error {
	refused := 0

	for _, p := range cmd.StringSlice(pathFlag.Name) {
		for _, f := range findings {
			if f.Path == trimSlash(p) && !byPath(f) {
				refused++

				fmt.Fprintf(a.out, "%-13s %8s  %-22s %s  [taken by its rule, not by path: --rule %s]\n",
					"refused", "", "", s.env.Tilde(f.Path), f.RuleID)
			}
		}
	}

	if refused > 0 {
		fmt.Fprintln(a.out)

		return ErrPathsRefused
	}

	return nil
}

var pathFlag = &cli.StringSliceFlag{
	Name:    "path",
	Aliases: []string{"p"},
	Usage: "clean exactly this entry, by absolute path; repeat for several. Required by modules " +
		"that never choose for you (large, dupes, diskusage), and for the leftovers of removed " +
		"applications the uninstaller finds",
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
		fmt.Fprintf(a.out, "This module never chooses for you. Name each file with --path <absolute path>;\n"+
			"'broom scan --module %s' lists what can be named.\n", s.module.Info().ID)

		return nil, ErrNeedPaths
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

			fmt.Fprintf(a.out, "%-13s %8s  %-22s %s  [%s]\n", "refused", "", "", p, reason)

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

// pickNamed finds what a named path stands for: a finding of the scan
// or, for a module.Resolver, what the module makes of the path.
func (a *App) pickNamed(
	ctx context.Context, s session, p string, byPath map[string]core.Finding, rules map[string]core.Rule,
	only []string, includeRunning bool,
) (safedelete.Item, string) {
	if reason := unnamed(p); reason != "" {
		return safedelete.Item{}, reason
	}

	p = trimSlash(p)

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
		return safedelete.Item{}, safedelete.Explain(err)
	}

	if len(only) > 0 && !slices.Contains(only, f.RuleID) {
		return safedelete.Item{}, "not in the rules named with --rule"
	}

	return safedelete.Item{Rule: rule, Finding: f}, ""
}

// unnamed says why a path cannot be taken as it is written, or "".
// It is never rewritten: with a link on the way, "a/link/../b" is not
// "a/b" to the system, and taking "a/b" would take what was not named.
func unnamed(p string) string {
	switch {
	case !filepath.IsAbs(p):
		return "not an absolute path"
	case filepath.Clean(trimSlash(p)) != trimSlash(p):
		return "not a clean path: write it without '.', '..' or '//'"
	default:
		return ""
	}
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

	for _, inner := range items {
		for _, outer := range items {
			if strings.HasPrefix(inner.Finding.Path, outer.Finding.Path+"/") {
				n++

				fmt.Fprintf(a.out, "%-13s %8s  %-22s %s  [inside %s, also named]\n", "refused", "", "",
					s.env.Tilde(inner.Finding.Path), s.env.Tilde(outer.Finding.Path))

				break
			}
		}
	}

	return n
}

// pick finds the finding a named path stands for, or says why there is
// none to take.
func pick(p string, byPath map[string]core.Finding, only []string, includeRunning bool) (core.Finding, string) {
	if !filepath.IsAbs(p) {
		return core.Finding{}, "not an absolute path"
	}

	f, ok := byPath[filepath.Clean(p)]

	switch {
	case !ok:
		return f, "not something this scan found"
	case !f.Selectable():
		return f, "could not be read"
	case f.RunningApp != "" && !includeRunning:
		return f, "in use by " + f.RunningApp + "; add --include-running to take it anyway"
	case len(only) > 0 && !slices.Contains(only, f.RuleID):
		return f, "not in the rules named with --rule"
	}

	return f, ""
}
