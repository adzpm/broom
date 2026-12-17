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

// asked is a questions whose answers are made up from the place, and
// which keeps the context of every question it asked.
func asked(t *testing.T) (*questions, map[string][]context.Context) {
	t.Helper()

	contexts := make(map[string][]context.Context)
	q := &questions{ask: func(ctx context.Context, _ env.Env, path string) Space {
		contexts[path] = append(contexts[path], ctx)

		if ctx.Err() != nil {
			return Space{PurgeableWhy: whyNoAnswer, SnapshotsWhy: whyNoAnswer}
		}

		return Space{Purgeable: int64(len(path)), PurgeableKnown: true, SnapshotsKnown: true}
	}}

	return q, contexts
}

// reply runs the command of a question: the answer it brings.
func reply(t *testing.T, cmd tea.Cmd) volumeMsg {
	t.Helper()
	require.NotNil(t, cmd)

	msg, ok := cmd().(volumeMsg)
	require.True(t, ok)

	return msg
}

var noEnv env.Env

func TestAnAnswerBeforeOrAfterItsMeasureIsShownForItsPlace(t *testing.T) {
	q, _ := asked(t)

	// Answered first, measured after.
	a := reply(t, q.startPlace(noEnv, "/a"))
	assert.True(t, q.answer(a))
	assert.True(t, q.space().Asking == false && !q.space().PurgeableKnown, "nothing on screen yet")
	q.placeMeasured()
	assert.Equal(t, int64(2), q.space().Purgeable)
	assert.False(t, q.space().Asking)

	// Measured first, answered after.
	cmd := q.startPlace(noEnv, "/bb")
	q.placeMeasured()
	assert.True(t, q.space().Asking)
	assert.True(t, q.answer(reply(t, cmd)))
	assert.Equal(t, int64(3), q.space().Purgeable)

	// The same answer twice, or one nobody asked: dropped.
	assert.False(t, q.answer(volumeMsg{id: q.shown.id, space: Space{Purgeable: 99, PurgeableKnown: true}}))
	assert.False(t, q.answer(volumeMsg{id: 1000}))
	assert.Equal(t, int64(3), q.space().Purgeable)
}

func TestATimeOutEndsTheAsking(t *testing.T) {
	q := &questions{ask: func(context.Context, env.Env, string) Space {
		return Space{PurgeableWhy: whyNoAnswer, SnapshotsWhy: whyNoAnswer} // the ten seconds were up
	}}

	cmd := q.startPlace(noEnv, "/a")
	q.placeMeasured()
	require.True(t, q.answer(reply(t, cmd)))
	assert.False(t, q.space().Asking)
	assert.Equal(t, whyNoAnswer, q.space().PurgeableWhy)
}

func TestAnotherPlaceStopsTheQuestionOnScreenAndOnlyThat(t *testing.T) {
	q, contexts := asked(t)

	first := q.startPlace(noEnv, "/a")
	q.placeMeasured()

	// Another place: the question about the first is given up, and says
	// so; the first one's answer, should it still come, is dropped.
	second := q.startPlace(noEnv, "/bb")
	assert.False(t, q.space().Asking)
	assert.Equal(t, whyStopped, q.space().PurgeableWhy)
	assert.False(t, q.answer(reply(t, first)))
	require.Len(t, contexts["/a"], 1)
	require.Error(t, contexts["/a"][0].Err(), "the first question is cancelled")

	// The second place is measured: its answer is shown, for it.
	assert.True(t, q.answer(reply(t, second)))
	q.placeMeasured()
	assert.Equal(t, int64(3), q.space().Purgeable)
}

func TestAnAnsweredPlaceKeepsItsAnswerWhileAnotherIsMeasured(t *testing.T) {
	q, _ := asked(t)

	first := q.startPlace(noEnv, "/a")
	q.placeMeasured()
	require.True(t, q.answer(reply(t, first)))

	second := q.startPlace(noEnv, "/bb")
	assert.Equal(t, int64(2), q.space().Purgeable, "an answer is not taken back")

	q.placeDropped()
	assert.False(t, q.answer(reply(t, second)), "the answer about the place given up is dropped")
	assert.Equal(t, int64(2), q.space().Purgeable)
	assert.Nil(t, q.again(noEnv), "nothing to ask again")
}

func TestAStoppedQuestionIsAskedAgainByMeasuringAgain(t *testing.T) {
	q, contexts := asked(t)

	q.startPlace(noEnv, "/a")
	q.placeMeasured()

	second := q.startPlace(noEnv, "/bb")
	q.placeDropped()
	assert.False(t, q.answer(reply(t, second)))
	require.Error(t, contexts["/bb"][0].Err(), "the dropped place's question is cancelled")
	assert.Equal(t, whyStopped, q.space().PurgeableWhy, "the place on screen says why it has no answer")

	cmd := q.again(noEnv)
	require.NotNil(t, cmd)
	assert.True(t, q.space().Asking)
	assert.True(t, q.answer(reply(t, cmd)))
	assert.Equal(t, int64(2), q.space().Purgeable, "asked about the place on screen, not the one given up")
}

