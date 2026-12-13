package undo

import "github.com/adzpm/broom/internal/ui"

// frame advances what moves: the list of runs.
func (s *Screen) frame(msg ui.FrameMsg) { s.tree.Frame(msg) }

// Activity tells the frame how often this screen needs frames.
func (s *Screen) Activity() ui.Activity {
	if s.state == stateConfirm {
		return max(s.tree.Activity(), ui.Ambient) // the button breathes
	}

	return s.tree.Activity()
}

// Working reports whether the screen is reading the log or restoring.
func (s *Screen) Working() bool { return s.state == stateLoading || s.state == stateRestoring }

// Phase is the view on screen, so that a new one is brought in.
func (s *Screen) Phase() int { return int(s.state) }
