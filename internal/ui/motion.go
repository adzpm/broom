package ui

import (
	"image/color"
	"math"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/harmonica"
	"golang.org/x/term"
)

// Motion: what moves on screen, and the one switch that stops it.
//
// Everything that animates asks Motion(). Nothing else decides: the
// setting and the environment variable, through MotionFromSettings,
// at start and when the settings change. With motion off springs jump to their targets,
// pulses never run, and the clock sends no frames at all.

// ReducedMotionVar turns every animation off when set to anything but
// "0" or an empty string.
const ReducedMotionVar = "BROOM_REDUCED_MOTION"

var motionOn = MotionFromEnvironment()

// MotionFromEnvironment decides from the environment: off when
// BROOM_REDUCED_MOTION asks for it, and off when the output is not a
// terminal.
func MotionFromEnvironment() bool {
	if v := strings.TrimSpace(os.Getenv(ReducedMotionVar)); v != "" && v != "0" {
		return false
	}

	return term.IsTerminal(int(os.Stdout.Fd()))
}

// MotionFromSettings decides from the setting (auto, on or off) and
// from macOS: BROOM_REDUCED_MOTION wins over everything, "off" and "on"
// over the rest, and "auto" is the environment, with motion off when
// "Reduce motion" is on in the accessibility settings of macOS.
func MotionFromSettings(setting string, systemReduced bool) bool {
	if v := strings.TrimSpace(os.Getenv(ReducedMotionVar)); v != "" && v != "0" {
		return false
	}

	switch setting {
	case "off":
		return false
	case "on":
		return true
	default:
		return MotionFromEnvironment() && !systemReduced
	}
}

// Motion reports whether animations run.
func Motion() bool { return motionOn }

// SetMotion turns animations on or off for the whole interface.
func SetMotion(on bool) { motionOn = on }

// FrameRate is the rate of frames while something springs; AmbientRate
// the rate while only slow ambient life moves.
const (
	FrameRate   = 60
	AmbientRate = 12
)

// frameStep is the time one spring step stands for.
var frameStep = harmonica.FPS(FrameRate)

// FrameMsg is one animation frame. The shell hands it to the open
// screen, which passes it on to whatever moves in it.
type FrameMsg struct {
	At time.Time
	// Steps is how many spring steps the frame stands for: a frame
	// that comes late catches up.
	Steps int
	gen   int
}

// Activity is how much a screen is moving.
type Activity int

// Levels of activity, from still to springing.
const (
	Still Activity = iota
	Ambient
	Active
)

// Animator is implemented by screens that move. The shell runs one
// clock for the whole interface and asks how fast it should go.
type Animator interface {
	Activity() Activity
}

// Clock schedules frames only while something moves, one chain of
// them at a time.
type Clock struct {
	pending Activity
	gen     int
	last    time.Time
}

// Want returns the command for the next frame, or nil when nothing
// moves, motion is off, or a frame as quick is already on its way.
func (c *Clock) Want(level Activity) tea.Cmd {
	if !motionOn || level == Still || c.pending >= level {
		return nil
	}

	// A quicker frame replaces a slower one on its way: that one is
	// dropped when it arrives.
	c.gen++
	c.pending = level

	every := time.Second / FrameRate
	if level == Ambient {
		every = time.Second / AmbientRate
	}

	gen := c.gen

	return tea.Tick(every, func(t time.Time) tea.Msg { return FrameMsg{At: t, gen: gen} })
}

// Got records that a frame arrived. It returns the frame with its
// steps, or false for a frame that a quicker one replaced.
func (c *Clock) Got(msg FrameMsg) (FrameMsg, bool) {
	if msg.gen != c.gen {
		return msg, false
	}

	c.pending = Still

	steps := 1
	if !c.last.IsZero() {
		steps = int(math.Round(msg.At.Sub(c.last).Seconds() * FrameRate))
	}

	c.last = msg.At

	const most = 6

	msg.Steps = min(max(steps, 1), most)

	return msg, true
}

// Spring is a value that follows its target like a damped spring;
// with motion off it jumps. The zero Spring always jumps.
type Spring struct {
	s             harmonica.Spring
	Pos, Vel, Tgt float64
	ready         bool
}

// NewSpring makes a spring at rest at pos. Frequency is how fast it
// moves; a damping below 1 lets it overshoot.
func NewSpring(frequency, damping, pos float64) Spring {
	return Spring{s: harmonica.NewSpring(frameStep, frequency, damping), Pos: pos, Tgt: pos, ready: true}
}

