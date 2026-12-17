package cli

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/history"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/shell"
)

// Errors of the undo command.
var (
	// ErrUndoNeedYes is returned when undo would have to ask and cannot.
	ErrUndoNeedYes = errors.New("nothing was restored: pass --yes to restore without a terminal to confirm in")
	// ErrUndoDeclined is returned when the user answers no.
	ErrUndoDeclined = errors.New("nothing was restored")
	// ErrNothingToRestore is returned when nothing of what was asked
	// for can be put back.
	ErrNothingToRestore = errors.New("nothing to restore")
	// ErrSomeNotRestored is returned when a restore did not put back
	// everything it set out to.
	ErrSomeNotRestored = errors.New("some entries could not be restored")
	// ErrUndoChoice is returned when the command line names what to
	// restore in more than one way.
	ErrUndoChoice = errors.New("name what to restore in one way: --run, --last, or original paths")
	// ErrNamedNotRestored is returned when a path that was named on the
	// command line is not back: left in the Trash by the plan, no longer
	// restorable, or passed over by the run. Naming a path is asking for
	// that entry; a request that is not met is an error, whatever else
	// of the same command was restored.
	ErrNamedNotRestored = errors.New("a named path was not restored")
	// ErrNeverTrashed is returned for a path the log does not have.
	ErrNeverTrashed = errors.New("the removal log has nothing moved to the Trash from")
)

// ErrOwnCommand is returned when scan, clean or rules is asked for a
// module that is not theirs to serve: it has a command of its own.
var ErrOwnCommand = errors.New("has nothing to scan, clean or list rules for")

// commander is a module whose work is done by a command of its own,
// not by scan, clean and rules. Undo is one: it is listed among the
// modules for the main screen only.
type commander interface {
	// Command names that command: "undo".
	Command() string
}

// ownCommand refuses a module that scan, clean and rules do not
// serve, and names the command that does. Answering "nothing to
// clean" would be true and beside the point.
func ownCommand(m module.Module) error {
	own, ok := m.(commander)
	if !ok {
		return nil
	}

	return fmt.Errorf("the %s module %w: use '%s %s'", m.Info().ID, ErrOwnCommand, shell.Name, own.Command())
}

// recentRuns is how many runs the list shows without --all.
const recentRuns = 10

var (
	undoRunFlag = &cli.StringFlag{
		Name:  "run",
		Usage: "restore what this run moved to the Trash: an identifier from the list, or its beginning",
	}

	undoLastFlag = &cli.BoolFlag{
		Name:  "last",
		Usage: "restore what the most recent run moved to the Trash",
	}

	undoKeepBothFlag = &cli.BoolFlag{
		Name: "keep-both",
		Usage: "when something else is at an original path now, restore next to it under a new name\n" +
			"instead of leaving the entry in the Trash",
	}

	undoDryRunFlag = &cli.BoolFlag{
		Name:    dryRunFlag.Name,
		Aliases: dryRunFlag.Aliases,
		Usage:   "list what would be restored and restore nothing",
	}

	undoYesFlag = &cli.BoolFlag{
		Name:    yesFlag.Name,
		Aliases: yesFlag.Aliases,
		Usage:   "restore without asking",
	}

	undoAllFlag = &cli.BoolFlag{
		Name:  "all",
		Usage: "list every run, not only the most recent",
	}
)

func (a *App) undoCommand() *cli.Command {
	return &cli.Command{
		Name:      "undo",
		Usage:     "put back what broom moved to the Trash",
		ArgsUsage: "[original path...]",
		Description: "Without arguments, lists the runs that moved entries to the Trash and, in a\n" +
			"terminal, asks which one to restore. Finder's \"Put Back\" does not know where\n" +
			"these entries came from; the removal log does.\n\n" +
			"An entry is put back only when it is still in the Trash where broom left it and\n" +
			"is the same object. Nothing is ever replaced: when something else is at the\n" +
			"original path now, the entry stays in the Trash, or goes next to it under a new\n" +
			"name with --keep-both. Folders that are gone are made again inside the home\n" +
			"directory only. What was removed permanently cannot be restored.\n\n" +
			"Restores nothing unless --yes is given or the question is answered in a terminal.",
		Flags: []cli.Flag{
			undoRunFlag, undoLastFlag, undoKeepBothFlag, undoDryRunFlag, undoYesFlag, undoAllFlag, jsonFlag,
		},
		Action: a.Undo,
	}
}

// undoOptions is the command line of undo.
type undoOptions struct {
	run                               string
	paths                             []string
	last, keepBoth, dryRun, yes, json bool
	all                               bool
	// in reads the answers: one reader for every question of a run,
	// so that what it has buffered is not lost between two of them.
	in *bufio.Reader
}

