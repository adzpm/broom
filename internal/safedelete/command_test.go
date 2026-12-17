package safedelete

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// recorder is a program that keeps a record of what it was asked to
// run, and of what the removal log held at that moment.
type recorder struct {
	mu      sync.Mutex
	ran     [][]string
	logSeen []string // the last event in the log when each command ran
	fail    error
	logPath string
	// failAt fails only the command that holds this word.
	failAt string
	report core.Ran
}

func (r *recorder) run(_ context.Context, argv []string) (core.Ran, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.ran = append(r.ran, argv)

	events := lineEvents(r.logPath)
	if len(events) > 0 {
		r.logSeen = append(r.logSeen, events[len(events)-1])
	}

	if r.failAt != "" && slices.Contains(argv, r.failAt) {
		return core.Ran{}, r.fail
	}

	if r.failAt != "" {
		return r.report, nil
	}

	return r.report, r.fail
}

// lineEvents lists the events of the log in order.
func lineEvents(path string) []string {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}

	defer file.Close()

	var events []string

	sc := bufio.NewScanner(file)
	for sc.Scan() {
		var rec LogRecord
		if json.Unmarshal(sc.Bytes(), &rec) == nil {
			events = append(events, rec.Event)
		}
	}

	return events
}

func stateLines(t *testing.T, path string) []LogRecord {
	t.Helper()

	file, err := os.Open(path)
	require.NoError(t, err)

	defer file.Close()

	var records []LogRecord

	sc := bufio.NewScanner(file)
	for sc.Scan() {
		var rec LogRecord

		require.NoError(t, json.Unmarshal(sc.Bytes(), &rec))

		if rec.Event == EventStateStart || rec.Event == EventStateDone {
			records = append(records, rec)
		}
	}

	return records
}

// Errors the stand-ins give.
var (
	errUsed   = errors.New("a container uses this image now")
	errDocker = errors.New("docker exited with status 1: conflict")
	errBooted = errors.New("the device is booted now")
	errSimctl = errors.New("simctl failed with status 148: Invalid device")
)

func commandItem(rec *recorder, check func(context.Context, core.Finding) error) Item {
	rule := core.Rule{
		ID: "test-images", Disposal: core.DisposalCommand,
		Command: &core.Command{
			Action: "image rm",
			Argv:   func(f core.Finding) [][]string { return [][]string{{"docker", "image", "rm", f.Name}} },
			Check:  check,
			Run:    rec.run,
		},
	}

	return Item{Rule: rule, Finding: core.Finding{
		Module: "test", RuleID: rule.ID, Path: "docker:image/sha256:abc", Name: "sha256:abc", Size: 1 << 20,
		Risk: core.RiskSafe, Disposal: core.DisposalCommand,
	}}
}

// What another program removes runs through the log: a line before
// the command and one after, with the exact command, and nothing of
// the disk is touched.
func TestACommandRunsBetweenItsLines(t *testing.T) {
	f := newFixture(t)
	rec := &recorder{logPath: LogPath(f.env)}
	it := commandItem(rec, nil)

	checks := f.engine.Plan([]Item{it})
	require.NoError(t, checks[0].Err)
	assert.Empty(t, rec.ran, "a plan runs nothing")
	assert.Equal(t, [][]string{{"docker", "image", "rm", "sha256:abc"}}, Commands(it))

	results := f.run(it)

	assert.Equal(t, OutcomeRemoved, results[0].Outcome)
	assert.Equal(t, int64(1<<20), results[0].Freed)
	require.Equal(t, [][]string{{"docker", "image", "rm", "sha256:abc"}}, rec.ran)
	assert.Equal(t, []string{EventStateStart}, rec.logSeen, "the line before was written when it ran")

	lines := stateLines(t, LogPath(f.env))
	require.Len(t, lines, 2)
	assert.Equal(t, EventStateStart, lines[0].Event)
	assert.Equal(t, EventStateDone, lines[1].Event)
	assert.Equal(t, StateApplied, lines[1].Result)
	assert.Equal(t, []string{"docker", "image", "rm", "sha256:abc"}, lines[1].Command)
	assert.Equal(t, "image rm", lines[1].Action)
	assert.Equal(t, "docker:image/sha256:abc", lines[1].Target)
	assert.Equal(t, lines[0].Run, lines[1].Run)

	assert.NotContains(t, lineEvents(LogPath(f.env)), EventDone, "no removal line: no file went")

	logged, err := ReadHistory(f.env)
	require.NoError(t, err)
	assert.Empty(t, logged.Runs, "undo has nothing to offer")
}

