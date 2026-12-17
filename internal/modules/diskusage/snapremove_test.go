package diskusage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
)

// The names macOS gives the snapshots the tests are about.
const (
	tmOld    = "com.apple.TimeMachine.2026-12-14-100512.local"
	tmNew    = "com.apple.TimeMachine.2026-12-14-110508.local"
	dateOld  = "2026-12-14-100512"
	dateNew  = "2026-12-14-110508"
	sealed   = "com.apple.os.update-5EAEB3CC027918533FF72C50AB959F1FB19B7F17D4D1B9C09329E5C04E193F54"
	update   = "com.apple.os.update-MSUPrepareUpdate"
	external = "/Volumes/Backup"
)

// fakeMac is tmutil, diskutil and the table of mounts of a Mac, in
// memory: the snapshots of each volume, what Time Machine is doing,
// and what tmutil was asked to remove.
type fakeMac struct {
	mu sync.Mutex

	// volumes are the snapshots of each mounted volume, by name and
	// UUID.
	volumes map[string][][2]string
	// listFail makes listing a volume fail.
	listFail map[string]error
	status   string
	statErr  error
	dests    string
	destErr  error
	mounts   []Mount
	mountErr error

	// asked are the dates tmutil was asked to remove; answer, when set,
	// is what it answers instead of removing.
	asked  []string
	answer func(date string) (Output, error)
}

func newFakeMac() *fakeMac {
	return &fakeMac{
		volumes: map[string][][2]string{
			systemMount: {{sealed, "UUID-SEALED"}},
			dataMount:   {{tmOld, "UUID-OLD"}, {tmNew, "UUID-NEW"}},
		},
		listFail: map[string]error{},
		status:   statusPlist(false),
		mounts: []Mount{
			{On: systemMount, From: "/dev/disk3s1s1", Type: apfsType},
			{On: dataMount, From: "/dev/disk3s5", Type: apfsType},
			{On: "/Volumes/Stick", From: "/dev/disk9s1", Type: "msdos"},
		},
	}
}

func statusPlist(running bool) string {
	return `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>ClientID</key>` +
		`<string>com.apple.backupd</string><key>Percent</key><real>-1</real><key>Running</key><` +
		map[bool]string{true: "true", false: "false"}[running] + `/></dict></plist>`
}

func (f *fakeMac) Capacities(context.Context, string) ([]byte, error) {
	return nil, errNotInSandbox
}

func (f *fakeMac) Snapshots(_ context.Context, mount string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if err := f.listFail[mount]; err != nil {
		return nil, err
	}

	items := make([]string, 0, len(f.volumes[mount]))
	for _, s := range f.volumes[mount] {
		items = append(items, snapshotItem(s[0], s[1], true))
	}

	return []byte(listing(items...)), nil
}

func (f *fakeMac) BackupStatus(context.Context) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return []byte(f.status), f.statErr
}

func (f *fakeMac) Destinations(context.Context) ([]byte, error) {
	return []byte(f.dests), f.destErr
}

func (f *fakeMac) Mounts() ([]Mount, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.mounts), f.mountErr
}

// DeleteSnapshot is tmutil deletelocalsnapshots: every Time Machine
// snapshot of that date, on every volume.
func (f *fakeMac) DeleteSnapshot(_ context.Context, date string) (Output, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.asked = append(f.asked, date)

	if f.answer != nil {
		return f.answer(date)
	}

	for mount, list := range f.volumes {
		f.volumes[mount] = slices.DeleteFunc(list, func(s [2]string) bool {
			return s[0] == timeMachinePrefix+date+timeMachineSuffix
		})
	}

	return Output{Stdout: "Deleted local snapshot '" + date + "'\n"}, nil
}

// journal is the removal log in memory.
type journal struct {
	lines     []string
	failStart bool
	failDone  bool
}

var errFull = errors.New("no space left on device")

func (j *journal) Start(c safedelete.StateChange) (int, error) {
	if j.failStart {
		return 0, errFull
	}

	j.lines = append(j.lines, "start "+strings.Join(c.Command, " "))

	return len(j.lines), nil
}

func (j *journal) Done(_ int, c safedelete.StateChange, failure error) error {
	if j.failDone {
		return errFull
	}

	result := "applied"
	if failure != nil {
		result = "failed"
	}

	j.lines = append(j.lines, "done "+strings.Join(c.Command, " ")+" "+result)

	return nil
}

// workOn builds the removal over a fake Mac, in the time zone the
// names were written in.
func workOn(t *testing.T, mac *fakeMac, cfg config.Config, procs ...env.Proc) snapshotWork {
	t.Helper()

	return snapshotWork{
		env: envtest.New(t, procs...), cfg: cfg, tools: mac, watch: mac, remove: mac, loc: time.UTC,
		free: func(string) (int64, error) { return 163e9, nil },
	}
}

// snapshotsOfMac lists what the page of the data volume would show.
func snapshotsOfMac(t *testing.T, w snapshotWork) []Snapshot {
	t.Helper()

	sv := w.look(context.Background())
	require.NoError(t, sv.listErr)

	return sv.all
}

func named(t *testing.T, list []Snapshot, name string) Snapshot {
	t.Helper()

	for _, s := range list {
		if s.Name == name {
			return s
		}
	}

	t.Fatalf("no snapshot %s", name)

	return Snapshot{}
}

