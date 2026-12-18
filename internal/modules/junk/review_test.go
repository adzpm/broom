package junk

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// These tests come from the independent review of the deletion path.
// Each one pins a behavior the review asked for, or one it checked and
// found sound.

func ruleByID(t *testing.T, e env.Env, id string) core.Rule {
	t.Helper()

	for _, r := range New().Rules(e) {
		if r.ID == id {
			return r
		}
	}

	t.Fatalf("no rule %s", id)

	return core.Rule{}
}

// The IDE rules take only the index and tmp folders of an IDE's system
// directory. Local History, the IDE's record of every edit, is in the
// same directory, and so is the file system cache ("caches") that it
// keeps its revisions in: neither is ever theirs.
func TestIDERulesLeaveLocalHistoryAndTheFileSystemCacheAlone(t *testing.T) {
	e := envtest.New(t) // no IDE is running

	studio := "Library/Caches/Google/AndroidStudio2026.2.2/"
	goland := "Library/Caches/JetBrains/GoLand2026.2/"

	tree(t, e, map[string]int{
		studio + "LocalHistory/changes.storageData": 64 * 1024,
		studio + "testHistory/run.xml":              64 * 1024,
		studio + "caches/content.dat":               64 * 1024,
		studio + "caches/records.dat":               64 * 1024,
		studio + "vcs-log/index":                    64 * 1024,
		studio + "projects/app.1a2b/settings":       64 * 1024,
		studio + "index/shard":                      64 * 1024,
		studio + "tmp/x":                            64 * 1024,
		goland + "LocalHistory/changes.storageData": 64 * 1024,
		goland + "caches/content.dat":               64 * 1024,
		goland + "index/shard":                      64 * 1024,
	})

	findings := run(t, e, config.Config{})
	got := byRule(findings)

	assert.ElementsMatch(t, []string{"AndroidStudio2026.2.2/index", "AndroidStudio2026.2.2/tmp"},
		got["android-studio-caches"])
	assert.Equal(t, []string{"GoLand2026.2/index"}, got["jetbrains-caches"])

	// Nothing else of the system directory is anybody's finding.
	for _, f := range findings {
		for _, kept := range []string{"LocalHistory", "testHistory", "caches", "vcs-log", "projects"} {
			assert.NotContains(t, f.Label(), kept)
		}
	}

	// And the engine would not take them under these rules even if a
	// scan reported them.
	for rule, dir := range map[string]string{"android-studio-caches": studio, "jetbrains-caches": goland} {
		for _, name := range []string{"LocalHistory", "caches"} {
			path := e.HomePath(filepath.FromSlash(dir + name))

			stamp, err := safedelete.Stamp(path)
			require.NoError(t, err)

			item := safedelete.Item{Rule: ruleByID(t, e, rule), Finding: core.Finding{
				Module: ModuleID, RuleID: rule, Path: path, Disposal: core.DisposalPermanent, Stamp: stamp,
			}}

			require.ErrorIs(t, safedelete.New(e).Plan([]safedelete.Item{item})[0].Err,
				safedelete.ErrNotDeclared, dir+name)
		}
	}

	// The rules say what they take, and what they leave.
	for _, id := range []string{"android-studio-caches", "jetbrains-caches"} {
		description := ruleByID(t, e, id).Description

		assert.Contains(t, description, "index and tmp folders")
		assert.Contains(t, description, "file system cache and Local History stay")
	}
}

// End to end: scan a system directory, remove everything the scan
// would preselect, and both the file system cache and Local History
// are exactly as they were.
func TestCleaningAnIDEKeepsItsFileSystemCacheAndLocalHistory(t *testing.T) {
	e := envtest.New(t)

	system := "Library/Caches/JetBrains/GoLand2026.2/"
	content := e.HomePath(filepath.FromSlash(system + "caches/content.dat"))
	history := e.HomePath(filepath.FromSlash(system + "LocalHistory/changes.storageData"))

	tree(t, e, map[string]int{
		system + "caches/content.dat":               64 * 1024,
		system + "LocalHistory/changes.storageData": 64 * 1024,
		system + "index/shard":                      64 * 1024,
	})

	before := make(map[string]core.Stamp)

	for _, path := range []string{content, history} {
		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err)

		before[path] = stamp
	}

	var items []safedelete.Item

	for _, f := range run(t, e, config.Config{}) {
		if f.Preselected() {
			items = append(items, safedelete.Item{Rule: ruleByID(t, e, f.RuleID), Finding: f})
		}
	}

	require.Len(t, items, 1)

	results, err := safedelete.New(e).Execute(context.Background(), items, nil)
	require.NoError(t, err)
	require.NoError(t, results[0].Err)
	assert.NoDirExists(t, e.HomePath(filepath.FromSlash(system+"index")))

	for path, stamp := range before {
		after, err := safedelete.Stamp(path)
		require.NoError(t, err, path)
		assert.Equal(t, stamp, after, "%s is not the file it was", path)
	}
}

