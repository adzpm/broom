package junk

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// withVars gives an environment the variables of a session.
func withVars(e env.Env, vars map[string]string) env.Env {
	e.Vars = func(name string) string { return vars[name] }

	return e
}

// ofRule returns the findings of one rule.
func ofRule(findings []core.Finding, id string) []core.Finding {
	var out []core.Finding

	for _, f := range findings {
		if f.RuleID == id {
			out = append(out, f)
		}
	}

	return out
}

// items makes engine items of findings, under the rules of a scan of e.
func items(t *testing.T, e env.Env, findings ...core.Finding) []safedelete.Item {
	t.Helper()

	out := make([]safedelete.Item, 0, len(findings))
	for _, f := range findings {
		out = append(out, safedelete.Item{Rule: ruleByID(t, e, f.RuleID), Finding: f})
	}

	return out
}

// clean executes what the engine accepts of the items, as the flow does.
func clean(t *testing.T, e env.Env, in []safedelete.Item) []safedelete.Result {
	t.Helper()

	var going []safedelete.Item

	for _, c := range safedelete.New(e).Plan(in) {
		if c.Err == nil {
			going = append(going, c.Item)
		}
	}

	results, err := safedelete.New(e).Execute(context.Background(), going, nil)
	require.NoError(t, err)

	return results
}

func TestSafariHistoryAndCookiesTakeExactlyTheirFiles(t *testing.T) {
	e := envtest.New(t)
	safari := "Library/Safari/"
	container := "Library/Containers/com.apple.Safari/Data/Library/"

	tree(t, e, map[string]int{
		safari + "History.db":                            4096,
		safari + "History.db-wal":                        4096,
		safari + "History.db-shm":                        4096,
		safari + "History.db-lock":                       4096,
		safari + "Bookmarks.plist":                       4096,
		safari + "ReadingListArchives/x/page.webarchive": 4096,
		safari + "CloudHistoryRemoteConfiguration.plist": 4096,
		safari + "Extensions/x.safariextz":               4096,
		safari + "LastSession.plist":                     4096,
		// The databases that live next to the history (this Mac has
		// each): nothing of them is the history.
		safari + "PerSitePreferences.db":            4096,
		safari + "AutoFillCorrections.db":           4096,
		safari + "CloudAutoFillCorrections.db":      4096,
		safari + "History.db.bak":                   4096,
		safari + "Profiles/p1/History.db":           4096,
		container + "Safari/CloudTabs.db":           4096,
		container + "Cookies/Cookies.binarycookies": 4096,
		container + "Cookies/other.binarycookies":   4096,
		container + "Safari/SafariTabs.db":          4096,
		"Library/Cookies/Cookies.binarycookies":     4096,
	})

	got := byRule(run(t, e, config.Config{}))

	assert.ElementsMatch(t, []string{"History.db", "History.db-wal", "History.db-shm", "History.db-lock"},
		got["safari-history"])
	assert.Equal(t, []string{"Cookies.binarycookies"}, got["safari-cookies"])

	// The engine is told the exact names, no pattern.
	for id, want := range map[string][]core.Root{
		"safari-history": {{
			Path:    e.HomePath("Library", "Safari"),
			Entries: []string{"History.db", "History.db-wal", "History.db-shm", "History.db-lock"},
		}},
		"safari-cookies": {{
			Path:    e.HomePath("Library", "Containers", "com.apple.Safari", "Data", "Library", "Cookies"),
			Entries: []string{"Cookies.binarycookies"},
		}},
	} {
		assert.Equal(t, want, ruleByID(t, e, id).Roots, id)
	}

	for id, rule := range map[string]core.Rule{
		"safari-history": ruleByID(t, e, "safari-history"), "safari-cookies": ruleByID(t, e, "safari-cookies"),
	} {
		assert.Equal(t, core.RiskCaution, rule.Risk, id)
		assert.Equal(t, core.DisposalPermanent, rule.Disposal, id, "as the history and cookies of Chrome")
	}

	// The engine refuses whatever else is in those folders, whatever a
	// scan reports.
	engine := safedelete.New(e)

	for path, rule := range map[string]string{
		e.HomePath(safari, "Bookmarks.plist"):                   "safari-history",
		e.HomePath(safari, "PerSitePreferences.db"):             "safari-history",
		e.HomePath(safari, "AutoFillCorrections.db"):            "safari-history",
		e.HomePath(safari, "History.db.bak"):                    "safari-history",
		e.HomePath(container, "Cookies", "other.binarycookies"): "safari-cookies",
	} {
		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err)

		f := core.Finding{Module: ModuleID, RuleID: rule, Path: path, Stamp: stamp, Disposal: core.DisposalPermanent}
		check := engine.Plan([]safedelete.Item{{Rule: ruleByID(t, e, rule), Finding: f}})[0]
		require.ErrorIs(t, check.Err, safedelete.ErrNotDeclared, rule)
	}
}

