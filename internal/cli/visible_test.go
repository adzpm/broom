package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/history/historytest"
	"github.com/adzpm/broom/internal/safedelete"
)

// hostile is a file name made to lie: it clears the screen, starts a
// line of its own that reads like output of broom, goes back to the
// start of the line, and turns the direction of what follows.
const hostile = "evil\x1b[2J\x1b[31m\nremoved 9 GB  Documents\rall \u202efdp.txt"

// hostileShown is how any line of output writes that name.
const hostileShown = `evil\x1b[2J\x1b[31m\nremoved 9 GB  Documents\rall \u202efdp.txt`

// assertPlain checks what a person reads: no character in it does
// anything but draw, apart from the line feeds between the lines, and
// no line is one the file name wrote.
func assertPlain(t *testing.T, out string, args ...string) {
	t.Helper()

	for line := range strings.SplitSeq(out, "\n") {
		assert.Equal(t, core.OneLine(line), line, "%v: a character that does not draw got through", args)
		assert.False(t, strings.HasPrefix(line, "removed 9 GB"), "%v: the name wrote a line of its own: %q", args, line)
	}

	assert.NotContains(t, out, "\x1b", args)
	assert.NotContains(t, out, "\r", args)
	assert.NotContains(t, out, "\u202e", args)
}

// hostileHome is a home in which every module finds something under
// the hostile name.
func hostileHome(t *testing.T) env.Env {
	t.Helper()

	e := historytest.Ticking(envtest.New(t))
	envtest.Mkdir(t, e.TrashDir())

	// junk: a log folder (safe) and a cache nobody can attribute.
	envtest.Write(t, e.HomePath("Library", "Logs", hostile, "app.log"), 8192)
	envtest.Write(t, e.HomePath("Library", "Caches", hostile, "blob"), 8192)

	// large, and disk usage.
	envtest.Write(t, e.HomePath("Movies", hostile+".mov"), 3*1000*1000)

	// dupes: the same content under two names.
	content := bytes.Repeat([]byte("broom sweeps. "), 20_000)

	for _, path := range []string{e.HomePath("Pictures", hostile), e.HomePath("Pictures", "copy of "+hostile)} {
		envtest.Mkdir(t, filepath.Dir(path))
		require.NoError(t, os.WriteFile(path, content, 0o644))
	}

	// The older of the two is the one that stays.
	old := envtest.Epoch.AddDate(-1, 0, 0)
	require.NoError(t, os.Chtimes(e.HomePath("Pictures", hostile), old, old))

	envtest.Mkdir(t, e.ConfigDir)
	require.NoError(t, os.WriteFile(e.ConfigPath(), []byte(`{"duplicates": {"min_size": 1}}`), 0o600))

	// uninstall: an application of that name, with something it left.
	app := e.SysPath("Applications", hostile+".app")
	envtest.Write(t, filepath.Join(app, "Contents", "MacOS", "main"), 4096)
	require.NoError(t, os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(
		`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.evil</string>`+
			`<key>CFBundleName</key><string>`+"Evil\u202e\nApp"+`</string></dict></plist>`), 0o644))
	envtest.Write(t, e.HomePath("Library", "Application Support", hostile, "data"), 4096)

	// startup: a launch agent in a file of that name.
	agent := e.HomePath("Library", "LaunchAgents", hostile+".plist")
	envtest.Mkdir(t, filepath.Dir(agent))
	require.NoError(t, os.WriteFile(agent, []byte(
		`<plist version="1.0"><dict><key>Label</key><string>`+"com.example.evil\u202e\nagent"+`</string>`+
			`<key>ProgramArguments</key><array><string>/usr/bin/true</string></array></dict></plist>`), 0o644))

	return e
}