// The roots the rules declare to the engine come with the patterns the
// rules look for, so the engine is a second line of defense: it
// refuses saved passwords, bookmarks and Xcode user data under a rule
// named "history" or "device support".
func TestEngineRefusesWhatARuleIsNotAbout(t *testing.T) {
	cases := []struct{ rule, rel, what string }{
		{"chrome-history", "Library/Application Support/Google/Chrome/Default/Login Data", "saved passwords"},
		{"chrome-cookies", "Library/Application Support/Google/Chrome/Default/Bookmarks", "bookmarks"},
		{"chrome-sessions", "Library/Application Support/Google/Chrome/Default/Extensions", "installed extensions"},
		{"firefox-cookies", "Library/Application Support/Firefox/Profiles/abc.default/logins.json", "saved passwords"},
		{"firefox-sessions", "Library/Application Support/Firefox/Profiles/abc.default/places.sqlite", "bookmarks"},
		{"xcode-device-support", "Library/Developer/Xcode/UserData", "snippets, key bindings, breakpoints"},
		{"xcode-device-support", "Library/Developer/Xcode/Archives", "another rule's caution data"},
		{"android-studio-caches", "Library/Caches/Google/Chrome", "another rule's data"},
		{"npm-cache", ".npm/anything-else", "whatever else lives in ~/.npm"},
	}

	for _, tt := range cases {
		t.Run(tt.rule+"/"+filepath.Base(tt.rel), func(t *testing.T) {
			e := envtest.New(t)
			path := e.HomePath(filepath.FromSlash(tt.rel))

			envtest.Write(t, filepath.Join(path, "data"), 4096)

			stamp, err := safedelete.Stamp(path)
			require.NoError(t, err)

			rule := ruleByID(t, e, tt.rule)
			item := safedelete.Item{Rule: rule, Finding: core.Finding{
				Module: ModuleID, RuleID: rule.ID, Path: path, Disposal: rule.Disposal, Stamp: stamp,
			}}

			err = safedelete.New(e).Plan([]safedelete.Item{item})[0].Err
			require.ErrorIs(t, err, safedelete.ErrNotDeclared, "%s (%s)", tt.rel, tt.what)
		})
	}
}

// The catch-all over ~/Library/Caches preselects only folders named
// like an application's bundle identifier. What tools keep there that
// is not a cache is never listed; what broom cannot attribute is
// listed for the user to judge, and not selected.
func TestCatchAllDoesNotPreselectWhatIsNotACache(t *testing.T) {
	e := envtest.New(t)

	tree(t, e, map[string]int{
		// Poetry's default virtualenvs.path on macOS: every project's environment.
		"Library/Caches/pypoetry/virtualenvs/app-x1-py3.13/bin/python": 64 * 1024,
		// DENO_DIR default: localStorage of Deno programs lives here.
		"Library/Caches/deno/location_data/abc/local_storage": 64 * 1024,
		// Playwright and Cypress: installed browser binaries.
		"Library/Caches/ms-playwright/chromium-1140/chrome": 64 * 1024,
		"Library/Caches/Cypress/13.0.0/Cypress.app/x":       64 * 1024,
		// Working files of running programs.
		"Library/Caches/TemporaryItems/avd/snapshot": 64 * 1024,
		// A tool broom knows nothing about.
		"Library/Caches/sometool/data": 64 * 1024,
		"Library/Caches/io.sentry/x":   64 * 1024,
		// An application's cache, named the way applications name it.
		"Library/Caches/com.example.app/blob": 64 * 1024,
	})

	findings := run(t, e, config.Config{})

	listed := make([]string, 0, len(findings))

	var preselected []string

	for _, f := range findings {
		listed = append(listed, f.Label())

		if f.Preselected() {
			preselected = append(preselected, f.Label())
		}
	}

	assert.ElementsMatch(t, []string{"sometool", "io.sentry", "com.example.app"}, listed)
	assert.Equal(t, []string{"com.example.app"}, preselected)

	unknown := find(t, findings, "user-caches", "sometool")
	assert.Equal(t, core.RiskCaution, unknown.Risk)
	assert.True(t, unknown.Selectable(), "the user may still take it")
	assert.NotEmpty(t, unknown.Note)
}

