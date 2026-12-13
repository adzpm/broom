// Package settings is the settings screen: the language and the motion
// of the interface, the limits of the scans, the exclusions and the
// rules switched off. A change is saved at once, as macOS saves its own
// settings, and takes effect at once; taking an exclusion away asks
// first, because it is the one change that lets broom reach more.
package settings

import (
	"slices"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// margin is the left margin of the screen's text.
const margin = "  "

// Options are what the screen works with.
type Options struct {
	Modules []module.Module
	Deps    ui.Deps
	// Speak is the language for a setting ("" for the system's): the
	// flag and the variable still win over it.
	Speak func(setting string) string
	// Reload reads the configuration again after it was saved, checked
	// as at start.
	Reload func(e env.Env) config.Config
	// ReducedMotion is the setting "Reduce motion" of macOS.
	ReducedMotion bool
}

// ChangedMsg tells the shell that the settings in force changed: it
// takes the configuration, and the language and motion that follow.
type ChangedMsg struct {
	Config config.Config
	Lang   string
	Motion bool
}

// view is what the screen shows.
type view int

const (
	viewMain view = iota
	viewExclusions
	viewRules
)

// kind is the kind of a row of the main view.
type kind int

const (
	rowLanguage kind = iota
	rowMotion
	rowLimit
	rowExclusions
	rowRules
)

// row is one setting on the main view.
type row struct {
	kind kind
	// For a limit: the module and the setting (module "" is the
	// duplicate finder's smallest file).
	module  string
	setting module.Setting
}

// Screen is the settings screen.
type Screen struct {
	opts  Options
	env   env.Env
	cfg   config.Config
	theme ui.Theme
	keys  keys

	view   view
	rows   []row
	cursor int
	band   ui.Glide

	// editing is the text input of a limit, or of an exclusion being
	// added; nil when nothing is typed.
	editing *textinput.Model
	// problem is why the last change was not made; saved says it was.
	problem string
	saved   bool

	excluded  int
	exBand    ui.Glide
	removing  string // the exclusion the user is asked about
	rules     *ui.Tree
	rulesRows map[string]*ui.Node
}

// New builds the screen.
func New(opts Options) *Screen {
	s := &Screen{
		opts:  opts,
		env:   opts.Deps.Env,
		cfg:   opts.Deps.Config,
		theme: ui.NewTheme(opts.Deps.Dark),
		keys:  newKeys(),
		band:  ui.NewGlide(),
	}
	s.exBand = ui.NewGlide()
	s.rows = s.buildRows()

	return s
}

// The duplicate finder's smallest file is a setting of the
// configuration of its own (config.Duplicates), not a flag.
const (
	dupesLabel   = "Duplicates: at least"
	dupesDefault = 1_000_000
)

func checkSize(v string) error {
	_, err := core.ParseSize(v)

	return err
}

// keys are the bindings of the screen.
type keys struct {
	Up, Down, Change, Back, Open, Edit, Accept, Cancel, Add, Drop, Toggle key.Binding
	Yes, No                                                               key.Binding
}

func newKeys() keys {
	return keys{
		Up:     key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", i18n.T("keys.up"))),
		Down:   key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", i18n.T("keys.down"))),
		Change: key.NewBinding(key.WithKeys("left", "right", "h", "l"), key.WithHelp("←/→", i18n.T("settings.key_change"))),
		Open:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("settings.key_open"))),
		Edit:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("settings.key_edit"))),
		Back:   key.NewBinding(key.WithKeys("esc", "backspace"), key.WithHelp("esc", i18n.T("keys.back"))),
		Accept: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", i18n.T("settings.key_save"))),
		Cancel: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", i18n.T("keys.cancel"))),
		Add:    key.NewBinding(key.WithKeys("a", "+"), key.WithHelp("a", i18n.T("settings.key_add"))),
		Drop:   key.NewBinding(key.WithKeys("d", "x", "delete", "-"), key.WithHelp("d", i18n.T("settings.key_remove"))),
		Toggle: key.NewBinding(key.WithKeys("space"), key.WithHelp("space", i18n.T("settings.key_toggle"))),
		Yes:    key.NewBinding(key.WithKeys("y"), key.WithHelp("y", i18n.T("settings.key_stop_protecting"))),
		No:     key.NewBinding(key.WithKeys("n", "esc"), key.WithHelp("n", i18n.T("settings.key_keep"))),
	}
}

// Init does nothing: the screen has what it shows.
func (s *Screen) Init() tea.Cmd { return nil }

