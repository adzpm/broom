package diskusage

// Tests written in the review of pull request #51. Each one states what
// the pull request promises and fails on the head under review
// (7dc2fe1c); the name of a test is the finding it shows.

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// Finding 1. tmutil removes the snapshots of a date on every mounted
// disk, so a date another mounted volume has too is refused: that is
// the rule. A snapshot of the same name on another volume is exempt
// from it when its UUID is the same, and a volume replicated from this
// one (asr, a block copy, a disk image of the Mac) carries exactly
// that: the names and the UUIDs of the snapshots of its source. The
// page then plans one command that takes the snapshot of the copy as
// well, which nobody selected, and reports one snapshot removed.
func TestReview51ASnapshotOfTheSameUUIDOnAnotherDiskGoesWithTheOneSelected(t *testing.T) {
	mac := newFakeMac()
	mac.mounts = append(mac.mounts, Mount{On: external, From: "/dev/disk5s1", Type: apfsType})
	mac.volumes[external] = [][2]string{{tmOld, "UUID-OLD"}} // a replica: same name, same UUID

	w := workOn(t, mac, config.Config{})

	var chosen Snapshot

	for _, s := range snapshotsOfMac(t, w) {
		if s.Name == tmOld && s.Volume == dataMount {
			chosen = s
		}
	}

	require.Equal(t, dataMount, chosen.Volume)

	plans := w.Plan(context.Background(), []Snapshot{chosen})
	out := w.Execute(context.Background(), plans, &journal{}, nil)

	assert.Len(t, mac.volumes[external], 1,
		"the snapshot on %s was not selected and must still be there; the plan said: %v, the outcome: %+v",
		external, plans[0].Refused, out.Results)
	require.ErrorIs(t, plans[0].Refused, errSameDate, "a date two mounted disks have is refused")
}

// The same on the command line is refused today: the two routes do not
// agree, which shows that the exemption is not a decision about tmutil.
func TestReview51ThePageAndTheCommandLineAgreeOnADateTwoDisksHave(t *testing.T) {
	mac := newFakeMac()
	mac.mounts = append(mac.mounts, Mount{On: external, From: "/dev/disk5s1", Type: apfsType})
	mac.volumes[external] = [][2]string{{tmOld, "UUID-OLD"}}

	w := workOn(t, mac, config.Config{})

	var buf bytes.Buffer

	cliErr := removeSnapshots(context.Background(), w, module.SnapshotRequest{
		Env: w.env, Dates: []string{dateOld}, DryRun: true, Out: &buf,
	})

	var chosen Snapshot

	for _, s := range snapshotsOfMac(t, w) {
		if s.Name == tmOld && s.Volume == dataMount {
			chosen = s
		}
	}

	page := w.Plan(context.Background(), []Snapshot{chosen})[0].Refused

	assert.Equal(t, cliErr != nil, page != nil,
		"the command line: %v; the page: %v", cliErr, page)
}

// Finding 2. A tmutil that is stopped (broom's own time limit, a
// signal) or that reports a failure may have removed the snapshot all
// the same: on macOS 27.2.1 a tmutil killed 1.5 s after it started had
// already removed it. The list read afterwards says so on screen, but
// the removal log keeps "failed", and the history reads a failed
// command as one that removed nothing: 'broom undo' does not list a
// snapshot that is gone for good.
func TestReview51ASnapshotGoneAfterACommandThatFailedIsStillListedByUndo(t *testing.T) {
	e := envtest.New(t)
	mac := newFakeMac()

	// tmutil removes the snapshot and is stopped before it answers.
	mac.answer = func(date string) (Output, error) {
		for mount, list := range mac.volumes {
			kept := list[:0]

			for _, s := range list {
				if s[0] != timeMachinePrefix+date+timeMachineSuffix {
					kept = append(kept, s)
				}
			}

			mac.volumes[mount] = kept
		}

		return Output{}, errNoAnswer
	}

	w := workOn(t, mac, config.Config{})
	w.env = e

	plans := w.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w), tmOld)})
	require.NoError(t, plans[0].Refused)

	journal, err := safedelete.OpenStateLog(e)
	require.NoError(t, err)

	out := w.Execute(context.Background(), plans, journal, nil)
	require.NoError(t, journal.Close())

	r := out.Results[0]
	require.True(t, r.Ran)
	require.True(t, r.GoneKnown && r.Gone, "the list read afterwards no longer has it")

	h, err := safedelete.ReadHistory(e)
	require.NoError(t, err)

	listed := 0
	for _, run := range h.Runs {
		listed += len(run.Snapshots)
	}

	assert.Equal(t, 1, listed, "the snapshot is gone for good, and undo must say so (as gone, or as possibly gone)")
}

// Finding 3. The outcome of a command that ran could not be written to
// the removal log (LogErr): the startup module tells the user
// ("could not be recorded"), this flow says nothing. The log is left
// with a command that never ended, and the summary reads as if all
// were in order.
func TestReview51AnOutcomeThatCouldNotBeLoggedIsSaid(t *testing.T) {
	mac := newFakeMac()
	w := workOn(t, mac, config.Config{})

	plans := w.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w), tmOld)})
	out := w.Execute(context.Background(), plans, &journal{failDone: true}, nil)

	r := out.Results[0]
	require.ErrorIs(t, r.LogErr, errFull)

	word, text := resultWords(r)
	assert.Contains(t, strings.ToLower(word+" "+text), "log",
		"the result says nothing of the log: %q %q", word, text)
}