// Set gives the spring a new target.
func (s *Spring) Set(target float64) {
	s.Tgt = target
	if !motionOn || !s.ready {
		s.Pos, s.Vel = target, 0
	}
}

// Jump puts the spring at pos, at rest.
func (s *Spring) Jump(pos float64) { s.Pos, s.Vel, s.Tgt = pos, 0, pos }

// Step advances the spring by n frames.
func (s *Spring) Step(n int) {
	if !s.ready {
		return
	}

	if !motionOn {
		s.Jump(s.Tgt)

		return
	}

	for range n {
		s.Pos, s.Vel = s.s.Update(s.Pos, s.Vel, s.Tgt)
	}

	const near = 0.002

	scale := math.Max(math.Abs(s.Tgt), 1)
	if math.Abs(s.Pos-s.Tgt) < near*scale && math.Abs(s.Vel) < near*scale {
		s.Pos, s.Vel = s.Tgt, 0
	}
}

// Moving reports whether the spring is still on its way.
func (s *Spring) Moving() bool { return s.ready && (s.Pos != s.Tgt || s.Vel != 0) }

// Pulse is a moment that runs out over a duration: the flash of a
// toggled checkbox, the greeting of the logo, a burst of dust.
type Pulse struct {
	At  time.Time
	Dur time.Duration
}

// Start begins the pulse now. With motion off it never runs.
func (p *Pulse) Start(dur time.Duration) {
	if !motionOn {
		*p = Pulse{}

		return
	}

	*p = Pulse{At: time.Now(), Dur: dur}
}

// Progress is how far the pulse is, from 0 to 1; 1 once it is over or
// when it never ran.
func (p *Pulse) Progress() float64 {
	if p.At.IsZero() || p.Dur <= 0 {
		return 1
	}

	return min(float64(time.Since(p.At))/float64(p.Dur), 1)
}

// Running reports whether the pulse is under way.
func (p *Pulse) Running() bool { return p.Progress() < 1 }

// EaseOut slows down towards the end.
func EaseOut(t float64) float64 {
	u := 1 - t

	return 1 - u*u*u
}

// EaseOutBack overshoots a little before it settles.
func EaseOutBack(t float64) float64 {
	const c1 = 1.70158

	c3 := c1 + 1

	u := t - 1

	return 1 + c3*u*u*u + c1*u*u
}

// Mix blends two colors, t from 0 (a) to 1 (b).
func Mix(a, b color.Color, t float64) color.Color {
	if a == nil || b == nil {
		return b
	}

	const steps = 33

	ramp := blend(steps, a, b)
	if len(ramp) == 0 {
		return b
	}

	return ramp[int(math.Round(min(max(t, 0), 1)*float64(len(ramp)-1)))]
}

// rampKey names a blend in the cache.
type rampKey struct {
	steps int
	stops [4][4]uint32
}

// ramps caches blends: the interface runs on one goroutine, and every
// frame blends the same few colors.
var ramps = map[rampKey][]color.Color{}

func blend(steps int, stops ...color.Color) []color.Color {
	const most = 4

	if len(stops) == 0 {
		return nil
	}

	if len(stops) > most {
		return lipgloss.Blend1D(steps, stops...)
	}

	k := rampKey{steps: steps}

	for i, c := range stops {
		if c == nil {
			return lipgloss.Blend1D(steps, stops...)
		}

		r, g, b, a := c.RGBA()
		k.stops[i] = [4]uint32{r, g, b, a + 1}
	}

	if r, ok := ramps[k]; ok {
		return r
	}

	r := lipgloss.Blend1D(steps, stops...)
	if len(r) == 0 {
		r = []color.Color{stops[len(stops)-1]}
	}

	ramps[k] = r

	return r
}

// Most is the highest activity of several parts of a screen.
func Most(levels ...Activity) Activity {
	out := Still
	for _, l := range levels {
		out = max(out, l)
	}

	return out
}

// ActivityOf is the activity of a screen, Still for one that does not
// move.
func ActivityOf(s Screen) Activity {
	if a, ok := s.(Animator); ok {
		return a.Activity()
	}

	return Still
}

// PhaseOf is the phase of a screen, 0 for one without phases.
func PhaseOf(s Screen) int {
	if p, ok := s.(Phased); ok {
		return p.Phase()
	}

	return 0
}

// WorkingOf reports whether a screen is at work.
func WorkingOf(s Screen) bool {
	if w, ok := s.(Worker); ok {
		return w.Working()
	}

	return false
}
