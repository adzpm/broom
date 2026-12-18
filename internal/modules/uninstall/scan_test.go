package uninstall

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/fsscan/fsscantest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

func TestLeftoversAreFoundInEveryLocation(t *testing.T) {
	e := envtest.New(t)

	install(t, e, "Applications/Editor.app", bundle{
		id: "com.example.editor", name: "Editor", helpers: []string{"com.example.editor-agent"},
	})
	install(t, e, "Applications/Other.app", bundle{id: "com.other.app"})

	mine := []string{
		"Application Support/com.example.editor",
		"Application Support/Editor",
		"Caches/com.example.editor",
		"Caches/com.example.editor.ShipIt",
		"Caches/editor",
		"Preferences/com.example.editor.plist",
		"Preferences/com.example.editor-agent.plist",
		"Preferences/ByHost/com.example.editor.0A1B2C3D-0000-4000-8000-00000000C0DE.plist",
		"Containers/com.example.editor",
		"Saved Application State/com.example.editor.savedState",
		"HTTPStorages/com.example.editor",
		"HTTPStorages/com.example.editor.binarycookies",
		"WebKit/com.example.editor",
		"Logs/Editor",
		"Cookies/com.example.editor.binarycookies",
		"Application Scripts/com.example.editor",
	}
	leave(t, e, mine...)

	// Things that are not the editor's, however close their names are.
	leave(t, e,
		"Caches/com.example.editorial",        // another identifier that merely starts alike
		"Caches/com.other.app",                // another application's
		"Application Support/Example",         // a developer's shared folder
		"Preferences/Editor.plist",            // names are not matched among preferences
		"Containers/Editor",                   // nor among containers
		"Application Support/Editor Settings", // nor in part
		"Caches/org.unrelated.tool",
	)

	writeAgent(t, e.HomePath("Library", "LaunchAgents", "com.example.editor.updater.plist"),
		"com.example.editor.updater", "/usr/local/bin/updater")
	writeAgent(t, e.HomePath("Library", "LaunchAgents", "launched.by.path.plist"),
		"launched.by.path", "/Applications/Editor.app/Contents/MacOS/main")
	writeAgent(t, e.HomePath("Library", "LaunchAgents", "someone.else.plist"),
		"someone.else", "/Applications/Other.app/Contents/MacOS/main")

	r := scan(t, e, &fake{})

	want := append([]string{"Editor.app"}, mine...)
	want = append(want, "LaunchAgents/com.example.editor.updater.plist", "LaunchAgents/launched.by.path.plist")

	assert.ElementsMatch(t, want, r.labels(editorID))
	assert.ElementsMatch(t, want, r.covers(editorID), "the engine accepts what the rule of the editor declares, "+
		"and nothing of another application")
	assert.ElementsMatch(t, []string{"Other.app", "Caches/com.other.app", "LaunchAgents/someone.else.plist"},
		r.covers("uninstall-com-other-app"))

	const (
		byID      = "Named after the bundle identifier com.example.editor."
		byProgram = "A launch agent that starts a program inside the application."
	)

	for label, why := range map[string]string{
		"Editor.app":                       "The application itself, in " + e.SysPath("Applications") + ".",
		"Caches/com.example.editor":        byID,
		"Caches/com.example.editor.ShipIt": "Its name starts with the bundle identifier com.example.editor.",
		"Preferences/com.example.editor-agent.plist": "Named after com.example.editor-agent, " +
			"a helper inside the application.",
		"Application Support/Editor": "Named after the application, " +
			"and no other application has that name.",
		"LaunchAgents/launched.by.path.plist":                   byProgram,
		"Saved Application State/com.example.editor.savedState": byID,
	} {
		assert.Equal(t, why, r.find(label).Note, label)
	}

	for _, f := range r.findings {
		assert.Equal(t, ModuleID, f.Module)
		assert.Equal(t, core.RiskCaution, f.Risk, "%s: never preselected", f.Label())
		assert.Equal(t, core.DisposalTrash, f.Disposal, "%s: to the Trash", f.Label())
		assert.False(t, f.Preselected())
		assert.False(t, f.Stamp.IsZero())
	}

	bundle := r.find("Editor.app")
	assert.Positive(t, bundle.Size)
	assert.Equal(t, e.SysPath("Applications", "Editor.app"), bundle.Path)
	assert.Equal(t, r.findings[0], bundle, "the application comes first, then what it left")
}

func TestTheLongestIdentifierOwnsAnEntry(t *testing.T) {
	e := envtest.New(t)

	install(t, e, "Applications/Browser.app", bundle{id: "com.example.browser"})
	install(t, e, "Applications/Browser Canary.app", bundle{id: "com.example.browser.canary"})
	leave(t, e,
		"Caches/com.example.browser.canary",
		"Caches/com.example.browser.canary.helper",
		"Caches/com.example.browser.helper",
		"Caches/com.example.browser.beta",        // installed where broom does not look
		"Caches/com.example.browser.beta.helper", // and its helper
	)

	r := scan(t, e, &fake{known: []string{"com.example.browser.beta"}})

	assert.ElementsMatch(t, []string{"Browser.app", "Caches/com.example.browser.helper"},
		r.labels("uninstall-com-example-browser"))
	assert.ElementsMatch(t,
		[]string{"Browser Canary.app", "Caches/com.example.browser.canary", "Caches/com.example.browser.canary.helper"},
		r.labels("uninstall-com-example-browser-canary"))
	assert.False(t, r.has("Caches/com.example.browser.beta"), "what Spotlight knows elsewhere is nobody's leftover")
	assert.False(t, r.has("Caches/com.example.browser.beta.helper"))
}

func TestNamesAreMatchedOnlyWhenTheyPointAtOneApplication(t *testing.T) {
	e := envtest.New(t)

	install(t, e, "Applications/Solo.app", bundle{id: "com.alone.solo"})
	install(t, e, "Applications/Twin.app", bundle{id: "com.first.twin"})
	install(t, e, "Users/test/Applications/Twin.app", bundle{id: "com.second.twin"})
	install(t, e, "Applications/Notes.app", bundle{id: "com.third.notes"})
	install(t, e, "System/Applications/Notes.app", bundle{id: "com.apple.Notes"})
	install(t, e, "Applications/Google.app", bundle{id: "com.fourth.google"})
	install(t, e, "Applications/Go.app", bundle{id: "com.fifth.go"})

	leave(t, e,
		"Application Support/Solo", "Application Support/Twin", "Application Support/Notes",
		"Application Support/Google", "Application Support/Go", "Logs/solo",
	)

	r := scan(t, e, &fake{})

	assert.ElementsMatch(t, []string{"Solo.app", "Application Support/Solo", "Logs/solo"},
		r.covers("uninstall-com-alone-solo"))

	for _, label := range []string{
		"Application Support/Twin",   // two applications are called that
		"Application Support/Notes",  // so is an application of macOS
		"Application Support/Google", // a folder several products share
		"Application Support/Go",     // too short to mean anything
	} {
		assert.False(t, r.has(label), label)
	}
}