// choice is what the user asked to restore.
type choice struct {
	entries []history.Entry
	// removed are entries of the same run that went for good.
	removed []safedelete.Removed
	// run is the run that was chosen, when a run was.
	run *history.Run
	// named is set when the entries were named one by one, by their
	// original paths: each of them is then asked for on its own.
	named bool
	// overview is the history the choice was made from.
	overview history.Overview
}

// ofRun is the choice of a whole run.
func ofRun(run history.Run) *choice {
	return &choice{entries: run.Entries, removed: run.Removed, run: &run}
}

// Undo handles the undo command.
func (a *App) Undo(ctx context.Context, cmd *cli.Command) error {
	opts := undoOptions{
		run: cmd.String(undoRunFlag.Name), paths: cmd.Args().Slice(), last: cmd.Bool(undoLastFlag.Name),
		keepBoth: cmd.Bool(undoKeepBothFlag.Name), dryRun: cmd.Bool(undoDryRunFlag.Name),
		yes: cmd.Bool(undoYesFlag.Name), json: cmd.Bool(jsonFlag.Name), all: cmd.Bool(undoAllFlag.Name),
		in: bufio.NewReader(a.in),
	}

	ways := 0

	for _, named := range []bool{opts.run != "", opts.last, len(opts.paths) > 0} {
		if named {
			ways++
		}
	}

	if ways > 1 {
		return ErrUndoChoice
	}

	s, err := a.session()
	if err != nil {
		return err
	}

	overview, err := history.Load(s.env, s.engine)
	if err != nil {
		return err
	}

	if !opts.json {
		a.about(s)
	}

	chosen, err := a.undoChoice(ctx, s, overview, opts, ways == 0)
	if err != nil || chosen == nil {
		return err
	}

	chosen.overview = overview

	if opts.json {
		return a.undoJSON(ctx, s, opts, *chosen)
	}

	return a.undoText(ctx, s, opts, *chosen)
}

// undoChoice works out what to restore. It returns nil when there is
// nothing to do beyond the list it printed.
func (a *App) undoChoice(
	ctx context.Context, s session, o history.Overview, opts undoOptions, list bool,
) (*choice, error) {
	switch {
	case list:
		return a.undoList(ctx, s, o, opts)
	case len(opts.paths) > 0:
		return a.undoPaths(s, o, opts.paths)
	case opts.last:
		return undoLast(s, o)
	default:
		run, err := o.Find(opts.run)
		if err != nil {
			return nil, fmt.Errorf("%w, see 'broom undo'", err)
		}

		return ofRun(run), nil
	}
}

// undoLast chooses the most recent run. That is the run the user just
// made: when it moved nothing to the Trash there is nothing to undo,
// and an older run is not restored in its place.
func undoLast(s session, o history.Overview) (*choice, error) {
	switch {
	case o.Newest.ID == "":
		return nil, fmt.Errorf("%w: broom has not moved anything to the Trash", ErrNothingToRestore)
	case !o.Newest.Trashed && o.Newest.Snapshots:
		return nil, fmt.Errorf("%w: the most recent run (%s, %s) removed local snapshots for good, which nothing "+
			"can bring back, and moved nothing to the Trash; 'broom undo' lists the older runs, and --run restores "+
			"one of them", ErrNothingToRestore, history.When(s.env, o.Newest.Time), o.Newest.ID)
	case !o.Newest.Trashed:
		return nil, fmt.Errorf("%w: the most recent run (%s, %s) removed entries permanently and moved nothing "+
			"to the Trash; 'broom undo' lists the older runs, and --run restores one of them",
			ErrNothingToRestore, history.When(s.env, o.Newest.Time), o.Newest.ID)
	}

	run, err := o.Find(o.Newest.ID)
	if err != nil {
		return nil, err
	}

	return ofRun(run), nil
}

// undoPaths finds the entries that were trashed from the named paths.
func (a *App) undoPaths(s session, o history.Overview, paths []string) (*choice, error) {
	chosen := choice{named: true}

	seen := make(map[string]bool)

	for _, arg := range paths {
		path, err := filepath.Abs(s.env.Expand(arg))
		if err != nil {
			return nil, err
		}

		entry, ok := o.ByPath(path)
		if !ok {
			when, gone := history.RemovedForGood(s.env, path)
			if !gone {
				return nil, fmt.Errorf("%w %s, see 'broom undo'", ErrNeverTrashed, s.shown(path))
			}

			return nil, fmt.Errorf("%w: %s was removed permanently on %s, not moved to the Trash",
				ErrNothingToRestore, s.shown(path), history.When(s.env, when))
		}

		key := undoKey(entry.Trashed)
		if !seen[key] {
			seen[key] = true

			chosen.entries = append(chosen.entries, entry)
		}
	}

	return &chosen, nil
}

