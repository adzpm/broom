package large_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/cli"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/modules/large"
)

func write(t *testing.T, e env.Env, rel string, size int, used time.Time) string {
	t.Helper()

	path := e.HomePath(filepath.FromSlash(rel))
	envtest.Write(t, path, size)
	require.NoError(t, os.Chtimes(path, used, used))

	return path
}

func broom(t *testing.T, e env.Env, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	root := cli.New(cli.WithEnv(e), cli.WithOutput(&out), cli.WithInput(strings.NewReader(""), false),
		cli.WithModules(large.NewForTest())).Root()
	root.ErrWriter = &out

	err := root.Run(context.Background(), append([]string{"broom"}, args...))

	return out.String(), err
}

func TestCommandLine(t *testing.T) {
	e := envtest.New(t)
	recent := envtest.Epoch.Add(-time.Hour)
	longAgo := envtest.Epoch.AddDate(-3, 0, 0)

	movie := write(t, e, "Movies/trip.mov", 128_000, recent)
	report := write(t, e, "Documents/report.pdf", 32_000, longAgo)
	cache := write(t, e, "Library/Caches/blob.bin", 128_000, longAgo)

	limits := []string{"--module", "large", "--min-size", "64kB", "--old-min-size", "16kB"}
	clean := func(args ...string) (string, error) {
		return broom(t, e, append(append([]string{"clean"}, limits...), args...)...)
	}

	// Nothing is ever taken implicitly: not without a rule, not with
	// one, not with --yes.
	for _, args := range [][]string{
		{"--dry-run"},
		{"--yes"},
		{"--rule", "large-files", "--yes"},
		{"--rule", "large-files", "--rule", "large-old", "--dry-run"},
		{"--include-running", "--yes"},
	} {
		out, err := clean(args...)
		require.ErrorIs(t, err, cli.ErrNeedPaths, args)
		assert.Contains(t, out, "Name each entry with --path <absolute path>", args)
		assert.NotContains(t, out, "would trash", args)
		assert.FileExists(t, movie)
		assert.FileExists(t, report)
	}

	// The scan lists both, selects neither and says how to clean.
	out, err := broom(t, e, append([]string{"scan"}, limits...)...)
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing is chosen for you")
	assert.Contains(t, out, "--path <path>")

	out, err = broom(t, e, append([]string{"scan", "--json"}, limits...)...)
	require.NoError(t, err)

	var scan struct {
		Findings []struct {
			Rule     string `json:"rule"`
			Path     string `json:"path"`
			Disposal string `json:"disposal"`
			Selected bool   `json:"selected"`
		} `json:"findings"`
	}

	require.NoError(t, json.Unmarshal([]byte(out), &scan))
	require.Len(t, scan.Findings, 2)
	assert.Equal(t, movie, scan.Findings[0].Path)
	assert.Equal(t, "large-files", scan.Findings[0].Rule)
	assert.Equal(t, report, scan.Findings[1].Path)
	assert.Equal(t, "large-old", scan.Findings[1].Rule)

	for _, f := range scan.Findings {
		assert.Equal(t, "trash", f.Disposal)
		assert.False(t, f.Selected)
	}

	// A path that is not a finding is refused with the reason, and then
	// nothing is taken, the dry run included.
	for path, reason := range map[string]string{
		cache:                       "not something this scan found",
		e.HomePath("Movies"):        "not something this scan found",
		"Movies/trip.mov":           "not an absolute path",
		e.HomePath("Movies", "new"): "not something this scan found",
	} {
		for _, mode := range []string{"--dry-run", "--yes"} {
			out, err := clean("--path", movie, "--path", path, mode)
			require.ErrorIs(t, err, cli.ErrPathsRefused, path)
			assert.Regexp(t, `refused\s+`+regexp.QuoteMeta(path)+`  \[`+reason+`\]`, out)
			assert.NotContains(t, out, "would trash")
			assert.FileExists(t, movie)
			assert.FileExists(t, cache)
		}
	}

	// --rule narrows what may be named.
	out, err = clean("--path", report, "--rule", "large-files", "--dry-run")
	require.ErrorIs(t, err, cli.ErrPathsRefused)
	assert.Contains(t, out, "not in the rules named with --rule")

	// A dry run lists exactly the named files.
	out, err = clean("--path", movie, "--path", report, "--path", movie+"/", "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, out, "would trash")
	assert.Contains(t, out, "~/Movies/trip.mov")
	assert.Contains(t, out, "~/Documents/report.pdf")
	assert.Contains(t, out, "Dry run: 2 items", "a path named twice counts once")
	assert.FileExists(t, movie)

	// The real run: those files, to the Trash, nothing else.
	out, err = clean("--path", report, "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Cleaned 1 item")
	assert.NoFileExists(t, report)
	assert.FileExists(t, e.HomePath(".Trash", "report.pdf"))
	assert.FileExists(t, movie)
	assert.FileExists(t, cache)

	// Settings still apply to the scan the paths are checked against.
	_, err = clean("--path", movie, "--older-than", "2y", "--yes")
	require.NoError(t, err)
	assert.NoFileExists(t, movie)
}

func TestCommandLineSettingsAreChecked(t *testing.T) {
	e := envtest.New(t)

	_, err := broom(t, e, "scan", "--module", "large", "--min-size", "huge")
	require.ErrorIs(t, err, large.ErrBadSetting)

	out, err := broom(t, e, "scan", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "--min-size")
	assert.Contains(t, out, "(default: 100 MB)")
	assert.Contains(t, out, "--older-than")
}
