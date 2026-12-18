package shell

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// Module names of other lengths and widths than English: long German
// compounds, and Chinese, whose characters take two cells each.
//
//nolint:gosmopolitan // the point of the case is text in other scripts
var foreignModules = map[string][][2]string{
	"German": {
		{
			"Bereinigung überflüssiger Zwischenspeicherdateien",
			"Zwischenspeicher, Protokolldateien, Papierkorb und Überbleibsel von Entwicklungswerkzeugen",
		},
		{"Programmdeinstallationsassistent", "Ein Programm und alles, was es in Ihrer Bibliothek hinterlassen hat"},
	},
	"Chinese": {
		{"垃圾清理", "缓存、日志、废纸篓、浏览器数据和开发者遗留文件"},
		{"卸载应用程序", "一个应用程序及其留在资源库中的一切，移到废纸篓"},
	},
}

func foreignHome(t *testing.T, names [][2]string, width, height int) *App {
	t.Helper()

	modules := make([]module.Module, 0, len(names))
	for _, n := range names {
		info := module.Info{ID: n[0], Title: n[0], Description: n[1]}
		modules = append(modules, fakeModule{screen: &fakeScreen{}, info: info})
	}

	app := New(modules, ui.Deps{Env: envtest.New(t), Dark: true})
	app.Update(tea.WindowSizeMsg{Width: width, Height: height})

	return app
}

func TestTheFrameFitsWordsOfAnyLengthAndWidth(t *testing.T) {
	sizes := []struct{ w, h int }{{80, 24}, {50, 12}, {120, 36}, {81, 30}, {79, 23}}

	for lang, names := range foreignModules {
		for _, size := range sizes {
			for _, keys := range [][]string{nil, {"j"}, {"?"}, {"enter"}, {"enter", "?"}} {
				app := foreignHome(t, names, size.w, size.h)
				press(app, keys...)

				lines := strings.Split(app.View().Content, "\n")
				require.Len(t, lines, size.h, "%s at %dx%d after %v", lang, size.w, size.h, keys)

				for _, line := range lines {
					require.Equal(t, size.w, ui.StringWidth(line), "%s at %dx%d after %v: %q", lang, size.w, size.h, keys, line)
				}
			}
		}

		// With room for them, the names are whole and the cursor marked.
		app := foreignHome(t, names, 160, 36)
		view := text(app)
		assert.Contains(t, view, "▶ 01  "+names[0][0], lang)
		assert.Contains(t, view, names[0][1], lang)
		assert.Contains(t, view, "02  "+names[1][0], lang)
		assert.True(t, hasFacts(view), lang)
	}
}

func TestTheMastheadShowsWhereThereIsRoom(t *testing.T) {
	drawsTheSandboxChip(t)

	app, _ := newHome(t, 3, 80, 24)
	assert.True(t, hasFacts(text(app)), "the main screen has the facts from 80x24")
	assert.Contains(t, text(app), "HOME     ~ ", "home is the home, and the chip says it is a sandbox")
	assert.NotContains(t, text(app), "~ · SANDBOX")

	press(app, "enter")
	assert.False(t, hasFacts(text(app)), "a module at 80x24 keeps its rows for itself")
	assert.Contains(t, rowOf(t, text(app)), " BROOM ")

	app.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	view := text(app)
	assert.Equal(t, factsOnEveryScreen, hasFacts(view),
		"a tall terminal has the facts everywhere, or on the main screen only")
	assert.True(t, strings.HasSuffix(rowOf(t, view), "IDLE ·  SANDBOX   "), "the sandbox chip stays at the right")

	lines := strings.Split(view, "\n")
	for _, line := range lines[:len(lines)-2] {
		assert.NotContains(t, line, "do the thing", "the keys are not in the masthead")
	}

	assert.Contains(t, lines[len(lines)-2], "do the thing", "they are at the foot, as on every screen")

	press(app, "esc")
	app.Update(ui.BackMsg{})
	assert.True(t, hasFacts(text(app)), "and the main screen its facts")
}

func TestWithoutMotionNothingAsksForFrames(t *testing.T) {
	was := ui.Motion()

	ui.SetMotion(false)
	t.Cleanup(func() { ui.SetMotion(was) })

	app, _ := newHome(t, 3, 80, 24)

	press(app, "j", "j", "enter")

	assert.Equal(t, ui.Still, app.activity(), "nothing moves, so the clock stands")
}
