package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
	reason "github.com/adzpm/broom/internal/why"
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

	if stop, err := a.before(ctx, s, cmd); stop {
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
	defer a.line(plainLeft(s, findings, rules, cmd)) // said last, once the rest is done

	// A run that could not read which files are open took none of what
	// goes for good: when it was asked for some, it ends with an error,
	// after what it could take.
	blind := openFilesUnknown(s, findings, cmd)
	if blind && len(accepted) == 0 {
		return ErrOpenFilesUnknown
	}

	err = a.settle(ctx, s, cmd, len(items), accepted, summary)
	if err == nil && blind {
		return ErrOpenFilesUnknown
	}

	return err
}

// openFilesUnknown reports whether a clean that was to remove could not
// read which files are open, and so left an entry it was asked for: one
// held back as "open files unknown" among its named paths, else among
// its named rules, else among what a plain clean takes (the entries of
// safe rules the scan did not hold back). Not a dry run, which only
// shows what it would do, nor one with --include-running, which takes
// what is in use anyway. A run that asked only for what does not go for
// good (a rule that moves to the Trash, an entry of ~/.cache by path)
// did all it was asked.
func openFilesUnknown(s session, findings []core.Finding, cmd *cli.Command) bool {
	if !slices.Contains(s.warnings, core.WarnOpenFilesUnknown) ||
		cmd.Bool(dryRunFlag.Name) || cmd.Bool(includeRunningFlag.Name) {
		return false
	}

	paths := make([]string, 0, len(cmd.StringSlice(pathFlag.Name)))
	for _, p := range cmd.StringSlice(pathFlag.Name) {
		paths = append(paths, filepath.Clean(p))
	}

	only := ruleIDs(cmd)

	return slices.ContainsFunc(findings, func(f core.Finding) bool {
		switch {
		case f.RunningApp != core.OpenFilesUnknown:
			return false
		case len(paths) > 0:
			return slices.Contains(paths, f.Path)
		case len(only) > 0:
			return slices.Contains(only, f.RuleID)
		default:
			return f.Risk == core.RiskSafe
		}
	})
}

