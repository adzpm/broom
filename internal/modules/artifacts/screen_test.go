package artifacts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

func press(name string) tea.KeyPressMsg {
	switch name {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	default:
		r := []rune(name)

		return tea.KeyPressMsg{Code: r[0], Text: name}
	}
}

type screenFixture struct {
	t        *testing.T
	env      env.Env
	screen   *Screen
	opens    []Open
	revealed []string
}

func newScreenFixture(t *testing.T) *screenFixture {
	t.Helper()

	x := &screenFixture{t: t, env: envtest.New(t)}

	m := Module{
		git: func(env.Env) Git { return &fakeGit{} },
		openFiles: func(env.Env) OpenFiles {
			return func(context.Context) ([]Open, error) { return x.opens, nil }
		},
		reveal: func(_ context.Context, path string) error {
			x.revealed = append(x.revealed, path)

			return nil
		},
	}

	s, ok := m.Screen(ui.Deps{Env: x.env, Config: config.Config{}, Engine: safedelete.New(x.env), Dark: true}).(*Screen)
	require.True(t, ok)

	x.screen = s

	return x
}

func settle(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}

	msg := cmd()

	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return []tea.Msg{msg}
	}

	var out []tea.Msg
	for _, c := range batch {
		out = append(out, settle(c)...)
	}

	return out
}

func (x *screenFixture) run(cmd tea.Cmd) {
	for _, msg := range settle(cmd) {
		x.screen.Update(msg)
	}
}

func (x *screenFixture) keys(names ...string) {
	for _, name := range names {
		_, cmd := x.screen.Update(press(name))

		if x.screen.flow.Checking() {
			x.run(cmd)
		}
	}
}

func (x *screenFixture) scanned() {
	x.t.Helper()

	x.run(x.screen.Init())
	require.False(x.t, x.screen.flow.Scanning())
}

func (x *screenFixture) view() string { return ansi.Strip(x.screen.View(100, 30)) }

// fixtures: an old project with a big node_modules, a newer one with a
// small node_modules and a Rust target.
func (x *screenFixture) fixtures() {
	x.t.Helper()

	put(x.t, x.env, "code/old/package.json", "code/old/node_modules/a/index.js")
	envtest.Write(x.t, x.env.HomePath("code", "old", "node_modules", "big"), 256*1024)
	put(x.t, x.env, "code/new/package.json", "code/new/node_modules/a/index.js",
		"code/new/Cargo.toml", "code/new/target/debug/app")
	envtest.Write(x.t, x.env.HomePath("code", "new", "target", "big"), 96*1024)

	long := envtest.Epoch.AddDate(-3, 0, 0)
	for _, rel := range []string{"code/old/package.json", "code/old"} {
		require.NoError(x.t, os.Chtimes(x.env.HomePath(filepath.FromSlash(rel)), long, long))
	}
}

func TestScreenGroupsByProjectWithNothingSelected(t *testing.T) {
	x := newScreenFixture(t)
	x.fixtures()
	x.scanned()

	view := x.view()
	assert.Regexp(t, `▾\s+3y  ~/code/old`, view, "the project with its age")
	assert.Regexp(t, `◻\s+Node\.js  node_modules\s+\d+ kB`, view, "the tool and the folder")
	assert.Regexp(t, `◻\s+Rust     target`, view)
	assert.Contains(t, view, "SELECTED 0 OF 3", "nothing is preselected")
	assert.Equal(t, "by project, largest first", x.screen.Status())
	assert.Less(t, strings.Index(view, "~/code/old"), strings.Index(view, "~/code/new"), "the larger project first")

	x.keys("a")
	assert.Contains(t, x.view(), "SELECTED 0 OF 3", "select suggested takes nothing")
}

