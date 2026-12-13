package ui

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withMotion runs a test with animations on or off, and puts the
// switch back after.
func withMotion(t *testing.T, on bool) {
	t.Helper()

	was := Motion()

	SetMotion(on)
	t.Cleanup(func() { SetMotion(was) })
}

func TestReducedMotionComesFromTheEnvironment(t *testing.T) {
	t.Setenv(ReducedMotionVar, "1")
	assert.False(t, MotionFromEnvironment())

	// Inside a test the output is not a terminal: no motion either.
	t.Setenv(ReducedMotionVar, "")
	assert.False(t, MotionFromEnvironment(), "output that is not a terminal never animates")
}

func TestASpringSettlesOnItsTarget(t *testing.T) {
	withMotion(t, true)

	s := NewSpring(glideFreq, glideDamp, 0)
	s.Set(10)
	require.True(t, s.Moving())

	s.Step(1)
	assert.Greater(t, s.Pos, 0.0)
	assert.Less(t, s.Pos, 10.0, "it moves, it does not jump")

	for range 5 * FrameRate {
		s.Step(1)
	}

	assert.False(t, s.Moving(), "it comes to rest")
	assert.InDelta(t, 10.0, s.Pos, 0)
}

func TestWithoutMotionASpringJumps(t *testing.T) {
	withMotion(t, false)

	s := NewSpring(glideFreq, glideDamp, 0)
	s.Set(10)

	assert.False(t, s.Moving())
	assert.InDelta(t, 10.0, s.Pos, 0)
}

func TestWithoutMotionAPulseNeverRuns(t *testing.T) {
	withMotion(t, false)

	var p Pulse

	p.Start(time.Hour)
	assert.False(t, p.Running())
	assert.InDelta(t, 1.0, p.Progress(), 0)
}

func TestTheClockSendsFramesOnlyWhileSomethingMoves(t *testing.T) {
	withMotion(t, true)

	var c Clock

	assert.Nil(t, c.Want(Still), "nothing moves, no frame")
	require.NotNil(t, c.Want(Ambient))
	assert.Nil(t, c.Want(Ambient), "one frame on its way at a time")

	// A quicker frame replaces a slower one; the slow one is dropped
	// when it arrives, so there is never more than one chain.
	slow := FrameMsg{At: time.Now(), gen: c.gen}
	require.NotNil(t, c.Want(Active))

	_, live := c.Got(slow)
	assert.False(t, live)

	frame, live := c.Got(FrameMsg{At: time.Now(), gen: c.gen})
	assert.True(t, live)
	assert.Equal(t, 1, frame.Steps)

	// A late frame catches up, a little.
	c.Want(Active)
	frame, _ = c.Got(FrameMsg{At: c.last.Add(time.Second), gen: c.gen})
	assert.Equal(t, 6, frame.Steps)
}

func TestWithoutMotionTheClockStands(t *testing.T) {
	withMotion(t, false)

	var c Clock

	assert.Nil(t, c.Want(Active))
	assert.Nil(t, c.Want(Ambient))
}

func TestATreeGlidesAndFlashesOnlyWithMotion(t *testing.T) {
	for _, on := range []bool{true, false} {
		withMotion(t, on)

		tree, _ := sample()
		tree.Frame(FrameMsg{Steps: 1})

		keys(tree, "down", "down", "space")

		if !on {
			assert.Equal(t, Still, tree.Activity(), "without motion nothing is left to move")

			continue
		}

		assert.Equal(t, Active, tree.Activity(), "the band glides, the box flashes")

		for range 2 * FrameRate {
			tree.Frame(FrameMsg{Steps: 1})
		}

		time.Sleep(flashTime)
		tree.Frame(FrameMsg{Steps: 1})
		assert.Equal(t, Still, tree.Activity(), "and then it rests")
	}
}

func TestWithoutMotionProgressStillFollowsTheWork(t *testing.T) {
	withMotion(t, false)

	x := newFlowFixture(t)
	x.flow.Init()
	x.flow.progress.record(ScanEvent{Done: 5, Total: 10, Finding: &x.findings[0]})

	// No frames come without motion: the refresh of the progress moves
	// the numbers.
	x.flow.Update(tickMsg{run: x.flow.run})

	assert.InDelta(t, 0.5, x.flow.anim.scan.Pos, 0)
	assert.InDelta(t, float64(x.findings[0].Size), x.flow.anim.bytes.Pos, 0)
	assert.Contains(t, stripANSI(x.flow.View(80, 24)), "300 kB so far")
}

func TestTheMotionSettingIsHonoredAndTheVariableWins(t *testing.T) {
	t.Setenv(ReducedMotionVar, "")
	assert.False(t, MotionFromSettings("off", false))
	assert.True(t, MotionFromSettings("on", true), "on is on, whatever macOS says")
	assert.False(t, MotionFromSettings("auto", true), "auto follows Reduce motion of macOS")

	t.Setenv(ReducedMotionVar, "1")
	assert.False(t, MotionFromSettings("on", false), "BROOM_REDUCED_MOTION wins over the setting")
}
