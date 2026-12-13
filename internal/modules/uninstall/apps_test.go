package uninstall

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

func TestModuleIdentity(t *testing.T) {
	m := New()

	assert.Equal(t, module.Info{
		ID:          "uninstall",
		Title:       "Uninstall applications",
		Description: "An application and everything it left in your Library, moved to the Trash",
		Order:       20,
	}, m.Info())

	_, writesRules := m.(module.RuleScanner)
	assert.True(t, writesRules, "the command line takes the rules from the scan")
}

func names(apps []*app) []string {
	out := make([]string, 0, len(apps))
	for _, a := range apps {
		out = append(out, a.name)
	}

	return out
}

func appNamed(t *testing.T, apps []*app, name string) *app {
	t.Helper()

	for _, a := range apps {
		if a.name == name {
			return a
		}
	}

	t.Fatalf("no application %q among %v", name, names(apps))

	return nil
}

func TestDiscoverListsBothApplicationsFoldersAndTheFoldersInside(t *testing.T) {
	e := envtest.New(t)

	install(t, e, "Applications/Zeta.app", bundle{id: "com.example.zeta", name: "Zeta", version: "1.0"})
	install(t, e, "Applications/Utilities/Disk Tool.app", bundle{id: "com.example.disktool", version: "2.1", binary: true})
	install(t, e, "Applications/Vendor/Suite/Deep.app", bundle{id: "com.vendor.deep"})
	install(t, e, "Applications/Vendor/Suite/More/TooDeep.app", bundle{id: "com.vendor.toodeep"})
	install(t, e, "Applications/Suite 2.5/Dotted.app", bundle{id: "com.vendor.dotted"})
	install(t, e, "Applications/Web Apps.localized/Shim.app", bundle{id: "com.vendor.shim"})
	install(t, e, "Applications/Reader.plugin/Contents/Inside.app", bundle{id: "com.vendor.inside"})
	install(t, e, "Users/test/Applications/alpha.app", bundle{id: "com.example.alpha", store: true})
	install(t, e, "Applications/.Hidden.app", bundle{id: "com.example.hidden"})
	install(t, e, "Applications/Zeta.app/Contents/Resources/Inner.app", bundle{id: "com.example.zeta.inner"})
	envtest.Write(t, e.SysPath("Applications", "readme.txt"), 10)
	envtest.Write(t, e.SysPath("Applications", "Broken.app", "Contents", "Info.plist"), 300)

	apps := discover(e)

	assert.Equal(t, []string{"alpha", "Broken", "Deep", "Disk Tool", "Dotted", "Shim", "Zeta"}, names(apps),
		"sorted by name without regard to case; hidden entries, files, other packages "+
			"and what lies too deep are left out")

	zeta := appNamed(t, apps, "Zeta")
	assert.Equal(t, e.SysPath("Applications", "Zeta.app"), zeta.path)
	assert.Equal(t, "com.example.zeta", zeta.id)
	assert.Equal(t, "1.0", zeta.version)
	assert.Equal(t, []string{"com.example.zeta.inner"}, zeta.helpers, "a bundle inside is a helper, not an application")
	assert.False(t, zeta.store)
	assert.False(t, zeta.locked)

	tool := appNamed(t, apps, "Disk Tool")
	assert.Equal(t, "com.example.disktool", tool.id, "a binary Info.plist is read like an XML one")
	assert.Equal(t, "2.1", tool.version)

	assert.True(t, appNamed(t, apps, "alpha").store, "a receipt marks an application from the App Store")

	broken := appNamed(t, apps, "Broken")
	assert.Empty(t, broken.id, "an Info.plist that cannot be read leaves the name and nothing else")
	assert.Equal(t, "uninstall-broken", broken.ruleID)
}

func TestDiscoverReadsTheNamesAnApplicationGoesBy(t *testing.T) {
	e := envtest.New(t)

	install(t, e, "Applications/Visual Studio Code.app", bundle{id: "com.microsoft.VSCode", name: "Code"})

	a := discover(e)[0]

	assert.Equal(t, "Visual Studio Code", a.name)
	assert.Equal(t, []string{"visual studio code", "code"}, a.names)
}