// TestANameThatAnotherEditionCarriesIsNotTaken: Firefox, Firefox
// Developer Edition and Firefox Nightly keep all their profiles
// (bookmarks, history, saved passwords) in one folder,
// ~/Library/Application Support/Firefox. "No other application has
// that name" is true and says nothing: the folder is listed with the
// reason, and stays.
func TestANameThatAnotherEditionCarriesIsNotTaken(t *testing.T) {
	const rule = "uninstall-org-mozilla-firefox"

	fixture := func(t *testing.T) env.Env {
		t.Helper()

		e := envtest.New(t)
		install(t, e, "Applications/Firefox.app", bundle{id: "org.mozilla.firefox", name: "Firefox"})
		leave(t, e, "Application Support/Firefox/Profiles/x1.dev-edition-default", "Caches/Firefox")

		return e
	}

	stays := func(t *testing.T, r result, other string) {
		t.Helper()

		assert.Equal(t, []string{"Firefox.app"}, r.covers(rule), "the application goes, the shared folders stay")

		for _, label := range []string{"Application Support/Firefox", "Caches/Firefox"} {
			f := r.find(label)

			assert.Equal(t, rule, f.RuleID)
			assert.Equal(t, "may be another application's", f.Stays)
			assert.Equal(t, "Named after the application. "+other+
				" is installed and may keep its data in a folder of this name as well: not removed.", f.Note)
			require.Error(t, r.verdict(label), label)
		}
	}

	t.Run("alone, the name points at the application", func(t *testing.T) {
		r := scan(t, fixture(t), &fake{})

		assert.ElementsMatch(t, []string{"Firefox.app", "Application Support/Firefox", "Caches/Firefox"}, r.covers(rule))
	})

	t.Run("another edition carries the name in its own", func(t *testing.T) {
		e := fixture(t)
		install(t, e, "Applications/Firefox Developer Edition.app",
			bundle{id: "org.mozilla.firefoxdeveloperedition", name: "Firefox Developer Edition"})

		stays(t, scan(t, e, &fake{}), "Firefox Developer Edition")
	})

	t.Run("an application of another developer carries the name", func(t *testing.T) {
		e := fixture(t)
		install(t, e, "Users/test/Applications/Firefox-Nightly.app", bundle{id: "net.builds.nightly"})

		stays(t, scan(t, e, &fake{}), "Firefox-Nightly")
	})

	t.Run("another application of the same developer is installed", func(t *testing.T) {
		e := fixture(t)
		install(t, e, "Applications/Thunderbird.app", bundle{id: "org.mozilla.thunderbird"})

		stays(t, scan(t, e, &fake{}), "Thunderbird")
	})

	t.Run("a link to an edition counts as installed", func(t *testing.T) {
		e := fixture(t)
		target := install(t, e, "nix/store/Firefox Nightly.app", bundle{id: "org.mozilla.nightly"})
		envtest.Symlink(t, target, e.SysPath("Applications", "Firefox Nightly.app"))

		stays(t, scan(t, e, &fake{}), "Firefox Nightly")
	})

	t.Run("so does an edition Spotlight knows outside the Applications folders", func(t *testing.T) {
		e := fixture(t)

		r := scan(t, e, &fake{knownAt: map[string][]string{
			"org.mozilla.nightly": {e.SysPath("Volumes", "Firefox Nightly", "Firefox Nightly.app")},
		}})

		stays(t, r, "Firefox Nightly")
	})

	t.Run("an edition Spotlight still lists after it was deleted is not one", func(t *testing.T) {
		e := fixture(t)
		edition := e.SysPath("Volumes", "Firefox Nightly", "Firefox Nightly.app")
		f := &fake{knownAt: map[string][]string{"org.mozilla.nightly": {edition}}}

		stays(t, scan(t, e, f), "Firefox Nightly")

		require.NoError(t, os.RemoveAll(edition))

		r := scan(t, e, f)
		assert.ElementsMatch(t, []string{"Firefox.app", "Application Support/Firefox", "Caches/Firefox"}, r.covers(rule))
	})

	t.Run("a helper inside the folder itself is part of what the application keeps", func(t *testing.T) {
		e := fixture(t)

		r := scan(t, e, &fake{knownAt: map[string][]string{
			"org.mozilla.firefox.helper": {
				e.HomePath("Library", "Application Support", "Firefox", "Bundle", "Firefox Helper.app"),
			},
		}})

		assert.ElementsMatch(t, []string{"Firefox.app", "Application Support/Firefox", "Caches/Firefox"}, r.covers(rule))
	})

	t.Run("a name that only starts alike is another product", func(t *testing.T) {
		e := fixture(t)
		install(t, e, "Applications/Firefoxy.app", bundle{id: "com.unrelated.firefoxy"})

		r := scan(t, e, &fake{knownAt: map[string][]string{
			"com.vendor.plugin": {e.SysPath("Library", "Audio", "Plug-Ins", "VST3", "Firefox Synth.vst3")}, // not an application
		}})

		assert.Contains(t, r.covers(rule), "Application Support/Firefox")
	})
}

