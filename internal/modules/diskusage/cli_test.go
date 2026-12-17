package diskusage_test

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
	"github.com/adzpm/broom/internal/modules/diskusage"
	"github.com/adzpm/broom/internal/modules/junk"
)

func run(t *testing.T, e env.Env, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	root := cli.New(cli.WithEnv(e), cli.WithOutput(&out), cli.WithInput(strings.NewReader(""), false),
		cli.WithModules(junk.New(), diskusage.New())).Root()
	root.ErrWriter = &out

	err := root.Run(context.Background(), append([]string{"broom"}, args...))

	return out.String(), err
}

func fixture(t *testing.T) env.Env {
	t.Helper()

	e := envtest.New(t)

	for rel, size := range map[string]int{
		"Library/Caches/com.example/blob": 64 * 1024,
		"Documents/thesis.docx":           32 * 1024,
		"Movies/film.mov":                 256 * 1024,
		"Projects/app/build.bin":          128 * 1024,
		"Projects/tmp/blob":               64 * 1024,
		".docker/config.json":             100,
	} {
		envtest.Write(t, e.HomePath(filepath.FromSlash(rel)), size)
	}

	return e
}

func TestScanPrintsTheTreeAsJSON(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "scan", "--module", "diskusage", "--json", "--depth", "2")
	require.NoError(t, err)

	var report struct {
		Root string `json:"root"`
		Tree struct {
			Children []struct {
				Name     string            `json:"name"`
				Children []json.RawMessage `json:"children"`
			} `json:"children"`
		} `json:"tree"`
	}

	require.NoError(t, json.Unmarshal([]byte(out), &report), out)
	assert.Equal(t, e.Home, report.Root)
	require.NotEmpty(t, report.Tree.Children)
	assert.Equal(t, "Movies", report.Tree.Children[0].Name)
	assert.Len(t, report.Tree.Children[0].Children, 1, "two levels")
}

func TestScanOfAChosenFolder(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "scan", "--module", "diskusage", "--path", e.HomePath("Library"), "--depth", "3")
	require.NoError(t, err)
	assert.Contains(t, out, "~/Library  ·  ")
	assert.Regexp(t, `\n {5}\S+ kB +\d+\.\d%  Caches/\n {9}\S+ kB +\d+\.\d%  com\.example/\n {13}\S+ kB +\d+\.\d%  blob\n`,
		out, "each level is indented below the one above")
}

func TestCleanWithoutPathsTakesNothing(t *testing.T) {
	e := fixture(t)

	for _, args := range [][]string{
		{"clean", "--module", "diskusage", "--yes"},
		{"clean", "--module", "diskusage", "--dry-run"},
		{"clean", "--module", "diskusage", "--yes", "--rule", diskusage.RuleTrash},
		{"clean", "--module", "diskusage", "--yes", "--include-running"},
	} {
		out, err := run(t, e, args...)
		require.ErrorIs(t, err, cli.ErrNeedPaths, args)
		assert.Contains(t, out, "Name each entry with --path <absolute path>", args)
	}

	assertUntouched(t, e)
}

func assertUntouched(t *testing.T, e env.Env) {
	t.Helper()

	for _, rel := range []string{
		"Library/Caches/com.example/blob", "Documents/thesis.docx", "Movies/film.mov", "Projects/app/build.bin",
		"Projects/tmp/blob", ".docker/config.json",
	} {
		assert.True(t, envtest.Exists(t, e.HomePath(filepath.FromSlash(rel))), rel)
	}

	entries, _ := os.ReadDir(e.TrashDir())
	assert.Empty(t, entries, "nothing went to the Trash")
}