func TestALinkIsListedReadAndNeverOffered(t *testing.T) {
	e := envtest.New(t)

	target := install(t, e, "Volumes/Other/Apps/Linked.app", bundle{id: "com.example.linked", version: "9"})
	envtest.Symlink(t, target, e.SysPath("Applications", "Linked.app"))

	// A whole Applications folder that is a link is not looked into.
	install(t, e, "Volumes/Other/UserApps/Hidden.app", bundle{id: "com.example.hidden"})
	envtest.Symlink(t, e.SysPath("Volumes", "Other", "UserApps"), e.HomePath("Applications"))

	apps := discover(e)

	require.Equal(t, []string{"Linked"}, names(apps))
	assert.True(t, apps[0].link)
	assert.Equal(t, "com.example.linked", apps[0].id,
		"what the bundle says about itself is read through the link: the application is installed")
	assert.Equal(t, "9", apps[0].version)
	assert.False(t, apps[0].locked, "whether it could be moved is not asked: a link is never offered")

	leave(t, e, "Caches/com.example.linked")

	r := scan(t, e, &fake{})
	assert.Empty(t, r.findings, "neither the link nor what the application keeps is reported: %v", r.all())
	assert.NotContains(t, r.rules, "uninstall-com-example-linked")
}

func TestHelpersAreTheDevelopersOwnBundles(t *testing.T) {
	e := envtest.New(t)

	install(t, e, "Applications/Editor.app", bundle{id: "com.example.editor", helpers: []string{
		"com.example.editor.helper", "com.example.shared-agent", "org.sparkle-project.Updater",
	}})

	a := discover(e)[0]

	assert.Equal(t, []string{"com.example.editor.helper", "com.example.shared-agent"}, a.helpers)
	assert.Contains(t, a.inner, "org.sparkle-project.Updater",
		"another developer's bundle inside counts as installed, and nothing is attributed by it")
}

func TestRuleIDsAreUniqueStableAndWellFormed(t *testing.T) {
	e := envtest.New(t)

	install(t, e, "Applications/Editor.app", bundle{id: "com.example.Editor"})
	install(t, e, "Users/test/Applications/Editor copy.app", bundle{id: "com.example.Editor"})
	install(t, e, "Applications/Orphans.app", bundle{id: "orphans"})
	install(t, e, "Applications/Über Tool (2).app", bundle{})

	apps := discover(e)
	ids := make(map[string]string)
	form := regexp.MustCompile(`^uninstall-[a-z0-9]+(-[a-z0-9]+)*$`)

	for _, a := range apps {
		assert.Regexp(t, form, a.ruleID)
		assert.Empty(t, ids[a.ruleID], "two applications share the rule %s", a.ruleID)

		ids[a.ruleID] = a.path
	}

	assert.Equal(t, e.SysPath("Applications", "Editor.app"), ids["uninstall-com-example-editor"])
	assert.Equal(t, e.HomePath("Applications", "Editor copy.app"), ids["uninstall-com-example-editor-2"])
	assert.Equal(t, e.SysPath("Applications", "Orphans.app"), ids["uninstall-orphans-2"],
		"an application cannot take the ID of a rule that stands for none")
	assert.Contains(t, ids, "uninstall-ber-tool-2")
}

func TestRulesListsEveryApplicationWithoutRunningATool(t *testing.T) {
	e := envtest.New(t, env.Proc{PID: 7, Path: "/Applications/Editor.app/Contents/MacOS/main"})

	editor(t, e)
	install(t, e, "Applications/Viewer.app", bundle{id: "com.example.viewer"})
	install(t, e, "System/Applications/Safari.app", bundle{id: "com.apple.Safari"})
	envtest.Symlink(t, "../System/Applications/Safari.app", e.SysPath("Applications", "Safari.app"))
	leave(t, e, "Caches/com.example.editor", "Preferences/com.example.editor.plist")

	rules := New().Rules(e)
	ids := make([]string, 0, len(rules))
	byID := make(map[string]core.Rule)

	for _, r := range rules {
		ids = append(ids, r.ID)
		byID[r.ID] = r

		assert.Equal(t, core.RiskCaution, r.Risk, "nothing of this module is ever taken without being named")
		assert.NotEmpty(t, r.Caution)
		assert.Equal(t, core.DisposalTrash, r.Disposal, "applications and their data go to the Trash")
		assert.NotEmpty(t, r.Title)
		assert.NotEmpty(t, r.Description)
	}

	assert.Equal(t, []string{editorID, viewerID, adminID, orphansID}, ids,
		"one rule per application that could ever go, then the two that stand for none")

	assert.True(t, byID[adminID].RequiresAdmin)
	assert.Empty(t, byID[orphansID].Roots, "the orphans are not declared outside the interface")

	// Rules is what the disk alone tells: it does not ask which
	// processes run. The scan does, and writes the rule again.
	assert.Equal(t, []core.Root{
		{Path: e.HomePath("Library", "Caches"), Entries: []string{"com.example.editor"}},
		{Path: e.HomePath("Library", "Preferences"), Entries: []string{`com.example.editor.plist`}},
		{Path: e.SysPath("Applications"), Entries: []string{"Editor.app"}},
	}, byID[editorID].Roots)

	r := scan(t, e, &fake{})
	assert.Empty(t, r.rules[editorID].Roots, "the scan sees that the application is running")
}

