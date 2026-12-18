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
// was taken for one in /Applications. The sections are taken as
// Config.from_json takes them, which the review of #59 checked by
// loading config.rb itself: "explicit" null or [] is empty, "env" [] is
// empty, "default" null is Homebrew's defaults. Where Homebrew would
// take the folder from the shell brew runs in (no config.json, "env"
// null), or fail to load the cask, broom is not certain, and reads the
// folder as it did before.
func TestTheApplicationFolderIsReadAsHomebrewReadsIt(t *testing.T) {
	e := envtest.New(t)
	apps, home, ext := e.SysPath("Applications"), e.HomePath("Applications"), e.SysPath("Volumes", "External")

	type want struct {
		dir       string
		certainty Certainty
	}

	for name, c := range map[string]struct {
		config string
		want   want
	}{
		"env, as the review wrote it": {
			`{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},"explicit":{}}`, want{home, Certain},
		},
		"env, as Homebrew writes it": {
			`{"default":{"appdir":"/Applications"},"env":{"appdir":"/Users/someone/Applications"},"explicit":{}}`,
			want{e.SysPath("Users", "someone", "Applications"), Certain},
		},
		"explicit, another folder": {
			`{"default":{"appdir":"/Applications"},"env":{},"explicit":{"appdir":"/Applications/Work"}}`,
			want{filepath.Join(apps, "Work"), Certain},
		},
		"explicit before env": {
			`{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},"explicit":{"appdir":"/Apps"}}`,
			want{e.SysPath("Apps"), Certain},
		},
		"default of the file": {`{"default":{"appdir":"/Apps"},"env":{},"explicit":{}}`, want{e.SysPath("Apps"), Certain}},
		"no section":          {`{}`, want{apps, Certain}},
		"nothing said":        {`{"env":{},"explicit":{}}`, want{apps, Certain}},
		"the home folder":     {`{"env":{"appdir":"~"}}`, want{e.Home, Certain}},
		"a trailing slash":    {`{"env":{"appdir":"~/Applications/"}}`, want{home, Certain}},
		"a folder with a space and an accent": {
			`{"env":{"appdir":"/Volumes/Données/My Apps"}}`, want{e.SysPath("Volumes", "Données", "My Apps"), Certain},
		},

		// Keys exactly as Homebrew spells them: another spelling is no
		// folder of Homebrew's, and the next section decides.
		"a key in capitals":     {`{"env":{"AppDir":"~/Applications"}}`, want{apps, Certain}},
		"a hyphenated key":      {`{"env":{"app-dir":"~/Applications"}}`, want{apps, Certain}},
		"a section in capitals": {`{"Env":{"appdir":"~/Applications"}}`, want{apps, Certain}},

		// Sections Homebrew reads as empty, or as its defaults: env
		// still decides.
		"explicit null": {
			`{"default":{"appdir":"/Applications"},"env":{"appdir":"/Volumes/External"},"explicit":null}`,
			want{ext, Certain},
		},
		"explicit an empty list": {
			`{"default":{"appdir":"/Applications"},"env":{"appdir":"/Volumes/External"},"explicit":[]}`,
			want{ext, Certain},
		},
		"default null":        {`{"default":null,"env":{"appdir":"/Volumes/External"},"explicit":{}}`, want{ext, Certain}},
		"default null alone":  {`{"default":null,"env":{},"explicit":{}}`, want{apps, Certain}},
		"env an empty list":   {`{"default":{"appdir":"/Apps"},"env":[],"explicit":{}}`, want{e.SysPath("Apps"), Certain}},
		"spaces in the shape": {`{ "env" : { "appdir" : "~/Applications" } , "explicit" : null }`, want{home, Certain}},

		// Homebrew takes the folder from the shell brew runs in.
		"no config.json": {"", want{apps, FromShell}},
		"env null": {
			`{"env":null,"default":{"appdir":"/Apps"},"explicit":{}}`, want{e.SysPath("Apps"), FromShell},
		},
		"env null, explicit without appdir": {
			`{"env":null,"explicit":{"fontdir":"/Fonts"}}`, want{apps, FromShell},
		},
		// An appdir of explicit decides whatever the shell says.
		"env null, explicit with appdir": {
			`{"env":null,"default":{"appdir":"/Apps"},"explicit":{"appdir":"~/Applications"}}`, want{home, Certain},
		},
		// Homebrew expands every folder, and fails on what it cannot
		// expand, wherever it is.
		"a NUL in a folder of explicit": {
			`{"env":{"appdir":"~/Applications"},"explicit":{"prefpanedir":"/x\u0000"}}`, want{apps, Unreadable},
		},
		"another user's home in an appdir that does not decide": {
			`{"default":{"appdir":"~nosuchuser"},"env":{"appdir":"~/Applications"}}`, want{"", Unreadable},
		},
		"the home folder in another folder": {
			`{"env":{"appdir":"~/Applications","fontdir":"~","qlplugindir":"~/Library/QuickLook"}}`, want{home, Certain},
		},

		// Homebrew fails to load the cask, or parses the file otherwise.
		"a broken config.json":      {`{"env":{"appdir":"~/Applications"}`, want{apps, Unreadable}},
		"config.json not an object": {`["~/Applications"]`, want{apps, Unreadable}},
		"env a string":              {`{"env":"~/Applications","explicit":{}}`, want{apps, Unreadable}},
		"explicit a string": {
			`{"env":{"appdir":"~/Applications"},"explicit":"x","default":{"appdir":"/Apps"}}`,
			want{e.SysPath("Apps"), Unreadable},
		},
		"explicit false": {`{"env":{"appdir":"~/Applications"},"explicit":false}`, want{apps, Unreadable}},
		"explicit a filled list": {
			`{"env":{"appdir":"~/Applications"},"explicit":[["appdir","/X"]]}`, want{apps, Unreadable},
		},
		"default an empty list": {
			`{"default":[],"env":{"appdir":"~/Applications"},"explicit":{"appdir":"/Apps"}}`,
			want{e.SysPath("Apps"), Unreadable},
		},
		"a folder that is a list in another key": {
			`{"env":{"appdir":"~/Applications","fontdir":["/x"]}}`, want{apps, Unreadable},
		},
		"duplicate keys": {
			`{"env":{"appdir":"/Apps","appdir":"~/Applications"}}`, want{apps, Unreadable},
		},
		"duplicate sections": {`{"env":{},"env":{"appdir":"~/Applications"}}`, want{apps, Unreadable}},
		"duplicate keys deeper": {
			`{"env":{"appdir":"~/Applications"},"x":[{"a":1,"a":2}]}`, want{apps, Unreadable},
		},
		"invalid UTF-8": {"{\"env\":{\"appdir\":\"/Apps\xff\"}}", want{apps, Unreadable}},
		"half a surrogate pair": {
			`{"env":{"appdir":"/Apps\ud800"}}`, want{apps, Unreadable},
		},
		"nested deeper than Ruby goes": {
			`{"env":{"appdir":"~/Applications"},"x":` + strings.Repeat("[", 120) + strings.Repeat("]", 120) + `}`,
			want{apps, Unreadable},
		},
		"a comment": {`{"env":{"appdir":"~/Applications"} /* x */}`, want{apps, Unreadable}},

		// A folder broom does not take leaves the folder unknown: the
		// section that has the key decides, as in Homebrew.
		"a relative folder":          {`{"env":{"appdir":"Applications"}}`, want{"", Certain}},
		"an empty folder":            {`{"env":{"appdir":""}}`, want{"", Certain}},
		"null":                       {`{"env":{"appdir":null},"default":{"appdir":"/Applications"}}`, want{"", Certain}},
		"a number":                   {`{"env":{"appdir":12}}`, want{"", Certain}},
		"another user's home":        {`{"env":{"appdir":"~root/Applications"}}`, want{"", Certain}},
		"a way up":                   {`{"env":{"appdir":"/Applications/../private/tmp"}}`, want{"", Certain}},
		"a way up from home":         {`{"env":{"appdir":"~/../../private/tmp"}}`, want{"", Certain}},
		"a control character":        {`{"env":{"appdir":"/Applications\u0007"}}`, want{"", Certain}},
		"a line break":               {`{"env":{"appdir":"/Applications\nX"}}`, want{"", Certain}},
		"a mark that turns text":     {`{"env":{"appdir":"/Applications/\u202eppA"}}`, want{"", Certain}},
		"an invalid one in explicit": {`{"env":{"appdir":"~/Applications"},"explicit":{"appdir":"Apps"}}`, want{"", Certain}},
		"over the limit":             {`{"env":{"appdir":"/` + strings.Repeat("a", maxDir) + `"}}`, want{"", Certain}},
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
			assert.Equal(t, c.want.dir, records[0].AppDir)
			assert.Equal(t, c.want.certainty, records[0].Certainty)

			placed, known := records[0].Apps(e)
			if c.want.dir == "" {
				assert.False(t, known, "an application in an unknown folder is not placed")
				assert.Empty(t, placed)
			} else {
				assert.True(t, known)
				assert.Equal(t, []string{filepath.Join(c.want.dir, "Zed.app")}, placed)
			}
		})
	}
}

