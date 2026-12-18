package uninstall

// What the independent review of this module found, kept as tests:
// each states the safe behaviour. The last ones are what the review
// probed and found sound.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// An application group two applications of one developer share. The
// signature of one of them could not be read (codesign failed or ran
// out of time): nothing says that it does not use the group, so the
// group stays.
func TestGroupStaysWhenASignatureOfTheDeveloperCouldNotBeRead(t *testing.T) {
	const group = "ABCDE12345.com.example.shared"

	e := envtest.New(t)
	editorPath := editor(t, e)
	install(t, e, "Applications/Viewer.app", bundle{id: "com.example.viewer", name: "Viewer"})
	install(t, e, "Applications/Stranger.app", bundle{id: "org.stranger.app"})
	leave(t, e, "Group Containers/"+group)

	// Only the signature of the editor could be read.
	f := &fake{sigs: map[string]signature{editorPath: {team: "ABCDE12345", groups: []string{group}}}}
	r := scan(t, e, f)

	found := r.find("Group Containers/" + group)

	assert.Equal(t, "may be shared", found.Stays)
	assert.NotContains(t, found.Note, "No other installed application uses it")
	assert.Contains(t, found.Note, "Not every signature of Viewer, of the same developer, could be read")
	assert.NotContains(t, found.Note, "Stranger", "an application of another developer is not suspected")
	require.Error(t, r.verdict("Group Containers/"+group))

	// With the viewer gone, nothing is in doubt.
	alone := envtest.New(t)
	path := editor(t, alone)
	install(t, alone, "Applications/Stranger.app", bundle{id: "org.stranger.app"})
	leave(t, alone, "Group Containers/"+group)

	r = scan(t, alone, &fake{sigs: map[string]signature{path: {team: "ABCDE12345", groups: []string{group}}}})
	require.NoError(t, r.verdict("Group Containers/"+group))
}

// asked records which bundles a scan read the signature of.
type asked struct {
	fake

	mu    sync.Mutex
	paths []string
}

func (a *asked) signature(ctx context.Context, bundle string) (signature, bool) {
	a.mu.Lock()
	a.paths = append(a.paths, bundle)
	a.mu.Unlock()

	return a.fake.signature(ctx, bundle)
}

// The entitlements of an extension name the groups it uses, and the
// application around it need not name them: the bundles inside an
// application are asked as well, and their groups are the
// application's.
func TestGroupsOfTheBundlesInsideAnApplicationCount(t *testing.T) {
	const (
		own    = "TEAM123456.editor.widgets" // only the editor's own extension uses it
		shared = "TEAM123456.editor"         // an extension of the viewer uses it too
	)

	e := envtest.New(t)
	editorPath := editor(t, e)
	widget := filepath.Join(editorPath, "Contents", "PlugIns", "Widget.appex")
	writeInfo(t, filepath.Join(widget, "Contents", "Info.plist"), bundle{id: "com.example.editor.widget"})

	viewer := install(t, e, "Applications/Viewer.app", bundle{id: "org.viewers.viewer", name: "Viewer"})
	share := filepath.Join(viewer, "Contents", "PlugIns", "Share.appex")
	writeInfo(t, filepath.Join(share, "Contents", "Info.plist"), bundle{id: "org.viewers.viewer.share"})

	leave(t, e, "Group Containers/"+own, "Group Containers/"+shared)

	f := &asked{}
	f.sigs = map[string]signature{
		editorPath: {team: "TEAM123456", groups: []string{shared}},
		widget:     {team: "TEAM123456", groups: []string{own}},
		viewer:     {team: "TEAM123456"},
		share:      {team: "TEAM123456", groups: []string{shared}},
	}

	r := scan(t, e, f)

	assert.Contains(t, f.paths, share, "the extension of the viewer is asked")
	assert.Contains(t, f.paths, widget)

	require.NoError(t, r.verdict("Group Containers/"+own), "a group of its own extension goes with the editor")

	found := r.find("Group Containers/" + shared)
	assert.Equal(t, "shared", found.Stays)
	assert.Contains(t, found.Note, "Also belongs to Viewer")
	require.Error(t, r.verdict("Group Containers/"+shared))

	// The list of applications does not need groups, and does not pay
	// for asking every bundle inside every application.
	list := &asked{}
	_, err := newSurvey(context.Background(), e, config.Config{}, list, withTools)
	require.NoError(t, err)
	assert.NotContains(t, list.paths, share)
}