func TestCleanTakesExactlyTheNamedPaths(t *testing.T) {
	e := fixture(t)
	envtest.Mkdir(t, e.TrashDir())

	projects, caches := e.HomePath("Projects", "app"), e.HomePath("Projects", "tmp")

	out, err := run(t, e, "clean", "--module", "diskusage", "--dry-run", "--path", projects, "--path", caches)
	require.NoError(t, err, out)
	assert.Contains(t, out, "would trash")
	assert.Contains(t, out, "~/Projects/app")
	assert.Contains(t, out, "~/Projects/tmp")
	assert.Contains(t, out, "Dry run: 2 items, ≈ ")
	assertUntouched(t, e)

	out, err = run(t, e, "clean", "--module", "diskusage", "--yes", "--path", projects, "--path", projects+"/")
	require.NoError(t, err, out)
	assert.Contains(t, out, "Cleaned 1 item", "a path named twice goes once")
	assert.False(t, envtest.Exists(t, projects))
	assert.True(t, envtest.Exists(t, filepath.Join(e.TrashDir(), "app", "build.bin")))
	assert.True(t, envtest.Exists(t, caches), "only what was named")
}

func TestCleanRefusesEveryPathWhenOneIsRefused(t *testing.T) {
	e := fixture(t)
	envtest.Mkdir(t, e.TrashDir())
	envtest.Write(t, e.HomePath(".ssh", "id_ed25519"), 100)
	envtest.Write(t, e.SysPath("opt", "tool", "bin"), 100)

	good := e.HomePath("Movies", "film.mov")

	for bad, reason := range map[string]string{
		e.HomePath(".ssh"):                             "hidden entries at the top of your home folder",
		e.HomePath(".docker", "config.json"):           "protected: holds keys or credentials",
		e.HomePath("Library", "Caches", "com.example"): "what is in ~/Library",
		e.HomePath("Documents"):                        "protected: holds the user's own files",
		e.SysPath("opt", "tool"):                       "outside your home folder and other volumes broom only measures",
		e.HomePath("missing"):                          "it does not exist",
		"Movies/film.mov":                              "not an absolute path",
		e.TrashDir():                                   "hidden entries at the top of your home folder",
		e.HomePath("Library"):                          "what is in ~/Library",
	} {
		for _, mode := range []string{"--dry-run", "--yes"} {
			out, err := run(t, e, "clean", "--module", "diskusage", mode, "--path", good, "--path", bad)
			require.ErrorIs(t, err, cli.ErrPathsRefused, "%s %s", bad, mode)
			assert.Contains(t, out, reason, bad)
			assert.Regexp(t, `(refused|leave alone)`, out, bad)
		}
	}

	assertUntouched(t, e)
}

func TestCleanHonorsTheConfiguration(t *testing.T) {
	e := fixture(t)
	envtest.Write(t, filepath.Join(e.ConfigDir, "config.json"), 0)
	require.NoError(t, os.WriteFile(filepath.Join(e.ConfigDir, "config.json"),
		[]byte(`{"exclude": ["~/Movies"], "rules": {"`+diskusage.RuleTrash+`": true}}`), 0o600))

	out, err := run(t, e, "clean", "--module", "diskusage", "--yes", "--path", e.HomePath("Movies", "film.mov"))
	require.ErrorIs(t, err, cli.ErrPathsRefused)
	assert.Contains(t, out, "excluded in the broom configuration")

	require.NoError(t, os.WriteFile(filepath.Join(e.ConfigDir, "config.json"),
		[]byte(`{"rules": {"`+diskusage.RuleTrash+`": false}}`), 0o600))

	out, err = run(t, e, "clean", "--module", "diskusage", "--yes", "--path", e.HomePath("Movies", "film.mov"))
	require.ErrorIs(t, err, cli.ErrPathsRefused)
	assert.Contains(t, out, "switched off in the configuration")

	assertUntouched(t, e)
}

