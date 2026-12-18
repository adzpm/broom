package junk

import (
	"context"
	"path/filepath"
	"slices"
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

// appSupport is ~/Library/Application Support, below the home folder.
const appSupport = "Library/Application Support/"

// chromiumProfile makes dir a Chromium profile: the two files Chromium
// writes in every one.
func chromiumProfile(t *testing.T, dir string) {
	t.Helper()

	envtest.Write(t, filepath.Join(dir, "Preferences"), 512)
	envtest.Write(t, filepath.Join(dir, "Network Persistent State"), 512)
}

// electronApp makes the data folder of an Electron application, a
// Chromium profile, below ~/Library/Application Support.
func electronApp(t *testing.T, e env.Env, name string) string {
	t.Helper()

	dir := e.HomePath("Library", "Application Support", name)
	chromiumProfile(t, dir)

	return dir
}

// fill writes a file of 4 kB into each folder of dir.
func fill(t *testing.T, dir string, folders ...string) {
	t.Helper()

	for _, f := range folders {
		envtest.Write(t, filepath.Join(dir, filepath.FromSlash(f), "data_0"), 4096)
	}
}

func electronFindings(t *testing.T, e env.Env) []core.Finding {
	t.Helper()

	var out []core.Finding

	for _, f := range run(t, e, config.Config{}) {
		if f.RuleID == ruleElectron {
			out = append(out, f)
		}
	}

	return out
}

func labels(findings []core.Finding) []string {
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		out = append(out, f.Label())
	}

	return out
}

// Every cache of the rule, in the data folder of an application, in a
// partition, and VS Code's own: listed with its size, safe, for good,
// and selected while the application is not running.
func TestElectronCachesAreListedInEveryProfile(t *testing.T) {
	e := envtest.New(t)

	slack := electronApp(t, e, "Slack")
	fill(t, slack, "Cache/Cache_Data", "Code Cache/js", "GPUCache", "DawnGraphiteCache", "DawnWebGPUCache",
		"GrShaderCache", "GraphiteDawnCache", "ShaderCache", "GPUPersistentCache/GPUCache")

	part := filepath.Join(slack, "Partitions", "workspace")
	chromiumProfile(t, part)
	fill(t, part, "Cache/Cache_Data", "Code Cache/wasm", "GPUCache")

	old := electronApp(t, e, "OldApp")
	fill(t, old, "DawnCache")

	code := electronApp(t, e, "Code")
	envtest.Write(t, filepath.Join(code, "User", "settings.json"), 100)
	fill(t, code, "CachedData/0123456789abcdef0123456789abcdef01234567", "CachedExtensionVSIXs", "Code Cache/js")

	findings := electronFindings(t, e)

	assert.ElementsMatch(t, []string{
		"Slack/Cache/Cache_Data", "Slack/Code Cache", "Slack/GPUCache", "Slack/DawnGraphiteCache",
		"Slack/DawnWebGPUCache", "Slack/GrShaderCache", "Slack/GraphiteDawnCache", "Slack/ShaderCache",
		"Slack/GPUPersistentCache",
		"Slack/Partitions/workspace/Cache/Cache_Data", "Slack/Partitions/workspace/Code Cache",
		"Slack/Partitions/workspace/GPUCache",
		"OldApp/DawnCache",
		"Code/CachedData", "Code/CachedExtensionVSIXs", "Code/Code Cache",
	}, labels(findings))

	for _, f := range findings {
		assert.Positive(t, f.Size, f.Path)
		assert.Equal(t, core.RiskSafe, f.Risk, f.Path)
		assert.Equal(t, core.DisposalPermanent, f.Disposal, f.Path)
		assert.True(t, f.Preselected(), "%s: a cache, selected as the caches in ~/Library/Caches are", f.Path)
	}
}

