package uninstall

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
)

// caskFixture is the record Homebrew keeps of a cask, as Homebrew 7
// writes it: an empty installed caskfile, and what uninstalling does
// in the receipt.
type caskFixture struct {
	prefix  string // below the root: "opt/homebrew" by default
	token   string
	version string // "1.0" by default
	// ext is the extension of the installed caskfile: ".json" by
	// default, ".rb" for one from a tap of Ruby.
	ext string
	// caskfile is its content: "{}" by default.
	caskfile string
	// receipt is the content of INSTALL_RECEIPT.json; none when empty.
	receipt string
	// app is the bundle the record links to from its version folder.
	app string
	// config is the content of config.json: by default what Homebrew
	// writes without --appdir or HOMEBREW_CASK_OPTS, none when noConfig.
	config string
}

// homebrewConfig is the config.json Homebrew writes for a cask installed
// without --appdir or HOMEBREW_CASK_OPTS; noConfig asks for none.
const (
	homebrewConfig = `{"default":{"appdir":"/Applications"},"env":{},"explicit":{}}`
	noConfig       = "none"
)

// artifactsReceipt is a receipt with the given uninstall_artifacts.
func artifactsReceipt(artifacts string) string {
	return `{"homebrew_version":"7.0.20","uninstall_flight_blocks":false,"uninstall_artifacts":` + artifacts + `}`
}

// writeCask writes a record into a Caskroom of the fixture and returns
// its path.
func writeCask(t *testing.T, e env.Env, c caskFixture) string {
	t.Helper()

	prefix := cmp.Or(c.prefix, "opt/homebrew")
	version := cmp.Or(c.version, "1.0")
	record := e.SysPath(filepath.FromSlash(prefix), "Caskroom", c.token)
	stamp := filepath.Join(record, ".metadata", version, "20261201120000.000", "Casks")

	envtest.Mkdir(t, stamp)
	require.NoError(t, os.WriteFile(filepath.Join(stamp, c.token+cmp.Or(c.ext, ".json")),
		[]byte(cmp.Or(c.caskfile, "{}")), 0o644))

	if c.receipt != "" {
		require.NoError(t, os.WriteFile(filepath.Join(record, ".metadata", "INSTALL_RECEIPT.json"),
			[]byte(c.receipt), 0o644))
	}

	if c.config != noConfig {
		require.NoError(t, os.WriteFile(filepath.Join(record, ".metadata", "config.json"),
			[]byte(cmp.Or(c.config, homebrewConfig)), 0o644))
	}

	if c.app != "" {
		envtest.Mkdir(t, filepath.Join(record, version))
		envtest.Symlink(t, "/Applications/"+c.app, filepath.Join(record, version, c.app))
	}

	return record
}

// zedCask installs Zed as Homebrew would, with a record that says
// what the receipt passed in says.
func zedCask(t *testing.T, e env.Env, receipt string) (string, string) {
	t.Helper()

	app := install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed", version: "1.32"})
	record := writeCask(t, e, caskFixture{token: "zed", receipt: receipt, app: "Zed.app"})

	return app, record
}

const zedID = "uninstall-dev-zed-zed"