func TestDepthAndPathAreForTheAnalyzerOnly(t *testing.T) {
	e := fixture(t)

	_, err := run(t, e, "scan", "--module", "junk", "--depth", "2")
	require.ErrorIs(t, err, cli.ErrNotAReport)

	_, err = run(t, e, "scan", "--module", "junk", "--path", e.Home)
	require.ErrorIs(t, err, cli.ErrNotAReport)

	// Junk chooses by rule, and takes by path only the entries it never
	// chooses for the user: a folder of the user is none.
	_, err = run(t, e, "clean", "--module", "junk", "--dry-run", "--path", e.HomePath("Movies"))
	require.ErrorIs(t, err, cli.ErrPathsRefused, "junk chooses by rule")
}

func TestRulesListsTheTrashRule(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "rules", "--module", "diskusage")
	require.NoError(t, err)
	assert.Contains(t, out, diskusage.RuleTrash)
	assert.Contains(t, out, "trash")
	assert.Contains(t, out, "caution")
}

func TestCleanResolvesLinksAboveTheEntryOnly(t *testing.T) {
	e := fixture(t)
	envtest.Mkdir(t, e.TrashDir())
	envtest.Symlink(t, e.HomePath("Projects"), e.HomePath("shortcut"))

	out, err := run(t, e, "clean", "--module", "diskusage", "--dry-run", "--path", e.HomePath("shortcut", "app"))
	require.NoError(t, err, out)
	assert.Contains(t, out, "~/Projects/app", "the real path is listed")

	out, err = run(t, e, "clean", "--module", "diskusage", "--yes", "--path", e.HomePath("shortcut"))
	require.NoError(t, err, out)
	assert.True(t, envtest.Exists(t, e.HomePath("Projects", "app", "build.bin")), "the link went, not its target")
	assert.False(t, envtest.Exists(t, e.HomePath("shortcut")))
}

// From the independent review: two named paths, one inside the other,
// are refused together, in the dry run as in the real run.
func TestNamedPathsOneInsideAnotherAreRefused(t *testing.T) {
	e := fixture(t)
	envtest.Mkdir(t, e.TrashDir())

	inner, outer := e.HomePath("Projects", "app"), e.HomePath("Projects")

	for _, mode := range []string{"--dry-run", "--yes"} {
		out, err := run(t, e, "clean", "--module", "diskusage", mode, "--path", inner, "--path", outer)
		require.ErrorIs(t, err, cli.ErrPathsRefused, mode)
		assert.Contains(t, out, "[inside ~/Projects, also named]")
	}

	assertUntouched(t, e)
}

// The same name written two ways: "é" as one character and as "e"
// with a combining accent. A volume that takes the two for one name
// (APFS, HFS+) finds the folder under either, so a folder named one
// way and an entry inside it named the other way are still one inside
// the other. They are refused together, and each is listed the way
// the disk spells it.
func TestNamedPathsOneInsideAnotherInAnotherSpellingAreRefused(t *testing.T) {
	const (
		composed   = "Caf\u00e9"  // é
		decomposed = "Cafe\u0301" // e, then the accent
	)

	for name, onDisk := range map[string]string{"composed on disk": composed, "decomposed on disk": decomposed} {
		typed := composed
		if onDisk == composed {
			typed = decomposed
		}

		t.Run(name, func(t *testing.T) {
			e := fixture(t)
			envtest.Mkdir(t, e.TrashDir())
			envtest.Write(t, e.HomePath("Projects", onDisk, "notes.txt"), 100)

			if !envtest.Exists(t, e.HomePath("Projects", typed, "notes.txt")) {
				t.Skip("this volume takes the two spellings for two names")
			}

			// The folder as the disk has it and the file through the other
			// spelling, and the other way round.
			for _, named := range [][2]string{
				{e.HomePath("Projects", onDisk), e.HomePath("Projects", typed, "notes.txt")},
				{e.HomePath("Projects", typed), e.HomePath("Projects", onDisk, "notes.txt")},
			} {
				for _, mode := range []string{"--dry-run", "--yes"} {
					out, err := run(t, e, "clean", "--module", "diskusage", mode, "--path", named[1], "--path", named[0])
					require.ErrorIs(t, err, cli.ErrPathsRefused, "%s %q", mode, named)
					assert.Contains(t, out, "[inside ~/Projects/"+onDisk+", also named]", "the folder as the disk spells it")
					assert.NotContains(t, out, "would trash")
				}
			}

			assert.True(t, envtest.Exists(t, e.HomePath("Projects", onDisk, "notes.txt")), "nothing moved")

			// One of them alone goes, under the name the disk has for it.
			out, err := run(t, e, "clean", "--module", "diskusage", "--yes", "--path", e.HomePath("Projects", typed))
			require.NoError(t, err, out)
			assert.Contains(t, out, "~/Projects/"+onDisk)
			assert.False(t, envtest.Exists(t, e.HomePath("Projects", onDisk)))
		})
	}
}

