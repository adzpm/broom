package diskusage

import (
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/ui"
)

// frame hands a frame to the confirmation, when one is open.
func (s *Screen) frame(msg ui.FrameMsg) tea.Cmd {
	s.band.Frame(msg)
	s.pickBand.Frame(msg)

	if s.child == nil {
		return nil
	}

	_, cmd := s.child.Update(msg)

	return relay(cmd)
}

// Activity tells the frame how often this screen needs frames.
func (s *Screen) Activity() ui.Activity {
	if s.child != nil {
		return s.child.Activity()
	}

	return ui.Most(s.band.Activity(), s.pickBand.Activity())
}

// Working reports whether the screen is measuring, or its
// confirmation is at work.
func (s *Screen) Working() bool {
	if s.child != nil {
		return s.child.Working()
	}

	return s.state == stateScanning
}

// Phase is the view on screen, so that a new one is brought in.
func (s *Screen) Phase() int {
	const flows = 10 // room for the states of the screen itself

	if s.child != nil {
		return flows + s.child.Phase()
	}

	return int(s.state)
}
