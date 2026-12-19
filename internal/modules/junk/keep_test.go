package junk

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
)

// keptBack checks that a finding is listed and held back, with the
// note given: never preselected, held back inside its safe rule (so
// that naming the rule does not take it), and still selectable.
func keptBack(t *testing.T, f core.Finding, note string) {
	t.Helper()

	assert.False(t, f.Preselected(), "%s is selected for the user", f.Path)
	assert.Equal(t, core.RiskCaution, f.Risk, f.Path)
	assert.True(t, f.Selectable(), f.Path)
	assert.Equal(t, note, f.Note, f.Path)
}

// Each folder of ~/Library/Caches that holds more than a cache is
// listed, never selected, with what it holds; a folder named like an
// application beside it is selected as before. Until this change every
// one of them was selected (they are named like a bundle identifier).
func TestCachesThatHoldMoreThanACacheAreKept(t *testing.T) {
	e := envtest.New(t)

	files := map[string]int{"Library/Caches/com.example.app/blob": 4096}
	for _, k := range slices.Concat(keptCaches, keptAppCaches()) {
		files["Library/Caches/"+fixtureName(k.name)+"/blob"] = 4096
	}

	tree(t, e, files)

	found := run(t, e, config.Config{})

	assert.True(t, find(t, found, "user-caches", "com.example.app").Preselected(),
		"a cache of an application that does not run is still selected")

	for _, k := range slices.Concat(keptCaches, keptAppCaches()) {
		t.Run(k.name, func(t *testing.T) {
			keptBack(t, find(t, found, "user-caches", fixtureName(k.name)), k.note)
		})
	}
}

// fixtureName is a folder name a pattern of keptCaches matches: its
// wildcards replaced, and its letter case changed, which the volume of
// a Mac ignores.
func fixtureName(pattern string) string {
	return strings.ToUpper(strings.ReplaceAll(pattern, "*", "x"))
}

// The table names the folders it means and no others: a folder that
// only starts like one, or holds its name inside, is not kept.
func TestKeptCachesMatchWholeNames(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Caches/com.spotify.client.helper/blob":  4096,
		"Library/Caches/org.R-project.Rx/blob":           4096,
		"Library/Caches/com.example.spotify.client/blob": 4096,
	})

	found := run(t, e, config.Config{})

	for _, name := range []string{"com.spotify.client.helper", "org.R-project.Rx", "com.example.spotify.client"} {
		f := find(t, found, "user-caches", name)
		assert.True(t, f.Preselected(), name)
		assert.Empty(t, f.Note, name)
	}
}

// A kept folder of an application that runs is in use, and stays held
// back: --include-running takes what runs, not what the rule keeps.
func TestAKeptCacheOfARunningApplicationStaysHeldBack(t *testing.T) {
	e := envtest.New(t, env.Proc{PID: 7, Name: "Spotify", BundleID: "com.spotify.client"})
	tree(t, e, map[string]int{"Library/Caches/com.spotify.client/Data/x": 4096})

	f := find(t, run(t, e, config.Config{}), "user-caches", "com.spotify.client")
	assert.Equal(t, "Spotify", f.RunningApp)
	assert.Equal(t, core.RiskCaution, f.Risk)
	assert.False(t, f.Preselected())
}