// In use is Safari itself, or a process that holds the file open: not
// a helper that lives inside Safari.app and runs while Safari is
// closed (SafariLinkExtension, always running on macOS 27).
func TestSafariInUse(t *testing.T) {
	const (
		safariApp = "/System/Volumes/Preboot/Cryptexes/App/System/Applications/Safari.app"
		extension = safariApp + "/Contents/Extensions/SafariLinkExtension.appex/Contents/MacOS/SafariLinkExtension"
		finder    = "/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder"
	)

	history := "Library/Safari/History.db"
	cookies := "Library/Containers/com.apple.Safari/Data/Library/Cookies/Cookies.binarycookies"

	for name, tc := range map[string]struct {
		procs  []env.Proc
		open   map[string]string // file below home -> process holding it
		failed bool
		want   map[string]string // file below home -> in use by
	}{
		"closed, its helpers running": {
			procs: []env.Proc{
				{PID: 1, Name: "Finder", BundleID: "com.apple.finder", Path: finder},
				{PID: 2, Path: extension},
				{PID: 3, Path: "/System/Cryptexes/App/usr/libexec/SafariBookmarksSyncAgent"},
			},
			want: map[string]string{history: "", cookies: ""},
		},
		"Safari running": {
			procs: []env.Proc{
				{PID: 1, Name: "Finder", BundleID: "com.apple.finder", Path: finder},
				{PID: 4, Path: safariApp + "/Contents/MacOS/Safari"},
			},
			want: map[string]string{history: "Safari", cookies: "Safari"},
		},
		"Safari known by its identifier": {
			procs: []env.Proc{{PID: 4, Name: "Safari", BundleID: "com.apple.Safari", Path: "/x/Safari"}},
			want:  map[string]string{history: "Safari", cookies: "Safari"},
		},
		"closed, an agent holds the history open": {
			procs: []env.Proc{{PID: 1, Name: "Finder", BundleID: "com.apple.finder", Path: finder}},
			open:  map[string]string{history: "SafariHistorySyncAgent"},
			want:  map[string]string{history: "SafariHistorySyncAgent", cookies: ""},
		},
		"nobody can tell who holds them": {
			procs:  []env.Proc{{PID: 1, Name: "Finder", BundleID: "com.apple.finder", Path: finder}},
			failed: true,
			want: map[string]string{
				history: "an application that may be running", cookies: "an application that may be running",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t, tc.procs...)
			tree(t, e, map[string]int{history: 4096, cookies: 4096})
			fakeHolders(t, e, tc.open, tc.failed)

			for _, f := range run(t, e, config.Config{}) {
				rel, _ := filepath.Rel(e.Home, f.Path)
				if want, ok := tc.want[rel]; ok {
					assert.Equal(t, want, f.RunningApp, rel)
					assert.False(t, f.Preselected())
				}
			}

			// Right before a file goes, the same is asked again.
			for rel, want := range tc.want {
				f := core.Finding{Path: e.HomePath(rel)}
				err := notOpen(e)(context.Background(), f)

				if want == "" {
					assert.NoError(t, err, rel)
				} else {
					assert.Error(t, err, rel)
				}
			}
		})
	}

	// Nothing else is matched more narrowly than before: the cache rule
	// still holds back for anything that runs from Safari.app.
	e := envtest.New(t, env.Proc{PID: 2, Path: extension})
	tree(t, e, map[string]int{"Library/Caches/com.apple.Safari/WebKitCache/x": 4096})
	assert.Equal(t, "Safari", find(t, run(t, e, config.Config{}), "safari-cache", "WebKitCache").RunningApp)
}

// fakeHolders stands in for lsof: open maps files below the home folder
// to the process that holds each; failed makes it fail.
func fakeHolders(t *testing.T, e env.Env, open map[string]string, failed bool) {
	t.Helper()

	before := holdersFor

	t.Cleanup(func() { holdersFor = before })

	holdersFor = func(env.Env) holders {
		return func(_ context.Context, paths []string) (map[string]string, error) {
			if failed {
				return nil, errNoOpenFiles
			}

			out := make(map[string]string)

			for _, p := range paths {
				rel, _ := filepath.Rel(e.Home, p)
				if name, ok := open[rel]; ok {
					out[p] = name
				}
			}

			return out, nil
		}
	}
}

// Without Full Disk Access macOS refuses to list ~/Library/Safari: the
// rule shows the folder as "no access", as it does the Safari cache.
func TestSafariWithoutFullDiskAccess(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder without permissions")
	}

	e := envtest.New(t)
	tree(t, e, map[string]int{"Library/Safari/History.db": 4096})

	dir := e.HomePath("Library", "Safari")
	require.NoError(t, os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	found := ofRule(run(t, e, config.Config{}), "safari-history")
	require.Len(t, found, 1)
	assert.Equal(t, core.AccessNone, found[0].Access)
	// Closed here by its permissions, the test's stand-in: privacy
	// protection refuses with EPERM, and gets the Full Disk Access hint.
	assert.Equal(t, core.PermissionsHint, found[0].Note)
	assert.False(t, found[0].Selectable())
}

func TestDeviceFirmware(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/iTunes/iPhone Software Updates/iPhone15,2_18.1_22B83_Restore.ipsw": 64 * 1024,
		"Library/iTunes/iPad Software Updates/iPad13,1_18.1_22B83_Restore.ipsw":     64 * 1024,
		"Library/iTunes/iPhone Software Updates/notes.txt":                          4096,
		"Library/Group Containers/K36BKF7T3D.group.com.apple.configurator/Library/Caches/Firmware/" +
			"UniversalMac_15.1_24B83_Restore.ipsw": 64 * 1024,
		// What else Configurator keeps there is not a software image.
		"Library/Group Containers/K36BKF7T3D.group.com.apple.configurator/Library/Caches/Firmware/" +
			"Firmware.plist": 4096,
		"Library/Group Containers/K36BKF7T3D.group.com.apple.configurator/Library/Caches/Firmware/" +
			"partial/download.part": 4096,
	})

	found := ofRule(run(t, e, config.Config{}), ruleFirmware)
	require.Len(t, found, 3)

	for _, f := range found {
		assert.True(t, strings.HasSuffix(f.Path, ".ipsw"), f.Path)
		assert.True(t, f.Preselected(), "downloaded again when needed: %s", f.Path)
		assert.Equal(t, core.DisposalPermanent, f.Disposal)
	}

	// And the engine is told *.ipsw, nothing wider, in each folder.
	for _, root := range ruleByID(t, e, ruleFirmware).Roots {
		assert.Equal(t, []string{"*.ipsw"}, root.Entries, root.Path)
	}
}