// What makes a folder a Chromium profile is both of Chromium's files,
// as regular files of exactly their names. A folder named Cache (or
// Code Cache, or GPUCache) in any other application's data is not
// looked at.
func TestElectronCachesNeedAChromiumProfile(t *testing.T) {
	e := envtest.New(t)
	as := e.HomePath("Library", "Application Support")

	// A launcher of games that keeps its own cache, and an application
	// with folders of Chromium's names but none of its files.
	fill(t, filepath.Join(as, "PrismLauncher"), "cache/FlamePacks", "meta")
	fill(t, filepath.Join(as, "Other"), "Cache", "Cache/Cache_Data", "Code Cache", "GPUCache", "CachedData")

	// One of the two files only.
	envtest.Write(t, filepath.Join(as, "OnlyPreferences", "Preferences"), 512)
	fill(t, filepath.Join(as, "OnlyPreferences"), "Code Cache", "GPUCache")

	envtest.Write(t, filepath.Join(as, "OnlyNetwork", "Network Persistent State"), 512)
	fill(t, filepath.Join(as, "OnlyNetwork"), "Code Cache")

	// The files as folders, as links, and in other letter case (which
	// a volume that ignores the case would find under the right names).
	fill(t, filepath.Join(as, "Folders"), "Preferences", "Network Persistent State", "Code Cache")

	envtest.Write(t, filepath.Join(as, "Elsewhere", "Preferences"), 512)
	envtest.Write(t, filepath.Join(as, "Elsewhere", "Network Persistent State"), 512)
	envtest.Symlink(t, filepath.Join(as, "Elsewhere", "Preferences"), filepath.Join(as, "Links", "Preferences"))
	envtest.Write(t, filepath.Join(as, "Links", "Network Persistent State"), 512)
	fill(t, filepath.Join(as, "Links"), "Code Cache")

	envtest.Write(t, filepath.Join(as, "Lower", "preferences"), 512)
	envtest.Write(t, filepath.Join(as, "Lower", "network persistent state"), 512)
	fill(t, filepath.Join(as, "Lower"), "Code Cache")

	// In a profile: a cache in other letter case, the HTTP cache of
	// Chromium before 2021 (a Cache folder without Cache_Data), VS
	// Code's folders without VS Code's User folder, and a partition
	// that is not a profile.
	app := electronApp(t, e, "App")
	fill(t, app, "code cache", "Cache/data_0", "CachedData/abc", "CachedExtensionVSIXs",
		"Partitions/plain/Code Cache", "Partitions/plain/Cache/Cache_Data")

	assert.Empty(t, labels(electronFindings(t, e)))
}

// Nothing of what a profile holds besides the caches is listed by the
// rule, and the engine refuses it under the rule whatever a scan would
// report: the profile itself, a partition, cookies, Local Storage,
// IndexedDB, Session Storage, the service workers and their
// CacheStorage, Crashpad's reports, the folder around Cache_Data.
func TestElectronCachesNeverTakeAProfilesOwnData(t *testing.T) {
	e := envtest.New(t)

	slack := electronApp(t, e, "Slack")
	part := filepath.Join(slack, "Partitions", "workspace")
	chromiumProfile(t, part)

	own := []string{
		"Cookies", "Cookies-journal", "Local State", "Login Data", "Bookmarks", "History", "TransportSecurity",
	}
	for _, f := range own {
		envtest.Write(t, filepath.Join(slack, f), 4096)
	}

	folders := []string{
		"Local Storage/leveldb", "IndexedDB/https_app.slack.com_0.indexeddb.leveldb", "Session Storage",
		"Service Worker/CacheStorage/abc", "Service Worker/ScriptCache", "Service Worker/Database",
		"blob_storage/x", "WebStorage/1", "Crashpad/completed", "Cache/No_Vary_Search", "User/globalStorage",
		"logs", "storage",
	}
	fill(t, slack, folders...)
	fill(t, slack, "Cache/Cache_Data", "Code Cache/js")
	fill(t, part, "Local Storage/leveldb", "IndexedDB/x", "Service Worker/CacheStorage/abc", "Code Cache/js")

	findings := electronFindings(t, e)

	allowed := append(append(append([]string{"Cache_Data"}, profileCaches[1:]...), sessionCaches...), codeCaches...)
	for _, f := range findings {
		assert.Contains(t, allowed, filepath.Base(f.Path), "the rule takes nothing but a cache: %s", f.Path)
	}

	assert.ElementsMatch(t, []string{
		"Slack/Cache/Cache_Data", "Slack/Code Cache", "Slack/Partitions/workspace/Code Cache",
	}, labels(findings))

	engine := safedelete.New(e)
	rule := ruleByID(t, e, ruleElectron)

	refused := make([]string, 0, 4+len(own)+len(folders)+6)
	refused = append(refused, slack, part, filepath.Join(slack, "Partitions"), filepath.Join(slack, "Cache"))

	for _, f := range own {
		refused = append(refused, filepath.Join(slack, f))
	}

	for _, f := range folders {
		refused = append(refused, filepath.Join(slack, strings.Split(f, "/")[0]))
	}

	refused = append(refused,
		filepath.Join(slack, "Service Worker", "CacheStorage"),
		filepath.Join(slack, "Crashpad", "completed"),
		filepath.Join(slack, "Cache", "No_Vary_Search"),
		filepath.Join(part, "Local Storage"), filepath.Join(part, "IndexedDB"),
		filepath.Join(part, "Service Worker", "CacheStorage"))

	for _, path := range refused {
		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err, path)

		f := core.Finding{Module: ModuleID, RuleID: ruleElectron, Path: path, Stamp: stamp, Disposal: core.DisposalPermanent}
		check := engine.Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0]
		require.Error(t, check.Err, path)
	}
}