// A cask that installs an application and nothing else is removed
// whole: the application, what it left, and Homebrew's record, which
// is what makes Homebrew list it. broom undo brings all of it back.
func TestASimpleCaskGoesWithItsRecordAndComesBack(t *testing.T) {
	e := envtest.New(t)
	app, record := zedCask(t, e, artifactsReceipt(`[{"uninstall":[{"quit":"dev.zed.Zed"}]},{"app":["Zed.app"]},`+
		`{"zap":[{"trash":["~/Library/Preferences/dev.zed.Zed.plist"]}]}]`))
	leave(t, e, "Caches/dev.zed.Zed")

	r := scan(t, e, &fake{})

	rec := r.find("/opt/homebrew/Caskroom/zed")
	assert.Equal(t, zedID, rec.RuleID)
	assert.Empty(t, rec.Stays)
	assert.Contains(t, rec.Note, "Homebrew's record that the cask zed is installed.")
	assert.Contains(t, r.rules[zedID].Description, "Installed with Homebrew as the cask zed.")
	assert.Contains(t, r.covers(zedID), "/opt/homebrew/Caskroom/zed", "the rule declares the record")

	results := r.uninstallRule(zedID)
	assert.ElementsMatch(t, []string{"Zed.app", "/opt/homebrew/Caskroom/zed", "Caches/dev.zed.Zed"}, trashed(results))
	assert.NoDirExists(t, app)
	assert.NoDirExists(t, record)
	assert.Empty(t, readCasks(e), "Homebrew lists the cask no more")

	restoreAll(t, e)

	assert.DirExists(t, app)
	assert.DirExists(t, record)

	casks := readCasks(e)
	require.Len(t, casks, 1, "Homebrew lists it again")
	assert.Equal(t, "zed", casks[0].token)
}

// restoreAll puts back everything the log has in the Trash.
func restoreAll(t *testing.T, e env.Env) {
	t.Helper()

	history, err := safedelete.ReadHistory(e)
	require.NoError(t, err)

	var items []safedelete.RestoreItem

	for _, run := range history.Runs {
		for _, entry := range run.Trashed {
			items = append(items, safedelete.RestoreItem{Entry: entry})
		}
	}

	results, err := safedelete.New(e).Restore(context.Background(), items, nil)
	require.NoError(t, err)

	for _, res := range results {
		require.NoError(t, res.Err, res.Item.Entry.Path)
	}
}

// A cask that does more than put its application into place (here: a
// launch daemon, a receipt of a package, a command) cannot be removed
// whole without Homebrew. broom offers the application and what it
// left, and leaves the record, with the command that finishes the job.
func TestACaskThatDoesMoreLeavesItsRecordToHomebrew(t *testing.T) {
	for name, artifacts := range map[string]string{
		"uninstall stanza": `[{"uninstall":[{"launchctl":"dev.zed.helper","pkgutil":"dev.zed.pkg","quit":"dev.zed.Zed"}]},` +
			`{"app":["Zed.app"]}]`,
		"a binary":     `[{"app":["Zed.app"]},{"binary":["/Applications/Zed.app/Contents/MacOS/cli",{"target":"zed"}]}]`,
		"a pkg":        `[{"pkg":["Zed.pkg"]},{"app":["Zed.app"]}]`,
		"a script":     `[{"app":["Zed.app"]},{"uninstall_postflight":null}]`,
		"an unknown":   `[{"app":["Zed.app"]},{"font":["Zed.ttf"]}]`,
		"delete paths": `[{"app":["Zed.app"]},{"uninstall":[{"delete":"/Library/Zed"}]}]`,
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			_, record := zedCask(t, e, artifactsReceipt(artifacts))

			r := scan(t, e, &fake{})

			rec := r.find("/opt/homebrew/Caskroom/zed")
			assert.Equal(t, "left to Homebrew", rec.Stays)
			assert.Contains(t, rec.Note, "The complete way is brew uninstall --cask zed, while the application "+
				"is installed; what clears the record once it is gone is shown with the leftovers of removed "+
				"applications.")
			assert.NotContains(t, rec.Note, "--force", "no advice to force anything while it is installed")
			assert.Contains(t, rec.Note, "broom does not remove what else the cask put in place: ")
			assert.NotContains(t, r.covers(zedID), "/opt/homebrew/Caskroom/zed", "nothing declares the record")
			assert.Contains(t, r.covers(zedID), "Zed.app", "the application is still offered")

			r.uninstallRule(zedID)
			assert.DirExists(t, record)
		})
	}
}

