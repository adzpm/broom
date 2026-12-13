// Package shell is the frame of the terminal interface: the main
// screen that lists the modules, the title bar, the key hints, the
// help overlay, and the routing of messages to the open screen.
package shell

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

const (
	// Name is the application name shown in the title bar.
	Name = "broom"

	// frameRows is what the title bar and the footer take: a line and a
	// separator each.
	frameRows = 4
	// The smallest terminal the interface is drawn in.
	minWidth, minHeight = 50, 12
)

type keys struct {
	Up, Down, Open, Help, Quit, Force, CloseHelp key.Binding
}

func defaultKeys() keys {
	return keys{
		Up:        key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
		Down:      key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
		Open:      key.NewBinding(key.WithKeys("enter", "right", "l"), key.WithHelp("enter", "open")),
		Help:      key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Quit:      key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")),
		Force:     key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
		CloseHelp: key.NewBinding(key.WithKeys("?", "esc", "q"), key.WithHelp("?/esc", "close help")),
	}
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
}

// New builds the interface over the given modules.
func New(modules []module.Module, deps ui.Deps) *App {
	return &App{
		modules: modules,
		deps:    deps,
		theme:   ui.NewTheme(deps.Dark),
		keys:    defaultKeys(),
	}
}

// Init asks the terminal for its background color, so the theme can
// follow it.
func (a *App) Init() tea.Cmd { return tea.RequestBackgroundColor }

// Update routes a message.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height

		return a, nil
	case tea.BackgroundColorMsg:
		a.deps.Dark = msg.IsDark()
		a.theme = ui.NewTheme(msg.IsDark())
	case ui.BackMsg:
		a.screen = nil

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

// View draws the frame around the main screen or the open screen.
func (a *App) View() tea.View {
	view := tea.NewView(a.render())
	view.AltScreen = true
	view.WindowTitle = Name

	return view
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
	case key.Matches(msg, a.keys.Down):
		a.cursor = min(a.cursor+1, len(a.modules)-1)
	case key.Matches(msg, a.keys.Open):
		if a.cursor < len(a.modules) {
			a.screen = a.modules[a.cursor].Screen(a.deps)

			return a.screen.Init()
		}
	}

	return nil
}

func (a *App) render() string {
	if a.width == 0 || a.height == 0 {
		return ""
	}

	if a.width < minWidth || a.height < minHeight {
		return ui.Box([]string{"The terminal is too small for " + Name + "."}, a.width, a.height)
	}

	bodyHeight := a.height - frameRows

	var body string

	switch {
	case a.help:
		body = ui.Box(a.helpLines(), a.width, bodyHeight)
	case a.screen != nil:
		body = a.screen.View(a.width, bodyHeight)
	default:
		body = ui.Box(a.homeLines(bodyHeight), a.width, bodyHeight)
	}

	return strings.Join([]string{
		a.titleBar(),
		a.theme.Line(a.width),
		body,
		a.theme.Line(a.width),
		a.footer(),
	}, "\n")
}

func (a *App) titleBar() string {
	th := a.theme
	left := " " + th.Brand.Render("╱╱ "+Name)
	right := ""

	if a.screen != nil {
		left += th.Muted.Render("  ›  ") + th.Title.Render(a.screen.Title())
		right = th.Muted.Render(a.screen.Status()) + " "
	}

	if a.deps.Env.Sandboxed {
		right = th.Warn.Render("sandbox") + "  " + right
	}

	gap := a.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return ui.Fit(left, a.width)
	}

	return left + strings.Repeat(" ", gap) + right
}

// bindings returns the groups of keys available right now, the
// shell's own included.
func (a *App) bindings() [][]key.Binding {
	if a.screen == nil {
		return [][]key.Binding{{a.keys.Up, a.keys.Down, a.keys.Open, a.keys.Help, a.keys.Quit}}
	}

	groups := a.screen.Keys()
	if a.screen.Capturing() || len(groups) == 0 {
		return groups
	}

	out := make([][]key.Binding, len(groups), len(groups)+1)
	copy(out, groups)
	out[0] = append(append([]key.Binding{}, groups[0]...), a.keys.Help)

	if !a.screen.Busy() {
		out = append(out, []key.Binding{a.keys.Quit})
	}

	return out
}

func (a *App) footer() string {
	th := a.theme

	if a.help {
		return " " + th.Key.Render("?") + th.Muted.Render(" or ") + th.Key.Render("esc") + th.Muted.Render(" closes help")
	}

	groups := a.bindings()
	if len(groups) == 0 {
		return ""
	}

	parts := make([]string, 0, len(groups[0]))
	for _, b := range groups[0] {
		parts = append(parts, th.Key.Render(b.Help().Key)+" "+th.Muted.Render(b.Help().Desc))
	}

	return ui.Fit(" "+strings.Join(parts, th.Muted.Render("  ·  ")), a.width)
}