// settle ends a clean whose plan is made: it refuses named paths that
// cannot all go, says when there is nothing to do or what a dry run
// would do, asks unless --yes was given, and runs the plan.
func (a *App) settle(
	ctx context.Context, s session, cmd *cli.Command, asked int, accepted []safedelete.Item, summary string,
) error {
	switch {
	case (s.module.Info().Explicit || len(cmd.StringSlice(pathFlag.Name)) > 0) && len(accepted) < asked:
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

// before says whether a clean ends before its scan, and how. Snapshots
// named with --snapshot are not files: the module removes them itself,
// and the clean ends with that. It ends while some settings could not
// be read: settings only add protection, so nothing is removed until
// they are fixed (a dry run removes nothing, and shows the warnings).
// And it ends for a module that never chooses for the user when no
// path was named.
func (a *App) before(ctx context.Context, s session, cmd *cli.Command) (bool, error) {
	if dates := cmd.StringSlice(snapshotFlag.Name); len(dates) > 0 {
		return true, a.cleanSnapshots(ctx, s, cmd, dates)
	}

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
		accepted  []safedelete.Item
		size      int64
		commanded int
	)

	for _, c := range checks {
		if c.Err != nil {
			fmt.Fprint(a.out, planLine(i18n.T("cli.clean.leave_alone"), i18n.Bytes(c.Item.Finding.Size),
				c.Item.Rule.ID, s.shown(c.Item.Finding.Path), whyFor(c.Item.Finding, c.Err)))

			continue
		}

		fmt.Fprint(a.out, planLine(verb(c.Item.Finding.Disposal), i18n.Bytes(c.Item.Finding.Size), c.Item.Rule.ID,
			s.entry(c.Item), access(c.Item.Finding)))
		fmt.Fprint(a.out, thenLines(c.Item, ""))
		fmt.Fprint(a.out, partLines(c.Item.Finding, pad("", actionColumn)+" "))

		accepted = append(accepted, c.Item)
		size += c.Item.Finding.Size

		if !c.Item.Finding.OnDisk() {
			commanded++
		}
	}

	if commanded > 0 {
		fmt.Fprintln(a.out, "\n"+i18n.N("flow.commands.not_undone", commanded))
	}

	// What goes with an entry besides what its line names.
	if along := ui.AlongLines(accepted); len(along) > 0 {
		fmt.Fprintln(a.out, "\n"+strings.Join(along, "\n"))
	}

	return accepted, size
}

// printMore prints how the further commands of an entry another
// program removes went: an image of several tags takes one a tag, and
// when one fails, the ones before it ran and the ones after did not.
func (a *App) printMore(r safedelete.Result) {
	commands := safedelete.Commands(r.Item)
	if r.Item.Finding.OnDisk() || len(commands) < 2 {
		return
	}

	ran := len(commands)
	if r.Outcome != safedelete.OutcomeRemoved {
		ran = 0
	}

	if partly, ok := errors.AsType[*safedelete.PartlyError](r.Err); ok {
		ran = len(partly.Ran)
	}

	for i, argv := range commands[1:] {
		word := i18n.T("cli.commands.ran")

		switch {
		case i+1 == ran:
			word = i18n.T("cli.outcome.failed")
		case i+1 > ran:
			word = i18n.T("cli.outcome.skipped")
		}

		fmt.Fprint(a.out, planLine(word, "", "", "$ "+core.CommandLine(argv), ""))
	}
}

// printStayed prints, of an entry another program removes, what is
// still there once its commands ran, and why: what the look after the
// run found.
func (a *App) printStayed(r safedelete.Result) {
	if r.Item.Finding.OnDisk() {
		return
	}

	for _, left := range r.Left {
		fmt.Fprint(a.out, planLine(i18n.T("cli.commands.stayed"), "", "", left.Path, i18n.Text(left.Reason)))
	}

	if r.LeftMore > 0 {
		fmt.Fprint(a.out, planLine("", "", "", i18n.N("cli.commands.stayed_more", r.LeftMore), ""))
	}
}

// partLines are the lines under an entry another program keeps that
// name each of its parts (the records of the build cache), its size
// when known, its ID and what it is: the full list, which the
// interface shows only in part.
func partLines(f core.Finding, indent string) string {
	// The references of an image are its name already.
	if f.OnDisk() || !slices.ContainsFunc(f.Parts, func(p core.Part) bool { return p.Name != "" }) {
		return ""
	}

	var b strings.Builder

	for _, p := range f.Parts {
		size := ""
		if p.Size > 0 {
			size = i18n.Bytes(p.Size)
		}

		line := indent + ui.PadLeft(size, sizeColumn) + "  " + p.ID
		if p.Name != "" {
			line += "  " + core.OneLine(p.Name)
		}

		b.WriteString(line + "\n")
	}

	return b.String()
}

// printThen prints how the command that follows a move to the Trash
// went, and reports whether it failed.
func (a *App) printThen(r safedelete.Result) bool {
	if r.Outcome != safedelete.OutcomeTrashed || r.Item.Rule.Then == nil {
		return false
	}

	if r.Then == nil {
		fmt.Fprint(a.out, thenLines(r.Item, i18n.T("cli.commands.ran")))

		return false
	}

	fmt.Fprint(a.out, strings.TrimSuffix(thenLines(r.Item, i18n.T("cli.outcome.failed")), "\n")+
		"  ["+why(r.Then)+"]\n")

	return true
}

// entry is how a line of clean names an entry: by its path, and one
// that another program removes by the command that removes it.
func (s session) entry(it safedelete.Item) string {
	if commands := safedelete.Commands(it); !it.Finding.OnDisk() && len(commands) > 0 {
		return "$ " + core.CommandLine(commands[0])
	}

	return s.shown(it.Finding.Path)
}

// thenLines are the lines under an entry that name the commands after
// the one its line shows: the command that follows its move to the
// Trash, or the further commands of an entry another program removes
// (one a tag of an image), with how they went when that is known.
func thenLines(it safedelete.Item, outcome string) string {
	commands := safedelete.Commands(it)
	mark := i18n.T("flow.commands.then") + " "

	if !it.Finding.OnDisk() {
		commands, mark = commands[min(1, len(commands)):], ""
	}

	var b strings.Builder

	for _, argv := range commands {
		b.WriteString(planLine(outcome, "", "", mark+"$ "+core.CommandLine(argv), ""))
	}

	return b.String()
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
		case len(only) == 0 && (f.Risk != core.RiskSafe || f.Access != core.AccessFull):
			// Not what the interface would preselect: an entry that
			// is not safe, or that cannot go whole.
			continue
		}

		items = append(items, safedelete.Item{Rule: rules[f.RuleID], Finding: f})
	}

	return items
}

