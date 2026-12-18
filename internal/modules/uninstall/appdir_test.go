package uninstall

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// Where a cask put its application is the appdir of its config.json, as
// Homebrew reads it: "explicit", then "env" (HOMEBREW_CASK_OPTS, most
// often --appdir=~/Applications), then "default". The command that
// clears the record of a cask whose application is gone,
// brew uninstall --cask --force, is printed only when broom has
// established that the application is not installed.

const (
	viewerRecord = "/opt/homebrew/Caskroom/viewer"
	viewerCask   = `[{"app":["Viewer.app"]}]`
)

// The fixture of the review: HOMEBREW_CASK_OPTS put the application into
// ~/Applications. It was listed without its cask, its record as one
// whose application is gone, with brew uninstall --cask --force, which
// removes the application that is installed. It is the application of
// its cask, and goes with its record like any cask that is nothing but
// its application.
func TestACaskInstalledWithAppdirInTheHomeFolder(t *testing.T) {
	e := envtest.New(t)
	app := install(t, e, "Users/test/Applications/Viewer.app", bundle{id: "com.example.viewer", name: "Viewer"})
	record := writeCask(t, e, caskFixture{
		token: "viewer", receipt: artifactsReceipt(viewerCask),
		config: `{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},"explicit":{}}`,
	})

	r := scan(t, e, &fake{})

	rec := r.find(viewerRecord)
	assert.Equal(t, viewerID, rec.RuleID, "the record is listed with its application, not as an orphan")
	assert.Empty(t, rec.Stays)
	assert.NotContains(t, rec.Note, "--force")
	assert.Contains(t, r.rules[viewerID].Description, "Installed with Homebrew as the cask viewer.")
	assert.Contains(t, r.covers(viewerID), viewerRecord)
	assert.NotContains(t, r.labels(orphansID), viewerRecord)

	results := r.uninstallRule(viewerID)
	assert.ElementsMatch(t, []string{"Viewer.app", viewerRecord}, trashed(results))
	assert.NoDirExists(t, app)
	assert.NoDirExists(t, record)

	restoreAll(t, e)
	assert.DirExists(t, app)
	assert.DirExists(t, record)
}

// "explicit" names another folder, alone or before "env": the
// application is the one there, and one of the same name in the folder
// "env" names is not the cask's.
func TestExplicitComesBeforeEnv(t *testing.T) {
	for name, config := range map[string]string{
		"explicit alone": `{"default":{"appdir":"/Applications"},"env":{},"explicit":{"appdir":"/Applications/Work"}}`,
		"explicit and env": `{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},` +
			`"explicit":{"appdir":"/Applications/Work"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Applications/Work/Viewer.app", bundle{id: "com.example.viewer", name: "Viewer"})
			install(t, e, "Users/test/Applications/Viewer.app", bundle{id: "com.example.viewer.copy", name: "Viewer"})
			writeCask(t, e, caskFixture{token: "viewer", receipt: artifactsReceipt(viewerCask), config: config})

			r := scan(t, e, &fake{})

			assert.Contains(t, r.covers(viewerID), viewerRecord, "the application in /Applications/Work is the cask's")
			assert.NotContains(t, r.covers("uninstall-com-example-viewer-copy"), viewerRecord)
			assert.NotContains(t, r.labels(orphansID), viewerRecord)
		})
	}
}

// What broom cannot read of config.json is read as before, on the safe
// side: the application is looked for in /Applications. One in
// ~/Applications is then not attached to the cask, and its record is not
// one whose application is gone either: an application of that name is
// installed.
func TestAConfigBroomCannotReadIsReadAsBefore(t *testing.T) {
	for name, config := range map[string]string{
		"none":                  "",
		"broken":                `{"env":{"appdir":"~/Applications"}`,
		"not an object":         `[]`,
		"env of the wrong type": `{"default":{"appdir":"/Applications"},"env":"~/Applications","explicit":{}}`,
		"explicit of the wrong type, env set": `{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},` +
			`"explicit":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Users/test/Applications/Viewer.app", bundle{id: "com.example.viewer", name: "Viewer"})
			record := writeCask(t, e, caskFixture{token: "viewer", receipt: artifactsReceipt(viewerCask), config: config})

			r := scan(t, e, &fake{})

			assert.False(t, r.has(viewerRecord), "neither with the application nor as an orphan: %v", r.all())
			assert.NotContains(t, r.rules[viewerID].Description, "cask viewer")
			assert.DirExists(t, record)

			// The same in /Applications is the cask's, as before.
			install(t, e, "Applications/Viewer.app", bundle{id: "com.example.viewer2", name: "Viewer"})

			r = scan(t, e, &fake{})
			assert.Contains(t, r.covers("uninstall-com-example-viewer2"), viewerRecord)
		})
	}
}

