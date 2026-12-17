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
	"github.com/adzpm/broom/internal/safedelete"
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
	assert.Contains(t, out, "Nothing is chosen for you: clean an entry by naming it")
	assert.Contains(t, out, "'broom clean --module dupes --path <path>'")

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

// The command line never chooses which copies go. Without --path a
// clean takes nothing, however it is asked.
func TestCommandLineCleanTakesNothingWithoutPaths(t *testing.T) {
	e, paths := home(t)

	for _, args := range [][]string{
		{"clean", "--module", "dupes"},
		{"clean", "--module", "dupes", "--dry-run"},
		{"clean", "--module", "dupes", "--yes"},
		{"clean", "--module", "dupes", "--rule", "dupes-files", "--dry-run"},
		{"clean", "--module", "dupes", "--rule", "dupes-files", "--yes"},
		{"clean", "--module", "dupes", "--rule", "dupes-files", "--include-running", "--yes"},
	} {
		out, err := run(t, e, args...)
		require.ErrorIs(t, err, cli.ErrNeedPaths, "%v", args)
		assert.Contains(t, out, "This module never chooses for you. Name each entry with --path")
		assert.NotContains(t, out, "trashed")

		untouched(t, e, paths)
	}

	// Answering yes in a terminal is no different: nothing is asked.
	var asked bytes.Buffer

	app := cli.New(cli.WithEnv(e), cli.WithOutput(&asked), cli.WithInput(strings.NewReader("y\n"), true),
		cli.WithModules(dupes.New()))

	err := app.Root().Run(context.Background(), []string{"broom", "clean", "--module", "dupes", "--rule", "dupes-files"})
	require.ErrorIs(t, err, cli.ErrNeedPaths)

	untouched(t, e, paths)
}

// A copy named with --path goes, when it is an extra copy this scan
// found: exactly that one.
func TestCommandLineCleanTakesTheNamedExtraCopies(t *testing.T) {
	e, paths := home(t)

	// A dry run names it and changes nothing.
	out, err := run(t, e, "clean", "--module", "dupes", "--path", paths[2], "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, out, "would trash")
	assert.Contains(t, out, "~/Downloads/trip (1).mov")
	assert.NotContains(t, out, "trip copy.mov")
	assert.NotContains(t, out, "would remove", "duplicates only ever go to the Trash")
	assert.Contains(t, out, "Dry run: 1 item")

	untouched(t, e, paths)

	// Without --yes and without a terminal, nothing goes either.
	_, err = run(t, e, "clean", "--module", "dupes", "--path", paths[2])
	require.ErrorIs(t, err, cli.ErrNeedYes)

	untouched(t, e, paths)

	out, err = run(t, e, "clean", "--module", "dupes", "--path", paths[2], "--yes")
	require.NoError(t, err)

	assert.Equal(t, 1, strings.Count(out, "\ntrashed "))
	assert.NoFileExists(t, paths[2])
	assert.FileExists(t, paths[0], "the copy that stays")
	assert.FileExists(t, paths[1], "the extra copy that was not named")

	trashed, err := os.ReadDir(e.TrashDir())
	require.NoError(t, err)
	assert.Len(t, trashed, 1)

	// The other one, in a second run: the oldest copy still stays.
	out, err = run(t, e, "clean", "--module", "dupes", "--path", paths[1], "--yes")
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(out, "\ntrashed "))
	assert.NoFileExists(t, paths[1])
	assert.FileExists(t, paths[0])

	log, err := os.ReadFile(safedelete.LogPath(e))
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(string(log), `"result":"trashed"`))
	assert.NotContains(t, string(log), `"path":"`+paths[0]+`"`)

	// With one copy left there is nothing to name.
	_, err = run(t, e, "clean", "--module", "dupes", "--path", paths[0], "--yes")
	require.ErrorIs(t, err, cli.ErrPathsRefused)
	assert.FileExists(t, paths[0])
}

func TestCommandLineCleanTakesSeveralNamedCopiesAtOnce(t *testing.T) {
	e, paths := home(t)

	out, err := run(t, e, "clean", "--module", "dupes", "--path", paths[1], "--path", paths[2], "--yes")
	require.NoError(t, err)

	assert.Equal(t, 2, strings.Count(out, "\ntrashed "))
	assert.NoFileExists(t, paths[1])
	assert.NoFileExists(t, paths[2])
	assert.FileExists(t, paths[0], "every extra copy was named, and the copy that stays stayed")
}

// What may be named is an extra copy of this scan. The copy that
// stays is not one, so it cannot go, and so no naming of paths takes
// every copy of a set. One path refused, and nothing goes at all.
func TestCommandLineCleanRefusesWhatIsNotAnExtraCopy(t *testing.T) {
	e, paths := home(t)

	single := e.HomePath("Documents", "thesis.docx")

	cases := map[string][]string{
		"the copy that stays":                      {paths[0]},
		"the copy that stays, with an extra copy":  {paths[0], paths[1]},
		"an extra copy, then the copy that stays":  {paths[2], paths[0]},
		"every copy of the set":                    {paths[0], paths[1], paths[2]},
		"a file that has no duplicate":             {single},
		"a file that has none, with an extra copy": {paths[1], single},
		"a path that does not exist":               {e.HomePath("Movies", "nope.mov"), paths[1]},
		"a folder":                                 {e.HomePath("Downloads"), paths[2]},
		"a relative path":                          {"Downloads/trip (1).mov", paths[1]},
	}

	for name, named := range cases {
		for _, mode := range [][]string{{"--yes"}, {"--dry-run"}, {"--rule", "dupes-files", "--yes"}} {
			args := make([]string, 0, 3+2*len(named)+len(mode))
			args = append(args, "clean", "--module", "dupes")

			for _, p := range named {
				args = append(args, "--path", p)
			}

			out, err := run(t, e, append(args, mode...)...)
			require.ErrorIs(t, err, cli.ErrPathsRefused, "%s %v", name, mode)

			assert.Contains(t, out, "refused", name)
			assert.NotContains(t, out, "\ntrashed ", name)
			assert.NotContains(t, out, "would trash", name)

			untouched(t, e, paths)
			assert.FileExists(t, single)
		}
	}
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
