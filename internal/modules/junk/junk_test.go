package junk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/fsscan/fsscantest"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// tree fills a fixture home with files: path below home -> size.
func tree(t *testing.T, e env.Env, files map[string]int) {
	t.Helper()

	for rel, size := range files {
		envtest.Write(t, e.HomePath(filepath.FromSlash(rel)), size)
	}
}

func run(t *testing.T, e env.Env, cfg config.Config) []core.Finding {
	t.Helper()

	findings, err := scan(context.Background(), e, cfg, func(ui.ScanEvent) {}, nil)
	require.NoError(t, err)

	return findings
}

// byRule maps rule ID -> labels of its findings.
func byRule(findings []core.Finding) map[string][]string {
	out := make(map[string][]string)
	for _, f := range findings {
		out[f.RuleID] = append(out[f.RuleID], f.Label())
	}

	return out
}

func find(t *testing.T, findings []core.Finding, rule, label string) core.Finding {
	t.Helper()

	for _, f := range findings {
		if f.RuleID == rule && f.Label() == label {
			return f
		}
	}

	t.Fatalf("no finding %s / %s in %v", rule, label, byRule(findings))

	return core.Finding{}
}

// machineRule checks a rule of what Docker and simctl list, which is not
// found by a pattern on disk (its rules are checked in
// machines_test.go), and reports whether it was one.
func machineRule(t *testing.T, s spec) bool {
	t.Helper()

	want, ok := machines[s.ID]
	if !ok {
		return false
	}

	assert.Equal(t, want, s.Disposal)
	assert.Empty(t, s.targets)

	if s.Risk == core.RiskCaution {
		assert.NotEmpty(t, s.Caution)
	}

	return true
}

func TestRulesAreWellFormed(t *testing.T) {
	e := envtest.New(t)
	all := specs(e)
	idForm := regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	seen := make(map[string]bool)
	categories := []string{catSystem, catBrowsers, catDev, catModels, catOther}

	trashed := append([]string{"xcode-archives", "maven-repository", "ios-backups", ruleInstallers}, modelRules...)
	// Rules outside the home folder: the installers in /Applications.
	outside := []string{ruleInstallers}

	require.NotEmpty(t, all)

	for _, s := range all {
		t.Run(s.ID, func(t *testing.T) {
			assert.Regexp(t, idForm, s.ID)
			assert.False(t, seen[s.ID], "duplicate rule id")
			seen[s.ID] = true

			assert.NotEmpty(t, s.Title)
			assert.NotEmpty(t, s.Description)
			assert.Contains(t, categories, s.Category)
			assert.False(t, s.RequiresAdmin, "this stage is user-level only")

			if machineRule(t, s) {
				return
			}

			switch {
			case s.ID == ruleOllama:
				// Listed only: nothing goes anywhere.
				assert.Equal(t, core.DisposalNone, s.Disposal)
				assert.Equal(t, core.RiskCaution, s.Risk, "and never preselected")
			case slices.Contains(trashed, s.ID):
				assert.Equal(t, core.DisposalTrash, s.Disposal, "what does not come back goes to the Trash")
				assert.Equal(t, core.RiskCaution, s.Risk)
			case s.ID == "dot-cache":
				// Safe as a rule, and every entry held back: nobody knows
				// what a tool keeps in ~/.cache.
				assert.Equal(t, core.DisposalTrash, s.Disposal)
				assert.True(t, s.checkFirst)
			default:
				assert.Equal(t, core.DisposalPermanent, s.Disposal)
			}

			if s.Risk == core.RiskCaution {
				assert.NotEmpty(t, s.Caution, "a caution rule says what the user loses")
			} else {
				assert.Equal(t, core.RiskSafe, s.Risk)
				assert.Empty(t, s.Caution)
			}

			if s.ID == ruleOllama {
				// Listed only: nothing is declared to the engine.
				assert.Empty(t, s.Roots)
				assert.Empty(t, s.targets)

				return
			}

			require.NotEmpty(t, s.Roots)
			require.NotEmpty(t, s.targets)

			for _, root := range s.Roots {
				if !slices.Contains(outside, s.ID) {
					assert.True(t, strings.HasPrefix(root.Path, e.Home+"/"), "roots stay below the home directory: %s", root.Path)
				}

				assert.Equal(t, filepath.Clean(root.Path), root.Path)
			}

			for _, target := range s.targets {
				root := rootOf(s, target.root)

				assert.Equal(t, target.pattern == wholeDir, root.AllowSelf,
					"only whole-directory targets may remove their root")

				if target.pattern != wholeDir {
					assert.Contains(t, root.Entries, target.pattern,
						"the engine is told what the rule looks for below its root")
				}
			}
		})
	}
}