// A rule folder that is a symbolic link is not scanned: what the link
// leads to is not what the rule is about.
func TestSymlinkedRuleFolderIsNotScanned(t *testing.T) {
	e := envtest.New(t)

	project := e.HomePath("projects", "important")
	envtest.Write(t, filepath.Join(project, "src", "main.go"), 64*1024)
	envtest.Symlink(t, project, e.HomePath("Library", "Caches", "pip"))

	// A link on the way to a rule folder counts the same.
	envtest.Write(t, e.HomePath("elsewhere", "Profiles", "abc.default", "cookies.sqlite"), 64*1024)
	envtest.Symlink(t, e.HomePath("elsewhere"), e.HomePath("Library", "Application Support", "Firefox"))

	findings := run(t, e, config.Config{})
	assert.Empty(t, findings)

	// Clean whatever a scan would preselect: the project is untouched.
	var items []safedelete.Item

	for _, f := range findings {
		if f.Preselected() {
			items = append(items, safedelete.Item{Rule: ruleByID(t, e, f.RuleID), Finding: f})
		}
	}

	_, err := safedelete.New(e).Execute(context.Background(), items, nil)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(project, "src", "main.go"))
}

// Switching a specific rule off does not hand its folder to the
// catch-all.
func TestDisabledRuleIsNotSwallowedByTheCatchAll(t *testing.T) {
	e := envtest.New(t)

	tree(t, e, map[string]int{
		"Library/Caches/pip/http/blob":           64 * 1024,
		"Library/Caches/Homebrew/downloads/x":    64 * 1024,
		"Library/Logs/JetBrains/GoLand/idea.log": 64 * 1024,
	})

	findings := run(t, e, config.Config{Rules: map[string]bool{
		"pip-cache": false, "homebrew-cache": false, "jetbrains-logs": false,
	}})

	for _, f := range findings {
		t.Errorf("unexpected finding %s %s", f.RuleID, e.Tilde(f.Path))
	}
}

// No rule declares a root at or above a protected folder, and no root
// is the home directory or, with three exceptions, a top-level folder of
// it. The installers are the one rule outside the home folder.
func TestRootsStayBelowTheirContainers(t *testing.T) {
	e := envtest.New(t)

	// The containers of applications hold their data. Two of Apple's
	// keep something of a rule there, and the rule names it exactly, by
	// folder and by entry: Safari its cookie file, Apple Configurator
	// its software images.
	inContainer := map[string]core.Root{
		"safari-cookies": {
			Path:    "Library/Containers/com.apple.Safari/Data/Library/Cookies",
			Entries: []string{"Cookies.binarycookies"},
		},
		"device-firmware": {
			Path:    "Library/Group Containers/K36BKF7T3D.group.com.apple.configurator/Library/Caches/Firmware",
			Entries: []string{"*.ipsw"},
		},
	}

	for _, r := range New().Rules(e) {
		for _, root := range r.Roots {
			if r.ID == ruleInstallers {
				assert.Equal(t, e.SysPath("Applications"), root.Path)
				assert.Equal(t, []string{"Install macOS *.app"}, root.Entries)

				continue
			}

			rel, err := filepath.Rel(e.Home, root.Path)
			require.NoError(t, err)

			if want, ok := inContainer[r.ID]; ok && rel == want.Path {
				assert.Equal(t, want.Path, rel, r.ID)
				assert.Equal(t, want.Entries, root.Entries, "%s: exactly these entries", r.ID)

				continue
			}

			depth := len(strings.Split(rel, string(filepath.Separator)))

			assert.False(t, strings.HasPrefix(rel, ".."), "%s: root %s is outside the home", r.ID, root.Path)
			assert.NotEqual(t, ".", rel, "%s: the home directory is nobody's root", r.ID)

			if depth == 1 {
				// Only ~/.Trash, ~/.npm and ~/.cache sit directly in the home.
				assert.Contains(t, []string{".Trash", ".npm", ".cache"}, rel, "%s: root %s", r.ID, root.Path)
			}

			for _, bad := range []string{
				"Documents", "Desktop", "Downloads", "Pictures", "Movies", "Music",
				"Library/Mail", "Library/Messages", "Library/Keychains", "Library/Mobile Documents",
				"Library/CloudStorage", "Library/Containers", "Library/Group Containers", ".ssh", ".gnupg",
			} {
				assert.False(t, rel == bad || strings.HasPrefix(rel, bad+"/") || strings.HasPrefix(bad, rel+"/"),
					"%s: root %s touches %s", r.ID, rel, bad)
			}
		}
	}
}