// TestAnIdentifierBetweenTwoApplicationsIsNobodys: com.ikmultimedia.TR6
// and com.ikmultimedia.TR6.ModulesManager.App are both installed on
// the owner's Mac. What is named com.ikmultimedia.TR6.ModulesManager.x
// extends the identifier of the first, and lies in the family of the
// second: it could be either's, and goes with neither.
func TestAnIdentifierBetweenTwoApplicationsIsNobodys(t *testing.T) {
	const (
		console = "uninstall-com-ikmultimedia-tr6"
		manager = "uninstall-com-ikmultimedia-tr6-modulesmanager-app"
	)

	e := envtest.New(t)
	install(t, e, "Applications/T-RackS 6.app", bundle{
		id: "com.ikmultimedia.TR6", helpers: []string{"com.ikmultimedia.TR6.engine.worker"},
	})
	install(t, e, "Applications/Modules Manager.app", bundle{id: "com.ikmultimedia.TR6.ModulesManager.App"})

	contested := []string{
		"Caches/com.ikmultimedia.TR6.ModulesManager.HelperTool",
		"Preferences/com.ikmultimedia.TR6.ModulesManager.plist",
		"Caches/com.ikmultimedia.TR6.Plugins.cache", // a plug-in Spotlight knows starts the same way
		"Caches/com.ikmultimedia.TR6.updater.data",  // so does a bundle of the manager's
	}
	own := []string{
		"Caches/com.ikmultimedia.TR6",
		"Caches/com.ikmultimedia.TR6.ShipIt",        // nothing else starts like this
		"Caches/com.ikmultimedia.TR6.engine.cache",  // only its own helper does
		"Caches/com.ikmultimedia.TR6.engine.worker", // the helper itself
	}
	managers := []string{
		"Caches/com.ikmultimedia.TR6.ModulesManager.App",
		"Caches/com.ikmultimedia.TR6.ModulesManager.App.savedState",
	}

	leave(t, e, contested...)
	leave(t, e, own...)
	leave(t, e, managers...)

	r := scan(t, e, &fake{knownAt: map[string][]string{
		"com.ikmultimedia.TR6.Plugins.Compressor.vst3": {
			e.SysPath("Library", "Audio", "Plug-Ins", "VST3", "Compressor.vst3"),
		},
		"com.ikmultimedia.TR6.updater.agent": {
			e.SysPath("Applications", "Modules Manager.app", "Contents", "Deep", "Agent.app"),
		},
		// Deep inside the console itself: its own, whatever Spotlight calls it.
		"com.ikmultimedia.TR6.ShipIt.runner": {
			e.SysPath("Applications", "T-RackS 6.app", "Contents", "Deep", "Runner.app"),
		},
	}})

	assert.ElementsMatch(t, append([]string{"T-RackS 6.app"}, own...), r.covers(console))
	assert.ElementsMatch(t, append([]string{"Modules Manager.app"}, managers...), r.covers(manager))

	for _, label := range contested {
		f := r.find(label)

		assert.Equal(t, console, f.RuleID, label)
		assert.Equal(t, "may be another application's", f.Stays, label)
		assert.Contains(t, f.Note, "which is not this application's, starts the same way", label)
		require.Error(t, r.verdict(label), label)
		assert.NotContains(t, r.labels(orphansID), label, "nor is it an orphan")
	}

	// Alone, the console owns everything that extends its identifier.
	alone := envtest.New(t)
	install(t, alone, "Applications/T-RackS 6.app", bundle{id: "com.ikmultimedia.TR6"})
	leave(t, alone, contested[0], contested[1])

	assert.ElementsMatch(t, []string{"T-RackS 6.app", contested[0], contested[1]}, scan(t, alone, &fake{}).covers(console))
}

func TestGroupContainersNeedTheSignature(t *testing.T) {
	e := envtest.New(t)

	editor := editor(t, e)
	viewer := install(t, e, "Applications/Viewer.app", bundle{id: "com.example.viewer"})
	install(t, e, "Applications/Unsigned.app", bundle{id: "net.unsigned.tool"})

	leave(t, e,
		"Group Containers/TEAM123456.editor",        // the editor's alone
		"Group Containers/TEAM123456.suite",         // shared with the viewer
		"Group Containers/group.com.example.editor", // the editor's, by its identifier
		"Group Containers/OTHER99999.borrowed",      // entitled, another developer's
		"Group Containers/TEAM123456.unclaimed",     // of the developer, not in any signature
		"Group Containers/group.net.unsigned.tool",  // no signature to prove it
		"Application Scripts/TEAM123456.editor",     // the same group, in the other folder
	)

	f := &fake{sigs: map[string]signature{
		editor: {team: "TEAM123456", groups: []string{
			"TEAM123456.editor", "TEAM123456.suite", "group.com.example.editor", "OTHER99999.borrowed",
		}},
		viewer: {team: "TEAM123456", groups: []string{"TEAM123456.suite"}},
	}}

	r := scan(t, e, f)

	assert.ElementsMatch(t, []string{
		"Editor.app", "Group Containers/TEAM123456.editor", "Group Containers/TEAM123456.suite",
		"Group Containers/group.com.example.editor", "Application Scripts/TEAM123456.editor",
	}, r.labels(editorID))

	assert.Equal(t, "The application group TEAM123456.editor of this developer. No other installed application uses it.",
		r.find("Group Containers/TEAM123456.editor").Note)
	assert.NoError(t, r.verdict("Group Containers/TEAM123456.editor"))
	assert.NoError(t, r.verdict("Group Containers/group.com.example.editor"))

	shared := r.find("Group Containers/TEAM123456.suite")
	assert.Equal(t, "The application group TEAM123456.suite of this developer. "+
		"Also belongs to Viewer, which stays installed: not removed.", shared.Note)
	require.ErrorIs(t, r.verdict("Group Containers/TEAM123456.suite"), safedelete.ErrNotDeclared,
		"a group another installed application uses goes with neither")

	for _, label := range []string{
		"Group Containers/OTHER99999.borrowed", "Group Containers/TEAM123456.unclaimed",
		"Group Containers/group.net.unsigned.tool",
	} {
		assert.False(t, r.has(label), label)
	}
}

func TestTwoCopiesOfAnApplicationShareTheirLeftovers(t *testing.T) {
	e := envtest.New(t)

	editor(t, e)
	install(t, e, "Users/test/Applications/Editor beta.app", bundle{id: "com.example.editor"})
	leave(t, e, "Caches/com.example.editor")

	r := scan(t, e, &fake{})

	require.NoError(t, r.verdict("Editor.app"), "one copy may go")
	require.NoError(t, r.verdict("Editor beta.app"))

	f := r.find("Caches/com.example.editor")
	assert.Contains(t, f.Note, "Also belongs to Editor beta, which stays installed")
	require.Error(t, r.verdict("Caches/com.example.editor"), "what the other copy still uses stays")

	paths := make(map[string]int)
	for _, f := range r.findings {
		paths[f.Path]++
	}

	assert.Equal(t, 1, paths[f.Path], "a path is reported once")
}