// An application that is a symbolic link in /Applications (Nix and
// home-manager install every application that way, and Spotlight does
// not index their store) is installed: what is named after it is its
// data, not the leftovers of an application that is gone.
func TestDataOfALinkedApplicationIsNotAnOrphan(t *testing.T) {
	e := envtest.New(t)

	target := install(t, e, "nix/store/abc-iterm2/Applications/iTerm.app",
		bundle{id: "com.googlecode.iterm2", name: "iTerm2", helpers: []string{"com.googlecode.iterm2.helper"}})
	envtest.Symlink(t, target, e.SysPath("Applications", "iTerm.app"))

	leave(t, e,
		"Caches/com.googlecode.iterm2", "Preferences/com.googlecode.iterm2.plist",
		"Containers/com.googlecode.iterm2.helper", "Application Support/iTerm2",
	)

	r := scan(t, e, &fake{})

	assert.Empty(t, r.labels(orphansID), "the application is installed: its data is nobody's leftover")
	assert.Empty(t, r.findings, "and a link is not offered, with or without what it keeps: %v", r.all())
}

// A copy of the application that lies outside the Applications
// folders (a Downloads folder, a mounted disk image) uses the same
// settings and data. Spotlight knows it; while it is there, what the
// application left stays.
func TestACopyOutsideTheApplicationsFoldersKeepsTheLeftovers(t *testing.T) {
	e := envtest.New(t)
	path := editor(t, e)
	leave(t, e, "Application Support/com.example.editor", "Caches/com.example.editor.ShipIt", "Logs/Editor")

	labels := []string{"Application Support/com.example.editor", "Caches/com.example.editor.ShipIt", "Logs/Editor"}

	r := scan(t, e, &fake{knownAt: map[string][]string{
		"com.example.editor": {path, e.HomePath("Downloads", "Editor.app")},
	}})

	require.NoError(t, r.verdict("Editor.app"), "the application itself goes")

	for _, label := range labels {
		f := r.find(label)

		assert.Equal(t, "another copy is installed", f.Stays, label)
		assert.Contains(t, f.Note, "Another copy of the application is at ~/Downloads/Editor.app", label)
		require.Error(t, r.verdict(label), label)
	}

	// Spotlight knowing the application itself, what is inside it, and
	// the copy an updater staged in its cache, is not a second copy.
	r = scan(t, e, &fake{knownAt: map[string][]string{
		"com.example.editor": {
			path, filepath.Join(path, "Contents", "Resources", "Editor.app"),
			e.HomePath("Library", "Caches", "com.example.editor.ShipIt", "update.1", "Editor.app"),
		},
	}})

	for _, label := range labels {
		require.NoError(t, r.verdict(label), label)
	}
}

// Spotlight's index can lag behind a deletion: a copy removed with rm
// -rf or by another uninstaller is still listed for a while. A listed
// path that is not on disk is no copy, and keeps nothing; one that is
// there but cannot be read still is one.
func TestACopySpotlightListsAfterItWasDeletedKeepsNothing(t *testing.T) {
	e := envtest.New(t)
	path := editor(t, e)
	leave(t, e, "Application Support/com.example.editor", "Caches/com.example.editor.ShipIt", "Logs/Editor")

	labels := []string{"Application Support/com.example.editor", "Caches/com.example.editor.ShipIt", "Logs/Editor"}
	deleted := e.HomePath("Downloads", "Editor.app")
	f := &fake{knownAt: map[string][]string{"com.example.editor": {path, deleted}}}

	r := scan(t, e, f)
	for _, label := range labels {
		require.Equal(t, "another copy is installed", r.find(label).Stays, "while the copy is there, %s stays", label)
	}

	require.NoError(t, os.RemoveAll(deleted))

	r = scan(t, e, f)
	for _, label := range labels {
		found := r.find(label)

		assert.Empty(t, found.Stays, label)
		assert.NotContains(t, found.Note, "Another copy", label)
		require.NoError(t, r.verdict(label), label)
	}

	t.Run("a copy that is there but cannot be read still keeps them", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root reads everything")
		}

		closed := e.HomePath("Shared Disk")
		there := filepath.Join(closed, "Editor.app")
		require.NoError(t, os.MkdirAll(there, 0o755))
		require.NoError(t, os.Chmod(closed, 0))
		t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })

		// Made by hand above; nothing to make under a folder that
		// cannot be read.
		f := &fake{knownAt: map[string][]string{"com.example.editor": {path, there}}, materialized: true, root: e.Root}

		r := scan(t, e, f)
		for _, label := range labels {
			assert.Equal(t, "another copy is installed", r.find(label).Stays, label)
		}
	})
}

