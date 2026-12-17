package screens

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/adzpm/broom/internal/cli"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/modules/diskusage"
	"github.com/adzpm/broom/internal/shell"
)

// ErrStuck is returned when work on a screen does not end.
var ErrStuck = errors.New("the screen is still at work")

// The disk of every capture: the masthead says how much of a volume is
// free, and a capture does not change with the machine it is made on.
const (
	volumeSize = 494_000_000_000
	volumeFree = 163_000_000_000
)

// fixedVolume is the answer of the system about any volume: the same
// disk as the masthead says.
func fixedVolume(string) (diskusage.Volume, error) {
	return diskusage.Volume{
		Capacity: volumeSize, Free: volumeFree, Available: volumeFree, Type: "apfs", Mount: "/System/Volumes/Data",
	}, nil
}

const (
	// tick is how far the clock of the interface moves for each key:
	// runs that follow each other do not share a name, and a time on a
	// screen says which came first. A key is a second; the work after
	// it takes none.
	tick = time.Second

	// DefaultGrace is how long a command that was just started may take
	// to answer, when the screen is not at work: those are the quick
	// ones (leave the screen, read the facts of the masthead). A command
	// that takes longer is a timer, which is of no use here: motion is
	// off, and what it would redraw is drawn when the screen is. Where
	// the clock stands still until everything waits (testing/synctest)
	// it takes no time at all, and nothing is missed.
	DefaultGrace = 25 * time.Millisecond

	// patience is how long work may take: a scan of the sandbox takes
	// a blink.
	patience = time.Minute
)

// Clock is the time of the interface: it starts at Pin and moves one
// second with each key, and never by itself. The elapsed time of a scan
// is therefore the same, 0.0s, in every capture.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// Now reads the clock.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *Clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
}

// Options are what a session needs.
type Options struct {
	// Sandbox is the sandbox the interface works in.
	Sandbox string
	// Language is the tag of the language ("en", "ru", "en-XA"); it is
	// BROOM_LANG of the run.
	Language string
	// Cols and Rows are the size of the window.
	Cols, Rows int
	// Grace is the time the quick commands of a key are given to answer
	// (DefaultGrace when zero).
	Grace time.Duration
}

// Session is the real interface of broom, running without a terminal:
// keys go in, and what it draws comes out.
type Session struct {
	app   *shell.App
	clock *Clock
	opts  Options

	// Commands of the interface run on goroutines of their own, as they
	// do under a program; their answers come back through results.
	results chan result
	quit    chan struct{}
	running sync.WaitGroup
	next    int
	live    map[int]int // commands not answered yet, and the key they were started by
	step    int         // the key that is being handled
	decoder uv.EventDecoder
}

type result struct {
	id  int
	msg tea.Msg
}

// Start opens the interface and waits for what it reads at the start.
func Start(o Options) (*Session, error) {
	e, err := env.Sandbox(o.Sandbox)
	if err != nil {
		return nil, err
	}

	clock := &Clock{now: Pin}
	e.Now = clock.Now

	getenv := func(name string) string {
		if name == "BROOM_LANG" {
			return o.Language
		}

		return ""
	}

	diskusage.VolumeOf = fixedVolume

	app, err := cli.New(
		cli.WithEnv(e),
		cli.WithLocale(getenv, nil),
		cli.WithVolume(func(string) (int64, int64) { return volumeSize, volumeFree }),
	).Shell()
	if err != nil {
		return nil, err
	}

	if o.Grace == 0 {
		o.Grace = DefaultGrace
	}

	s := &Session{
		app:     app,
		clock:   clock,
		opts:    o,
		results: make(chan result, 64),
		quit:    make(chan struct{}),
		live:    map[int]int{},
	}

	s.handle(tea.WindowSizeMsg{Width: o.Cols, Height: o.Rows})
	s.spawn(app.Init())

	if err := s.settle(); err != nil {
		s.end()

		return nil, err
	}

	return s, nil
}

// Close ends the session: commands that are still out are let go.
func (s *Session) end() { close(s.quit) }

// Finish ends the session and waits for the commands that are still out
// to return, timers included: where the clock stands still until all
// wait (testing/synctest) that takes no time, and nothing is left
// running when the test of a screen is over.
func (s *Session) finish() {
	close(s.quit)
	s.running.Wait()
}

// spawn runs a command the interface returned.
func (s *Session) spawn(cmd tea.Cmd) {
	if cmd == nil {
		return
	}

	s.next++
	id := s.next
	s.live[id] = s.step

	s.running.Go(func() {
		msg := cmd()

		select {
		case s.results <- result{id: id, msg: msg}:
		case <-s.quit:
		}
	})
}

