package shell

import (
	"context"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// fakeScreen records what the shell sends it.
type fakeScreen struct {
	capturing, busy bool
	keys            []string
	initialized     bool
}

func (s *fakeScreen) Init() tea.Cmd {
	s.initialized = true

	return nil
}

func (s *fakeScreen) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		s.keys = append(s.keys, k.String())

		if k.String() == "esc" {
			return s, ui.Back
		}
	}

	return s, nil
}

func (s *fakeScreen) View(width, height int) string {
	return ui.Box([]string{"fake screen body"}, width, height)
}

func (s *fakeScreen) Title() string   { return "Fake module" }
func (s *fakeScreen) Status() string  { return "idle" }
func (s *fakeScreen) Capturing() bool { return s.capturing }
func (s *fakeScreen) Busy() bool      { return s.busy }

func (s *fakeScreen) Keys() [][]key.Binding {
	return [][]key.Binding{
		{key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "do the thing"))},
		{key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "second group"))},
	}
}

type fakeModule struct {
	info   module.Info
	screen *fakeScreen
}

func (m fakeModule) Info() module.Info         { return m.info }
func (m fakeModule) Rules(env.Env) []core.Rule { return nil }
func (m fakeModule) Screen(ui.Deps) ui.Screen  { return m.screen }

func (m fakeModule) Scan(context.Context, module.ScanOptions, func(ui.ScanEvent)) ([]core.Finding, error) {
	return nil, nil
}

func newApp(t *testing.T) (*App, *fakeScreen) {
	t.Helper()

	screen := &fakeScreen{}
	modules := []module.Module{
		fakeModule{info: module.Info{ID: "one", Title: "First module", Description: "Does one thing"}, screen: screen},
		fakeModule{info: module.Info{ID: "two", Title: "Second module", Description: "Does another"}, screen: &fakeScreen{}},
	}

	app := New(modules, ui.Deps{Env: envtest.New(t), Dark: true})
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	return app, screen
}

func press(app *App, names ...string) tea.Cmd {
	var cmd tea.Cmd

	for _, name := range names {
		var msg tea.KeyPressMsg

		switch name {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "ctrl+c":
			msg = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
		default:
			msg = tea.KeyPressMsg{Code: []rune(name)[0], Text: name}
		}

		_, cmd = app.Update(msg)
	}

	return cmd
}

func text(app *App) string {
	return ansi.Strip(app.View().Content)
}

// hasFacts reports whether a screen has the facts of the masthead
// under its top row.
func hasFacts(view string) bool {
	lines := strings.Split(view, "\n")

	return len(lines) > 4 && strings.HasPrefix(lines[3], "  HOME ") && strings.HasPrefix(lines[4], "  VOLUME ")
}

// rowOf returns the top row of the masthead: the second line, under
// a line of air.
func rowOf(t *testing.T, view string) string {
	t.Helper()

	lines := strings.Split(view, "\n")
	require.Greater(t, len(lines), 2)
	require.Empty(t, strings.TrimSpace(lines[0]), "a line of air over the masthead:\n%s", view)

	return lines[1]
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}

	_, ok := cmd().(tea.QuitMsg)

	return ok
}

func TestHomeListsTheModules(t *testing.T) {
	drawsTheSandboxChip(t)

	app, _ := newApp(t)
	view := text(app)

	assert.True(t, hasFacts(view), "the main screen has the facts of the masthead")
	assert.Equal(t, "   BROOM ", rowOf(t, view)[:9], "the brand chip at the left, inside the margin")
	assert.Contains(t, view, "▶ 01  First module", "the chosen module is marked, not only colored")
	assert.Contains(t, view, "Does one thing", "with what it does under it")
	assert.Contains(t, view, "  02  Second module")
	assert.NotContains(t, view, "Does another", "the others take one row each")
	assert.Regexp(t, `enter\s+open`, view)
	assert.Regexp(t, `\?\s+help`, view)
	assert.Regexp(t, `q\s+quit`, view)
	assert.Contains(t, view, "SANDBOX", "a sandboxed environment is always labeled")

	assert.True(t, app.View().AltScreen)
}

func TestHomeNavigation(t *testing.T) {
	app, _ := newApp(t)

	press(app, "j", "j", "j")
	assert.Contains(t, text(app), "▶ 02  Second module", "the cursor stops at the last module")
	assert.Contains(t, text(app), "Does another")

	press(app, "k", "k")
	assert.Contains(t, text(app), "▶ 01  First module")
}

func TestOpenAndCloseAModule(t *testing.T) {
	drawsTheSandboxChip(t)

	app, screen := newApp(t)

	press(app, "enter")
	require.True(t, screen.initialized)

	view := text(app)
	row := rowOf(t, view)
	assert.True(t, strings.HasPrefix(row, "   BROOM  · FAKE MODULE"),
		"a screen's title is a heading of the top row, after a dot: %q", row)
	assert.True(t, strings.HasSuffix(row, "IDLE ·  SANDBOX   "),
		"the status is before the sandbox chip, set apart by a dot too: %q", row)
	assert.False(t, hasFacts(view), "the other screens keep their rows for themselves")

	lines := strings.Split(view, "\n")
	assert.Empty(t, strings.TrimSpace(lines[2]), "one line of air under the masthead")
	assert.Equal(t, "fake screen body", strings.TrimSpace(lines[3]), "and no more")
	assert.True(t, strings.HasPrefix(lines[len(lines)-2], "   x  do the thing"), "the keys at the margin")
	assert.Empty(t, strings.TrimSpace(lines[len(lines)-1]), "over a line of air")
	assert.Contains(t, view, "fake screen body")
	assert.Regexp(t, `x\s+do the thing`, view)
	assert.Regexp(t, `\?\s+help`, view)

	press(app, "x")
	assert.Equal(t, []string{"x"}, screen.keys, "other keys go to the screen")

	back := press(app, "esc")
	app.Update(back())
	assert.Contains(t, text(app), "▶ 01  First module")
}

