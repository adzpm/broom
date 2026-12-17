package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
)

// From the integration review of main. Two modules offer single files
// of the user for the Trash, and they used to disagree about what is
// not the user's: the large-files module stayed out of program code,
// environments, what applications keep in ~/Documents and sync folders
// wherever they are, and the duplicate finder offered exactly such
// files; the duplicate finder left repositories out whole, and the
// large-files module listed what is in them. Both ask one package now
// (internal/userfiles): what one leaves out, the other does not offer.

// ownedHome is a home with a pair of identical files of two megabytes
// in every kind of place that is not the user's to sort out, and two
// pairs in plain folders. It returns the paths of the first kind and
// of the second, below the home directory.
func ownedHome(t *testing.T) (env.Env, []string, []string) {
	t.Helper()

	e := envtest.New(t)
	seed := byte(0)

	// pair writes the same content to two paths; every pair has its own.
	pair := func(a, b string) {
		seed++

		content := bytes.Repeat([]byte{seed, 'b', 'r', 'o', 'o', 'm', seed ^ 0x5a}, 300_000)

		for _, rel := range []string{a, b} {
			path := e.HomePath(filepath.FromSlash(rel))
			envtest.Mkdir(t, filepath.Dir(path))
			require.NoError(t, os.WriteFile(path, content, 0o644))
		}
	}

	mark := func(rel string) {
		path := e.HomePath(filepath.FromSlash(rel))
		envtest.Mkdir(t, filepath.Dir(path))
		require.NoError(t, os.WriteFile(path, nil, 0o644))
	}

	owned := []string{
		// A library two conda environments each need.
		"miniconda3/envs/a/lib/libblas.bin", "miniconda3/envs/b/lib/libblas.bin",
		// A Python environment, by its mark.
		"Code/tool/.venv-like/lib/data.bin", "Code/tool/env/lib/data.bin",
		// Dependencies of a project.
		"Code/web/node_modules/pkg/blob.bin", "Code/api/vendor/pkg/blob.bin",
		// A Dropbox folder that was moved into Documents, and one per account.
		"Documents/Dropbox/holiday.mov", "Dropbox (Work)/scan.tiff",
		// A sync folder that was renamed: only its mark tells.
		"Documents/Shared with team/plan.mov",
		// What an application keeps in ~/Documents.
		"Documents/Image-Line/FL Studio/Plugins/sample.bin", "Documents/Image-Line/Backup/sample.bin",
		// A repository: every file of its working tree is needed where it is.
		"Code/site/assets/intro.mov", "Code/site/public/intro.mov",
		// A package.
		"Movies/Trip.fcpbundle/media/clip.mov", "Movies/Trip copy.fcpbundle/media/clip.mov",
		// Program code, in a plain folder.
		"Downloads/libtorch_cpu.dylib", "Downloads/old/libtorch_cpu.dylib",
		"Downloads/engine.dll", "Desktop/engine.dll",
	}

	pair(owned[0], owned[1])
	mark("miniconda3/envs/a/conda-meta/history")
	mark("miniconda3/envs/b/conda-meta/history")

	pair(owned[2], owned[3])
	mark("Code/tool/.venv-like/pyvenv.cfg")
	mark("Code/tool/env/pyvenv.cfg")

	pair(owned[4], owned[5])

	pair("Movies/holiday.mov", owned[6])
	mark("Documents/Dropbox/.dropbox")
	pair("Pictures/scan.tiff", owned[7])

	pair("Movies/plan.mov", owned[8])
	mark("Documents/Shared with team/.dropbox")

	pair(owned[9], owned[10])
	pair(owned[11], owned[12])
	mark("Code/site/.git/HEAD")

	pair(owned[13], owned[14])
	pair(owned[15], owned[16])
	pair(owned[17], owned[18])

	// The user's own: a film kept twice, and the originals of what the
	// sync folders hold a copy of.
	pair("Documents/a/film.mov", "Documents/b/film.mov")

	plain := []string{
		"Movies/holiday.mov", "Pictures/scan.tiff", "Movies/plan.mov", "Documents/a/film.mov", "Documents/b/film.mov",
	}

	envtest.Mkdir(t, e.ConfigDir)

	return e, owned, plain
}