// plainLeft is what a plain clean says, last, of the entries it leaves
// only because they cannot go whole (see leftLines), or "".
func plainLeft(s session, findings []core.Finding, rules map[string]core.Rule, cmd *cli.Command) string {
	if len(ruleIDs(cmd)) > 0 || len(cmd.StringSlice(pathFlag.Name)) > 0 {
		return ""
	}

	return leftLines(s, findings, rules)
}

// leftLines say how many entries a plain clean leaves only because
// they cannot go whole, and how to take what can go of them: those
// the scan could read only in part, and those that hold another
// user's folder. "" when there are none.
func leftLines(s session, findings []core.Finding, rules map[string]core.Rule) string {
	var lines []string

	if n := left(s, findings, rules, core.AccessPartial); n > 0 {
		lines = append(lines, i18n.N("cli.clean.partly_left", n))
	}

	if n := left(s, findings, rules, core.AccessHeld); n > 0 {
		lines = append(lines, i18n.N("cli.clean.held_left", n))
	}

	if n := left(s, findings, rules, core.AccessLocked); n > 0 {
		lines = append(lines, i18n.N("cli.clean.locked_left", n))
	}

	return strings.Join(lines, "\n")
}

// line prints a line of its own, unless it is empty.
func (a *App) line(text string) {
	if text != "" {
		fmt.Fprintln(a.out, text)
	}
}

// left counts the entries of an access a plain clean leaves only
// because of it: it would take them otherwise. Naming their rule takes
// them.
func left(s session, findings []core.Finding, rules map[string]core.Rule, access core.Access) int {
	reserved := pathRules(s.module)
	n := 0

	for _, f := range findings {
		if f.Access != access || slices.Contains(reserved, f.RuleID) {
			continue
		}

		f.Access = core.AccessFull

		if len(choose([]core.Finding{f}, rules, nil, false)) == 1 {
			n++
		}
	}

	return n
}

func verb(d core.Disposal) string {
	switch d {
	case core.DisposalTrash:
		return i18n.T("cli.clean.would_trash")
	case core.DisposalCommand:
		return i18n.T("cli.commands.would_run")
	case core.DisposalPermanent, core.DisposalNone:
		return i18n.T("cli.clean.would_remove")
	default:
		return i18n.T("cli.clean.would_remove")
	}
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
		freed      int64
		done       int
		failed     int
		thenFailed int
		refused    []safedelete.Result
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
			note = whyFor(r.Item.Finding, r.Err)
			refused = append(refused, r)
		}

		if r.Outcome != safedelete.OutcomeTrashed {
			freed += r.Freed
		}

		fmt.Fprint(a.out, planLine(label, i18n.Bytes(r.Freed), r.Item.Rule.ID, s.entry(r.Item), note))
		a.printMore(r)
		a.printStayed(r)

		if a.printThen(r) {
			thenFailed++
		}
	})
	if err != nil {
		return err
	}

	fmt.Fprintln(a.out, "\n"+i18n.N("cli.clean.cleaned", done, "size", i18n.Bytes(freed),
		"log", s.shown(safedelete.LogPath(s.env))))

	for _, hint := range reason.Hints(refused) {
		fmt.Fprintln(a.out, i18n.Text(hint))
	}

	if thenFailed > 0 {
		fmt.Fprintln(a.out, i18n.N("flow.commands.then_failed", thenFailed))
	}

	if failed+thenFailed > 0 {
		return fmt.Errorf("%w: %d", ErrSomeFailed, failed+thenFailed)
	}

	return nil
}