func TestASnapshotIsRemovedWithOneCommandByItsDateAndLoggedAroundIt(t *testing.T) {
	mac := newFakeMac()
	w := workOn(t, mac, config.Config{})
	old := named(t, snapshotsOfMac(t, w), tmOld)

	plans := w.Plan(context.Background(), []Snapshot{old})
	require.Len(t, plans, 1)
	require.NoError(t, plans[0].Refused)
	assert.Equal(t, []string{"tmutil", "deletelocalsnapshots", dateOld}, plans[0].Command)

	j := &journal{}
	out := w.Execute(context.Background(), plans, j, nil)

	require.Len(t, out.Results, 1)
	r := out.Results[0]
	require.NoError(t, r.Err)
	assert.True(t, r.Ran)
	assert.True(t, r.GoneKnown && r.Gone, "the list read afterwards no longer has it")
	assert.Equal(t, []string{dateOld}, mac.asked, "one command, by the date")
	assert.Equal(t, []string{
		"start tmutil deletelocalsnapshots " + dateOld,
		"done tmutil deletelocalsnapshots " + dateOld + " applied",
	}, j.lines, "logged before and after")
	require.Len(t, out.Free, 1)
	assert.True(t, out.Free[0].Measured)
	assert.Equal(t, dataMount, out.Free[0].Volume)

	// The other snapshot is still there.
	_, still := find(snapshotsOfMac(t, w), named(t, snapshotsOfMac(t, w), tmNew))
	assert.True(t, still)
}

func TestASnapshotThatDisappearedAfterTheConfirmationStaysAndNothingRuns(t *testing.T) {
	mac := newFakeMac()
	w := workOn(t, mac, config.Config{})
	old := named(t, snapshotsOfMac(t, w), tmOld)

	plans := w.Plan(context.Background(), []Snapshot{old})
	require.NoError(t, plans[0].Refused)

	// macOS purged it while the confirmation was on screen.
	mac.volumes[dataMount] = mac.volumes[dataMount][1:]

	j := &journal{}
	out := w.Execute(context.Background(), plans, j, nil)

	require.Len(t, out.Results, 1)
	require.ErrorIs(t, out.Results[0].Err, errSnapshotGone)
	assert.False(t, out.Results[0].Ran)
	assert.Empty(t, mac.asked, "tmutil was not asked")
	assert.Empty(t, j.lines, "nothing ran, nothing to log")
}

func TestASnapshotThatChangedAfterTheConfirmationStays(t *testing.T) {
	for name, change := range map[string]func(f *fakeMac){
		// Removed and taken again under the same name: another
		// snapshot, which the user did not see.
		"another snapshot of the same name": func(f *fakeMac) {
			f.volumes[dataMount][0][1] = "UUID-SOMETHING-ELSE"
		},
		// What is listed under the volume now is not Time Machine's.
		"listed as something else": func(f *fakeMac) {
			f.volumes[dataMount][0][0] = "com.apple.TimeMachine." + dateOld + ".local.copy"
		},
		"a backup started": func(f *fakeMac) { f.status = statusPlist(true) },
		"the status says nothing": func(f *fakeMac) {
			f.status = `<plist version="1.0"><dict><key>ClientID</key><string>x</string></dict></plist>`
		},
		"tmutil does not answer": func(f *fakeMac) { f.statErr = errKilled },
		"it was mounted by the Time Machine browser": func(f *fakeMac) {
			f.mounts = append(f.mounts, Mount{
				On:   "/Volumes/com.apple.TimeMachine.localsnapshots/Backups.backupdb/Mac/" + dateOld + "/Data",
				From: tmOld + "@/dev/disk3s5", Type: apfsType,
			})
		},
		"the mounts cannot be read": func(f *fakeMac) { f.mountErr = errKilled },
		"a volume does not answer":  func(f *fakeMac) { f.listFail[systemMount] = errKilled },
		"the same moment on another disk": func(f *fakeMac) {
			f.mounts = append(f.mounts, Mount{On: external, From: "/dev/disk5s1", Type: apfsType})
			f.volumes[external] = [][2]string{{tmOld, "UUID-EXTERNAL"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			mac := newFakeMac()
			w := workOn(t, mac, config.Config{})
			plans := w.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w), tmOld)})
			require.NoError(t, plans[0].Refused)

			change(mac)

			j := &journal{}
			out := w.Execute(context.Background(), plans, j, nil)

			require.Len(t, out.Results, 1)
			require.Error(t, out.Results[0].Err)
			assert.False(t, out.Results[0].Ran)
			assert.Empty(t, mac.asked, "in doubt, the snapshot stays: tmutil was not asked")
			assert.Empty(t, j.lines)
		})
	}
}