// A switch in the configuration is written for an application, by the
// ID of its rule. A second copy with the same bundle identifier takes
// a number of its own, and which copy gets the number depends on
// their paths: the switch holds for every copy.
func TestASwitchHoldsForEveryCopyOfTheApplication(t *testing.T) {
	e := envtest.New(t)
	original := editor(t, e) // /Applications/Editor.app

	off := config.Config{Rules: map[string]bool{editorID: false}}

	require.Empty(t, scanWith(t, e, off, &fake{}).findings, "switched off: the application is not offered")

	// A second copy arrives whose path sorts first, for example an
	// older version kept in a folder: it takes the ID without a number.
	archived := install(t, e, "Applications/Archive/Editor.app", bundle{id: "com.example.editor", version: "3.0"})

	sv, err := newSurvey(context.Background(), e, off, &fake{}, withTools)
	require.NoError(t, err)

	for _, a := range sv.apps {
		assert.Equal(t, blockConfig, a.block, a.path)
		assert.False(t, a.openable(), a.path)
	}

	after := scanWith(t, e, off, &fake{})

	for _, f := range after.findings {
		assert.NotEqual(t, original, f.Path, "offered again under %s", f.RuleID)
		assert.NotEqual(t, archived, f.Path, "offered under %s", f.RuleID)
	}

	// A switch for the numbered ID is for that copy alone.
	one := scanWith(t, e, config.Config{Rules: map[string]bool{editorID + "-2": false}}, &fake{})
	assert.True(t, one.has("Editor.app"))
	assert.Len(t, one.labels(editorID), 1)
	assert.Empty(t, one.labels(editorID+"-2"))
}

// processes is a process list a test can change while a screen is open.
type processes struct {
	mu   sync.Mutex
	list []env.Proc
}

func (p *processes) Processes(context.Context) ([]env.Proc, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return append([]env.Proc(nil), p.list...), nil
}

func (p *processes) start(proc env.Proc) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.list = append(p.list, proc)
}

var editorProcess = env.Proc{
	PID: 4242, Path: "/Applications/Editor.app/Contents/MacOS/main", Name: "Editor", BundleID: "com.example.editor",
}

// The confirmation stays open for as long as the user likes. An
// application that starts meanwhile is asked about again right before
// the move, and stays, with the data it has open.
func TestAnApplicationStartedWhileTheConfirmationIsOpenStays(t *testing.T) {
	e := envtest.New(t)
	running := &processes{}
	e.Procs = running

	editor(t, e)
	leave(t, e, "Application Support/Editor", "Caches/com.example.editor")

	d := drive(t, e, &fake{})
	d.goTo("Editor")
	d.keys("enter", "c")
	require.Contains(t, d.view(), "CLEAN 3 ITEMS", "the confirmation is open")

	// The user switches to the Dock and opens the application, or a
	// login item starts it.
	running.start(editorProcess)

	d.keys("y")

	view := d.view()
	assert.Contains(t, view, "FINISHED WITH PROBLEMS")
	assert.Contains(t, view, "Editor was started: quit it first")

	assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Editor.app")),
		"a running application must not be moved to the Trash")
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Application Support", "Editor")),
		"nor the data it has open")
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.example.editor")))
}

// The same on the command line, where the application starts between
// the scan and the move: the module's say stands in for the question.
func TestAnApplicationStartedAfterTheScanStays(t *testing.T) {
	e := envtest.New(t)
	running := &processes{}
	e.Procs = running

	editor(t, e)
	leave(t, e, "Caches/com.example.editor")

	r := scan(t, e, &fake{})

	running.start(editorProcess)

	results := r.uninstall()

	assert.Empty(t, trashed(results))
	assert.Equal(t, safedelete.OutcomeRefused, results["Editor.app"].Outcome)
	require.ErrorIs(t, results["Editor.app"].Err, safedelete.ErrGuard)
	assert.Equal(t, "Editor was started: quit it first", safedelete.Explain(results["Editor.app"].Err))
	assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Editor.app")))
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.example.editor")))
}