// The rule's check looks once more right before the command; what it
// refuses runs nothing and writes nothing.
func TestACommandTheCheckRefusesDoesNotRun(t *testing.T) {
	f := newFixture(t)
	rec := &recorder{logPath: LogPath(f.env)}
	used := errUsed
	calls := 0

	it := commandItem(rec, func(context.Context, core.Finding) error {
		calls++
		if calls > 1 {
			return used // fine at the confirmation, used by the time it runs
		}

		return nil
	})

	require.NoError(t, f.engine.Plan([]Item{it})[0].Err)

	results := f.run(it)

	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrGuard)
	require.ErrorIs(t, results[0].Err, used)
	assert.Empty(t, rec.ran)
	assert.Empty(t, stateLines(t, LogPath(f.env)))
}

func TestACommandThatFailsIsLoggedAsFailed(t *testing.T) {
	f := newFixture(t)
	rec := &recorder{logPath: LogPath(f.env), fail: errDocker}

	results := f.run(commandItem(rec, nil))

	assert.Equal(t, OutcomeFailed, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrCommand)
	assert.Zero(t, results[0].Freed)

	lines := stateLines(t, LogPath(f.env))
	require.Len(t, lines, 2)
	assert.Equal(t, StateFailed, lines[1].Result)
	assert.Contains(t, lines[1].Error, "conflict")
}

// What cannot be recorded does not run.
func TestACommandWhoseStartCannotBeLoggedDoesNotRun(t *testing.T) {
	f := newFixture(t)
	rec := &recorder{logPath: LogPath(f.env)}
	items := []Item{commandItem(rec, nil), commandItem(rec, nil)}

	file := &failingLog{failAfter: 0}
	results := f.engine.execute(context.Background(), items, nil, &removalLog{file: file, run: "test"})

	require.ErrorIs(t, results[0].Err, ErrLog)
	assert.Equal(t, OutcomeFailed, results[0].Outcome)
	assert.Equal(t, OutcomeCanceled, results[1].Outcome)
	assert.Empty(t, rec.ran)
}

// A finding the engine must never take for a command: on disk, listed
// only, under a rule of another disposal, or without a command.
func TestWhatIsNotACommandIsRefused(t *testing.T) {
	f := newFixture(t)
	rec := &recorder{logPath: LogPath(f.env)}

	listed := commandItem(rec, nil)
	listed.Finding.Stays = "shown only"

	noCommand := commandItem(rec, nil)
	noCommand.Rule.Command = nil

	onDiskRule := commandItem(rec, nil)
	onDiskRule.Rule.Disposal = core.DisposalPermanent

	admin := commandItem(rec, nil)
	admin.Rule.RequiresAdmin = true

	// A rule of commands does not make an entry on disk one: the
	// finding asks for permanent removal, the rule says command.
	cache := filepath.Join(f.root, "cache")
	envtest.Write(t, filepath.Join(cache, "blob"), 4096)

	onDisk := f.itemFor(listed.Rule, cache, core.DisposalPermanent)

	for name, c := range map[string]struct {
		it   Item
		want error
	}{
		"listed only":          {listed, ErrNoCommand},
		"no command":           {noCommand, ErrNoCommand},
		"rule removes on disk": {onDiskRule, ErrBadDisposal},
		"needs admin":          {admin, ErrRequiresAdmin},
		"an entry on disk":     {onDisk, ErrBadDisposal},
		"a finding of no name": {func() Item {
			it := commandItem(rec, nil)
			it.Finding.Path = ""

			return it
		}(), ErrNotClean},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, f.engine.Plan([]Item{c.it})[0].Err, c.want)

			results := f.run(c.it)
			assert.Equal(t, OutcomeRefused, results[0].Outcome)
			require.ErrorIs(t, results[0].Err, c.want)
		})
	}

	assert.Empty(t, rec.ran)
	assert.DirExists(t, cache)
}