// Data that does not come back by itself (device backups, archived
// release builds, locally installed Maven artifacts) goes to the
// Trash, where a mistake can be undone.
func TestDataThatDoesNotRegenerateGoesToTheTrash(t *testing.T) {
	e := envtest.New(t)

	for _, id := range []string{"ios-backups", "xcode-archives", "maven-repository"} {
		assert.Equal(t, core.DisposalTrash, ruleByID(t, e, id).Disposal, id)
	}

	// End to end: a device backup, explicitly selected.
	backup := e.HomePath("Library", "Application Support", "MobileSync", "Backup", "00008030-000A")
	envtest.Write(t, filepath.Join(backup, "Manifest.db"), 64*1024)

	var items []safedelete.Item

	for _, f := range run(t, e, config.Config{}) {
		if f.RuleID == "ios-backups" {
			assert.Equal(t, core.DisposalTrash, f.Disposal)

			items = append(items, safedelete.Item{Rule: ruleByID(t, e, f.RuleID), Finding: f})
		}
	}

	require.Len(t, items, 1)

	results, err := safedelete.New(e).Execute(context.Background(), items, nil)
	require.NoError(t, err)

	assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome)
	assert.NoDirExists(t, backup)
	assert.FileExists(t, filepath.Join(e.TrashDir(), "00008030-000A", "Manifest.db"))
}

// Caches of macOS services are held back by the scan itself, and
// applications known only by their path make the scan treat every
// application folder as possibly in use.
func TestWhatTheScanHoldsBack(t *testing.T) {
	e := envtest.New(t, env.Proc{PID: 7, Path: "/Applications/Spotify.app/Contents/MacOS/Spotify"})

	tree(t, e, map[string]int{
		"Library/Caches/com.spotify.client/Data/a.file": 64 * 1024,
		"Library/Caches/com.apple.bird/session/db":      64 * 1024,
		"Library/Caches/familycircled/db":               64 * 1024,
	})

	findings := run(t, e, config.Config{})

	spotify := find(t, findings, "user-caches", "com.spotify.client")
	assert.NotEmpty(t, spotify.RunningApp, "no application names are known: its cache may be in use")
	assert.False(t, spotify.Preselected())

	for _, name := range []string{"com.apple.bird", "familycircled"} {
		system := find(t, findings, "user-caches", name)
		assert.Equal(t, "macOS", system.RunningApp)
		assert.Equal(t, core.RiskCaution, system.Risk, "not an application the user can quit")
	}
}

func TestJetBrainsIDEsAreRecognizedByTheirVendorPrefix(t *testing.T) {
	ide := func(id string) env.Env {
		return envtest.New(t, env.Proc{
			PID: 1, Path: "/Users/x/Applications/IntelliJ IDEA Ultimate.app/Contents/MacOS/idea",
			Name: "IntelliJ IDEA", BundleID: id,
		})
	}

	for id, running := range map[string]bool{
		"com.jetbrains.intellij": true,
		"com.jetbrains.goland":   true,
		"com.jetbrains.toolbox":  false, // the launcher runs all the time and is not an IDE
		"com.example.editor":     false,
	} {
		e := ide(id)
		tree(t, e, map[string]int{"Library/Caches/JetBrains/GoLand2026.2/index/shard": 64 * 1024})

		f := find(t, run(t, e, config.Config{}), "jetbrains-caches", "GoLand2026.2/index")
		assert.Equal(t, running, f.RunningApp != "", id)
	}
}

// From the integration review of main. The flow asks, right before
// its confirmation, whether the application that owns an entry was
// started since the scan. Whose an entry is by its name alone is for
// the rule to declare: the catch-all rules of ~/Library/Caches and
// ~/Library/Logs do, because folders there are named after the
// application that keeps them, and so does the rule over the caches of
// Electron applications, by the data folder the cache lies in, which
// Electron names after the application. No other rule of the module
// does.
func TestOnlyTheCatchAllRulesNameEntriesAfterTheirOwner(t *testing.T) {
	var byName []string

	for _, rule := range New().Rules(envtest.New(t)) {
		if rule.OwnerByName {
			byName = append(byName, rule.ID)
		}
	}

	assert.ElementsMatch(t, []string{"user-caches", "user-logs", ruleElectron}, byName)
}