func TestOnlyTheExactNameOfTimeMachineIsEverOffered(t *testing.T) {
	near := []string{
		"com.apple.TimeMachine.2026-12-14-100512.5.local", // a fraction after the seconds
		"com.apple.TimeMachine.2026-12-14-100512.local ",  // a space after
		"com.apple.TimeMachine.2026-12-14-100512",         // no .local
		"com.apple.timemachine.2026-12-14-100512.local",   // another case
		"com.apple.TimeMachine.2026-13-14-100512.local",   // no thirteenth month
		"com.apple.TimeMachine.2026-12-14-10051.local",    // a digit short
		"com.apple.TimeMachine..local",                    // no date
		"com.apple.TimeMachine.2026-12-14-100512.local.x", // more after
		"xcom.apple.TimeMachine.2026-12-14-100512.local",  // more before
		"com.apple.TimeMachine.2026-12-14T10:05:12.local", // another form of date
		"com.apple.TimeMachine.+2026-12-14-100512.local",  // a sign
	}

	mac := newFakeMac()
	mac.volumes[dataMount] = nil

	for i, name := range near {
		mac.volumes[dataMount] = append(mac.volumes[dataMount], [2]string{name, "UUID-" + string(rune('A'+i))})
	}

	w := workOn(t, mac, config.Config{})
	listed := snapshotsOfMac(t, w)

	for _, s := range listed {
		assert.False(t, Removable(s), "%q is not offered", s.Name)
		assert.Empty(t, TimeMachineDate(s), "%q has no date tmutil is given", s.Name)
	}

	// Handed in anyway, as the interface would never do: refused.
	for _, p := range w.Plan(context.Background(), listed) {
		require.ErrorIs(t, p.Refused, errNotTimeMachine, "%q", p.Snapshot.Name)
		assert.Empty(t, p.Command)
	}

	// Nor can the command line name a date that is not exactly one.
	for _, date := range []string{
		"2026-12-14-100512.5", " 2026-12-14-100512", "2026-12-14-100512 ", "2026-12-14", "/System/Volumes/Data",
		"/", "-h", "2026-12-14T10:05:12", "+2026-12-14-100512", "2026-12-14-1005120", "",
	} {
		plans := w.planDates(context.Background(), []string{date})
		require.ErrorIs(t, plans[0].Refused, errBadDate, "%q", date)
	}

	assert.Empty(t, mac.asked)
}

func TestTheSealedSystemAndUpdatesAreOfferedByNoRoute(t *testing.T) {
	mac := newFakeMac()
	mac.volumes[dataMount] = append(mac.volumes[dataMount], [2]string{update, "UUID-UPDATE"},
		[2]string{"com.example.backup.nightly", "UUID-OTHER"})
	w := workOn(t, mac, config.Config{})
	listed := snapshotsOfMac(t, w)

	system := named(t, listed, sealed)
	assert.Equal(t, SnapshotSystem, system.Kind)

	others := []Snapshot{system, named(t, listed, update), named(t, listed, "com.example.backup.nightly")}

	// The page offers none of them.
	for _, s := range others {
		assert.False(t, Removable(s), s.Name)
	}

	s := &Screen{volKnown: true, vol: Volume{Type: apfsType, Mount: dataMount},
		space: Space{SnapshotsKnown: true, Snapshots: listed, OthersKnown: true}}
	for _, offered := range s.removable() {
		assert.Contains(t, []string{tmOld, tmNew}, offered.Name)
	}

	assert.Len(t, s.removable(), 2)

	// Handed to the plan: refused.
	for _, p := range w.Plan(context.Background(), others) {
		require.ErrorIs(t, p.Refused, errNotTimeMachine, p.Snapshot.Name)
	}

	// The command line names dates; these have none, and their names
	// are no date.
	for _, name := range []string{sealed, update, "5EAEB3CC027918533FF72C50AB959F1FB19B7F17D4D1B9C09329E5C04E193F54"} {
		require.ErrorIs(t, w.planDates(context.Background(), []string{name})[0].Refused, errBadDate)
	}

	// Execute refuses them too, if a plan with them ever reached it.
	forged := []SnapPlan{{Snapshot: system, Date: dateOld, Command: deleteCommand(dateOld)}}
	out := w.Execute(context.Background(), forged, &journal{}, nil)
	require.ErrorIs(t, out.Results[0].Err, errNotTimeMachine)

	assert.Empty(t, mac.asked, "tmutil was never asked")
}

func TestAFailingCommandIsReportedAndLoggedAsFailed(t *testing.T) {
	mac := newFakeMac()
	mac.answer = func(string) (Output, error) {
		return Output{Stderr: "Failed to delete local snapshot: \x1b[2Jpermission denied\n", Exit: 1}, nil
	}
	w := workOn(t, mac, config.Config{})

	plans := w.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w), tmOld)})
	j := &journal{}
	out := w.Execute(context.Background(), plans, j, nil)

	r := out.Results[0]
	require.ErrorIs(t, r.Err, errTmutilFailed)
	assert.True(t, r.Ran)
	assert.Contains(t, r.Err.Error(), "exit status 1")
	assert.NotContains(t, r.Err.Error(), "\x1b", "what tmutil said reaches nobody's terminal as it is")
	assert.True(t, r.GoneKnown)
	assert.False(t, r.Gone, "still listed")
	assert.False(t, snapRemoved(r))
	assert.Equal(t, "done tmutil deletelocalsnapshots "+dateOld+" failed", j.lines[1])

	// A command that does not answer: whether it removed anything is
	// not known, and the list read afterwards says.
	mac.answer = func(string) (Output, error) { return Output{}, errNoAnswer }
	plans = w.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w), tmOld)})
	out = w.Execute(context.Background(), plans, &journal{}, nil)
	require.ErrorIs(t, out.Results[0].Err, errNoAnswer)
	assert.False(t, out.Results[0].Gone)
}

