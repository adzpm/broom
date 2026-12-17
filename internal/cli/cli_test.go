package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/history/historytest"
	"github.com/adzpm/broom/internal/safedelete"
)

// fixture is a home with a bit of everything: safe junk, caution
// junk, junk of a running application, and data nothing may touch.
// chrome is the process that runs in the fixture.
var chrome = env.Proc{
	PID: 1, Path: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	Name: "Google Chrome", BundleID: "com.google.Chrome",
}

func fixture(t *testing.T) env.Env {
	t.Helper()

	e := envtest.New(t, chrome)

	for rel, size := range map[string]int{
		"Library/Caches/com.example.app/blob":             64 * 1024,
		"Library/Caches/pip/http/blob":                    32 * 1024,
		"Library/Caches/Google/Chrome/Default/Cache/data": 16 * 1024,
		"Library/Logs/Example/app.log":                    8 * 1024,
		".Trash/old.dmg":                                  128 * 1024,
		"Documents/thesis.docx":                           4096,
		".ssh/id_ed25519":                                 100,
	} {
		envtest.Write(t, e.HomePath(filepath.FromSlash(rel)), size)
	}

	return e
}

// run executes the command line against an environment and returns
// what it printed.
func run(t *testing.T, e env.Env, stdin string, interactive bool, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	root := New(WithEnv(e), WithOutput(&out), WithInput(strings.NewReader(stdin), interactive)).Root()
	root.ErrWriter = &out
	root.Version = "v0.0.0-test"

	err := root.Run(context.Background(), append([]string{"broom"}, args...))

	return out.String(), err
}

// actions extracts "verb path" pairs from the lines of clean output
// that start with the given prefix followed by one of the verbs.
func actions(output, prefix, verbs string) []string {
	line := regexp.MustCompile(`(?m)^` + prefix + `(` + verbs + `)\s+\S+ \S+\s+\S+\s+(\S.*?)(\s+\[.*\])?$`)

	matches := line.FindAllStringSubmatch(output, -1)
	out := make([]string, 0, len(matches))

	for _, m := range matches {
		out = append(out, m[1]+" "+m[2])
	}

	return out
}

func exists(t *testing.T, e env.Env, rel string) bool {
	t.Helper()

	return envtest.Exists(t, e.HomePath(filepath.FromSlash(rel)))
}

func TestScanText(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "", false, "scan")
	require.NoError(t, err)

	assert.Contains(t, out, "System junk")
	assert.Contains(t, out, "Application caches (user-caches) · safe · 1 item")
	assert.Contains(t, out, "~/Library/Caches/com.example.app")
	assert.Contains(t, out, "~/Library/Caches/Google/Chrome/Default  [in use by Google Chrome]")
	assert.Contains(t, out, "Trash (trash) · caution")
	assert.Contains(t, out, "Found 5 items")
	assert.Contains(t, out, "'broom clean' would take 3 items")
	assert.NotContains(t, out, "thesis")
	assert.NotContains(t, out, e.Home, "paths are shown with ~")

	assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"), "scan changes nothing")
	assert.False(t, envtest.Exists(t, e.LogDir()), "scan writes no log")
}

func TestScanJSON(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "", false, "scan", "--json")
	require.NoError(t, err)

	var got scanJSON

	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.Len(t, got.Findings, 5)

	byPath := make(map[string]findingJSON)
	for _, f := range got.Findings {
		byPath[f.Path] = f
	}

	app := byPath[e.HomePath("Library", "Caches", "com.example.app")]
	assert.Equal(t, "junk", app.Module)
	assert.Equal(t, "user-caches", app.Rule)
	assert.Equal(t, "System junk", app.Category)
	assert.Equal(t, "safe", app.Risk)
	assert.Equal(t, "permanent", app.Disposal)
	assert.Equal(t, "full", app.Access)
	assert.GreaterOrEqual(t, app.Size, int64(64*1024))
	assert.True(t, app.Selected)

	chrome := byPath[e.HomePath("Library", "Caches", "Google", "Chrome", "Default")]
	assert.Equal(t, "Google Chrome", chrome.RunningApp)
	assert.False(t, chrome.Selected)

	trash := byPath[e.HomePath(".Trash", "old.dmg")]
	assert.Equal(t, "caution", trash.Risk)
	assert.False(t, trash.Selected)

	assert.Equal(t, 3, got.SelectedCount)
	assert.Greater(t, got.TotalSize, got.SelectedSize)
	assert.NotEmpty(t, got.SizeNote)
}

func TestScanOfAnEmptyHome(t *testing.T) {
	out, err := run(t, envtest.New(t), "", false, "scan")

	require.NoError(t, err)
	assert.Equal(t, "Configuration: none (~/Library/Application Support/broom/config.json does not exist)\n\n"+
		"Nothing to clean.\n", out)
}

