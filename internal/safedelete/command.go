package safedelete

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/adzpm/broom/internal/core"
)

// Reasons the engine leaves an entry alone that another program would
// remove by its own command (core.DisposalCommand), or does not run
// the command that follows a move to the Trash (core.Rule.Then).
// Compare with errors.Is.
var (
	// ErrNoCommand: the rule only lists its entries. Nothing removes
	// them: broom shows what they hold and how to remove them by hand.
	ErrNoCommand = errors.New("broom only lists this entry and does not remove it")
	// ErrCommand: the command ran and reported failure, or could not
	// run. The wrapping error says how.
	ErrCommand = errors.New("the command failed")
	// ErrStillThere: the entry is still at its place after its move to
	// the Trash, so the command that follows the move did not run.
	ErrStillThere = errors.New("the entry is still in its place, so the command after the move did not run")
)

// isCommand reports whether an item is removed by a command of another
// program rather than by the engine on disk: its finding or its rule
// says so. Either is enough to keep the engine's hands off the disk.
func isCommand(it Item) bool {
	return it.Finding.Disposal == core.DisposalCommand || it.Rule.Disposal == core.DisposalCommand
}

// Commands returns the commands an item runs, in order, exactly as
// they run: the commands that remove an entry of another program, or
// the one that follows a move to the Trash. A confirmation shows
// them; an item that runs no command has none.
func Commands(it Item) [][]string {
	switch {
	case isCommand(it) && it.Rule.Command != nil && it.Rule.Command.Argv != nil:
		return it.Rule.Command.Argv(it.Finding)
	case !isCommand(it) && it.Rule.Then != nil && it.Rule.Then.Argv != nil:
		return it.Rule.Then.Argv(it.Finding)
	default:
		return nil
	}
}

// checkCommand validates an item that commands remove. It changes
// nothing: the rule's own check only reads. A dry run asks it too, so
// that what the confirmation lists is what still stands now.
func checkCommand(ctx context.Context, it Item) (*core.Command, [][]string, error) {
	f, rule := it.Finding, it.Rule

	switch {
	case rule.Disposal == core.DisposalNone, f.Disposal == core.DisposalNone:
		// A rule that only lists lets nothing go: this comes first.
		return nil, nil, ErrBadDisposal
	case f.Path == "" || len(f.Path) > maxCommandPath:
		return nil, nil, ErrNotClean
	case rule.RequiresAdmin:
		return nil, nil, ErrRequiresAdmin
	case f.Disposal != core.DisposalCommand || rule.Disposal != core.DisposalCommand:
		// A command is never the way for an entry on disk, nor for one
		// whose rule says otherwise.
		return nil, nil, ErrBadDisposal
	case f.Stays != "", rule.Command == nil:
		return nil, nil, ErrNoCommand
	case rule.Command.Argv == nil || rule.Command.Run == nil:
		return nil, nil, ErrNoCommand
	}

	argvs := rule.Command.Argv(f)
	if len(argvs) == 0 || slices.ContainsFunc(argvs, func(argv []string) bool { return len(argv) == 0 }) {
		return nil, nil, ErrNoCommand
	}

	if rule.Command.Check != nil {
		err := rule.Command.Check(ctx, f)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %w", ErrGuard, err)
		}
	}

	return rule.Command, argvs, nil
}

// maxCommandPath bounds the name a finding of another program has for
// broom: far longer than any identifier of Docker or simctl.
const maxCommandPath = 1024

// PartlyError says that only some of the commands of an entry ran: the
// first ones did, and then one failed, and the rest did not run.
type PartlyError struct {
	// Ran are the commands that ran, Failed the one that failed.
	Ran    [][]string
	Failed []string
	// Total is how many commands the entry has, those that never ran
	// included.
	Total int
	Err   error
}

func (e *PartlyError) Error() string {
	return fmt.Sprintf("only part of it went: %d of %d commands ran, then this one failed: %s: %v",
		len(e.Ran), e.Total, core.CommandLine(e.Failed), e.Err)
}

// ErrStayed says that the commands of an entry ran, and some of it is
// still there: Result.Left says what, and why.
var ErrStayed = errors.New("only part of it went")

// StayedError says what of an entry is still there after its commands
// ran: how many of its parts, and the first of them, with why.
type StayedError struct {
	Count int
	First core.Stayed
}

func (e *StayedError) Error() string {
	return fmt.Sprintf("%v: %d still there, %s: %s", ErrStayed, e.Count, e.First.Name, e.First.Reason)
}

func (e *StayedError) Unwrap() error { return ErrStayed }

// maxPasses bounds how often the commands of an entry are sent again
// (core.Command.Repeat): each pass that goes on took something.
const maxPasses = 64

func (e *PartlyError) Unwrap() error { return e.Err }

// command runs the commands that remove an item, each between a line
// in the log before and a line after, and stops at the first that
// fails. A command whose start cannot be recorded does not run. An
// item that is refused runs nothing and gets no line: nothing changed.
func (e *Engine) command(ctx context.Context, it Item, log *removalLog, seq int) Result {
	res := Result{Item: it}

	cmd, argvs, err := checkCommand(ctx, it)
	if err != nil {
		res.Err = err
		res.Outcome = OutcomeRefused

		if ctx.Err() != nil {
			res.Outcome = OutcomeCanceled
		}

		return res
	}

	freed, reported, err := e.passes(ctx, it, cmd, argvs, log, seq)
	if err != nil {
		res.Outcome, res.Err, res.Freed = OutcomeFailed, err, freed

		return res
	}

	res.Outcome = OutcomeRemoved
	res.Entries = 1
	res.Freed = it.Finding.Size

	// What the program says it freed stands over what the scan summed.
	if reported {
		res.Freed = freed
	}

	return e.verify(ctx, res, cmd, reported)
}