func TestACommandThatCannotBeLoggedDoesNotRun(t *testing.T) {
	mac := newFakeMac()
	w := workOn(t, mac, config.Config{})
	listed := snapshotsOfMac(t, w)

	plans := w.Plan(context.Background(), []Snapshot{named(t, listed, tmOld), named(t, listed, tmNew)})
	j := &journal{failStart: true}
	out := w.Execute(context.Background(), plans, j, nil)

	require.Len(t, out.Results, 2)
	require.ErrorIs(t, out.Results[0].Err, errSnapshotLog)
	require.ErrorIs(t, out.Results[1].Err, errLogStopped, "nothing runs after a command that could not be logged")
	assert.False(t, out.Results[0].Ran || out.Results[1].Ran)
	assert.Empty(t, mac.asked)
	assert.Len(t, snapshotsOfMac(t, w), 3, "nothing was removed")

	// The outcome cannot be written: the command ran, it says so, and
	// nothing runs after it.
	j = &journal{failDone: true}
	out = w.Execute(context.Background(), plans, j, nil)
	require.ErrorIs(t, out.Results[0].LogErr, errFull)
	assert.True(t, out.Results[0].Ran)
	require.ErrorIs(t, out.Results[1].Err, errLogStopped)
	assert.Equal(t, []string{dateOld}, mac.asked)
}

func TestStoppingLetsTheCommandThatRunsFinishAndRunsNothingAfter(t *testing.T) {
	mac := newFakeMac()
	w := workOn(t, mac, config.Config{})
	listed := snapshotsOfMac(t, w)
	plans := w.Plan(context.Background(), []Snapshot{named(t, listed, tmOld), named(t, listed, tmNew)})

	ctx, cancel := context.WithCancel(context.Background())
	out := w.Execute(ctx, plans, &journal{}, func(done int, _ SnapPlan) {
		if done == 1 {
			cancel()
		}
	})

	require.NoError(t, out.Results[0].Err)
	require.ErrorIs(t, out.Results[1].Err, errStopped)
	assert.Equal(t, []string{dateOld}, mac.asked)
}

func TestARuleSwitchedOffRefusesEverywhere(t *testing.T) {
	mac := newFakeMac()
	off := config.Config{Rules: map[string]bool{RuleSnapshots: false}}
	w := workOn(t, mac, off)
	old := named(t, snapshotsOfMac(t, w), tmOld)

	plans := w.Plan(context.Background(), []Snapshot{old})
	require.ErrorIs(t, plans[0].Refused, errSnapshotRuleOff)
	assert.Equal(t, "the rule diskusage-snapshots is switched off in the broom configuration", plans[0].Refused.Error())

	// Switched off after the confirmation: the look before the command
	// asks again.
	on := workOn(t, mac, config.Config{})
	plans = on.Plan(context.Background(), []Snapshot{old})
	require.NoError(t, plans[0].Refused)

	w.tools, w.watch, w.remove = mac, mac, mac
	out := w.Execute(context.Background(), plans, &journal{}, nil)
	require.ErrorIs(t, out.Results[0].Err, errSnapshotRuleOff)

	// The command line.
	var buf bytes.Buffer

	err := removeSnapshots(context.Background(), w, module.SnapshotRequest{
		Env: w.env, Config: off, Dates: []string{dateOld}, Yes: true, Out: &buf,
	})
	require.ErrorIs(t, err, ErrSnapshotsRefused)
	assert.Contains(t, buf.String(), "the rule diskusage-snapshots is switched off in the broom configuration")

	// A configuration that could not be read in full keeps every
	// snapshot too: the switch may be in what was not read.
	degraded := config.Config{Problems: []config.Problem{{Protective: true, Err: errFull}}}
	w = workOn(t, mac, degraded)
	require.ErrorIs(t, w.Plan(context.Background(), []Snapshot{old})[0].Refused, errSnapshotConfig)

	assert.Empty(t, mac.asked)
}

func TestARestoreThatMayBeRunningKeepsEverySnapshot(t *testing.T) {
	for name, proc := range map[string]env.Proc{
		"tmutil restore": {PID: 1, Path: "/usr/bin/tmutil"},
		"the browser":    {PID: 2, Path: "/System/Applications/Time Machine.app/Contents/MacOS/Time Machine"},
		"by bundle":      {PID: 3, Path: "/x/y", BundleID: "com.apple.backup.launcher"},
		"Migration Assistant": {
			PID: 4, Path: "/System/Applications/Utilities/Migration Assistant.app/Contents/MacOS/Migration Assistant",
		},
	} {
		mac := newFakeMac()
		w := workOn(t, mac, config.Config{}, proc)
		p := w.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w), tmOld)})[0]
		require.ErrorIs(t, p.Refused, errRestoring, name)
	}

	// The list of programs cannot be read: in doubt, it stays.
	mac := newFakeMac()
	w := workOn(t, mac, config.Config{})
	w.env.Procs = failingProcs{}
	require.ErrorIs(t, w.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w), tmOld)})[0].Refused,
		errProcsUnknown)
}

type failingProcs struct{}