// A symbolic link is never followed: not in the place of an
// application's data folder, of a cache, of the folders on the way to
// one, of Partitions or of Application Support itself. A link inside a
// cache goes with the cache as a link, and what it leads to stays.
func TestElectronCachesDoNotFollowLinks(t *testing.T) {
	e := envtest.New(t)
	as := e.HomePath("Library", "Application Support")
	outside := filepath.Join(e.Root, "outside")

	// A whole Chromium profile outside, reached by links of every kind.
	chromiumProfile(t, outside)
	fill(t, outside, "Cache/Cache_Data", "Code Cache", "GPUCache", "Partitions/p/Code Cache")
	chromiumProfile(t, filepath.Join(outside, "Partitions", "p"))
	envtest.Write(t, filepath.Join(outside, "secret.db"), 1<<20)

	envtest.Symlink(t, outside, filepath.Join(as, "Linked"))

	app := electronApp(t, e, "App")
	envtest.Symlink(t, filepath.Join(outside, "Code Cache"), filepath.Join(app, "Code Cache"))
	envtest.Symlink(t, filepath.Join(outside, "Cache"), filepath.Join(app, "Cache"))
	envtest.Symlink(t, filepath.Join(outside, "Partitions"), filepath.Join(app, "Partitions"))

	// A real cache with a link inside to a large file outside.
	fill(t, app, "GPUCache")
	envtest.Symlink(t, filepath.Join(outside, "secret.db"), filepath.Join(app, "GPUCache", "link"))

	findings := electronFindings(t, e)
	require.Equal(t, []string{"App/GPUCache"}, labels(findings))
	assert.Less(t, findings[0].Size, int64(1<<20), "what the link leads to is not counted")

	results, err := safedelete.New(e).Execute(context.Background(), itemsOf(e, findings), nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.NoError(t, results[0].Err)

	assert.False(t, envtest.Exists(t, filepath.Join(app, "GPUCache")))
	assert.True(t, envtest.Exists(t, filepath.Join(outside, "secret.db")), "the link went, not what it led to")
	assert.True(t, envtest.Exists(t, filepath.Join(outside, "Code Cache")))
	assert.True(t, envtest.Exists(t, filepath.Join(outside, "Cache", "Cache_Data")))
	assert.True(t, envtest.Exists(t, filepath.Join(app, "Preferences")), "the profile stays")

	// Application Support itself a link: nothing is looked at.
	e2 := envtest.New(t)
	other := filepath.Join(e2.Root, "support")
	chromiumProfile(t, filepath.Join(other, "App"))
	fill(t, filepath.Join(other, "App"), "Code Cache")
	envtest.Mkdir(t, e2.HomePath("Library"))
	envtest.Symlink(t, other, e2.HomePath("Library", "Application Support"))

	assert.Empty(t, electronFindings(t, e2))
}

// A cache of an application that runs follows the rule of the caches in
// ~/Library/Caches: listed, marked with the application, not selected,
// and the user may still select it. The application is known by the
// name of its data folder, which Electron gives the application's name;
// letter case aside. Without a list of processes nothing is selected.
func TestElectronCachesOfARunningApplication(t *testing.T) {
	e := envtest.New(t,
		env.Proc{
			PID: 1, Path: "/Applications/Slack.app/Contents/MacOS/Slack",
			Name: "Slack", BundleID: "com.tinyspeck.slackmacgap",
		},
		env.Proc{
			PID: 2, Path: "/Applications/Discord.app/Contents/MacOS/Discord",
			Name: "Discord", BundleID: "com.hnc.Discord",
		},
	)

	for _, name := range []string{"Slack", "discord", "Code"} {
		fill(t, electronApp(t, e, name), "Code Cache/js")
	}

	part := filepath.Join(e.HomePath("Library", "Application Support", "Slack"), "Partitions", "p")
	chromiumProfile(t, part)
	fill(t, part, "GPUCache")

	findings := electronFindings(t, e)

	for label, app := range map[string]string{
		"Slack/Code Cache": "Slack", "discord/Code Cache": "Discord", "Slack/Partitions/p/GPUCache": "Slack",
	} {
		f := find(t, findings, ruleElectron, label)
		assert.Equal(t, app, f.RunningApp, label)
		assert.False(t, f.Preselected(), label)
		assert.True(t, f.Selectable(), label)
	}

	idle := find(t, findings, ruleElectron, "Code/Code Cache")
	assert.Empty(t, idle.RunningApp)
	assert.True(t, idle.Preselected())

	// The flow asks again before its confirmation, by the same name.
	rule := ruleByID(t, e, ruleElectron)
	assert.Equal(t, "Slack", rule.OwnerName(filepath.Join(part, "GPUCache")))
	assert.Equal(t, "Code", rule.OwnerName(idle.Path))

	blind := envtest.New(t)
	blind.Procs = brokenProcesses{}
	fill(t, electronApp(t, blind, "Code"), "Code Cache/js")

	f := find(t, electronFindings(t, blind), ruleElectron, "Code/Code Cache")
	assert.False(t, f.Preselected(), "without the list of processes, it may be running")
}

// The data folders of the browsers broom knows are their rules' own:
// the generic rule leaves them alone, even where one would look like
// an application's profile. Another Chromium browser keeps its profile
// in its data folder (Opera) and is treated as any application.
func TestElectronCachesLeaveTheBrowsersToTheirRules(t *testing.T) {
	e := envtest.New(t)

	browsers := []string{"Google/Chrome/Default", "Microsoft Edge", "Microsoft Edge/Default", "Vivaldi", "Chromium"}
	for _, dir := range browsers {
		p := e.HomePath(filepath.FromSlash(appSupport + dir))
		chromiumProfile(t, p)
		fill(t, p, "Code Cache", "GPUCache", "GrShaderCache")
	}

	opera := electronApp(t, e, "com.operasoftware.Opera")
	fill(t, opera, "GPUCache")

	assert.Equal(t, []string{"com.operasoftware.Opera/GPUCache"}, labels(electronFindings(t, e)))
}

// Every cache the rule finds is one its rule declares to the engine:
// the engine plans the removal of each.
func TestElectronCachesAreDeclaredToTheEngine(t *testing.T) {
	e := envtest.New(t)

	app := electronApp(t, e, "App")
	envtest.Mkdir(t, filepath.Join(app, "User"))
	fill(t, app, append(append(slices.Clone(profileCaches), sessionCaches...), codeCaches...)...)

	part := filepath.Join(app, "Partitions", "p")
	chromiumProfile(t, part)
	fill(t, part, profileCaches...)

	findings := electronFindings(t, e)
	require.Len(t, findings, len(profileCaches)*2+len(sessionCaches)+len(codeCaches))

	for _, check := range safedelete.New(e).Plan(itemsOf(e, findings)) {
		assert.NoError(t, check.Err, check.Item.Finding.Path)
	}
}