func TestApplicationsOfMacOSAreRefused(t *testing.T) {
	e := envtest.New(t)

	install(t, e, "System/Applications/Safari.app", bundle{id: "com.apple.Safari"})
	envtest.Symlink(t, "../System/Applications/Safari.app", e.SysPath("Applications", "Safari.app"))

	platform := install(t, e, "Applications/Signed By Apple.app", bundle{id: "com.apple.piece"})
	install(t, e, "Applications/Apple Unsigned.app", bundle{id: "com.apple.mystery"})
	install(t, e, "Applications/Keynote.app", bundle{id: "com.apple.iWork.Keynote", store: true})
	elsewhere := install(t, e, "Volumes/Other/Thing.app", bundle{id: "com.example.thing"})
	envtest.Symlink(t, elsewhere, e.SysPath("Applications", "Thing.app"))

	leave(t, e,
		"Caches/com.apple.Safari", "Caches/com.apple.piece", "Caches/com.apple.mystery", "Caches/com.example.thing")

	sv, err := newSurvey(context.Background(), e, config.Config{},
		&fake{sigs: map[string]signature{platform: {platform: true}}}, withTools)
	require.NoError(t, err)

	for name, want := range map[string]struct {
		block  block
		reason string
	}{
		"Safari":          {blockSystem, "Part of macOS: it lives on the system volume."},
		"Signed By Apple": {blockSystem, "Part of macOS: Apple signed it as a piece of the system."},
		"Apple Unsigned":  {blockSystem, "Apple's own, and its signature could not be read: treated as part of macOS."},
		"Thing": {blockLink, "A link to an application that lies somewhere else. " +
			"broom leaves the link, and what the application keeps, alone."},
		"Keynote": {blockNone, ""},
	} {
		a := appNamed(t, sv.apps, name)

		assert.Equal(t, want.block, a.block, name)
		assert.Equal(t, want.reason, a.reason, name)
		assert.Equal(t, want.block == blockNone, a.openable(), name)
	}

	r := scan(t, e, &fake{sigs: map[string]signature{platform: {platform: true}}})

	assert.Equal(t, []string{"Keynote.app"}, r.labels("uninstall-com-apple-iwork-keynote"),
		"Apple's applications from the App Store are applications like any other")
	assert.Len(t, r.findings, 1, "nothing of what ships with macOS is reported: %v", r.all())
	assert.NotContains(t, r.rules, "uninstall-com-apple-piece", "and no rule is written for it")
	assert.Contains(t, r.rules["uninstall-com-apple-iwork-keynote"].Description,
		"From the App Store, which can install it again.")
}

func TestEngineRefusesTheSystemVolumeWhateverARuleSays(t *testing.T) {
	e := envtest.New(t)

	path := install(t, e, "System/Applications/Calculator.app", bundle{id: "com.apple.calculator"})
	stamp, err := safedelete.Stamp(path)
	require.NoError(t, err)

	rule := core.Rule{
		ID: "uninstall-rogue", Risk: core.RiskCaution, Disposal: core.DisposalTrash,
		Roots: []core.Root{{Path: e.SysPath("System", "Applications"), Entries: []string{"Calculator.app"}}},
	}

	checks := safedelete.New(e).Plan([]safedelete.Item{{Rule: rule, Finding: core.Finding{
		RuleID: rule.ID, Path: path, Disposal: core.DisposalTrash, Stamp: stamp,
	}}})

	require.ErrorIs(t, checks[0].Err, safedelete.ErrProtected)
}

func TestARunningApplicationIsRefused(t *testing.T) {
	cases := map[string]env.Proc{
		"by its bundle identifier":      {PID: 1, Path: "/somewhere/main", Name: "Editor", BundleID: "com.example.editor"},
		"by the path of its executable": {PID: 2, Path: "/Applications/Editor.app/Contents/MacOS/main"},
		"by a helper inside its bundle": {
			PID: 3, Path: "/Applications/Editor.app/Contents/Frameworks/HelperA.app/Contents/MacOS/helper",
		},
	}

	for name, proc := range cases {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t, proc)

			editor(t, e)
			leave(t, e, "Caches/com.example.editor")

			r := scan(t, e, &fake{})

			for _, label := range []string{"Editor.app", "Caches/com.example.editor"} {
				f := r.find(label)

				assert.Equal(t, "Editor", f.RunningApp, label)
				assert.Contains(t, f.Note, "Editor is running. Quit it first, then scan again.", label)
				require.Error(t, r.verdict(label), "%s: the rule of a running application declares nothing", label)
			}

			assert.Empty(t, r.rules[editorID].Roots)
			assert.Contains(t, r.rules[editorID].Description, "Editor is running.")
		})
	}
}

// noProcesses is a machine whose process list cannot be read.
type noProcesses struct{}

func (noProcesses) Processes(context.Context) ([]env.Proc, error) { return nil, os.ErrPermission }

func TestWithoutAProcessListEveryApplicationCountsAsRunning(t *testing.T) {
	e := envtest.New(t)
	e.Procs = noProcesses{}

	editor(t, e)
	leave(t, e, "Caches/com.example.editor")

	r := scan(t, e, &fake{})

	f := r.find("Editor.app")
	assert.Equal(t, "an application that may be running", f.RunningApp)
	assert.Contains(t, f.Note, "The list of running processes is unavailable")
	assert.Empty(t, r.goes())
}

func TestAnApplicationTheUserCannotMoveNeedsAdministratorRights(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may move anything")
	}

	e := envtest.New(t)

	path := editor(t, e)
	leave(t, e, "Caches/com.example.editor")
	require.NoError(t, os.Chmod(path, 0o555))
	t.Cleanup(func() { _ = os.Chmod(path, 0o755) })

	r := scan(t, e, &fake{})

	assert.Equal(t, []string{"Editor.app"}, r.labels(adminID), "the bundle is listed with what needs administrator rights")
	assert.Contains(t, r.find("Editor.app").Note, "You have no right to move it")
	require.ErrorIs(t, r.verdict("Editor.app"), safedelete.ErrRequiresAdmin)

	cache := r.find("Caches/com.example.editor")
	assert.Equal(t, editorID, cache.RuleID)
	assert.Contains(t, cache.Note, "It stays as long as the application stays.")
	require.Error(t, r.verdict("Caches/com.example.editor"),
		"what belongs to an application that stays is not taken from under it")

	assert.Empty(t, r.goes())
}

// TestEngineRefusesABundleTheUserMayNotWrite shows what the engine
// itself does with such a bundle when a rule declares it anyway: its
// dry run refuses it, and so does the real run. The scan and the
// engine agree, each on its own.
func TestEngineRefusesABundleTheUserMayNotWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may move anything")
	}

	e := envtest.New(t)

	path := editor(t, e)
	stamp, err := safedelete.Stamp(path)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(path, 0o555))
	t.Cleanup(func() { _ = os.Chmod(path, 0o755) })

	item := safedelete.Item{
		Rule: core.Rule{
			ID: "uninstall-forced", Risk: core.RiskCaution, Disposal: core.DisposalTrash,
			Roots: []core.Root{{Path: e.SysPath("Applications"), Entries: []string{"Editor.app"}}},
		},
		Finding: core.Finding{RuleID: "uninstall-forced", Path: path, Disposal: core.DisposalTrash, Stamp: stamp},
	}

	engine := safedelete.New(e)
	require.ErrorIs(t, engine.Plan([]safedelete.Item{item})[0].Err, safedelete.ErrNotMovable)

	results, err := engine.Execute(context.Background(), []safedelete.Item{item}, nil)
	require.NoError(t, err)

	assert.Equal(t, safedelete.OutcomeRefused, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, safedelete.ErrNotMovable)
	assert.True(t, envtest.Exists(t, path), "the bundle is where it was")
}

