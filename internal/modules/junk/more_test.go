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

// clean prepares and executes items the way the flow does: parts
// expanded, the module's say asked, the engine run.
func clean(t *testing.T, e env.Env, in []safedelete.Item) []safedelete.Result {
	t.Helper()

	var going []safedelete.Item

	for _, c := range prepare(safedelete.Expand(in)) {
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
		container + "Cookies/Cookies.binarycookies":      4096,
		container + "Cookies/other.binarycookies":        4096,
		container + "Safari/SafariTabs.db":               4096,
		"Library/Cookies/Cookies.binarycookies":          4096,
	})

	got := byRule(run(t, e, config.Config{}))

	assert.ElementsMatch(t, []string{"History.db", "History.db-wal", "History.db-shm", "History.db-lock"},
		got["safari-history"])
	assert.Equal(t, []string{"Cookies.binarycookies"}, got["safari-cookies"])

	for id, rule := range map[string]core.Rule{
		"safari-history": ruleByID(t, e, "safari-history"), "safari-cookies": ruleByID(t, e, "safari-cookies"),
	} {
		assert.Equal(t, core.RiskCaution, rule.Risk, id)
		assert.Equal(t, core.DisposalPermanent, rule.Disposal, id, "as the history and cookies of Chrome")
	}

	// The engine refuses whatever else is in those folders, whatever a
	// scan reports.
	engine := safedelete.New(e)

	for rule, path := range map[string]string{
		"safari-history": e.HomePath(safari, "Bookmarks.plist"),
		"safari-cookies": e.HomePath(container, "Cookies", "other.binarycookies"),
	} {
		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err)

		f := core.Finding{Module: ModuleID, RuleID: rule, Path: path, Stamp: stamp, Disposal: core.DisposalPermanent}
		check := engine.Plan([]safedelete.Item{{Rule: ruleByID(t, e, rule), Finding: f}})[0]
		require.ErrorIs(t, check.Err, safedelete.ErrNotDeclared, rule)
	}
}

func TestSafariRunningHoldsItsDataBack(t *testing.T) {
	e := envtest.New(t, env.Proc{PID: 9, Path: "/Applications/Safari.app/Contents/MacOS/Safari"})
	tree(t, e, map[string]int{
		"Library/Safari/History.db": 4096,
		"Library/Containers/com.apple.Safari/Data/Library/Cookies/Cookies.binarycookies": 4096,
	})

	for _, f := range run(t, e, config.Config{}) {
		if strings.HasPrefix(f.RuleID, "safari-") {
			assert.Equal(t, "Safari", f.RunningApp, f.Path)
			assert.False(t, f.Preselected())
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
	assert.Equal(t, core.FullDiskAccessHint, found[0].Note)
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
	})

	found := ofRule(run(t, e, config.Config{}), ruleFirmware)
	require.Len(t, found, 3)

	for _, f := range found {
		assert.True(t, strings.HasSuffix(f.Path, ".ipsw"), f.Path)
		assert.True(t, f.Preselected(), "downloaded again when needed: %s", f.Path)
		assert.Equal(t, core.DisposalPermanent, f.Disposal)
	}
}

