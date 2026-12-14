package screens

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/ui"
)

// ErrToken is returned for a key that is not one.
var ErrToken = errors.New("cannot press")

// Runner captures screens in the sandboxes of a fixture.
type Runner struct {
	Fixture *Fixture
	// Isolate runs the interface where the clock stands still until
	// every goroutine waits, which takes the guessing out of what to
	// wait for: tests give it testing/synctest. Nil runs the interface
	// as it is, in real time.
	Isolate func(func())
	// Grace is the time quick commands are given (see Options).
	Grace time.Duration
}

// Capture opens the interface in a sandbox of the fixture, presses the
// keys of the screen, and draws what it shows. Nothing is slept: each
// key waits for the work it started.
func (r *Runner) Capture(sc Screen, language string) (Drawing, error) {
	sandbox, err := r.Fixture.fresh()
	if err != nil {
		return Drawing{}, err
	}

	if sc.Before != "" {
		if err := bash(sandbox, sc.Before); err != nil {
			return Drawing{}, fmt.Errorf("before: %w", err)
		}
	}

	var d Drawing

	play := func() { d, err = r.play(sandbox, sc, language) }

	if r.Isolate != nil {
		r.Isolate(play)
	} else {
		play()
	}

	return d, err
}

func (r *Runner) play(sandbox string, sc Screen, language string) (Drawing, error) {
	// Colors off for the screens that say so: it is what puts the pointer
	// on the row of the cursor, as NO_COLOR does in a terminal.
	ui.SetMonochrome(sc.NoColor)

	s, err := Start(Options{Sandbox: sandbox, Language: language, Cols: sc.Cols, Rows: sc.Rows, Grace: r.Grace})
	if err != nil {
		return Drawing{}, err
	}

	if r.Isolate != nil {
		defer s.finish()
	} else {
		defer s.end()
	}

	for _, token := range sc.Keys {
		if err := press(s, sandbox, token); err != nil {
			return Drawing{}, fmt.Errorf("%q: %w", token, err)
		}
	}

	return s.draw(r.Fixture.Sandbox, r.Fixture.Token, sc.NoColor), nil
}

// press does what a token of screens.sh says (see key there).
func press(s *Session, sandbox, token string) error {
	switch {
	case token == "@":
		return s.wait()
	case strings.HasPrefix(token, "%"):
		return fmt.Errorf("%w: waiting for time to pass is for a terminal", ErrToken)
	case strings.HasPrefix(token, "^"):
		cols, rows, ok := strings.Cut(token[1:], "x")

		c, errC := strconv.Atoi(cols)
		r, errR := strconv.Atoi(rows)

		if !ok || errC != nil || errR != nil {
			return ErrToken
		}

		return s.resize(c, r)
	case strings.HasPrefix(token, "!"):
		return bash(sandbox, token[1:])
	case strings.HasPrefix(token, "="):
		return s.typeText(token[1:])
	case strings.HasPrefix(token, ">"):
		return moveTo(s, sandbox, token[1:])
	}

	return s.pressKey(token)
}

// bash runs a command on the sandbox, as screens.sh does: the sandbox
// is S, and H its home folder.
func bash(sandbox, command string) error {
	cmd := exec.CommandContext(context.Background(), "bash", "-c", command)

	cmd.Env = append(os.Environ(), "S="+sandbox, "H="+sandbox+"/Users/sandbox")

	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w\n%s", err, out)
	}

	return nil
}

// moveTo moves the cursor of a list, sorted by name, down to name:
// "folder|name", the entry the folder has.
func moveTo(s *Session, sandbox, spec string) error {
	dir, name, ok := strings.Cut(spec, "|")
	if !ok {
		return ErrToken
	}

	dir = strings.NewReplacer("$H", sandbox+"/Users/sandbox", "$S", sandbox).Replace(dir)

	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}

	// ls -A | LC_ALL=C sort -f
	sort.SliceStable(names, func(i, j int) bool {
		return strings.ToUpper(names[i]) < strings.ToUpper(names[j])
	})

	for i, n := range names {
		if n == name {
			for range i {
				if err := s.pressKey("Down"); err != nil {
					return err
				}
			}

			return nil
		}
	}

	return fmt.Errorf("%w: %q is not in %s", ErrToken, name, dir)
}