// found runs a scan and returns the paths it reports, below the home.
func found(t *testing.T, e env.Env, args ...string) []string {
	t.Helper()

	out, err := run(t, e, "", false, append([]string{"scan", "--json"}, args...)...)
	require.NoError(t, err, out)

	var doc scanJSON

	require.NoError(t, json.Unmarshal([]byte(out), &doc), out)

	paths := make([]string, 0, len(doc.Findings))

	for _, f := range doc.Findings {
		rel, err := filepath.Rel(e.Home, f.Path)
		require.NoError(t, err)

		paths = append(paths, filepath.ToSlash(rel))
	}

	return paths
}

func TestLargeFilesAndDuplicatesLeaveOutTheSameThings(t *testing.T) {
	e, owned, plain := ownedHome(t)

	large := found(t, e, "--module", "large", "--min-size", "1MB")
	dupes := found(t, e, "--module", "dupes")

	for _, rel := range owned {
		assert.NotContains(t, large, rel, "the large-files module lists what is not the user's")
		assert.NotContains(t, dupes, rel, "the duplicate finder offers what is not the user's")
	}

	// What is the user's own, both see: every such file is large, and
	// the one pair among them is a duplicate.
	assert.ElementsMatch(t, plain, large)
	require.Len(t, dupes, 1, "one extra copy: of the film kept twice")
	assert.Contains(t, []string{"Documents/a/film.mov", "Documents/b/film.mov"}, dupes[0])
}

// Naming an entry does not get around it either: neither module takes
// by path what it does not list.
func TestWhatIsNotTheUsersCannotBeNamedEither(t *testing.T) {
	e, owned, _ := ownedHome(t)

	for _, rel := range owned {
		path := e.HomePath(filepath.FromSlash(rel))

		for _, module := range [][]string{{"--module", "large", "--min-size", "1MB"}, {"--module", "dupes"}} {
			args := append([]string{"clean", "--dry-run", "--path", path}, module...)

			out, err := run(t, e, "", false, args...)
			require.ErrorIs(t, err, ErrPathsRefused, "%v\n%s", args, out)
			assert.NotContains(t, out, "would trash", args)
		}

		assert.FileExists(t, path)
	}
}

// From the integration review of main: a folder the configuration
// names for the duplicate search that was not searched (it does not
// exist, or the search refuses it) was dropped without a word on the
// command line, and a mistyped path read as "Nothing to clean". The
// scan says which, and why; a folder the uninstaller takes things
// from is refused in words of its own, not as "a place that gets
// emptied".
func TestTheDuplicateScanSaysWhichFoldersItDidNotSearch(t *testing.T) {
	e := envtest.New(t)

	content := bytes.Repeat([]byte("broom sweeps. "), 20_000)

	// An application, and what it keeps in the Library: the uninstaller
	// has a rule for it, so its folder is one things are taken from.
	app := e.SysPath("Applications", "Player.app")
	envtest.Write(t, filepath.Join(app, "Contents", "MacOS", "main"), 4096)
	require.NoError(t, os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(
		`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.player</string></dict></plist>`),
		0o644))

	for _, path := range []string{
		e.HomePath("Movies", "trip.mov"),
		e.HomePath("Library", "Application Support", "com.example.player", "demo.mov"),
	} {
		envtest.Mkdir(t, filepath.Dir(path))
		require.NoError(t, os.WriteFile(path, content, 0o644))
	}

	envtest.Mkdir(t, e.ConfigDir)
	require.NoError(t, os.WriteFile(e.ConfigPath(), []byte(
		`{"duplicates":{"min_size":1,"folders":["~/Movies","~/Library/Application Support/com.example.player",`+
			`"~/NoSuchFolder"]}}`), 0o600))

	const (
		taken = "Warning: the folder ~/Library/Application Support/com.example.player was not searched: " +
			"a folder another part of broom takes things from to the Trash"
		missing = "Warning: the folder ~/NoSuchFolder was not searched: not found."
	)

	for _, args := range [][]string{
		{"scan", "--module", "dupes"},
		{"clean", "--module", "dupes", "--dry-run", "--path", e.HomePath("Movies", "trip.mov")},
	} {
		out, _ := run(t, e, "", false, args...)

		assert.Contains(t, out, taken, args)
		assert.Contains(t, out, missing, args)
		assert.NotContains(t, out, "a place that gets emptied", "%v: the folder is not a cache", args)
	}

	out, err := run(t, e, "", false, "scan", "--module", "dupes")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing to clean.", "nothing was found, and it is said why that may be")

	// The same for a program.
	out, err = run(t, e, "", false, "scan", "--module", "dupes", "--json")
	require.NoError(t, err)

	var doc scanJSON

	require.NoError(t, json.Unmarshal([]byte(out), &doc), out)
	require.Len(t, doc.Warnings, 2)
	assert.Contains(t, doc.Warnings[0], "~/Library/Application Support/com.example.player was not searched")
	assert.Equal(t, "the folder ~/NoSuchFolder was not searched: not found", doc.Warnings[1])

	// A scan that searched everything it was told to has nothing to add.
	require.NoError(t, os.WriteFile(e.ConfigPath(), []byte(`{"duplicates":{"min_size":1}}`), 0o600))

	out, err = run(t, e, "", false, "scan", "--module", "dupes")
	require.NoError(t, err)
	assert.NotContains(t, out, "Warning:")
}