// installerApp writes an application into /Applications with the
// bundle identifier Apple's installer of macOS Sequoia has.
func installerApp(t *testing.T, e env.Env, name string) string {
	t.Helper()

	return bundleApp(t, e, name, "com.apple.InstallAssistant.macOSSequoia")
}

func bundleApp(t *testing.T, e env.Env, name, id string) string {
	t.Helper()

	app := e.SysPath("Applications", name)
	envtest.Write(t, filepath.Join(app, "Contents", "SharedSupport", "SharedSupport.dmg"), 256*1024)
	envtest.Write(t, filepath.Join(app, "Contents", "MacOS", "InstallAssistant"), 4096)
	require.NoError(t, os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(
		`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>`+
			`<key>CFBundleIdentifier</key><string>`+id+`</string></dict></plist>`), 0o644))

	return app
}

// A macOS installer is Apple's by its bundle identifier, not by its
// name: an application of another bundle identifier, one without an
// Info.plist, a plain file and a link that carry the name are not
// listed.
func TestInstallersAreKnownByTheirIdentifier(t *testing.T) {
	e := envtest.New(t, env.Proc{PID: 9, Path: "/Volumes/USB/Install macOS Sequoia.app/Contents/Resources/startosinstall"})

	sequoia := installerApp(t, e, "Install macOS Sequoia.app")
	bundleApp(t, e, "Install macOS Helper Tool.app", "com.example.helper")
	bundleApp(t, e, "Install macOS Fake.app", "com.apple.InstallAssistant.")
	envtest.Write(t, e.SysPath("Applications", "Install macOS NoInfo.app", "Contents", "MacOS", "x"), 4096)
	envtest.Write(t, e.SysPath("Applications", "Install macOS File.app"), 8192)
	envtest.Write(t, e.HomePath("Documents", "big.bin"), 256*1024)
	envtest.Symlink(t, sequoia, e.SysPath("Applications", "Install macOS Link.app"))

	found := ofRule(run(t, e, config.Config{}), ruleInstallers)
	require.Len(t, found, 1)
	assert.Equal(t, sequoia, found[0].Path)
	assert.NotEmpty(t, found[0].RunningApp, "a copy of the same name runs from another volume")

	// The guard asks again: a bundle that is no longer Apple's stays.
	stamp, err := safedelete.Stamp(sequoia)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(sequoia, "Contents", "Info.plist"), []byte("not a plist"), 0o644))

	ge := envtest.New(t)
	err = installerGuard(ge)(context.Background(), core.Finding{Path: sequoia, Stamp: stamp})
	require.ErrorIs(t, err, errNotInstaller)
}

func TestMacOSInstallers(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	app := installerApp(t, e, "Install macOS Sequoia.app")
	envtest.Write(t, e.SysPath("Applications", "Editor.app", "Contents", "MacOS", "editor"), 4096)

	found := ofRule(run(t, e, config.Config{}), ruleInstallers)
	require.Len(t, found, 1, "only installers, never another application")

	f := found[0]
	assert.Equal(t, app, f.Path)
	assert.Positive(t, f.Size)
	assert.False(t, f.Preselected(), "never selected for the user")
	assert.Equal(t, core.DisposalTrash, f.Disposal)
	assert.Empty(t, f.Stays)

	results := clean(t, e, items(t, e, f))
	require.Len(t, results, 1)
	assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome)
	assert.NoDirExists(t, app)
	assert.DirExists(t, filepath.Join(e.TrashDir(), "Install macOS Sequoia.app"))
}

// An installer that runs is never touched: InstallAssistant itself,
// or startosinstall from inside the bundle. The scan marks it, and
// the guard asks again right before the move.
func TestRunningInstallerIsNeverTouched(t *testing.T) {
	for name, proc := range map[string]env.Proc{
		"the application": {
			PID: 4, Path: "/Applications/Install macOS Sequoia.app/Contents/MacOS/InstallAssistant",
			BundleID: "com.apple.InstallAssistant.macOSSequoia",
		},
		"a tool inside": {PID: 5, Path: "/Applications/Install macOS Sequoia.app/Contents/Resources/startosinstall"},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t, proc)
			envtest.Mkdir(t, e.TrashDir())
			app := installerApp(t, e, "Install macOS Sequoia.app")

			found := ofRule(run(t, e, config.Config{}), ruleInstallers)
			require.Len(t, found, 1)
			assert.NotEmpty(t, found[0].RunningApp)
			assert.False(t, found[0].Preselected())

			// Even when it is taken anyway (--include-running), the guard
			// holds it back.
			results := clean(t, e, items(t, e, found[0]))
			require.Len(t, results, 1)
			require.ErrorIs(t, results[0].Err, safedelete.ErrGuard)
			assert.DirExists(t, app)
		})
	}
}

// An installer the user may not move (root's, as the App Store and
// softwareupdate leave it) is listed with the way through Finder.
func TestInstallerThatNeedsAdministratorRights(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may move anything")
	}

	e := envtest.New(t)
	app := installerApp(t, e, "Install macOS Ventura.app")

	require.NoError(t, os.Chmod(app, 0o555))
	t.Cleanup(func() { _ = os.Chmod(app, 0o755) })

	found := ofRule(run(t, e, config.Config{}), ruleInstallers)
	require.Len(t, found, 1)
	assert.Equal(t, "needs admin rights", found[0].Stays)
	assert.Contains(t, found[0].Note, "Finder can move it to the Trash")

	check := safedelete.New(e).Plan(items(t, e, found[0]))[0]
	require.ErrorIs(t, check.Err, safedelete.ErrNotMovable, "and the engine refuses it whatever is asked")
}