// undoList prints the runs and, in a terminal, asks which to restore.
func (a *App) undoList(ctx context.Context, s session, o history.Overview, opts undoOptions) (*choice, error) {
	runs := o.Runs
	if !opts.all && len(runs) > recentRuns {
		runs = runs[:recentRuns]
	}

	if opts.json {
		return nil, a.undoListJSON(s, o, runs)
	}

	a.undoListText(s, o, runs)

	if len(runs) == 0 || opts.dryRun || !a.interactive() {
		return nil, nil //nolint:nilnil // the list was all there was to do
	}

	fmt.Fprint(a.out, "\n"+i18n.T("cli.undo.which_run", "last", len(runs))+" ")

	answer, _ := module.Answer(ctx, opts.in)
	if ctx.Err() != nil {
		fmt.Fprintln(a.out)

		return nil, fmt.Errorf("%w: interrupted", ErrUndoDeclined)
	}

	answer = strings.TrimSpace(answer)

	if answer == "" {
		return nil, nil //nolint:nilnil // none was the answer
	}

	n, err := strconv.Atoi(answer)
	if err != nil || n < 1 || n > len(runs) {
		return nil, fmt.Errorf("%w: %q is not a number of the list", ErrUndoDeclined, answer)
	}

	fmt.Fprintln(a.out)

	return ofRun(runs[n-1]), nil
}

// undoSnapshotsText lists the local snapshots runs removed: for good,
// so that nobody takes them for something undo brings back.
func (a *App) undoSnapshotsText(s session, snaps []safedelete.RemovedSnapshot) {
	if len(snaps) == 0 {
		return
	}

	fmt.Fprintln(a.out, "\n"+i18n.N("cli.undo.snapshots", len(snaps)))

	for _, snap := range snaps {
		line := "  " + history.When(s.env, snap.Time) + "  " + core.Visible(snap.Name) + "  " +
			i18n.T("diskusage.snap_on", "volume", core.Visible(snap.Volume))

		switch {
		case snap.Unfinished:
			line += "  (" + i18n.T("cli.undo.snapshot_unfinished") + ")"
		case snap.Failed:
			line += "  (" + i18n.T("cli.undo.snapshot_failed") + ")"
		}

		fmt.Fprintln(a.out, line)
	}
}

func (a *App) undoListText(s session, o history.Overview, runs []history.Run) {
	if len(runs) == 0 {
		fmt.Fprintln(a.out, i18n.T("cli.undo.nothing"))
	} else {
		fmt.Fprintln(a.out, i18n.T("cli.undo.runs"))
		fmt.Fprintln(a.out)
		fmt.Fprintf(a.out, "%3s  %s  %s %s %s %s\n", "#", pad(i18n.T("cli.undo.col_when"), whenColumn),
			pad(i18n.T("cli.undo.col_module"), moduleColumn), pad(i18n.T("cli.undo.col_trashed"), trashedColumn),
			pad(i18n.T("cli.undo.col_in_trash"), inTrashColumn), i18n.T("cli.undo.col_run"))
	}

	for i, run := range runs {
		left, leftSize := run.InTrash()

		fmt.Fprintf(a.out, "%3d  %s  %s %s %s %s\n", i+1, pad(history.When(s.env, run.Time), whenColumn),
			pad(core.OneLine(run.Module()), moduleColumn),
			pad(i18n.N("flow.items", len(run.Entries))+", "+i18n.Bytes(run.Size()), trashedColumn),
			pad(i18n.N("flow.items", left)+", "+i18n.Bytes(leftSize), inTrashColumn), core.OneLine(run.ID))
	}

	if more := len(o.Runs) - len(runs); more > 0 {
		fmt.Fprintln(a.out, "\n"+i18n.N("cli.undo.older_not_shown", more))
	}

	if o.PermanentOnly > 0 {
		fmt.Fprintln(a.out, "\n"+i18n.N("cli.undo.permanent_only", o.PermanentOnly))
	}

	a.undoSnapshotsText(s, o.Snapshots)

	if o.Unread > 0 {
		fmt.Fprintln(a.out, "\n"+i18n.N("cli.undo.unread_lines", o.Unread))
	}

	if o.NoAccess() {
		fmt.Fprintln(a.out, "\n"+i18n.T("cli.undo.trash_unreadable", "hint", i18n.Text(core.FullDiskAccessHint)))
	}

	if len(runs) > 0 {
		fmt.Fprintln(a.out, "\n"+i18n.T("cli.undo.how"))
	}
}

