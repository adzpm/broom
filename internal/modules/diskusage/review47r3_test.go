package diskusage

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
)

// Leave the view while macOS is asked, open it again: the shell hands
// every message to the screen that is open now, and the new screen
// numbers its questions from 1 again. The old question's answer is
// taken as the new one's.
func TestReview47R3AnAnswerFromAClosedViewIsNotTakenByTheNextOne(t *testing.T) {
	onVolume(t, apfs, nil)

	before := Inspect
	Inspect = func(context.Context, env.Env, Volume) Space {
		// What the old view's place had: another volume's figure.
		return Space{Purgeable: 7_000_000_000, PurgeableKnown: true, SnapshotsKnown: true}
	}

	t.Cleanup(func() { Inspect = before })

	first := newScreenFixture(t, config.Config{})
	done, oldAsk := split(t, first.s.Init())
	first.s.Update(done)
	first.keys("esc") // leave while macOS is still asked

	second := &screenFixture{t: t, env: first.env, s: newScreen(first.s.deps)}
	done2, _ := split(t, second.s.Init())
	second.s.Update(done2)
	require.True(t, second.s.space.Asking)

	second.s.Update(oldAsk()) // the closed view's answer arrives now
	assert.True(t, second.s.space.Asking, "the new view took the closed view's answer as its own")
	assert.NotContains(t, second.view(), "7.0 GB purgeable")
}

// The same with the old answer cut short by the leave (the real tools
// are killed): the new view then says macOS did not answer, and drops
// its own real answer when it comes.
func TestReview47R3ACancelledOldAnswerDoesNotEndTheNewQuestion(t *testing.T) {
	onVolume(t, apfs, nil)
	inspectByCtx(t, 2_000_000_000)

	first := newScreenFixture(t, config.Config{})
	done, oldAsk := split(t, first.s.Init())
	first.s.Update(done)
	first.keys("esc")

	second := &screenFixture{t: t, env: first.env, s: newScreen(first.s.deps)}
	done2, newAsk := split(t, second.s.Init())
	second.s.Update(done2)

	second.s.Update(oldAsk())
	second.s.Update(newAsk())
	assert.Contains(t, second.view(), "2.0 GB purgeable", "the new view's own answer was dropped")
}

// Pre-existing, the same pattern: the measure of a closed view lands in
// the next one, whose run counter starts at the same number.
func TestReview47R3AMeasureFromAClosedViewIsNotTakenByTheNextOne(t *testing.T) {
	onVolume(t, apfs, nil)
	inspectByCtx(t, 2_000_000_000)

	first := newScreenFixture(t, config.Config{})
	batch := first.s.Init()
	first.keys("esc") // leave while measuring: the measure is cancelled

	second := &screenFixture{t: t, env: first.env, s: newScreen(first.s.deps)}
	second.s.Init()
	require.Equal(t, stateScanning, second.s.state)

	old, _ := split(t, batch)
	t.Logf("old measure: run %d err %v; new run %d", old.run, old.err, second.s.run)
	second.s.Update(old)
	assert.Equal(t, stateScanning, second.s.state, "the new view took the closed view's measure")
}