func TestDotCacheHoldsEverythingBack(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		".cache/uv/archive-v0/x":             64 * 1024,
		".cache/pre-commit/repo/x":           64 * 1024,
		".cache/p10k-dump.zsh":               4096,
		".cache/huggingface/token":           64,
		".cache/huggingface/hub/version.txt": 64,
		".cache/lm-studio/models/a/b/m.gguf": 4096,
	})
	writeTag(t, e.HomePath(".cache", "uv"), cacheTagSignature+"\n# This file is a cache directory tag created by uv.\n")

	found := ofRule(run(t, e, config.Config{}), "dot-cache")
	labels := make([]string, 0, len(found))

	for _, f := range found {
		labels = append(labels, f.Label())

		assert.Equal(t, core.RiskCaution, f.Risk, "%s is held back for the user", f.Label())
		assert.False(t, f.Preselected())
		assert.Equal(t, core.DisposalTrash, f.Disposal)
		assert.Contains(t, f.Note, "check it before selecting it")
	}

	assert.ElementsMatch(t, []string{"uv", "pre-commit", "p10k-dump.zsh"}, labels,
		"the hub's token and the models of LM Studio are never in this list")
	assert.Contains(t, find(t, found, "dot-cache", "uv").Note, noteTagged)
	assert.NotContains(t, find(t, found, "dot-cache", "pre-commit").Note, noteTagged)
}

func writeTag(t *testing.T, dir, content string) {
	t.Helper()

	envtest.Mkdir(t, dir)
	require.NoError(t, os.WriteFile(filepath.Join(dir, cacheTag), []byte(content), 0o644))
}

// A tag is recognized by a look at the file, never by reading it: a
// regular file of the least size a tag has. It is a hint in the note,
// and never selects a folder.
func TestCacheDirTagIsAHintOnly(t *testing.T) {
	e := envtest.New(t)
	caches := e.HomePath("Library", "Caches")
	valid := cacheTagSignature + "\n"

	tree(t, e, map[string]int{
		"Library/Caches/restic/data/x":     4096,
		"Library/Caches/linked/data/x":     4096,
		"Library/Caches/short/data/x":      4096,
		"Library/Caches/huge/data/x":       4096,
		"Library/Caches/other-sig/data/x":  4096,
		"Library/Caches/com.example.app/x": 4096,
		"elsewhere/CACHEDIR.TAG":           0,
	})
	writeTag(t, filepath.Join(caches, "restic"), valid)
	writeTag(t, filepath.Join(caches, "short"), "Signature: 8a47")
	writeTag(t, filepath.Join(caches, "huge"), valid+strings.Repeat("x", 1<<20))
	writeTag(t, filepath.Join(caches, "other-sig"), "Signature: 00000000000000000000000000000000\n")
	writeTag(t, filepath.Join(caches, "com.example.app"), valid)
	require.NoError(t, os.WriteFile(e.HomePath("elsewhere", cacheTag), []byte(valid), 0o644))
	envtest.Symlink(t, e.HomePath("elsewhere", cacheTag), filepath.Join(caches, "linked", cacheTag))

	// Access times of the tags are left as they are: nothing opens them.
	old := time.Date(2019, time.January, 1, 12, 0, 0, 0, time.UTC)
	for _, dir := range []string{"restic", "huge", "other-sig"} {
		require.NoError(t, os.Chtimes(filepath.Join(caches, dir, cacheTag), old, old))
	}

	found := ofRule(run(t, e, config.Config{}), "user-caches")

	hinted := map[string]bool{}
	for _, f := range found {
		hinted[f.Label()] = strings.Contains(f.Note, noteTagged)
	}

	assert.Equal(t, map[string]bool{
		"restic": true, "huge": true, "other-sig": true, // a file of a tag's size: not read, so not judged
		"linked": false, "short": false,
		"com.example.app": false, // preselected by its name; the tag adds nothing
	}, hinted)

	for _, f := range found {
		if f.Label() != "com.example.app" {
			assert.False(t, f.Preselected(), "a tag never selects: %s", f.Label())
			assert.Equal(t, core.RiskCaution, f.Risk)
		}
	}

	for _, dir := range []string{"restic", "huge", "other-sig"} {
		var st unix.Stat_t
		require.NoError(t, unix.Stat(filepath.Join(caches, dir, cacheTag), &st))
		assert.Equal(t, old, time.Unix(st.Atim.Unix()).UTC(), dir)
	}
}

func TestHuggingFaceModelIsOneEntryAndLinksStayLinks(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	hub := e.HomePath(".cache", "huggingface", "hub")
	model := filepath.Join(hub, "models--mlx-community--Llama-3.2-1B")
	blob := filepath.Join(model, "blobs", "0123abcd")
	envtest.Write(t, blob, 256*1024)
	envtest.Symlink(t, "../../blobs/0123abcd", filepath.Join(model, "snapshots", "rev1", "model.safetensors"))

	// A link that leads out of the model, to a file of the user.
	outside := e.HomePath("Documents", "weights.bin")
	envtest.Write(t, outside, 512*1024)
	envtest.Symlink(t, outside, filepath.Join(model, "snapshots", "rev1", "extra.bin"))
	envtest.Write(t, e.HomePath(".cache", "huggingface", "token"), 40)

	// What else the hub keeps is not a model.
	envtest.Write(t, filepath.Join(hub, "datasets--org--data", "blobs", "x"), 4096)
	envtest.Write(t, filepath.Join(hub, "spaces--org--space", "blobs", "x"), 4096)
	envtest.Write(t, filepath.Join(hub, ".locks", "models--org--m", "x.lock"), 0)
	envtest.Write(t, filepath.Join(hub, "version.txt"), 1)

	found := ofRule(run(t, e, config.Config{}), ruleHuggingFace)
	require.Len(t, found, 1)
	assert.Equal(t, []string{"models--*"}, ruleByID(t, e, ruleHuggingFace).Roots[0].Entries)

	f := found[0]
	assert.Equal(t, model, f.Path)
	assert.Equal(t, "models--mlx-community--Llama-3.2-1B", f.Label())
	assert.Less(t, f.Size, int64(512*1024), "what a link leads to is not measured")
	assert.False(t, f.Preselected())

	results := clean(t, e, items(t, e, f))
	require.Len(t, results, 1)
	assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome)

	assert.FileExists(t, outside, "a link is moved, never followed")
	assert.FileExists(t, e.HomePath(".cache", "huggingface", "token"))

	link, err := os.Readlink(filepath.Join(e.TrashDir(), filepath.Base(model), "snapshots", "rev1", "model.safetensors"))
	require.NoError(t, err)
	assert.Equal(t, "../../blobs/0123abcd", link, "the model in the Trash is whole")
}

