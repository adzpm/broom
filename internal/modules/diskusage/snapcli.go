package diskusage

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// Errors of 'broom clean --module diskusage --snapshot <date>'.
var (
	// ErrSnapshotNeedYes: the command would have to ask and cannot.
	ErrSnapshotNeedYes = errors.New("nothing was removed: pass --yes to remove without a terminal to confirm in")
	// ErrSnapshotDeclined: the user answered no.
	ErrSnapshotDeclined = errors.New("nothing was removed")
	// ErrSnapshotsRefused: a snapshot named cannot go, so none goes.
	ErrSnapshotsRefused = errors.New("nothing was removed: a snapshot named with --snapshot was refused, " +
		"see the reason above")
	// ErrSnapshotsFailed: not every snapshot named was removed.
	ErrSnapshotsFailed = errors.New("not every snapshot could be removed")
	// errNoSuchDate: no Time Machine snapshot of that date is listed.
	errNoSuchDate = errors.New("no local Time Machine snapshot of this date is listed, " +
		"see 'broom scan --module diskusage'")
	// ErrSnapshotsUnchecked: whether a snapshot whose command ran is gone
	// could not be checked.
	ErrSnapshotsUnchecked = errors.New("whether every snapshot was removed could not be checked")
	// errLogOpen: the removal log cannot be opened, so nothing runs.
	errLogOpen = errors.New("nothing was removed: the removal log could not be opened")
)

// wordColumn is the width of the word before a command or a date in
// the text output, as the startup module prints its commands.
const wordColumn = 12

// RemoveSnapshots removes the local Time Machine snapshots named by
// their date, all of them or none: every date must be exactly the form
// tmutil takes, name a Time Machine snapshot that is listed, the only
// one of its moment on every mounted disk, and pass the same checks as
// on the page of a volume. --dry-run lists the same and changes
// nothing; without a terminal, --yes is needed.
func (Module) RemoveSnapshots(ctx context.Context, req module.SnapshotRequest) error {
	return removeSnapshots(ctx, newSnapshotWork(req.Env, req.Config), req)
}

func removeSnapshots(ctx context.Context, w snapshotWork, req module.SnapshotRequest) error {
	out := core.TextWriter(req.Out)

	if req.Env.Sandboxed {
		fmt.Fprintln(out, i18n.T("diskusage.snap_sandbox"))
	}

	plans := w.planDates(ctx, req.Dates)
	todo := acceptedSnaps(plans)

	printSnapWarning(out, len(todo), w.noTimeMachineDisk(ctx))
	printPlans(out, plans)

	summary := i18n.N("diskusage.snap_count", len(todo))

	switch {
	case len(todo) < len(plans):
		fmt.Fprintln(out)

		return ErrSnapshotsRefused
	case req.DryRun:
		fmt.Fprintln(out, "\n"+i18n.T("diskusage.cli_dry_run", "summary", summary))

		return nil
	case !req.Yes:
		err := askSnapshots(ctx, req, out, summary)
		if err != nil {
			return err
		}
	}

	journal, err := safedelete.OpenStateLog(req.Env)
	if err != nil {
		return fmt.Errorf("%w: %w", errLogOpen, err)
	}

	defer func() { _ = journal.Close() }()

	fmt.Fprintln(out)

	return printOutcome(out, req, executeSaid(ctx, w, todo, journal, out))
}

// interrupts delivers the signals that would stop broom while commands
// run: a variable for tests.
var interrupts = announceInterrupts

// announced are the signals on which the command line says again that
// the command that runs is let finish: the ones that end broom.
var announced = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

func announceInterrupts() (<-chan os.Signal, func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, announced...)

	return ch, func() { signal.Stop(ch) }
}

// executeSaid runs the commands and says what the wait is: before each
// command that it runs and is let finish, and again each time a signal
// asks to stop, instead of nothing.
func executeSaid(ctx context.Context, w snapshotWork, todo []SnapPlan, journal Journal, out io.Writer) SnapOutcome {
	var mu sync.Mutex

	say := func(text string) {
		mu.Lock()
		defer mu.Unlock()

		fmt.Fprintln(out, text)
	}

	signals, stop := interrupts()
	defer stop()

	done := make(chan struct{})
	defer close(done)

	go func() {
		for {
			select {
			case <-done:
				return
			case <-signals:
				say(i18n.T("diskusage.cli_let_finish"))
			}
		}
	}()

	w.starting = func(p SnapPlan) {
		say(i18n.T("diskusage.cli_running", "command", core.OneLine(p.String())))
	}

	outcome := w.Execute(ctx, todo, journal, nil)

	say("")

	return outcome
}