func rootOf(s spec, path string) core.Root {
	for _, r := range s.Roots {
		if r.Path == path {
			return r
		}
	}

	return core.Root{}
}

// TestEveryRuleCanActOnWhatItFinds puts one entry where each rule
// looks, scans, and has the engine plan the removal: no rule may
// report something the engine then refuses.
func TestEveryRuleCanActOnWhatItFinds(t *testing.T) {
	e := envtest.New(t)

	for _, s := range specs(e) {
		for _, target := range s.targets {
			if target.pattern == wholeDir {
				envtest.Write(t, filepath.Join(target.root, "data", "blob"), 4096)

				continue
			}

			// Replace every wildcard with a plain name.
			rel := strings.NewReplacer("*", "entry").Replace(target.pattern)
			envtest.Write(t, filepath.Join(target.root, filepath.FromSlash(rel), "blob"), 4096)
		}
	}

	// An installer is Apple's by its bundle identifier; Ollama's folder
	// is listed only; an Electron application's caches are taken only
	// in a Chromium profile, and VS Code's only in its data folder.
	installerApp(t, e, "Install macOS Entry.app")
	chromiumProfile(t, e.HomePath("Library", "Application Support", "entry"))
	chromiumProfile(t, e.HomePath("Library", "Application Support", "entry", "Partitions", "entry"))
	envtest.Mkdir(t, e.HomePath("Library", "Application Support", "entry", "User"))
	envtest.Write(t, e.HomePath(".ollama", "models", "blobs", "x"), 4096)

	findings := run(t, e, config.Config{})
	engine := safedelete.New(e)
	found := byRule(findings)

	rules := make(map[string]core.Rule)

	for _, s := range specs(e) {
		rules[s.ID] = s.Rule

		if _, ok := machines[s.ID]; !ok {
			assert.NotEmpty(t, found[s.ID], "rule %s found nothing in its own fixture", s.ID)
		}
	}

	items := make([]safedelete.Item, 0, len(findings))
	for _, f := range findings {
		if f.Stays != "" {
			continue // listed only, and declared by no rule
		}

		items = append(items, safedelete.Item{Rule: rules[f.RuleID], Finding: f})
	}

	for _, check := range engine.Plan(items) {
		assert.NoError(t, check.Err, "%s: %s", check.Item.Rule.ID, check.Item.Finding.Path)
	}
}

func TestCatchAllLeavesOutWhatOtherRulesOwn(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Caches/com.example.app/blob":             4096,
		"Library/Caches/Homebrew/downloads/x.tar.gz":      4096,
		"Library/Caches/Google/Chrome/Default/Cache/data": 4096,
		"Library/Caches/Google/Other/blob":                4096,
		"Library/Caches/go-build/aa/blob":                 4096,
		"Library/Caches/JetBrains/GoLand2026.1/index":     4096,
		"Library/Logs/Example/app.log":                    4096,
		"Library/Logs/JetBrains/GoLand2026.1/idea.log":    4096,
		"Library/Logs/DiagnosticReports/crash.ips":        4096,
		"Library/Logs/broom/removals.jsonl":               4096,
	})

	got := byRule(run(t, e, config.Config{}))

	assert.Equal(t, []string{"com.example.app"}, got["user-caches"],
		"Homebrew, Google, go-build and JetBrains belong to their own rules")
	assert.Equal(t, []string{"Example"}, got["user-logs"], "broom's log and other rules' logs are left out")
	assert.Equal(t, []string{"downloads"}, got["homebrew-cache"])
	assert.Equal(t, []string{"Default"}, got["chrome-cache"])
	assert.Equal(t, []string{"go-build"}, got["go-build-cache"], "reported as one entry")
	assert.Equal(t, []string{"GoLand2026.1/index"}, got["jetbrains-caches"])
	assert.Equal(t, []string{"GoLand2026.1"}, got["jetbrains-logs"])
	assert.Equal(t, []string{"crash.ips"}, got["crash-reports"])
}