// The columns of the list of runs.
const (
	whenColumn    = 19
	moduleColumn  = 10
	trashedColumn = 18
	inTrashColumn = 20
	undoColumn    = 15
)

// undoLine prints one line about an entry: what happens, its size,
// the path, and a remark.
func (a *App) undoLine(what, size, path, note string) {
	if note != "" {
		note = "  [" + note + "]"
	}

	fmt.Fprintf(a.out, "%s %s  %s%s\n", pad(what, undoColumn), padLeft(size, sizeColumn), path, note)
}

// undoText restores a choice with the plan, the question and the
// outcome printed as text.
func (a *App) undoText(ctx context.Context, s session, opts undoOptions, chosen choice) error {
	offered, rest := split(chosen.entries)

	if chosen.run != nil {
		fmt.Fprintln(a.out, i18n.T("cli.undo.run_of", "when", history.When(s.env, chosen.run.Time),
			"module", core.OneLine(chosen.run.Module()), "run", core.OneLine(chosen.run.ID))+"\n")
	}

	plan := chosen.overview.Plan(s.engine, offered, opts.keepBoth)
	a.undoPlan(s, plan, opts.keepBoth)

	// Without --keep-both, a terminal is asked about the entries whose
	// place is taken.
	if taken := occupied(plan.Checks); taken > 0 && !opts.keepBoth && !opts.dryRun && !opts.yes && a.interactive() {
		fmt.Fprint(a.out, "\n"+i18n.N("cli.undo.occupied_question", taken)+" ")

		if yes(ctx, opts.in) {
			fmt.Fprintln(a.out)

			plan = chosen.overview.Plan(s.engine, offered, true)
			a.undoPlan(s, plan, true)
		}
	}

	a.undoRest(s, rest, chosen.removed)

	accepted, size := acceptedRestores(plan.Checks)
	summary := i18n.T("cli.clean.summary", "items", i18n.N("flow.items", len(accepted)), "size", i18n.Bytes(size))

	switch {
	case len(accepted) == 0:
		fmt.Fprintln(a.out)

		return nothingToRestore(s, plan, rest)
	case opts.dryRun:
		fmt.Fprintln(a.out, "\n"+i18n.T("cli.undo.dry_run", "summary", summary))

		// A dry run ends the way the real run would.
		return namedNotRestored(s, chosen, plan, rest, nil)
	case !opts.yes:
		if !a.interactive() {
			fmt.Fprintln(a.out)

			return ErrUndoNeedYes
		}

		fmt.Fprint(a.out, "\n"+i18n.T("cli.undo.question", "summary", summary)+" ")

		if !yes(ctx, opts.in) {
			if ctx.Err() != nil {
				fmt.Fprintln(a.out)

				return fmt.Errorf("%w: interrupted", ErrUndoDeclined)
			}

			return ErrUndoDeclined
		}
	}

	return a.undoAndJudge(ctx, s, chosen, plan, rest, accepted)
}

// undoAndJudge restores the accepted items and says how the command
// ends. What was restored is restored; a named path that is not among
// it is what the command has to say first.
func (a *App) undoAndJudge(
	ctx context.Context, s session, chosen choice, plan history.Plan, rest []history.Entry,
	accepted []safedelete.RestoreItem,
) error {
	ran, err := a.undoRun(ctx, s, plan, accepted)
	if ran == nil {
		return err // nothing could be attempted
	}

	if named := namedNotRestored(s, chosen, plan, rest, ran); named != nil {
		return named
	}

	return err
}

// nothingToRestore is ErrNothingToRestore with the reason, when there
// is one for an entry that was asked for: a command that names one
// entry and cannot put it back says why where a script reads it.
func nothingToRestore(s session, plan history.Plan, rest []history.Entry) error {
	for i, c := range plan.Checks {
		if c.Err != nil && !plan.Entries[i].Pulled {
			return fmt.Errorf("%w: %s: %s", ErrNothingToRestore, s.shown(c.Item.Entry.Path), why(c.Err))
		}
	}

	if len(rest) > 0 {
		return fmt.Errorf("%w: %s: %s", ErrNothingToRestore, s.shown(rest[0].Path), core.OneLine(rest[0].Reason()))
	}

	return ErrNothingToRestore
}

// undoRan is what a restore did: which entries are back, and for the
// others what the engine said.
type undoRan struct {
	back map[string]bool
	why  map[string]string
}