// Of the debug symbols of each kind of device, the two newest versions
// are kept, by the time their folder last changed; older ones are
// selected as before. Before this change every version was selected.
func TestTheNewestDeviceSymbolsAreKept(t *testing.T) {
	e := envtest.New(t)
	base := "Library/Developer/Xcode/"
	ios := []string{"17.0 (21A329)", "17.5 (21F79)", "18.1 (22B83)", "iPhone15,2 18.2 (22C152)"}
	watch := []string{"10.0 (21R355)"}

	files := map[string]int{base + "iOS DeviceSupport/.DS_Store": 4096}
	for _, v := range ios {
		files[base+"iOS DeviceSupport/"+v+"/Symbols/x"] = 4096
	}

	for _, v := range watch {
		files[base+"watchOS DeviceSupport/"+v+"/Symbols/x"] = 4096
	}

	tree(t, e, files)

	// Made in this order, a day apart: the newest last. The newest is
	// not the one with the highest version in its name.
	day := 24 * time.Hour

	at := map[string]time.Time{
		"17.0 (21A329)": envtest.Epoch.Add(-4 * day), "17.5 (21F79)": envtest.Epoch.Add(-3 * day),
		"iPhone15,2 18.2 (22C152)": envtest.Epoch.Add(-2 * day), "18.1 (22B83)": envtest.Epoch.Add(-day),
	}
	for v, when := range at {
		require.NoError(t, os.Chtimes(e.HomePath(base, "iOS DeviceSupport", v), when, when))
	}

	found := run(t, e, config.Config{})

	for _, label := range []string{"iOS DeviceSupport/18.1 (22B83)", "iOS DeviceSupport/iPhone15,2 18.2 (22C152)",
		"watchOS DeviceSupport/10.0 (21R355)"} {
		keptBack(t, find(t, found, "xcode-device-support", label), noteNewestSymbols)
	}

	for _, label := range []string{"iOS DeviceSupport/17.0 (21A329)", "iOS DeviceSupport/17.5 (21F79)",
		"iOS DeviceSupport/.DS_Store"} {
		f := find(t, found, "xcode-device-support", label)
		assert.True(t, f.Preselected(), label)
		assert.Empty(t, f.Note, label)
	}
}

// Folders of the same time: the higher version of the system is the
// newer, compared as versions (10.10 after 10.2 after 9.3), whatever
// comes before it in the name; the name decides only between folders
// of the same version.
func TestDeviceSymbolsOfTheSameTimeAreRankedByVersion(t *testing.T) {
	e := envtest.New(t)
	dir := e.HomePath("Library", "Developer", "Xcode", "iOS DeviceSupport")

	names := []string{"9.3 (13E233)", "10.2 (14C92)", "iPhone9,1 10.10 (14Z1)", "no version", "10.2 (14C93)"}
	for _, v := range names {
		envtest.Write(t, filepath.Join(dir, v, "x"), 4096)
		require.NoError(t, os.Chtimes(filepath.Join(dir, v), envtest.Epoch, envtest.Epoch))
	}

	kept := func(name string) bool { return keepNewestSymbols(filepath.Join(dir, name)) != "" }

	assert.True(t, kept("iPhone9,1 10.10 (14Z1)"), "the highest version")
	assert.True(t, kept("10.2 (14C93)"), "of two of 10.2, the later name")
	assert.False(t, kept("10.2 (14C92)"))
	assert.False(t, kept("9.3 (13E233)"), "9.3 is older than 10.2, though its name sorts after it")
	assert.False(t, kept("no version"))

	assert.Equal(t, []int{10, 10}, systemVersion("iPhone9,1 10.10 (14Z1)"))
	assert.Equal(t, []int{17, 5}, systemVersion("17.5 (21F79)"))
	assert.Nil(t, systemVersion("Watch6,1 (20R1)"))
}

// A DeviceSupport folder that cannot be read keeps every version: which
// is newest cannot be told.
func TestAnUnreadableDeviceSupportFolderKeepsEverything(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder without permissions")
	}

	e := envtest.New(t)
	dir := e.HomePath("Library", "Developer", "Xcode", "iOS DeviceSupport")
	envtest.Write(t, filepath.Join(dir, "15.0 (19A346)", "x"), 4096)

	require.NoError(t, os.Chmod(dir, 0o300)) // can be entered, not listed
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	assert.Equal(t, noteNewestSymbols, keepNewestSymbols(filepath.Join(dir, "15.0 (19A346)")))
}

// Gradle's dependency cache is kept; what Gradle makes itself is
// selected as before. Before this change modules-2 was selected too.
func TestGradleKeepsItsDependencyCache(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		".gradle/caches/modules-2/files-2.1/org/lib.jar":           4096,
		".gradle/caches/modules-3/files-3.1/org/lib.jar":           4096,
		".gradle/caches/build-cache-1/entry":                       4096,
		".gradle/caches/transforms-4/x/out.jar":                    4096,
		".gradle/caches/jars-9/x.jar":                              4096,
		".gradle/caches/8.10/kotlin-dsl/scripts/x":                 4096,
		".gradle/caches/journal-1/file-access.bin":                 4096,
		".gradle/caches/some-modules-2/x":                          4096,
		".gradle/caches/8.10/generated-gradle-jars/gradle-api.jar": 4096,
	})

	found := run(t, e, config.Config{})

	for _, label := range []string{"modules-2", "modules-3"} {
		keptBack(t, find(t, found, "gradle-cache", label), noteGradleModules)
	}

	for _, label := range []string{"build-cache-1", "transforms-4", "jars-9", "8.10", "journal-1", "some-modules-2"} {
		assert.True(t, find(t, found, "gradle-cache", label).Preselected(), label)
	}
}