func TestBrowserProfiles(t *testing.T) {
	e := envtest.New(t)
	chrome := "Library/Application Support/Google/Chrome/"
	firefox := "Library/Application Support/Firefox/Profiles/abc.default/"

	tree(t, e, map[string]int{
		chrome + "Default/History":                                   4096,
		chrome + "Default/History-journal":                           4096,
		chrome + "Default/Cookies":                                   4096,
		chrome + "Default/Sessions/Session_1":                        4096,
		chrome + "Default/Bookmarks":                                 4096,
		chrome + "Default/Login Data":                                4096,
		chrome + "Profile 1/History":                                 4096,
		chrome + "Local State":                                       4096,
		firefox + "cookies.sqlite":                                   4096,
		firefox + "places.sqlite":                                    4096,
		firefox + "logins.json":                                      4096,
		firefox + "sessionstore.jsonlz4":                             4096,
		firefox + "sessionstore-backups/x.bak":                       4096,
		"Library/Application Support/Microsoft Edge/Default/History": 4096,
	})

	got := byRule(run(t, e, config.Config{}))

	assert.ElementsMatch(t, []string{"Default/History", "Default/History-journal", "Profile 1/History"},
		got["chrome-history"])
	assert.Equal(t, []string{"Default/Cookies"}, got["chrome-cookies"])
	assert.Equal(t, []string{"Default/Sessions/Session_1"}, got["chrome-sessions"])
	assert.Equal(t, []string{"Default/History"}, got["edge-history"])
	assert.Equal(t, []string{"abc.default/cookies.sqlite"}, got["firefox-cookies"])
	assert.ElementsMatch(t, []string{"abc.default/sessionstore.jsonlz4", "abc.default/sessionstore-backups"},
		got["firefox-sessions"])

	// Bookmarks, passwords and Firefox's combined history-and-bookmarks
	// database are nobody's junk.
	for rule, labels := range got {
		for _, label := range labels {
			for _, keep := range []string{"Bookmarks", "Login Data", "Local State", "places.sqlite", "logins.json"} {
				assert.NotContains(t, label, keep, rule)
			}
		}
	}
}

func TestDeveloperPatterns(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Developer/Xcode/iOS DeviceSupport/17.0 (21A329)/Symbols/x": 4096,
		"Library/Developer/Xcode/watchOS DeviceSupport/10.0/Symbols/x":      4096,
		"Library/Developer/Xcode/UserData/keep.plist":                       4096,
		"Library/Developer/Xcode/DerivedData/App-abc/Build/x":               4096,
		"Library/Caches/Google/AndroidStudio2026.1/index":                   4096,
		".npm/_cacache/content/x":                                           4096,
		".npm/_update-notifier-last-checked":                                4096,
		".cargo/registry/cache/index.crates.io/a.crate":                     4096,
		".cargo/registry/index/keep":                                        4096,
		".cargo/bin/keep":                                                   4096,
	})

	got := byRule(run(t, e, config.Config{}))

	assert.ElementsMatch(t, []string{"iOS DeviceSupport/17.0 (21A329)", "watchOS DeviceSupport/10.0"},
		got["xcode-device-support"])
	assert.Equal(t, []string{"App-abc"}, got["xcode-derived-data"])
	assert.Equal(t, []string{"AndroidStudio2026.1/index"}, got["android-studio-caches"])
	assert.Equal(t, []string{"_cacache"}, got["npm-cache"])
	assert.Equal(t, []string{"index.crates.io"}, got["cargo-registry-cache"])
}