// namedNotRestored is the error of a command that named its entries by
// path when one of them is not back, with the entry and the reason:
// the plan left it in the Trash (its place is taken, its folder would
// have come back for it alone), it is no longer restorable (gone from
// the Trash, restored already), or the run passed it over. With ran
// nil it speaks for a plan, as a dry run does.
//
// A run that was chosen whole (--run, --last) is not held to this:
// there, what the plan leaves in the Trash is listed and is not a
// failure. A path that was named is a request for that entry.
func namedNotRestored(s session, chosen choice, plan history.Plan, rest []history.Entry, ran *undoRan) error {
	if !chosen.named {
		return nil
	}

	var missed []string

	for i, c := range plan.Checks {
		if plan.Entries[i].Pulled {
			continue // nobody named the folder
		}

		key := undoKey(c.Item.Entry)

		switch {
		case c.Err != nil:
			missed = append(missed, s.shown(c.Item.Entry.Path)+": "+why(c.Err))
		case ran != nil && !ran.back[key]:
			missed = append(missed, s.shown(c.Item.Entry.Path)+": "+cmp.Or(ran.why[key], "not restored"))
		}
	}

	for _, entry := range rest {
		missed = append(missed, s.shown(entry.Path)+": "+core.OneLine(entry.Reason()))
	}

	switch len(missed) {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("%w: %s", ErrNamedNotRestored, missed[0])
	default:
		return fmt.Errorf("%w: %s (and %d more, see above)", ErrNamedNotRestored, missed[0], len(missed)-1)
	}
}

// restoredAlone names the folders a restore brought back for an entry
// that then did not follow: the plan had both, the folder went first,
// and the entry was refused or was gone by the time its turn came.
// The plan never restores a folder for nothing; a run can end that
// way, and then it has not done what was asked.
func restoredAlone(s session, plan history.Plan, back map[string]bool) error {
	alone := plan.Alone(func(entry history.Entry) bool { return back[undoKey(entry.Trashed)] })
	if len(alone) == 0 {
		return nil
	}

	return fmt.Errorf("%w: %s was put back for an entry inside it, which then was not",
		ErrSomeNotRestored, s.shown(alone[0].Path))
}

// undoKey names an entry of the log.
func undoKey(entry safedelete.Trashed) string {
	return entry.Run + "/" + strconv.Itoa(entry.Seq)
}

// undoRest prints what is not offered: entries that cannot be put
// back, with the reason, and what the same run removed for good.
func (a *App) undoRest(s session, rest []history.Entry, removed []safedelete.Removed) {
	for _, entry := range rest {
		what, reason := i18n.T("cli.undo.not_restorable"), core.OneLine(entry.Why())

		switch {
		case entry.InTrash():
			what, reason = i18n.T("cli.undo.leave_in_trash"), why(entry.Check.Err)
		case entry.RestoredAs() != "":
			reason = i18n.T("cli.undo.restored_as", "reason", reason, "path", s.shown(entry.RestoredAs()))
		}

		a.undoLine(what, i18n.Bytes(entry.Size), s.shown(entry.Path), reason)
	}

	for _, gone := range removed {
		a.undoLine(i18n.T("cli.undo.not_restorable"), i18n.Bytes(gone.Size), s.shown(gone.Path),
			i18n.T("flow.fate_permanent"))
	}
}

// yes reads an answer from the terminal. An interruption while it
// waits (Ctrl-C) is a no, and so is every question after it.
func yes(ctx context.Context, in *bufio.Reader) bool {
	answer, _ := module.Answer(ctx, in)
	if ctx.Err() != nil {
		return false
	}

	answer = strings.ToLower(strings.TrimSpace(answer))

	return answer == "y" || answer == yesFlag.Name
}

// split separates the entries that can be offered from the rest.
func split(entries []history.Entry) ([]history.Entry, []history.Entry) {
	var offered, rest []history.Entry

	for _, entry := range entries {
		if entry.Restorable() {
			offered = append(offered, entry)
		} else {
			rest = append(rest, entry)
		}
	}

	return offered, rest
}

func occupied(checks []safedelete.RestoreCheck) int {
	n := 0

	for _, c := range checks {
		if errors.Is(c.Err, safedelete.ErrOccupied) {
			n++
		}
	}

	return n
}

func acceptedRestores(checks []safedelete.RestoreCheck) ([]safedelete.RestoreItem, int64) {
	var (
		items []safedelete.RestoreItem
		size  int64
	)

	for _, c := range checks {
		if c.Err == nil {
			items = append(items, c.Item)
			size += c.Item.Entry.Size
		}
	}

	return items, size
}

