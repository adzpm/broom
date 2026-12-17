package diskusage

// Tests written in the second round of the review of pull request #51,
// at 977485c2.

import (
	"bytes"
	"context"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// What became of a snapshot could not be checked (its volume could not
// be listed after tmutil ran): it is counted as neither removed nor
// kept. (In the review this was another volume, the system volume;
// since only the snapshot's own volume is asked afterwards, it is that
// one here.)
// The last line of the command line and the heading of the interface
// still say that no snapshot was removed, which nobody established.
func TestReview51bNothingIsSaidToBeRemovedOrKeptWhenItCouldNotBeChecked(t *testing.T) {
	mac := newFakeMac()
	mac.answer = func(string) (Output, error) {
		mac.volumes[dataMount] = mac.volumes[dataMount][1:] // tmOld is gone
		mac.listFail[dataMount] = errKilled                 // and its volume cannot be listed again

		return Output{Stdout: "Deleted local snapshot '" + dateOld + "'\n"}, nil
	}

	w := workOn(t, mac, config.Config{})

	var buf bytes.Buffer

	err := removeSnapshots(context.Background(), w, module.SnapshotRequest{
		Env: w.env, Dates: []string{dateOld}, Yes: true, Out: &buf,
	})
	require.ErrorIs(t, err, ErrSnapshotsUnchecked)

	out := buf.String()
	require.Contains(t, out, "may have been removed: could not be checked")
	assert.NotContains(t, out, "No snapshot was removed", "the command line:\n%s", out)

	// The interface.
	mac2 := newFakeMac()
	mac2.answer = func(string) (Output, error) {
		mac2.volumes[dataMount] = mac2.volumes[dataMount][1:]
		mac2.listFail[dataMount] = errKilled

		return Output{}, nil
	}

	w2 := workOn(t, mac2, config.Config{})
	plans := w2.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w2), tmOld)})
	require.NoError(t, plans[0].Refused)

	f := &snapFlow{
		deps: ui.Deps{Env: w2.env}, theme: ui.NewTheme(true), keys: newSnapKeys(),
		state: snapSummary, plans: plans, progress: &snapProgress{},
		outcome: w2.Execute(context.Background(), plans, &journal{}, nil),
	}

	view := flat(ansi.Strip(f.View(100, 40)))
	require.Contains(t, view, "may have been removed")
	assert.NotContains(t, view, "no snapshot was removed", "the interface:\n%s", view)
}

// Whether a snapshot is gone is a question about its own volume. Before
// the command every mounted volume must answer, because tmutil acts on
// all of them; afterwards, a volume that has nothing to do with the
// snapshot (a disk image being attached or detached, a disk being
// ejected) and does not answer turns a known outcome into "could not
// be checked". Seen on the real Mac: the snapshot was removed, the log
// said applied, and the summary read "no snapshot was removed · not
// checked: may have been removed".
func TestReview51bAnotherVolumeThatDoesNotAnswerAfterwardsDoesNotHideTheOutcome(t *testing.T) {
	mac := newFakeMac()
	mac.mounts = append(mac.mounts, Mount{On: external, From: "/dev/disk5s1", Type: apfsType})
	mac.volumes[external] = nil // no snapshot there: it is not part of this removal

	mac.answer = func(string) (Output, error) {
		mac.volumes[dataMount] = mac.volumes[dataMount][1:] // tmOld is gone from its volume
		mac.listFail[external] = errKilled                  // the other disk is going away

		return Output{Stdout: "Deleted local snapshot '" + dateOld + "'\n"}, nil
	}

	w := workOn(t, mac, config.Config{})
	plans := w.Plan(context.Background(), []Snapshot{named(t, snapshotsOfMac(t, w), tmOld)})
	require.NoError(t, plans[0].Refused)

	r := w.Execute(context.Background(), plans, &journal{}, nil).Results[0]

	_, text := resultWords(r)
	assert.True(t, r.GoneKnown && r.Gone, "its own volume no longer lists it, and the result says: %q", text)
}
