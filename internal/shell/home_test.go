package shell

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// newHome builds the main screen over count modules, the way stage 2
// fills it: six cleaners, the disk usage view and undo make eight.
func newHome(t *testing.T, count, width, height int) (*App, []*fakeScreen) {
	t.Helper()

	modules := make([]module.Module, 0, count)
	screens := make([]*fakeScreen, 0, count)

	for i := range count {
		screen := &fakeScreen{}

		screens = append(screens, screen)
		modules = append(modules, fakeModule{screen: screen, info: module.Info{
			ID: fmt.Sprintf("m%d", i+1), Title: fmt.Sprintf("Module %d", i+1),
			Description: fmt.Sprintf("Does thing number %d", i+1),
		}})
	}

	app := New(modules, ui.Deps{Env: envtest.New(t), Dark: true})
	app.Update(tea.WindowSizeMsg{Width: width, Height: height})

	return app, screens
}

// cursorRow returns the line of the main screen the cursor is on.
func cursorRow(t *testing.T, app *App) string {
	t.Helper()

	var rows []string

	for line := range strings.SplitSeq(text(app), "\n") {
		if strings.HasPrefix(line, "▶ ") {
			rows = append(rows, line)
		}
	}

	require.Len(t, rows, 1, "exactly one row has the cursor, and it is on screen:\n%s", text(app))

	return rows[0]
}

func TestHomeFitsEightModulesAt80x24(t *testing.T) {
	app, screens := newHome(t, 8, 80, 24)

	view := text(app)

	for i := 1; i <= 8; i++ {
		assert.Contains(t, view, fmt.Sprintf("%02d  Module %d", i, i), "every module is on screen")
	}

	assert.Contains(t, view, "Does thing number 1", "the chosen one with what it does")
	assert.Contains(t, view, "Sweeps what your Mac no longer needs.")
	assert.Contains(t, view, "Configuration: none")
	assert.NotContains(t, view, "more", "nothing is hidden, so nothing says so")

	// The cursor is on screen on every row, down to the last and back.
	for i := 1; i <= 8; i++ {
		assert.Contains(t, cursorRow(t, app), fmt.Sprintf("▶ %02d  Module %d ", i, i))
		assert.Contains(t, text(app), fmt.Sprintf("Does thing number %d", i))
		press(app, "j")
	}

	assert.Contains(t, cursorRow(t, app), "▶ 08  Module 8 ", "the cursor stops at the last module")

	press(app, "enter")
	assert.True(t, screens[7].initialized, "the last module opens")
	assert.Contains(t, text(app), "fake screen body")
}

func TestHomePutsTheDescriptionUnderTheChosenModule(t *testing.T) {
	app, _ := newHome(t, 5, 80, 24)

	lines := strings.Split(text(app), "\n")

	var at int

	for i, line := range lines {
		if strings.HasPrefix(line, "▶ 01  Module 1") {
			at = i
		}
	}

	require.NotZero(t, at)
	assert.Equal(t, "Does thing number 1", strings.TrimSpace(lines[at+1]), "the description has its own line")
	assert.Equal(t, "02  Module 2", strings.TrimSpace(lines[at+2]))
	assert.Contains(t, text(app), "Module 5")
}

func TestHomeScrollsWhenTheModulesDoNotFit(t *testing.T) {
	// The smallest terminal the interface is drawn in.
	app, screens := newHome(t, 8, 50, 12)

	view := text(app)
	assert.Contains(t, view, "▶ 01  Module 1 ")
	assert.Regexp(t, `↓ \d+ more`, view)
	assert.NotRegexp(t, `↑ \d+ more`, view)
	assert.NotContains(t, view, "Module 8")
	assert.Contains(t, view, "Configuration: none", "what is in force stays in sight")

	for i := 2; i <= 8; i++ {
		press(app, "j")
		assert.Contains(t, cursorRow(t, app), fmt.Sprintf("▶ %02d  Module %d ", i, i), "the list follows the cursor down")
	}

	view = text(app)
	assert.Regexp(t, `↑ \d+ more`, view)
	assert.NotRegexp(t, `↓ \d+ more`, view)
	assert.NotContains(t, view, "Module 1 ")

	for i := 7; i >= 1; i-- {
		press(app, "k")
		assert.Contains(t, cursorRow(t, app), fmt.Sprintf("▶ %02d  Module %d ", i, i), "and back up")
	}

	press(app, "j", "j", "j")
	assert.Regexp(t, `↓ \d+ more`, text(app))

	press(app, "enter")
	assert.True(t, screens[3].initialized, "the module under the cursor is the one that opens")
}

func TestHomeFollowsAResize(t *testing.T) {
	app, _ := newHome(t, 8, 80, 12)

	press(app, "j", "j", "j", "j", "j", "j", "j")
	assert.Contains(t, cursorRow(t, app), "▶ 08  Module 8 ")

	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	assert.Contains(t, cursorRow(t, app), "▶ 08  Module 8 ")
	assert.Contains(t, text(app), "Module 1 ", "with room for all of them, all of them are back")
	assert.NotContains(t, text(app), "more")
}

func TestHomeFitsTheTerminalExactlyWithAnyNumberOfModules(t *testing.T) {
	for _, count := range []int{0, 1, 3, 8, 20} {
		for _, size := range []struct{ w, h int }{{80, 24}, {50, 12}, {132, 43}, {80, 13}, {64, 16}} {
			app, _ := newHome(t, count, size.w, size.h)

			for step := range count + 1 {
				lines := strings.Split(app.View().Content, "\n")
				require.Len(t, lines, size.h, "%d modules at %dx%d, step %d", count, size.w, size.h, step)

				for _, line := range lines {
					require.LessOrEqual(t, ui.StringWidth(line), size.w,
						"%d modules at %dx%d, step %d: %q", count, size.w, size.h, step, line)
				}

				if count > 0 {
					cursorRow(t, app)
				}

				press(app, "j")
			}
		}
	}
}

func TestHomeShowsTheCursorByItsBandAloneWithColor(t *testing.T) {
	ui.SetMonochrome(false)
	t.Cleanup(func() { ui.SetMonochrome(true) })

	app, _ := newHome(t, 8, 80, 24)
	view := text(app)

	assert.NotContains(t, view, ui.Pointer, "the band alone shows the cursor")

	// The numbers stand in one column, the chosen one's too.
	lines := strings.Split(view, "\n")
	first := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "01  Module 1") })
	assert.Equal(t, strings.Index(lines[first], "01"), strings.Index(lines[first+2], "02"))
	assert.Equal(t, strings.Index(lines[first], "Module"), strings.Index(lines[first+1], "Does"))
}
