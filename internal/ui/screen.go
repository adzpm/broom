// Package ui holds the pieces every module's screen is built from:
// the theme, the checkbox tree, the confirmation, progress and summary
// views, and Flow, which chains them into the usual scan, review,
// confirm, clean, summary sequence.
package ui

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/safedelete"
)

// ScanEvent is one step of progress a scan reports.
type ScanEvent struct {
	// Done and Total count units of work: entries measured so far, and
	// entries known. Total may grow while the scan discovers more.
	Done, Total int
	// Current names what the scan is looking at.
	Current string
	// Finding is set when an entry is ready to show.
	Finding *core.Finding
}

// Deps is what the shell hands to a module's screen.
type Deps struct {
	Env    env.Env
	Config config.Config
	Engine *safedelete.Engine
	// Dark tells whether the terminal background is dark when the
	// screen is created. Screens follow later changes through
	// tea.BackgroundColorMsg.
	Dark bool
}

// Screen is one full view inside the shell. The shell draws the frame
// (title bar and key hints) and gives the screen the space between.
type Screen interface {
	// Init returns the command to run when the screen opens.
	Init() tea.Cmd
	// Update handles a message. To leave the screen, return Back.
	Update(msg tea.Msg) (Screen, tea.Cmd)
	// View renders the screen into exactly width columns and height rows.
	View(width, height int) string
	// Title is shown in the title bar next to the application name.
	Title() string
	// Status is a short remark for the right side of the title bar.
	Status() string
	// Keys lists the bindings available right now: the first group is
	// shown in the footer, all groups in the help overlay.
	Keys() [][]key.Binding
	// Capturing reports whether the screen is taking text input, so
	// that the shell does not treat letters as its own shortcuts.
	Capturing() bool
	// Busy reports whether the screen is changing the disk right now.
	// The shell does not quit a busy screen; it asks it to stop.
	Busy() bool
}

// BackMsg asks the shell to close the current screen.
type BackMsg struct{}

// Back is the command a screen returns to close itself.
func Back() tea.Msg { return BackMsg{} }

// Worker is implemented by screens that can tell when they are at
// work (scanning, measuring, checking), not only when they change the
// disk: the frame shows it.
type Worker interface {
	Working() bool
}

// Phased is implemented by screens with views of their own (a list, a
// confirmation, a summary): a change of phase brings the new view in.
type Phased interface {
	Phase() int
}