func TestMeasuringAgainLeavesAQuestionThatIsAskingAlone(t *testing.T) {
	q, contexts := asked(t)

	cmd := q.startPlace(noEnv, "/a")
	q.placeMeasured()

	assert.Nil(t, q.again(noEnv))
	assert.True(t, q.space().Asking)

	msg := reply(t, cmd)
	require.NoError(t, contexts["/a"][0].Err(), "asked under a context nobody cancelled")
	assert.True(t, q.answer(msg))
	assert.True(t, q.space().PurgeableKnown)
}

func TestANewPlaceBeforeTheLastOneEndedRetiresIt(t *testing.T) {
	q, contexts := asked(t)

	b := q.startPlace(noEnv, "/bb")
	c := q.startPlace(noEnv, "/ccc") // the measure of /bb was replaced

	late := reply(t, b)
	require.Error(t, contexts["/bb"][0].Err())
	assert.False(t, q.answer(late))
	assert.True(t, q.answer(reply(t, c)))
	q.placeMeasured()
	assert.Equal(t, int64(4), q.space().Purgeable)
}

func TestLeavingTheViewGivesUpEveryQuestion(t *testing.T) {
	q, contexts := asked(t)

	a := q.startPlace(noEnv, "/a")
	q.placeMeasured()

	b := q.startPlace(noEnv, "/bb")
	q.close()

	assert.False(t, q.answer(reply(t, a)))
	assert.False(t, q.answer(reply(t, b)))
	require.Error(t, contexts["/a"][0].Err())
	require.Error(t, contexts["/bb"][0].Err())
	assert.Equal(t, Space{}, q.space())
}

// The screen, through its keys.

func TestTheScreenLeavingCancelsItsQuestion(t *testing.T) {
	onVolume(t, apfs, nil)

	var ctxs []context.Context

	before := Inspect
	Inspect = func(ctx context.Context, _ env.Env, _ Volume) Space {
		ctxs = append(ctxs, ctx)

		return Space{PurgeableWhy: whyNoAnswer, SnapshotsWhy: whyNoAnswer}
	}

	t.Cleanup(func() { Inspect = before })

	x := newScreenFixture(t, config.Config{})
	done, ask := split(t, x.s.Init())
	x.s.Update(done)
	require.True(t, x.s.Working())

	x.keys("esc")
	assert.False(t, x.s.Working(), "nothing is asked once the view is closed")

	ask()
	require.Len(t, ctxs, 1)
	require.Error(t, ctxs[0].Err(), "the question runs under a cancelled context")
}

func TestStoppingAMeasureAgainKeepsTheQuestion(t *testing.T) {
	onVolume(t, apfs, nil)
	inspectByCtx(t, 2_000_000_000)

	x := newScreenFixture(t, config.Config{})
	done, ask := split(t, x.s.Init())
	x.s.Update(done)

	x.keys("r")
	x.keys("esc") // the measure again is stopped
	require.Equal(t, stateBrowse, x.s.state)

	x.s.Update(ask())
	assert.Contains(t, x.view(), "2.0 GB purgeable")
	assert.False(t, x.s.Working())
}

func TestAPlaceGivenUpIsAskedAgainWithR(t *testing.T) {
	onVolume(t, apfs, nil)
	inspectByCtx(t, 2_000_000_000)

	x := newScreenFixture(t, config.Config{})
	done, _ := split(t, x.s.Init())
	x.s.Update(done)

	x.keys("o", "down")
	split(t, x.keys("enter"))
	x.keys("esc")
	assert.Contains(t, x.view(), "not asked to the end: another place was measured meanwhile; r asks again")

	x.run(x.keys("r"))
	assert.Contains(t, x.view(), "2.0 GB purgeable")
	assert.False(t, x.s.Working())
}

// From the second review of pull request 47: the page of the volume is
// found from what is on screen, at every width.
func TestTheVolumePageIsFoundFromTheScreen(t *testing.T) {
	onVolume(t, apfs, nil)

	x := newScreenFixture(t, config.Config{}).open()

	first := func() []string {
		keys := x.s.Keys()[0]
		out := make([]string, 0, len(keys))

		for _, b := range keys {
			out = append(out, b.Help().Key)
		}

		return out
	}

	x.s.View(80, 20)
	assert.NotContains(t, first(), "v", "no room in the line of keys at 80 columns")
	assert.Contains(t, x.view(), "\n   v  Volume: ", "the volume line shows its key")

	x.s.View(120, 36)
	assert.Contains(t, first(), "v", "the line of keys of a wide terminal has it")
	assert.Contains(t, first(), "⌫")
}

// From the third review of pull request 47: the volume page may say
// that r asks again, so r does there what it does in the list.
func TestRAsksAgainFromTheVolumePage(t *testing.T) {
	onVolume(t, apfs, nil)
	inspectByCtx(t, 2_000_000_000)

	x := newScreenFixture(t, config.Config{})
	done, _ := split(t, x.s.Init())
	x.s.Update(done)

	x.keys("o", "down")
	split(t, x.keys("enter"))
	x.keys("esc", "v")
	require.Equal(t, stateVolume, x.s.state)
	assert.Contains(t, x.view(), "r asks again")

	x.run(x.keys("r"))
	// Back on the page, with the answer asked again.
	assert.Equal(t, stateVolume, x.s.state)
	assert.Contains(t, x.view(), "Purgeable      2.0 GB")
	assert.False(t, x.s.Working())
}