// printOutcome says what became of each snapshot, the free space
// before and after, and where the log is; it fails when one was not
// removed.
func printOutcome(out io.Writer, req module.SnapshotRequest, outcome SnapOutcome) error {
	for _, r := range outcome.Results {
		printResult(out, r)
	}

	c := countResults(outcome)

	fmt.Fprintln(out)

	if c.partly {
		fmt.Fprintln(out, i18n.T("diskusage.snap_partly"))
	}

	for _, line := range freeLines(outcome) {
		fmt.Fprintln(out, line)
	}

	fmt.Fprintln(out, i18n.T("diskusage.cli_done", "done", capitalFirst(c.sentence()),
		"log", core.Visible(req.Env.Tilde(safedelete.LogPath(req.Env)))))

	switch {
	case c.failed > 0:
		return fmt.Errorf("%w: %d", ErrSnapshotsFailed, c.failed)
	case c.unchecked > 0:
		return fmt.Errorf("%w: %d", ErrSnapshotsUnchecked, c.unchecked)
	default:
		return nil
	}
}

// resultCount counts what became of the snapshots of a removal, by the
// list read afterwards: removed is what it no longer has, unchecked
// what it could not tell, failed the rest. partly tells that one went
// before another was refused, or not run.
type resultCount struct {
	removed, unchecked, failed int
	partly                     bool
}

func countResults(o SnapOutcome) resultCount {
	var (
		c      resultCount
		notRun bool
	)

	for _, r := range o.Results {
		switch {
		case snapRemoved(r):
			c.removed++
		case r.Ran && !r.GoneKnown:
			c.unchecked++
		default:
			c.failed++
			notRun = notRun || !r.Ran
		}
	}

	c.partly = c.removed > 0 && notRun

	return c
}

// capitalFirst puts the first letter of a sentence in capitals, the
// way the language in force does.
func capitalFirst(text string) string {
	for i, r := range text {
		if i == 0 {
			size := utf8.RuneLen(r)

			return i18n.Upper(i18n.Lang(), text[:size]) + text[size:]
		}
	}

	return text
}

// planDates finds the snapshot each date names, on every mounted disk,
// and plans its removal. A date names one snapshot or none: a date of
// the wrong form, of no snapshot, or of a moment more than one disk
// has, is refused with the reason. A date named twice is planned once.
func (w snapshotWork) planDates(ctx context.Context, dates []string) []SnapPlan {
	sv := w.look(ctx)

	var (
		plans []SnapPlan
		seen  = make(map[string]bool)
	)

	for _, date := range dates {
		if seen[date] {
			continue
		}

		seen[date] = true

		p := SnapPlan{Date: date, Snapshot: Snapshot{Name: date}}

		var found []Snapshot

		for _, s := range sv.all {
			if TimeMachineDate(s) == date {
				found = append(found, s)
			}
		}

		switch {
		case !tmDate(date):
			p.Refused = errBadDate
		case sv.listErr != nil:
			p.Refused = fmt.Errorf("%w: %w", errNotListed, sv.listErr)
		case len(found) == 0:
			p.Refused = errNoSuchDate
		case len(found) > 1:
			p.Snapshot = found[0]
			p.Refused = fmt.Errorf("%w: %s", errSameDate, core.OneLine(found[1].Volume))
		default:
			p.Snapshot = found[0]
			p.Refused = w.check(p.Snapshot, sv)
		}

		if p.Refused == nil {
			p.Command = deleteCommand(date)
		}

		plans = append(plans, p)
	}

	return plans
}

// printSnapWarning says what removing a snapshot costs, and what is
// known of a backup elsewhere.
func printSnapWarning(out io.Writer, n int, noDisk bool) {
	for _, line := range snapWarning(n, noDisk) {
		fmt.Fprintln(out, line)
	}

	fmt.Fprintln(out)
}

// snapWarning is what every confirmation of a removal of snapshots
// says, in plain words: it is for good, and what broom established of
// a backup elsewhere, which is at most that no Time Machine disk is
// set up.
func snapWarning(n int, noDisk bool) []string {
	backup := i18n.T("diskusage.snap_backup_unchecked")
	if noDisk {
		backup = i18n.T("diskusage.snap_backup_none")
	}

	return []string{i18n.N("diskusage.snap_warning", max(n, 1)), backup}
}

// printPlans lists each snapshot with the exact command that removes
// it, or with the reason it stays.
func printPlans(out io.Writer, plans []SnapPlan) {
	for _, p := range plans {
		if p.Refused != nil {
			fmt.Fprintf(out, "%s %s: %s\n", ui.PadRight(i18n.T("cli.clean.leave_alone"), wordColumn),
				core.Visible(p.Date), core.OneLine(i18n.Text(p.Refused.Error())))

			continue
		}

		fmt.Fprintln(out, snapLabel(p.Snapshot))
		fmt.Fprintf(out, "  %s %s\n", ui.PadRight(i18n.T("startup.would_run"), wordColumn), core.OneLine(p.String()))
	}
}

// snapLabel names a snapshot: when it was taken, its name, and the
// volume it is on.
func snapLabel(s Snapshot) string {
	return snapshotDate(s) + "  " + core.Visible(s.Name) + "  " +
		i18n.T("diskusage.snap_on", "volume", core.Visible(s.Volume))
}

