package uninstall

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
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

// A config.json broom is not certain of (none, where Homebrew then takes
// HOMEBREW_CASK_OPTS from the shell brew runs in; or one Homebrew would
// fail to load the cask with) is read as before, without "env": the
// application is looked for in /Applications. One in ~/Applications is
// then not attached to the cask, and its record is not one whose
// application is gone either: an application of that name is
// installed.
func TestAConfigBroomIsNotCertainOfIsReadAsBefore(t *testing.T) {
	for name, config := range map[string]string{
		"none":          noConfig,
		"env null":      `{"default":{"appdir":"/Applications"},"env":null,"explicit":{}}`,
		"broken":        `{"env":{"appdir":"~/Applications"}`,
		"not an object": `[]`,
		"env a string":  `{"default":{"appdir":"/Applications"},"env":"~/Applications","explicit":{}}`,
		"explicit a string, env set": `{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},` +
			`"explicit":"x"}`,
		"duplicate keys": `{"default":{"appdir":"/Applications"},"env":{"appdir":"/X","appdir":"~/Applications"}}`,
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
		"a number":            `12`,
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

// The rule for a record whose application broom does not find, branch
// by branch (survey.orphanCasks). brew uninstall --cask --force is
// printed, with the application called gone, only when where Homebrew
// looks for it is certain, broom looks there, and it is not there or
// anywhere in the list; with what else the command does when the cask
// is more than its application. Otherwise the record is one broom
// cannot judge: no command, and the reason.

// autoremove is what the note adds to every brew uninstall it prints:
// Homebrew's autoremove of the formulae nothing needs any more
// (cmd/uninstall.rb, Cleanup.autoremove).
const autoremove = "Unless HOMEBREW_NO_AUTOREMOVE is set, brew also removes the formulae that only the cask needed."

// orphanNote is the note of the record of the cask viewer under the
// leftovers of removed applications, and whether it is one broom
// cannot judge.
func orphanNote(t *testing.T, r result) (string, bool) {
	t.Helper()

	rec := r.find(viewerRecord)
	require.Equal(t, orphansID, rec.RuleID)
	assert.Equal(t, "left to Homebrew", rec.Stays)
	assert.NotContains(t, r.goes(), viewerRecord, "the record stays")

	it, ok := r.module.last.states()[rec.Path]
	require.True(t, ok)

	return rec.Note, it.unsure
}

// Certain, not there, and the cask is only its application: the
// command, which then clears the record and nothing else.
func TestAGoneApplicationOfASimpleCaskGetsTheCommand(t *testing.T) {
	const withEnv = `{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},`

	for name, c := range map[string]struct{ receipt, config string }{
		"default":       {viewerCask, homebrewConfig},
		"env":           {viewerCask, withEnv + `"explicit":{}}`},
		"explicit null": {viewerCask, withEnv + `"explicit":null}`},
		"a subfolder":   {viewerCask, `{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications/Tools"}}`},
		"zap and flight blocks": {
			`[{"app":["Viewer.app"]},{"zap":[{"trash":"~/Library/Preferences/com.example.viewer.plist"}]},` +
				`{"postflight":null}]`, homebrewConfig,
		},
		"its own target": {`[{"app":["Viewer.app",{"target":"~/Applications/Viewer.app"}]}]`, homebrewConfig},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Applications/Other.app", bundle{id: "com.example.other", name: "Other"})
			writeCask(t, e, caskFixture{token: "viewer", receipt: artifactsReceipt(c.receipt), config: c.config})

			note, unsure := orphanNote(t, scan(t, e, &fake{}))
			assert.False(t, unsure)
			assert.Equal(t, "Homebrew still lists the cask viewer; its application is gone. "+
				"brew uninstall --cask --force viewer clears the record. "+autoremove, note)
		})
	}
}

// Certain and not there, but the cask does more than place its
// application: the command is shown with what else it does, in the
// words the details use for such a cask. Quitting and signalling, which
// broom does not count against a cask that goes with its application,
// are named here: brew does them wherever the application runs.
func TestAGoneApplicationOfACaskThatDoesMoreGetsTheCommandWithWhatItDoes(t *testing.T) {
	for name, c := range map[string]struct{ uninstall, also string }{
		"quit": {`[{"uninstall":[{"quit":"com.example.viewer"}]},{"app":["Viewer.app"]}]`,
			"quitting or signalling the application wherever it runs"},
		"a launch job and a package": {
			`[{"uninstall":[{"launchctl":"com.example.viewer.helper","pkgutil":"com.example.viewer.pkg"}]},` +
				`{"app":["Viewer.app"]}]`,
			"what an installer or a script put on the system, background items",
		},
		"a command": {`[{"app":["Viewer.app"]},{"binary":["viewer"]}]`, "command links and shell completions"},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			writeCask(t, e, caskFixture{token: "viewer", receipt: artifactsReceipt(c.uninstall)})

			note, unsure := orphanNote(t, scan(t, e, &fake{}))
			assert.False(t, unsure)
			assert.Equal(t, "Homebrew still lists the cask viewer; its application is gone. "+
				"brew uninstall --cask --force viewer removes the record, and also runs the cask's own uninstall "+
				"steps against whatever of it is still on this Mac: "+c.also+". "+autoremove, note)
		})
	}
}