func (failingProcs) Processes(context.Context) ([]env.Proc, error) { return nil, errKilled }

func TestTheCommandLineTakesTheDatesNamedAllOrNone(t *testing.T) {
	run := func(t *testing.T, mac *fakeMac, req module.SnapshotRequest) (string, error) {
		t.Helper()

		w := workOn(t, mac, config.Config{})

		var buf bytes.Buffer

		req.ScanOptions = module.ScanOptions{Env: w.env}
		req.Out = &buf

		err := removeSnapshots(context.Background(), w, req)

		return buf.String(), err
	}

	t.Run("one date of no snapshot: nothing goes", func(t *testing.T) {
		mac := newFakeMac()
		out, err := run(t, mac, module.SnapshotRequest{Dates: []string{dateOld, "2026-12-01-000000"}, Yes: true})
		require.ErrorIs(t, err, ErrSnapshotsRefused)
		assert.Contains(t, out, "would run    tmutil deletelocalsnapshots "+dateOld)
		assert.Contains(t, out, "2026-12-01-000000: no local Time Machine snapshot of this date is listed")
		assert.Empty(t, mac.asked)
	})

	t.Run("a dry run shows the same list and changes nothing", func(t *testing.T) {
		mac := newFakeMac()
		dry, err := run(t, mac, module.SnapshotRequest{Dates: []string{dateOld, dateNew}, DryRun: true})
		require.NoError(t, err)
		assert.Contains(t, dry, "Dry run: 2 local snapshots would be removed for good. Nothing was changed.")
		assert.Empty(t, mac.asked)

		ran, err := run(t, mac, module.SnapshotRequest{Dates: []string{dateOld, dateNew}, Yes: true})
		require.NoError(t, err)

		words := func(out, word string) []string {
			var lines []string

			for line := range strings.Lines(out) {
				if rest, ok := strings.CutPrefix(strings.TrimSpace(line), word); ok {
					lines = append(lines, strings.TrimSpace(rest))
				}
			}

			return lines
		}
		assert.Equal(t, words(dry, "would run"), words(ran, "ran"), "what ran is what the dry run listed")
		assert.Equal(t, []string{dateOld, dateNew}, mac.asked)
		assert.Contains(t, ran, "2 local snapshots removed for good. Log:")
		assert.Contains(t, ran, "Free space on /System/Volumes/Data: 163 GB before, 163 GB after.")
	})

	t.Run("without a terminal it needs --yes", func(t *testing.T) {
		mac := newFakeMac()
		out, err := run(t, mac, module.SnapshotRequest{Dates: []string{dateOld}, Interactive: func() bool { return false }})
		require.ErrorIs(t, err, ErrSnapshotNeedYes)
		assert.Contains(t, out, "It does not go to the Trash, and broom undo cannot bring it back")
		assert.Empty(t, mac.asked)
	})

	t.Run("the answer that is taken without a word is no", func(t *testing.T) {
		mac := newFakeMac()
		out, err := run(t, mac, module.SnapshotRequest{
			Dates: []string{dateOld}, Interactive: func() bool { return true }, In: strings.NewReader("\n"),
		})
		require.ErrorIs(t, err, ErrSnapshotDeclined)
		assert.Contains(t, out, "Remove 1 local snapshot for good? [y/N]")
		assert.Empty(t, mac.asked)

		_, err = run(t, mac, module.SnapshotRequest{
			Dates: []string{dateOld}, Interactive: func() bool { return true }, In: strings.NewReader("y\n"),
		})
		require.NoError(t, err)
		assert.Equal(t, []string{dateOld}, mac.asked)
	})

	t.Run("a date of a moment two disks have", func(t *testing.T) {
		mac := newFakeMac()
		mac.mounts = append(mac.mounts, Mount{On: external, From: "/dev/disk5s1", Type: apfsType})
		mac.volumes[external] = [][2]string{{tmOld, "UUID-EXTERNAL"}}

		out, err := run(t, mac, module.SnapshotRequest{Dates: []string{dateOld}, Yes: true})
		require.ErrorIs(t, err, ErrSnapshotsRefused)
		assert.Contains(t, out, "a snapshot of the same moment is on another disk")
		assert.Empty(t, mac.asked)
	})

	t.Run("a date named twice is one snapshot", func(t *testing.T) {
		mac := newFakeMac()
		_, err := run(t, mac, module.SnapshotRequest{Dates: []string{dateOld, dateOld}, Yes: true})
		require.NoError(t, err)
		assert.Equal(t, []string{dateOld}, mac.asked)
	})

	t.Run("a failure is an error, after the rest ran", func(t *testing.T) {
		mac := newFakeMac()
		mac.answer = func(date string) (Output, error) {
			if date == dateOld {
				return Output{Stderr: "busy", Exit: 1}, nil
			}

			return Output{}, nil
		}
		out, err := run(t, mac, module.SnapshotRequest{Dates: []string{dateOld, dateNew}, Yes: true})
		require.ErrorIs(t, err, ErrSnapshotsFailed)
		assert.Contains(t, out, "tmutil reported a failure (exit status 1): busy")
	})
}