// TestEngineRefusesTheLinkToAnApplicationOfMacOS: the link macOS puts
// into /Applications for Safari is protected by the engine, not only
// left out by the scan.
func TestEngineRefusesTheLinkToAnApplicationOfMacOS(t *testing.T) {
	e := envtest.New(t)

	install(t, e, "System/Applications/Safari.app", bundle{id: "com.apple.Safari"})

	link := e.SysPath("Applications", "Safari.app")
	envtest.Symlink(t, "../System/Applications/Safari.app", link)

	stamp, err := safedelete.Stamp(link)
	require.NoError(t, err)

	item := safedelete.Item{
		Rule: core.Rule{
			ID: "uninstall-forced", Risk: core.RiskCaution, Disposal: core.DisposalTrash,
			Roots: []core.Root{{Path: e.SysPath("Applications"), Entries: []string{"Safari.app"}}},
		},
		Finding: core.Finding{RuleID: "uninstall-forced", Path: link, Disposal: core.DisposalTrash, Stamp: stamp},
	}

	engine := safedelete.New(e)
	require.ErrorIs(t, engine.Plan([]safedelete.Item{item})[0].Err, safedelete.ErrProtected)

	results, err := engine.Execute(context.Background(), []safedelete.Item{item}, nil)
	require.NoError(t, err)

	assert.Equal(t, safedelete.OutcomeRefused, results[0].Outcome)
	assert.True(t, envtest.Exists(t, link))
}

func TestConfigurationKeepsAnApplication(t *testing.T) {
	e := envtest.New(t)

	editor(t, e)
	viewer := install(t, e, "Applications/Viewer.app", bundle{id: "com.example.viewer"})
	install(t, e, "Applications/Third.app", bundle{id: "org.third.app"})
	leave(t, e, "Caches/com.example.editor", "Caches/com.example.viewer", "Caches/org.third.app", "Logs/org.third.app")

	cfg := config.Config{
		Rules:   map[string]bool{editorID: false},
		Exclude: []string{viewer, e.HomePath("Library", "Logs", "org.third.app")},
	}

	r := scanWith(t, e, cfg, &fake{})

	assert.Empty(t, r.labels(editorID), "a rule switched off reports nothing")
	assert.Empty(t, r.labels(viewerID), "an excluded application is not offered")
	assert.Contains(t, r.rules, editorID, "the rule is still known, so the configuration stays valid")
	assert.ElementsMatch(t, []string{"Third.app", "Caches/org.third.app"}, r.labels("uninstall-org-third-app"),
		"an excluded entry is left out of the list")
	assert.False(t, r.has("Caches/com.example.editor"), "leftovers of a kept application are not orphans either")
}

func TestLaunchAgents(t *testing.T) {
	const (
		idle    = "LaunchAgents/com.example.editor.idle.plist"
		loaded  = "LaunchAgents/com.example.editor.loaded.plist"
		running = "LaunchAgents/com.example.editor.running.plist"
	)

	fixture := func(t *testing.T) env.Env {
		t.Helper()

		e := envtest.New(t)
		editor(t, e)

		for _, name := range []string{"idle", "loaded", "running"} {
			writeAgent(t, e.HomePath("Library", "LaunchAgents", "com.example.editor."+name+".plist"),
				"agent."+name, "/usr/local/bin/"+name)
		}

		return e
	}

	t.Run("a list goes only when launchd does not have its agent loaded", func(t *testing.T) {
		r := scan(t, fixture(t), &fake{loaded: map[string]int{"agent.loaded": 0, "agent.running": 812}})

		require.NoError(t, r.verdict(idle))
		assert.NotContains(t, r.find(idle).Note, "loaded")

		// Loaded and without a process at the moment: the usual state
		// of an updater launchd starts on a schedule. It stays.
		f := r.find(loaded)
		assert.Equal(t, "the launch agent agent.loaded", f.RunningApp)
		assert.Contains(t, f.Note, "launchd has the agent agent.loaded loaded. Quit the application or switch it off "+
			"in the startup items first, then scan again.")
		require.ErrorIs(t, r.verdict(loaded), safedelete.ErrNotDeclared)

		f = r.find(running)
		assert.Equal(t, "the launch agent agent.running", f.RunningApp)
		assert.Contains(t, f.Note, "launchd has the agent agent.running running (process 812).")
		require.ErrorIs(t, r.verdict(running), safedelete.ErrNotDeclared)
	})

	t.Run("nothing goes when launchd cannot be asked", func(t *testing.T) {
		r := scan(t, fixture(t), &fake{noLaunchd: true})

		for _, label := range []string{idle, loaded, running} {
			assert.Contains(t, r.find(label).Note, "could not ask launchd")
			require.Error(t, r.verdict(label), label)
		}

		require.NoError(t, r.verdict("Editor.app"), "the application itself is not held back by that")
	})
}

func TestSystemWideLeftoversAreListedAndNeverRemoved(t *testing.T) {
	e := envtest.New(t)

	editor(t, e)

	for _, rel := range []string{
		"Library/Application Support/Editor/license",
		"Library/Application Support/com.example.editor/data",
		"Library/Caches/com.example.editor/data",
		"Library/Preferences/com.example.editor.plist",
		"Library/Logs/Editor/log",
		"Library/PrivilegedHelperTools/com.example.editor.helper",
		"Library/Application Support/Somebody Else/data",
	} {
		envtest.Write(t, e.SysPath(filepath.FromSlash(rel)), 2048)
	}

	writeAgent(t, e.SysPath("Library", "LaunchDaemons", "com.example.editor.daemon.plist"),
		"com.example.editor.daemon", "/usr/local/bin/editord")
	writeAgent(t, e.SysPath("Library", "LaunchAgents", "any.name.plist"),
		"any.name", "/Applications/Editor.app/Contents/MacOS/main")

	r := scan(t, e, &fake{})

	want := []string{
		"/Library/Application Support/Editor", "/Library/Application Support/com.example.editor",
		"/Library/Caches/com.example.editor", "/Library/Preferences/com.example.editor.plist", "/Library/Logs/Editor",
		"/Library/PrivilegedHelperTools/com.example.editor.helper",
		"/Library/LaunchDaemons/com.example.editor.daemon.plist", "/Library/LaunchAgents/any.name.plist",
	}

	assert.ElementsMatch(t, want, r.labels(adminID))
	assert.Equal(t, []string{"Editor.app"}, r.labels(editorID))
	assert.Equal(t, []string{"Editor.app"}, r.goes())

	for _, label := range want {
		require.ErrorIs(t, r.verdict(label), safedelete.ErrRequiresAdmin, label)
		assert.Contains(t, r.find(label).Note, "needs administrator rights. broom does not use them.", label)
	}

	rule := r.rules[adminID]
	assert.True(t, rule.RequiresAdmin)
	assert.Equal(t, catAdmin, rule.Category)
}