// The receipt can say that the definition has blocks of Ruby that run
// on uninstall: broom cannot tell what they do.
func TestFlightBlocksInTheReceiptMakeACaskMoreThanItsApplication(t *testing.T) {
	e := envtest.New(t)
	zedCask(t, e, `{"uninstall_flight_blocks":true,"uninstall_artifacts":[{"app":["Zed.app"]}]}`)

	r := scan(t, e, &fake{})
	assert.Equal(t, "left to Homebrew", r.find("/opt/homebrew/Caskroom/zed").Stays)
}

// A definition broom cannot read (broken, in Ruby, or with no
// artifacts at all) is taken for one that does more: the record stays.
// The application is still told by the link Homebrew left in the
// record.
func TestAnUnreadableDefinitionLeavesTheRecord(t *testing.T) {
	for name, c := range map[string]caskFixture{
		"broken json": {caskfile: "{not json", receipt: "{"},
		"ruby": {
			ext: ".rb", caskfile: `cask "zed" do app "Zed.app" end`, receipt: artifactsReceipt(`[{"app":["Zed.app"]}]`),
		},
		"no artifacts": {receipt: `{"homebrew_version":"4.0"}`},
		"an odd app":   {receipt: artifactsReceipt(`[{"app":[42]}]`)},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})

			c.token, c.app = "zed", "Zed.app"
			writeCask(t, e, c)

			r := scan(t, e, &fake{})

			rec := r.find("/opt/homebrew/Caskroom/zed")
			assert.Equal(t, "left to Homebrew", rec.Stays)
			assert.Contains(t, rec.Note, "broom could not read what Homebrew keeps of the cask")
			assert.NotContains(t, r.covers(zedID), "/opt/homebrew/Caskroom/zed")
		})
	}
}

// The installed caskfile of an older Homebrew holds the whole
// definition; when it has artifacts, they count, not the receipt's.
func TestTheArtifactsOfTheInstalledCaskfileCountFirst(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})
	writeCask(t, e, caskFixture{
		token: "zed", caskfile: `{"token":"zed","artifacts":[{"app":["Zed.app"]},{"binary":["zed"]}]}`,
		receipt: artifactsReceipt(`[{"app":["Zed.app"]}]`),
	})

	casks := readCasks(e)
	require.Len(t, casks, 1)
	assert.False(t, casks[0].whole())
	assert.Equal(t, []string{moreCommands}, casks[0].more)
}

// An application installed under another name, or into another
// folder, is found where the definition and the configuration of the
// cask put it.
func TestTheApplicationIsFoundWhereTheCaskPutIt(t *testing.T) {
	e := envtest.New(t)
	app := install(t, e, "Users/test/Applications/Zed Preview.app", bundle{id: "dev.zed.Zed-Preview", name: "Zed"})
	record := writeCask(t, e, caskFixture{
		token: "zed@preview", receipt: artifactsReceipt(`[{"app":["Zed.app",{"target":"Zed Preview.app"}]}]`),
	})
	require.NoError(t, os.WriteFile(filepath.Join(record, ".metadata", "config.json"),
		[]byte(`{"default":{"appdir":"/Applications"},"explicit":{"appdir":"~/Applications"}}`), 0o644))

	casks := readCasks(e)
	require.Len(t, casks, 1)
	assert.Equal(t, []string{app}, casks[0].apps)
	assert.True(t, casks[0].whole())
}

