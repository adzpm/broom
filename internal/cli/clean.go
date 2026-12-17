package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
)

// Clean handles the clean command.
func (a *App) Clean(ctx context.Context, cmd *cli.Command) error {
	err := noArguments(cmd)
	if err != nil {
		return err
	}

	s, err := a.moduleSession(cmd)
	if err != nil {
		return err
	}

	m := s.module

	if stop, err := a.before(s, cmd); stop {
		return err
	}

	findings, rules, err := scan(ctx, m, &s)
	if err != nil {
		return err
	}

	err = knownRules(ruleIDs(cmd), rules)
	if err != nil {
		return err
	}

	a.about(s)
	a.warn(s)

	items, err := a.items(ctx, s, findings, rules, cmd)
	if err != nil {
		return err
	}

	// One plan serves the listing, the question and the run: what is
	// printed here is what gets handed to the engine below.
	accepted, size := a.list(s, prepare(m, s, s.engine.PlanWith(ctx, items, nil)))
	summary := i18n.T("cli.clean.summary", "items", i18n.N("flow.items", len(accepted)), "size", i18n.Bytes(size))

	a.takenByPathOnly(s, findings, ruleIDs(cmd))

	switch {
	case (m.Info().Explicit || len(cmd.StringSlice(pathFlag.Name)) > 0) && len(accepted) < len(items):
		// Named paths go all together or not at all.
		fmt.Fprintln(a.out)

		return ErrPathsRefused
	case len(accepted) == 0:
		fmt.Fprintln(a.out, i18n.T("cli.nothing_to_clean"))

		return nil
	case cmd.Bool(dryRunFlag.Name):
		fmt.Fprintln(a.out, "\n"+i18n.T("cli.clean.dry_run", "summary", summary))

		return nil
	case !cmd.Bool(yesFlag.Name):
		err := a.ask(ctx, summary)
		if err != nil {
			return err
		}
	}

	return a.execute(ctx, s, accepted)
}

// before says whether a clean ends before its scan, and how. It ends
// while some settings could not be read: settings only add
// protection, so nothing is removed until they are fixed (a dry run
// removes nothing, and shows the warnings). And it ends for a module
// that never chooses for the user when no path was named.
func (a *App) before(s session, cmd *cli.Command) (bool, error) {
	if !cmd.Bool(dryRunFlag.Name) {
		err := s.mayRemove()
		if err != nil {
			a.about(s)

			return true, err
		}
	}

	if s.module.Info().Explicit && len(cmd.StringSlice(pathFlag.Name)) == 0 {
		return true, a.nothingNamed(s, cmd)
	}

	return false, nil
}

// nothingNamed answers 'clean' for a module that never chooses for the
// user when no path was named. Such a module takes only what is
// named, so there is nothing to take, and nothing to scan for either:
// a search for duplicates reads the disk for minutes, and all of it
// for an error.
func (a *App) nothingNamed(s session, cmd *cli.Command) error {
	err := knownRules(ruleIDs(cmd), ruleSet(s.module.Rules(s.env)))
	if err != nil {
		return err
	}

	a.about(s)

	return a.needPaths(s)
}

// moduleSession is the session of a command that works with one
// module and its settings.
func (a *App) moduleSession(cmd *cli.Command) (session, error) {
	m, err := a.module(cmd)
	if err != nil {
		return session{}, err
	}

	s, err := a.session()
	if err != nil {
		return session{}, err
	}

	s.module = m

	s.values, err = a.settingValues(cmd, m)
	if err != nil {
		return session{}, err
	}

	return s, nil
}

// knownRules checks the rules named with --rule.
func knownRules(only []string, rules map[string]core.Rule) error {
	for _, id := range only {
		if _, ok := rules[id]; !ok {
			return fmt.Errorf("%w %q, see 'broom rules'", ErrUnknownRule, id)
		}
	}

	return nil
}

// items are what clean hands to the engine: the paths named with
// --path for a module that never chooses for the user, otherwise what
// choose takes. Each carries the rule its module narrowed to it.
func (a *App) items(
	ctx context.Context, s session, findings []core.Finding, rules map[string]core.Rule, cmd *cli.Command,
) ([]safedelete.Item, error) {
	var items []safedelete.Item

	// The rules of a module that chooses by rule which are taken only
	// by path: none for most modules.
	reserved := pathRules(s.module)
	byPath := func(f core.Finding) bool { return slices.Contains(reserved, f.RuleID) }

	switch {
	case s.module.Info().Explicit:
		named, err := a.named(ctx, s, findings, rules, cmd)
		if err != nil {
			return nil, err
		}

		items = named
	case len(cmd.StringSlice(pathFlag.Name)) > 0 && len(reserved) == 0:
		return nil, ErrPathNotHere
	case len(cmd.StringSlice(pathFlag.Name)) > 0:
		// Only what the module keeps for --path can be named: the rest
		// of what it finds goes by rule.
		err := a.notByPath(s, findings, rules, byPath, cmd)
		if err != nil {
			return nil, err
		}

		named, err := a.named(ctx, s, keep(findings, byPath), rules, cmd)
		if err != nil {
			return nil, err
		}

		items = named
	default:
		// And naming such a rule takes nothing of it.
		byRule := keep(findings, func(f core.Finding) bool { return !byPath(f) })
		items = choose(byRule, rules, ruleIDs(cmd), cmd.Bool(includeRunningFlag.Name))
	}

	return scoped(s, items), nil
}

