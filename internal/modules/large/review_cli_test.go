package large_test

// Probes of the independent review of pull request #2 through the
// command line, kept as tests.

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/cli"
	"github.com/adzpm/broom/internal/env/envtest"
)

var reviewLimits = []string{"--module", "large", "--min-size", "64kB", "--old-min-size", "16kB"}

// --path is not split at commas: a file with a comma in its name can
// be named. --rule still takes "a,b".
func TestPathWithACommaCanBeNamed(t *testing.T) {
	e := envtest.New(t)
	movie := write(t, e, "Movies/Trip, 2019.mov", 128_000, envtest.Epoch.Add(-time.Hour))

	out, err := broom(t, e, append(append([]string{"clean"}, reviewLimits...), "--path", movie, "--dry-run")...)
	t.Log(out)

	require.FileExists(t, movie)
	require.NoError(t, err)
	assert.Contains(t, out, "would trash")
	assert.Contains(t, out, "~/Movies/Trip, 2019.mov")

	out, err = broom(t, e, append(append([]string{"clean"}, reviewLimits...), "--path", movie,
		"--rule", "large-old,large-files", "--dry-run")...)
	require.NoError(t, err, out)
	assert.Contains(t, out, "would trash")

	_, err = broom(t, e, append(append([]string{"clean"}, reviewLimits...), "--path", movie,
		"--rule", "large-files,nope", "--dry-run")...)
	require.ErrorIs(t, err, cli.ErrUnknownRule)
}

// Nothing is taken without --path; one refused path
// stops the whole list; a dry run and a real run name the same files;
// a path in another spelling is refused; only the named files move.
func TestExplicitCommandLine(t *testing.T) {
	e := envtest.New(t)
	recent := envtest.Epoch.Add(-time.Hour)

	a := write(t, e, "Movies/a.mov", 128_000, recent)
	b := write(t, e, "Movies/b.mov", 128_000, recent)
	c := write(t, e, "Downloads/c.iso", 128_000, recent)
	lib := write(t, e, "Library/Caches/big.bin", 128_000, recent)
	hidden := write(t, e, "Movies/.hidden.mov", 128_000, recent)

	clean := func(args ...string) (string, error) {
		return broom(t, e, append(append([]string{"clean"}, reviewLimits...), args...)...)
	}

	// Nothing implicit.
	for _, args := range [][]string{{"--yes"}, {"--rule", "large-files", "--yes"}, {"--include-running", "--yes"}} {
		_, err := clean(args...)
		require.ErrorIs(t, err, cli.ErrNeedPaths, args)
	}

	// One bad path in a list: nothing goes, with --yes too.
	for _, bad := range []string{
		lib, hidden, e.HomePath("Movies"), strings.ToUpper(a), "Movies/a.mov", a + ".missing",
		e.HomePath("Movies", "..", "Library", "Caches", "big.bin"),
	} {
		out, err := clean("--path", a, "--path", bad, "--path", c, "--yes")
		require.ErrorIs(t, err, cli.ErrPathsRefused, bad)
		assert.NotContains(t, out, "trashed", bad)
	}

	for _, p := range []string{a, b, c, lib, hidden} {
		require.FileExists(t, p)
	}

	// --path is refused for a module that chooses by rule (the default one).
	_, err := broom(t, e, "clean", "--path", a, "--yes")
	require.Error(t, err)
	require.FileExists(t, a)

	// Dry run, then the real run: the same two files, and only they move.
	dry, err := clean("--path", a, "-p", c, "--dry-run")
	require.NoError(t, err)

	wet, err := clean("--path", a, "-p", c, "--yes")
	require.NoError(t, err)

	for _, name := range []string{"~/Movies/a.mov", "~/Downloads/c.iso"} {
		assert.Contains(t, dry, "would trash", name)
		assert.Contains(t, dry, name)
		assert.Contains(t, wet, name)
	}

	assert.NotContains(t, dry, "b.mov")
	assert.NotContains(t, wet, "b.mov")
	assert.Contains(t, dry, "Dry run: 2 items")
	assert.Contains(t, wet, "Cleaned 2 items")

	assert.NoFileExists(t, a)
	assert.NoFileExists(t, c)
	assert.FileExists(t, e.HomePath(".Trash", "a.mov"))
	assert.FileExists(t, e.HomePath(".Trash", "c.iso"))

	for _, p := range []string{b, lib, hidden} {
		assert.FileExists(t, p)
	}

	// The log has what an undo needs for both.
	log, err := os.ReadFile(e.HomePath("Library", "Logs", "broom", "removals.jsonl"))
	require.NoError(t, err)
	assert.Contains(t, string(log), `"path":"`+a+`"`)
	assert.Contains(t, string(log), `"trash_path":"`+e.HomePath(".Trash", "a.mov")+`"`)
}