func TestOrphans(t *testing.T) {
	e := envtest.New(t, env.Proc{PID: 5, Path: "/opt/tool/bin/tool", BundleID: "com.running.tool"})

	install(t, e, "Applications/Editor.app", bundle{
		id: "com.example.editor", helpers: []string{"com.example.editor.helper", "org.embedded.Updater"},
	})
	install(t, e, "Applications/Discord.app", bundle{id: "com.hnc.Discord"})

	orphans := []string{
		"Application Support/com.gone.painter",
		"Caches/com.gone.painter",
		"Preferences/com.gone.painter.plist",
		"Containers/com.gone.painter.ShareExtension", // an extension goes with its application
		"Saved Application State/org.oldtool.Player.savedState",
		"HTTPStorages/io.vanished.app.binarycookies",
	}
	leave(t, e, orphans...)

	leave(t, e,
		"Preferences/com.lonely.settings.plist",           // a preferences file alone proves nothing
		"Caches/com.apple.helpd",                          // a component of macOS
		"Containers/com.example.editor.helper.xpc",        // extends a helper of an installed application
		"Caches/com.example.retired",                      // its developer still has something installed
		"Caches/org.embedded.Updater.cache",               // extends a bundle inside an installed application
		"Caches/net.portable.tool",                        // Spotlight knows it elsewhere
		"Caches/net.portable.tool.helper",                 // or what it extends
		"Caches/net.portable.other",                       // or its developer
		"Caches/com.running.tool",                         // a process with that identifier runs
		"Caches/com.loaded.agent",                         // launchd has an agent of it loaded
		"Caches/jetbrains.go.251",                         // not a domain name written backwards
		"Caches/com.discord.discord.ShipIt",               // shares a telling word with an installed application
		"Caches/org.sparkle-project.Sparkle.Updater",      // a library applications embed
		"Caches/com.github.Electron",                      // the name a framework gives what did not set one
		"HTTPStorages/com.openai.codex",                   // a command line tool of that name is on PATH
		"Caches/org.example.Disk-Usage.gui",               // a Homebrew formula carries one of its labels as its name
		"Caches/net.tooling.Ripgrep-Helper",               // or a telling word of one
		"Caches/org.swift.swiftpm",                        // or the label of its developer: the command is "swift"
		"Caches/SomeTool",                                 // not an identifier at all
		"Caches/zoom.us",                                  // too short to be told from a file name
		"Application Scripts/TEAM123456.com.gone.painter", // an application group: owner unknown
		"Group Containers/group.com.gone.painter",
		"Caches/com.gone.excluded",
	)
	writeAgent(t, e.HomePath("Library", "LaunchAgents", "com.gone.painter.agent.plist"), "com.gone.painter.agent", "/x")

	cfg := config.Config{Exclude: []string{e.HomePath("Library", "Caches", "com.gone.excluded")}}
	f := &fake{
		known:  []string{"net.portable.tool"},
		loaded: map[string]int{"com.loaded.agent.daemon": 0},
		// "app" says nothing about whose a name is.
		tools: []string{"Codex", "disk-usage", "ripgrep", "app", "swift"},
	}

	r := scanWith(t, e, cfg, f)

	assert.ElementsMatch(t, orphans, r.labels(orphansID))

	painter := r.find("Caches/com.gone.painter")
	assert.Equal(t, "No installed application, and none of their helpers, has the bundle identifier com.gone.painter, "+
		"and Spotlight knows nothing with it anywhere on this Mac.", painter.Note)
	assert.Equal(t, core.RiskCaution, painter.Risk)
	assert.False(t, painter.Preselected())

	rule := r.rules[orphansID]
	assert.Equal(t, core.RiskCaution, rule.Risk)
	assert.NotEmpty(t, rule.Caution)
	assert.Empty(t, r.covers(orphansID), "outside the interface no orphan is declared")

	t.Run("the interface gets a rule that declares exactly them", func(t *testing.T) {
		sv, err := newSurvey(context.Background(), e, cfg, f, withSpotlight)
		require.NoError(t, err)

		p := sv.orphanPlan()
		require.Len(t, p.rules, 1)

		findings, err := measure(context.Background(), p.items, func(ui.ScanEvent) {})
		require.NoError(t, err)
		require.Len(t, findings, len(orphans))

		engine := safedelete.New(e)

		for _, finding := range findings {
			checks := engine.Plan([]safedelete.Item{{Rule: p.rules[0], Finding: finding}})
			require.NoError(t, checks[0].Err, finding.Label())
		}

		// The same rule covers nothing else in the same folders.
		other := r.find("Editor.app")
		other.Path = e.HomePath("Library", "Caches", "com.apple.helpd")
		other.Stamp, err = safedelete.Stamp(other.Path)
		require.NoError(t, err)

		checks := engine.Plan([]safedelete.Item{{Rule: p.rules[0], Finding: other}})
		require.ErrorIs(t, checks[0].Err, safedelete.ErrNotDeclared)
	})

	t.Run("without Spotlight the note says what is not ruled out", func(t *testing.T) {
		r := scan(t, e, &fake{noSearch: true})

		assert.Contains(t, r.find("Caches/com.gone.painter").Note,
			"Spotlight could not be asked, so an application outside the Applications folders is not ruled out.")
		assert.True(t, r.has("Caches/net.portable.tool"), "and nothing says that this one is installed elsewhere")
	})

	t.Run("the rule can be switched off", func(t *testing.T) {
		r := scanWith(t, e, config.Config{Rules: map[string]bool{orphansID: false, adminID: false}}, f)

		assert.Empty(t, r.labels(orphansID))
	})
}