// What npx and pnpm dlx installed to run a command is kept; the
// downloads and the metadata are selected as before. Before this
// change both were selected.
func TestPackagesOfCommandsThatRunAreKept(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		".npm/_cacache/content-v2/x":                        4096,
		".npm/_npx/0a1b/node_modules/server/index.js":       4096,
		".npm/_logs/debug.log":                              4096,
		"Library/Caches/pnpm/metadata-v1.3/registry/x.json": 4096,
		"Library/Caches/pnpm/dlx/abc/node_modules/x/i.js":   4096,
	})

	found := run(t, e, config.Config{})

	keptBack(t, find(t, found, "npm-cache", "_npx"), noteNpx)
	keptBack(t, find(t, found, "pnpm-cache", "dlx"), notePnpmDlx)

	for _, f := range []core.Finding{
		find(t, found, "npm-cache", "_cacache"), find(t, found, "npm-cache", "_logs"),
		find(t, found, "pnpm-cache", "metadata-v1.3"),
	} {
		assert.True(t, f.Preselected(), f.Path)
	}
}

// What the notes of kept entries say is in the catalog, sentence by
// sentence: in Russian nothing of it is left in English but names.
func TestTheNotesOfKeptEntriesAreTranslated(t *testing.T) {
	require.NoError(t, i18n.Set("ru"))
	t.Cleanup(func() { _ = i18n.Set(i18n.Source) })

	notes := make([]string, 0, 5+len(keptCaches)+2*len(keptApps))
	notes = append(notes, noteNewestSymbols, noteGradleModules, noteNpx, notePnpmDlx, noteCrateArchives)

	for _, app := range keptApps {
		if len(app.folders) > 0 {
			notes = append(notes, keptAppFolder(app.folders[0]))
		}
	}

	for _, k := range slices.Concat(keptCaches, keptAppCaches()) {
		notes = append(notes, k.note)
	}

	for _, english := range notes {
		shown := i18n.Text(english)

		assert.NotEqual(t, english, shown, english)
		assert.NotRegexp(t, `[A-Za-z]{4,}`, withoutKeptNames(shown), "still English in %q", shown)
	}
}

// withoutKeptNames drops the names of programs and folders the notes
// give.
func withoutKeptNames(s string) string {
	for _, name := range []string{"broom", "Xcode", "Gradle", "modules-2", "npx", "pnpm dlx", "pnpm", "MCP",
		"renv", "Spotify", "Zellij", "Cargo", "crate", "Chromium"} {
		s = strings.ReplaceAll(s, name, "")
	}

	return s
}

// Cargo's downloaded archives are kept: without one Cargo downloads
// the crate again, even when its sources are unpacked. The unpacked
// sources stay selected: Cargo unpacks them again from the archives,
// without a download. Before this change both were selected.
func TestTheCargoArchivesAreKeptAndTheSourcesSelected(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		".cargo/registry/cache/index.crates.io-1949cf8c6b5b557f/serde-1.0.0.crate": 4096,
		".cargo/registry/src/index.crates.io-1949cf8c6b5b557f/serde-1.0.0/lib.rs":  4096,
	})

	found := run(t, e, config.Config{})
	label := "index.crates.io-1949cf8c6b5b557f"

	var archives, sources core.Finding

	for _, f := range ofRule(found, "cargo-registry-cache") {
		switch filepath.Base(filepath.Dir(f.Path)) {
		case "cache":
			archives = f
		case "src":
			sources = f
		}
	}

	require.Equal(t, label, filepath.Base(archives.Path))
	require.Equal(t, label, filepath.Base(sources.Path))
	keptBack(t, archives, noteCrateArchives)
	assert.True(t, sources.Preselected(), "unpacked again from the archives, offline")
	assert.Empty(t, sources.Note)
	assert.Equal(t, core.RiskSafe, ruleByID(t, e, "cargo-registry-cache").Risk)
}