// launchd is asked about an agent again right before its property
// list would move: an agent that was loaded since the scan stays.
func TestAnAgentLoadedSinceTheScanStays(t *testing.T) {
	const label = "com.example.editor.updater"

	e := envtest.New(t)
	editor(t, e)
	leave(t, e, "Caches/com.example.editor")
	writeAgent(t, e.HomePath("Library", "LaunchAgents", label+".plist"), label, "/usr/local/bin/editor-updater")

	f := &fake{}
	r := scan(t, e, f)
	require.NoError(t, r.verdict("LaunchAgents/"+label+".plist"), "not loaded at the scan")

	t.Run("loaded when the question is asked: named there, and stays", func(t *testing.T) {
		f.loaded = map[string]int{label: 0}

		results := r.uninstall()

		refused := results["LaunchAgents/"+label+".plist"]
		assert.Equal(t, safedelete.OutcomeRefused, refused.Outcome)
		require.EqualError(t, refused.Err, "launchd has its agent com.example.editor.updater loaded: "+
			"quit the application or switch it off in the startup items first")
		assert.True(t, envtest.Exists(t, e.HomePath("Library", "LaunchAgents", label+".plist")))
		assert.ElementsMatch(t, []string{"Editor.app", "Caches/com.example.editor"}, trashed(results),
			"the application itself is not held back by its agent")
	})

	t.Run("loaded after the question, before the move: the guard refuses", func(t *testing.T) {
		e := envtest.New(t)
		editor(t, e)
		writeAgent(t, e.HomePath("Library", "LaunchAgents", label+".plist"), label, "/usr/local/bin/editor-updater")

		f := &fake{}
		r := scan(t, e, f)

		found := r.find("LaunchAgents/" + label + ".plist")
		checks := r.module.Prepare(options(e), []safedelete.Item{
			{Rule: r.rules[editorID], Finding: r.find("Editor.app")},
			{Rule: r.rules[editorID], Finding: found},
		})
		require.NoError(t, checks[1].Err)
		require.NotNil(t, checks[1].Item.Rule.Guard)

		f.loaded = map[string]int{label: 77}

		results, err := r.engine.Execute(context.Background(), []safedelete.Item{checks[0].Item, checks[1].Item}, nil)
		require.NoError(t, err)

		assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome)
		assert.Equal(t, safedelete.OutcomeRefused, results[1].Outcome)
		assert.True(t, envtest.Exists(t, found.Path))
	})

	t.Run("launchd cannot be asked before the move: the list stays", func(t *testing.T) {
		e := envtest.New(t)
		editor(t, e)
		writeAgent(t, e.HomePath("Library", "LaunchAgents", label+".plist"), label, "/usr/local/bin/editor-updater")

		f := &fake{}
		r := scan(t, e, f)
		f.noLaunchd = true

		results := r.uninstall()

		assert.Equal(t, safedelete.OutcomeRefused, results["LaunchAgents/"+label+".plist"].Outcome)
		assert.True(t, envtest.Exists(t, e.HomePath("Library", "LaunchAgents", label+".plist")))
	})
}

// "It stays as long as the application stays" holds for every
// application: when the bundle is refused or does not move at the
// last moment (here it changed after the scan, as an updater does),
// what the application keeps stays with it.
func TestLeftoversStayWhenTheBundleStays(t *testing.T) {
	e := envtest.New(t)
	bundlePath := editor(t, e)
	leave(t, e, "Application Support/Editor", "Preferences/com.example.editor.plist")

	d := drive(t, e, &fake{})
	d.goTo("Editor")
	d.keys("enter")

	// The application updates itself while its screen is open.
	envtest.Write(t, bundlePath+"/Contents.new", 16)

	d.keys("c")

	confirm := d.view()
	assert.Contains(t, confirm, "3 items will be left alone")
	assert.Contains(t, confirm, "changed since the scan")
	assert.Contains(t, confirm, "stays, so what it keeps stays with it")
	assert.Contains(t, confirm, "Nothing left to clean.")

	d.keys("y")

	require.True(t, envtest.Exists(t, bundlePath), "the engine refuses a bundle that changed since the scan")
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Application Support", "Editor")),
		"the application stays: so must its data")
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Preferences", "com.example.editor.plist")))
}

// The same when the user unticks the application and leaves what it
// keeps ticked: that would reset an application that stays installed,
// which is not what this screen is for.
func TestLeftoversDoNotGoWithoutTheApplication(t *testing.T) {
	e := envtest.New(t)
	bundlePath := editor(t, e)
	leave(t, e, "Application Support/Editor", "Preferences/com.example.editor.plist")

	d := drive(t, e, &fake{})
	d.goTo("Editor")
	d.keys("enter", "down", "space", "c") // untick Editor.app

	assert.Contains(t, d.view(), "2 items will be left alone: the application itself stays")

	d.keys("y")

	assert.True(t, envtest.Exists(t, bundlePath))
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Application Support", "Editor")))
}

