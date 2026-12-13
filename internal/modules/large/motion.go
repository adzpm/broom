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
