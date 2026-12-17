package updates

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// run runs 'broom updates ...' with the applications and the servers
// given, and returns what it printed.
func run(t *testing.T, e env.Env, apps []App, web *fakeWeb, args ...string) string {
	t.Helper()

	m, ok := New(func(env.Env) []App { return apps }, WithFetcher(func(env.Env) Fetcher { return web })).(Module)
	require.True(t, ok)

	var out bytes.Buffer

	cmd := m.CommandLine(module.CommandContext{
		Deps:        func() (ui.Deps, error) { return ui.Deps{Env: e}, nil },
		Out:         &out,
		Interactive: func() bool { return false },
	})
	cmd.Writer, cmd.ErrWriter = &out, &out

	require.NoError(t, cmd.Run(t.Context(), append([]string{"updates"}, args...)))

	return out.String()
}

func commandApps(t *testing.T, e env.Env) ([]App, *fakeWeb) {
	t.Helper()

	casks(t, e, `[{"token":"viewer","version":"1.2"}]`, map[string]string{"viewer": "1.0"})

	web := &fakeWeb{answers: map[string][]byte{
		"https://example.com/editor.xml": []byte(editorFeed),
		lookupURL("com.vendor.notes", "us"): []byte(`{"resultCount":1,"results":[{"kind":"mac-software",` +
			`"bundleId":"com.vendor.notes","version":"2.0","trackId":42}]}`),
	}}

	return []App{
		{Path: e.SysPath("Applications", "Editor.app"), Name: "Editor", ID: "com.example.editor", Short: "4.2.1",
			Build: "4210", Feed: "https://example.com/editor.xml"},
		{Path: e.SysPath("Applications", "viewer.app"), Name: "viewer", Short: "1.0"},
		{Path: e.SysPath("Applications", "Notes.app"), Name: "Notes", ID: "com.vendor.notes", Short: "2.0", Store: true},
		{Path: e.SysPath("Applications", "Plain.app"), Name: "Plain\x1b[2J\nname", Short: "1.0"},
	}, web
}

func TestTheCommandGoesOnlineOnlyWithCheck(t *testing.T) {
	e := envtest.New(t)
	apps, web := commandApps(t, e)

	out := run(t, e, apps, web)
	assert.Zero(t, web.count(), "without --check nothing is asked")
	assert.Contains(t, out, "'broom updates --check' asks at least 2 servers about 2 applications.")
	assert.Contains(t, out, "brew upgrade --cask viewer")
	assert.Contains(t, out, "Homebrew's cask data is from")

	out = run(t, e, apps, web, "--json")
	assert.Zero(t, web.count())

	var doc reportJSON
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	assert.False(t, doc.Checked)
	assert.Equal(t, []string{"example.com", "itunes.apple.com"}, doc.Servers)
	assert.Equal(t, "us", doc.Country)

	statuses := map[string]Status{}
	for _, a := range doc.Applications {
		statuses[a.Name] = a.Status
	}

	assert.Equal(t, map[string]Status{
		"Editor": StatusNotChecked, "viewer": StatusUpdate, "Notes": StatusNotChecked, "Plain\x1b[2J\nname": StatusUnknown,
	}, statuses, "JSON holds every name exactly")

	out = run(t, e, apps, web, "--check", "--json")
	assert.Equal(t, 2, web.count())

	doc = reportJSON{}
	require.NoError(t, json.Unmarshal([]byte(out), &doc))
	assert.True(t, doc.Checked)

	for _, a := range doc.Applications {
		statuses[a.Name] = a.Status
	}

	assert.Equal(t, StatusUpdate, statuses["Editor"])
	assert.Equal(t, StatusUpToDate, statuses["Notes"])

	for _, a := range doc.Applications {
		if a.Name == "Notes" {
			assert.Equal(t, ManagedByAppStore, a.ManagedBy)
			assert.Equal(t, "macappstore://apps.apple.com/app/id42?mt=12", a.Sources[0].StorePage)
		}
	}
}

// A name from the disk is printed for a person without a character
// that moves the cursor.
func TestTheCommandPrintsNamesSafely(t *testing.T) {
	e := envtest.New(t)
	apps, web := commandApps(t, e)

	out := run(t, e, apps, web, "--check")
	assert.NotContains(t, out, "\x1b")
	assert.Contains(t, out, `"Plain\x1b[2J\nname"`)
	assert.Contains(t, out, "Asked 2 servers in")

	for line := range strings.SplitSeq(out, "\n") {
		assert.NotContains(t, line, "\r")
	}
}

func TestTheCommandTakesNoArguments(t *testing.T) {
	m, _ := New(nil).(Module)

	var out bytes.Buffer

	cmd := m.CommandLine(module.CommandContext{Deps: func() (ui.Deps, error) { return ui.Deps{}, nil }, Out: &out})
	cmd.Writer, cmd.ErrWriter = &out, &out

	require.ErrorIs(t, cmd.Run(t.Context(), []string{"updates", "zed"}), ErrArguments)
}