func TestRunningApplicationsAreMarked(t *testing.T) {
	e := envtest.New(t,
		env.Proc{PID: 1, Path: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
		env.Proc{
			PID: 2, Path: "/Applications/Editor.app/Contents/MacOS/Editor",
			Name: "Editor", BundleID: "com.example.Editor",
		},
	)
	tree(t, e, map[string]int{
		"Library/Caches/Google/Chrome/Default/Cache/data":           4096,
		"Library/Application Support/Google/Chrome/Default/History": 4096,
		"Library/Caches/com.example.editor/blob":                    4096,
		"Library/Caches/Editor/blob":                                4096,
		"Library/Caches/com.example.idle/blob":                      4096,
		"Library/Caches/com.apple.helpd/blob":                       4096,
		"Library/Caches/CloudKit/blob":                              4096,
		"Library/Logs/com.apple.something/x.log":                    4096,
		"Library/Caches/pip/http/blob":                              4096,
	})

	findings := run(t, e, config.Config{})

	cache := find(t, findings, "chrome-cache", "Default")
	assert.Equal(t, "Google Chrome", cache.RunningApp)
	assert.False(t, cache.Preselected(), "a safe rule is still not selected silently while its application runs")
	assert.True(t, cache.Selectable(), "the user may decide otherwise")

	assert.Equal(t, "Google Chrome", find(t, findings, "chrome-history", "Default/History").RunningApp)

	assert.Equal(t, "Editor", find(t, findings, "user-caches", "com.example.editor").RunningApp, "by bundle identifier")
	assert.Equal(t, "Editor", find(t, findings, "user-caches", "Editor").RunningApp, "by application name")

	idle := find(t, findings, "user-caches", "com.example.idle")
	assert.Empty(t, idle.RunningApp)
	assert.True(t, idle.Preselected())

	system := find(t, findings, "user-caches", "com.apple.helpd")
	assert.Equal(t, "macOS", system.RunningApp)
	assert.False(t, system.Preselected())
	assert.NotEmpty(t, system.Note)
	assert.Equal(t, "macOS", find(t, findings, "user-caches", "CloudKit").RunningApp)

	assert.Empty(t, find(t, findings, "user-logs", "com.apple.something").RunningApp, "logs are not in use")
	assert.True(t, find(t, findings, "pip-cache", "http").Preselected())
}

type brokenProcesses struct{}

var errNoProcessList = errors.New("ps is gone")

func (brokenProcesses) Processes(context.Context) ([]env.Proc, error) {
	return nil, errNoProcessList
}

func TestWithoutAProcessListNothingOfAnApplicationIsPreselected(t *testing.T) {
	e := envtest.New(t)
	e.Procs = brokenProcesses{}

	tree(t, e, map[string]int{
		"Library/Caches/Google/Chrome/Default/Cache/data": 4096,
		"Library/Caches/com.example.app/blob":             4096,
		"Library/Caches/pip/http/blob":                    4096,
	})

	findings := run(t, e, config.Config{})

	assert.False(t, find(t, findings, "chrome-cache", "Default").Preselected())
	assert.False(t, find(t, findings, "user-caches", "com.example.app").Preselected())
	assert.True(t, find(t, findings, "pip-cache", "http").Preselected(), "pip is not an application that runs")
}

func TestConfigSwitchesRulesOffAndExcludesPaths(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Caches/Homebrew/downloads/x": 4096,
		"Library/Caches/com.example.keep/x":   4096,
		"Library/Caches/com.example.go/x":     4096,
		"Library/Caches/pip/http/keep-me":     4096,
		"Library/Caches/pip/wheels/x":         4096,
		".Trash/old":                          4096,
	})

	cfg := config.Config{
		Rules: map[string]bool{"homebrew-cache": false, "trash": false},
		Exclude: []string{
			e.HomePath("Library", "Caches", "com.example.keep"),
			e.HomePath("Library", "Caches", "pip", "http", "keep-me"),
		},
	}

	got := byRule(run(t, e, cfg))

	assert.NotContains(t, got, "homebrew-cache")
	assert.NotContains(t, got, "trash")
	assert.Equal(t, []string{"com.example.go"}, got["user-caches"],
		"a rule switched off does not hand its directory to the catch-all, and an excluded entry is not listed")
	assert.Equal(t, []string{"wheels"}, got["pip-cache"], "an entry that holds an exclusion is not listed either")
}