// Homebrew on Apple silicon and on Intel can both be there; each
// record goes with its application, the one in /usr/local through the
// one opening the engine has there. An application both list is left
// to them.
func TestTwoHomebrews(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Alpha.app", bundle{id: "com.example.alpha", name: "Alpha"})
	install(t, e, "Applications/Beta.app", bundle{id: "com.example.beta", name: "Beta"})
	install(t, e, "Applications/Both.app", bundle{id: "com.example.both", name: "Both"})

	writeCask(t, e, caskFixture{token: "alpha", receipt: artifactsReceipt(`[{"app":["Alpha.app"]}]`)})
	beta := writeCask(t, e, caskFixture{
		prefix: "usr/local", token: "beta", receipt: artifactsReceipt(`[{"app":["Beta.app"]}]`),
	})
	writeCask(t, e, caskFixture{token: "both", receipt: artifactsReceipt(`[{"app":["Both.app"]}]`)})
	writeCask(t, e, caskFixture{prefix: "usr/local", token: "both", receipt: artifactsReceipt(`[{"app":["Both.app"]}]`)})

	r := scan(t, e, &fake{})

	assert.Contains(t, r.covers("uninstall-com-example-alpha"), "/opt/homebrew/Caskroom/alpha")
	assert.Contains(t, r.covers("uninstall-com-example-beta"), "/usr/local/Caskroom/beta")

	both := r.find("/usr/local/Caskroom/both")
	assert.Equal(t, "left to Homebrew", both.Stays)
	assert.Contains(t, both.Note, "More than one Homebrew lists this application.")
	assert.Contains(t, both.Note, "/usr/local/bin/brew uninstall --cask both",
		"with two Homebrews, the command says which")

	results := r.uninstallRule("uninstall-com-example-beta")
	assert.Equal(t, safedelete.OutcomeTrashed, results["/usr/local/Caskroom/beta"].Outcome)
	assert.NoDirExists(t, beta)
	assert.DirExists(t, e.SysPath("usr", "local", "Caskroom", "both"))
}

// A link in a Caskroom is not a record: Homebrew passes over it, and
// so does broom. Neither is a Caskroom that is a link, nor a metadata
// folder that is one.
func TestLinksInTheCaskroomAreNoRecords(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})

	elsewhere := filepath.Join(e.Root, "elsewhere")
	writeCask(t, e, caskFixture{prefix: "elsewhere", token: "zed", receipt: artifactsReceipt(`[{"app":["Zed.app"]}]`)})
	envtest.Mkdir(t, e.SysPath("opt", "homebrew", "Caskroom"))
	envtest.Symlink(t, filepath.Join(elsewhere, "Caskroom", "zed"), e.SysPath("opt", "homebrew", "Caskroom", "zed"))

	envtest.Mkdir(t, e.SysPath("usr", "local"))
	envtest.Symlink(t, filepath.Join(elsewhere, "Caskroom"), e.SysPath("usr", "local", "Caskroom"))

	assert.Empty(t, readCasks(e))

	r := scan(t, e, &fake{})
	assert.False(t, r.has("/opt/homebrew/Caskroom/zed"))

	e2 := envtest.New(t)
	meta := writeCask(t, e2, caskFixture{token: "zed", receipt: artifactsReceipt(`[{"app":["Zed.app"]}]`)})
	moved := filepath.Join(e2.Root, "meta")
	require.NoError(t, os.Rename(filepath.Join(meta, ".metadata"), moved))
	envtest.Symlink(t, moved, filepath.Join(meta, ".metadata"))

	assert.Empty(t, readCasks(e2), "a metadata folder that is a link is not read")
}

// A folder of the Caskroom whose name is not the shape of a token is no
// cask broom names: its name would end up in a command.
func TestARecordWithAStrangeNameIsLeftAlone(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})

	for _, token := range []string{"zed; rm -rf ~", "Zed", "z\x1b[2Jed", "-zed"} {
		writeCask(t, e, caskFixture{token: token, receipt: artifactsReceipt(`[{"app":["Zed.app"]}]`)})
	}

	assert.Empty(t, readCasks(e))
}