// thenFixture is a folder that goes to the Trash with a command after
// it, as a simulator device does.
func thenFixture(t *testing.T, fail error) (*fixture, *recorder, Item, string) {
	t.Helper()

	f := newFixture(t)
	envtest.Mkdir(t, f.env.HomePath(".Trash"))

	rec := &recorder{logPath: LogPath(f.env), fail: fail}
	devices := f.env.HomePath("Library", "Developer", "CoreSimulator", "Devices")
	device := filepath.Join(devices, "8E5A0D27-4F91-4C6B-A3D2-6B9C1E7F5A03")
	envtest.Write(t, filepath.Join(device, "data", "blob"), 4096)

	rule := core.Rule{
		ID: "test-devices", Disposal: core.DisposalTrash, Risk: core.RiskCaution,
		Roots: []core.Root{{Path: devices, Entries: []string{"????????-????-????-????-????????????"}}},
		Then: &core.Command{
			Action: "simctl delete",
			Argv: func(f core.Finding) [][]string {
				return [][]string{{"xcrun", "simctl", "delete", filepath.Base(f.Path)}}
			},
			Run: rec.run,
		},
	}

	return f, rec, f.itemFor(rule, device, core.DisposalTrash), device
}

// The command after a move runs once the move is done and logged, and
// never before.
func TestTheCommandAfterAMoveRunsOnceTheMoveIsLogged(t *testing.T) {
	f, rec, it, device := thenFixture(t, nil)

	assert.Equal(t, [][]string{{"xcrun", "simctl", "delete", "8E5A0D27-4F91-4C6B-A3D2-6B9C1E7F5A03"}}, Commands(it))
	require.NoError(t, f.engine.Plan([]Item{it})[0].Err)

	results := f.run(it)

	assert.Equal(t, OutcomeTrashed, results[0].Outcome)
	require.NoError(t, results[0].Then)
	assert.NoDirExists(t, device)
	assert.DirExists(t, results[0].TrashPath)

	require.Len(t, rec.ran, 1)
	assert.Equal(t, []string{EventStateStart}, rec.logSeen)
	assert.Equal(t, []string{EventStart, EventDone, EventStateStart, EventStateDone}, lineEvents(LogPath(f.env)),
		"moved and logged, then the command between its own lines")

	// And undo has the device to put back.
	logged, err := ReadHistory(f.env)
	require.NoError(t, err)
	require.Len(t, logged.Runs, 1)
}

// What stands at the entry's place right before the command keeps the
// command from running: it must never find the entry still there.
func TestTheCommandAfterAMoveDoesNotRunWhileTheEntryIsThere(t *testing.T) {
	f, rec, it, device := thenFixture(t, nil)

	it.Rule.Then.Check = func(context.Context, core.Finding) error {
		envtest.Mkdir(t, device) // something stands at the place again

		return nil
	}

	results := f.run(it)

	assert.Equal(t, OutcomeTrashed, results[0].Outcome, "the move stands")
	require.ErrorIs(t, results[0].Then, ErrStillThere)
	assert.Empty(t, rec.ran)
	assert.Empty(t, stateLines(t, LogPath(f.env)))
}

func TestTheCommandAfterAMoveDoesNotRunWhenTheMoveDidNot(t *testing.T) {
	f, rec, it, device := thenFixture(t, nil)

	it.Rule.Guard = func(context.Context, core.Finding) error { return errBooted }

	results := f.run(it)

	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	require.NoError(t, results[0].Then)
	assert.DirExists(t, device)
	assert.Empty(t, rec.ran)
}

func TestAFailingCommandAfterAMoveLeavesTheEntryInTheTrash(t *testing.T) {
	f, rec, it, device := thenFixture(t, errSimctl)

	results := f.run(it)

	assert.Equal(t, OutcomeTrashed, results[0].Outcome)
	require.ErrorIs(t, results[0].Then, ErrCommand)
	assert.NoDirExists(t, device)
	assert.DirExists(t, results[0].TrashPath)
	require.Len(t, rec.ran, 1)

	lines := stateLines(t, LogPath(f.env))
	require.Len(t, lines, 2)
	assert.Equal(t, StateFailed, lines[1].Result)
	assert.Contains(t, lines[1].Error, "Invalid device")
}