func TestUnreadableLocations(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Caches/com.example.open/x":        4096,
		"Library/Caches/com.example.partly/ok/x":   4096,
		"Library/Caches/com.example.partly/shut/x": 4096,
		"Library/Logs/Example/x.log":               4096,
		".Trash/old":                               4096,
	})

	shut := e.HomePath("Library", "Caches", "com.example.partly", "shut")
	logs := e.HomePath("Library", "Logs")
	trash := e.HomePath(".Trash")

	for _, dir := range []string{shut, logs, trash} {
		require.NoError(t, os.Chmod(dir, 0))

		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	}

	findings := run(t, e, config.Config{})

	assert.Equal(t, core.AccessFull, find(t, findings, "user-caches", "com.example.open").Access)

	partly := find(t, findings, "user-caches", "com.example.partly")
	assert.Equal(t, core.AccessPartial, partly.Access)
	assert.Contains(t, partly.Note, core.PermissionsHint, "permissions closed it, which Full Disk Access does not open")
	assert.True(t, partly.Selectable())
	assert.False(t, partly.Preselected(), "what cannot go whole is not selected for the user")

	for rule, dir := range map[string]string{"user-logs": logs, "trash": trash} {
		var blocked []core.Finding

		for _, f := range findings {
			if f.RuleID == rule {
				blocked = append(blocked, f)
			}
		}

		require.Len(t, blocked, 1, rule)
		assert.Equal(t, dir, blocked[0].Path)
		assert.Equal(t, core.AccessNone, blocked[0].Access)
		assert.Equal(t, core.PermissionsHint, blocked[0].Note, "closed here by its permissions (EACCES)")
		assert.False(t, blocked[0].Selectable())
		assert.False(t, blocked[0].Preselected())
	}
}

// A folder of root's that a command run with sudo left in
// ~/Library/Caches cannot be listed: it is listed as "no access", as a
// location the scan could not read is, and it cannot be selected. Not
// "partly readable", and selected, to fail in every clean.
func TestEntriesThatCannotBeListed(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Caches/com.example.closed/x": 4096,
		"Library/Logs/Closed Tool/x.log":      4096,
		"Library/Caches/com.example.open/x":   4096,
	})

	closed := []string{
		e.HomePath("Library", "Caches", "com.example.closed"),
		e.HomePath("Library", "Logs", "Closed Tool"),
	}

	for _, dir := range closed {
		require.NoError(t, os.Chmod(dir, 0))

		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	}

	findings := run(t, e, config.Config{})

	for rule, dir := range map[string]string{"user-caches": closed[0], "user-logs": closed[1]} {
		f := find(t, findings, rule, filepath.Base(dir))
		assert.Equal(t, core.AccessNone, f.Access, rule)
		assert.Equal(t, core.PermissionsHint, f.Note, rule)
		assert.False(t, f.Selectable(), rule)
		assert.False(t, f.Preselected(), rule)
	}

	assert.True(t, find(t, findings, "user-caches", "com.example.open").Preselected())
}

// Another user's folder that a command run with sudo left in a cache
// (root's, mode 755) is read in full, and what is in it cannot be
// removed for good: the entry is held, with a note that says why, and
// it is never selected for the user. In the Trash it goes along with
// the entry, in one move. fsscan's TestAnotherUsersFolderIsHeld counts
// such a folder in a real one; a test cannot make one without root.
func TestAccessOfAnEntry(t *testing.T) {
	for _, c := range []struct {
		usage    fsscan.Usage
		disposal core.Disposal
		want     core.Access
		note     string
	}{
		{fsscan.Usage{Entries: 3}, core.DisposalPermanent, core.AccessFull, ""},
		{fsscan.Usage{Entries: 3, Held: 1}, core.DisposalPermanent, core.AccessHeld, noteHeld},
		{fsscan.Usage{Entries: 3, Held: 1}, core.DisposalTrash, core.AccessFull, ""},
		{fsscan.Usage{Entries: 3, Held: 1, TopHeld: true}, core.DisposalTrash, core.AccessHeld, noteHeld},
		{fsscan.Usage{Entries: 1, TopHeld: true}, core.DisposalTrash, core.AccessHeld, noteHeld},
		{fsscan.Usage{Entries: 1, TopHeld: true}, core.DisposalPermanent, core.AccessFull, ""},
		{fsscan.Usage{Entries: 3, Locked: 1}, core.DisposalPermanent, core.AccessLocked, noteLocked},
		{fsscan.Usage{Entries: 3, Locked: 1}, core.DisposalTrash, core.AccessFull, ""},
		{fsscan.Usage{Entries: 3, Locked: 1, TopLocked: true}, core.DisposalTrash, core.AccessLocked, noteLocked},
		{fsscan.Usage{Entries: 3, Locked: 1, Held: 1}, core.DisposalPermanent, core.AccessHeld, noteHeld},
		{fsscan.Usage{Entries: 3, Denied: 2, Guarded: 1}, core.DisposalPermanent, core.AccessPartial,
			core.BothHints},
		{fsscan.Usage{Entries: 3, Held: 1, Denied: 1}, core.DisposalPermanent, core.AccessPartial,
			core.PermissionsHint},
		{fsscan.Usage{Entries: 3, Denied: 1, Guarded: 1}, core.DisposalPermanent, core.AccessPartial,
			core.FullDiskAccessHint},
	} {
		got, note := access(c.usage, c.disposal)
		assert.Equal(t, c.want, got, "%+v", c)

		if c.note == "" {
			assert.Empty(t, note)
		} else {
			assert.Contains(t, note, c.note)
		}
	}

	held := core.Finding{Risk: core.RiskSafe, Access: core.AccessHeld}
	assert.False(t, held.Preselected())
	assert.True(t, held.Selectable())
	assert.NotContains(t, noteHeld, "Full Disk Access", "Full Disk Access does not change who owns a folder")
}