func TestNamesWithPatternCharactersAreDeclaredLiterally(t *testing.T) {
	e := envtest.New(t)

	install(t, e, "Applications/Edit[or] *.app", bundle{id: "com.example.editor"})
	install(t, e, "Applications/Editor X.app", bundle{id: "com.example.x"})
	leave(t, e, "Caches/com.example.editor.[cache]*", "Caches/com.example.editor.c")

	r := scan(t, e, &fake{})

	require.NoError(t, r.verdict("Edit[or] *.app"))
	require.NoError(t, r.verdict("Caches/com.example.editor.[cache]*"))

	// The rule of the first application does not match the second by
	// accident of a pattern.
	other := r.find("Editor X.app")
	checks := r.engine.Plan([]safedelete.Item{{Rule: r.rules[editorID], Finding: other}})
	require.ErrorIs(t, checks[0].Err, safedelete.ErrNotDeclared)
}

func TestLinksInTheLibraryAreNotFollowed(t *testing.T) {
	e := envtest.New(t)

	editor(t, e)
	envtest.Write(t, e.SysPath("Volumes", "Other", "Caches", "com.example.editor", "data"), 4096)
	envtest.Symlink(t, e.SysPath("Volumes", "Other", "Caches"), e.HomePath("Library", "Caches"))

	// A leftover that is itself a link goes as a link.
	envtest.Write(t, e.HomePath("Documents", "projects", "thesis.txt"), 256*1024)
	envtest.Symlink(t, e.HomePath("Documents", "projects"), e.HomePath("Library", "Application Support", "Editor"))

	r := scan(t, e, &fake{})

	assert.False(t, r.has("Caches/com.example.editor"), "a folder that is a link is not looked into")

	link := r.find("Application Support/Editor")
	assert.Less(t, link.Size, int64(64*1024), "the link is measured, not what it leads to")
	assert.Equal(t, int64(1), link.Files, "and counted as the one entry it is")
	require.NoError(t, r.verdict("Application Support/Editor"))
}

func TestUnreadableFolderIsReported(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}

	e := envtest.New(t)

	editor(t, e)
	leave(t, e, "Containers/com.example.editor", "Caches/com.example.editor/deep")

	containers := e.HomePath("Library", "Containers")
	inner := e.HomePath("Library", "Caches", "com.example.editor", "deep")

	require.NoError(t, os.Chmod(containers, 0o000))
	require.NoError(t, os.Chmod(inner, 0o000))
	t.Cleanup(func() {
		_ = os.Chmod(containers, 0o755)
		_ = os.Chmod(inner, 0o755)
	})

	r := scan(t, e, &fake{})

	denied := r.find("Containers")
	assert.Equal(t, containers, denied.Path)
	assert.Equal(t, core.AccessNone, denied.Access)
	assert.Equal(t, core.FullDiskAccessHint, denied.Note)
	assert.False(t, denied.Selectable())

	partial := r.find("Caches/com.example.editor")
	assert.Equal(t, core.AccessPartial, partial.Access)
	assert.Contains(t, partial.Note, "its size is a lower bound")
}

// A leftover that cannot be listed itself is "no access" and cannot be
// ticked; nor can one that can be read only in part: everything goes to
// the Trash, and the move refuses a folder it cannot look through. An
// application whose own bundle is partly readable says so on its row.
func TestLeftoversThatCannotBeReadInFull(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}

	e := envtest.New(t)

	app := editor(t, e)
	leave(t, e, "Logs/com.example.editor", "Caches/com.example.editor/deep", "Preferences/com.example.editor.plist")
	envtest.Write(t, filepath.Join(app, "Contents", "Resources", "shut", "x"), 4096)

	closed := e.HomePath("Library", "Logs", "com.example.editor")
	inner := e.HomePath("Library", "Caches", "com.example.editor", "deep")
	shut := filepath.Join(app, "Contents", "Resources", "shut")

	for _, dir := range []string{closed, inner, shut} {
		require.NoError(t, os.Chmod(dir, 0o000))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	}

	r := scan(t, e, &fake{})

	denied := r.find("Logs/com.example.editor")
	assert.Equal(t, core.AccessNone, denied.Access)
	assert.Equal(t, core.PermissionsHint, denied.Note)

	partial := r.find("Caches/com.example.editor")
	assert.Equal(t, core.AccessPartial, partial.Access)

	prefs := r.find("Preferences/com.example.editor.plist")

	var p plan
	for _, f := range []core.Finding{denied, partial, prefs} {
		p.items = append(p.items, item{path: f.Path, state: stateGoes, ruleID: f.RuleID})
	}

	roots := groupApp([]core.Finding{denied, partial, prefs}, r.rules, p)
	require.Len(t, roots, 1)

	leaves := map[string]*ui.Node{}
	for _, n := range roots[0].Children {
		leaves[n.Label] = n
	}

	assert.True(t, leaves[denied.Label()].Disabled)
	assert.Equal(t, "no access", leaves[denied.Label()].Badge)
	assert.False(t, leaves[denied.Label()].Checked)

	assert.True(t, leaves[partial.Label()].Disabled)
	assert.False(t, leaves[partial.Label()].Checked)
	assert.Equal(t, "partly readable", leaves[partial.Label()].Badge)

	assert.True(t, leaves[prefs.Label()].Checked)
	assert.Empty(t, roots[0].Badge, "the application itself can go")

	var bundle core.Finding

	for _, f := range r.findings {
		if f.Path == app {
			bundle = f
		}
	}

	require.Equal(t, core.AccessPartial, bundle.Access)

	p.items = append(p.items, item{path: app, state: stateGoes, ruleID: bundle.RuleID, bundle: true})
	roots = groupApp([]core.Finding{bundle, prefs}, r.rules, p)
	require.Len(t, roots, 1)
	assert.Equal(t, "partly readable", roots[0].Badge, "what keeps the application says so")
}

// A leftover of root's (one a command run with sudo made) cannot be
// moved to the Trash: its row says so and cannot be ticked, instead of
// being ticked and refused. The scan is made to see the test's folders
// as another user's.
func TestAnotherUsersLeftover(t *testing.T) {
	e := envtest.New(t)

	editor(t, e)
	leave(t, e, "Caches/com.example.editor")
	fsscantest.AsAnotherUser(t)

	r := scan(t, e, &fake{})

	leftover := r.find("Caches/com.example.editor")
	assert.Equal(t, core.AccessHeld, leftover.Access)

	n := leaf(&leftover, item{path: leftover.Path, state: stateGoes, ruleID: leftover.RuleID})
	assert.True(t, n.Disabled)
	assert.Equal(t, "another user's", n.Badge)
}