// And when the move of the bundle itself fails or is refused while
// the run is under way: the guard of each leftover sees that the
// bundle is still there.
func TestLeftoversStayWhenTheBundleDidNotMove(t *testing.T) {
	e := envtest.New(t)
	bundlePath := editor(t, e)
	leave(t, e, "Application Support/Editor", "Caches/com.example.editor")

	r := scan(t, e, &fake{})

	items := []safedelete.Item{
		{Rule: r.rules[editorID], Finding: r.find("Editor.app")},
		{Rule: r.rules[editorID], Finding: r.find("Application Support/Editor")},
		{Rule: r.rules[editorID], Finding: r.find("Caches/com.example.editor")},
	}

	checks := r.module.Prepare(options(e), items)
	for i, check := range checks {
		require.NoError(t, check.Err)
		items[i] = check.Item
	}

	// After the question and before the move, the bundle changes.
	envtest.Write(t, bundlePath+"/Contents.new", 16)

	results, err := r.engine.Execute(context.Background(), items, nil)
	require.NoError(t, err)

	require.ErrorIs(t, results[0].Err, safedelete.ErrChanged)
	require.ErrorIs(t, results[1].Err, errBundleStays)
	require.ErrorIs(t, results[2].Err, errBundleStays)
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Application Support", "Editor")))
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.example.editor")))
}

// A rule that is switched off in the configuration is skipped by a
// scan, and by the interface as well: "o" opens nothing, and says why.
func TestOrphansSwitchedOffAreNotOfferedInTheInterface(t *testing.T) {
	e := envtest.New(t)
	editor(t, e)
	leave(t, e, "Caches/com.gone.painter", "Application Support/com.gone.painter")

	off := config.Config{Rules: map[string]bool{orphansID: false}}

	require.Empty(t, scanWith(t, e, off, &fake{}).labels(orphansID))

	d := &driver{t: t, env: e}
	d.s = newScreen(ui.Deps{Env: e, Config: off, Engine: safedelete.New(e), Dark: true}, &fake{})
	d.s.filter.SetVirtualCursor(false)
	d.run(d.s.Init())

	d.keys("o")

	view := d.view()
	assert.Nil(t, d.s.sub, "nothing opens")
	assert.NotContains(t, view, "com.gone.painter")
	assert.Contains(t, view, "The rule uninstall-orphans is switched off in the configuration")

	d.keys("space", "c", "y")
	assert.True(t, envtest.Exists(t, e.HomePath("Library", "Caches", "com.gone.painter")))
	assert.NotContains(t, d.view(), "switched off", "the remark goes with the next key")
}

// What needs administrator rights is a rule as well: switched off, it
// is not listed with an application either.
func TestSystemWideRuleSwitchedOffIsNotListedWithAnApplication(t *testing.T) {
	e := envtest.New(t)
	editor(t, e)
	envtest.Write(t, e.SysPath("Library", "Application Support", "com.example.editor", "license"), 100)

	sv, err := newSurvey(context.Background(), e, config.Config{Rules: map[string]bool{adminID: false}}, &fake{},
		withSpotlight)
	require.NoError(t, err)

	for _, it := range sv.appPlan(sv.apps[0]).items {
		assert.NotEqual(t, adminID, it.ruleID, it.label)
	}
}

// --- The second round of the review.

// A link to an application that is itself in the list (a shortcut in
// ~/Applications to /Applications/Editor.app) is not a second
// installation: what the application left is its own, and goes with
// it. The link stays, and is called what it is.
func TestALinkToTheApplicationItselfIsNotASecondCopy(t *testing.T) {
	e := envtest.New(t)
	path := editor(t, e)
	envtest.Symlink(t, path, e.HomePath("Applications", "Editor.app"))
	// A link whose path sorts before the application's must not take
	// the ID of its rule either.
	envtest.Symlink(t, path, e.SysPath("Applications", "A Shortcut.app"))
	leave(t, e, "Caches/com.example.editor", "Preferences/com.example.editor.plist", "Application Support/Editor")

	r := scan(t, e, &fake{})

	assert.ElementsMatch(t, []string{
		"Editor.app", "Caches/com.example.editor", "Preferences/com.example.editor.plist", "Application Support/Editor",
	}, r.covers(editorID), "the links lead to the bundle that goes")

	for _, f := range r.findings {
		assert.Empty(t, f.Stays, "%s: %s", f.Label(), f.Note)
		assert.Equal(t, editorID, f.RuleID, f.Label())
	}

	sv, err := newSurvey(context.Background(), e, config.Config{}, &fake{}, withTools)
	require.NoError(t, err)

	for _, a := range sv.apps {
		if !a.link {
			assert.Equal(t, editorID, a.ruleID)

			continue
		}

		assert.Equal(t, blockLink, a.block, a.path)
		assert.Equal(t, "A link to "+path+", which is in this list.", a.reason)
		assert.Empty(t, a.ruleID, "a link has no rule")
		assert.False(t, a.openable())
	}

	// A link to a bundle that is not in the list is another matter:
	// that application is installed somewhere else, and shares.
	elsewhere := envtest.New(t)
	editor(t, elsewhere)
	target := install(t, elsewhere, "nix/store/abc/Editor.app", bundle{id: "com.example.editor"})
	envtest.Symlink(t, target, elsewhere.HomePath("Applications", "Editor.app"))
	leave(t, elsewhere, "Caches/com.example.editor")

	r = scan(t, elsewhere, &fake{})

	assert.Equal(t, "shared", r.find("Caches/com.example.editor").Stays)
	assert.Equal(t, []string{"Editor.app"}, r.covers(editorID))
	assert.Contains(t, r.rules, editorID, "and the application keeps the ID of its rule")
}