// Homebrew's API writes the directives of an uninstall stanza as one
// object, whose keys come in no order: what the command also does comes
// in one order all the same, that of the parts in the catalog, then
// quitting and signalling.
func TestWhatForceAlsoDoesComesInTheOrderOfTheCatalog(t *testing.T) {
	e := envtest.New(t)
	writeCask(t, e, caskFixture{token: "viewer", receipt: artifactsReceipt(
		`[{"uninstall":[{"early_script":"x","launchctl":"x","quit":"x","signal":[["TERM","x"]],"login_item":"x",` +
			`"kext":"x","script":"x","pkgutil":"x","delete":"x","trash":"x","rmdir":"x","on_upgrade":"x"}]},` +
			`{"app":["Viewer.app"]},{"binary":["viewer"]},{"font":["x.ttf"]},{"prefpane":["x.prefPane"]}]`)})

	const want = "Homebrew still lists the cask viewer; its application is gone. " +
		"brew uninstall --cask --force viewer removes the record, and also runs the cask's own uninstall steps " +
		"against whatever of it is still on this Mac: command links and shell completions, what an installer or " +
		"a script put on the system, background items, what its font stanza installed, what its prefpane stanza " +
		"installed, what its uninstall_on_upgrade stanza installed, quitting or signalling the application " +
		"wherever it runs. " + autoremove

	for range 20 {
		note, unsure := orphanNote(t, scan(t, e, &fake{}))
		assert.False(t, unsure)
		assert.Equal(t, want, note)
	}
}

// Where Homebrew looks for the application is not certain: no command,
// and why.
func TestARecordOfAConfigBroomIsNotCertainOfIsNotJudged(t *testing.T) {
	const (
		shell = "Homebrew keeps no folder for it that broom can read, and then takes the one HOMEBREW_CASK_OPTS " +
			"names in the shell brew runs in, which broom cannot see."
		odd = "Its config.json, where Homebrew keeps the folder of the application, is not one broom can read " +
			"the way Homebrew does."
	)

	for name, c := range map[string]struct{ config, why string }{
		"none":                         {noConfig, shell},
		"env null":                     {`{"default":{"appdir":"/Applications"},"env":null,"explicit":{}}`, shell},
		"broken":                       {`{"env":{}`, odd},
		"duplicate keys":               {`{"env":{},"env":{}}`, odd},
		"env a string":                 {`{"env":"x"}`, odd},
		"a list as a folder":           {`{"env":{"fontdir":["/x"]}}`, odd},
		"a folder broom does not take": {`{"env":{"appdir":"Applications"}}`, odd},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Applications/Other.app", bundle{id: "com.example.other", name: "Other"})
			writeCask(t, e, caskFixture{
				token: "viewer", receipt: artifactsReceipt(viewerCask), config: c.config, app: "Viewer.app",
			})

			r := scan(t, e, &fake{})

			note, unsure := orphanNote(t, r)
			assert.True(t, unsure)
			assert.Equal(t, "Homebrew still lists the cask viewer; broom cannot tell whether its application is "+
				"installed. "+c.why, note)
			assert.NotContains(t, note, "uninstall --cask")
		})
	}
}

// Homebrew looks somewhere broom does not: no command, and why. A folder
// on another volume may be one that is not mounted, and one behind a
// link may lead to such a volume.
func TestARecordWhoseApplicationIsWhereBroomDoesNotLookIsNotJudged(t *testing.T) {
	for name, c := range map[string]struct {
		receipt, config string
		spoil           func(t *testing.T, e env.Env)
	}{
		"another volume": {viewerCask, `{"env":{"appdir":"/Volumes/External/Applications"}}`, nil},
		"a target of its own elsewhere": {
			`[{"app":["Viewer.app",{"target":"/opt/apps/Viewer.app"}]}]`, homebrewConfig, nil,
		},
		"deeper than the list goes": {viewerCask, `{"env":{"appdir":"/Applications/a/b/c"}}`, nil},
		"inside a package":          {viewerCask, `{"env":{"appdir":"/Applications/Suite.bundle"}}`, nil},
		"a letter case of its own":  {viewerCask, `{"env":{"appdir":"/applications"}}`, nil},
		"behind a link": {viewerCask, `{"env":{"appdir":"~/Applications"}}`, func(t *testing.T, e env.Env) {
			t.Helper()
			envtest.Mkdir(t, e.SysPath("Volumes", "External"))
			envtest.Symlink(t, e.SysPath("Volumes", "External"), e.HomePath("Applications"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Applications/Other.app", bundle{id: "com.example.other", name: "Other"})

			if c.spoil != nil {
				c.spoil(t, e)
			}

			writeCask(t, e, caskFixture{token: "viewer", receipt: artifactsReceipt(c.receipt), config: c.config})

			note, unsure := orphanNote(t, scan(t, e, &fake{}))
			assert.True(t, unsure)
			assert.Equal(t, "Homebrew still lists the cask viewer; broom cannot tell whether its application is "+
				"installed. Homebrew put it where broom does not look: outside /Applications and ~/Applications, "+
				"in a folder inside them that broom does not list, or behind a link.", note)
		})
	}
}

// In the interface, the records broom cannot judge are a group of their
// own, apart from those whose application is gone.
func TestTheRecordsBroomCannotJudgeAreAGroupOfTheirOwn(t *testing.T) {
	e := envtest.New(t)
	writeCask(t, e, caskFixture{token: "viewer", receipt: artifactsReceipt(viewerCask), config: noConfig})
	writeCask(t, e, caskFixture{token: "gone", receipt: artifactsReceipt(`[{"app":["Gone.app"]}]`)})

	r := scan(t, e, &fake{})

	var labels []string

	for _, n := range groupOrphans(r.findings, r.rules, r.module.last) {
		for _, child := range n.Children {
			labels = append(labels, n.Label+" > "+child.Label)
		}
	}

	assert.Contains(t, labels, "Homebrew casks broom cannot judge > /opt/homebrew/Caskroom/viewer")
	assert.Contains(t, labels, "Homebrew casks whose application is gone > /opt/homebrew/Caskroom/gone")
}