func TestTheRemovalLogIsWhatTheSandboxReplays(t *testing.T) {
	e := envtest.New(t)
	e.Sandboxed = true

	envtest.Write(t, e.SysPath(VolumeFile), 0)

	fixture := `{"snapshots": ` + quoteJSON(listing(snapshotItem(tmOld, "U1", true), snapshotItem(tmNew, "U2", true))) +
		`, "system_snapshots": ` + quoteJSON(listing(snapshotItem(sealed, "U3", false))) +
		`, "backup_status": ` + quoteJSON(statusPlist(false)) + `}`
	writeFile(t, e.SysPath(VolumeFile), fixture)

	w := newSnapshotWork(e, config.Config{})
	w.free = func(string) (int64, error) { return 1, nil }
	old := named(t, snapshotsOfMac(t, w), tmOld)

	plans := w.Plan(context.Background(), []Snapshot{old})
	require.NoError(t, plans[0].Refused)

	journal, err := safedelete.OpenStateLog(e)
	require.NoError(t, err)

	out := w.Execute(context.Background(), plans, journal, nil)
	require.NoError(t, journal.Close())
	require.NoError(t, out.Results[0].Err)
	assert.True(t, out.Results[0].Gone)

	// A new run of broom reads the sandbox again: it stays removed.
	again := newSnapshotWork(e, config.Config{})
	listed := snapshotsOfMac(t, again)
	names := make([]string, 0, len(listed))

	for _, s := range listed {
		names = append(names, s.Name)
	}

	assert.ElementsMatch(t, []string{tmNew, sealed}, names)

	// And undo lists it as gone for good.
	h, err := safedelete.ReadHistory(e)
	require.NoError(t, err)
	require.Len(t, h.Runs, 1)
	require.Len(t, h.Runs[0].Snapshots, 1)
	assert.Equal(t, tmOld, h.Runs[0].Snapshots[0].Name)
	assert.Equal(t, dataMount, h.Runs[0].Snapshots[0].Volume)
	assert.Empty(t, h.Runs[0].Trashed)
}

func TestTheRealTmutilIsHandedNothingButADate(t *testing.T) {
	for _, date := range []string{"/", "/System/Volumes/Data", "-h", "2026-12-14-100512.5", "", "2026-12-14"} {
		_, err := systemRemover{}.DeleteSnapshot(context.Background(), date)
		require.ErrorIs(t, err, errBadDate, "%q", date)
	}

	// A date: inside a test binary, nothing runs all the same.
	_, err := systemRemover{}.DeleteSnapshot(context.Background(), dateOld)
	require.ErrorIs(t, err, errTestGuard)

	_, err = systemTools{}.BackupStatus(context.Background())
	require.ErrorIs(t, err, errTestGuard)
}

// The confirmation says only what broom established: that no Time
// Machine disk is set up, when tmutil says so; otherwise that broom has
// not checked whether a backup elsewhere holds these moments.
func TestTheConfirmationSaysOnlyWhatBroomEstablishedOfABackup(t *testing.T) {
	const (
		none    = "No Time Machine disk is set up."
		unknown = "broom has not checked whether a backup elsewhere holds these moments."
	)

	for name, tt := range map[string]struct {
		out  string
		err  error
		want string
	}{
		"no destination, as on this Mac": {
			out: `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict></dict></plist>`, want: none,
		},
		"an empty list": {
			out:  `<plist version="1.0"><dict><key>Destinations</key><array/></dict></plist>`,
			want: none,
		},
		"a destination": {
			out: `<plist version="1.0"><dict><key>Destinations</key><array><dict><key>Name</key>` +
				`<string>Backup</string></dict></array></dict></plist>`,
			want: unknown,
		},
		"an empty list beside another key": {
			out: `<plist version="1.0"><dict><key>Destinations</key><array/><key>Other</key>` +
				`<string>x</string></dict></plist>`,
			want: unknown,
		},
		"something else": {
			out: `<plist version="1.0"><dict><key>Other</key><string>x</string></dict></plist>`, want: unknown,
		},
		"no answer":   {err: errKilled, want: unknown},
		"not a plist": {out: "tmutil: No destinations configured.", want: unknown},
	} {
		mac := newFakeMac()
		mac.dests, mac.destErr = tt.out, tt.err
		w := workOn(t, mac, config.Config{})

		lines := snapWarning(1, w.noTimeMachineDisk(context.Background()))
		assert.Equal(t, tt.want, lines[1], name)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

func quoteJSON(s string) string {
	out, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}

	return string(out)
}

// The search for a snapshot is held to its own volume: the same name
// listed on another volume only is not the snapshot that was chosen.
func TestASnapshotIsLookedForOnItsOwnVolumeOnly(t *testing.T) {
	mac := newFakeMac()
	mac.mounts = append(mac.mounts, Mount{On: external, From: "/dev/disk5s1", Type: apfsType})
	w := workOn(t, mac, config.Config{})

	chosen := named(t, snapshotsOfMac(t, w), tmOld)
	chosen.Volume = external // as if it had been listed there

	plan := w.Plan(context.Background(), []Snapshot{chosen})[0]
	require.ErrorIs(t, plan.Refused, errSnapshotGone)
	assert.Empty(t, mac.asked)
}

// A plan whose command is not the one its date makes is refused before
// anything is logged or run.
func TestAForgedPlanWithAnotherCommandIsRefused(t *testing.T) {
	mac := newFakeMac()
	w := workOn(t, mac, config.Config{})
	plans := w.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w), tmOld)})
	require.NoError(t, plans[0].Refused)

	for _, cmd := range [][]string{
		{"tmutil", "deletelocalsnapshots", "/"},
		{"tmutil", "thinlocalsnapshots", "/", "10000000000", "4"},
		{"tmutil", "deletelocalsnapshots", dateNew},
	} {
		forged := plans[0]
		forged.Command = cmd

		j := &journal{}
		out := w.Execute(context.Background(), []SnapPlan{forged}, j, nil)
		require.ErrorIs(t, out.Results[0].Err, errNotAsPlanned, "%v", cmd)
		assert.Empty(t, j.lines)
	}

	assert.Empty(t, mac.asked)
}