// An application moved by hand from where Homebrew put it is still
// installed: its record is not one whose application is gone, and no
// command that would clear it is printed. broom cannot tell such a copy
// from another of the same name, so the record is not attached to it
// either: it stays, and nothing new can be removed.
func TestAnApplicationMovedByHandIsNotGone(t *testing.T) {
	for name, rel := range map[string]string{
		"into ~/Applications":    "Users/test/Applications/Viewer.app",
		"into a folder inside":   "Applications/Tools/Viewer.app",
		"renamed in letter case": "Users/test/Applications/viewer.app",
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, rel, bundle{id: "com.example.viewer", name: "Viewer"})
			record := writeCask(t, e, caskFixture{
				token: "viewer", receipt: artifactsReceipt(viewerCask),
				config: `{"default":{"appdir":"/Applications"},"env":{},"explicit":{}}`,
			})

			r := scan(t, e, &fake{})

			assert.False(t, r.has(viewerRecord), "%v", r.all())

			for _, f := range r.findings {
				assert.NotContains(t, f.Note, "--force", f.Label())
			}

			assert.NotContains(t, r.goes(), viewerRecord)
			assert.DirExists(t, record)
		})
	}

	// Decomposed on disk, composed in the definition.
	e := envtest.New(t)
	install(t, e, "Users/test/Applications/Cafe\u0301.app", bundle{id: "com.example.cafe", name: "Cafe"})
	writeCask(t, e, caskFixture{token: "cafe", receipt: artifactsReceipt(`[{"app":["Caf\u00e9.app"]}]`)})

	assert.False(t, scan(t, e, &fake{}).has("/opt/homebrew/Caskroom/cafe"))
}

// A folder broom does not list applications in (another volume) is
// used only to find the cask's application there by name: the record of
// one that is there is not one whose application is gone. Nothing there
// is listed, and nothing new can be removed: neither the application,
// nor the record.
func TestAnApplicationFolderBroomDoesNotList(t *testing.T) {
	e := envtest.New(t)
	app := install(t, e, "Volumes/External/Applications/Viewer.app", bundle{id: "com.example.viewer", name: "Viewer"})
	record := writeCask(t, e, caskFixture{
		token: "viewer", receipt: artifactsReceipt(viewerCask),
		config: `{"default":{"appdir":"/Applications"},"env":{"appdir":"/Volumes/External/Applications"},"explicit":{}}`,
	})

	r := scan(t, e, &fake{})

	assert.False(t, r.has(viewerRecord), "%v", r.all())
	assert.Empty(t, r.goes(), "nothing there is offered")
	assert.DirExists(t, app)
	assert.DirExists(t, record)

	casks := readCasks(e)
	require.Len(t, casks, 1)
	assert.Equal(t, []string{app}, casks[0].apps, "the cask is matched to its application there")
}

// A folder of config.json that broom does not take (relative, with a
// ".." element, a control character, another user's home) leaves the
// cask's definition unread: its application is the one named like the
// link Homebrew staged, its record stays with Homebrew, and it is never
// one whose application is gone.
func TestAFolderBroomDoesNotTakeLeavesTheDefinitionUnread(t *testing.T) {
	for name, appdir := range map[string]string{
		"relative":            `"Applications"`,
		"a way up":            `"/Applications/../Users/sandbox/Applications"`,
		"a control character": `"/Applications\u001b"`,
		"another user's home": `"~sandbox/Applications"`,
		"not a string":        `["~/Applications"]`,
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Users/test/Applications/Viewer.app", bundle{id: "com.example.viewer", name: "Viewer"})
			record := writeCask(t, e, caskFixture{
				token: "viewer", receipt: artifactsReceipt(viewerCask), app: "Viewer.app",
				config: `{"default":{"appdir":"/Applications"},"env":{"appdir":` + appdir + `},"explicit":{}}`,
			})

			r := scan(t, e, &fake{})

			rec := r.find(viewerRecord)
			assert.Equal(t, viewerID, rec.RuleID)
			assert.Equal(t, "left to Homebrew", rec.Stays)
			assert.Contains(t, rec.Note, caskUnread)
			assert.NotContains(t, r.covers(viewerID), viewerRecord)
			assert.NotContains(t, r.labels(orphansID), viewerRecord)
			assert.DirExists(t, record)

			r.uninstallRule(viewerID)
			assert.DirExists(t, record, "the record stays when the application goes")
		})
	}
}

// The record of a cask whose application is nowhere is still one whose
// application is gone, whatever folder config.json names.
func TestARecordWhoseApplicationIsGoneIsStillShown(t *testing.T) {
	for name, config := range map[string]string{
		"default": `{"default":{"appdir":"/Applications"},"env":{},"explicit":{}}`,
		"env":     `{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},"explicit":{}}`,
		"none":    "",
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Applications/Other.app", bundle{id: "com.example.other", name: "Other"})
			writeCask(t, e, caskFixture{token: "viewer", receipt: artifactsReceipt(viewerCask), config: config})

			r := scan(t, e, &fake{})

			rec := r.find(viewerRecord)
			assert.Equal(t, orphansID, rec.RuleID)
			assert.Contains(t, rec.Note, "brew uninstall --cask --force viewer clears the record.")
		})
	}
}