func TestTheCommandAfterAMoveIsNotRunWhenItsStartCannotBeLogged(t *testing.T) {
	f, rec, it, device := thenFixture(t, nil)

	// The move's two lines are written; the command's first is not.
	file := &failingLog{failAfter: 2}
	results := f.engine.execute(context.Background(), []Item{it}, nil, &removalLog{file: file, run: "test"})

	assert.Equal(t, OutcomeTrashed, results[0].Outcome)
	require.ErrorIs(t, results[0].Then, ErrLog)
	assert.NoDirExists(t, device)
	assert.Empty(t, rec.ran)
}

// An entry of several commands (an image of several tags, one a tag)
// runs them in order, each between its lines, and stops at the first
// that fails: which ran is said.
func TestAnEntryOfSeveralCommandsStopsAtTheFirstThatFails(t *testing.T) {
	f := newFixture(t)
	rec := &recorder{logPath: LogPath(f.env), fail: errDocker, failAt: "a:two"}
	it := commandItem(rec, nil)
	it.Rule.Command.Argv = func(core.Finding) [][]string {
		return [][]string{{"docker", "image", "rm", "a:one"}, {"docker", "image", "rm", "a:two"},
			{"docker", "image", "rm", "a:three"}}
	}

	results := f.run(it)

	assert.Equal(t, OutcomeFailed, results[0].Outcome)

	partly, ok := errors.AsType[*PartlyError](results[0].Err)
	require.True(t, ok, "%v", results[0].Err)
	assert.Equal(t, [][]string{{"docker", "image", "rm", "a:one"}}, partly.Ran)
	assert.Equal(t, []string{"docker", "image", "rm", "a:two"}, partly.Failed)
	require.ErrorIs(t, results[0].Err, ErrCommand)
	assert.Len(t, rec.ran, 2, "the third did not run")

	lines := stateLines(t, LogPath(f.env))
	require.Len(t, lines, 4)
	assert.Equal(t, StateApplied, lines[1].Result)
	assert.Equal(t, StateFailed, lines[3].Result)
}

// A command that may take more once others took something is sent
// again, only where it left something it named, until a pass takes
// nothing; every send is logged between its own two lines.
func TestACommandThatLeftSomethingIsSentAgainWhileAPassTakesSomething(t *testing.T) {
	f := newFixture(t)

	// The first command leaves one thing on its first send and takes it
	// on its second; the second takes all it names at once.
	sends := map[string]int{}
	it := commandItem(&recorder{logPath: LogPath(f.env)}, nil)
	it.Rule.Command.Repeat = true
	it.Rule.Command.Argv = func(core.Finding) [][]string { return [][]string{{"prune", "a"}, {"prune", "b"}} }
	it.Rule.Command.Run = func(_ context.Context, argv []string) (core.Ran, error) {
		sends[argv[1]]++

		switch {
		case argv[1] == "a" && sends["a"] == 1:
			return core.Ran{Went: 2, Kept: 1, Freed: 20, Reported: true}, nil
		case argv[1] == "a" && sends["a"] == 2:
			return core.Ran{Went: 1, Kept: 2, Freed: 10, Reported: true}, nil
		case argv[1] == "a":
			return core.Ran{Kept: 3, Reported: true}, nil
		default:
			return core.Ran{Went: 4, Freed: 40, Reported: true}, nil
		}
	}

	results := f.run(it)

	require.Equal(t, OutcomeRemoved, results[0].Outcome, "%v", results[0].Err)
	assert.Equal(t, int64(70), results[0].Freed, "what the program said it freed, every time")
	assert.Equal(t, map[string]int{"a": 3, "b": 1}, sends, "a again while it took something, and b once")
	assert.Len(t, stateLines(t, LogPath(f.env)), 8, "four sends, each between its two lines")
}

