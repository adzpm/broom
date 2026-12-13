package uninstall

import (
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/ui"
)

// frame hands a frame to the open flow.
func (s *screen) frame(msg ui.FrameMsg) tea.Cmd {
	if s.sub == nil {
		s.band.Frame(msg)

		return nil
	}

	var cmd tea.Cmd

	s.sub, cmd = s.sub.Update(msg)

	return closing(cmd)
}

// Activity tells the frame how often this screen needs frames.
func (s *screen) Activity() ui.Activity {
	if s.sub != nil {
		return ui.ActivityOf(s.sub)
	}

	return s.band.Activity()
}

// Working reports whether the screen is looking for applications,
// measuring them, or its flow is at work.
func (s *screen) Working() bool {
	if s.sub != nil {
		return ui.WorkingOf(s.sub)
	}

	return s.loading || s.measuring
}

// Phase is the view on screen, so that a new one is brought in.
func (s *screen) Phase() int {
	const flows = 10 // past the list's own phases

	if s.sub != nil {
		return flows + ui.PhaseOf(s.sub)
	}

	if s.loading {
		return 1
	}

	return 0
}