// passes runs the commands of an item in order, and, when the command
// says it may take more then (core.Command.Repeat), again those that
// left something they named, while a pass takes something. It stops at
// the first command that fails.
func (e *Engine) passes(
	ctx context.Context, it Item, cmd *core.Command, argvs [][]string, log *removalLog, seq int,
) (int64, bool, error) {
	var (
		freed    int64
		reported bool
		sent     int
	)

	pending := argvs

	for pass := 0; pass < maxPasses && len(pending) > 0; pass++ {
		var (
			went  int
			again [][]string
		)

		for _, argv := range pending {
			ran, err := e.runOne(ctx, it, cmd, argv, log, seq)
			freed += ran.Freed
			reported = reported || ran.Reported
			went += ran.Went

			if err != nil {
				if sent > 0 && !errors.Is(err, ErrLog) {
					err = &PartlyError{Ran: argvs[:min(sent, len(argvs))], Failed: argv, Total: len(argvs), Err: err}
				}

				return freed, reported, err
			}

			sent++

			if ran.Kept > 0 {
				again = append(again, argv)
			}
		}

		// A stopped run sends nothing more: what went, went.
		if !cmd.Repeat || went == 0 || ctx.Err() != nil {
			break
		}

		pending = again
	}

	return freed, reported, nil //nolint:nilerr // a stopped run is not a failure of the commands that ran
}

// verify looks, once the commands of an item ran, at what is still
// there of it (core.Command.Verify), and reports that: an entry still
// there in part is not removed. What a program said it freed stays
// reported; without such a word, what stayed freed nothing.
func (e *Engine) verify(ctx context.Context, res Result, cmd *core.Command, reported bool) Result {
	if cmd.Verify == nil {
		return res
	}

	stayed, err := cmd.Verify(ctx, res.Item.Finding)
	if err != nil {
		res.Outcome, res.Entries = OutcomeFailed, 0
		res.Err = fmt.Errorf("%w: what is left could not be read: %w", ErrStayed, err)

		if !reported {
			res.Freed = 0
		}

		return res
	}

	if len(stayed) == 0 {
		return res
	}

	res.Outcome, res.Entries = OutcomeFailed, 0
	res.Err = &StayedError{Count: len(stayed), First: stayed[0]}

	if !reported {
		res.Freed = 0
	}

	for i, s := range stayed {
		if i == maxNamed {
			res.LeftMore = len(stayed) - maxNamed

			break
		}

		res.Left = append(res.Left, Left{Path: s.Name, Reason: s.Reason})
	}

	return res
}

// runOne runs one command of an item between its two lines.
func (e *Engine) runOne(
	ctx context.Context, it Item, cmd *core.Command, argv []string, log *removalLog, seq int,
) (core.Ran, error) {
	change := commandChange(it, cmd, argv)

	err := log.writeLine(stateRecord(e, log, EventStateStart, seq, change, nil))
	if err != nil {
		return core.Ran{}, err
	}

	// A command that has started is let finish: stopping the run stops
	// what comes after it.
	ran, failure := cmd.Run(context.WithoutCancel(ctx), argv)
	if failure != nil {
		failure = fmt.Errorf("%w: %w", ErrCommand, failure)
	}

	err = log.writeLine(stateRecord(e, log, EventStateDone, seq, change, failure))

	// The command ran; that its end could not be recorded stops the
	// run, and says so.
	return ran, errors.Join(failure, err)
}

// then runs the command that follows a move to the Trash, once the
// move is done and logged. It runs only when the entry is really gone
// from its place: a command that makes another program forget an
// entry must never find the entry still there. Its failure does not
// undo the move.
func (e *Engine) then(ctx context.Context, it Item, log *removalLog, seq int) error {
	cmd := it.Rule.Then
	if cmd == nil || cmd.Argv == nil || cmd.Run == nil {
		return nil
	}

	argvs := cmd.Argv(it.Finding)
	if len(argvs) == 0 {
		return nil
	}

	if cmd.Check != nil {
		err := cmd.Check(ctx, it.Finding)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrGuard, err)
		}
	}

	// The last look, right before the command: whatever stands at the
	// entry's place now, the command does not run.
	_, err := os.Lstat(it.Finding.Path)
	if !errors.Is(err, os.ErrNotExist) {
		return ErrStillThere
	}

	for _, argv := range argvs {
		_, err := e.runOne(ctx, it, cmd, argv, log, seq)
		if err != nil {
			return err
		}
	}

	return nil
}

func commandChange(it Item, cmd *core.Command, argv []string) StateChange {
	return StateChange{
		Module:  it.Finding.Module,
		Action:  cmd.Action,
		Target:  it.Finding.Path,
		Command: argv,
	}
}

// stateRecord is a state line of the run of an Execute: the same run
// and number as the item it is about.
func stateRecord(e *Engine, log *removalLog, event string, seq int, change StateChange, failure error) stateLine {
	line := stateLine{
		Version: LogVersion,
		Time:    e.env.Now().UTC().Format(stateTimeLayout),
		Event:   event,
		Run:     log.run,
		Seq:     seq,
		Module:  change.Module,
		Action:  change.Action,
		Target:  change.Target,
		Path:    change.Path,
		Command: change.Command,
	}

	if event == EventStateDone {
		line.Result = StateApplied

		if failure != nil {
			line.Result = StateFailed
			line.Error = failure.Error()
		}
	}

	return line
}
