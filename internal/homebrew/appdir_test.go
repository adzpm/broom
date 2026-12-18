package homebrew

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// Where a cask's application went is the appdir of its config.json, as
// Homebrew looks it up (Library/Homebrew/cask/config.rb): "explicit"
// (brew install --cask --appdir=...), then "env" (HOMEBREW_CASK_OPTS
// when it was installed), then "default", then /Applications, with a
// leading "~" for the home folder. The first fixture is the one a
// review found broom reading wrong: the application in ~/Applications
// was taken for one in /Applications.
func TestTheApplicationFolderIsReadAsHomebrewReadsIt(t *testing.T) {
	e := envtest.New(t)
	apps, home := e.SysPath("Applications"), e.HomePath("Applications")

	for name, c := range map[string]struct{ config, want string }{
		"env, as the review wrote it": {
			`{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},"explicit":{}}`, home,
		},
		"env, as Homebrew writes it": {
			`{"default":{"appdir":"/Applications"},"env":{"appdir":"/Users/someone/Applications"},"explicit":{}}`,
			e.SysPath("Users", "someone", "Applications"),
		},
		"explicit, another folder": {
			`{"default":{"appdir":"/Applications"},"env":{},"explicit":{"appdir":"/Applications/Work"}}`,
			filepath.Join(apps, "Work"),
		},
		"explicit before env": {
			`{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},"explicit":{"appdir":"/Apps"}}`,
			e.SysPath("Apps"),
		},
		"default of the file": {`{"default":{"appdir":"/Apps"},"env":{},"explicit":{}}`, e.SysPath("Apps")},
		"nothing said":        {`{"env":{},"explicit":{}}`, apps},
		"the home folder":     {`{"env":{"appdir":"~"}}`, e.Home},
		"a trailing slash":    {`{"env":{"appdir":"~/Applications/"}}`, home},
		"a folder with a space and an accent": {
			`{"env":{"appdir":"/Volumes/Données/My Apps"}}`, e.SysPath("Volumes", "Données", "My Apps"),
		},

		// Keys exactly as Homebrew spells them: another spelling is no
		// folder of Homebrew, and the next section decides.
		"a key in capitals":     {`{"env":{"AppDir":"~/Applications"}}`, apps},
		"a hyphenated key":      {`{"env":{"app-dir":"~/Applications"}}`, apps},
		"a section in capitals": {`{"Env":{"appdir":"~/Applications"}}`, apps},

		// What cannot be read is read as before: /Applications, or
		// "explicit" then "default" without "env".
		"no config.json":            {"", apps},
		"a broken config.json":      {`{"env":{"appdir":"~/Applications"`, apps},
		"config.json not an object": {`["~/Applications"]`, apps},
		"env of the wrong type":     {`{"env":"~/Applications","explicit":{}}`, apps},
		"env null":                  {`{"env":null,"default":{"appdir":"/Apps"}}`, e.SysPath("Apps")},
		"explicit of the wrong type": {
			`{"env":{"appdir":"~/Applications"},"explicit":[],"default":{"appdir":"/Applications"}}`, apps,
		},
		"default of the wrong type, explicit read": {
			`{"default":"x","env":{"appdir":"~/Applications"},"explicit":{"appdir":"/Apps"}}`, e.SysPath("Apps"),
		},

		// A folder broom does not take leaves the folder unknown: the
		// section that has the key decides, as in Homebrew.
		"a relative folder":          {`{"env":{"appdir":"Applications"}}`, ""},
		"an empty folder":            {`{"env":{"appdir":""}}`, ""},
		"null":                       {`{"env":{"appdir":null},"default":{"appdir":"/Applications"}}`, ""},
		"a number":                   {`{"env":{"appdir":12}}`, ""},
		"a list":                     {`{"env":{"appdir":["/Applications"]}}`, ""},
		"another user's home":        {`{"env":{"appdir":"~root/Applications"}}`, ""},
		"a way up":                   {`{"env":{"appdir":"/Applications/../private/tmp"}}`, ""},
		"a way up from home":         {`{"env":{"appdir":"~/../../private/tmp"}}`, ""},
		"a control character":        {`{"env":{"appdir":"/Applications\u0007"}}`, ""},
		"a line break":               {`{"env":{"appdir":"/Applications\nX"}}`, ""},
		"a mark that turns text":     {`{"env":{"appdir":"/Applications/\u202eppA"}}`, ""},
		"an invalid one in explicit": {`{"env":{"appdir":"~/Applications"},"explicit":{"appdir":"Apps"}}`, ""},
		"over the limit":             {`{"env":{"appdir":"/` + strings.Repeat("a", maxDir) + `"}}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			room := record(t, e, "zed", "1.0", "20261201120000.000", `{"uninstall_artifacts":[{"app":["Zed.app"]}]}`)
			config := filepath.Join(room, ".metadata", "config.json")

			require.NoError(t, os.Remove(config))

			if c.config != "" {
				write(t, config, c.config)
			}

			records := Records(e)
			require.Len(t, records, 1)
			assert.Equal(t, c.want, records[0].AppDir)

			placed, known := records[0].Apps(e)
			if c.want == "" {
				assert.False(t, known, "an application in an unknown folder is not placed")
				assert.Empty(t, placed)
			} else {
				assert.True(t, known)
				assert.Equal(t, []string{filepath.Join(c.want, "Zed.app")}, placed)
			}
		})
	}
}

// A config.json that is a link is not followed, like every file of a
// record: the cask is read as without it.
func TestAConfigThatIsALinkIsNotRead(t *testing.T) {
	e := envtest.New(t)
	room := record(t, e, "zed", "1.0", "20261201120000.000", `{"uninstall_artifacts":[{"app":["Zed.app"]}]}`)
	config := filepath.Join(room, ".metadata", "config.json")

	elsewhere := filepath.Join(e.Root, "elsewhere.json")
	write(t, elsewhere, `{"env":{"appdir":"~/Applications"}}`)
	require.NoError(t, os.Remove(config))
	envtest.Symlink(t, elsewhere, config)

	records := Records(e)
	require.Len(t, records, 1)
	assert.Equal(t, e.SysPath("Applications"), records[0].AppDir)
}

// The folder of config.json places only what goes into it: a target
// that names its own folder is where it says, whatever appdir is.
func TestAnUnknownFolderLeavesATargetOfItsOwn(t *testing.T) {
	e := envtest.New(t)
	room := record(t, e, "zed", "1.0", "20261201120000.000",
		`{"uninstall_artifacts":[{"app":["Zed.app",{"target":"~/Applications/Zed.app"}]}]}`)
	write(t, filepath.Join(room, ".metadata", "config.json"), `{"env":{"appdir":"Applications"}}`)

	records := Records(e)
	require.Len(t, records, 1)

	placed, known := records[0].Apps(e)
	assert.True(t, known)
	assert.Equal(t, []string{e.HomePath("Applications", "Zed.app")}, placed)
}
