package artifacts_test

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
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/modules/artifacts"
)

func put(t *testing.T, e env.Env, rels ...string) {
	t.Helper()

	for _, rel := range rels {
		envtest.Write(t, e.HomePath(filepath.FromSlash(rel)), 4096)
	}
}

func broom(t *testing.T, e env.Env, open artifacts.OpenFiles, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	root := cli.New(cli.WithEnv(e), cli.WithOutput(&out), cli.WithInput(strings.NewReader(""), false),
		cli.WithModules(artifacts.NewForTest(&artifacts.FakeGit{}, open))).Root()
	root.ErrWriter = &out

	err := root.Run(context.Background(), append([]string{"broom"}, args...))

	return out.String(), err
}

func TestCommandLine(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	put(t, e,
		"code/web/package.json", "code/web/src/index.js", "code/web/node_modules/lib/index.js",
		"code/crate/Cargo.toml", "code/crate/src/main.rs", "code/crate/target/debug/crate",
		"Library/Caches/thing/package.json", "Library/Caches/thing/node_modules/x/index.js",
	)

	modules := e.HomePath("code", "web", "node_modules")
	target := e.HomePath("code", "crate", "target")
	none := artifacts.Opened()

	// Nothing is ever taken implicitly: not without a path, not with a
	// rule, not with --yes.
	for _, args := range [][]string{
		{"--dry-run"},
		{"--yes"},
		{"--rule", "artifacts-dependencies", "--yes"},
		{"--rule", "artifacts-build", "--rule", "artifacts-dependencies", "--dry-run"},
		{"--include-running", "--yes"},
	} {
		out, err := broom(t, e, none, append([]string{"clean", "--module", "artifacts"}, args...)...)
		require.ErrorIs(t, err, cli.ErrNeedPaths, args)
		assert.NotContains(t, out, "would trash", args)
		assert.DirExists(t, modules)
		assert.DirExists(t, target)
	}

	// The scan lists both, selects neither, and says how to clean.
	out, err := broom(t, e, none, "scan", "--module", "artifacts")
	require.NoError(t, err)
	assert.Contains(t, out, "~/code/web/node_modules")
	assert.Contains(t, out, "~/code/crate/target")
	assert.NotContains(t, out, "Caches/thing")
	assert.Contains(t, out, "--path <path>")

	out, err = broom(t, e, none, "scan", "--module", "artifacts", "--json")
	require.NoError(t, err)

	var scan struct {
		Findings []struct {
			Rule     string `json:"rule"`
			Path     string `json:"path"`
			Disposal string `json:"disposal"`
			Selected bool   `json:"selected"`
			Note     string `json:"note"`
		} `json:"findings"`
	}

	require.NoError(t, json.Unmarshal([]byte(out), &scan))
	require.Len(t, scan.Findings, 2)

	for _, f := range scan.Findings {
		assert.Equal(t, "trash", f.Disposal)
		assert.False(t, f.Selected)
		assert.Contains(t, f.Note, "of the project ~/code/")
	}

	// A path that is not a finding is refused with the reason, and then
	// nothing is taken, the dry run included.
	for path, reason := range map[string]string{
		e.HomePath("Library", "Caches", "thing", "node_modules"): "not something this scan found",
		e.HomePath("code", "web", "src"):                         "not something this scan found",
		"code/crate/target":                                      "not an absolute path",
	} {
		for _, mode := range []string{"--dry-run", "--yes"} {
			out, err := broom(t, e, none, "clean", "--module", "artifacts", "--path", modules, "--path", path, mode)
			require.ErrorIs(t, err, cli.ErrPathsRefused, path)
			assert.Regexp(t, `refused\s+`+regexp.QuoteMeta(path)+`  \[`+reason+`\]`, out)
			assert.NotContains(t, out, "would trash")
			assert.DirExists(t, modules)
		}
	}

	// A dry run lists exactly what a run takes.
	out, err = broom(t, e, none, "clean", "--module", "artifacts", "--path", modules, "--path", target, "--dry-run")
	require.NoError(t, err)
	assert.Regexp(t, `would trash .*~/code/web/node_modules`, out)
	assert.Regexp(t, `would trash .*~/code/crate/target`, out)
	assert.DirExists(t, modules)

	// The run takes the named folders to the Trash, and nothing else.
	out, err = broom(t, e, none, "clean", "--module", "artifacts", "--path", modules, "--yes")
	require.NoError(t, err, out)
	assert.NoDirExists(t, modules)
	assert.DirExists(t, target)
	assert.FileExists(t, e.HomePath("code", "web", "package.json"))
	assert.FileExists(t, e.HomePath("code", "web", "src", "index.js"))

	// And undo puts it back.
	out, err = broom(t, e, none, "undo", "--last", "--yes")
	require.NoError(t, err, out)
	assert.FileExists(t, filepath.Join(modules, "lib", "index.js"))
}

// A folder in use is listed as such and taken only when the user
// insists.
func TestCommandLineInUse(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	put(t, e, "code/web/package.json", "code/web/node_modules/lib/index.js")

	modules := e.HomePath("code", "web", "node_modules")
	shell := artifacts.Opened(artifacts.Open{Path: e.HomePath("code", "web"), Command: "zsh", Cwd: true})

	out, err := broom(t, e, shell, "scan", "--module", "artifacts")
	require.NoError(t, err)
	assert.Contains(t, out, "[in use by zsh]")

	out, err = broom(t, e, shell, "clean", "--module", "artifacts", "--path", modules, "--yes")
	require.ErrorIs(t, err, cli.ErrPathsRefused)
	assert.Contains(t, out, "--include-running")
	assert.DirExists(t, modules)

	out, err = broom(t, e, shell, "clean", "--module", "artifacts", "--path", modules, "--yes", "--include-running")
	require.NoError(t, err, out)
	assert.NoDirExists(t, modules)
}

// What the command line prints of a name from the disk never moves the
// cursor.
func TestCommandLineEscapesNames(t *testing.T) {
	e := envtest.New(t)

	hostile := "code/a\x1b[2J\nb"
	put(t, e, hostile+"/package.json", hostile+"/node_modules/lib/index.js")

	out, err := broom(t, e, artifacts.Opened(), "scan", "--module", "artifacts")
	require.NoError(t, err)
	assert.NotContains(t, out, "\x1b")
	assert.Contains(t, out, `a\x1b[2J\nb`)

	out, err = broom(t, e, artifacts.Opened(), "clean", "--module", "artifacts", "--dry-run",
		"--path", e.HomePath(filepath.FromSlash(hostile), "node_modules"))
	require.NoError(t, err)
	assert.NotContains(t, out, "\x1b")
	assert.Contains(t, out, "would trash")

	_, err = os.Stat(e.HomePath(filepath.FromSlash(hostile), "node_modules"))
	require.NoError(t, err)
}
