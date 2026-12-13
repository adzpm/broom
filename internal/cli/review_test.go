package cli

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
)

// These tests come from the independent review of the deletion path.
// Each one pins a behavior the review asked for.

func write(t *testing.T, e env.Env, files map[string]int) {
	t.Helper()

	for rel, size := range files {
		envtest.Write(t, e.HomePath(rel), size)
	}
}

// A default clean never costs an IDE its Local History. The IDE rules
// take the index and tmp folders only. They leave the LocalHistory
// folder, and they leave the "caches" folder next to it: that is the
// IDE's virtual file system (content.dat, records.dat), where Local
// History keeps the content of every revision, and an IDE that finds
// it rebuilt deletes Local History on its next start. The layout is
// the one of a real Android Studio system directory.
func TestDefaultCleanKeepsIDELocalHistory(t *testing.T) {
	e := envtest.New(t) // no IDE is running

	studio := "Library/Caches/Google/AndroidStudio2026.2.2/"
	goland := "Library/Caches/JetBrains/GoLand2026.2/"

	kept := []string{
		studio + "LocalHistory/changes.storageData",
		studio + "testHistory/run.xml",
		studio + "caches/content.dat",
		studio + "caches/records.dat",
		studio + "caches/names.dat",
		studio + "caches/attributes.dat",
		goland + "LocalHistory/changes.storageData",
		goland + "caches/content.dat",
		goland + "caches/records.dat",
	}

	files := map[string]int{
		studio + "index/idindex/data": 64 * 1024,
		studio + "tmp/x.sh":           64 * 1024,
		goland + "index/idindex/data": 64 * 1024,
	}

	for _, rel := range kept {
		files[rel] = 64 * 1024
	}

	write(t, e, files)

	out, err := run(t, e, "", false, "clean", "--yes") // no --rule: only what is safe
	require.NoError(t, err)
	assert.Contains(t, out, "Cleaned 3 items")

	for _, rel := range kept {
		assert.True(t, exists(t, e, rel), rel)
	}

	assert.False(t, exists(t, e, studio+"index"))
	assert.False(t, exists(t, e, studio+"tmp"))
	assert.False(t, exists(t, e, goland+"index"))

	// Naming the rules does not widen them.
	out, err = run(t, e, "", false, "clean", "--yes", "--rule", "android-studio-caches", "--rule", "jetbrains-caches")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing to clean.")

	for _, rel := range kept {
		assert.True(t, exists(t, e, rel), rel)
	}
}

// A rule ID or a path given without --rule would be ignored, and
// everything safe would go. Every command refuses such arguments.
func TestPositionalArgumentsAreRefused(t *testing.T) {
	for _, args := range [][]string{
		{"clean", "--yes", "pip-cache"},
		{"clean", "pip-cache", "--yes"},
		{"clean", "--yes", "~/Library/Caches/pip"},
		{"clean", "--dry-run", "pip-cache"},
		{"scan", "pip-cache"},
		{"rules", "pip-cache"},
	} {
		t.Run(args[0]+"/"+args[len(args)-1]+"/"+args[1], func(t *testing.T) {
			e := fixture(t)

			out, err := run(t, e, "", false, args...)

			require.ErrorIs(t, err, ErrUnexpectedArgument)
			assert.Contains(t, err.Error(), "--rule")
			assert.NotContains(t, out, "would remove")
			assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"))
			assert.True(t, exists(t, e, "Library/Logs/Example/app.log"))
			assert.True(t, exists(t, e, "Library/Caches/pip/http/blob"))
		})
	}
}

// A rule switched off under a misspelled ID is never a rule that
// silently stays on: every command says so, and clean removes nothing
// until it is fixed. Looking (scan, rules, a dry run) goes on, with
// the warning in plain sight.
func TestMisspelledRuleInTheConfigurationStopsCleaning(t *testing.T) {
	e := fixture(t)

	envtest.Mkdir(t, e.ConfigDir)
	require.NoError(t, os.WriteFile(e.ConfigPath(),
		[]byte(`{"rules": {"user_caches": false, "user-log": false}}`), 0o600))

	out, err := run(t, e, "", false, "clean", "--yes")
	require.ErrorIs(t, err, config.ErrUnknownRule)
	require.ErrorIs(t, err, ErrConfigNotInForce)
	assert.Contains(t, err.Error(), "user-log, user_caches")
	assert.Contains(t, out, "Warning: ")
	assert.NotContains(t, out, "would remove")

	for _, args := range [][]string{{"scan"}, {"clean", "--dry-run"}} {
		out, err := run(t, e, "", false, args...)

		require.NoError(t, err, args)
		assert.Contains(t, out, "Warning: "+e.ConfigPath()+": unknown rule in the configuration: user-log, user_caches")
	}

	assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"))
	assert.True(t, exists(t, e, "Library/Logs/Example/app.log"))
}