func TestScanReportsProgress(t *testing.T) {
	e := envtest.New(t)

	editor(t, e)
	leave(t, e, "Caches/com.example.editor", "Logs/com.example.editor")

	var (
		events []ui.ScanEvent
		seen   int
	)

	m := &Module{facts: func(env.Env) facts { return &fake{} }}

	findings, err := m.Scan(context.Background(), module.ScanOptions{Env: e}, func(ev ui.ScanEvent) {
		events = append(events, ev)

		if ev.Finding != nil {
			seen++
		}
	})
	require.NoError(t, err)

	require.NotEmpty(t, events)
	assert.Equal(t, 3, events[0].Total, "the first event says how much there is to measure")

	last := events[len(events)-1]
	assert.Equal(t, 3, last.Done)
	assert.Equal(t, len(findings), seen, "every finding is announced")
}

// TestScanThenUninstall is the whole way of one application: scan,
// take what its rule covers the way the command line does, and check
// what went, what stayed, and what the log says.
func TestScanThenUninstall(t *testing.T) {
	e := envtest.New(t)

	editor := editor(t, e)
	// Of the same team, under another developer label: what is named
	// after the editor stays the editor's.
	viewer := install(t, e, "Applications/Viewer.app", bundle{id: "org.viewers.viewer"})
	leave(t, e,
		"Application Support/Editor", "Caches/com.example.editor", "Preferences/com.example.editor.plist",
		"Preferences/ByHost/com.example.editor.0A1B2C3D-0000-4000-8000-00000000C0DE.plist",
		"Group Containers/TEAM123456.editor", "Group Containers/TEAM123456.suite",
		"Caches/org.viewers.viewer", "Caches/com.gone.painter", "Application Support/com.gone.painter",
	)
	envtest.Write(t, e.SysPath("Library", "Application Support", "Editor", "license"), 100)
	envtest.Write(t, e.HomePath("Documents", "thesis.docx"), 4096)
	writeAgent(t, e.HomePath("Library", "LaunchAgents", "com.example.editor.sync.plist"), "com.example.editor.sync", "/x")
	writeAgent(t, e.HomePath("Library", "LaunchAgents", "com.example.editor.idle.plist"), "com.example.editor.idle", "/x")

	f := &fake{
		sigs: map[string]signature{
			editor: {team: "TEAM123456", groups: []string{"TEAM123456.editor", "TEAM123456.suite"}},
			viewer: {team: "TEAM123456", groups: []string{"TEAM123456.suite"}},
		},
		loaded: map[string]int{"com.example.editor.sync": 0},
	}

	r := scan(t, e, f)
	results := r.uninstall()

	for _, res := range results {
		if res.Outcome == safedelete.OutcomeTrashed {
			assert.True(t, envtest.Exists(t, res.TrashPath), "%s is in the Trash", res.TrashPath)
			assert.True(t, inside(res.TrashPath, e.TrashDir()))
		}
	}

	assert.ElementsMatch(t, []string{
		"Editor.app", "Application Support/Editor", "Caches/com.example.editor",
		"Preferences/com.example.editor.plist",
		"Preferences/ByHost/com.example.editor.0A1B2C3D-0000-4000-8000-00000000C0DE.plist",
		"Group Containers/TEAM123456.editor", "LaunchAgents/com.example.editor.idle.plist",
	}, trashed(results))

	gone := []string{
		editor, e.HomePath("Library", "Application Support", "Editor"),
		e.HomePath("Library", "Caches", "com.example.editor"),
		e.HomePath("Library", "Preferences", "com.example.editor.plist"),
		e.HomePath("Library", "Group Containers", "TEAM123456.editor"),
	}
	for _, path := range gone {
		assert.False(t, envtest.Exists(t, path), "%s went", path)
	}

	stays := []string{
		viewer,
		e.HomePath("Library", "Group Containers", "TEAM123456.suite"),          // the viewer uses it
		e.HomePath("Library", "LaunchAgents", "com.example.editor.sync.plist"), // launchd has its agent loaded
		e.SysPath("Library", "Application Support", "Editor", "license"),       // needs administrator rights
		e.HomePath("Library", "Caches", "org.viewers.viewer"),
		e.HomePath("Library", "Caches", "com.gone.painter"), // an orphan is nobody's to take along
		e.HomePath("Documents", "thesis.docx"),
		e.SysPath("Applications"), e.HomePath("Library", "Caches"), e.HomePath("Library", "Preferences"),
	}
	for _, path := range stays {
		assert.True(t, envtest.Exists(t, path), "%s stays", path)
	}

	log, err := os.ReadFile(safedelete.LogPath(e))
	require.NoError(t, err)
	assert.Contains(t, string(log), `"module":"uninstall"`)
	assert.Contains(t, string(log), `"rule":"`+editorID+`"`)
	assert.Contains(t, string(log), `"result":"trashed"`)

	// Scanned again, the application is gone and what it left where
	// broom may not go is all that reminds of it.
	again := scan(t, e, f)
	assert.NotContains(t, again.rules, editorID)
	assert.False(t, again.has("Editor.app"))
}

func TestAnApplicationInAFolderGoesFromThatFolder(t *testing.T) {
	e := envtest.New(t)

	path := install(t, e, "Applications/Utilities/Disk Tool.app", bundle{id: "com.example.disktool"})
	install(t, e, "Applications/Utilities/Other Tool.app", bundle{id: "com.example.othertool"})

	r := scan(t, e, &fake{})
	rule := r.rules["uninstall-com-example-disktool"]

	assert.Equal(t, []core.Root{{Path: e.SysPath("Applications", "Utilities"), Entries: []string{"Disk Tool.app"}}},
		rule.Roots, "the folder is the root, the bundle its only entry")

	results, err := r.engine.Execute(context.Background(),
		[]safedelete.Item{{Rule: rule, Finding: r.find("Disk Tool.app")}}, nil)
	require.NoError(t, err)

	assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome)
	assert.False(t, envtest.Exists(t, path))
	assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Utilities", "Other Tool.app")))
	assert.True(t, envtest.Exists(t, e.SysPath("Applications", "Utilities")), "the folder itself stays")

	// The folder is not something a rule of this module can take.
	folder := r.find("Other Tool.app")
	folder.Path = e.SysPath("Applications", "Utilities")
	folder.Stamp, err = safedelete.Stamp(folder.Path)
	require.NoError(t, err)

	checks := r.engine.Plan([]safedelete.Item{{Rule: r.rules["uninstall-com-example-othertool"], Finding: folder}})
	require.Error(t, checks[0].Err)
}
