package settings

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// fakeModule has two rules and one setting of its scan.
type fakeModule struct{}

func (fakeModule) Info() module.Info {
	return module.Info{ID: "fake", Title: "Junk cleanup", Description: "Caches"}
}

func (fakeModule) Rules(env.Env) []core.Rule {
	return []core.Rule{
		{ID: "fake-caches", Title: "Application caches", Category: "System junk"},
		{ID: "fake-logs", Title: "Application logs", Category: "System junk"},
	}
}

func (fakeModule) Scan(context.Context, module.ScanOptions, func(ui.ScanEvent)) ([]core.Finding, error) {
	return nil, nil
}

func (fakeModule) Screen(ui.Deps) ui.Screen { return nil }

func (fakeModule) Settings() []module.Setting {
	return []module.Setting{{
		Name: "min-size", Label: "Large files: at least", Usage: "files at least this size are large",
		Default: "100 MB", Check: checkSize,
	}}
}

type fixture struct {
	t      *testing.T
	env    env.Env
	screen *Screen
	last   []ChangedMsg
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	e := envtest.New(t)
	f := &fixture{t: t, env: e}
	f.open(config.Load(e))

	t.Cleanup(func() {
		_ = i18n.Set(i18n.Source)
		ui.SetLanguage(i18n.Source)
	})

	return f
}

func (f *fixture) open(cfg config.Config) {
	f.screen = New(Options{
		Modules: []module.Module{fakeModule{}},
		Deps:    ui.Deps{Env: f.env, Config: cfg, Dark: true},
		Speak: func(setting string) string {
			if tag := i18n.Match(setting); tag != "" {
				return tag
			}

			return i18n.Source
		},
		Reload: config.Load,
	})
}

// press sends keys: names (enter, esc, down) or text, a rune at a time.
func (f *fixture) press(keys ...string) {
	f.t.Helper()

	for _, k := range keys {
		var msg tea.KeyPressMsg

		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "up":
			msg = tea.KeyPressMsg{Code: tea.KeyUp}
		case "right":
			msg = tea.KeyPressMsg{Code: tea.KeyRight}
		case "left":
			msg = tea.KeyPressMsg{Code: tea.KeyLeft}
		case "space":
			msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
		case "backspace":
			msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
		default:
			for _, r := range k {
				f.send(tea.KeyPressMsg{Code: r, Text: string(r)})
			}

			continue
		}

		f.send(msg)
	}
}

func (f *fixture) send(msg tea.Msg) {
	_, cmd := f.screen.Update(msg)
	if cmd == nil {
		return
	}

	// A command that waits (the blink of a cursor) is not waited for:
	// the screen answers a change at once.
	done := make(chan tea.Msg, 1)

	go func() { done <- cmd() }()

	select {
	case msg := <-done:
		if changed, ok := msg.(ChangedMsg); ok {
			f.last = append(f.last, changed)
		}
	case <-time.After(50 * time.Millisecond):
	}
}

func (f *fixture) view() string { return ansi.Strip(f.screen.View(100, 30)) }

func (f *fixture) saved() config.Config { return config.Load(f.env) }

func TestTheLanguageChangesAtOnceAndIsSaved(t *testing.T) {
	f := newFixture(t)
	assert.Contains(t, f.view(), "Automatic (English)")

	f.press("right")
	require.NotEmpty(t, f.last)
	assert.Equal(t, "en", f.saved().Language)

	steps := 1

	for f.saved().Language != "ru" && steps < 100 {
		f.press("right")

		steps++
	}

	assert.Equal(t, "ru", f.saved().Language)
	assert.Equal(t, "ru", i18n.Lang(), "the interface speaks it at once")
	assert.Equal(t, "ru", f.last[len(f.last)-1].Lang)
	assert.Contains(t, f.view(), "НАСТРОЙКИ")
	assert.Contains(t, f.view(), "Русский", "each language in its own name")

	for range steps {
		f.press("left")
	}

	assert.Empty(t, f.saved().Language, "back to automatic")
	assert.Equal(t, "en", i18n.Lang())

	fi, err := os.Stat(f.env.ConfigPath())
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())
}

