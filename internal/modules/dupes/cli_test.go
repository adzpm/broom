package dupes_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/cli"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/modules/dupes"
)

// home is a home directory with a movie in three places and a file
// that has no twin. The configuration lets files of any size count.
func home(t *testing.T) (env.Env, [3]string) {
	t.Helper()

	e := envtest.New(t)

	content := bytes.Repeat([]byte("broom sweeps. "), 20_000)

	paths := [3]string{
		e.HomePath("Movies", "trip.mov"),
		e.HomePath("Desktop", "trip copy.mov"),
		e.HomePath("Downloads", "trip (1).mov"),
	}

	for _, path := range paths {
		envtest.Mkdir(t, filepath.Dir(path))
		require.NoError(t, os.WriteFile(path, content, 0o644))
	}

	// The oldest copy is the one that stays.
	old := envtest.Epoch.AddDate(-1, 0, 0)
	require.NoError(t, os.Chtimes(paths[0], old, old))

	envtest.Write(t, e.HomePath("Documents", "thesis.docx"), 4096)

	envtest.Mkdir(t, e.ConfigDir)
	require.NoError(t, os.WriteFile(e.ConfigPath(), []byte(`{"duplicates": {"min_size": 1}}`), 0o600))

	return e, paths
}

// run executes the command line against an environment and returns
// what it printed.
func run(t *testing.T, e env.Env, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	app := cli.New(cli.WithEnv(e), cli.WithOutput(&out), cli.WithInput(strings.NewReader(""), false),
		cli.WithModules(dupes.New()))

	root := app.Root()
	root.ErrWriter = &out

	err := root.Run(context.Background(), append([]string{"broom"}, args...))

	return out.String(), err
}

func untouched(t *testing.T, e env.Env, paths [3]string) {
	t.Helper()

	for _, path := range paths {
		assert.FileExists(t, path)
	}

	assert.False(t, envtest.Exists(t, e.TrashDir()), "nothing was moved to the Trash")
	assert.False(t, envtest.Exists(t, e.LogDir()), "nothing was logged")
}

func TestCommandLineScanListsTheExtraCopies(t *testing.T) {
	e, paths := home(t)

	out, err := run(t, e, "scan", "--module", "dupes")
	require.NoError(t, err)

	assert.Contains(t, out, "Duplicates")
	assert.Contains(t, out, "Duplicate files (dupes-files) · caution · 2 items")
	assert.Contains(t, out, "~/Desktop/trip copy.mov")
	assert.Contains(t, out, "~/Downloads/trip (1).mov")
	assert.NotContains(t, out, "~/Movies/trip.mov", "the copy that stays is not a finding")
	assert.NotContains(t, out, "thesis")
	assert.Contains(t, out, "'broom clean' would take 0 items", "nothing goes without --rule")

	untouched(t, e, paths)

	// The JSON form says which copy stays.
	out, err = run(t, e, "scan", "--module", "dupes", "--json")
	require.NoError(t, err)

	var got struct {
		Findings []struct {
			Rule     string `json:"rule"`
			Path     string `json:"path"`
			Disposal string `json:"disposal"`
			Risk     string `json:"risk"`
			Note     string `json:"note"`
			Selected bool   `json:"selected"`
		} `json:"findings"`
	}

	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.Len(t, got.Findings, 2)

	for _, f := range got.Findings {
		assert.Equal(t, "dupes-files", f.Rule)
		assert.Equal(t, "trash", f.Disposal)
		assert.Equal(t, "caution", f.Risk)
		assert.False(t, f.Selected)
		assert.Contains(t, f.Note, "Identical to ~/Movies/trip.mov, which stays.")
		assert.NotEqual(t, paths[0], f.Path)
	}
}

// The command line never chooses which copy of a set stays, so it
// moves nothing, however it is asked; and a dry run says the same as
// a real run.
func TestCommandLineCleanMovesNothing(t *testing.T) {
	e, paths := home(t)

	for _, args := range [][]string{
		{"clean", "--module", "dupes", "--dry-run"},
		{"clean", "--module", "dupes", "--yes"},
	} {
		out, err := run(t, e, args...)
		require.NoError(t, err)
		assert.Contains(t, out, "Nothing to clean.")
		assert.NotContains(t, out, "trip")

		untouched(t, e, paths)
	}

	// With the rule named, every copy is listed as left alone.
	for _, args := range [][]string{
		{"clean", "--module", "dupes", "--rule", "dupes-files", "--dry-run"},
		{"clean", "--module", "dupes", "--rule", "dupes-files", "--yes"},
		{"clean", "--module", "dupes", "--rule", "dupes-files"},
	} {
		out, err := run(t, e, args...)
		require.NoError(t, err)

		assert.Equal(t, 2, strings.Count(out, "leave alone "), "%v", args)
		assert.Contains(t, out, "~/Desktop/trip copy.mov")
		assert.Contains(t, out, "~/Downloads/trip (1).mov")
		assert.NotContains(t, out, "would trash")
		assert.NotContains(t, out, "would remove")
		assert.NotContains(t, out, "\ntrashed ")
		assert.NotContains(t, out, "~/Movies/trip.mov")
		assert.Contains(t, out, "Nothing to clean.")

		untouched(t, e, paths)
	}

	// Answering yes in a terminal is no different: there is nothing
	// to say yes to.
	var asked bytes.Buffer

	app := cli.New(cli.WithEnv(e), cli.WithOutput(&asked), cli.WithInput(strings.NewReader("y\n"), true),
		cli.WithModules(dupes.New()))

	err := app.Root().Run(context.Background(), []string{"broom", "clean", "--module", "dupes", "--rule", "dupes-files"})
	require.NoError(t, err)
	assert.Contains(t, asked.String(), "Nothing to clean.")

	untouched(t, e, paths)
}

func TestRulesCommandListsTheRule(t *testing.T) {
	e, _ := home(t)

	out, err := run(t, e, "rules", "--module", "dupes")
	require.NoError(t, err)

	assert.Contains(t, out, "dupes-files")
	assert.Contains(t, out, "caution")
	assert.Contains(t, out, "trash")
	assert.Contains(t, out, "One copy of each stays where it is")
}
