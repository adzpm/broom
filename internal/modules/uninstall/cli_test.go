package uninstall_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/cli"
	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/modules/uninstall"
)

const infoPlist = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>ID</string>
<key>CFBundleShortVersionString</key><string>1.0</string>
</dict></plist>`

func bundle(t *testing.T, e env.Env, rel, id string) {
	t.Helper()

	path := e.SysPath(filepath.FromSlash(rel))
	envtest.Mkdir(t, filepath.Join(path, "Contents"))
	require.NoError(t, os.WriteFile(filepath.Join(path, "Contents", "Info.plist"),
		[]byte(strings.Replace(infoPlist, "ID", id, 1)), 0o644))
	envtest.Write(t, filepath.Join(path, "Contents", "MacOS", "main"), 64*1024)
}

// machine is a fixture with an application that may go, one that is
// running, leftovers of both, something system-wide and an orphan.
func machine(t *testing.T) env.Env {
	t.Helper()

	e := envtest.New(t, env.Proc{PID: 3, Path: "/Applications/Browser.app/Contents/MacOS/main", Name: "Browser"})

	bundle(t, e, "Applications/Editor.app", "com.example.editor")
	bundle(t, e, "Applications/Browser.app", "com.web.browser")

	for _, rel := range []string{
		"Library/Caches/com.example.editor/data",
		"Library/Preferences/com.example.editor.plist",
		"Library/Preferences/ByHost/com.example.editor.0A1B2C3D-0000-4000-8000-00000000C0DE.plist",
		"Library/Group Containers/TEAM123456.editor/store",
		"Library/Caches/com.web.browser/data",
		"Library/Caches/com.gone.painter/data",
		"Library/Application Support/com.gone.painter/data",
		"Documents/thesis.docx",
	} {
		envtest.Write(t, e.HomePath(filepath.FromSlash(rel)), 8192)
	}

	envtest.Write(t, e.SysPath("Library", "Application Support", "com.example.editor", "license"), 100)

	// What codesign would say: only a scan reads it, so a group
	// container can only reach the command line through the rules the
	// scan writes.
	require.NoError(t, os.WriteFile(e.SysPath(uninstall.FactsFile), []byte(
		`{"signatures": {"Applications/Editor.app": {"team": "TEAM123456", "groups": ["TEAM123456.editor"]}}}`), 0o644))

	return e
}

func run(t *testing.T, e env.Env, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	root := cli.New(cli.WithEnv(e), cli.WithOutput(&out), cli.WithInput(strings.NewReader(""), false)).Root()
	root.ErrWriter = &out

	err := root.Run(context.Background(), append([]string{"broom"}, args...))

	return out.String(), err
}

// size is the size column of the listing. What a folder occupies
// differs between filesystems, so the tests leave it out.
var size = regexp.MustCompile(` [0-9.]+ (B|kB|MB) `)

// lines returns the lines of the output that start with a prefix,
// with single spaces and without the size.
func lines(output, prefix string) []string {
	var out []string

	for line := range strings.SplitSeq(output, "\n") {
		if strings.HasPrefix(line, prefix) {
			out = append(out, size.ReplaceAllString(strings.Join(strings.Fields(line), " "), " "))
		}
	}

	return out
}

const editorRule = "uninstall-com-example-editor"

func TestCommandLineListsApplicationsAsRules(t *testing.T) {
	out, err := run(t, machine(t), "rules", "--module", "uninstall")
	require.NoError(t, err)

	assert.Contains(t, out, "uninstall-com-web-browser")
	assert.Contains(t, out, editorRule)
	assert.Contains(t, out, "uninstall-needs-admin")
	assert.Contains(t, out, "uninstall-orphans")
	assert.Contains(t, out, "Leftovers of removed applications")
}

func TestCommandLineScan(t *testing.T) {
	e := machine(t)

	out, err := run(t, e, "scan", "--module", "uninstall")
	require.NoError(t, err)

	assert.Contains(t, out, "Applications\n")
	assert.Contains(t, out, "Editor ("+editorRule+") · caution · 5 items")
	assert.Contains(t, out, "Browser.app  [in use by Browser]")
	assert.Contains(t, out, "Needs administrator rights, not removed\n")
	assert.Contains(t, out, "Leftovers of removed applications\n")
	assert.Contains(t, out, "~/Library/Caches/com.gone.painter")
	assert.Contains(t, out, "'broom clean' would take 0 items",
		"nothing of an application is ever taken without being named")

	raw, err := run(t, e, "scan", "--module", "uninstall", "--json")
	require.NoError(t, err)

	var parsed struct {
		Findings []struct {
			Path     string `json:"path"`
			Risk     string `json:"risk"`
			Disposal string `json:"disposal"`
			Note     string `json:"note"`
			Selected bool   `json:"selected"`
		} `json:"findings"`
	}

	require.NoError(t, json.Unmarshal([]byte(raw), &parsed))
	require.NotEmpty(t, parsed.Findings)

	for _, f := range parsed.Findings {
		assert.Equal(t, "caution", f.Risk, f.Path)
		assert.Equal(t, "trash", f.Disposal, f.Path)
		assert.False(t, f.Selected, f.Path)
		assert.NotEmpty(t, f.Note, "%s: the reason is part of the finding", f.Path)
	}
}

func TestCommandLineDryRunListsExactlyWhatARealRunMoves(t *testing.T) {
	e := machine(t)

	out, err := run(t, e, "clean", "--module", "uninstall", "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing to clean.", "without a rule no application is touched")

	dry, err := run(t, e, "clean", "--module", "uninstall", "--rule", editorRule, "--dry-run")
	require.NoError(t, err)

	want := []string{
		"would trash " + editorRule + " " + e.SysPath("Applications", "Editor.app"),
		"would trash " + editorRule + " ~/Library/Caches/com.example.editor",
		"would trash " + editorRule + " ~/Library/Preferences/com.example.editor.plist",
		"would trash " + editorRule +
			" ~/Library/Preferences/ByHost/com.example.editor.0A1B2C3D-0000-4000-8000-00000000C0DE.plist",
		"would trash " + editorRule + " ~/Library/Group Containers/TEAM123456.editor",
	}

	assert.Equal(t, want, lines(dry, "would trash"))
	assert.Empty(t, lines(dry, "leave alone"))
	assert.Contains(t, dry, "Dry run: 5 items")
	assert.Contains(t, dry, "Nothing was changed.")
	assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Editor.app")), "a dry run moves nothing")

	// The real run moves the same five, and nothing else.
	done, err := run(t, e, "clean", "--module", "uninstall", "--rule", editorRule, "--yes")
	require.NoError(t, err)

	moved := lines(done, "trashed")
	require.Len(t, moved, len(want))

	for i, line := range want {
		assert.Equal(t, strings.Replace(line, "would trash", "trashed", 1), moved[i])
	}

	for _, gone := range []string{
		e.SysPath("Applications", "Editor.app"),
		e.HomePath("Library", "Caches", "com.example.editor"),
		e.HomePath("Library", "Group Containers", "TEAM123456.editor"),
	} {
		assert.False(t, envtest.Exists(t, gone), gone)
	}

	assert.True(t, envtest.Exists(t, e.HomePath(".Trash", "Editor.app")))

	for _, stays := range []string{
		e.SysPath("Applications", "Browser.app"),
		e.HomePath("Library", "Caches", "com.web.browser"),
		e.HomePath("Library", "Caches", "com.gone.painter"),
		e.SysPath("Library", "Application Support", "com.example.editor", "license"),
		e.HomePath("Documents", "thesis.docx"),
	} {
		assert.True(t, envtest.Exists(t, stays), stays)
	}
}

func TestCommandLineRefusals(t *testing.T) {
	e := machine(t)

	// A running application: not without the flag, and not with it.
	out, err := run(t, e, "clean", "--module", "uninstall", "--rule", "uninstall-com-web-browser", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing to clean.")

	out, err = run(t, e, "clean", "--module", "uninstall", "--rule", "uninstall-com-web-browser",
		"--include-running", "--yes")
	require.NoError(t, err)
	assert.Len(t, lines(out, "leave alone"), 2,
		"the engine refuses what the rule of a running application does not declare")
	assert.Contains(t, out, "Nothing to clean.")
	assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Browser.app")))
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.web.browser")))

	// What needs administrator rights, and the orphans: listed, left alone.
	out, err = run(t, e, "clean", "--module", "uninstall", "--rule", "uninstall-needs-admin",
		"--rule", "uninstall-orphans", "--yes")
	require.NoError(t, err)

	left := lines(out, "leave alone")
	require.Len(t, left, 1, "the orphans are not even candidates: naming their rule takes nothing")
	assert.Contains(t, left[0], "[rule requires administrator rights, which broom does not use]")
	assert.NotContains(t, out, "com.gone.painter")
	assert.Contains(t, out, "Nothing to clean.")
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.gone.painter")))

	_, err = run(t, e, "clean", "--module", "uninstall", "--rule", "uninstall-com-nobody-nothing", "--dry-run")
	require.ErrorIs(t, err, cli.ErrUnknownRule)
}

func TestConfigurationMayNameTheRuleOfAnApplication(t *testing.T) {
	e := machine(t)

	envtest.Mkdir(t, e.ConfigDir)
	require.NoError(t, os.WriteFile(e.ConfigPath(), []byte(`{"rules": {"`+editorRule+`": false}}`), 0o644))

	out, err := run(t, e, "clean", "--module", "uninstall", "--rule", editorRule, "--yes")
	require.NoError(t, err)

	assert.Contains(t, out, "Nothing to clean.")
	assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Editor.app")), "a rule switched off keeps its application")

	// The junk module still starts: the rule is known to the configuration.
	_, err = run(t, e, "scan")
	require.NoError(t, err)
}

// TestSwitchForAnApplicationThatIsGoneIsAWarning: applications come
// and go, and the configuration must not stop broom because one went.
// A rule that never comes and goes is still a mistake when unknown.
func TestSwitchForAnApplicationThatIsGoneIsAWarning(t *testing.T) {
	e := machine(t)

	envtest.Mkdir(t, e.ConfigDir)
	require.NoError(t, os.WriteFile(e.ConfigPath(),
		[]byte(`{"rules": {"uninstall-com-gone-app": false, "`+editorRule+`": false}}`), 0o644))

	const warning = "Warning: the rule uninstall-com-gone-app in the configuration names nothing that is here now; " +
		"it has no effect."

	for _, args := range [][]string{
		{"scan"},
		{"scan", "--module", "uninstall"},
		{"clean", "--module", "uninstall", "--rule", editorRule, "--dry-run"},
	} {
		out, err := run(t, e, args...)
		require.NoError(t, err, args)
		assert.Contains(t, out, warning, args)
		assert.NotContains(t, out, "the rule "+editorRule+" in the configuration", "an installed application is known")
	}

	raw, err := run(t, e, "scan", "--module", "uninstall", "--json")
	require.NoError(t, err)

	var parsed struct {
		AbsentRules []string `json:"absent_rules"`
	}

	require.NoError(t, json.Unmarshal([]byte(raw), &parsed))
	assert.Equal(t, []string{"uninstall-com-gone-app"}, parsed.AbsentRules)

	// A misspelled rule of the junk module stops cleaning, as before.
	require.NoError(t, os.WriteFile(e.ConfigPath(),
		[]byte(`{"rules": {"uninstall-com-gone-app": false, "user-cachez": false}}`), 0o644))

	_, err = run(t, e, "clean", "--yes")
	require.ErrorIs(t, err, config.ErrUnknownRule)
	assert.Contains(t, err.Error(), "user-cachez")
	assert.NotContains(t, err.Error(), "uninstall-com-gone-app")
}

// TestOrphansAreNotTakenByRule: an orphan is a judgment about one
// entry. Naming their rule takes none of them, whatever else is said.
func TestOrphansAreNotTakenByRule(t *testing.T) {
	e := machine(t)

	orphans := []string{
		e.HomePath("Library", "Caches", "com.gone.painter"),
		e.HomePath("Library", "Application Support", "com.gone.painter"),
	}

	for _, args := range [][]string{
		{"--rule", "uninstall-orphans", "--yes"},
		{"--rule", "uninstall-orphans", "--yes", "--include-running"},
		{"--rule", "uninstall-orphans", "--dry-run"},
		{"--yes"},
	} {
		out, err := run(t, e, append([]string{"clean", "--module", "uninstall"}, args...)...)
		require.NoError(t, err, args)

		assert.Empty(t, lines(out, "would trash"), args)
		assert.Empty(t, lines(out, "trashed"), args)
		assert.Contains(t, out, "Nothing to clean.", args)

		for _, path := range orphans {
			assert.True(t, envtest.Exists(t, path), "%v: %s stays", args, path)
		}
	}

	assert.False(t, envtest.Exists(t, e.HomePath(".Trash", "com.gone.painter")))
}

// TestOrphansAreTakenByNamedPath: an orphan goes when its path is
// named, like the findings of a module that never chooses for the
// user: exactly the named entries, all of them or none.
func TestOrphansAreTakenByNamedPath(t *testing.T) {
	e := machine(t)

	cache := e.HomePath("Library", "Caches", "com.gone.painter")
	support := e.HomePath("Library", "Application Support", "com.gone.painter")

	clean := func(args ...string) (string, error) {
		return run(t, e, append([]string{"clean", "--module", "uninstall"}, args...)...)
	}

	t.Run("a dry run lists the named orphan and changes nothing", func(t *testing.T) {
		out, err := clean("--path", cache, "--dry-run")
		require.NoError(t, err)

		assert.Equal(t, []string{"would trash uninstall-orphans ~/Library/Caches/com.gone.painter"},
			lines(out, "would trash"))
		assert.Contains(t, out, "Dry run: 1 item")
		assert.True(t, envtest.Exists(t, cache))
	})

	t.Run("what is not an orphan of this scan is refused, and then nothing goes", func(t *testing.T) {
		const byRule = "taken by its rule, not by path: --rule "

		for path, reason := range map[string]string{
			e.HomePath("Library", "Caches", "com.web.browser"):              byRule + "uninstall-com-web-browser",
			e.SysPath("Applications", "Editor.app"):                         byRule + editorRule,
			e.HomePath("Documents", "thesis.docx"):                          "not something this scan found",
			e.HomePath("Library", "Caches"):                                 "not something this scan found",
			e.HomePath("Library", "Caches", "com.gone.painter", "data"):     "not something this scan found",
			"Library/Caches/com.gone.painter":                               "not an absolute path",
			e.HomePath("Library", "Caches") + "/../Caches/com.gone.painter": "not a clean path",
		} {
			out, err := clean("--path", cache, "--path", path, "--yes")
			require.ErrorIs(t, err, cli.ErrPathsRefused, path)

			assert.Contains(t, out, reason, path)
			assert.Empty(t, lines(out, "trashed"), path)
			assert.True(t, envtest.Exists(t, cache), "%s: all or none", path)
		}

		assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Editor.app")))
	})

	t.Run("what needs administrator rights is not sent to a rule that takes nothing", func(t *testing.T) {
		system := e.SysPath("Library", "Application Support", "com.example.editor")

		for _, mode := range []string{"--dry-run", "--yes"} {
			out, err := clean("--path", system, mode)
			require.ErrorIs(t, err, cli.ErrPathsRefused, mode)

			refused := lines(out, "refused")
			require.Len(t, refused, 1, out)
			assert.Contains(t, refused[0], "[needs administrator rights, which broom does not use: "+
				"it is listed, not removed, by path or by rule]")
			assert.NotContains(t, out, "--rule", "naming that rule takes nothing either")
			assert.NotContains(t, out, "uninstall-needs-admin")
		}

		assert.True(t, envtest.Exists(t, filepath.Join(system, "license")))
	})

	t.Run("a rule named along must be the orphans'", func(t *testing.T) {
		_, err := clean("--rule", editorRule, "--path", cache, "--yes")
		require.ErrorIs(t, err, cli.ErrPathsRefused)
		assert.True(t, envtest.Exists(t, cache))
		assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Editor.app")),
			"and naming a path never takes an application along")
	})

	t.Run("the named orphans go, and only they", func(t *testing.T) {
		out, err := clean("--path", cache, "--path", support+"/", "--rule", "uninstall-orphans", "--yes")
		require.NoError(t, err)

		assert.Len(t, lines(out, "trashed"), 2)
		assert.False(t, envtest.Exists(t, cache))
		assert.False(t, envtest.Exists(t, support))
		assert.True(t, envtest.Exists(t, e.HomePath(".Trash", "com.gone.painter")))

		for _, stays := range []string{
			e.SysPath("Applications", "Editor.app"), e.HomePath("Library", "Caches", "com.example.editor"),
			e.HomePath("Library", "Caches", "com.web.browser"), e.HomePath("Documents", "thesis.docx"),
		} {
			assert.True(t, envtest.Exists(t, stays), stays)
		}
	})

	t.Run("a cache of the junk cleanup is not taken by --path", func(t *testing.T) {
		envtest.Write(t, filepath.Join(cache, "blob"), 4096)

		out, err := run(t, e, "clean", "--path", cache, "--yes")
		require.ErrorIs(t, err, cli.ErrPathsRefused)
		assert.Contains(t, out, "user-caches")
		assert.True(t, envtest.Exists(t, cache))
	})
}

// TestScanSaysWhatStays: what is listed with an application and will
// not go (a group another application shares) is marked in the line,
// as an entry in use is, and does not count into what the rule takes.
func TestScanSaysWhatStays(t *testing.T) {
	e := machine(t)

	// A second application whose signature names the same group.
	bundle(t, e, "Applications/Viewer.app", "org.viewers.viewer")
	require.NoError(t, os.WriteFile(e.SysPath(uninstall.FactsFile), []byte(`{"signatures": {
		"Applications/Editor.app": {"team": "TEAM123456", "groups": ["TEAM123456.editor"]},
		"Applications/Viewer.app": {"team": "TEAM123456", "groups": ["TEAM123456.editor"]}}}`), 0o644))

	out, err := run(t, e, "scan", "--module", "uninstall")
	require.NoError(t, err)

	assert.Contains(t, out, "~/Library/Group Containers/TEAM123456.editor  [stays: shared]")
	assert.Contains(t, out, "Editor ("+editorRule+") · caution · 4 items",
		"the bundle and three leftovers are the rule's; the shared group is listed and not counted")

	raw, err := run(t, e, "scan", "--module", "uninstall", "--json")
	require.NoError(t, err)

	var parsed struct {
		Findings []struct {
			Path  string `json:"path"`
			Stays string `json:"stays"`
		} `json:"findings"`
	}

	require.NoError(t, json.Unmarshal([]byte(raw), &parsed))

	stays := make(map[string]string)

	for _, f := range parsed.Findings {
		if f.Stays != "" {
			stays[filepath.Base(f.Path)] = f.Stays
		}
	}

	assert.Equal(t, map[string]string{"TEAM123456.editor": "shared"}, stays)

	dry, err := run(t, e, "clean", "--module", "uninstall", "--rule", editorRule, "--dry-run")
	require.NoError(t, err)
	assert.Len(t, lines(dry, "leave alone"), 1, "the dry run says the same")
	assert.Len(t, lines(dry, "would trash"), 4)
}

// later is a process list in which an application starts after it was
// read a number of times: between the scan and the move.
type later struct {
	after int
	proc  env.Proc
	reads int
}

func (l *later) Processes(context.Context) ([]env.Proc, error) {
	l.reads++
	if l.reads > l.after {
		return []env.Proc{l.proc}, nil
	}

	return nil, nil
}

// TestCleanLooksAgainRightBeforeTheMove: the dry run and the question
// are answered from the scan. Before anything moves, the module looks
// again: an application that started meanwhile stays, with everything
// it keeps, and the run says so.
func TestCleanLooksAgainRightBeforeTheMove(t *testing.T) {
	e := machine(t)
	e.Procs = &later{after: 1, proc: env.Proc{
		PID: 9, Path: "/Applications/Editor.app/Contents/MacOS/main", Name: "Editor", BundleID: "com.example.editor",
	}}

	out, err := run(t, e, "clean", "--module", "uninstall", "--rule", editorRule, "--yes")
	require.ErrorIs(t, err, cli.ErrSomeFailed)

	assert.Len(t, lines(out, "would trash"), 5, "at the scan nothing was running")
	assert.Empty(t, lines(out, "trashed"))

	refused := lines(out, "refused")
	require.Len(t, refused, 5)
	assert.Contains(t, refused[0], "[Editor was started: quit it first]")

	assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Editor.app")))
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.example.editor")))
}

// TestCleanLeavesTheListOfALoadedAgent: launchd is asked when the
// listing is made, so the dry run names the agent's list among what
// is left alone, and the real run leaves it.
func TestCleanLeavesTheListOfALoadedAgent(t *testing.T) {
	const agent = "Library/LaunchAgents/com.example.editor.updater.plist"

	e := machine(t)
	envtest.Write(t, e.HomePath(filepath.FromSlash(agent)), 300)

	// Not loaded: the list goes with the application.
	dry, err := run(t, e, "clean", "--module", "uninstall", "--rule", editorRule, "--dry-run")
	require.NoError(t, err)
	assert.Len(t, lines(dry, "would trash"), 6)

	// Loaded since: the scan marks it, and clean does not take it.
	require.NoError(t, os.WriteFile(e.SysPath(launchd.SimFile), []byte(
		`{"gui": {"com.example.editor.updater": {}}}`), 0o644))

	out, err := run(t, e, "scan", "--module", "uninstall")
	require.NoError(t, err)
	assert.Contains(t, out, "com.example.editor.updater.plist  [in use by the launch agent com.example.editor.updater]")

	// Not even when entries in use are asked for: the rule does not
	// declare the list of a loaded agent.
	out, err = run(t, e, "clean", "--module", "uninstall", "--rule", editorRule, "--yes", "--include-running")
	require.NoError(t, err)

	left := lines(out, "leave alone")
	require.Len(t, left, 1)
	assert.Contains(t, left[0], "com.example.editor.updater.plist")
	assert.True(t, envtest.Exists(t, e.HomePath(filepath.FromSlash(agent))), "the list of a loaded agent stays")
	assert.False(t, envtest.Exists(t, e.SysPath("Applications", "Editor.app")), "the application itself went")
}