func TestLMStudioAndGPT4AllModels(t *testing.T) {
	e := envtest.New(t, env.Proc{PID: 8, Path: "/Applications/LM Studio.app/Contents/MacOS/LM Studio"})
	tree(t, e, map[string]int{
		".lmstudio/models/lmstudio-community/Qwen3-8B-GGUF/Qwen3-8B-Q4_K_M.gguf":  256 * 1024,
		".cache/lm-studio/models/TheBloke/Mistral-7B-GGUF/mistral-7b.Q4_K_M.gguf": 256 * 1024,
		"Library/Application Support/nomic.ai/GPT4All/Meta-Llama-3-8B.Q4_0.gguf":  256 * 1024,
		"Library/Application Support/nomic.ai/GPT4All/localdocs_v2.db":            4096,
	})

	found := run(t, e, config.Config{})
	got := byRule(found)

	assert.ElementsMatch(t, []string{"lmstudio-community/Qwen3-8B-GGUF", "TheBloke/Mistral-7B-GGUF"}, got[ruleLMStudio])
	assert.Equal(t, []string{"Meta-Llama-3-8B.Q4_0.gguf"}, got[ruleGPT4All], "its own files stay")

	for _, f := range ofRule(found, ruleLMStudio) {
		assert.Equal(t, "LM Studio", f.RunningApp)
	}
}

func TestModelsNoteWhenTheyWereLastRead(t *testing.T) {
	e := envtest.New(t)
	file := e.HomePath(".lmstudio", "models", "a", "b", "m.gguf")
	envtest.Write(t, file, 64*1024)

	// Noon in the time zone of the test: the date is the local one.
	read := time.Date(2026, time.March, 4, 12, 0, 0, 0, time.Local) //nolint:gosmopolitan // the user's date
	require.NoError(t, os.Chtimes(file, read, read))

	found := ofRule(run(t, e, config.Config{}), ruleLMStudio)
	require.Len(t, found, 1)
	assert.Contains(t, found[0].Note, "Its files were last read on 2026-03-04.")
}

// ollamaStore writes a folder of Ollama as the two layouts keep it: a
// model of an older release in manifests/, one of 0.40 in
// manifests-v2/ as a link to its manifest blob, and the layers.
func ollamaStore(t *testing.T, dir string) {
	t.Helper()

	envtest.Write(t, filepath.Join(dir, "blobs", "sha256-"+strings.Repeat("a", 64)), 512*1024)
	envtest.Write(t, filepath.Join(dir, "blobs", "sha256-"+strings.Repeat("b", 64)), 4096)
	envtest.Write(t, filepath.Join(dir, "manifests", "registry.ollama.ai", "library", "llama3", "latest"), 400)
	envtest.Write(t, filepath.Join(dir, "manifests", "registry.ollama.ai", "library", "llama3", "8b"), 400)
	envtest.Symlink(t, "../../../../blobs/sha256-"+strings.Repeat("b", 64),
		filepath.Join(dir, "manifests-v2", "ollama.com", "library", "gemma4", "latest"))
	// The same model in both trees, as an upgrade leaves it: one model.
	envtest.Symlink(t, "../../../../blobs/sha256-"+strings.Repeat("b", 64),
		filepath.Join(dir, "manifests-v2", "ollama.com", "library", "llama3", "latest"))
}

// Ollama's folder is one entry, listed only: its size, the number of
// models its folders name (both layouts, a model in both once, a
// .DS_Store none), and how to remove one with Ollama itself. Nothing
// in it is opened, nothing is declared to the engine, nothing can be
// taken by any route.
func TestOllamaIsListedOnly(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	store := e.HomePath(".ollama", "models")
	ollamaStore(t, store)
	envtest.Write(t, filepath.Join(store, "manifests", "registry.ollama.ai", "library", ".DS_Store"), 6148)
	envtest.Write(t, filepath.Join(store, "manifests", "registry.ollama.ai", "library", "llama3", ".DS_Store"), 6148)

	// The access times of the files say whether anything was opened.
	old := time.Date(2019, time.January, 1, 12, 0, 0, 0, time.UTC)
	manifest := filepath.Join(store, "manifests", "registry.ollama.ai", "library", "llama3", "latest")
	blob := filepath.Join(store, "blobs", "sha256-"+strings.Repeat("b", 64))

	for _, p := range []string{manifest, blob} {
		require.NoError(t, os.Chtimes(p, old, old))
	}

	found := ofRule(run(t, e, config.Config{}), ruleOllama)
	require.Len(t, found, 1)

	f := found[0]
	assert.Equal(t, store, f.Path)
	assert.Equal(t, stayListed, f.Stays)
	assert.Greater(t, f.Size, int64(512*1024), "the size of the whole folder")
	assert.Contains(t, f.Note, "name 3 models here", "llama3:latest, llama3:8b and gemma4:latest")
	assert.Contains(t, f.Note, "ollama rm <model>")
	assert.False(t, f.Selectable() && f.Stays == "")

	for _, p := range []string{manifest, blob} {
		var st unix.Stat_t
		require.NoError(t, unix.Lstat(p, &st))
		assert.Equal(t, old, time.Unix(st.Atim.Unix()).UTC(), "nothing is opened: %s", p)
	}

	rule := ruleByID(t, e, ruleOllama)
	assert.Empty(t, rule.Roots, "nothing is declared to the engine")
	assert.Contains(t, Module{}.PathRules(), ruleOllama, "naming the rule takes nothing")

	check := safedelete.New(e).Plan(items(t, e, f))[0]
	require.Error(t, check.Err, "and the engine refuses it whatever is asked")
	assert.DirExists(t, store)
}