func TestMotionIsAutoOnOrOff(t *testing.T) {
	f := newFixture(t)
	f.press("down")
	assert.Contains(t, f.view(), "Motion")

	f.press("right")
	assert.Equal(t, config.MotionOn, f.saved().Motion)

	f.press("right")
	assert.Equal(t, config.MotionOff, f.saved().Motion)
	assert.False(t, f.last[len(f.last)-1].Motion)

	f.press("right")
	assert.Empty(t, f.saved().Motion)
}

func TestALimitIsCheckedBeforeItIsSaved(t *testing.T) {
	f := newFixture(t)
	f.press("down", "down")
	assert.Contains(t, f.view(), "Large files: at least")
	assert.Contains(t, f.view(), "100 MB")

	f.press("enter")
	assert.True(t, f.screen.Capturing())

	for range 10 {
		f.press("backspace")
	}

	f.press("huge", "enter")
	assert.Contains(t, f.view(), "is not a size like 100MB or 1.5GB")
	assert.True(t, f.screen.Capturing(), "the field stays open")
	assert.Empty(t, f.saved().Module("fake"))

	for range 4 {
		f.press("backspace")
	}

	f.press("1GB", "enter")
	assert.False(t, f.screen.Capturing())
	assert.Equal(t, "1GB", f.saved().Module("fake")["min-size"])

	// The duplicate finder's smallest file is saved in bytes.
	f.press("down", "enter")

	for range 10 {
		f.press("backspace")
	}

	f.press("5MB", "enter")
	assert.Equal(t, int64(5_000_000), f.saved().Duplicates.MinSize)
}

func TestAnExclusionIsAddedAtOnceAndTakenAwayOnlyWhenConfirmed(t *testing.T) {
	f := newFixture(t)
	f.press("down", "down", "down", "down", "enter")
	assert.Contains(t, f.view(), "No exclusions")

	f.press("a", "Music/*", "enter")
	assert.Contains(t, f.view(), "not a pattern")
	assert.Empty(t, f.saved().Exclude)

	for range 9 {
		f.press("backspace")
	}

	f.press("Music", "enter")
	assert.Contains(t, f.view(), "An exclusion starts with / or ~/")

	for range 5 {
		f.press("backspace")
	}

	f.press("~/Music", "enter")
	assert.Equal(t, []string{f.env.HomePath("Music")}, f.saved().Exclude)
	assert.Contains(t, f.view(), "~/Music")

	f.press("d")
	assert.Contains(t, f.view(), "Stop protecting ~/Music?")
	f.press("n")
	assert.Equal(t, []string{f.env.HomePath("Music")}, f.saved().Exclude, "kept")

	f.press("d", "y")
	assert.Empty(t, f.saved().Exclude)
}

func TestRulesAreSwitchedOneByOne(t *testing.T) {
	f := newFixture(t)
	f.press("down", "down", "down", "down", "down")
	assert.Contains(t, f.view(), "2 of 2 on")

	f.press("enter")
	assert.Contains(t, f.view(), "Application caches")

	f.press("down", "space")
	assert.False(t, f.saved().Enabled("fake-caches"))
	assert.True(t, f.saved().Enabled("fake-logs"))

	f.press("space")
	assert.True(t, f.saved().Enabled("fake-caches"))

	f.press("esc")
	assert.Contains(t, f.view(), "2 of 2 on")
}

