package shell

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// Motion of the frame and the main screen.
const (
	// restAfter is how long the main screen keeps its ambient life
	// (the drifting gradient) after the last key: then it stands still
	// and costs nothing.
	restAfter = 45 * time.Second
	// arriveTime is how long the band of the chosen module takes to
	// wipe in.
	arriveTime = 450 * time.Millisecond
	// Springs: the cursor glides; the free space fills slowly.
	glideFreq, glideDamp = 16.0, 0.8
	fillFreq, fillDamp   = 4.0, 1.0
	// driftPeriod is how many seconds the gradient of the chosen
	// module's band takes to drift once across.
	driftPeriod = 7.0
	// shimmerRate is how fast the rule under the title runs while
	// work is going on.
	shimmerRate = 0.8
)

// look is what moves in the frame and on the main screen.
type look struct {
	clock   ui.Clock
	opened  time.Time
	lastKey time.Time
	glide   ui.Spring
	arrived ui.Pulse
	disk    ui.Spring
	facts   facts
}

func newLook() look {
	now := time.Now()
	l := look{
		opened:  now,
		lastKey: now,
		glide:   ui.NewSpring(glideFreq, glideDamp, 0),
		disk:    ui.NewSpring(fillFreq, fillDamp, 0),
	}

	return l
}

// moved glides the cursor to its new module and wipes its band in.
func (l *look) moved(cursor int) {
	l.glide.Set(float64(cursor))
	l.arrived.Start(arriveTime)
}

func (l *look) step(n int) {
	for _, s := range []*ui.Spring{&l.glide, &l.disk} {
		s.Step(n)
	}
}

// seconds is the time since the interface opened, for ambient motion.
func (l *look) seconds() float64 { return time.Since(l.opened).Seconds() }

// activity is how often frames are needed.
func (a *App) activity() ui.Activity {
	l := &a.look
	level := ui.Still

	if l.glide.Moving() || l.disk.Moving() || l.arrived.Running() {
		level = ui.Active
	}

	switch {
	case a.screen != nil:
		if an, ok := a.screen.(ui.Animator); ok {
			level = max(level, an.Activity())
		}

		if a.busy() {
			level = max(level, ui.Ambient) // the rule shimmers
		}
	case !a.help && time.Since(l.lastKey) < restAfter:
		level = max(level, ui.Ambient) // the band drifts
	}

	return level
}

// busy reports whether the open screen is working: scanning, checking,
// cleaning.
func (a *App) busy() bool {
	if a.screen == nil {
		return false
	}

	if w, ok := a.screen.(ui.Worker); ok && w.Working() {
		return true
	}

	return a.screen.Busy()
}

// drift is the phase of the gradient of the chosen module's band: it
// moves while the main screen is alive and rests after.
func (a *App) drift() float64 {
	if !ui.Motion() {
		return 0
	}

	t := a.look.seconds()
	if a.screen == nil && time.Since(a.look.lastKey) >= restAfter {
		t = a.look.lastKey.Add(restAfter).Sub(a.look.opened).Seconds()
	}

	return t / driftPeriod
}

// facts are what the masthead says about the Mac: read once, off the
// interface thread, changing nothing.
type facts struct {
	loaded      bool
	size, free  int64
	lastRun     time.Time
	lastModules string
}

type factsMsg facts

func (a *App) loadFacts() tea.Cmd {
	e, volume := a.deps.Env, a.hooks.Volume
	if volume == nil {
		volume = systemVolume
	}

	return func() tea.Msg {
		f := facts{loaded: true}
		f.size, f.free = volume(e.HomePath())

		if h, err := safedelete.ReadHistory(e); err == nil && len(h.Runs) > 0 {
			f.lastRun = h.Runs[0].Time
			f.lastModules = strings.Join(h.Runs[0].Modules, ", ")
		}

		return factsMsg(f)
	}
}

// systemVolume is the size and the free space of the volume a path is on,
// as the system tells.
func systemVolume(path string) (int64, int64) {
	var st unix.Statfs_t
	if unix.Statfs(path, &st) != nil {
		return 0, 0
	}

	return whole(st.Blocks) * whole(st.Bsize), whole(st.Bavail) * whole(st.Bsize)
}

// whole is a field of statfs as an int64: its types differ between
// systems (the block size is a uint32 on macOS, an int64 on Linux).
func whole[T ~int64 | ~uint64 | ~uint32 | ~int32](v T) int64 {
	return int64(v)
}

// ago says how long ago something was, briefly.
func ago(d time.Duration) string {
	const day = 24 * time.Hour

	switch {
	case d < time.Minute:
		return i18n.T("shell.ago_now")
	case d < time.Hour:
		return i18n.N("shell.ago_minutes", int(d.Minutes()))
	case d < 2*day:
		return i18n.N("shell.ago_hours", int(d.Hours()))
	default:
		return i18n.N("shell.ago_days", int(d/day))
	}
}