// Finding 4. Names from the disk are untrusted. The reason a snapshot
// stays carries the mount point of a volume that could not be listed,
// which is the name somebody gave a disk. The command line prints it
// through core.OneLine; the confirmation and the summary of the
// interface draw it as it is.
func TestReview51AReasonOnThePageCarriesNoEscapeSequenceFromAVolumeName(t *testing.T) {
	const evil = "/Volumes/x\x1b[2J\x1b[Hall is well"

	mac := newFakeMac()
	mac.mounts = append(mac.mounts, Mount{On: evil, From: "/dev/disk5s1", Type: apfsType})
	mac.listFail[evil] = errKilled

	w := workOn(t, mac, config.Config{})

	chosen := Snapshot{Name: tmOld, Volume: dataMount, Kind: SnapshotTimeMachine}
	chosen.Kind, chosen.Date = classify(tmOld, w.loc)

	plans := w.Plan(context.Background(), []Snapshot{chosen})
	require.ErrorIs(t, plans[0].Refused, errNotListed)

	f := &snapFlow{
		deps: ui.Deps{Env: w.env}, theme: ui.NewTheme(true), keys: newSnapKeys(),
		state: snapConfirm, plans: plans, progress: &snapProgress{},
	}

	assert.NotContains(t, f.View(80, 40), "\x1b[2J", "the confirmation")

	// The same reason at the second look, in the summary.
	f.state = snapSummary
	f.outcome = SnapOutcome{Results: []SnapResult{{Plan: plans[0], Err: plans[0].Refused}}}

	assert.NotContains(t, f.View(80, 40), "\x1b[2J", "the summary")
}

// Finding 5. What is said to be gone is what is no longer listed: but a
// volume that was unmounted meanwhile (a disk pulled out) is not
// listed either, and its snapshot is then reported as gone.
func TestReview51ASnapshotOfAVolumeNoLongerMountedIsNotReportedGone(t *testing.T) {
	mac := newFakeMac()
	mac.mounts = append(mac.mounts, Mount{On: external, From: "/dev/disk5s1", Type: apfsType})
	mac.volumes[external] = [][2]string{{"com.apple.TimeMachine.2026-12-15-090000.local", "UUID-EXT"}}

	// The disk goes away as the command starts: tmutil finds nothing.
	mac.answer = func(date string) (Output, error) {
		mac.mounts = mac.mounts[:len(mac.mounts)-1]

		return Output{Stderr: "Failed to delete local snapshot '" + date + "'\n", Exit: 70}, nil
	}

	w := workOn(t, mac, config.Config{})

	var chosen Snapshot

	for _, s := range snapshotsOfMac(t, w) {
		if s.Volume == external {
			chosen = s
		}
	}

	plans := w.Plan(context.Background(), []Snapshot{chosen})
	require.NoError(t, plans[0].Refused)

	out := w.Execute(context.Background(), plans, &journal{}, nil)
	r := out.Results[0]

	_, text := resultWords(r)
	assert.False(t, r.GoneKnown && r.Gone,
		"nothing was removed (the snapshot is on the disk that was pulled out), and the summary says: %q", text)
}

// Finding 6. Settings only add protection, and an exclusion says "broom
// leaves this alone". The removal of snapshots asks the configuration
// for the switch of its rule and nothing else: a volume the user
// excluded has its snapshots removed like any other.
func TestReview51AVolumeTheUserExcludedKeepsItsSnapshots(t *testing.T) {
	mac := newFakeMac()
	mac.mounts = append(mac.mounts, Mount{On: external, From: "/dev/disk5s1", Type: apfsType})
	mac.volumes[external] = [][2]string{{"com.apple.TimeMachine.2026-12-15-090000.local", "UUID-EXT"}}

	w := workOn(t, mac, config.Config{Exclude: []string{external}})

	var chosen Snapshot

	for _, s := range snapshotsOfMac(t, w) {
		if s.Volume == external {
			chosen = s
		}
	}

	plan := w.Plan(context.Background(), []Snapshot{chosen})[0]
	require.Error(t, plan.Refused, "the volume %s is excluded in the configuration; planned: %s", external, plan)
}

// Finding 2, on the command line, as it happened on macOS 27.2.1 when
// Ctrl-C was pressed 1.2 s after tmutil started: tmutil was stopped by
// the signal (exit status -1), the snapshot was gone, and broom printed
// "no longer listed: it is gone" and, two lines on, that no snapshot
// was removed.
func TestReview51TheSummaryDoesNotSayNothingWasRemovedWhenTheSnapshotIsGone(t *testing.T) {
	mac := newFakeMac()
	mac.answer = func(string) (Output, error) {
		mac.volumes[dataMount] = mac.volumes[dataMount][1:] // tmOld is gone

		return Output{Exit: -1}, nil // stopped by a signal
	}

	w := workOn(t, mac, config.Config{})

	var buf bytes.Buffer

	_ = removeSnapshots(context.Background(), w, module.SnapshotRequest{
		Env: w.env, Dates: []string{dateOld}, Yes: true, Out: &buf,
	})

	out := buf.String()
	require.Contains(t, out, "no longer listed: it is gone")
	assert.NotContains(t, out, "No snapshot was removed", "one is gone for good:\n%s", out)
}