func TestVendor(t *testing.T) {
	for id, want := range map[string]string{
		"com.example.Editor":           "com.example",
		"com.example.editor.helper":    "com.example",
		"com.example":                  "",
		"zoom.us":                      "",
		"com.apple.dt.Xcode":           "com.apple.dt",
		"com.apple.Safari":             "",
		"jp.co.canon.ij.scanutility2":  "jp.co.canon",
		"com.github.Electron":          "",
		"com.github.someone.Tool":      "com.github.someone",
		"com.googlecode.iterm2":        "",
		"UK.CO.Example.Thing":          "uk.co.example",
		"org.whispersystems.signal-ds": "org.whispersystems",
	} {
		assert.Equal(t, want, vendor(id), id)
	}
}

func TestMovable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may move anything")
	}

	e := envtest.New(t)
	path := editor(t, e)

	assert.True(t, movable(path))

	// A bundle the user may not write to cannot be moved to another
	// folder: its ".." entry would change. That is what a bundle owned
	// by root looks like to everyone else.
	require.NoError(t, os.Chmod(path, 0o555))
	t.Cleanup(func() { _ = os.Chmod(path, 0o755) })

	assert.False(t, movable(path))
	assert.True(t, discover(e)[0].locked)

	require.NoError(t, os.Chmod(path, 0o755))
	require.NoError(t, os.Chmod(filepath.Dir(path), 0o555))
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(path), 0o755) })

	assert.False(t, movable(path), "nor can anything leave a folder the user may not write to")
}

func TestPropertyListsThatAreTooLargeOrBrokenAreNotRead(t *testing.T) {
	dir := t.TempDir()

	read := func(name string) bool {
		_, ok := readPlist(filepath.Join(dir, name))

		return ok
	}

	envtest.Write(t, filepath.Join(dir, "huge.plist"), maxPlist+1)
	assert.False(t, read("huge.plist"))
	assert.False(t, read("missing.plist"))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.plist"), []byte("<plist><dict><key>"), 0o644))
	assert.False(t, read("bad.plist"))

	require.NoError(t, os.WriteFile(filepath.Join(dir, "list.plist"), []byte("<plist><array/></plist>"), 0o644))
	assert.False(t, read("list.plist"), "a property list that is not a dictionary says nothing here")

	require.NoError(t, os.Mkdir(filepath.Join(dir, "folder.plist"), 0o755))
	assert.False(t, read("folder.plist"))
}

func TestAnInfoPlistIsReadThroughALinkAndOnlyAsText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Info.plist")

	require.NoError(t, os.WriteFile(path, []byte(`<plist version="1.0"><dict>`+
		`<key>CFBundleIdentifier</key><string>com.example.editor</string>`+
		`<key>CFBundleShortVersionString</key><string>2.1</string>`+
		`<key>CFBundleVersion</key><integer>210</integer>`+
		`<key>CFBundleName</key><array><string>Editor</string></array>`+
		`</dict></plist>`), 0o644))

	want := info{ID: "com.example.editor", Short: "2.1"}

	in, ok := readInfo(path)
	require.True(t, ok)
	assert.Equal(t, want, in, "a number or a list where text belongs reads as nothing, the rest as ever")

	link := filepath.Join(dir, "Link.plist")
	require.NoError(t, os.Symlink(path, link))

	in, ok = readInfo(link)
	require.True(t, ok, "an Info.plist behind a link is read, as it always was")
	assert.Equal(t, want, in)
}

func TestApplicationOfAnotherPlatformKeepsItsInfoInAWrapper(t *testing.T) {
	e := envtest.New(t)

	writeInfo(t, e.SysPath("Applications", "Phone Game.app", "Wrapper", "Game.app", "Info.plist"),
		bundle{id: "com.example.phonegame", version: "3.0"})

	a := discover(e)[0]

	assert.Equal(t, "com.example.phonegame", a.id)
	assert.Equal(t, "3.0", a.version)
}

func TestScanStopsWhenCanceled(t *testing.T) {
	e := envtest.New(t)
	editor(t, e)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := (&Module{}).ScanRules(ctx, module.ScanOptions{Env: e}, func(ui.ScanEvent) {})
	assert.ErrorIs(t, err, context.Canceled)
}