// A folder of Ollama in a layout broom does not know (no blobs/, or no
// tree of names) is still shown, with its size, and says so.
func TestOllamaInALayoutNotKnown(t *testing.T) {
	for name, files := range map[string][]string{
		"no blobs":         {"manifests/registry.ollama.ai/library/x/latest"},
		"no tree of names": {"blobs/sha256-" + strings.Repeat("a", 64)},
		"something else":   {"models.db"},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			for _, rel := range files {
				envtest.Write(t, e.HomePath(".ollama", "models", filepath.FromSlash(rel)), 64*1024)
			}

			found := ofRule(run(t, e, config.Config{}), ruleOllama)
			require.Len(t, found, 1)
			assert.Equal(t, stayListed, found[0].Stays)
			assert.Positive(t, found[0].Size)
			assert.Equal(t, noteOllamaOther, found[0].Note)
		})
	}
}

// A folder of Ollama that is a link (moved to another disk and linked
// back) is not followed.
func TestOllamaThroughALinkIsNotFollowed(t *testing.T) {
	e := envtest.New(t)
	elsewhere := filepath.Join(e.Root, "Volumes", "External", "models")
	ollamaStore(t, elsewhere)
	envtest.Symlink(t, elsewhere, e.HomePath(".ollama", "models"))

	assert.Empty(t, ofRule(run(t, e, config.Config{}), ruleOllama))
}

// unscannedRows returns the rows that say a place was not scanned, and
// the other findings of the rule.
func unscannedRows(findings []core.Finding, rule string) ([]core.Finding, []core.Finding) {
	var rows, listed []core.Finding

	for _, f := range ofRule(findings, rule) {
		if f.Stays == notScanned {
			rows = append(rows, f)
		} else {
			listed = append(listed, f)
		}
	}

	return rows, listed
}

// scanWarned scans the way the command line does: what is not scanned
// is a warning, not a row.
func scanWarned(t *testing.T, e env.Env) ([]core.Finding, []string) {
	t.Helper()

	var warnings []string

	findings, err := scan(context.Background(), e, config.Config{}, func(ui.ScanEvent) {},
		func(text string) { warnings = append(warnings, text) })
	require.NoError(t, err)

	return findings, warnings
}

// A folder an environment variable names is looked at only where
// place allows. Otherwise: no root declared, nothing listed, nothing
// opened, the default place not looked at either, and one row (in the
// interface) or one warning (on the command line) that names the
// variable and the reason.
func TestModelFoldersFromTheEnvironment(t *testing.T) {
	e := envtest.New(t)
	elsewhere := filepath.Join(e.Root, "Volumes", "Models")
	ollamaStore(t, elsewhere)
	ollamaStore(t, e.HomePath(".ollama", "models"))
	ollamaStore(t, e.HomePath("ai", "ollama"))
	envtest.Write(t, e.HomePath("ai", "hf", "hub", "models--org--name", "blobs", "x"), 4096)
	envtest.Write(t, e.HomePath(".cache", "huggingface", "hub", "models--org--default", "blobs", "x"), 4096)
	envtest.Write(t, e.HomePath("ai", "xdg", "huggingface", "hub", "models--org--xdg", "blobs", "x"), 4096)
	envtest.Symlink(t, e.HomePath("ai"), e.HomePath("linked"))

	for name, tc := range map[string]struct {
		vars   map[string]string
		rule   string
		reason string // "" when the place is used
	}{
		"outside the home": {map[string]string{"OLLAMA_MODELS": elsewhere}, ruleOllama, "outside your home folder"},
		"not absolute":     {map[string]string{"OLLAMA_MODELS": "ai/ollama"}, ruleOllama, "not an absolute path"},
		"through a link":   {map[string]string{"HF_HOME": e.HomePath("linked", "hf")}, ruleHuggingFace, "symbolic link"},
		"the home itself":  {map[string]string{"XDG_CACHE_HOME": e.Home}, ruleHuggingFace, "your home folder itself"},
		"the home with ~":  {map[string]string{"HF_HOME": "~"}, ruleHuggingFace, "your home folder itself"},
		"OLLAMA_MODELS":    {map[string]string{"OLLAMA_MODELS": e.HomePath("ai", "ollama")}, ruleOllama, ""},
		"with ~":           {map[string]string{"OLLAMA_MODELS": "~/ai/ollama"}, ruleOllama, ""},
		"HF_HOME":          {map[string]string{"HF_HOME": e.HomePath("ai", "hf")}, ruleHuggingFace, ""},
		"HUGGINGFACE_HUB_CACHE": {
			map[string]string{"HUGGINGFACE_HUB_CACHE": e.HomePath("ai", "hf", "hub")}, ruleHuggingFace, "",
		},
		"XDG_CACHE_HOME": {map[string]string{"XDG_CACHE_HOME": e.HomePath("ai", "xdg")}, ruleHuggingFace, ""},
		"HF_HUB_CACHE first": {
			map[string]string{"HF_HUB_CACHE": "~/ai/hf/hub", "HF_HOME": e.HomePath("x")}, ruleHuggingFace, "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			ve := withVars(e, tc.vars)
			rows, listed := unscannedRows(run(t, ve, config.Config{}), tc.rule)

			if tc.reason == "" {
				assert.Empty(t, rows)
				require.Len(t, listed, 1)
				assert.True(t, strings.HasPrefix(listed[0].Path, e.HomePath("ai")+"/"), listed[0].Path)

				return
			}

			assert.Empty(t, listed, "the default place is not looked at either")
			require.Len(t, rows, 1)
			assert.Contains(t, rows[0].Note, tc.reason)
			assert.True(t, filepath.IsAbs(rows[0].Path), "a row's path is absolute: %s", rows[0].Path)
			assert.Empty(t, ruleByID(t, ve, tc.rule).Roots, "nothing is declared to the engine")

			// The command line says it once, as a warning with the variable.
			findings, warnings := scanWarned(t, ve)
			rows, _ = unscannedRows(findings, tc.rule)
			assert.Empty(t, rows)
			require.Len(t, warnings, 1)
			assert.Contains(t, warnings[0], tc.reason)

			for v := range tc.vars {
				assert.Contains(t, warnings[0], v+"=")
			}
		})
	}
}

