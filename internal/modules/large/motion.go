package large

import (
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/ui"
)

// frame hands a frame to the flow.
func (s *Screen) frame(msg ui.FrameMsg) tea.Cmd {
	_, cmd := s.flow.Update(msg)

	return cmd
}

// Activity tells the frame how often this screen needs frames.
func (s *Screen) Activity() ui.Activity { return s.flow.Activity() }

// Working reports whether the flow is at work.
func (s *Screen) Working() bool { return s.flow.Working() }

// Phase is the view on screen, so that a new one is brought in: the
// flow's, or the form of the limits over it.
func (s *Screen) Phase() int {
	const form = 10 // past the flow's phases

	if s.form != nil {
		return form
	}

	return s.flow.Phase()
}