func TestHelpIsOneKeyAway(t *testing.T) {
	app, screen := newApp(t)

	press(app, "?")
	view := text(app)
	assert.Contains(t, view, "KEYS")
	assert.Regexp(t, `enter\s+open`, view)
	assert.Regexp(t, `ctrl\+c\s+quit at any time`, view)

	press(app, "x", "j")
	assert.Contains(t, text(app), "KEYS", "help swallows other keys")

	press(app, "esc")
	assert.NotContains(t, text(app), "quit at any time")

	// Inside a module the help lists the module's keys as well.
	press(app, "enter", "?")
	view = text(app)
	assert.Regexp(t, `x\s+do the thing`, view)
	assert.Regexp(t, `z\s+second group`, view)
	assert.Regexp(t, ` q \s+quit`, view)
	assert.Empty(t, screen.keys, "the help key does not reach the screen")

	press(app, "?")
	assert.Contains(t, text(app), "fake screen body")
}

func TestQuit(t *testing.T) {
	app, screen := newApp(t)

	assert.True(t, quits(press(app, "q")))
	assert.True(t, quits(press(app, "ctrl+c")))

	press(app, "enter")
	assert.True(t, quits(press(app, "q")), "q quits from inside a module")

	// While the screen takes text, q is a letter and ? is a character.
	screen.capturing = true

	assert.False(t, quits(press(app, "q", "?")))
	assert.Equal(t, []string{"q", "?"}, screen.keys)
	assert.NotContains(t, text(app), "? help")
	assert.True(t, quits(press(app, "ctrl+c")), "ctrl+c still quits")
}

func TestABusyScreenIsAskedToStopInsteadOfBeingKilled(t *testing.T) {
	app, screen := newApp(t)

	press(app, "enter")

	screen.busy = true

	assert.False(t, quits(press(app, "q")))
	assert.False(t, quits(press(app, "ctrl+c")))
	assert.Equal(t, []string{"q", "ctrl+c"}, screen.keys, "the screen gets the keys and stops its work")
	assert.NotContains(t, text(app), "q quit")
}

func TestFrameFitsTheTerminalExactly(t *testing.T) {
	for _, size := range []struct{ w, h int }{{80, 24}, {50, 12}, {132, 43}, {250, 70}} {
		app, _ := newApp(t)
		app.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})

		for _, state := range []string{"home", "help", "module", "module help"} {
			switch state {
			case "help":
				press(app, "?")
			case "module":
				press(app, "?", "enter")
			case "module help":
				press(app, "?")
			}

			lines := strings.Split(app.View().Content, "\n")
			require.Len(t, lines, size.h, "%s at %dx%d", state, size.w, size.h)

			for _, line := range lines {
				require.LessOrEqual(t, ui.StringWidth(line), size.w, "%s at %dx%d: %q", state, size.w, size.h, line)
			}
		}
	}
}

func TestResize(t *testing.T) {
	app, _ := newApp(t)

	app.Update(tea.WindowSizeMsg{Width: 30, Height: 8})
	assert.Contains(t, text(app), "The terminal is too small")

	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	assert.Contains(t, text(app), "First module")
	assert.Len(t, strings.Split(app.View().Content, "\n"), 30)
}

func TestNothingIsDrawnBeforeTheSizeIsKnown(t *testing.T) {
	app := New(nil, ui.Deps{Env: envtest.New(t)})

	assert.Empty(t, app.View().Content)
	assert.NotNil(t, app.Init(), "the background color is requested at start")
}

func TestThemeFollowsTheTerminalBackground(t *testing.T) {
	app, screen := newApp(t)

	app.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#fafafa")})
	assert.False(t, app.theme.Dark)
	assert.False(t, app.deps.Dark, "screens opened later start with the right theme")

	press(app, "enter")
	app.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#101010")})
	assert.True(t, app.theme.Dark)
	assert.Empty(t, screen.keys)
}

func TestHomeShowsTheConfigurationInForce(t *testing.T) {
	app, _ := newApp(t)
	assert.NotContains(t, text(app), "Configuration: none", "the facts say it")
	assert.Contains(t, text(app), "  CONFIG   none")

	app.Update(tea.WindowSizeMsg{Width: 79, Height: 24})
	assert.Contains(t, text(app), "Configuration: none", "without the facts, the line under the menu says it")
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	e := app.deps.Env
	app.deps.Config = config.Config{
		Path:    e.ConfigPath(),
		Exclude: []string{e.HomePath("Library", "Cache", "typo")},
		Rules:   map[string]bool{"trash": false, "npm-cache": true},
	}

	view := text(app)
	assert.Contains(t, view, "  CONFIG   ~/Library/Application Support/broom/config.json")
	assert.NotContains(t, view, "Configuration:", "the facts name the file")
	assert.Contains(t, view, "! The exclusion ~/Library/Cache/typo does not exist; check its spelling.")

	// Without the facts, the line under the menu names it.
	app.Update(tea.WindowSizeMsg{Width: 79, Height: 24})
	view = text(app)
	assert.Contains(t, view, "  Configuration: ~/Library/Application Support/broom/config.json (1  ",
		"the line ends before the right margin")
	assert.Contains(t, view, "  exclusion, 1 rule switched off)", "the line wraps rather than loses its end")
	assert.Contains(t, view, "! The exclusion ~/Library/Cache/typo does not exist; check its spelling.")
}