// What is counted as removed is what the list read afterwards no longer
// has, whatever tmutil answered: success with the snapshot still listed
// is not one removed; a failure with the snapshot gone is.
func TestTheCountOfRemovedFollowsTheList(t *testing.T) {
	run := func(t *testing.T, answer func(*fakeMac, string) (Output, error)) (string, error) {
		t.Helper()

		mac := newFakeMac()
		mac.answer = func(date string) (Output, error) { return answer(mac, date) }
		w := workOn(t, mac, config.Config{})

		var buf bytes.Buffer

		err := removeSnapshots(context.Background(), w, module.SnapshotRequest{
			Env: w.env, Dates: []string{dateOld}, Yes: true, Out: &buf,
		})

		return buf.String(), err
	}

	out, err := run(t, func(*fakeMac, string) (Output, error) { return Output{}, nil })
	require.ErrorIs(t, err, ErrSnapshotsFailed)
	assert.Contains(t, out, "tmutil reported success, but the snapshot is still listed")
	assert.Contains(t, out, "No snapshot was removed.")

	out, err = run(t, func(m *fakeMac, _ string) (Output, error) {
		m.volumes[dataMount] = m.volumes[dataMount][1:]

		return Output{Stderr: "Failed to delete local snapshot", Exit: exitTmutilFailed}, nil
	})
	require.NoError(t, err)
	assert.Contains(t, out, "no longer listed: it is gone · tmutil reported a failure (exit status 70)")
	assert.Contains(t, out, "1 local snapshot removed for good.")

	// The list cannot be read again: neither removed nor kept.
	out, err = run(t, func(m *fakeMac, _ string) (Output, error) {
		m.listFail[dataMount] = errKilled

		return Output{}, nil
	})
	require.ErrorIs(t, err, ErrSnapshotsUnchecked)
	assert.Contains(t, out,
		"not checked  may have been removed: could not be checked, the snapshots could not be listed again")
	assert.Contains(t, out, "1 could not be checked: it may have been removed. Log:")
	assert.NotContains(t, out, "No snapshot was removed")
}

// "All or none" is the plan's: once commands run, a later snapshot may
// be refused at its second look after an earlier one went. The summary
// says so, and the free space is said of each volume a command ran on.
func TestALaterSnapshotRefusedAfterAnEarlierWentIsSaid(t *testing.T) {
	mac := newFakeMac()
	mac.answer = func(date string) (Output, error) {
		for mount, list := range mac.volumes {
			mac.volumes[mount] = slices.DeleteFunc(list, func(s [2]string) bool {
				return s[0] == timeMachinePrefix+date+timeMachineSuffix
			})
		}

		mac.status = statusPlist(true) // a backup starts after the first command

		return Output{}, nil
	}

	w := workOn(t, mac, config.Config{})

	var buf bytes.Buffer

	err := removeSnapshots(context.Background(), w, module.SnapshotRequest{
		Env: w.env, Dates: []string{dateOld, dateNew}, Yes: true, Out: &buf,
	})
	require.ErrorIs(t, err, ErrSnapshotsFailed)

	out := buf.String()
	assert.Contains(t, out, "a backup by Time Machine is running right now")
	assert.Contains(t, out, "One snapshot went before another was refused when it was looked at again")
	assert.Equal(t, 1, strings.Count(out, "Free space on /System/Volumes/Data:"))
	assert.Equal(t, []string{dateOld}, mac.asked)
}

// Without a list of what runs, a restore cannot be ruled out.
func TestNoListOfProcessesKeepsEverySnapshot(t *testing.T) {
	mac := newFakeMac()
	w := workOn(t, mac, config.Config{})
	w.env.Procs = nil

	plan := w.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w), tmOld)})[0]
	require.ErrorIs(t, plan.Refused, errProcsUnknown)
}

// The sandbox's tmutil answers as the real one does on macOS 27.2.1.
func TestTheSandboxTmutilAnswersAsTheRealOne(t *testing.T) {
	fx := &fixtureTools{removed: map[string]bool{}}
	out, err := simRemover{fx: fx}.DeleteSnapshot(context.Background(), dateOld)
	require.NoError(t, err)
	assert.Equal(t, Output{Stderr: "Failed to delete local snapshot '" + dateOld + "'\n", Exit: 70}, out)
}

