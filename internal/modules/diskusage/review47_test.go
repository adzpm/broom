package diskusage

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
)

// split runs a start() batch: it returns the scan result, and the
// command that asks macOS, not yet run.
func split(t *testing.T, cmd tea.Cmd) (scanDoneMsg, tea.Cmd) {
	t.Helper()

	batch, ok := cmd().(tea.BatchMsg)
	require.True(t, ok)

	var (
		done scanDoneMsg
		vol  tea.Cmd
	)

	for _, c := range batch {
		if c == nil {
			continue
		}
		// The two last commands of start are the measure and the question.
		vol = c
	}

	// The measure is the one before the question.
	for i, c := range batch {
		if c == nil || i != len(batch)-2 {
			continue
		}

		m, isDone := c().(scanDoneMsg)
		require.True(t, isDone)

		done = m
	}

	return done, vol
}

// inspectByCtx answers as the real tools do: a question whose context
// was cancelled gets no answer.
func inspectByCtx(t *testing.T, purgeable int64) {
	t.Helper()

	before := Inspect
	Inspect = func(ctx context.Context, _ env.Env, _ Volume) Space {
		if ctx.Err() != nil {
			return Space{PurgeableWhy: whyNoAnswer, SnapshotsWhy: whyNoAnswer}
		}

		return Space{Purgeable: purgeable, PurgeableKnown: true, SnapshotsKnown: true}
	}

	t.Cleanup(func() { Inspect = before })
}

// Measuring the folder again (r) cancels the context the question to
// macOS runs under: the answer that comes is "macOS did not answer".
func TestReview47MeasuringAgainDoesNotKillTheQuestion(t *testing.T) {
	onVolume(t, apfs, nil)
	inspectByCtx(t, 2_000_000_000)

	x := newScreenFixture(t, config.Config{})
	done, ask := split(t, x.s.Init())
	x.s.Update(done)
	require.True(t, x.s.space.Asking)

	cmd := x.keys("r") // macOS has not answered yet
	x.s.Update(ask())  // the answer comes, under a cancelled context
	x.run(cmd)

	assert.NotContains(t, x.view(), "Purgeable space unknown", "r made macOS look as if it did not answer")
}

// The user measures another place while the first is still asked about,
// then stops that measure: the first place's answer was dropped, the
// second's is kept for a measure that never ends.
func TestReview47StoppingAnotherMeasureLeavesNoQuestionHanging(t *testing.T) {
	onVolume(t, apfs, nil)
	inspectByCtx(t, 2_000_000_000)

	x := newScreenFixture(t, config.Config{})
	done, _ := split(t, x.s.Init()) // the first answer never comes in time
	x.s.Update(done)
	require.True(t, x.s.space.Asking)

	x.keys("o", "down")
	_, second := split(t, x.keys("enter"))
	require.Equal(t, stateScanning, x.s.state)

	x.s.Update(second()) // macOS answers about the second place
	x.keys("esc")        // the user stops the second measure
	require.Equal(t, stateBrowse, x.s.state)

	assert.False(t, x.s.Working(), "the screen says it is working forever")
	assert.NotContains(t, x.view(), "asking macOS…", "the first place is 'asking' forever")
}

// Same, but the second answer comes after the stop: it is shown under
// the first place.
func TestReview47AnAnswerForAnotherPlaceIsNotShown(t *testing.T) {
	onVolume(t, apfs, nil)
	inspectByCtx(t, 7_000_000_000)

	x := newScreenFixture(t, config.Config{})
	done, _ := split(t, x.s.Init())
	x.s.Update(done)

	x.keys("o", "down")
	_, second := split(t, x.keys("enter"))
	place := x.s.place.Path
	x.keys("esc")

	before := Inspect
	Inspect = func(context.Context, env.Env, Volume) Space {
		return Space{Purgeable: 7_000_000_000, PurgeableKnown: true, SnapshotsKnown: true}
	}
	msg := second()
	Inspect = before

	x.s.Update(msg)
	t.Logf("first place %s, measured place now %s", x.s.res.Path, place)
	assert.NotContains(t, x.view(), "7.0 GB purgeable",
		"the answer about the place that was stopped is shown under the first")
}