// handle gives a message to the interface and starts what it asks for.
func (s *Session) handle(msg tea.Msg) {
	switch msg := msg.(type) {
	case nil, tea.QuitMsg:
		return
	case tea.BatchMsg:
		for _, cmd := range msg {
			s.spawn(cmd)
		}

		return
	}

	_, cmd := s.app.Update(msg)
	s.spawn(cmd)

	// A program draws after every message, and what a screen draws can
	// move it: a list that follows its cursor finds its place in the
	// window when it is drawn.
	s.app.View()
}

// settle waits until the interface has nothing more to say about the
// last key: the screen is no longer at work (a scan is done), and the
// quick commands that were started have answered.
func (s *Session) settle() error {
	deadline := time.NewTimer(patience)
	defer deadline.Stop()

	for {
		working := s.app.Working()

		if !working && !s.fresh() {
			return nil
		}

		var (
			wait <-chan time.Time
			t    *time.Timer
		)

		if !working {
			// Only commands of this key are out, and the screen is
			// idle: they are quick, or timers.
			t = time.NewTimer(s.opts.Grace)
			wait = t.C
		}

		select {
		case r := <-s.results:
			stop(t)
			delete(s.live, r.id)
			s.handle(r.msg)
		case <-wait:
			// Timers: of no use in a capture. They are let be, and
			// their answers are heard with the next key.
			s.step++

			return nil
		case <-deadline.C:
			stop(t)

			return ErrStuck
		}
	}
}

// stop stops a timer, if there is one.
func stop(t *time.Timer) {
	if t != nil {
		t.Stop()
	}
}

// fresh reports whether a command of the key being handled is out.
func (s *Session) fresh() bool {
	for _, step := range s.live {
		if step == s.step {
			return true
		}
	}

	return false
}

// hear takes the answers that came in the meantime, without waiting.
func (s *Session) hear() {
	for {
		select {
		case r := <-s.results:
			delete(s.live, r.id)
			s.handle(r.msg)
		default:
			return
		}
	}
}

// Send types bytes as a terminal would send them, and settles.
func (s *Session) send(input []byte) error {
	s.step++
	s.clock.advance(tick)
	s.hear()

	for len(input) > 0 {
		n, ev := s.decoder.Decode(input)
		if n <= 0 {
			break
		}

		input = input[n:]

		if k, ok := ev.(uv.KeyPressEvent); ok {
			s.handle(tea.KeyPressMsg(k))
		}
	}

	return s.settle()
}

// Resize changes the size of the window.
func (s *Session) resize(cols, rows int) error {
	s.opts.Cols, s.opts.Rows = cols, rows
	s.step++
	s.handle(tea.WindowSizeMsg{Width: cols, Height: rows})

	return s.settle()
}

// Wait is the "@" of screens.sh: there is no sleep to give, a key waits
// until the work it started is over.
func (s *Session) wait() error { return s.settle() }

// keyNames are the keys tmux is given by name, and what a terminal
// sends for each.
var keyNames = map[string]string{
	"Enter":  "\r",
	"Escape": "\x1b",
	"Space":  " ",
	"Tab":    "\t",
	"BSpace": "\x7f",
	"Up":     "\x1b[A",
	"Down":   "\x1b[B",
	"Right":  "\x1b[C",
	"Left":   "\x1b[D",
	"Home":   "\x1b[H",
	"End":    "\x1b[F",
}

// Key presses a key as screens.sh names it for tmux send-keys: a name
// (Enter, Escape, Space, Down, BSpace...), or one character.
func (s *Session) pressKey(name string) error {
	if seq, ok := keyNames[name]; ok {
		return s.send([]byte(seq))
	}

	if utf8.RuneCountInString(name) != 1 {
		return fmt.Errorf("%w: %q", ErrUnknownKey, name)
	}

	return s.send([]byte(name))
}

// Type types text, as tmux send-keys -l does.
func (s *Session) typeText(text string) error {
	return s.send([]byte(strings.ReplaceAll(text, "\n", "\r")))
}

// ErrUnknownKey is returned for a key name that is not known.
var ErrUnknownKey = errors.New("unknown key")

// View is what the interface draws now.
func (s *Session) view() tea.View {
	s.hear()

	return s.app.View()
}

// Size is the size of the window.
func (s *Session) size() (int, int) { return s.opts.Cols, s.opts.Rows }