// The other volume: a folder inside the home folder on which another
// file system is mounted (a disk image mounted at ~/models). A test
// cannot mount one, so the look at the device of each folder is told
// that ~/mnt is on another device.
func TestModelFolderOnAnotherVolume(t *testing.T) {
	e := envtest.New(t)
	mnt := e.HomePath("mnt")
	envtest.Write(t, filepath.Join(mnt, "hub", "models--org--name", "blobs", "x"), 4096)

	before := lstat

	t.Cleanup(func() { lstat = before })

	lstat = func(path string, st *unix.Stat_t) error {
		err := unix.Lstat(path, st)
		if path == mnt {
			st.Dev++
		}

		return err
	}

	ve := withVars(e, map[string]string{"HF_HUB_CACHE": filepath.Join(mnt, "hub")})
	rows, listed := unscannedRows(run(t, ve, config.Config{}), ruleHuggingFace)
	assert.Empty(t, listed)
	require.Len(t, rows, 1)
	assert.Contains(t, rows[0].Note, "another volume")
	assert.Empty(t, ruleByID(t, ve, ruleHuggingFace).Roots)
}

// The hard denylist and the user's own folders: a variable that points
// at, into or above one is not scanned, for each kind.
func TestModelFoldersNeverInProtectedPlaces(t *testing.T) {
	for name, tc := range map[string]struct {
		rel  []string
		v    string
		rule string
	}{
		"OLLAMA_MODELS in Documents": {[]string{"Documents", "llm"}, "OLLAMA_MODELS", ruleOllama},
		"OLLAMA_MODELS in Desktop":   {[]string{"Desktop", "llm"}, "OLLAMA_MODELS", ruleOllama},
		"OLLAMA_MODELS in iCloud Drive": {
			[]string{"Library", "Mobile Documents", "com~apple~CloudDocs", "llm"}, "OLLAMA_MODELS", ruleOllama,
		},
		"OLLAMA_MODELS is the keys":        {[]string{".ssh"}, "OLLAMA_MODELS", ruleOllama},
		"OLLAMA_MODELS above the keychain": {[]string{"Library"}, "OLLAMA_MODELS", ruleOllama},
		"OLLAMA_MODELS in a photo library": {
			[]string{"Fotos", "Photos Library.photoslibrary", "x"}, "OLLAMA_MODELS", ruleOllama,
		},
		"HF_HUB_CACHE is Documents":       {[]string{"Documents"}, "HF_HUB_CACHE", ruleHuggingFace},
		"HF_HUB_CACHE in the Pictures":    {[]string{"Pictures", "x"}, "HF_HUB_CACHE", ruleHuggingFace},
		"HF_HUB_CACHE in Downloads":       {[]string{"downloads", "hub"}, "HF_HUB_CACHE", ruleHuggingFace},
		"HUGGINGFACE_HUB_CACHE in Movies": {[]string{"Movies", "hub"}, "HUGGINGFACE_HUB_CACHE", ruleHuggingFace},
		"HF_HOME in a cloud provider": {
			[]string{"Library", "CloudStorage", "Dropbox", "hf"}, "HF_HOME", ruleHuggingFace,
		},
		"HF_HOME in Music":            {[]string{"Music", "hf"}, "HF_HOME", ruleHuggingFace},
		"XDG_CACHE_HOME is Documents": {[]string{"Documents"}, "XDG_CACHE_HOME", ruleHuggingFace},
		"XDG_CACHE_HOME in the mail":  {[]string{"Library", "Mail", "x"}, "XDG_CACHE_HOME", ruleHuggingFace},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			dir := e.HomePath(tc.rel...)
			ollamaStore(t, filepath.Join(dir, "huggingface", "hub"))
			ollamaStore(t, dir)
			envtest.Write(t, filepath.Join(dir, "models--org--name", "blobs", "x"), 4096)
			envtest.Write(t, filepath.Join(dir, "hub", "models--org--name", "blobs", "x"), 4096)
			envtest.Write(t, filepath.Join(dir, "huggingface", "hub", "models--org--name", "blobs", "x"), 4096)

			ve := withVars(e, map[string]string{tc.v: dir})

			assert.Empty(t, ruleByID(t, ve, tc.rule).Roots, "nothing is declared to the engine")

			rows, listed := unscannedRows(run(t, ve, config.Config{}), tc.rule)
			assert.Empty(t, listed)
			require.Len(t, rows, 1)
			assert.Contains(t, rows[0].Note, "a folder broom protects")
			assert.Contains(t, rows[0].Note, tc.v+"=")
		})
	}
}