func installerApp(t *testing.T, e env.Env, name string) string {
	t.Helper()

	app := e.SysPath("Applications", name)
	envtest.Write(t, filepath.Join(app, "Contents", "SharedSupport", "SharedSupport.dmg"), 256*1024)
	envtest.Write(t, filepath.Join(app, "Contents", "MacOS", "InstallAssistant"), 4096)

	return app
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

// ollamaFixture is an Ollama store with two models that share layers:
// llama3:latest and llama3:8b share their weights and template, and
// mymodel:latest, made with a Modelfile from them, shares the weights
// and has a system prompt of its own.
type ollamaFixture struct {
	dir                    string
	latest, eightB, custom string
	weights, template      string
	cfgA, cfgB, cfgC       string
	system                 string
}

func hexOf(c byte) string { return strings.Repeat(string(c), 64) }

func newOllama(t *testing.T, dir string) ollamaFixture {
	t.Helper()

	blob := func(c byte, size int) string {
		path := filepath.Join(dir, "blobs", "sha256-"+hexOf(c))
		envtest.Write(t, path, size)

		return path
	}

	f := ollamaFixture{
		dir:      dir,
		weights:  blob('a', 512*1024),
		template: blob('b', 4096),
		cfgA:     blob('c', 4096),
		cfgB:     blob('d', 4096),
		cfgC:     blob('e', 4096),
		system:   blob('f', 4096),
	}

	manifest := func(rel string, config byte, layers ...byte) string {
		ls := make([]string, 0, len(layers))
		for _, l := range layers {
			ls = append(ls, `{"mediaType":"application/vnd.ollama.image.model","digest":"sha256:`+hexOf(l)+`","size":1}`)
		}

		path := filepath.Join(dir, "manifests", filepath.FromSlash(rel))
		envtest.Mkdir(t, filepath.Dir(path))
		require.NoError(t, os.WriteFile(path, []byte(`{"schemaVersion":2,"config":{"digest":"sha256:`+hexOf(config)+
			`","size":1},"layers":[`+strings.Join(ls, ",")+`]}`), 0o644))

		return path
	}

	f.latest = manifest("registry.ollama.ai/library/llama3/latest", 'c', 'a', 'b')
	f.eightB = manifest("registry.ollama.ai/library/llama3/8b", 'd', 'a', 'b')
	f.custom = manifest("registry.ollama.ai/library/mymodel/latest", 'e', 'a', 'f')

	return f
}

// working reports whether every layer a manifest names is there.
func working(t *testing.T, manifest string) bool {
	t.Helper()

	o := storeOfManifest(manifest)
	require.True(t, o.reread())

	for _, l := range o.layers[manifest] {
		if !exists(l) {
			return false
		}
	}

	return exists(manifest)
}

func TestOllamaModelsShareLayers(t *testing.T) {
	e := envtest.New(t)
	o := newOllama(t, e.HomePath(".ollama", "models"))

	found := ofRule(run(t, e, config.Config{}), ruleOllama)
	require.Len(t, found, 3)

	latest := find(t, found, ruleOllama, "llama3:latest")
	custom := find(t, found, ruleOllama, "mymodel:latest")

	for _, f := range found {
		assert.False(t, f.Preselected(), "never selected for the user")
		assert.Equal(t, core.DisposalTrash, f.Disposal)
		assert.Len(t, f.Parts, 3, "its config and its two layers")
	}

	// What a model frees: its manifest and its config, not the weights
	// and the template the other llama3 tag names too.
	assert.Less(t, latest.Size, int64(64*1024))
	assert.Contains(t, latest.Note, noteOllamaShared)

	// The custom model alone names its system prompt.
	for _, p := range custom.Parts {
		switch p.Path {
		case o.system, o.cfgC:
			assert.Empty(t, p.Shared, p.Path)
		case o.weights:
			assert.ElementsMatch(t, []string{o.latest, o.eightB}, p.Shared)
		}
	}

	// Removing one tag of llama3 takes its manifest and config only:
	// the other tag keeps working.
	envtest.Mkdir(t, e.TrashDir())
	expanded := safedelete.Expand(items(t, e, latest))
	paths := make([]string, 0, len(expanded))

	for _, it := range expanded {
		paths = append(paths, it.Finding.Path)
	}

	assert.Equal(t, []string{o.cfgA, o.latest}, paths, "the layers it names alone, then the model")

	results := clean(t, e, items(t, e, latest))
	for _, r := range results {
		assert.Equal(t, safedelete.OutcomeTrashed, r.Outcome, "%s: %v", r.Item.Finding.Path, r.Err)
	}

	assert.NoFileExists(t, o.latest)
	assert.NoFileExists(t, o.cfgA)
	assert.True(t, working(t, o.eightB))
	assert.True(t, working(t, o.custom))
}

// Both tags of llama3 in one run: the layers they share go too, since
// no model that stays names them; the weights the custom model names
// stay for it.
func TestOllamaLayersGoWithTheLastModelThatNamesThem(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())
	o := newOllama(t, e.HomePath(".ollama", "models"))

	found := ofRule(run(t, e, config.Config{}), ruleOllama)
	chosen := items(t, e, find(t, found, ruleOllama, "llama3:latest"), find(t, found, ruleOllama, "llama3:8b"))

	for _, r := range clean(t, e, chosen) {
		assert.Equal(t, safedelete.OutcomeTrashed, r.Outcome, "%s: %v", r.Item.Finding.Path, r.Err)
	}

	for _, gone := range []string{o.latest, o.eightB, o.cfgA, o.cfgB, o.template} {
		assert.NoFileExists(t, gone)
	}

	assert.FileExists(t, o.weights, "mymodel names it")
	assert.True(t, working(t, o.custom))

	// The Trash has everything that went, and nothing else.
	trashed, err := os.ReadDir(e.TrashDir())
	require.NoError(t, err)
	assert.Len(t, trashed, 5)
}