// An application counts as a possible user of a group when the
// signature of a bundle inside it could not be read, even though its
// own could: what that bundle is entitled to is unknown, and when in
// doubt the group is someone else's as well.
func TestGroupStaysWhenTheSignatureOfAnExtensionCouldNotBeRead(t *testing.T) {
	const group = "ABCDE12345.com.example.shared"

	fixture := func(t *testing.T, viewerID string) (env.Env, string, string, string) {
		t.Helper()

		e := envtest.New(t)
		editorPath := editor(t, e)
		viewer := install(t, e, "Applications/Viewer.app", bundle{id: viewerID, name: "Viewer"})
		share := filepath.Join(viewer, "Contents", "PlugIns", "Share.appex")
		writeInfo(t, filepath.Join(share, "Contents", "Info.plist"), bundle{id: viewerID + ".share"})
		leave(t, e, "Group Containers/"+group)

		return e, editorPath, viewer, share
	}

	t.Run("the extension of an application of the same developer", func(t *testing.T) {
		e, editorPath, viewer, _ := fixture(t, "com.example.viewer")

		// The viewer's own signature names no group; its extension's,
		// which does, could not be read.
		r := scan(t, e, &fake{sigs: map[string]signature{
			editorPath: {team: "ABCDE12345", groups: []string{group}},
			viewer:     {team: "ABCDE12345"},
		}})

		f := r.find("Group Containers/" + group)
		assert.Equal(t, "may be shared", f.Stays)
		assert.Contains(t, f.Note, "Not every signature of Viewer, of the same developer, could be read")
		require.Error(t, r.verdict("Group Containers/"+group))
	})

	t.Run("the same team under another developer label", func(t *testing.T) {
		e, editorPath, viewer, _ := fixture(t, "org.viewers.viewer")

		r := scan(t, e, &fake{sigs: map[string]signature{
			editorPath: {team: "ABCDE12345", groups: []string{group}},
			viewer:     {team: "ABCDE12345"},
		}})

		require.Error(t, r.verdict("Group Containers/"+group))
	})

	t.Run("every signature read: the group is the editor's alone", func(t *testing.T) {
		e, editorPath, viewer, share := fixture(t, "com.example.viewer")

		r := scan(t, e, &fake{sigs: map[string]signature{
			editorPath: {team: "ABCDE12345", groups: []string{group}},
			viewer:     {team: "ABCDE12345"},
			share:      {team: "ABCDE12345"},
		}})

		require.NoError(t, r.verdict("Group Containers/"+group))
	})

	t.Run("an application of another developer and another team is not suspected", func(t *testing.T) {
		e, editorPath, viewer, _ := fixture(t, "org.viewers.viewer")

		r := scan(t, e, &fake{sigs: map[string]signature{
			editorPath: {team: "ABCDE12345", groups: []string{group}},
			viewer:     {team: "OTHERTEAM1"},
		}})

		require.NoError(t, r.verdict("Group Containers/"+group))
	})
}

