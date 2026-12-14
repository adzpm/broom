// Package shell is the frame of the terminal interface: the main
// screen that lists the modules, the title bar, the key hints, the
// help overlay, and the routing of messages to the open screen.
package shell

import (
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/settings"
	"github.com/adzpm/broom/internal/ui"
)

const (
	// Name is the application name shown in the title bar.
	Name = "broom"

	// The smallest terminal the interface is drawn in.
	minWidth, minHeight = 50, 12
)

type keys struct {
	Up, Down, Open, Settings, Help, Quit, Force, CloseHelp key.Binding
}

func defaultKeys() keys {
	return keys{
		Up:        key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.up"))),
		Down:      key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.down"))),
		Open:      key.NewBinding(key.WithKeys("enter", "right", "l"), key.WithHelp("enter", i18n.T("keys.open"))),
		Settings:  key.NewBinding(key.WithKeys("s", ","), key.WithHelp("s", i18n.T("keys.settings"))),
		Help:      key.NewBinding(key.WithKeys("?"), key.WithHelp("?", i18n.T("keys.help"))),
		Quit:      key.NewBinding(key.WithKeys("q"), key.WithHelp("q", i18n.T("keys.quit"))),
		Force:     key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", i18n.T("keys.quit"))),
		CloseHelp: key.NewBinding(key.WithKeys("?", "esc", "q"), key.WithHelp("?/esc", i18n.T("keys.close_help"))),
	}
}

// Hooks are what the settings screen needs from whoever started the
// interface.
type Hooks struct {
	// Speak is the language for a setting of the language ("" for the
	// system's): the flag and the variable still win over it.
	Speak func(setting string) string
	// Reload reads the configuration again, checked as at start.
	Reload func(e env.Env) config.Config
	// ReducedMotion is the setting "Reduce motion" of macOS.
	ReducedMotion bool
	// Volume tells the size and the free space of the volume a path is
	// on, for the masthead. Nil asks the system; the captures of the
	// screens give it a fixed answer.
	Volume func(path string) (size, free int64)
}

// App is the root model of the terminal interface.
type App struct {
	modules []module.Module
	deps    ui.Deps
	theme   ui.Theme
	keys    keys

	width, height int
	cursor        int
	top           int       // first module on screen when the list scrolls
	screen        ui.Screen // nil on the main screen
	help          bool

	// look is what moves: the clock, the cursor, the band.
	look look

	hooks Hooks
}

// New builds the interface over the given modules.
func New(modules []module.Module, deps ui.Deps) *App {
	return &App{
		modules: modules,
		deps:    deps,
		theme:   ui.NewTheme(deps.Dark),
		keys:    defaultKeys(),
		look:    newLook(),
	}
}

// SetHooks gives the settings screen what it needs.
func (a *App) SetHooks(h Hooks) { a.hooks = h }

// Init asks the terminal for its background color, so the theme can
// follow it, and reads what the masthead shows.
func (a *App) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, a.loadFacts(), a.look.clock.Want(a.activity()))
}

// Update routes a message, and asks for the next frame while anything
// moves.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if f, ok := msg.(ui.FrameMsg); ok {
		frame, live := a.look.clock.Got(f)
		if !live {
			return a, nil // a frame that a quicker one replaced
		}

		a.look.step(frame.Steps)
		msg = frame
	}

	if _, ok := msg.(tea.KeyPressMsg); ok {
		a.look.lastKey = time.Now()
	}

	model, cmd := a.update(msg)

	return model, tea.Batch(cmd, a.look.clock.Want(a.activity()))
}

// View draws the frame around the main screen or the open screen.
func (a *App) View() tea.View {
	view := tea.NewView(a.render())
	view.AltScreen = true
	view.WindowTitle = Name

	return view
}

// Working reports whether the open screen is at work: scanning,
// measuring, checking or cleaning. Whoever drives the interface
// without a terminal waits on it.
func (a *App) Working() bool { return a.busy() }

// openSettings opens the settings screen.
func (a *App) openSettings() tea.Cmd {
	a.screen = settings.New(settings.Options{
		Modules: a.modules, Deps: a.deps, Speak: a.hooks.Speak, Reload: a.hooks.Reload,
		ReducedMotion: a.hooks.ReducedMotion,
	})

	return a.screen.Init()
}

// settingsChanged puts new settings in force: the configuration the
// modules get, the engine with its exclusions, and the language of the
// frame. (The settings screen set the language and motion already.)
func (a *App) settingsChanged(msg settings.ChangedMsg) {
	a.deps.Config = msg.Config
	a.deps.Engine = safedelete.New(a.deps.Env, safedelete.WithExclusions(msg.Config.Exclude))
	a.theme = ui.NewTheme(a.deps.Dark)
	a.keys = defaultKeys()
}

// key handles the shell's own shortcuts. It reports false for keys
// that belong to the open screen.
func (a *App) key(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	busy := a.screen != nil && a.screen.Busy()

	switch {
	case key.Matches(msg, a.keys.Force):
		if busy {
			return nil, false // the screen stops the removal first
		}

		return tea.Quit, true
	case a.help:
		if key.Matches(msg, a.keys.CloseHelp) {
			a.help = false
		}

		return nil, true
	case a.screen != nil && a.screen.Capturing():
		return nil, false
	case key.Matches(msg, a.keys.Help):
		a.help = true

		return nil, true
	case key.Matches(msg, a.keys.Quit):
		if busy {
			return nil, false
		}

		return tea.Quit, true
	case a.screen != nil:
		return nil, false
	}

	return a.homeKey(msg), true
}

// homeKey handles a key on the main screen.
func (a *App) homeKey(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(msg, a.keys.Up):
		a.cursor = max(a.cursor-1, 0)
		a.look.moved(a.cursor)
	case key.Matches(msg, a.keys.Down):
		a.cursor = min(a.cursor+1, len(a.modules)-1)
		a.look.moved(a.cursor)
	case key.Matches(msg, a.keys.Settings):
		return a.openSettings()
	case key.Matches(msg, a.keys.Open):
		if a.cursor < len(a.modules) {
			a.screen = a.modules[a.cursor].Screen(a.deps)

			return a.screen.Init()
		}
	}

	return nil
}

// update routes a message to the shell or the open screen.
func (a *App) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height

		return a, nil
	case tea.BackgroundColorMsg:
		a.deps.Dark = msg.IsDark()
		a.theme = ui.NewTheme(msg.IsDark())
	case factsMsg:
		a.look.facts = facts(msg)
		a.look.disk.Set(float64(msg.free))

		return a, nil
	case ui.BackMsg:
		a.screen = nil

		return a, nil
	case settings.ChangedMsg:
		a.settingsChanged(msg)

		return a, nil
	case tea.KeyPressMsg:
		if cmd, handled := a.key(msg); handled {
			return a, cmd
		}
	}

	if a.screen == nil {
		return a, nil
	}

	var cmd tea.Cmd

	a.screen, cmd = a.screen.Update(msg)

	return a, cmd
}