// What a file of an earlier version excludes or switches off is
// shown, and cannot be taken away here.
func TestWhatAnOldFileProtectsStays(t *testing.T) {
	f := newFixture(t)

	old := filepath.Join(f.env.LegacyConfigDirs[0], "config.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(old), 0o700))
	require.NoError(t, os.WriteFile(old, []byte(`{"exclude": ["/opt/keep"], "rules": {"fake-logs": false}}`), 0o600))
	require.NoError(t, config.Save(f.env, config.Config{Language: "en"}))

	f.open(config.Load(f.env))
	f.press("down", "down", "down", "down", "enter")
	assert.Contains(t, f.view(), "/opt/keep")
	assert.Regexp(t, `/opt/keep\s+OLD FILE  \n`, f.view(), "the badge stands at the right edge")

	f.press("d")
	assert.Contains(t, f.view(), "comes from the configuration file of an earlier version")
	assert.Contains(t, f.saved().Exclude, "/opt/keep")

	f.press("esc", "down", "enter", "down", "down", "space")
	assert.False(t, f.saved().Enabled("fake-logs"), "it stays off")
}

func TestANewerFileIsNotSavedOver(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, os.MkdirAll(f.env.ConfigDir, 0o700))
	require.NoError(t, os.WriteFile(f.env.ConfigPath(), []byte(`{"version": 9, "exclude": ["/opt/a"]}`), 0o600))

	f.open(config.Load(f.env))
	assert.Contains(t, f.view(), "written by a newer")

	f.press("right")
	assert.Contains(t, f.view(), "Not saved")

	data, err := os.ReadFile(f.env.ConfigPath())
	require.NoError(t, err)
	assert.Contains(t, string(data), `"version": 9`)
}

// Every view of the screen fills exactly the space it is given, in
// English, in Russian, and in the pseudo-languages whose words are
// longer or wider than any real one's.
func TestTheScreenKeepsItsShapeInEveryLanguage(t *testing.T) {
	sizes := []struct{ width, height int }{{80, 20}, {50, 8}, {120, 36}}
	views := map[string][]string{
		"main":       nil,
		"editing":    {"down", "down", "enter"},
		"exclusions": {"down", "down", "down", "down", "enter", "a"},
		"question":   {"down", "down", "down", "down", "enter", "a", "x", "enter", "d"},
		"rules":      {"down", "down", "down", "down", "down", "enter"},
	}

	for _, tag := range []string{"en", "ru", i18n.Pseudo, i18n.PseudoWide} {
		for name, keys := range views {
			for _, size := range sizes {
				f := newFixture(t)
				require.NoError(t, i18n.Set(tag))
				ui.SetLanguage(tag)
				f.open(f.saved())
				f.press(keys...)

				lines := strings.Split(f.screen.View(size.width, size.height), "\n")
				require.Len(t, lines, size.height, "%s %s at %dx%d", tag, name, size.width, size.height)

				for _, line := range lines {
					require.Equal(t, size.width, ui.StringWidth(line),
						"%s %s at %dx%d: %q", tag, name, size.width, size.height, line)
				}
			}
		}
	}
}

// A file that could not be read in full is not saved over: what it
// says that could not be read (an exclusion under a misspelled key)
// would be lost.
func TestAFileReadInPartIsNotSavedOver(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, os.MkdirAll(f.env.ConfigDir, 0o700))
	require.NoError(t, os.WriteFile(f.env.ConfigPath(), []byte(`{"exlude": ["~/Music"]}`), 0o600))

	f.open(config.Load(f.env))
	f.press("right")
	assert.Contains(t, f.view(), "Not saved")
	assert.Contains(t, f.view(), "fix it in a text editor first")

	data, err := os.ReadFile(f.env.ConfigPath())
	require.NoError(t, err)
	assert.JSONEq(t, `{"exlude": ["~/Music"]}`, string(data))
}

// The label and the usage of every row the screen makes itself can be
// translated.
func TestEveryLabelOfTheScreenCanBeTranslated(t *testing.T) {
	f := newFixture(t)

	for _, r := range f.screen.rows {
		if r.kind == rowLimit {
			assert.True(t, i18n.HasText(r.setting.Label), r.setting.Label)
		}
	}
}