// From the independent review: '..' after a link is not rewritten
// into another entry; a path that is not clean is refused as written.
func TestAPathIsNeverRewritten(t *testing.T) {
	e := fixture(t)
	envtest.Mkdir(t, e.TrashDir())
	envtest.Symlink(t, e.HomePath("Projects", "app"), e.HomePath("shortcut"))
	envtest.Write(t, e.HomePath("Projects", "notes.txt"), 100)
	envtest.Write(t, e.HomePath("notes.txt"), 100)

	for _, named := range []string{
		e.Home + "/shortcut/../notes.txt",
		e.Home + "/./notes.txt",
		e.Home + "//notes.txt",
	} {
		out, err := run(t, e, "clean", "--module", "diskusage", "--yes", "--path", named)
		require.ErrorIs(t, err, cli.ErrPathsRefused, named)
		assert.Contains(t, out, "not a clean path", named)
	}

	assert.True(t, envtest.Exists(t, e.HomePath("notes.txt")))
	assert.True(t, envtest.Exists(t, e.HomePath("Projects", "notes.txt")))

	// A trailing slash, as completion leaves it, is not a rewrite.
	out, err := run(t, e, "clean", "--module", "diskusage", "--dry-run", "--path", e.HomePath("Projects")+"/")
	require.NoError(t, err, out)
}

// From the independent review: what is in the Trash already is refused
// by the dry run as well as by the real run, at any depth.
func TestEntriesInTheTrashAreRefusedUpFront(t *testing.T) {
	e := fixture(t)
	envtest.Write(t, filepath.Join(e.TrashDir(), "old", "inner.bin"), 100)

	for _, path := range []string{filepath.Join(e.TrashDir(), "old"), filepath.Join(e.TrashDir(), "old", "inner.bin")} {
		for _, mode := range []string{"--dry-run", "--yes"} {
			out, err := run(t, e, "clean", "--module", "diskusage", mode, "--path", path)
			require.ErrorIs(t, err, cli.ErrPathsRefused, "%s %s", mode, path)
			assert.Contains(t, out, "already in the Trash")
		}
	}

	entries, _ := os.ReadDir(e.TrashDir())
	assert.Len(t, entries, 1, "nothing was pulled out of a trashed folder")
	assert.True(t, envtest.Exists(t, filepath.Join(e.TrashDir(), "old", "inner.bin")))
}

// From the independent review: a path with a comma is one path.
func TestAPathWithACommaIsOnePath(t *testing.T) {
	e := fixture(t)
	envtest.Mkdir(t, e.TrashDir())
	envtest.Write(t, e.HomePath("Documents", "Taxes", "2023.pdf"), 100)
	envtest.Write(t, e.HomePath("Documents", "Taxes, old.pdf"), 100)

	out, err := run(t, e, "clean", "--module", "diskusage", "--yes", "--path", e.HomePath("Documents", "Taxes, old.pdf"))
	require.NoError(t, err, out)
	assert.Contains(t, out, "~/Documents/Taxes, old.pdf")
	assert.False(t, envtest.Exists(t, e.HomePath("Documents", "Taxes, old.pdf")))
	assert.True(t, envtest.Exists(t, e.HomePath("Documents", "Taxes", "2023.pdf")), "not the folder named like its start")
}