// An application of the developer that is a link is installed like
// any other: its signature is read at the bundle the link leads to,
// and a group it names is shared. When that signature cannot be read,
// it is suspected.
func TestGroupSharedWithALinkedApplicationStays(t *testing.T) {
	const group = "ABCDE12345.com.example.shared"

	e := envtest.New(t)
	editorPath := editor(t, e)
	target := install(t, e, "nix/store/abc-viewer/Applications/Viewer.app",
		bundle{id: "com.example.viewer", name: "Viewer"})
	envtest.Symlink(t, target, e.SysPath("Applications", "Viewer.app"))
	leave(t, e, "Group Containers/"+group)

	r := scan(t, e, &fake{sigs: map[string]signature{
		editorPath: {team: "ABCDE12345", groups: []string{group}},
		target:     {team: "ABCDE12345", groups: []string{group}},
	}})

	f := r.find("Group Containers/" + group)
	assert.Equal(t, "shared", f.Stays)
	assert.Contains(t, f.Note, "Also belongs to Viewer, which stays installed")
	require.Error(t, r.verdict("Group Containers/"+group),
		"the viewer is installed, as a link, and its signature names the group")

	// The signature behind the link could not be read: suspected.
	r = scan(t, e, &fake{sigs: map[string]signature{editorPath: {team: "ABCDE12345", groups: []string{group}}}})

	f = r.find("Group Containers/" + group)
	assert.Equal(t, "may be shared", f.Stays)
	require.Error(t, r.verdict("Group Containers/"+group))

	// A group only the linked application uses is listed with nobody:
	// a link is never offered, with or without what it keeps.
	r = scan(t, e, &fake{sigs: map[string]signature{target: {team: "ABCDE12345", groups: []string{group}}}})
	assert.False(t, r.has("Group Containers/"+group))
}

// The doubt about a continued identifier does not spread to what is
// plainly the application's own: its exact identifier, its helpers,
// and continuations no other identifier lies under.
func TestDoubtIsOnlyAboutWhatLiesUnderTheOtherIdentifier(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/T-RackS 6.app",
		bundle{id: "com.ikmultimedia.TR6", name: "T-RackS 6", helpers: []string{"com.ikmultimedia.TR6.Helper"}})
	install(t, e, "Applications/Modules Manager.app",
		bundle{id: "com.ikmultimedia.TR6.ModulesManager.App", name: "Modules Manager"})

	leave(t, e,
		"Caches/com.ikmultimedia.TR6",
		"Caches/com.ikmultimedia.TR6.Helper",
		"Caches/com.ikmultimedia.TR6.Helper.cache",
		"Caches/com.ikmultimedia.TR6.ShipIt",
		"Caches/com.ikmultimedia.TR6.ModulesManager.App",
		"Caches/com.ikmultimedia.TR6.ModulesManager.App.ShipIt",
		"Caches/com.ikmultimedia.TR6.ModulesManager.HelperTool",
	)

	r := scan(t, e, &fake{})

	assert.ElementsMatch(t, []string{
		"T-RackS 6.app", "Caches/com.ikmultimedia.TR6", "Caches/com.ikmultimedia.TR6.Helper",
		"Caches/com.ikmultimedia.TR6.Helper.cache", "Caches/com.ikmultimedia.TR6.ShipIt",
	}, r.covers("uninstall-com-ikmultimedia-tr6"))

	assert.ElementsMatch(t, []string{
		"Modules Manager.app", "Caches/com.ikmultimedia.TR6.ModulesManager.App",
		"Caches/com.ikmultimedia.TR6.ModulesManager.App.ShipIt",
	}, r.covers("uninstall-com-ikmultimedia-tr6-modulesmanager-app"))

	assert.Equal(t, "may be another application's",
		r.find("Caches/com.ikmultimedia.TR6.ModulesManager.HelperTool").Stays)
}

// Nothing a linked application keeps is offered, under any rule.
func TestNothingOfALinkedApplicationIsOffered(t *testing.T) {
	e := envtest.New(t)
	editor(t, e)

	target := install(t, e, "nix/store/abc-iterm2/Applications/iTerm.app",
		bundle{id: "com.googlecode.iterm2", name: "iTerm2", helpers: []string{"com.googlecode.iterm2.helper"}})
	envtest.Symlink(t, target, e.SysPath("Applications", "iTerm.app"))

	leave(t, e,
		"Caches/com.googlecode.iterm2", "Containers/com.googlecode.iterm2.helper",
		"Application Support/iTerm2", "Caches/com.googlecode.iterm2.ShipIt", "Caches/com.example.editor",
	)

	r := scan(t, e, &fake{})

	assert.ElementsMatch(t, []string{"Editor.app", "Caches/com.example.editor"}, r.goes())

	for _, f := range r.findings {
		assert.NotContains(t, strings.ToLower(f.Path), "iterm", f.RuleID)
	}
}

// --- What the review probed and found sound.