func TestRules(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "", false, "rules")
	require.NoError(t, err)
	assert.Contains(t, out, "user-caches")
	assert.Contains(t, out, "caution")
	assert.Contains(t, out, "Items in the Trash can no longer be put back")

	out, err = run(t, e, "", false, "rules", "--json")
	require.NoError(t, err)

	var rules []ruleJSON

	require.NoError(t, json.Unmarshal([]byte(out), &rules))
	require.NotEmpty(t, rules)

	for _, r := range rules {
		assert.NotEmpty(t, r.ID)

		// Ollama's folder is listed only: its rule declares nothing. A
		// rule says where its entries are, or that another program
		// removes them, by its own command.
		if r.ID != "ollama-models" && r.Disposal != string(core.DisposalCommand) &&
			r.Disposal != string(core.DisposalNone) {
			assert.NotEmpty(t, r.Roots, r.ID)
		}

		assert.True(t, r.Enabled)
		assert.False(t, r.RequiresAdmin)
	}
}

func TestRulesShowWhatTheConfigSwitchedOff(t *testing.T) {
	e := fixture(t)

	require.NoError(t, os.MkdirAll(e.ConfigDir, 0o755))
	require.NoError(t, os.WriteFile(e.ConfigPath(), []byte(`{"rules": {"trash": false}}`), 0o600))

	out, err := run(t, e, "", false, "rules")
	require.NoError(t, err)
	assert.Regexp(t, `trash\s+caution\s+permanent\s+Trash\s+\[off in config\]`, out)

	out, err = run(t, e, "", false, "scan")
	require.NoError(t, err)
	assert.NotContains(t, out, "old.dmg")
}

func TestDryRunListsExactlyWhatARealRunRemoves(t *testing.T) {
	e := fixture(t)

	dry, err := run(t, e, "", false, "clean", "--dry-run")
	require.NoError(t, err)

	assert.Contains(t, dry, "Dry run: 3 items")
	assert.Contains(t, dry, "Nothing was changed.")
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"), "a dry run removes nothing")
	assert.False(t, envtest.Exists(t, e.LogDir()), "a dry run writes no log")

	planned := actions(dry, "would ", "remove|trash")
	require.Len(t, planned, 3)

	wet, err := run(t, e, "", false, "clean", "--yes")
	require.NoError(t, err)

	// The real run prints the same plan first, then what it did.
	assert.Equal(t, planned, actions(wet, "would ", "remove|trash"))

	acted := actions(wet, "", "removed|trashed|failed|refused|skipped|canceled")
	done := make([]string, 0, len(acted))

	for _, a := range acted {
		done = append(done, strings.Replace(a, "removed ", "remove ", 1))
	}

	assert.Equal(t, planned, done, "the real run acted on exactly the dry-run list")
	assert.Contains(t, wet, "Cleaned 3 items")

	for _, rel := range []string{"Library/Caches/com.example.app", "Library/Caches/pip/http", "Library/Logs/Example"} {
		assert.False(t, exists(t, e, rel), rel)
	}

	for _, rel := range []string{
		"Library/Caches/Google/Chrome/Default/Cache/data", ".Trash/old.dmg",
		"Documents/thesis.docx", ".ssh/id_ed25519",
	} {
		assert.True(t, exists(t, e, rel), rel)
	}

	data, err := os.ReadFile(safedelete.LogPath(e))
	require.NoError(t, err)
	assert.Equal(t, 3, strings.Count(string(data), `"event":"start"`), "a line before each removal")
	assert.Equal(t, 3, strings.Count(string(data), `"result":"removed"`), "and a line with its outcome")
}

func TestCleanDeletesNothingWithoutYesOrATerminal(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "", false, "clean")

	require.ErrorIs(t, err, ErrNeedYes)
	assert.Contains(t, out, "would remove", "the plan is still shown")
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"))
	assert.False(t, envtest.Exists(t, e.LogDir()))
}

func TestCleanAsksInATerminal(t *testing.T) {
	t.Run("no", func(t *testing.T) {
		e := fixture(t)

		for _, answer := range []string{"n\n", "\n", "", "maybe\n"} {
			out, err := run(t, e, answer, true, "clean")

			require.ErrorIs(t, err, ErrDeclined, "answer %q", answer)
			assert.Contains(t, out, "[y/N]")
			assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"))
		}
	})

	t.Run("yes", func(t *testing.T) {
		e := fixture(t)

		out, err := run(t, e, "y\n", true, "clean")

		require.NoError(t, err)
		assert.Contains(t, out, "Clean 3 items")
		assert.False(t, exists(t, e, "Library/Caches/com.example.app"))
	})
}

func TestCleanByRule(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "", false, "clean", "--yes", "--rule", "trash", "--rule", "pip-cache")
	require.NoError(t, err)

	assert.Contains(t, out, "Cleaned 2 items")
	assert.False(t, exists(t, e, ".Trash/old.dmg"), "a caution rule named explicitly is cleaned")
	assert.False(t, exists(t, e, "Library/Caches/pip/http"))
	assert.True(t, exists(t, e, ".Trash"), "the Trash itself stays")
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"), "rules not named are left alone")
}