// A layer that cannot go keeps its model in place: the model is never
// left naming a layer that is gone, and no layer is left that no
// model names.
func TestOllamaModelStaysWhenALayerCannotGo(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())
	o := newOllama(t, e.HomePath(".ollama", "models"))

	found := ofRule(run(t, e, config.Config{}), ruleOllama)
	custom := find(t, found, ruleOllama, "mymodel:latest")

	// The system prompt changes after the scan: the engine refuses it.
	require.NoError(t, os.WriteFile(o.system, []byte("changed"), 0o644))

	var accepted []safedelete.Item

	for _, c := range safedelete.New(e).Plan(safedelete.Expand(items(t, e, custom))) {
		if c.Err == nil {
			accepted = append(accepted, c.Item)
		}
	}

	checks := prepare(accepted)
	for _, c := range checks {
		require.Error(t, c.Err, "%s goes without its system prompt", c.Item.Finding.Path)
	}

	// And if it were taken all the same, the guard of the manifest
	// holds it back once its layer did not go.
	err := manifestGuard(context.Background(), custom)
	require.ErrorIs(t, err, errLayerLeft)
	assert.True(t, working(t, o.custom))
}

// A model pulled after the scan that names a layer about to go keeps
// that layer: the guard reads the manifests again right before.
func TestOllamaLayerGuardSeesANewModel(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())
	o := newOllama(t, e.HomePath(".ollama", "models"))

	found := ofRule(run(t, e, config.Config{}), ruleOllama)
	custom := find(t, found, ruleOllama, "mymodel:latest")

	// mymodel:v2 names the same system prompt.
	v2 := filepath.Join(o.dir, "manifests", "registry.ollama.ai", "library", "mymodel", "v2")
	data, err := os.ReadFile(o.custom)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(v2, data, 0o644))

	results := clean(t, e, items(t, e, custom))

	byPath := map[string]safedelete.Result{}
	for _, r := range results {
		byPath[r.Item.Finding.Path] = r
	}

	require.ErrorIs(t, byPath[o.system].Err, safedelete.ErrGuard)
	assert.FileExists(t, o.system)
	assert.True(t, working(t, v2))
}

func TestOllamaRunningHoldsItsModelsBack(t *testing.T) {
	for name, proc := range map[string]env.Proc{
		"the application":  {PID: 3, Path: "/Applications/Ollama.app/Contents/Resources/ollama"},
		"the command line": {PID: 3, Path: "/opt/homebrew/Cellar/ollama/0.5.7/bin/ollama"},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t, proc)
			newOllama(t, e.HomePath(".ollama", "models"))

			for _, f := range ofRule(run(t, e, config.Config{}), ruleOllama) {
				assert.Equal(t, "Ollama", f.RunningApp, f.Label())
			}
		})
	}
}