// The command line refuses a snapshot of an excluded volume with the
// message every exclusion gives.
func TestTheCommandLineKeepsTheSnapshotsOfAnExcludedVolume(t *testing.T) {
	mac := newFakeMac()
	w := workOn(t, mac, config.Config{Exclude: []string{"/System/Volumes"}})

	var buf bytes.Buffer

	err := removeSnapshots(context.Background(), w, module.SnapshotRequest{
		Env: w.env, Config: w.cfg, Dates: []string{dateOld}, Yes: true, Out: &buf,
	})
	require.ErrorIs(t, err, ErrSnapshotsRefused)
	assert.Contains(t, buf.String(), "leave alone  2026-12-14-100512: excluded in the broom configuration")
	assert.Empty(t, mac.asked)
}

// syncBuffer is a buffer written by more than one goroutine.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

// The wait is said: before the command, that tmutil runs and is let
// finish; on every signal that would stop broom, the same again.
func TestTheCommandLineSaysTheWait(t *testing.T) {
	signals := make(chan os.Signal, 1)

	before := interrupts
	interrupts = func() (<-chan os.Signal, func()) { return signals, func() {} }

	t.Cleanup(func() { interrupts = before })

	var out syncBuffer

	const said = "tmutil is still running and is let finish; nothing runs after it."

	mac := newFakeMac()
	mac.answer = func(date string) (Output, error) {
		for range 2 { // Ctrl-C, twice
			n := strings.Count(out.String(), said)

			signals <- os.Interrupt

			require.Eventually(t, func() bool { return strings.Count(out.String(), said) > n }, time.Second, time.Millisecond)
		}

		mac.volumes[dataMount] = mac.volumes[dataMount][1:]

		return Output{Stdout: "Deleted local snapshot '" + date + "'\n"}, nil
	}

	w := workOn(t, mac, config.Config{})

	err := removeSnapshots(context.Background(), w, module.SnapshotRequest{
		Env: w.env, Dates: []string{dateOld}, Yes: true, Out: &out,
	})
	require.NoError(t, err)

	text := out.String()
	assert.Contains(t, text, "Running tmutil deletelocalsnapshots "+dateOld+
		": it is let finish, 5 to 30 seconds, at most ten minutes. Ctrl-C does not stop it.")
	assert.Equal(t, 2, strings.Count(text, said), "said on each Ctrl-C:\n%s", text)
	assert.Less(t, strings.Index(text, "Running tmutil"), strings.Index(text, said), "before the command")
	assert.Contains(t, text, "1 local snapshot removed for good.")
}

// The free space is said of each volume a snapshot was removed from.
func TestTheFreeSpaceIsSaidOfEachVolume(t *testing.T) {
	const other = "com.apple.TimeMachine.2026-12-15-090000.local"

	mac := newFakeMac()
	mac.mounts = append(mac.mounts, Mount{On: external, From: "/dev/disk5s1", Type: apfsType})
	mac.volumes[external] = [][2]string{{other, "UUID-EXT"}}

	w := workOn(t, mac, config.Config{})
	w.free = func(mount string) (int64, error) {
		if mount == external {
			return 2e9, nil
		}

		return 163e9, nil
	}

	var buf bytes.Buffer

	err := removeSnapshots(context.Background(), w, module.SnapshotRequest{
		Env: w.env, Dates: []string{dateOld, "2026-12-15-090000"}, Yes: true, Out: &buf,
	})
	require.NoError(t, err)

	out := buf.String()
	assert.Contains(t, out, "Free space on /System/Volumes/Data: 163 GB before, 163 GB after.")
	assert.Contains(t, out, "Free space on /Volumes/Backup: 2.0 GB before, 2.0 GB after.")
	assert.Contains(t, out, "2 local snapshots removed for good.")
}

// The rule of exclusions, exactly: a volume keeps its snapshots when
// its own mount point is at or below an excluded path. An exclusion of
// something inside a volume does not keep that volume's snapshots.
func TestAVolumeKeepsItsSnapshotsWhenItsMountPointIsExcluded(t *testing.T) {
	for exclusion, kept := range map[string]bool{
		"/":                            true,
		"/System":                      true,
		"/System/Volumes/Data":         true,
		"/System/Volumes/Data/Users":   false,
		"/Users/test/Projects":         false,
		"/System/Volumes/Data2":        false,
		"/Volumes/Backup/Archive":      false,
		"/System/Volumes/Data/../Data": true,
	} {
		got := volumeExcluded(config.Config{Exclude: []string{exclusion}}, dataMount)
		assert.Equal(t, kept, got, exclusion)
	}

	// An external disk: the same rule.
	assert.True(t, volumeExcluded(config.Config{Exclude: []string{external}}, external))
	assert.True(t, volumeExcluded(config.Config{Exclude: []string{"/Volumes"}}, external))
	assert.False(t, volumeExcluded(config.Config{Exclude: []string{external + "/Photos"}}, external))
}

// The command line says the wait again on every signal that ends broom,
// a closed terminal's SIGHUP included; none of them ends the process by
// itself while commands run (if one did, this test binary would die).
func TestEverySignalThatEndsBroomIsAnnounced(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT} {
		signals, stop := announceInterrupts()

		require.NoError(t, syscall.Kill(os.Getpid(), sig))

		select {
		case got := <-signals:
			assert.Equal(t, sig, got)
		case <-time.After(5 * time.Second):
			t.Fatalf("%v was not announced", sig)
		}

		stop()
	}
}