// undoPlan prints what a restore would do with each entry.
// The lines come in the order the restore works in.
func (a *App) undoPlan(s session, plan history.Plan, keepBoth bool) {
	made := make(map[string]bool)

	for i, c := range plan.Checks {
		entry := c.Item.Entry
		size := i18n.Bytes(entry.Size)
		restore := i18n.T("cli.undo.would_restore")

		switch {
		case c.Err == nil && c.Dest != entry.Path:
			a.undoLine(restore, size, s.shown(c.Dest), i18n.T("cli.undo.is_taken", "path", s.shown(entry.Path)))
		case c.Err == nil && plan.Entries[i].Pulled:
			a.undoLine(restore, size, s.shown(entry.Path), i18n.T("cli.undo.pulled"))
		case c.Err == nil:
			a.undoLine(restore, size, s.shown(entry.Path), "")
		case errors.Is(c.Err, safedelete.ErrOccupied) && !keepBoth:
			a.undoLine(i18n.T("cli.undo.leave_in_trash"), size, s.shown(entry.Path),
				i18n.T("cli.undo.keep_both_hint", "reason", why(c.Err)))
		default:
			a.undoLine(i18n.T("cli.undo.leave_in_trash"), size, s.shown(entry.Path), why(c.Err))
		}

		for _, dir := range c.Create {
			if c.Err == nil && !made[dir] {
				made[dir] = true

				a.undoLine(i18n.T("cli.undo.would_create"), "", s.shown(dir), i18n.T("cli.undo.folder_gone"))
			}
		}
	}
}

// undoRun restores the accepted items of a plan and prints each
// outcome. It returns what it did, or nothing when nothing could be
// attempted.
func (a *App) undoRun(
	ctx context.Context, s session, plan history.Plan, items []safedelete.RestoreItem,
) (*undoRan, error) {
	fmt.Fprintln(a.out)

	var (
		size             int64
		done, bad, extra int
		ran              = &undoRan{back: make(map[string]bool, len(items)), why: make(map[string]string)}
	)

	results, err := s.engine.Restore(ctx, items, func(r safedelete.RestoreResult) {
		entry := r.Item.Entry

		for _, dir := range r.Created {
			extra++

			a.undoLine(i18n.T("cli.undo.created"), "", s.shown(dir), "")
		}

		switch r.Outcome {
		case safedelete.RestoreDone:
			done++
			size += entry.Size
			ran.back[undoKey(entry)] = true

			a.undoLine(restoreWord(r.Outcome), i18n.Bytes(entry.Size), s.shown(r.Dest), "")

			return
		case safedelete.RestoreFailed, safedelete.RestoreRefused:
			bad++
		case safedelete.RestoreSkipped, safedelete.RestoreCanceled:
		}

		ran.why[undoKey(entry)] = why(r.Err)

		a.undoLine(restoreWord(r.Outcome), i18n.Bytes(entry.Size), s.shown(entry.Path), why(r.Err))
	})
	if err != nil {
		return nil, err
	}

	fmt.Fprint(a.out, "\n"+i18n.N("cli.undo.restored", done, "size", i18n.Bytes(size)))

	if extra > 0 {
		fmt.Fprint(a.out, " "+i18n.N("cli.undo.folders_made", extra))
	}

	fmt.Fprintln(a.out, " "+i18n.T("cli.undo.log", "log", s.shown(safedelete.LogPath(s.env))))

	if n := history.Forgotten(results); n > 0 {
		fmt.Fprintln(a.out, "\n"+i18n.N("undo.simulators.back", n))
	}

	if bad > 0 {
		return ran, fmt.Errorf("%w: %d", ErrSomeNotRestored, bad)
	}

	return ran, restoredAlone(s, plan, ran.back)
}