// The scan with folders of another user's: a cache removed for good
// that holds one, and an entry of ~/.cache, which goes to the Trash,
// that is one itself and so cannot be moved. The scan is made to see
// the test's folders as another user's.
func TestHeldEntriesInTheScan(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Caches/com.example.sudo/cache.db": 4096,
		".cache/sudotool/blob":                     4096,
	})
	fsscantest.AsAnotherUser(t)

	findings := run(t, e, config.Config{})

	cache := find(t, findings, "user-caches", "com.example.sudo")
	assert.Equal(t, core.AccessHeld, cache.Access)
	assert.Equal(t, noteHeld, cache.Note)
	assert.False(t, cache.Preselected())

	tool := ofRule(findings, "dot-cache")
	require.Len(t, tool, 1)
	assert.Equal(t, core.AccessHeld, tool[0].Access, "to the Trash, another user's folder cannot move")
}

// Without Full Disk Access macOS closes some caches of its own
// services. They are listed as they were when they could be read: in
// use by macOS, never taken. That they cannot be read is no reason to
// ask for Full Disk Access.
func TestAClosedCacheOfAMacOSService(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	e := envtest.New(t)
	tree(t, e, map[string]int{"Library/Caches/com.apple.closedservice/x": 4096})

	dir := e.HomePath("Library", "Caches", "com.apple.closedservice")
	require.NoError(t, os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	f := find(t, run(t, e, config.Config{}), "user-caches", "com.apple.closedservice")
	assert.Equal(t, core.AccessNone, f.Access)
	assert.Equal(t, "macOS", f.RunningApp)
	assert.Equal(t, core.RiskCaution, f.Risk)
	assert.Equal(t, noteMacOSService, f.Note)
}

func TestSymbolicLinksAreNotFollowed(t *testing.T) {
	e := envtest.New(t)
	outside := filepath.Join(e.Root, "outside")

	envtest.Write(t, filepath.Join(outside, "History"), 4096)
	envtest.Write(t, filepath.Join(outside, "big"), 1<<20)

	// A profile directory that is a link, and a cache entry that is a link.
	envtest.Symlink(t, outside, e.HomePath("Library", "Application Support", "Google", "Chrome", "Linked"))
	envtest.Symlink(t, outside, e.HomePath("Library", "Caches", "linked-cache"))
	// A whole-directory rule whose directory is a link.
	envtest.Symlink(t, outside, e.HomePath("Library", "Caches", "go-build"))

	findings := run(t, e, config.Config{})

	assert.Empty(t, findings, "a link is not entered, and a link itself occupies nothing")
}

func TestHardLinksAreCountedOnceAcrossFindings(t *testing.T) {
	e := envtest.New(t)
	a := e.HomePath("Library", "Caches", "com.example.a", "blob")
	b := e.HomePath("Library", "Caches", "com.example.b", "blob")

	envtest.Write(t, a, 1<<20)
	envtest.Mkdir(t, filepath.Dir(b))
	require.NoError(t, os.Link(a, b))

	findings := run(t, e, config.Config{})

	const megabyte = 1 << 20

	var total int64
	for _, f := range findings {
		total += f.Size
	}

	assert.GreaterOrEqual(t, total, int64(megabyte))
	assert.Less(t, total, int64(2*megabyte), "the shared megabyte is counted once")
}

func TestScanStopsWhenCanceled(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{"Library/Caches/com.example.app/blob": 4096})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := scan(ctx, e, config.Config{}, func(ui.ScanEvent) {}, nil)
	require.ErrorIs(t, err, context.Canceled)
}

