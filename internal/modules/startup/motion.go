package startup

import "github.com/adzpm/broom/internal/ui"

// frame advances what moves: the list.
func (s *screen) frame(msg ui.FrameMsg) { s.tree.Frame(msg) }

// Activity tells the frame how often this screen needs frames.
func (s *screen) Activity() ui.Activity {
	if s.state == stateConfirm {
		return max(s.tree.Activity(), ui.Ambient) // the button breathes
	}

	return s.tree.Activity()
}

// Working reports whether the screen is reading or changing items.
func (s *screen) Working() bool { return s.state == stateScanning || s.state == stateWorking }

// Phase is the view on screen, so that a new one is brought in.
func (s *screen) Phase() int { return int(s.state) }
