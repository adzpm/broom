package uninstall

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// From the review of #59: Homebrew's Cask::Config.from_json reads
// "explicit": null and "explicit": [] as {}, and "default": null as its
// own defaults; "env" still decides in each case (checked by loading
// /opt/homebrew/Library/Homebrew/cask/config.rb). It also follows a
// config.json that is a link. With the application where "env" puts it,
// on a volume broom does not list, the application is installed, and
// brew uninstall --cask --force would move it back into the Caskroom and
// delete it (cask/artifact/moved.rb: move_back, then
// purge_versioned_files). broom must not print that command there.
func TestASectionHomebrewReadsAsEmptyStillLeavesEnv(t *testing.T) {
	const env = `"env":{"appdir":"/Volumes/External/Applications"}`

	for name, config := range map[string]string{
		"explicit null":  `{"default":{"appdir":"/Applications"},` + env + `,"explicit":null}`,
		"explicit list":  `{"default":{"appdir":"/Applications"},` + env + `,"explicit":[]}`,
		"default null":   `{"default":null,` + env + `,"explicit":{}}`,
		"a link to env":  "LINK",
		"control: plain": `{"default":{"appdir":"/Applications"},` + env + `,"explicit":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Volumes/External/Applications/Viewer.app", bundle{id: "com.example.viewer", name: "Viewer"})

			c := config
			if c == "LINK" {
				c = noConfig
			}

			record := writeCask(t, e, caskFixture{token: "viewer", receipt: artifactsReceipt(viewerCask), config: c})

			if config == "LINK" {
				target := filepath.Join(e.Root, "elsewhere.json")
				require.NoError(t, os.WriteFile(target,
					[]byte(`{"default":{"appdir":"/Applications"},`+env+`,"explicit":{}}`), 0o644))
				envtest.Symlink(t, target, filepath.Join(record, ".metadata", "config.json"))
			}

			r := scan(t, e, &fake{})

			for _, f := range r.findings {
				assert.NotContains(t, f.Note, "--force", "%s: %s", f.Label(), f.Note)
			}

			assert.NotContains(t, r.labels(orphansID), viewerRecord)
		})
	}
}

// From the review of #59: the list of orphans is not limited to casks
// that are only their application. For a cask whose uninstall stanza
// does more, brew uninstall --cask --force runs that stanza too
// (cask/installer.rb: uninstall_artifacts; abstract_uninstall.rb:
// launchctl, signal, pkgutil, ...), whether or not the application is
// where the cask put it. With the application moved by hand to a folder
// broom does not list, the record is shown as one whose application is
// gone, with a command said to only clear the record: it would also
// stop the application, remove its launch daemon and the files of its
// package.
func TestAnOrphanThatDoesMoreIsNotSaidToOnlyClearItsRecord(t *testing.T) {
	for name, uninstall := range map[string]string{
		"launchctl, signal and pkgutil": `{"launchctl":"com.example.viewer.helper",` +
			`"signal":[["TERM","com.example.viewer"]],"pkgutil":"com.example.viewer.pkg"}`,
		// broom calls this cask simple: quit and signal add nothing to
		// what it removes (directives), so the record goes whole with
		// its application when that is listed.
		"signal only, a cask broom calls simple": `{"signal":[["KILL","com.example.viewer"]]}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			install(t, e, "Volumes/External/Viewer.app", bundle{id: "com.example.viewer", name: "Viewer"})
			writeCask(t, e, caskFixture{
				token:   "viewer",
				receipt: artifactsReceipt(`[{"uninstall":[` + uninstall + `]},{"app":["Viewer.app"]}]`),
				config:  `{"default":{"appdir":"/Applications"},"env":{},"explicit":{}}`,
			})

			r := scan(t, e, &fake{})

			if r.has(viewerRecord) {
				rec := r.find(viewerRecord)
				assert.NotContains(t, rec.Note, "clears the record", "%s", rec.Note)
			}
		})
	}
}

// From the review of #59 (pre-existing, minor): the orphan list now
// counts an application of the cask moved by hand into the list as
// installed, but the record of a cask with two applications still goes
// with the first when the second was moved by hand: recordFate looks for
// the other application only where the cask put it. Homebrew then no
// longer lists a cask whose second application is installed.
func TestAnotherApplicationOfTheCaskMovedByHandKeepsTheRecord(t *testing.T) {
	e := envtest.New(t)
	install(t, e, "Applications/Viewer.app", bundle{id: "com.example.viewer", name: "Viewer"})
	install(t, e, "Users/test/Applications/Viewer Helper.app",
		bundle{id: "com.example.viewer.helper", name: "Viewer Helper"})
	writeCask(t, e, caskFixture{
		token: "viewer", receipt: artifactsReceipt(`[{"app":["Viewer.app"]},{"app":["Viewer Helper.app"]}]`),
		config: `{"default":{"appdir":"/Applications"},"env":{},"explicit":{}}`,
	})

	r := scan(t, e, &fake{})

	rec := r.find(viewerRecord)
	assert.Equal(t, "left to Homebrew", rec.Stays, "%s", rec.Note)
}