func TestScanReportsProgress(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Caches/com.example.a/blob": 4096,
		"Library/Caches/com.example.b/blob": 4096,
		"Library/Caches/empty.cache":        0,
	})

	var events []ui.ScanEvent

	findings, err := scan(context.Background(), e, config.Config{}, func(ev ui.ScanEvent) {
		events = append(events, ev)
	}, nil)
	require.NoError(t, err)
	require.NotEmpty(t, events)

	last := events[len(events)-1]
	assert.Equal(t, 3, last.Total)
	assert.Equal(t, 3, last.Done)

	reported := 0

	for _, ev := range events {
		if ev.Finding != nil {
			reported++
		}
	}

	assert.Equal(t, len(findings), reported)
	assert.Len(t, findings, 2, "an entry that occupies nothing is not junk")
}

// TestScanThenClean is the whole path: scan a fixture home, clean what
// is preselected through the engine, and check what is left.
func TestScanThenClean(t *testing.T) {
	e := envtest.New(t, env.Proc{
		PID: 1, Path: "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		Name: "Google Chrome", BundleID: "com.google.Chrome",
	})
	tree(t, e, map[string]int{
		"Library/Caches/com.example.app/a/b/blob":                   8192,
		"Library/Caches/Google/Chrome/Default/Cache/data":           8192,
		"Library/Caches/go-build/aa/blob":                           8192,
		"Library/Logs/Example/app.log":                              8192,
		".Trash/old.dmg":                                            8192,
		"go/pkg/mod/github.com/example/lib@v1.0.0/lib.go":           8192,
		"Library/Application Support/Google/Chrome/Default/History": 8192,
		"Documents/thesis.docx":                                     8192,
		".ssh/id_ed25519":                                           100,
		"Library/Keychains/login.keychain-db":                       8192,
		"Library/Preferences/com.example.plist":                     100,
	})

	m := New()
	rules := make(map[string]core.Rule)

	for _, r := range m.Rules(e) {
		rules[r.ID] = r
	}

	findings := run(t, e, config.Config{})

	var items []safedelete.Item

	for _, f := range findings {
		if f.Preselected() {
			items = append(items, safedelete.Item{Rule: rules[f.RuleID], Finding: f})
		}
	}

	results, err := safedelete.New(e).Execute(context.Background(), items, nil)
	require.NoError(t, err)

	for _, r := range results {
		require.NoError(t, r.Err, r.Item.Finding.Path)
		assert.Equal(t, safedelete.OutcomeRemoved, r.Outcome)
	}

	gone := []string{
		"Library/Caches/com.example.app", "Library/Caches/go-build", "Library/Logs/Example",
	}
	kept := []string{
		"Library/Caches", "Library/Logs",
		"Library/Caches/Google/Chrome/Default/Cache/data", // Chrome is running
		".Trash/old.dmg", // caution
		"go/pkg/mod/github.com/example/lib@v1.0.0/lib.go", // caution
		"Library/Application Support/Google/Chrome/Default/History",
		"Documents/thesis.docx", ".ssh/id_ed25519",
		"Library/Keychains/login.keychain-db", "Library/Preferences/com.example.plist",
	}

	for _, rel := range gone {
		assert.False(t, envtest.Exists(t, e.HomePath(filepath.FromSlash(rel))), rel)
	}

	for _, rel := range kept {
		assert.True(t, envtest.Exists(t, e.HomePath(filepath.FromSlash(rel))), rel)
	}

	// A second scan finds only what was deliberately left.
	for _, f := range run(t, e, config.Config{}) {
		assert.False(t, f.Preselected(), f.Path)
	}
}

func TestModuleIdentity(t *testing.T) {
	m := New()

	assert.Equal(t, "junk", m.Info().ID)
	assert.NotEmpty(t, m.Info().Title)
	assert.NotEmpty(t, m.Info().Description)
	assert.Len(t, m.Rules(envtest.New(t)), len(specs(envtest.New(t))))
}