func TestScreenSortsAndGroupsByKind(t *testing.T) {
	x := newScreenFixture(t)
	x.fixtures()
	x.scanned()

	x.keys("s")
	assert.Equal(t, "by project, oldest first", x.screen.Status())

	x.keys("v")
	assert.Equal(t, "by kind, oldest first", x.screen.Status())

	view := x.view()
	assert.Regexp(t, `▾ Node\.js`, view)
	assert.Regexp(t, `3y  ~/code/old/node_modules`, view)
	assert.Less(t, strings.Index(view, "~/code/old/node_modules"), strings.Index(view, "~/code/new/node_modules"),
		"the oldest project first")

	// The selection survives a change of view.
	x.keys("down", "space")
	x.keys("v")
	assert.Contains(t, x.view(), "SELECTED 1 OF 3")
}

func TestScreenDetails(t *testing.T) {
	x := newScreenFixture(t)
	x.fixtures()
	x.scanned()

	view := x.view()
	assert.Contains(t, view, "Nothing is selected for you. What you select goes to the Trash; the space is free")

	x.keys("down")
	view = x.view()
	assert.Contains(t, view, "node_modules  ~/code/old")
	assert.Contains(t, view, "Node.js · ")
	assert.Contains(t, view, "moved to Trash")
	assert.Contains(t, view, "The project last changed 3 years ago")
	assert.Contains(t, view, "Offered because package.json lies next to it.")
	assert.Contains(t, view, "Made again by npm install.")

	x.keys("o")
}

// A folder that a process holds open at the confirmation is left out,
// even if it was not at the scan.
func TestScreenChecksForUseBeforeTheConfirmation(t *testing.T) {
	x := newScreenFixture(t)
	x.fixtures()
	x.scanned()

	x.opens = []Open{{Path: x.env.HomePath("code", "old"), Command: "zsh", Cwd: true}}

	x.keys("down", "space", "c")

	view := x.view()
	assert.NotContains(t, view, "CLEAN 1 ITEM")
	assert.Contains(t, view, "1 item will be left alone: opened by a running process since the scan")
}

func TestScreenRevealsInFinder(t *testing.T) {
	x := newScreenFixture(t)
	x.fixtures()
	x.scanned()

	_, cmd := x.screen.Update(press("o"))
	x.run(cmd)

	_, cmd = x.screen.Update(press("down"))
	x.run(cmd)

	_, cmd = x.screen.Update(press("o"))
	x.run(cmd)

	assert.Equal(t, []string{x.env.HomePath("code", "old"), x.env.HomePath("code", "old", "node_modules")},
		x.revealed)
}

// The details say what git established, and no more.
func TestScreenDetailsSayWhatGitEstablished(t *testing.T) {
	for state, want := range map[GitState]string{
		GitIgnored:         "Git ignores it.",
		GitNotTracked:      "No file in it is tracked by git.",
		GitUnanswered:      "Git could not answer for its repository",
		GitOtherRepository: "is not a git repository, so git was not asked",
		GitNoRepository:    "It is in no git repository, so git was not asked.",
	} {
		assert.Contains(t, gitLine(state), want)

		for other := range GitIgnored + 1 {
			if other != state {
				assert.NotEqual(t, gitLine(other), gitLine(state))
			}
		}
	}
}

// A folder of the configuration that was not searched is listed with
// its reason, even when nothing else is: an empty list is never the
// answer to a folder nobody looked in.
func TestScreenListsWhatWasNotSearched(t *testing.T) {
	x := newScreenFixture(t)
	x.screen.deps.Config.Artifacts.Folders = []string{x.env.HomePath("Projets")}
	x.scanned()

	view := x.view()
	assert.Contains(t, view, "Not searched")
	assert.Contains(t, view, "~/Projets")

	x.keys("down")
	assert.Contains(t, x.view(), "Not searched: not found.")
}

// When the list of open files cannot be had before the confirmation,
// every folder may be in use: none is taken silently.
func TestScreenTakesNothingWhenOpenFilesCannotBeRead(t *testing.T) {
	x := newScreenFixture(t)
	x.fixtures()
	x.scanned()

	x.screen.m.openFiles = func(env.Env) OpenFiles {
		return func(context.Context) ([]Open, error) { return nil, ErrNoOpenFiles }
	}

	x.keys("down", "space", "c")

	view := x.view()
	assert.NotContains(t, view, "CLEAN 1 ITEM")
	assert.Contains(t, view, "1 item will be left alone")
}
