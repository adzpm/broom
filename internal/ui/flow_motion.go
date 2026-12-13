package ui

import (
	"math"
	"math/rand/v2"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/harmonica"

	"github.com/adzpm/broom/internal/safedelete"
)

// Springs of a flow, in radians per second: higher is quicker. A
// damping of 1 settles without overshoot.
const (
	countFreq, countDamp       = 7.0, 1.0 // numbers that count
	progressFreq, progressDamp = 5.0, 1.0 // progress
	freedFreq                  = 3.5      // the freed space counts up slower
	bumpTime                   = 350 * time.Millisecond
	burstTime                  = 1600 * time.Millisecond
	// dustCount is how many specks a clean throws.
	dustCount = 36
)

// flowAnim is what moves on a flow's screens.
type flowAnim struct {
	opened time.Time
	size   Spring
	scan   Spring
	bytes  Spring
	clean  Spring
	freed  Spring
	bump   Pulse
	burst  Pulse
	dust   []speck
	last   int64 // the selected size at the last key
}

// speck is one piece of dust in the burst of a summary.
type speck struct {
	p     *harmonica.Projectile
	glyph string
	hue   float64
}

func newFlowAnim() flowAnim {
	return flowAnim{
		opened: time.Now(),
		size:   NewSpring(countFreq, countDamp, 0),
		scan:   NewSpring(progressFreq, progressDamp, 0),
		bytes:  NewSpring(countFreq, countDamp, 0),
		clean:  NewSpring(progressFreq, progressDamp, 0),
		freed:  NewSpring(freedFreq, countDamp, 0),
	}
}

func (a *flowAnim) springs() []*Spring {
	return []*Spring{&a.size, &a.scan, &a.bytes, &a.clean, &a.freed}
}

// seconds is the time since the current work started.
func (a *flowAnim) seconds() float64 { return time.Since(a.opened).Seconds() }

// NewSpinner is the spinner of the interface: bristles that sweep.
func NewSpinner(th Theme) spinner.Model {
	const fps = 9

	s := spinner.New(spinner.WithSpinner(spinner.Spinner{
		Frames: []string{"╲  ", "╲╲ ", "╲╲╲", " ╲╲", "  ╲", "   "},
		FPS:    time.Second / fps,
	}))
	s.Style = th.Hot

	return s
}

// SpinnerTick starts a spinner, unless motion is off: then it stands.
func SpinnerTick(s spinner.Model) tea.Cmd {
	if !Motion() {
		return nil
	}

	return s.Tick
}

// Activity tells the shell how often to send frames.
func (f *Flow) Activity() Activity {
	level := f.tree.Activity()

	for _, s := range f.anim.springs() {
		if s.Moving() {
			return Active
		}
	}

	if f.anim.bump.Running() || f.anim.burst.Running() {
		return Active
	}

	if f.waiting() || f.state == stateConfirm {
		// The dust of the lane stirs; the button breathes.
		level = max(level, Ambient)
	}

	return level
}

// Working reports whether the flow is at work: scanning, checking,
// cleaning.
func (f *Flow) Working() bool { return f.waiting() }

// Phase identifies the view the flow shows, so that the frame can
// bring a new one in.
func (f *Flow) Phase() int { return int(f.state) }

// frame advances what moves.
func (f *Flow) frame(msg FrameMsg) {
	steps := max(msg.Steps, 1)

	f.follow()

	for _, s := range f.anim.springs() {
		s.Step(steps)
	}

	for _, d := range f.anim.dust {
		for range steps {
			d.p.Update()
		}
	}

	f.tree.Frame(msg)
}

func (f *Flow) scanStarted() {
	f.anim.scan.Jump(0)
	f.anim.bytes.Jump(0)
	f.anim.opened = time.Now()
}

func (f *Flow) reviewStarted() {
	size := f.selectedSize()
	f.anim.size.Jump(0)
	f.anim.size.Set(float64(size))
	f.anim.last = size
}

// totalChanged counts the selected size to its new value, and kicks
// the chip that shows it.
func (f *Flow) totalChanged() {
	size := f.selectedSize()
	if size == f.anim.last {
		return
	}

	f.anim.last = size
	f.anim.size.Set(float64(size))
	f.anim.bump.Start(bumpTime)
}

// follow sets what the progress springs go to, from the work in hand.
// It runs on every frame, and on every refresh of the progress: with
// motion off there are no frames, and the springs jump to it.
func (f *Flow) follow() {
	switch f.state {
	case stateScanning:
		p := f.progress.snapshot()
		if p.total > 0 {
			f.anim.scan.Set(float64(p.done) / float64(p.total))
		}

		f.anim.bytes.Set(float64(p.bytes))
	case stateCleaning:
		p := f.cleaning.snapshot()
		if p.total > 0 {
			f.anim.clean.Set(float64(p.done) / float64(p.total))
		}

		f.anim.freed.Set(float64(p.freed))
	case stateReview, stateChecking, stateConfirm, stateSummary:
	}
}

// selectedSize is the size of what is checked.
func (f *Flow) selectedSize() int64 {
	_, _, size, _ := f.tree.Totals() //nolint:dogsled // one of the four

	return size
}

func (f *Flow) cleanStarted() {
	f.anim.clean.Jump(0)
	f.anim.freed.Jump(0)
	f.anim.opened = time.Now()
}

// summaryStarted counts the freed space up from zero and, when
// anything was freed, throws a burst of dust from the number.
func (f *Flow) summaryStarted() {
	o := tally(f.results)
	freed := o.freed + o.trashedSize

	f.anim.freed.Jump(0)
	f.anim.freed.Set(float64(freed))
	f.anim.opened = time.Now()
	f.anim.dust = nil

	if !Motion() || f.runErr != nil || freed == 0 {
		return
	}

	f.anim.burst.Start(burstTime)

	glyphs := []string{"✦", "·", "•", "∙", "*", "˚", "◦"}
	rng := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 1)) //nolint:gosec // decoration, not secrecy

	// A fan upwards; cells are twice as tall as wide, so the specks fly
	// twice as fast across as up. Speeds in cells per second.
	const (
		minSpeed, spread = 0.4, 0.6
		across, up       = 18.0, 9.0
		gravity          = 14.0
	)

	for range dustCount {
		angle := rng.Float64() * math.Pi
		speed := minSpeed + rng.Float64()*spread
		vel := harmonica.Vector{X: math.Cos(angle) * speed * across, Y: -math.Sin(angle) * speed * up}

		f.anim.dust = append(f.anim.dust, speck{
			p:     harmonica.NewProjectile(frameStep, harmonica.Point{}, vel, harmonica.Vector{Y: gravity}),
			glyph: glyphs[rng.IntN(len(glyphs))],
			hue:   rng.Float64(),
		})
	}
}

// demoPace slows scans and cleans down, for recordings only: a build
// with the "demo" tag sets it. Ordinary builds never wait.
var demoPace time.Duration

// paced wraps the scan's progress for a recording.
func paced(record func(ScanEvent)) func(ScanEvent) {
	if demoPace <= 0 {
		return record
	}

	return func(ev ScanEvent) {
		record(ev)

		if ev.Finding != nil {
			time.Sleep(demoPace)
		}
	}
}

// pacedClean wraps the clean's progress for a recording.
func pacedClean(record func(safedelete.Result)) func(safedelete.Result) {
	if demoPace <= 0 {
		return record
	}

	return func(r safedelete.Result) {
		record(r)
		time.Sleep(2 * demoPace) //nolint:mnd // a clean shows each entry a little longer
	}
}