// Title is shown in the title bar.
func (s *Screen) Title() string { return i18n.T("settings.title") }

// Status says that the settings were saved, right after they were.
// Where they are saved is said on the screen: a path is too long for
// the title bar.
func (s *Screen) Status() string {
	if s.saved {
		return i18n.T("settings.status_saved")
	}

	return ""
}

// Capturing reports whether text is typed.
func (s *Screen) Capturing() bool { return s.editing != nil || s.removing != "" }

// Busy is never set: saving takes no time worth waiting for.
func (s *Screen) Busy() bool { return false }

// Phase changes with the view, so that a new one slides in.
func (s *Screen) Phase() int { return int(s.view) }

// Activity is how much the screen moves.
func (s *Screen) Activity() ui.Activity {
	level := max(s.band.Activity(), s.exBand.Activity())
	if s.view == viewRules && s.rules != nil {
		level = max(level, s.rules.Activity())
	}

	if s.removing != "" {
		level = max(level, ui.Ambient) // the button breathes
	}

	return level
}

// Keys lists the bindings available right now.
func (s *Screen) Keys() [][]key.Binding {
	k := s.keys

	switch {
	case s.removing != "":
		return [][]key.Binding{{k.Yes, k.No}}
	case s.editing != nil:
		return [][]key.Binding{{k.Accept, k.Cancel}}
	case s.view == viewExclusions:
		return [][]key.Binding{{k.Add, k.Drop, k.Back}, {k.Up, k.Down}}
	case s.view == viewRules:
		t := s.rules.Keys

		return [][]key.Binding{{k.Toggle, t.Expand, k.Back}, {t.Up, t.Down, t.PageUp, t.PageDown, t.Open, t.Close}}
	}

	first := []key.Binding{k.Up, k.Down}

	switch s.current().kind {
	case rowLanguage, rowMotion:
		first = append(first, k.Change)
	case rowLimit:
		first = append(first, k.Edit)
	case rowExclusions, rowRules:
		first = append(first, k.Open)
	}

	return [][]key.Binding{append(first, k.Back)}
}

// Update handles a message.
func (s *Screen) Update(msg tea.Msg) (ui.Screen, tea.Cmd) {
	switch msg := msg.(type) {
	case ui.FrameMsg:
		s.band.Frame(msg)
		s.exBand.Frame(msg)

		if s.rules != nil {
			s.rules.Frame(msg)
		}

		return s, nil
	case tea.BackgroundColorMsg:
		s.theme = ui.NewTheme(msg.IsDark())
		if s.rules != nil {
			s.rules.SetTheme(s.theme)
		}

		return s, nil
	case tea.KeyPressMsg:
		return s.key(msg)
	}

	if s.editing != nil {
		in, cmd := s.editing.Update(msg)
		s.editing = &in

		return s, cmd
	}

	return s, nil
}

func (s *Screen) buildRows() []row {
	rows := []row{{kind: rowLanguage}, {kind: rowMotion}}

	for _, m := range s.opts.Modules {
		if t, ok := m.(module.Tunable); ok {
			for _, st := range t.Settings() {
				rows = append(rows, row{kind: rowLimit, module: m.Info().ID, setting: st})
			}
		}
	}

	rows = append(rows, row{kind: rowLimit, setting: module.Setting{
		Name: "min-size", Label: dupesLabel, Default: core.FormatBytes(dupesDefault), Check: checkSize,
	}})

	return append(rows, row{kind: rowExclusions}, row{kind: rowRules})
}

func (s *Screen) current() row { return s.rows[s.cursor] }

func (s *Screen) key(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	switch {
	case s.removing != "":
		return s, s.answer(msg)
	case s.editing != nil:
		return s, s.typed(msg)
	}

	switch s.view {
	case viewExclusions:
		return s.exclusionsKey(msg)
	case viewRules:
		return s.rulesKey(msg)
	case viewMain:
		return s.mainKey(msg)
	default:
		return s.mainKey(msg)
	}
}

func (s *Screen) mainKey(msg tea.KeyPressMsg) (ui.Screen, tea.Cmd) {
	k := s.keys

	switch {
	case key.Matches(msg, k.Up):
		s.move(-1)
	case key.Matches(msg, k.Down):
		s.move(1)
	case key.Matches(msg, k.Back):
		return s, ui.Back
	case key.Matches(msg, k.Change):
		step := 1
		if msg.String() == "left" || msg.String() == "h" {
			step = -1
		}

		return s, s.change(step)
	case key.Matches(msg, k.Open):
		return s, s.enter()
	}

	return s, nil
}