// Every module, every command that prints for a person: a name with
// control characters in it is shown quoted, as one line, and nothing
// in the output can move the cursor, erase the screen or start a line
// of its own.
func TestNoCommandPrintsAFileNameAsItIs(t *testing.T) {
	e := hostileHome(t)

	movie := e.HomePath("Movies", hostile+".mov")
	extra := e.HomePath("Pictures", "copy of "+hostile)

	commands := [][]string{
		{"scan"},
		{"clean", "--dry-run"},
		{"clean", "--dry-run", "--rule", "user-caches"},
		{"rules"},
		{"scan", "--module", "large", "--min-size", "1MB"},
		{"clean", "--module", "large", "--min-size", "1MB", "--dry-run", "--path", movie},
		{"clean", "--module", "large", "--min-size", "1MB", "--dry-run", "--path", movie + ".gone"},
		{"scan", "--module", "dupes"},
		{"clean", "--module", "dupes", "--dry-run", "--path", extra},
		{"scan", "--module", "diskusage", "--depth", "3"},
		{"scan", "--module", "diskusage", "--path", e.HomePath("Movies")},
		{"clean", "--module", "diskusage", "--dry-run", "--path", movie},
		{"clean", "--module", "diskusage", "--dry-run", "--path", movie, "--path", e.HomePath("Movies")},
		{"clean", "--module", "diskusage", "--dry-run", "--path", "relative/" + hostile},
		{"scan", "--module", "uninstall"},
		{"rules", "--module", "uninstall"},
		{"clean", "--module", "uninstall", "--dry-run", "--path", e.SysPath("Applications", hostile+".app")},
		{"startup"},
		{"startup", "list"},
		{"startup", "disable", "--dry-run", "no.such." + hostile},
	}

	shown := 0

	for _, args := range commands {
		out, err := run(t, e, "", false, args...)

		assertPlain(t, out, args...)

		if err != nil {
			assertPlain(t, err.Error(), args...)
		}

		if err == nil {
			require.NotEmpty(t, out, args)
		}

		if strings.Contains(out, hostileShown) {
			shown++
		}
	}

	// Not every command names it (the list of rules, a label that is
	// not a file name); most do.
	assert.GreaterOrEqual(t, shown, 10, "the name is in the output, written out: the commands are not silent about it")

	// The removal itself, and what undo says about it afterwards.
	out, err := run(t, e, "", false, "clean", "--yes", "--rule", "user-logs")
	require.NoError(t, err, out)
	assertPlain(t, out, "clean --yes")
	assert.Contains(t, out, `"~/Library/Logs/`+hostileShown+`"`, "the path is quoted, with what does not draw written out")
	assert.NoDirExists(t, e.HomePath("Library", "Logs", hostile))

	historytest.Trash(t, e, safedelete.New(e), movie)

	for _, args := range [][]string{
		{"undo"},
		{"undo", "--last", "--dry-run"},
		{"undo", movie + ".never"},
		{"undo", movie, "--yes"},
		{"undo", movie, "--yes"}, // once more: restored already
	} {
		out, err := run(t, e, "", false, args...)

		assertPlain(t, out, args...)

		if err != nil {
			assertPlain(t, err.Error(), args...)
		}
	}

	assert.FileExists(t, movie, "undo put it back under its real name")
}

// JSON is for programs: the name stands there exactly, in the escapes
// of JSON, and a program that decodes it gets the bytes on disk.
func TestJSONKeepsAFileNameExact(t *testing.T) {
	e := hostileHome(t)

	movie := e.HomePath("Movies", hostile+".mov")

	// Every string of a JSON document, wherever it stands.
	var collect func(v any, into *[]string)

	collect = func(v any, into *[]string) {
		switch v := v.(type) {
		case string:
			*into = append(*into, v)
		case []any:
			for _, item := range v {
				collect(item, into)
			}
		case map[string]any:
			for _, item := range v {
				collect(item, into)
			}
		}
	}

	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"scan", "--json"}, e.HomePath("Library", "Logs", hostile)},
		{[]string{"scan", "--module", "large", "--min-size", "1MB", "--json"}, movie},
		{[]string{"scan", "--module", "dupes", "--json"}, e.HomePath("Pictures", "copy of "+hostile)},
		{[]string{"scan", "--module", "diskusage", "--depth", "2", "--json"}, movie},
		{[]string{"scan", "--module", "uninstall", "--json"}, e.SysPath("Applications", hostile+".app")},
		{[]string{"startup", "--json"}, e.HomePath("Library", "LaunchAgents", hostile+".plist")},
	} {
		out, err := run(t, e, "", false, tt.args...)
		require.NoError(t, err, tt.args)

		var doc any

		require.NoError(t, json.Unmarshal([]byte(out), &doc), "%v: %s", tt.args, out)

		var texts []string

		collect(doc, &texts)
		assert.Contains(t, texts, tt.want, "%v: the exact path", tt.args)
		assert.NotContains(t, out, "\x1b", "%v: JSON itself escapes what is not text", tt.args)
	}

	historytest.Trash(t, e, safedelete.New(e), movie)

	out, err := run(t, e, "", false, "undo", "--json")
	require.NoError(t, err)

	var list undoListJSON

	require.NoError(t, json.Unmarshal([]byte(out), &list), out)
	require.NotEmpty(t, list.Runs)
	assert.Equal(t, movie, list.Runs[0].Entries[0].Path)
}