// homeLines draws the main screen into height rows: the introduction,
// the modules, and the configuration in force. The modules take three
// rows each while that fits; when it does not, each takes one row, and
// when even that does not fit the list scrolls with the cursor.
func (a *App) homeLines(height int) []string {
	th := a.theme

	const moduleRows = 3

	lines := []string{
		"",
		indent + th.Text.Render("Sweeps what your Mac no longer needs."),
		indent + th.Muted.Render("Nothing is removed before you have seen it and said yes."),
		"",
	}

	config := a.configLines()
	room := height - len(lines) - len(config)

	if moduleRows*len(a.modules) > room {
		// One row of the room is the empty line above the configuration.
		lines = append(lines, a.compactLines(room-1)...)

		return append(append(lines, ""), config...)
	}

	for i, m := range a.modules {
		info := m.Info()

		cursor, title := indent, th.Title.Render(info.Title)
		if i == a.cursor {
			cursor, title = th.Accent.Render("▌ "), th.Current.Render(info.Title)
		}

		lines = append(lines,
			cursor+title,
			indent+th.Muted.Render(info.Description),
			"",
		)
	}

	return append(lines, config...)
}

// compactLines lists the modules one per row, title and description
// side by side, in at most rows rows. When there are more modules
// than rows it shows the part of the list around the cursor, and the
// first and the last row on screen say how many more there are.
func (a *App) compactLines(rows int) []string {
	th := a.theme
	rows = max(rows, 1)
	count := len(a.modules)

	// Keep the cursor on screen, and the screen full.
	a.top = min(a.top, a.cursor)
	a.top = max(a.top, a.cursor-rows+1)
	a.top = max(min(a.top, count-rows), 0)

	end := min(a.top+rows, count)

	titles := 0
	for _, m := range a.modules {
		titles = max(titles, lipgloss.Width(m.Info().Title))
	}

	lines := make([]string, 0, rows)

	for i := a.top; i < end; i++ {
		info := a.modules[i].Info()

		cursor, title := indent, th.Title.Render(ui.Fit(info.Title, titles))
		if i == a.cursor {
			cursor, title = th.Accent.Render("▌ "), th.Current.Render(ui.Fit(info.Title, titles))
		}

		line := cursor + title + indent + th.Muted.Render(info.Description)

		if more := a.more(i, end); more != "" {
			line = ui.Fit(line, a.width-lipgloss.Width(more)-len(indent)) + " " + th.Muted.Render(more)
		}

		lines = append(lines, line)
	}

	return lines
}

// more says, on the first and the last row of a list that scrolls,
// how many modules are above and below.
func (a *App) more(row, end int) string {
	var parts []string

	if row == a.top && a.top > 0 {
		parts = append(parts, fmt.Sprintf("↑ %d more", a.top))
	}

	if below := len(a.modules) - end; row == end-1 && below > 0 {
		parts = append(parts, fmt.Sprintf("↓ %d more", below))
	}

	return strings.Join(parts, "  ")
}

// configLines says which configuration is in force, so that
// exclusions that were not read, or that name nothing, are in plain
// sight before anything is cleaned.
func (a *App) configLines() []string {
	th := a.theme
	cfg := a.deps.Config

	if cfg.Path == "" {
		return []string{indent + th.Muted.Render("Configuration: none")}
	}

	lines := []string{indent + th.Muted.Render(fmt.Sprintf("Configuration: %s (%s, %s switched off)",
		a.deps.Env.Tilde(cfg.Path), core.Plural(len(cfg.Exclude), "exclusion"), core.Plural(cfg.Off(), "rule")))}

	for _, path := range cfg.Missing() {
		lines = append(lines, indent+th.Warn.Render(
			"! The exclusion "+a.deps.Env.Tilde(path)+" does not exist; check its spelling."))
	}

	for _, id := range cfg.Absent {
		lines = append(lines, indent+th.Warn.Render(
			"! No rule "+id+" right now; its switch has no effect."))
	}

	return lines
}

// indent is the left margin of text on the main and help screens.
const indent = "  "

func (a *App) helpLines() []string {
	th := a.theme

	const (
		keyColumn   = 10
		columnGap   = 4
		headingRows = 3
	)

	// One entry per key, an empty entry between groups.
	var entries []string

	for _, group := range a.bindings() {
		for _, b := range group {
			entries = append(entries, th.Key.Render(ui.Fit(b.Help().Key, keyColumn))+" "+b.Help().Desc)
		}

		entries = append(entries, "")
	}

	entries = append(entries, th.Key.Render(ui.Fit("ctrl+c", keyColumn))+" quit at any time")

	// As many columns as it takes to fit the height.
	rows := max(a.height-frameRows-headingRows, 1)
	columns := (len(entries) + rows - 1) / rows
	rows = min(rows, len(entries))
	width := (a.width - len(indent)) / max(columns, 1)

	lines := make([]string, 0, headingRows+rows)
	lines = append(lines, "", indent+th.Title.Render("Keys"), "")

	for r := range rows {
		var line strings.Builder

		line.WriteString(indent)

		for c := range columns {
			if i := c*rows + r; i < len(entries) {
				line.WriteString(ui.Fit(entries[i], width-columnGap) + strings.Repeat(" ", columnGap))
			}
		}

		lines = append(lines, line.String())
	}

	return lines
}