// The record of a cask whose application is gone is what makes
// Homebrew list a cask that is not there. It is shown with the
// leftovers of removed applications, with the command that clears
// it, and stays.
func TestTheRecordOfARemovedApplicationIsShownAndLeftToHomebrew(t *testing.T) {
	e := envtest.New(t)
	record := writeCask(t, e, caskFixture{token: "soduto", receipt: artifactsReceipt(`[{"app":["Soduto.app"]}]`)})
	writeCask(t, e, caskFixture{token: "broom", receipt: artifactsReceipt(`[{"binary":["broom"]}]`)})

	r := scan(t, e, &fake{})

	rec := r.find("/opt/homebrew/Caskroom/soduto")
	assert.Equal(t, orphansID, rec.RuleID)
	assert.Equal(t, "left to Homebrew", rec.Stays)
	assert.Contains(t, rec.Note, "brew uninstall --cask --force soduto clears the record.")
	assert.False(t, r.has("/opt/homebrew/Caskroom/broom"), "a cask without an application is not one that lost it")

	named := r.module.RuleFor(e, rec)
	checks := safedelete.New(e).Plan([]safedelete.Item{{Rule: named, Finding: rec}})
	require.Error(t, checks[0].Err, "not even its path takes it")
	assert.DirExists(t, record)
}

// While the application runs, its record is in use too.
func TestTheRecordOfARunningApplicationIsInUse(t *testing.T) {
	e := envtest.New(t, env.Proc{PID: 7, Path: "/Applications/Zed.app/Contents/MacOS/main"})
	zedCask(t, e, artifactsReceipt(`[{"app":["Zed.app"]}]`))

	r := scan(t, e, &fake{})
	assert.NotEmpty(t, r.find("/opt/homebrew/Caskroom/zed").RunningApp)
}

// The list shows the token, and the details what broom does with it.
func TestTheListShowsTheCask(t *testing.T) {
	e := envtest.New(t)
	zedCask(t, e, artifactsReceipt(`[{"app":["Zed.app"]}]`))

	d := drive(t, e, &fake{})
	view := ansi.Strip(d.s.View(100, 24))

	assert.Contains(t, view, "cask zed")
	assert.Contains(t, view, "Installed with Homebrew as the cask zed")
}

// An exclusion and a switched-off rule hold for the record too.
func TestSettingsHoldForTheRecord(t *testing.T) {
	e := envtest.New(t)
	_, record := zedCask(t, e, artifactsReceipt(`[{"app":["Zed.app"]}]`))

	r := scanWith(t, e, config.Config{Exclude: []string{record}}, &fake{})
	assert.False(t, r.has("/opt/homebrew/Caskroom/zed"))
}

// Every text a cask adds to a finding can be translated, sentence by
// sentence.
func TestTheTextsOfCasksCanBeTranslated(t *testing.T) {
	e := envtest.New(t)
	zedCask(t, e, artifactsReceipt(`[{"app":["Zed.app"]},{"binary":["zed"]},{"uninstall":[{"launchctl":"x"}]},`+
		`{"pkg":["x.pkg"]},{"font":["x.ttf"]}]`))
	writeCask(t, e, caskFixture{token: "gone", receipt: artifactsReceipt(`[{"app":["Gone.app"]}]`)})
	writeCask(t, e, caskFixture{token: "more", receipt: artifactsReceipt(
		`[{"app":["More.app"]},{"uninstall":[{"quit":"x","launchctl":"x"}]},{"binary":["more"]},{"font":["x.ttf"]}]`)})
	writeCask(t, e, caskFixture{token: "shell", receipt: artifactsReceipt(`[{"app":["Shell.app"]}]`), config: noConfig})
	writeCask(t, e, caskFixture{token: "odd", receipt: artifactsReceipt(`[{"app":["Odd.app"]}]`), config: `[]`})
	writeCask(t, e, caskFixture{
		token: "away", receipt: artifactsReceipt(`[{"app":["Away.app"]}]`), config: `{"env":{"appdir":"/Volumes/X"}}`,
	})

	r := scan(t, e, &fake{})

	for _, f := range r.findings {
		if strings.Contains(f.Path, "Caskroom") {
			translatable(t, f.Note)
			translatable(t, f.Stays)
		}
	}

	for _, token := range []string{"gone", "more", "shell", "odd", "away"} {
		assert.True(t, r.has("/opt/homebrew/Caskroom/"+token), token)
	}

	_, installed, found := strings.Cut(r.rules[zedID].Description, "Installed")
	require.True(t, found)
	translatable(t, "Installed"+installed)
}

