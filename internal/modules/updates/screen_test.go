package updates

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// driver runs the screen the way the shell does: it feeds keys and
// carries every command to its end.
type driver struct {
	t      *testing.T
	s      *screen
	closed bool
	opened []string
}

func drive(t *testing.T, e env.Env, apps []App, web Fetcher) *driver {
	t.Helper()

	d := &driver{t: t}

	m, ok := New(func(env.Env) []App { return apps }, WithFetcher(func(env.Env) Fetcher { return web })).(Module)
	require.True(t, ok)

	m.opener = func(_ context.Context, page string) error {
		d.opened = append(d.opened, page)

		return nil
	}

	d.s = newScreen(m, ui.Deps{Env: e, Dark: true})
	d.s.filter.SetVirtualCursor(false)
	d.run(d.s.Init())

	return d
}

func (d *driver) run(cmd tea.Cmd) {
	d.t.Helper()

	for _, msg := range settle(cmd) {
		if _, back := msg.(ui.BackMsg); back {
			d.closed = true

			continue
		}

		if strings.Contains(strings.ToLower(fmt.Sprintf("%T", msg)), "tick") {
			continue
		}

		_, next := d.s.Update(msg)
		d.run(next)
	}
}

func settle(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}

	msg := cmd()

	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		if msg == nil {
			return nil
		}

		return []tea.Msg{msg}
	}

	parts := make([][]tea.Msg, len(batch))

	var wg sync.WaitGroup
	for i, c := range batch {
		wg.Go(func() { parts[i] = settle(c) })
	}

	wg.Wait()

	return slices.Concat(parts...)
}

func (d *driver) keys(names ...string) {
	d.t.Helper()

	for _, name := range names {
		var msg tea.KeyPressMsg

		switch name {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		default:
			r := []rune(name)[0]
			msg = tea.KeyPressMsg{Code: r, Text: name}
		}

		_, cmd := d.s.Update(msg)
		d.run(cmd)
	}
}

func (d *driver) view() string { return ansi.Strip(d.s.View(80, 20)) }

func screenApps(t *testing.T) (env.Env, []App, *fakeWeb) {
	t.Helper()

	e := envtest.New(t)
	apps, web := commandApps(t, e)

	return e, apps, web
}

func TestTheScreenAsksOnlyOnItsKey(t *testing.T) {
	e, apps, web := screenApps(t)
	d := drive(t, e, apps, web)

	view := d.view()

	assert.Zero(t, web.count(), "opening the list asks nobody")
	assert.Contains(t, view, "c asks at least 2 servers about 2 applications")
	assert.Contains(t, view, "NOT CHECKED")
	assert.Contains(t, view, "1 update")

	d.keys("c")
	assert.Equal(t, 2, web.count())
	assert.False(t, d.s.Working())

	view = d.view()
	assert.Contains(t, view, "asked 2 servers in")
	assert.Contains(t, view, "2 updates")
	assert.NotContains(t, view, "NOT CHECKED")
	assert.NotContains(t, view, "\x1b[2J", "a name is printed without what moves the cursor")
}

func TestSortAndFilter(t *testing.T) {
	e, apps, web := screenApps(t)
	d := drive(t, e, apps, web)

	d.keys("c", "s")
	assert.Equal(t, sortSource, d.s.sort)
	assert.Equal(t, "viewer", d.s.rows[0].App.Name, "Homebrew first")

	d.keys("s")
	assert.Equal(t, sortStatus, d.s.sort)
	assert.Equal(t, StatusUpdate, d.s.rows[0].Status(), "what needs doing first")

	d.keys("/", "a", "p", "p", " ", "s", "t", "o", "r", "e", "enter")
	require.Len(t, d.s.rows, 1, "the filter takes the source too")
	assert.Equal(t, "Notes", d.s.rows[0].App.Name)

	d.keys("esc")
	assert.Len(t, d.s.rows, 4, "esc clears the filter first")
	assert.False(t, d.closed)

	d.keys("esc")
	assert.True(t, d.closed)
}

// The App Store opens only on its key, only for an application from
// there, and only once a check has learned its page.
func TestTheAppStoreOpensOnlyOnItsKey(t *testing.T) {
	e, apps, web := screenApps(t)
	d := drive(t, e, apps, web)

	d.keys("/", "n", "o", "t", "e", "s", "enter", "a")
	assert.Empty(t, d.opened)
	assert.Contains(t, d.view(), "Check first (c)")

	d.keys("c", "a")
	// envtest is not the real machine: like a sandbox, nothing is opened.
	assert.Empty(t, d.opened)
	assert.Contains(t, d.view(), "Sandbox: the App Store is not opened from here.")

	d.s.deps.Env.Root, d.s.deps.Env.Sandboxed = "/", false
	d.keys("a")
	assert.Equal(t, []string{"macappstore://apps.apple.com/app/id42?mt=12"}, d.opened)

	d.keys("/")
	d.keys("esc", "/", "p", "l", "a", "i", "n", "enter", "a")
	assert.Len(t, d.opened, 1)
	assert.Contains(t, d.view(), "This application is not from the App Store.")
}

func TestACheckCanBeStoppedFromTheScreen(t *testing.T) {
	e, apps, _ := screenApps(t)
	web := &fakeWeb{hang: true}
	d := drive(t, e, apps, web)

	// The check runs on its own; esc stops it, and the screen stays.
	_, cmd := d.s.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	assert.True(t, d.s.Working())
	assert.Contains(t, d.s.Status(), "checking")

	done := make(chan struct{})

	go func() {
		d.run(cmd)
		close(done)
	}()

	d.s.stop()
	<-done

	assert.False(t, d.s.Working())
	assert.False(t, d.closed)
	assert.Contains(t, d.view(), "the check was stopped")
}

// Every view fills exactly the space it is given, in English, in
// Russian, and in the pseudo-languages whose words are longer or wider
// than any real one's.
func TestTheScreenKeepsItsShapeInEveryLanguage(t *testing.T) {
	t.Cleanup(func() {
		require.NoError(t, i18n.Set("en"))
		ui.SetLanguage("en")
	})

	views := map[string][]string{"list": nil, "checked": {"c"}, "filter": {"c", "/", "z"}, "sorted": {"c", "s"}}

	for _, tag := range []string{"en", "ru", i18n.Pseudo, i18n.PseudoWide} {
		require.NoError(t, i18n.Set(tag))
		ui.SetLanguage(tag)

		for name, keys := range views {
			e, apps, web := screenApps(t)
			d := drive(t, e, apps, web)
			d.keys(keys...)

			for _, size := range [][2]int{{80, 20}, {50, 8}, {120, 36}, {64, 5}} {
				lines := strings.Split(d.s.View(size[0], size[1]), "\n")
				require.Len(t, lines, size[1], "%s %s at %dx%d", tag, name, size[0], size[1])

				for i, line := range lines {
					require.Equal(t, size[0], ui.StringWidth(line), "%s %s at %dx%d, line %d: %q",
						tag, name, size[0], size[1], i, ansi.Strip(line))
				}
			}
		}
	}
}

func TestNoApplications(t *testing.T) {
	d := drive(t, envtest.New(t), nil, &fakeWeb{})

	assert.Contains(t, d.view(), "NO APPLICATIONS FOUND")
	assert.Equal(t, "0 applications", d.s.Status())
}