// Identifiers are compared label by label and without regard to
// letter case; an installed application owns what is named exactly
// after it even when a shorter identifier is installed too.
func TestIdentifierBoundaries(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/App.app", bundle{id: "com.foo.app", name: "App"})
	install(t, e, "Applications/App Helper.app", bundle{id: "com.foo.app.helper", name: "App Helper"})

	leave(t, e,
		"Caches/com.foo.application", // another word, not an extension
		"Caches/com.foo.app-beta",    // a hyphen is not a dot
		"Caches/COM.FOO.APP",         // letter case
		"Caches/com.foo.app.helper",  // the other application's own
		"Caches/com.foo.app.helper.cache",
		"Caches/com.foo.appendix.data",
	)

	r := scan(t, e, &fake{})

	assert.ElementsMatch(t, []string{"App.app", "Caches/COM.FOO.APP"}, r.covers("uninstall-com-foo-app"))
	assert.ElementsMatch(t,
		[]string{"App Helper.app", "Caches/com.foo.app.helper", "Caches/com.foo.app.helper.cache"},
		r.covers("uninstall-com-foo-app-helper"))

	for _, label := range []string{
		"Caches/com.foo.application", "Caches/com.foo.app-beta", "Caches/com.foo.appendix.data",
	} {
		assert.False(t, r.has(label), "%s is nobody's here, and not listed", label)
	}
}

// A rule reaches its findings and nothing next to them: a path the
// scan did not report is refused under the rule of the application,
// with a true stamp, in the folder the rule has a root for.
func TestARuleReachesOnlyItsFindings(t *testing.T) {
	e := envtest.New(t)
	editor(t, e)
	install(t, e, "Applications/Viewer.app", bundle{id: "org.viewers.viewer", name: "Viewer"})
	leave(t, e, "Caches/com.example.editor", "Caches/com.other.thing", "Caches/com.example.editor/nested")

	r := scan(t, e, &fake{})
	rule := r.rules[editorID]

	for _, path := range []string{
		e.HomePath("Library", "Caches", "com.other.thing"),
		e.HomePath("Library", "Caches", "com.example.editor", "nested"),
		e.HomePath("Library", "Caches"),
		e.SysPath("Applications", "Viewer.app"),
		e.SysPath("Applications"),
		e.HomePath("Library"),
	} {
		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err)

		item := safedelete.Item{Rule: rule, Finding: core.Finding{
			Module: ModuleID, RuleID: rule.ID, Path: path, Risk: core.RiskCaution,
			Disposal: core.DisposalTrash, Stamp: stamp,
		}}

		require.Error(t, r.engine.Plan([]safedelete.Item{item})[0].Err, path)
	}

	require.NotEmpty(t, rule.Roots)

	for _, root := range rule.Roots {
		assert.False(t, root.AllowSelf, root.Path)
		assert.NotEmpty(t, root.Entries, root.Path)
	}
}

// An application that runs as a translocated copy, or from another
// place under the same bundle name, counts as running.
func TestATranslocatedCopyCountsAsRunning(t *testing.T) {
	e := envtest.New(t, env.Proc{
		PID:  51,
		Path: "/private/var/folders/xx/T/AppTranslocation/0A1B/d/Editor.app/Contents/MacOS/main",
	})
	editor(t, e)
	leave(t, e, "Caches/com.example.editor")

	r := scan(t, e, &fake{})

	assert.NotEmpty(t, r.find("Editor.app").RunningApp)
	require.Error(t, r.verdict("Editor.app"))
	require.Error(t, r.verdict("Caches/com.example.editor"))
}

// What an application left as a symbolic link goes as a link: the
// folder it leads to (a data folder moved to another disk) stays.
func TestALeftoverThatIsALinkLeavesItsTarget(t *testing.T) {
	e := envtest.New(t)
	editor(t, e)

	data := filepath.Join(e.Root, "Volumes-like", "EditorData")
	envtest.Write(t, filepath.Join(data, "project.db"), 4096)
	envtest.Symlink(t, data, e.HomePath("Library", "Application Support", "Editor"))

	r := scan(t, e, &fake{})
	f := r.find("Application Support/Editor")

	results, err := r.engine.Execute(t.Context(), []safedelete.Item{{Rule: r.rules[f.RuleID], Finding: f}}, nil)
	require.NoError(t, err)
	assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome)
	assert.FileExists(t, filepath.Join(data, "project.db"))
}

// options is what the command line hands a module with a scan.
func options(e env.Env) module.ScanOptions { return module.ScanOptions{Env: e} }