// askSnapshots gets a yes from the terminal, or explains why it cannot.
// An interruption while it waits (Ctrl-C) is a no.
func askSnapshots(ctx context.Context, req module.SnapshotRequest, out io.Writer, summary string) error {
	if req.Interactive == nil || !req.Interactive() {
		fmt.Fprintln(out)

		return ErrSnapshotNeedYes
	}

	fmt.Fprint(out, "\n"+i18n.T("diskusage.cli_question", "summary", summary)+" ")

	answer, err := module.Answer(ctx, bufio.NewReader(req.In))

	switch {
	case ctx.Err() != nil:
		fmt.Fprintln(out)

		return fmt.Errorf("%w: interrupted", ErrSnapshotDeclined)
	case err != nil && !errors.Is(err, io.EOF):
		return err
	}

	if module.Yes(answer) {
		return nil
	}

	return ErrSnapshotDeclined
}

// printResult says what became of one snapshot: the command that ran,
// and whether the list read afterwards still has it.
func printResult(out io.Writer, r SnapResult) {
	fmt.Fprintln(out, snapLabel(r.Plan.Snapshot))

	if r.Ran {
		fmt.Fprintf(out, "  %s %s\n", ui.PadRight(i18n.Text("ran"), wordColumn), core.OneLine(r.Plan.String()))
	}

	word, text := resultWords(r)
	fmt.Fprintf(out, "  %s %s\n", ui.PadRight(word, wordColumn), core.OneLine(text))
}

// resultWords are the word of the first column and the sentence after
// it for a result. What became of a snapshot whose command ran is what
// the list read afterwards says, whatever tmutil answered: a tmutil
// stopped half way has usually removed it. An outcome that could not be
// written to the log is said too.
func resultWords(r SnapResult) (string, string) {
	word, text := resultCore(r)

	if r.LogErr != nil {
		text += " · " + i18n.Text(errNotRecorded.Error())
	}

	return word, text
}

func resultCore(r SnapResult) (string, string) {
	said := ""
	if r.Err != nil {
		said = " · " + i18n.Text(r.Err.Error())
	}

	why := r.Unchecked
	if why == nil {
		why = errNotListed
	}

	switch {
	case !r.Ran:
		return i18n.T("cli.clean.leave_alone"), strings.TrimPrefix(said, " · ")
	case r.GoneKnown && r.Gone:
		return i18n.T("cli.outcome.removed"), i18n.T("diskusage.snap_gone") + said
	case !r.GoneKnown:
		return i18n.T("diskusage.snap_word_unchecked"), i18n.T("diskusage.snap_maybe", "why", i18n.Text(why.Error())) + said
	case r.Err != nil:
		return i18n.T("cli.outcome.failed"), i18n.Text(r.Err.Error()) + " · " + i18n.T("diskusage.snap_listed")
	default:
		return i18n.T("cli.outcome.failed"), i18n.T("diskusage.snap_still_listed")
	}
}

// snapRemoved reports whether a snapshot is gone: its command ran and
// the list read afterwards no longer has it. One whose list could not
// be read again is not counted, as removed or as kept.
func snapRemoved(r SnapResult) bool {
	return r.Ran && r.GoneKnown && r.Gone
}

// sentence sums up a removal from all three counts: what was removed,
// what could not be checked, and what was not removed. With one that
// could not be checked, it never says that none was removed: nobody
// established that.
func (c resultCount) sentence() string {
	if c.unchecked == 0 {
		return snapDone(c.removed)
	}

	parts := make([]string, 0, 3) //nolint:mnd // the three counts

	if c.removed > 0 {
		parts = append(parts, i18n.N("diskusage.snap_done", c.removed))
	}

	parts = append(parts, i18n.N("diskusage.snap_unchecked_count", c.unchecked))

	if c.failed > 0 {
		parts = append(parts, i18n.N("diskusage.snap_kept_count", c.failed))
	}

	return strings.Join(parts, "; ")
}

// snapDone says how many snapshots were removed.
func snapDone(n int) string {
	if n == 0 {
		return i18n.T("diskusage.snap_none_removed")
	}

	return i18n.N("diskusage.snap_done", n)
}

// freeLines say what the free space of each volume a command ran on
// was before and after, as statfs measured it, or that it was not
// measured. They never say what a snapshot freed: macOS does not tell,
// and the difference counts whatever else wrote meanwhile.
func freeLines(o SnapOutcome) []string {
	ran := make(map[string]bool)

	for _, r := range o.Results {
		if r.Ran {
			ran[r.Plan.Snapshot.Volume] = true
		}
	}

	var lines []string

	for _, v := range o.Free {
		if ran[v.Volume] && v.Measured {
			lines = append(lines, i18n.T("diskusage.snap_free", "volume", core.Visible(v.Volume),
				"before", i18n.Bytes(v.Before), "after", i18n.Bytes(v.After)))
		}
	}

	if len(lines) == 0 {
		return []string{i18n.T("diskusage.snap_free_unknown")}
	}

	return lines
}