// undoEntryJSON is one trashed entry in the JSON output of undo.
type undoEntryJSON struct {
	Run       string    `json:"run"`
	Seq       int       `json:"seq"`
	Time      time.Time `json:"time"`
	Module    string    `json:"module"`
	Rule      string    `json:"rule"`
	Path      string    `json:"path"`
	TrashPath string    `json:"trash_path"`
	Size      int64     `json:"size"`
	// State is where the entry stands: in_trash, occupied, blocked,
	// gone, replaced, not_mounted, restored, superseded or unknown.
	State      string `json:"state"`
	Restorable bool   `json:"restorable"`
	Reason     string `json:"reason,omitempty"`
	// Unfinished is set when the run that moved the entry was cut
	// short: the log has where the entry was going, not the outcome.
	Unfinished bool `json:"unfinished,omitempty"`
	// PulledIn is set in a plan on a folder that was not asked for:
	// an entry that was asked for was inside it, the folder is in the
	// Trash too, and it is restored first.
	PulledIn bool `json:"pulled_in,omitempty"`
	// RestoreTo and Create are set for an entry a restore would take,
	// or took: the path it gets and the folders made for it.
	RestoreTo string   `json:"restore_to,omitempty"`
	Create    []string `json:"create,omitempty"`
	// Result and Error are set after a restore.
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// removedJSON is an entry that went for good.
type removedJSON struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// undoRunJSON is one run in the JSON list of undo.
type undoRunJSON struct {
	Run         string          `json:"run"`
	Time        time.Time       `json:"time"`
	Modules     []string        `json:"modules"`
	Trashed     int             `json:"trashed"`
	TrashedSize int64           `json:"trashed_size"`
	InTrash     int             `json:"in_trash"`
	InTrashSize int64           `json:"in_trash_size"`
	Entries     []undoEntryJSON `json:"entries"`
	// RemovedPermanently lists what the same run removed for good:
	// not restorable.
	RemovedPermanently []removedJSON `json:"removed_permanently,omitempty"`
}

// undoListJSON is the JSON output of undo without a choice.
type undoListJSON struct {
	Runs []undoRunJSON `json:"runs"`
	// OlderRuns counts the runs the list leaves out without --all.
	OlderRuns         int `json:"older_runs"`
	PermanentOnlyRuns int `json:"permanent_only_runs"`
	// SnapshotsRemoved lists the local snapshots runs removed: for
	// good, never restorable.
	SnapshotsRemoved []snapshotJSON `json:"snapshots_removed"`
	UnreadLines      int            `json:"unread_lines"`
	Log              string         `json:"log"`
}

// snapshotJSON is a local snapshot a run removed for good.
type snapshotJSON struct {
	Run     string    `json:"run"`
	Seq     int       `json:"seq"`
	Time    time.Time `json:"time"`
	Module  string    `json:"module"`
	Name    string    `json:"name"`
	Volume  string    `json:"volume"`
	Command []string  `json:"command"`
	// Restorable is always false: a snapshot does not go to the Trash.
	Restorable bool `json:"restorable"`
	// Unfinished: the log has the line written before the command and
	// no outcome; Failed: the command did not end well. Either way it
	// may or may not be gone.
	Unfinished bool `json:"unfinished"`
	Failed     bool `json:"failed"`
}

// undoResultJSON is the JSON output of undo with a choice.
type undoResultJSON struct {
	DryRun  bool            `json:"dry_run"`
	Entries []undoEntryJSON `json:"entries"`
	// RemovedPermanently lists what the chosen run removed for good.
	RemovedPermanently []removedJSON `json:"removed_permanently,omitempty"`
	// Restored counts what was put back, or would be in a dry run.
	Restored     int    `json:"restored"`
	RestoredSize int64  `json:"restored_size"`
	Log          string `json:"log"`
}

func entryJSON(entry history.Entry) undoEntryJSON {
	return undoEntryJSON{
		Run: entry.Run, Seq: entry.Seq, Time: entry.Time, Module: entry.Module, Rule: entry.Rule,
		Path: entry.Path, TrashPath: entry.TrashPath, Size: entry.Size,
		State: string(entry.State()), Restorable: entry.Restorable(), Reason: entry.Reason(),
		Unfinished: entry.Unfinished, PulledIn: entry.Pulled,
	}
}

func removedListJSON(removed []safedelete.Removed) []removedJSON {
	out := make([]removedJSON, 0, len(removed))
	for _, gone := range removed {
		out = append(out, removedJSON{Path: gone.Path, Size: gone.Size})
	}

	return out
}

func (a *App) undoListJSON(s session, o history.Overview, runs []history.Run) error {
	out := undoListJSON{
		Runs: make([]undoRunJSON, 0, len(runs)), OlderRuns: len(o.Runs) - len(runs),
		PermanentOnlyRuns: o.PermanentOnly, UnreadLines: o.Unread, Log: safedelete.LogPath(s.env),
		SnapshotsRemoved: make([]snapshotJSON, 0, len(o.Snapshots)),
	}

	for _, snap := range o.Snapshots {
		out.SnapshotsRemoved = append(out.SnapshotsRemoved, snapshotJSON{
			Run: snap.Run, Seq: snap.Seq, Time: snap.Time, Module: snap.Module, Name: snap.Name,
			Volume: snap.Volume, Command: snap.Command, Unfinished: snap.Unfinished, Failed: snap.Failed,
		})
	}

	for _, run := range runs {
		left, leftSize := run.InTrash()

		item := undoRunJSON{
			Run: run.ID, Time: run.Time, Modules: run.Modules,
			Trashed: len(run.Entries), TrashedSize: run.Size(), InTrash: left, InTrashSize: leftSize,
			Entries: make([]undoEntryJSON, 0, len(run.Entries)), RemovedPermanently: removedListJSON(run.Removed),
		}

		for _, entry := range run.Entries {
			item.Entries = append(item.Entries, entryJSON(entry))
		}

		out.Runs = append(out.Runs, item)
	}

	return a.encode(out)
}

func (a *App) encode(v any) error {
	enc := json.NewEncoder(a.raw)
	enc.SetIndent("", "  ")

	return enc.Encode(v)
}

// undoJSON restores a choice, or plans it in a dry run, and prints
// one JSON document. There is nobody to ask: without --dry-run it
// needs --yes.
func (a *App) undoJSON(ctx context.Context, s session, opts undoOptions, chosen choice) error {
	if !opts.dryRun && !opts.yes {
		return ErrUndoNeedYes
	}

	offered, rest := split(chosen.entries)
	plan := chosen.overview.Plan(s.engine, offered, opts.keepBoth)

	out := undoResultJSON{
		DryRun: opts.dryRun, Entries: make([]undoEntryJSON, 0, len(chosen.entries)),
		RemovedPermanently: removedListJSON(chosen.removed), Log: safedelete.LogPath(s.env),
	}

	// The entries the plan accepts, by their place in the output.
	var (
		items []safedelete.RestoreItem
		at    []int
	)

	for i, c := range plan.Checks {
		entry := entryJSON(plan.Entries[i])

		if c.Err == nil {
			entry.RestoreTo, entry.Create = c.Dest, c.Create
			items = append(items, c.Item)
			at = append(at, len(out.Entries))
		} else {
			entry.Reason = safedelete.Explain(c.Err)
		}

		out.Entries = append(out.Entries, entry)
	}

	for _, entry := range rest {
		out.Entries = append(out.Entries, entryJSON(entry))
	}

	bad, err := a.undoFill(ctx, s, opts, items, at, &out)
	if err != nil {
		return err
	}

	err = a.encode(out)

	switch {
	case err != nil:
		return err
	case len(items) == 0:
		return nothingToRestore(s, plan, rest)
	case opts.dryRun:
		// A dry run ends the way the real run would.
		return namedNotRestored(s, chosen, plan, rest, nil)
	}

	return undoVerdict(s, chosen, plan, rest, ranAsPrinted(items, at, out), bad)
}

// ranAsPrinted reads what a restore did from the outcomes written
// into the JSON output: the entries of the items, by their place.
func ranAsPrinted(items []safedelete.RestoreItem, at []int, out undoResultJSON) *undoRan {
	ran := &undoRan{back: make(map[string]bool, len(items)), why: make(map[string]string)}

	for i, it := range items {
		entry := out.Entries[at[i]]

		ran.back[undoKey(it.Entry)] = entry.Result == string(safedelete.RestoreDone)
		ran.why[undoKey(it.Entry)] = core.OneLine(entry.Error)
	}

	return ran
}

// undoVerdict says how a restore that printed JSON ends. A named path
// that is not back is what the command has to say first; then what
// failed, then a folder that came back for nothing.
func undoVerdict(s session, chosen choice, plan history.Plan, rest []history.Entry, ran *undoRan, bad int) error {
	if named := namedNotRestored(s, chosen, plan, rest, ran); named != nil {
		return named
	}

	if bad > 0 {
		return fmt.Errorf("%w: %d", ErrSomeNotRestored, bad)
	}

	return restoredAlone(s, plan, ran.back)
}

// undoFill runs the restore, unless this is a dry run, and writes the
// outcome of each item into its entry. It returns how many failed.
func (a *App) undoFill(
	ctx context.Context, s session, opts undoOptions, items []safedelete.RestoreItem, at []int, out *undoResultJSON,
) (int, error) {
	if opts.dryRun {
		for _, it := range items {
			out.Restored++
			out.RestoredSize += it.Entry.Size
		}

		return 0, nil
	}

	if len(items) == 0 {
		return 0, nil
	}

	results, err := s.engine.Restore(ctx, items, nil)
	if err != nil {
		return 0, err
	}

	bad := 0

	for i, r := range results {
		entry := &out.Entries[at[i]]
		entry.Result = string(r.Outcome)
		entry.RestoreTo, entry.Create = r.Dest, r.Created

		if r.Err != nil {
			entry.Error = safedelete.Explain(r.Err)
		}

		switch r.Outcome {
		case safedelete.RestoreDone:
			out.Restored++
			out.RestoredSize += r.Item.Entry.Size
		case safedelete.RestoreFailed, safedelete.RestoreRefused:
			bad++
		case safedelete.RestoreSkipped, safedelete.RestoreCanceled:
		}
	}

	return bad, nil
}