// An exclusion that is a shell pattern is an error; one that names
// nothing on disk is a warning, in plain sight.
func TestExclusionsThatProtectNothingAreNotSilent(t *testing.T) {
	e := fixture(t)

	envtest.Mkdir(t, e.ConfigDir)
	require.NoError(t, os.WriteFile(e.ConfigPath(),
		[]byte(`{"exclude": ["~/Library/Caches/com.example.*"]}`), 0o600))

	_, err := run(t, e, "", false, "clean", "--yes")
	require.ErrorIs(t, err, config.ErrExclusionPattern, "an exclusion that protects nothing stops clean")
	assert.True(t, exists(t, e, "Library/Caches/com.example.app/blob"))

	require.NoError(t, os.WriteFile(e.ConfigPath(), []byte(`{"exclude": ["~/Library/Cache/pip"]}`), 0o600))

	for _, args := range [][]string{{"scan"}, {"clean", "--dry-run"}} {
		out, err := run(t, e, "", false, args...)

		require.NoError(t, err)
		assert.Contains(t, out,
			"Configuration: ~/Library/Application Support/broom/config.json (1 exclusion, 0 rules switched off)")
		assert.Contains(t, out, "Warning: the exclusion ~/Library/Cache/pip does not exist; check its spelling.")
	}
}

func TestEveryRunSaysWhichConfigurationItUses(t *testing.T) {
	e := fixture(t)

	for _, args := range [][]string{{"scan"}, {"clean", "--dry-run"}} {
		out, err := run(t, e, "", false, args...)

		require.NoError(t, err)
		assert.Contains(t, out, "Configuration: none (~/Library/Application Support/broom/config.json does not exist)")
	}

	out, err := run(t, e, "", false, "scan", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, `"config": ""`)
}

// --include-running is about applications the user can quit. Caches
// of macOS services are never taken from the command line.
func TestIncludeRunningLeavesSystemCachesAlone(t *testing.T) {
	e := fixture(t)

	write(t, e, map[string]int{
		"Library/Caches/com.apple.bird/session/db":  16 * 1024,
		"Library/Caches/CloudKit/com.apple.bird/db": 16 * 1024,
	})

	for _, args := range [][]string{
		{"clean", "--yes", "--include-running"},
		{"clean", "--yes", "--include-running", "--rule", "user-caches"},
	} {
		_, err := run(t, e, "", false, args...)
		require.NoError(t, err)

		assert.True(t, exists(t, e, "Library/Caches/com.apple.bird/session/db"), args)
		assert.True(t, exists(t, e, "Library/Caches/CloudKit/com.apple.bird/db"), args)
	}

	assert.False(t, exists(t, e, "Library/Caches/Google/Chrome/Default"), "Chrome's cache did go")
}

// When applications are known only by their path (the tool that names
// them did not answer), the cache of a running application is not
// taken by a default clean.
func TestRunningApplicationKnownOnlyByPathKeepsItsCache(t *testing.T) {
	e := envtest.New(t, env.Proc{PID: 7, Path: "/Applications/Spotify.app/Contents/MacOS/Spotify"})

	write(t, e, map[string]int{"Library/Caches/com.spotify.client/Data/a.file": 64 * 1024})

	out, err := run(t, e, "", false, "clean", "--yes")
	require.NoError(t, err)

	assert.Contains(t, out, "Nothing to clean.")
	assert.True(t, exists(t, e, "Library/Caches/com.spotify.client/Data/a.file"))
}

// What scan says clean would take is what clean takes: scan asks the
// engine too.
func TestScanAndCleanAgreeOnWhatIsTaken(t *testing.T) {
	e := fixture(t)

	// A cache folder the engine refuses, and a folder the scan holds back.
	write(t, e, map[string]int{
		"Library/Caches/com.example.keep/db": 16 * 1024,
		"Library/Caches/sometool/db":         16 * 1024,
	})

	envtest.Mkdir(t, e.ConfigDir)
	require.NoError(t, os.WriteFile(e.ConfigPath(),
		[]byte(`{"exclude": ["~/Library/Caches/com.example.keep/db"]}`), 0o600))

	scanOut, err := run(t, e, "", false, "scan")
	require.NoError(t, err)

	dry, err := run(t, e, "", false, "clean", "--dry-run")
	require.NoError(t, err)

	assert.Contains(t, scanOut, "'broom clean' would take 3 items")
	assert.Contains(t, dry, "Dry run: 3 items")
	assert.Contains(t, scanOut, "~/Library/Caches/sometool  [not selected for you: check what it is]")
	assert.NotContains(t, dry, "sometool")
}