// A manifest broom cannot read, or one that names a layer in a form
// Ollama does not write, leaves every model listed and nothing
// offered: nobody can tell which layers are shared.
func TestOllamaManifestNotUnderstood(t *testing.T) {
	for name, content := range map[string]string{
		"not JSON":       "{not json",
		"a path in it":   `{"config":{"digest":"sha256:../../../../Documents/x"},"layers":[]}`,
		"a short digest": `{"config":{"digest":"sha256:abc"},"layers":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			o := newOllama(t, e.HomePath(".ollama", "models"))
			bad := filepath.Join(o.dir, "manifests", "registry.ollama.ai", "library", "broken", "latest")
			envtest.Mkdir(t, filepath.Dir(bad))
			require.NoError(t, os.WriteFile(bad, []byte(content), 0o644))

			found := ofRule(run(t, e, config.Config{}), ruleOllama)
			require.Len(t, found, 4)

			for _, f := range found {
				assert.Equal(t, stayUnread, f.Stays, f.Label())
				assert.Empty(t, f.Parts)
			}

			for _, c := range prepare(items(t, e, found...)) {
				require.Error(t, c.Err)
			}
		})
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

	found := ofRule(run(t, e, config.Config{}), ruleHuggingFace)
	require.Len(t, found, 1)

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

	read := time.Date(2026, time.March, 4, 10, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(file, read, read))

	found := ofRule(run(t, e, config.Config{}), ruleLMStudio)
	require.Len(t, found, 1)
	assert.Contains(t, found[0].Note, "Its files were last read on 2026-03-04.")
}

// A folder an environment variable names is looked at only inside the
// home folder, on its volume, without a link on the way; otherwise the
// place is listed as not scanned, with the reason, and the default
// place is not looked at either.
func TestModelFoldersFromTheEnvironment(t *testing.T) {
	e := envtest.New(t)
	elsewhere := filepath.Join(e.Root, "Volumes", "Models")
	newOllama(t, elsewhere)
	newOllama(t, e.HomePath(".ollama", "models"))
	newOllama(t, e.HomePath("ai", "ollama"))
	envtest.Write(t, e.HomePath("ai", "hf", "hub", "models--org--name", "blobs", "x"), 4096)
	envtest.Symlink(t, e.HomePath("ai"), e.HomePath("linked"))

	for name, tc := range map[string]struct {
		vars   map[string]string
		rule   string
		reason string
		found  int
	}{
		"outside the home": {map[string]string{"OLLAMA_MODELS": elsewhere}, ruleOllama, "outside your home folder", 0},
		"not absolute":     {map[string]string{"OLLAMA_MODELS": "ai/ollama"}, ruleOllama, "not an absolute path", 0},
		"through a link":   {map[string]string{"HF_HOME": e.HomePath("linked", "hf")}, ruleHuggingFace, "symbolic link", 0},
		"inside the home":  {map[string]string{"OLLAMA_MODELS": e.HomePath("ai", "ollama")}, ruleOllama, "", 3},
		"HF_HOME":          {map[string]string{"HF_HOME": e.HomePath("ai", "hf")}, ruleHuggingFace, "", 1},
	} {
		t.Run(name, func(t *testing.T) {
			ve := withVars(e, tc.vars)
			found := ofRule(run(t, ve, config.Config{}), tc.rule)

			var listed, stays []core.Finding

			for _, f := range found {
				if f.Stays != "" {
					stays = append(stays, f)
				} else {
					listed = append(listed, f)
				}
			}

			assert.Len(t, listed, tc.found)

			if tc.reason == "" {
				assert.Empty(t, stays)

				for _, f := range listed {
					assert.True(t, strings.HasPrefix(f.Path, e.HomePath("ai")), f.Path)
				}

				return
			}

			require.Len(t, stays, 1)
			assert.Equal(t, notScanned, stays[0].Stays)
			assert.Contains(t, stays[0].Note, tc.reason)

			// Nothing there is declared to the engine.
			for _, root := range ruleByID(t, ve, tc.rule).Roots {
				assert.False(t, strings.HasPrefix(root.Path, elsewhere), root.Path)
				assert.False(t, strings.HasPrefix(root.Path, e.HomePath("linked")), root.Path)
			}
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

	for _, english := range []string{
		joinNote(unattributed, noteTagged), joinNote(noteDotCache, noteTagged), noteDotCache, read,
		joinNote(joinNote(noteOllamaShared, noteOllamaMissing), read), noteOllamaUnread,
		strings.ReplaceAll(varOutside, "{var}", "OLLAMA_MODELS=/Volumes/AI"),
		strings.ReplaceAll(varNotAbsolute, "{var}", "HF_HOME=ai"),
		strings.ReplaceAll(varLink, "{var}", "HF_HOME=/Users/a/linked"),
		strings.ReplaceAll(varOtherVolume, "{var}", "HF_HUB_CACHE=/Users/a/mnt"),
		errModelStays.Error(), errLayerStays.Error(), errLayerLeft.Error(), errLayerUsed.Error(),
		errUnread.Error(), errInstallerRuns.Error(), errNoProcesses.Error(),
		notScanned, stayUnread, "needs admin rights", catModels,
	} {
		shown := i18n.Text(english)

		assert.NotEqual(t, english, shown, english)
		assert.NotRegexp(t, `[A-Za-z]{4,}`, withoutNames(shown), "still English in %q", shown)
	}
}

// withoutNames drops what is a name or a path, not English text.
func withoutNames(s string) string {
	return regexp.MustCompile(`broom|Ollama|CACHEDIR\.TAG|[A-Z_]+=\S+|\d{4}-\d{2}-\d{2}`).ReplaceAllString(s, "")
}

// A models folder of Ollama that is a link (moved to another disk and
// linked back) is not followed.
func TestOllamaThroughALinkIsNotFollowed(t *testing.T) {
	e := envtest.New(t)
	elsewhere := filepath.Join(e.Root, "Volumes", "External", "models")
	newOllama(t, elsewhere)
	envtest.Symlink(t, elsewhere, e.HomePath(".ollama", "models"))

	assert.Empty(t, ofRule(run(t, e, config.Config{}), ruleOllama))
}