// translatable checks that every sentence of a text is in the
// catalog, so that it is not left in English.
func translatable(t *testing.T, text string) {
	t.Helper()

	if text == "" {
		return
	}

	for _, sentence := range strings.SplitAfter(text, ". ") {
		sentence = strings.TrimSpace(sentence)
		assert.True(t, i18n.HasText(sentence), "not under data. in en.toml: %q", sentence)
	}
}

// The value for a placeholder of a text is never one whose sentences
// would be split by it.
func TestRecordFindingsAreCautionAndToTheTrash(t *testing.T) {
	e := envtest.New(t)
	zedCask(t, e, artifactsReceipt(`[{"app":["Zed.app"]}]`))

	rec := scan(t, e, &fake{}).find("/opt/homebrew/Caskroom/zed")
	assert.Equal(t, core.RiskCaution, rec.Risk)
	assert.Equal(t, core.DisposalTrash, rec.Disposal)
	assert.False(t, rec.Preselected())
}

// Variations of the download (url, sha256, version) do not change what
// removing a cask takes; variations of its artifacts do, and broom does
// not work out which of them holds on this Mac.
func TestVariationsOfTheDownloadOnlyKeepACaskSimple(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})
	writeCask(t, e, caskFixture{token: "zed", caskfile: `{"token":"zed","artifacts":[{"app":["Zed.app"]}],` +
		`"variations":{"sequoia":{"url":"https://example.com/zed-x86.dmg","sha256":"00"},` +
		`"arm64_ventura":{"version":"1.0"}}}`})

	casks := readCasks(e)
	require.Len(t, casks, 1)
	assert.True(t, casks[0].whole())

	for _, variations := range []string{`"nonsense"`, `{"sonoma":{"artifacts":[{"app":["Zed.app"]}]}}`} {
		e := envtest.New(t)
		install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})
		writeCask(t, e, caskFixture{token: "zed", app: "Zed.app",
			caskfile: `{"artifacts":[{"app":["Zed.app"]}],"variations":` + variations + `}`})

		casks := readCasks(e)
		require.Len(t, casks, 1)
		assert.False(t, casks[0].whole(), variations)
	}
}

// What is only listed is declared by no rule, whatever state a mistake
// elsewhere would give it: the record of a cask whose application is
// gone, and what a receipt names.
func TestWhatIsOnlyListedIsNeverDeclared(t *testing.T) {
	items := []item{
		{path: "/opt/homebrew/Caskroom/gone", ruleID: orphansID, state: stateGoes, cask: true},
		{path: "/Library/Audio/Plug-Ins/VST3/Synth.vst3", ruleID: adminID, state: stateAdmin, receipt: true},
		{path: "/Users/test/Library/Synth", ruleID: zedID, state: stateGoes, receipt: true},
	}

	for _, it := range items {
		assert.Empty(t, declare([]item{it}, it.ruleID), it.path)
	}
}

// With two applications of one cask, removing one says why the record
// stays, in the screen and in the list.
func TestTheOtherApplicationOfACaskIsNamedAsTheReason(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Alpha.app", bundle{id: "com.example.alpha", name: "Alpha"})
	install(t, e, "Applications/Beta.app", bundle{id: "com.example.beta", name: "Beta"})
	writeCask(t, e, caskFixture{token: "suite", receipt: artifactsReceipt(`[{"app":["Alpha.app"]},{"app":["Beta.app"]}]`)})

	rec := scan(t, e, &fake{}).find("/opt/homebrew/Caskroom/suite")
	assert.Equal(t, "left to Homebrew", rec.Stays)
	assert.Contains(t, rec.Note, "Another application of this cask stays installed.")

	d := drive(t, e, &fake{})
	view := strings.Join(strings.Fields(ansi.Strip(d.s.View(100, 24))), " ")
	assert.Contains(t, view, "Its record stays with Homebrew: press enter to see why.")
}