// takenByPathOnly says, for a rule named with --rule whose entries are
// taken only by path, why naming it took nothing, and how to take one:
// otherwise "Nothing to clean" would be all the answer, with entries on
// disk.
func (a *App) takenByPathOnly(s session, findings []core.Finding, named []string) {
	reserved := pathRules(s.module)

	for _, id := range named {
		if !slices.Contains(reserved, id) {
			continue
		}

		listed, takeable := false, false

		for _, f := range findings {
			if f.RuleID == id {
				listed = true
				takeable = takeable || f.Stays == ""
			}
		}

		switch {
		case takeable:
			fmt.Fprintln(a.out, i18n.T("cli.clean.by_path_only", "rule", id))
		case listed:
			fmt.Fprintln(a.out, i18n.T("cli.clean.listed_only", "rule", id))
		}
	}
}

// prepare lets a module that has a say of its own judge what the
// engine accepted. What the module holds back joins the refused
// checks, with its reason; what it lets go may come back guarded.
func prepare(m module.Module, s session, checks []safedelete.Check) []safedelete.Check {
	p, ok := m.(module.Preparer)
	if !ok {
		return checks
	}

	var accepted []safedelete.Item

	for _, c := range checks {
		if c.Err == nil {
			accepted = append(accepted, c.Item)
		}
	}

	judged := p.Prepare(module.ScanOptions{Env: s.env, Config: s.cfg, Values: s.values}, accepted)
	if len(judged) != len(accepted) {
		return checks // not an answer per item: the engine's stands
	}

	next := 0

	for i, c := range checks {
		if c.Err == nil {
			checks[i] = judged[next]
			next++
		}
	}

	return checks
}

// list prints the plan and returns the items the engine accepts, with
// their total size.
func (a *App) list(s session, checks []safedelete.Check) ([]safedelete.Item, int64) {
	var (
		accepted []safedelete.Item
		size     int64
	)

	for _, c := range checks {
		if c.Err != nil {
			fmt.Fprint(a.out, planLine(i18n.T("cli.clean.leave_alone"), i18n.Bytes(c.Item.Finding.Size),
				c.Item.Rule.ID, s.shown(c.Item.Finding.Path), why(c.Err)))

			continue
		}

		fmt.Fprint(a.out, planLine(verb(c.Item.Finding.Disposal), i18n.Bytes(c.Item.Finding.Size), c.Item.Rule.ID,
			s.shown(c.Item.Finding.Path), ""))

		accepted = append(accepted, c.Item)
		size += c.Item.Finding.Size
	}

	return accepted, size
}

// choose picks the findings to clean: the named rules when any are
// given, otherwise whatever the interface would preselect.
func choose(findings []core.Finding, rules map[string]core.Rule, only []string, includeRunning bool) []safedelete.Item {
	var items []safedelete.Item

	for _, f := range findings {
		if !f.Selectable() || (f.RunningApp != "" && !includeRunning) {
			continue
		}

		// What the scan itself held back is for the interface, where
		// each entry is looked at: not for --rule, not for
		// --include-running.
		if heldBack(f, rules[f.RuleID]) {
			continue
		}

		named := slices.Contains(only, f.RuleID)

		switch {
		case len(only) > 0 && !named:
			continue
		case len(only) == 0 && f.Risk != core.RiskSafe:
			continue
		}

		items = append(items, safedelete.Item{Rule: rules[f.RuleID], Finding: f})
	}

	return items
}

func verb(d core.Disposal) string {
	if d == core.DisposalTrash {
		return i18n.T("cli.clean.would_trash")
	}

	return i18n.T("cli.clean.would_remove")
}

// ask gets a yes from the terminal, or explains why it cannot. An
// interruption while it waits (Ctrl-C) is a no: the command ends
// there, and what is typed afterwards is not an answer.
func (a *App) ask(ctx context.Context, summary string) error {
	if !a.interactive() {
		fmt.Fprintln(a.out)

		return ErrNeedYes
	}

	fmt.Fprint(a.out, "\n"+i18n.T("cli.clean.question", "summary", summary)+" ")

	answer, _ := module.Answer(ctx, bufio.NewReader(a.in))
	if ctx.Err() != nil {
		fmt.Fprintln(a.out)

		return fmt.Errorf("%w: interrupted", ErrDeclined)
	}

	if module.Yes(answer) {
		return nil
	}

	return ErrDeclined
}

func (a *App) execute(ctx context.Context, s session, items []safedelete.Item) error {
	fmt.Fprintln(a.out)

	var (
		freed    int64
		done     int
		failed   int
		noAccess bool
	)

	_, err := s.engine.Execute(ctx, items, func(r safedelete.Result) {
		label := outcomeWord(r.Outcome)
		note := ""

		switch r.Outcome {
		case safedelete.OutcomeRemoved, safedelete.OutcomeTrashed:
			done++
		case safedelete.OutcomeSkipped, safedelete.OutcomeCanceled:
			note = why(r.Err)
		case safedelete.OutcomeFailed, safedelete.OutcomeRefused:
			failed++
			note = why(r.Err)
			noAccess = noAccess || errors.Is(r.Err, safedelete.ErrNoAccess)
		}

		if r.Outcome != safedelete.OutcomeTrashed {
			freed += r.Freed
		}

		fmt.Fprint(a.out, planLine(label, i18n.Bytes(r.Freed), r.Item.Rule.ID, s.shown(r.Item.Finding.Path), note))
	})
	if err != nil {
		return err
	}

	fmt.Fprintln(a.out, "\n"+i18n.N("cli.clean.cleaned", done, "size", i18n.Bytes(freed),
		"log", s.shown(safedelete.LogPath(s.env))))

	if noAccess {
		fmt.Fprintln(a.out, i18n.Text(core.FullDiskAccessHint))
	}

	if failed > 0 {
		return fmt.Errorf("%w: %d", ErrSomeFailed, failed)
	}

	return nil
}