// Homebrew reads config.json through a link (cask.rb: config_path.exist?
// and File.read), and so does broom, within the same limit; a link to
// nothing is no config.json for Homebrew either, and a link to anything
// but a regular file is one Homebrew cannot read.
func TestAConfigThatIsALinkIsReadAsHomebrewReadsIt(t *testing.T) {
	for name, c := range map[string]struct {
		target    func(t *testing.T, dir string) string
		home      bool
		certainty Certainty
	}{
		"a file": {func(t *testing.T, dir string) string {
			t.Helper()

			path := filepath.Join(dir, "elsewhere.json")
			write(t, path, `{"env":{"appdir":"~/Applications"}}`)

			return path
		}, true, Certain},
		"nothing":  {func(_ *testing.T, dir string) string { return filepath.Join(dir, "gone.json") }, false, FromShell},
		"a folder": {func(_ *testing.T, dir string) string { return dir }, false, Unreadable},
		"over the limit": {func(t *testing.T, dir string) string {
			t.Helper()

			path := filepath.Join(dir, "large.json")
			write(t, path, `{"env":{"appdir":"~/Applications"},"x":"`+strings.Repeat("a", maxFile)+`"}`)

			return path
		}, false, Unreadable},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			room := record(t, e, "zed", "1.0", "20261201120000.000", `{"uninstall_artifacts":[{"app":["Zed.app"]}]}`)
			config := filepath.Join(room, ".metadata", "config.json")
			require.NoError(t, os.Remove(config))
			envtest.Symlink(t, c.target(t, t.TempDir()), config)

			want := e.SysPath("Applications")
			if c.home {
				want = e.HomePath("Applications")
			}

			records := Records(e)
			require.Len(t, records, 1)
			assert.Equal(t, want, records[0].AppDir)
			assert.Equal(t, c.certainty, records[0].Certainty)
		})
	}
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