func TestCleanLeavesRunningApplicationsAloneUnlessAsked(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "", false, "clean", "--yes", "--rule", "chrome-cache")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing to clean.")
	assert.True(t, exists(t, e, "Library/Caches/Google/Chrome/Default/Cache/data"))

	out, err = run(t, e, "", false, "clean", "--yes", "--rule", "chrome-cache", "--include-running")
	require.NoError(t, err)
	assert.Contains(t, out, "Cleaned 1 item")
	assert.False(t, exists(t, e, "Library/Caches/Google/Chrome/Default"))
}

func TestCleanReportsWhatFailed(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	e := fixture(t)
	locked := e.HomePath("Library", "Caches", "com.example.app", "locked")

	envtest.Write(t, filepath.Join(locked, "x"), 10)
	require.NoError(t, os.Chmod(locked, 0))

	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	// An entry that cannot go whole is taken only when its rule is
	// named (see TestCachesThatCannotBeReadInFull).
	out, err := run(t, e, "", false, "clean", "--yes", "--rule", "user-caches", "--rule", "pip-cache")

	require.ErrorIs(t, err, ErrSomeFailed)
	assert.Regexp(t, `failed\s+.*com\.example\.app\s+\[partly readable\]`, out)
	assert.Contains(t, out, "Cleaned 1 item")
}

func TestExclusionsFromTheConfigAreHonored(t *testing.T) {
	e := fixture(t)

	require.NoError(t, os.MkdirAll(e.ConfigDir, 0o755))
	require.NoError(t, os.WriteFile(e.ConfigPath(),
		[]byte(`{"exclude": ["~/Library/Caches/com.example.app"]}`), 0o600))

	out, err := run(t, e, "", false, "clean", "--yes")
	require.NoError(t, err)

	assert.Contains(t, out, "Cleaned 2 items")
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"))
}

func TestBadInput(t *testing.T) {
	e := fixture(t)

	_, err := run(t, e, "", false, "clean", "--yes", "--rule", "no-such-rule")
	require.ErrorIs(t, err, ErrUnknownRule)

	_, err = run(t, e, "", false, "scan", "--module", "nope")
	require.ErrorIs(t, err, ErrUnknownModule)

	_, err = run(t, e, "", false)
	require.ErrorIs(t, err, ErrNotATerminal)

	_, err = run(t, e, "", true, "sweep")
	require.ErrorContains(t, err, `unknown command "sweep"`)

	require.NoError(t, os.MkdirAll(e.ConfigDir, 0o755))
	require.NoError(t, os.WriteFile(e.ConfigPath(), []byte(`{"exclude": [`), 0o600))

	_, err = run(t, e, "", false, "clean", "--yes")
	require.Error(t, err, "a broken config stops a clean instead of dropping the exclusions")
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"))
}

func TestHelpAndVersion(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "", false, "--help")
	require.NoError(t, err)

	for _, want := range []string{"scan", "clean", "rules", "--version"} {
		assert.Contains(t, out, want)
	}

	out, err = run(t, e, "", false, "--version")
	require.NoError(t, err)
	assert.Contains(t, out, "v0.0.0-test")

	out, err = run(t, e, "", false, "clean", "--help")
	require.NoError(t, err)

	for _, want := range []string{"--dry-run", "--yes", "--rule", "--include-running"} {
		assert.Contains(t, out, want)
	}
}

// From the integration review of main: Ctrl-C at the question of
// 'broom clean' did not end the command; a "y" typed afterwards was
// taken as the answer. An interruption is a no, at once.
func TestAnInterruptionAtTheQuestionEndsTheCommand(t *testing.T) {
	e := fixture(t)

	for _, args := range [][]string{{"clean"}, {"undo", "--last"}} {
		// Something for undo to offer.
		if args[0] == "undo" {
			historytest.Trash(t, e, safedelete.New(e), e.HomePath("Documents", "thesis.docx"))
		}

		// A terminal nobody types in, and a run that is interrupted while
		// the question stands.
		nobody, typing := io.Pipe()

		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(100*time.Millisecond, cancel)

		var out bytes.Buffer

		root := New(WithEnv(e), WithOutput(&out), WithInput(nobody, true)).Root()
		root.ErrWriter = &out

		done := make(chan error, 1)

		go func() { done <- root.Run(ctx, append([]string{"broom"}, args...)) }()

		select {
		case err := <-done:
			require.Error(t, err, args)
			assert.Contains(t, err.Error(), "interrupted", args)
			assert.Contains(t, out.String(), "[y/N]", "%v: the question was asked", args)
		case <-time.After(20 * time.Second):
			t.Fatalf("%v: still waiting for an answer after the run was interrupted", args)
		}

		_ = typing.Close()
	}

	assert.True(t, exists(t, e, "Library/Caches/com.example.app"), "nothing was removed")
	assert.False(t, exists(t, e, "Documents/thesis.docx"), "and nothing was restored")
}