// From the integration review of main: in a sandbox the uninstaller
// and the startup items heard two answers about one launch agent. The
// uninstaller kept the property list of the agent as "in use", and
// once the application was gone the startup items moved the same file
// as broken and not loaded. Both ask one launchd now: here the
// simulated one, as on the real machine the real one.
func TestTheUninstallerAndTheStartupItemsAgreeAboutAnAgent(t *testing.T) {
	const label = "com.example.editor.sync"

	setup := func(t *testing.T, loaded bool) (env.Env, string) {
		t.Helper()

		e := envtest.New(t)
		envtest.Mkdir(t, e.TrashDir())

		app := e.SysPath("Applications", "Editor.app")
		envtest.Write(t, filepath.Join(app, "Contents", "MacOS", "sync"), 4096)
		require.NoError(t, os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(
			`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.editor</string></dict></plist>`),
			0o644))

		agent := e.HomePath("Library", "LaunchAgents", label+".plist")
		envtest.Mkdir(t, filepath.Dir(agent))
		require.NoError(t, os.WriteFile(agent, []byte(
			`<plist version="1.0"><dict><key>Label</key><string>`+label+`</string><key>ProgramArguments</key>`+
				`<array><string>/Applications/Editor.app/Contents/MacOS/sync</string></array></dict></plist>`), 0o644))

		if loaded {
			// What launchd has loaded in the sandbox: one file, for both.
			require.NoError(t, os.WriteFile(e.SysPath("launchd.json"), []byte(
				`{"gui": {"`+label+`": {"pid": 4711, "path": "/Users/test/Library/LaunchAgents/`+label+`.plist"}}}`),
				0o644))
		}

		return e, agent
	}

	uninstall := []string{"clean", "--module", "uninstall", "--rule", "uninstall-com-example-editor", "--yes"}
	startup := []string{"clean", "--module", "startup", "--rule", "startup-broken-agent", "--yes"}

	t.Run("loaded: both leave its property list", func(t *testing.T) {
		e, agent := setup(t, true)

		out, err := run(t, e, "", false, "scan", "--module", "uninstall")
		require.NoError(t, err)
		assert.Contains(t, out, label+".plist  [in use by the launch agent "+label+"]")

		out, err = run(t, e, "", false, "startup", "list")
		require.NoError(t, err)
		assert.Regexp(t, `(?m)^  running\s+`+label, out)

		// The application goes, the list of its agent stays...
		out, err = run(t, e, "", false, uninstall...)
		require.NoError(t, err, out)
		assert.NoDirExists(t, e.SysPath("Applications", "Editor.app"))
		assert.FileExists(t, agent)

		// ...and the startup items do not take it either: it is loaded.
		out, err = run(t, e, "", false, startup...)
		require.NoError(t, err, out)
		assert.Contains(t, out, "Nothing to clean.")
		assert.FileExists(t, agent, "the agent one module held back as loaded is not removed by the other as not loaded")
	})

	t.Run("not loaded: the list goes with the application", func(t *testing.T) {
		e, agent := setup(t, false)

		out, err := run(t, e, "", false, "startup", "list")
		require.NoError(t, err)
		assert.Regexp(t, `(?m)^  not loaded\s+`+label, out)

		out, err = run(t, e, "", false, uninstall...)
		require.NoError(t, err, out)
		assert.NoFileExists(t, agent)
	})
}