// Every reader of Homebrew's files fails safe: a value of a shape broom
// does not know makes the cask one that does more, or one broom could
// not read, never a simple one.
func TestHomebrewsFilesOfAnotherShapeFailSafe(t *testing.T) {
	for name, receipt := range map[string]string{
		"a flight-block flag that is not a boolean": `{"uninstall_flight_blocks":"yes",` +
			`"uninstall_artifacts":[{"app":["Zed.app"]}]}`,
		"uninstall artifacts of another shape": `{"uninstall_artifacts":{"app":["Zed.app"]}}`,
		"steps of another shape": artifactsReceipt(`[{"app":["Zed.app"]},` +
			`{"postflight_steps":[{"steps":"later"}]}]`),
		"an uninstall mark that is not a boolean": artifactsReceipt(`[{"app":["Zed.app"]},` +
			`{"postflight_steps":[{"steps":[{"type":"symlink","uninstall":"yes"}]}]}]`),
		"application options of another shape": artifactsReceipt(`[{"app":["Zed.app","Zed Preview.app"]}]`),
		"a target that is not a string":        artifactsReceipt(`[{"app":["Zed.app",{"target":42}]}]`),
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			zedCask(t, e, receipt)

			casks := readCasks(e)
			require.Len(t, casks, 1)
			assert.False(t, casks[0].whole())
		})
	}
}

// An excluded record is not listed, and the screen of its application
// says why it stays.
func TestTheScreenSaysWhyAnExcludedRecordStays(t *testing.T) {
	e := envtest.New(t)
	_, record := zedCask(t, e, artifactsReceipt(`[{"app":["Zed.app"]}]`))

	r := scanWith(t, e, config.Config{Exclude: []string{record}}, &fake{})

	const why = "Homebrew's record of the cask zed is excluded in the configuration, and stays."

	assert.False(t, r.has("/opt/homebrew/Caskroom/zed"))
	assert.Contains(t, r.find("Zed.app").Note, why)
	assert.Contains(t, r.rules[zedID].Description, why)
	translatable(t, why)
}

// The path of brew in a command is checked wherever broom runs: a
// sandbox whose root is no plain path gets plain brew, never its path.
func TestThePathOfBrewInACommandIsChecked(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})
	writeCask(t, e, caskFixture{token: "zed", receipt: artifactsReceipt(`[{"app":["Zed.app"]}]`)})
	writeCask(t, e, caskFixture{prefix: "odd place; rm -rf ~", token: "zed",
		receipt: artifactsReceipt(`[{"app":["Zed.app"]}]`)})

	casks := readCasksFrom(e, []string{e.SysPath("opt", "homebrew"), e.SysPath("odd place; rm -rf ~")})
	require.Len(t, casks, 2)

	for _, c := range casks {
		assert.NotContains(t, c.command(false), ";")
		assert.NotContains(t, c.command(false), " place")
	}

	assert.Equal(t, e.SysPath("opt", "homebrew", "bin", "brew")+" uninstall --cask zed", casks[0].command(false))
	assert.Equal(t, "brew uninstall --cask zed", casks[1].command(false))
}

// A prefix that is another spelling of a standard one is the same
// Caskroom: it is read once, and its records are not taken for those of
// a second Homebrew.
func TestAnotherSpellingOfAPrefixIsTheSameCaskroom(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Zed.app", bundle{id: "dev.zed.Zed", name: "Zed"})
	writeCask(t, e, caskFixture{token: "zed", receipt: artifactsReceipt(`[{"app":["Zed.app"]}]`)})

	other := e.SysPath("opt", "Homebrew")
	if _, err := os.Stat(other); err != nil {
		t.Skip("the volume tells letter cases apart")
	}

	casks := readCasksFrom(e, append(brewPrefixes(e), other))
	require.Len(t, casks, 1)
	assert.False(t, casks[0].fromEnv)
	assert.True(t, casks[0].whole())
	assert.Equal(t, "brew uninstall --cask zed", casks[0].command(false))
}