// Above the home folder, a link out of it, ".." and the like: none is
// used (from the review of pull request 50).
func TestModelFolderValuesThatLeaveTheHome(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.HomePath("real", "models"))
	envtest.Symlink(t, e.HomePath("real"), e.HomePath("link"))
	envtest.Symlink(t, filepath.Join(e.Root, "Volumes", "X"), e.HomePath("out"))
	envtest.Mkdir(t, filepath.Join(e.Root, "Volumes", "X", "models"))

	for name, value := range map[string]string{
		"root":            "/",
		"outside":         filepath.Join(e.Root, "Volumes", "X", "models"),
		"dots out":        e.Home + "/a/../../other",
		"dots to root":    e.Home + "/../../..",
		"relative":        "models",
		"another user":    "~other/models",
		"link inside":     e.HomePath("link", "models"),
		"link out":        e.HomePath("out", "models"),
		"home itself":     e.Home,
		"home with slash": e.Home + "/",
		"parent of home":  filepath.Dir(e.Home),
		"sibling by name": e.Home + "x/models",
		"blank":           " ",
	} {
		t.Run(name, func(t *testing.T) {
			ve := withVars(e, map[string]string{"OLLAMA_MODELS": value})

			dir, why := fromVar(ve, "OLLAMA_MODELS")
			assert.Empty(t, dir)
			require.NotNil(t, why, "a refusal is said")

			rows, listed := unscannedRows(run(t, ve, config.Config{}), ruleOllama)
			assert.Empty(t, listed)
			assert.Len(t, rows, 1)
		})
	}
}

// Firefox keeps its history and its bookmarks in one database,
// places.sqlite: no rule takes it, nor anything that goes with it.
func TestFirefoxPlacesIsNobodysJunk(t *testing.T) {
	e := envtest.New(t)
	profile := "Library/Application Support/Firefox/Profiles/abc.default-release/"
	tree(t, e, map[string]int{
		profile + "places.sqlite":     64 * 1024,
		profile + "places.sqlite-wal": 4096,
		profile + "favicons.sqlite":   4096,
		profile + "cookies.sqlite":    4096,
	})

	for _, f := range run(t, e, config.Config{}) {
		assert.NotContains(t, f.Path, "places.sqlite", f.RuleID)
		assert.NotContains(t, f.Path, "favicons.sqlite", f.RuleID)
	}
}

// What the new rules say about an entry, alone and joined, is in the
// catalog: in Russian nothing of it is left in English but names.
func TestWhatTheNewRulesSayIsTranslated(t *testing.T) {
	require.NoError(t, i18n.Set("ru"))
	t.Cleanup(func() { _ = i18n.Set(i18n.Source) })

	unattributed := "This folder is not named after an application, so broom cannot tell whether it holds " +
		"only a cache. Check what it is before selecting it."
	read := strings.ReplaceAll(noteLastRead, "{date}", "2026-03-04")
	variable := func(text string) string { return strings.ReplaceAll(text, "{var}", "OLLAMA_MODELS=/Volumes/AI") }

	for _, english := range []string{
		joinNote(unattributed, noteTagged), joinNote(noteDotCache, noteTagged), noteDotCache, read,
		joinNote(strings.ReplaceAll(noteOllamaCount, "{count}", "3"), noteOllamaUse), noteOllamaOther,
		variable(varOutside), variable(varNotAbsolute), variable(varHome), variable(varLink),
		variable(varOtherVolume),
		strings.ReplaceAll(variable(varProtected), "{why}", "holds the user's own files"),
		errInstallerRuns.Error(), errNoProcesses.Error(), errNotInstaller.Error(), errMaybeOpen.Error(),
		heldOpenError{by: "Safari"}.Error(), noteMaybeOpen,
		notScanned, stayListed, "needs admin rights", catModels,
	} {
		shown := i18n.Text(english)

		assert.NotEqual(t, english, shown, english)
		assert.NotRegexp(t, `[A-Za-z]{4,}`, withoutNames(shown), "still English in %q", shown)
	}
}

// withoutNames drops what is a name, a command or a path, not English
// text.
func withoutNames(s string) string {
	return regexp.MustCompile(`broom|Ollama|Safari|Apple|macOS|ollama (list|rm <model>)|CACHEDIR\.TAG|[A-Z_]+=\S+|`+
		`\d{4}-\d{2}-\d{2}`).ReplaceAllString(s, "")
}

// With the hub's cache moved elsewhere, ~/.cache/huggingface is no
// rule's: only the skip of ~/.cache keeps the hub's token out of its
// list.
func TestTheHubTokenIsNeverListed(t *testing.T) {
	e := envtest.New(t)
	envtest.Write(t, e.HomePath(".cache", "huggingface", "token"), 40)
	envtest.Write(t, e.HomePath(".cache", "lm-studio", "models", "a", "b", "m.gguf"), 4096)
	envtest.Write(t, e.HomePath(".cache", "uv", "x"), 4096)
	envtest.Write(t, e.HomePath("ai", "hub", "models--org--m", "blobs", "x"), 4096)

	ve := withVars(e, map[string]string{"HF_HUB_CACHE": e.HomePath("ai", "hub")})

	assert.Equal(t, []string{"uv"}, byRule(run(t, ve, config.Config{}))["dot-cache"])
}
