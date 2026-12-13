package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/core"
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

var pathFlag = &cli.StringSliceFlag{
	Name:    "path",
	Aliases: []string{"p"},
	Usage: "clean exactly this file, by absolute path; repeat for several. Required by modules " +
		"that never choose for you (large, dupes)",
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
// path, no item. A path that is not a finding of this scan, cannot be
// read, is in use (without --include-running) or lies outside the
// named rules is refused with the reason, and then nothing is taken.
func (a *App) named(
	s session, findings []core.Finding, rules map[string]core.Rule, cmd *cli.Command,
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
		f, reason := pick(p, byPath, only, includeRunning)
		if reason == "" && seen[f.Path] {
			continue // named twice
		}

		if reason != "" {
			refused++

			fmt.Fprintf(a.out, "%-13s %8s  %-22s %s  [%s]\n", "refused", "", "", p, reason)

			continue
		}

		seen[f.Path] = true
		items = append(items, safedelete.Item{Rule: rules[f.RuleID], Finding: f})
	}

	if refused > 0 {
		fmt.Fprintln(a.out)

		return nil, ErrPathsRefused
	}

	return items, nil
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