func (s *Screen) move(delta int) {
	s.cursor = min(max(s.cursor+delta, 0), len(s.rows)-1)
	s.band.To(s.cursor)
	s.problem, s.saved = "", false
}

// enter edits, opens or changes the current row.
func (s *Screen) enter() tea.Cmd {
	switch r := s.current(); r.kind {
	case rowLanguage, rowMotion:
		return s.change(1)
	case rowLimit:
		s.startEdit(s.limitValue(r))
	case rowExclusions:
		s.view, s.excluded = viewExclusions, 0
		s.exBand = ui.NewGlide()
	case rowRules:
		s.view = viewRules
		s.buildRules()
	}

	return nil
}

func (s *Screen) startEdit(value string) {
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 1024
	in.SetWidth(inputWidth)
	in.SetValue(value)
	in.CursorEnd()
	in.Focus()

	s.editing = &in
	s.problem = ""
}

// inputWidth is the width of a field being typed in.
const inputWidth = 40

// languages are the choices of the language: the system's, then every
// language with a catalog.
func languages() []string { return append([]string{""}, i18n.Available()...) }

// motions are the choices of motion.
var motions = []string{"", config.MotionOn, config.MotionOff}

// change steps the current row's choice.
func (s *Screen) change(step int) tea.Cmd {
	next := s.cfg.Clone()

	switch s.current().kind {
	case rowLanguage:
		next.Language = cycle(languages(), next.Language, step)
	case rowMotion:
		motion := next.Motion
		if motion == config.MotionAuto {
			motion = ""
		}

		next.Motion = cycle(motions, motion, step)
	case rowLimit, rowExclusions, rowRules:
		return nil
	default:
		return nil
	}

	return s.save(next)
}

func cycle(choices []string, now string, step int) string {
	i := max(slices.Index(choices, now), 0)

	return choices[(i+step+len(choices))%len(choices)]
}

// typed handles a key while a value is typed.
func (s *Screen) typed(msg tea.KeyPressMsg) tea.Cmd {
	switch {
	case key.Matches(msg, s.keys.Cancel):
		s.editing, s.problem = nil, ""

		return nil
	case key.Matches(msg, s.keys.Accept):
		value := s.editing.Value()

		if s.view == viewExclusions {
			return s.addExclusion(value)
		}

		return s.setLimit(s.current(), value)
	}

	in, cmd := s.editing.Update(msg)
	s.editing = &in
	s.problem = ""

	return cmd
}

// limitValue is the value of a limit in force, as it is typed.
func (s *Screen) limitValue(r row) string {
	if r.module == "" {
		if s.cfg.Duplicates.MinSize > 0 {
			return core.FormatBytes(s.cfg.Duplicates.MinSize)
		}

		return r.setting.Default
	}

	if v := s.cfg.Module(r.module)[r.setting.Name]; v != "" {
		return v
	}

	return r.setting.Default
}

func (s *Screen) setLimit(r row, value string) tea.Cmd {
	if r.setting.Check != nil {
		err := r.setting.Check(value)
		if err != nil {
			s.problem = i18n.Text(err.Error())

			return nil
		}
	}

	next := s.cfg.Clone()

	switch {
	case r.module == "":
		n, _ := core.ParseSize(value)
		next.Duplicates.MinSize = n
	case value == r.setting.Default:
		next.SetModule(r.module, r.setting.Name, "")
	default:
		next.SetModule(r.module, r.setting.Name, value)
	}

	s.editing = nil

	return s.save(next)
}

// save writes the settings and puts them in force.
func (s *Screen) save(next config.Config) tea.Cmd {
	err := config.Save(s.env, next)
	if err != nil {
		s.problem, s.saved = i18n.T("settings.not_saved", "reason", i18n.Text(err.Error())), false

		return nil
	}

	if s.opts.Reload != nil {
		next = s.opts.Reload(s.env)
	}

	s.cfg, s.problem, s.saved = next, "", true

	lang := i18n.Lang()
	if s.opts.Speak != nil {
		lang = s.opts.Speak(next.Language)
	}

	if lang != i18n.Lang() {
		_ = i18n.Set(lang)

		ui.SetLanguage(lang)

		s.theme = ui.NewTheme(s.theme.Dark)
		s.keys = newKeys()

		if s.rules != nil {
			s.buildRules()
		}
	}

	motion := ui.MotionFromSettings(next.Motion, s.opts.ReducedMotion)
	ui.SetMotion(motion)

	changed := ChangedMsg{Config: next, Lang: lang, Motion: motion}

	return func() tea.Msg { return changed }
}
