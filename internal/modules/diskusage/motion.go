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

// Working reports whether the screen is measuring, waiting for macOS
// to say what it knows of the volume, or its confirmation is at work.
func (s *Screen) Working() bool {
	if s.child != nil {
		return s.child.Working()
	}

	return s.state == stateScanning || s.space.Asking
}
