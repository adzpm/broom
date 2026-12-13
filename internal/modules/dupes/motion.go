package dupes

import "github.com/adzpm/broom/internal/ui"

// frame advances what moves: the review tree.
func (s *Screen) frame(msg ui.FrameMsg) {
	s.tree.Frame(msg)
	s.band.Frame(msg)
}

// Activity tells the frame how often this screen needs frames.
func (s *Screen) Activity() ui.Activity {
	level := ui.Most(s.tree.Activity(), s.band.Activity())
	if s.state == stateConfirm {
		level = max(level, ui.Ambient) // the button breathes
	}

	return level
}

// Working reports whether the screen is searching or moving files.
func (s *Screen) Working() bool { return s.state == stateSearching || s.state == stateMoving }

// Phase is the view on screen, so that a new one is brought in.
func (s *Screen) Phase() int { return int(s.state) }