// From the integration review of main: 'broom scan' is said to change
// nothing, and the duplicate finder moves the access times of the
// files it compares, because comparing is reading. That comes with
// the work and is not worked around: it is said where the search is
// started and in the README. What this test holds is the rest of the
// promise: no other scan opens a file of the user.
func TestOtherScansLeaveAccessTimesAlone(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	read := time.Date(2019, time.January, 1, 12, 0, 0, 0, time.UTC)    // last read
	written := time.Date(2020, time.January, 1, 12, 0, 0, 0, time.UTC) // last written

	content := bytes.Repeat([]byte("broom sweeps. "), 200_000)

	put := func(rel string) string {
		path := e.HomePath(filepath.FromSlash(rel))
		envtest.Mkdir(t, filepath.Dir(path))
		require.NoError(t, os.WriteFile(path, content, 0o644))
		require.NoError(t, os.Chtimes(path, read, written))

		return path
	}

	accessed := func(path string) time.Time {
		info, err := os.Stat(path)
		require.NoError(t, err)

		return atime(info)
	}

	// A read on this filesystem must show, or the test proves nothing.
	control := put("control.bin")

	_, err := os.ReadFile(control)
	require.NoError(t, err)

	if !accessed(control).After(read) {
		t.Skip("reads do not move access times here")
	}

	files := []string{
		put("Documents/a/film.mov"), put("Documents/b/film.mov"),
		put("Library/Caches/com.example.app/blob"), put("Library/Logs/Example/app.log"),
		put("Code/app/package.json"), put("Code/app/node_modules/lib/index.js"),
		put("Code/crate/Cargo.toml"), put("Code/crate/target/CACHEDIR.TAG"),
	}

	for _, args := range [][]string{
		{"scan"},
		{"scan", "--module", "large", "--min-size", "1MB"},
		{"scan", "--module", "diskusage", "--depth", "3"},
		{"scan", "--module", "uninstall"},
		{"scan", "--module", "startup"},
		{"scan", "--module", "artifacts"},
		// --include-running: where there is no lsof (Linux), every
		// folder counts as possibly in use.
		{"clean", "--module", "artifacts", "--dry-run", "--include-running", "--path",
			e.HomePath("Code", "app", "node_modules")},
		{"clean", "--dry-run"},
		{"clean", "--module", "diskusage", "--dry-run", "--path", files[0]},
		{"undo"},
	} {
		_, err := run(t, e, "", false, args...)
		require.NoError(t, err, args)

		for _, path := range files {
			assert.Equal(t, read, accessed(path).UTC(), "%v read %s", args, path)
		}
	}

	// The duplicate finder reads what it compares: the two films, and
	// nothing it does not compare. Nothing puts the old times back.
	out, err := run(t, e, "", false, "scan", "--module", "dupes")
	require.NoError(t, err)
	assert.Contains(t, out, "film.mov")

	assert.True(t, accessed(files[0]).After(read), "comparing is reading")
	assert.True(t, accessed(files[1]).After(read))
	assert.Equal(t, read, accessed(files[2]).UTC(), "what is not compared is not read")
	assert.Equal(t, read, accessed(files[3]).UTC())

	for _, path := range files {
		info, err := os.Stat(path)
		require.NoError(t, err)
		assert.Equal(t, written, info.ModTime().UTC(), "nothing else about a file changes: %s", path)
	}
}