// What a command says is not the last word: what is still there of an
// entry once its commands ran makes it a failure, with what stayed and
// why, and an entry that freed nothing the program said frees nothing.
func TestWhatIsLeftAfterTheCommandsIsWhatIsReported(t *testing.T) {
	f := newFixture(t)
	it := commandItem(&recorder{logPath: LogPath(f.env)}, nil)
	it.Rule.Command.Verify = func(context.Context, core.Finding) ([]core.Stayed, error) {
		return []core.Stayed{{Name: "sha256:abc", Reason: "the image is still there, under a:new"}}, nil
	}

	results := f.run(it)

	assert.Equal(t, OutcomeFailed, results[0].Outcome)
	assert.Zero(t, results[0].Freed)
	assert.Zero(t, results[0].Entries)
	assert.Equal(t, []Left{{Path: "sha256:abc", Reason: "the image is still there, under a:new"}}, results[0].Left)

	stayed, ok := errors.AsType[*StayedError](results[0].Err)
	require.True(t, ok, "%v", results[0].Err)
	assert.Equal(t, 1, stayed.Count)
	require.ErrorIs(t, results[0].Err, ErrStayed)

	// When what is left cannot be read, the entry is not said to be
	// removed either.
	it.Rule.Command.Verify = func(context.Context, core.Finding) ([]core.Stayed, error) { return nil, errDocker }
	results = f.run(it)
	assert.Equal(t, OutcomeFailed, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrStayed)
}

// A program that did more than it was asked (core.ErrStopRun) gets
// nothing more in that run: the entries after it are not handed to it,
// nor to anything else.
func TestAProgramThatDidMoreThanAskedStopsTheRun(t *testing.T) {
	f := newFixture(t)
	ran := 0
	it := commandItem(&recorder{logPath: LogPath(f.env)}, nil)
	it.Rule.Command.Run = func(context.Context, []string) (core.Ran, error) {
		ran++

		return core.Ran{}, fmt.Errorf("the daemon removed records it was not asked to: %w", core.ErrStopRun)
	}

	second := it
	second.Finding.Path, second.Finding.Name = "docker:image/sha256:def", "sha256:def"

	results := f.run(it, second)

	assert.Equal(t, OutcomeFailed, results[0].Outcome)
	assert.Equal(t, OutcomeCanceled, results[1].Outcome, "nothing more is sent")
	require.ErrorIs(t, results[1].Err, core.ErrStopRun)
	assert.Equal(t, 1, ran)
}

// A part of several commands is counted against all of them, those
// that never ran included.
func TestAPartOfTheCommandsIsCountedAgainstAllOfThem(t *testing.T) {
	f := newFixture(t)
	rec := &recorder{logPath: LogPath(f.env), fail: errDocker, failAt: "b"}
	it := commandItem(rec, nil)
	it.Rule.Command.Argv = func(core.Finding) [][]string {
		return [][]string{{"rm", "a"}, {"rm", "b"}, {"rm", "c"}, {"rm", "d"}}
	}

	results := f.run(it)

	partly, ok := errors.AsType[*PartlyError](results[0].Err)
	require.True(t, ok, "%v", results[0].Err)
	assert.Equal(t, 4, partly.Total)
	assert.Contains(t, partly.Error(), "1 of 4 commands ran")
}

// What the program says it freed is what is reported, not what the
// scan measured.
func TestWhatTheProgramSaysItFreedIsReported(t *testing.T) {
	f := newFixture(t)
	rec := &recorder{logPath: LogPath(f.env), report: core.Ran{Freed: 123, Reported: true}}

	results := f.run(commandItem(rec, nil))

	assert.Equal(t, OutcomeRemoved, results[0].Outcome)
	assert.Equal(t, int64(123), results[0].Freed)
}

// The check of the command after a move is asked: when it refuses, the
// command does not run, and the entry stays in the Trash.
func TestTheCheckOfTheCommandAfterAMoveIsAsked(t *testing.T) {
	f, rec, it, device := thenFixture(t, nil)
	it.Rule.Then.Check = func(context.Context, core.Finding) error { return errBooted }

	results := f.run(it)

	assert.Equal(t, OutcomeTrashed, results[0].Outcome)
	require.ErrorIs(t, results[0].Then, errBooted)
	assert.NoDirExists(t, device)
	assert.Empty(t, rec.ran)
	assert.Empty(t, stateLines(t, LogPath(f.env)))
}

// When the run stops at an item, nothing of it runs, the command after
// a move of an earlier item included.
func TestNoCommandRunsOnceTheRunStopped(t *testing.T) {
	f, rec, it, device := thenFixture(t, nil)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	results, err := f.engine.Execute(ctx, []Item{it}, nil)
	require.NoError(t, err)

	assert.Equal(t, OutcomeCanceled, results[0].Outcome)
	assert.DirExists(t, device)
	assert.Empty(t, rec.ran)
}