// A folder holding a library package stays, with the reason.
func TestCleanRefusesAFolderHoldingALibraryPackage(t *testing.T) {
	e := fixture(t)
	envtest.Mkdir(t, e.TrashDir())
	envtest.Write(t, e.HomePath("Pictures", "2020", "Family.photoslibrary", "database", "Photos.sqlite"), 100)

	out, err := run(t, e, "clean", "--module", "diskusage", "--dry-run", "--path", e.HomePath("Pictures", "2020"))
	require.ErrorIs(t, err, cli.ErrPathsRefused)
	assert.Contains(t, out, "it holds 2020/Family.photoslibrary")
	assert.True(t, envtest.Exists(t, e.HomePath("Pictures", "2020", "Family.photoslibrary")))
}

// ignoresCase skips a test on a volume that tells letter case apart.
func ignoresCase(t *testing.T, path, other string) {
	t.Helper()

	a, errA := os.Stat(path)
	b, errB := os.Stat(other)

	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Skip("this volume tells letter case apart")
	}
}

// From the second round of the review: a path in another letter case is
// the same entry on a volume that ignores case, and is judged as one.
func TestLibraryIsRefusedInAnyLetterCase(t *testing.T) {
	e := fixture(t)
	envtest.Mkdir(t, e.TrashDir())

	proper := e.HomePath("Library", "Caches", "com.example")
	ignoresCase(t, proper, e.HomePath("library", "Caches", "com.example"))

	for _, named := range []string{
		proper, e.HomePath("library", "Caches", "com.example"), e.HomePath("LIBRARY", "caches", "COM.EXAMPLE"),
	} {
		out, err := run(t, e, "clean", "--module", "diskusage", "--dry-run", "--path", named)
		require.ErrorIs(t, err, cli.ErrPathsRefused, named)
		assert.Contains(t, out, "does not move what is in ~/Library", named)
	}
}

func TestNestedPathsAreRefusedInAnyLetterCase(t *testing.T) {
	e := fixture(t)
	envtest.Mkdir(t, e.TrashDir())

	inner := e.HomePath("projects", "APP")
	ignoresCase(t, e.HomePath("Projects", "app"), inner)

	for _, mode := range []string{"--dry-run", "--yes"} {
		out, err := run(t, e, "clean", "--module", "diskusage", mode, "--path", inner, "--path", e.HomePath("Projects"))
		require.ErrorIs(t, err, cli.ErrPathsRefused, mode)
		assert.Contains(t, out, "~/Projects/app", "listed with its real spelling")
	}

	assertUntouched(t, e)

	// The same entry in two spellings is one entry.
	out, err := run(t, e, "clean", "--module", "diskusage", "--dry-run",
		"--path", inner, "--path", e.HomePath("Projects", "app"))
	require.NoError(t, err, out)
	assert.Contains(t, out, "Dry run: 1 item")
}

func TestTheTrashIsRecognizedInAnyLetterCase(t *testing.T) {
	e := fixture(t)
	envtest.Write(t, filepath.Join(e.TrashDir(), "old", "inner.bin"), 100)

	lower := e.HomePath(".trash", "old", "inner.bin")
	ignoresCase(t, filepath.Join(e.TrashDir(), "old", "inner.bin"), lower)

	for _, mode := range []string{"--dry-run", "--yes"} {
		_, err := run(t, e, "clean", "--module", "diskusage", mode, "--path", lower)
		require.ErrorIs(t, err, cli.ErrPathsRefused, mode)
	}

	entries, _ := os.ReadDir(e.TrashDir())
	assert.Len(t, entries, 1, "nothing was pulled out of a trashed folder")
}
