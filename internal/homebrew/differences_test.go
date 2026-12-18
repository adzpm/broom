package homebrew

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// The uninstaller and the list of updates once read the Caskroom each
// their own way. A record now says what was read of it and, apart, what
// makes it uncertain; each module decides what that means for it.
func TestWhatARecordSaysOfItsDefinition(t *testing.T) {
	const (
		apps     = `{"artifacts":[{"app":["Zed.app"]}]}`
		receipt  = `{"loaded_from_api":true,"uninstall_flight_blocks":false}`
		withApps = `{"uninstall_artifacts":[{"app":["Zed.app"]}]}`
	)

	zed := []string{"Zed.app"}

	for name, tc := range map[string]struct {
		caskfile, receipt, config string
		// apps are the names of the bundles Apps gives, in the
		// application folder of the record.
		apps                     []string
		read, known, varies      bool
		flights, broken, fromAPI bool
		tap                      string
		appsIn                   string
	}{
		"a plain definition": {caskfile: apps, receipt: receipt, read: true, known: true, apps: zed, fromAPI: true},
		"two dots in a row in the name, as cask 0-ad has": {
			caskfile: `{"artifacts":[{"app":["0 A.D..app"]}]}`, receipt: receipt,
			read: true, known: true, apps: []string{"0 A.D..app"}, fromAPI: true,
		},
		"a path through .. to the application": {
			caskfile: `{"artifacts":[{"app":["../Zed.app"]}]}`, receipt: receipt, read: true, fromAPI: true,
		},
		"variations that change the artifacts": {
			caskfile: `{"artifacts":[{"app":["Zed.app"]}],"variations":{"sonoma":{"artifacts":[]}}}`, receipt: receipt,
			read: true, known: true, varies: true, apps: zed, fromAPI: true,
		},
		"variations of the download only": {
			caskfile: `{"artifacts":[{"app":["Zed.app"]}],"variations":{"sonoma":{"url":"x"}}}`, receipt: receipt,
			read: true, known: true, apps: zed, fromAPI: true,
		},
		"variations broom cannot read": {
			caskfile: `{"artifacts":[{"app":["Zed.app"]}],"variations":7}`, receipt: receipt,
			read: true, known: true, varies: true, apps: zed, fromAPI: true,
		},
		"language variations that change the artifacts": {
			caskfile: `{"artifacts":[{"app":["Zed.app"]}],"language_variations":[{"artifacts":[]}]}`, receipt: receipt,
			read: true, known: true, varies: true, apps: zed, fromAPI: true,
		},
		"a caskfile that is null":   {caskfile: `null`, receipt: withApps},
		"a caskfile that is a list": {caskfile: `[]`, receipt: withApps},
		`"Artifacts" with a capital letter`: {
			caskfile: `{"Artifacts":[{"app":["Zed.app"]}]}`, receipt: receipt, fromAPI: true,
		},
		"artifacts that are not stanzas": {caskfile: `{"artifacts":[1]}`, receipt: withApps},
		"the artifacts in the receipt":   {caskfile: `{}`, receipt: withApps, read: true, known: true, apps: zed},
		"a receipt whose source is not an object": {
			caskfile: `{}`, receipt: `{"source":"homebrew/cask","uninstall_artifacts":[{"app":["Zed.app"]}]}`,
			read: true, known: true, apps: zed,
		},
		"a receipt whose tap is not a text": {
			caskfile: `{}`, receipt: `{"source":{"tap":7},"uninstall_artifacts":[{"app":["Zed.app"]}]}`,
			read: true, known: true, apps: zed,
		},
		"a receipt whose loaded_from_api is not true or false": {
			caskfile: `{}`,
			receipt: `{"loaded_from_api":"yes","source":{"tap":"homebrew/cask"},` +
				`"uninstall_artifacts":[{"app":["Zed.app"]}]}`,
			read: true, known: true, apps: zed, tap: "homebrew/cask",
		},
		"flight blocks said with a text": {
			caskfile: `{}`, receipt: `{"uninstall_flight_blocks":"yes","uninstall_artifacts":[{"app":["Zed.app"]}]}`,
			read: true, known: true, apps: zed, flights: true,
		},
		"uninstall_artifacts broom cannot read, the artifacts in the caskfile": {
			caskfile: apps, receipt: `{"uninstall_artifacts":{"app":"Zed.app"}}`,
			read: true, known: true, apps: zed, flights: true, broken: true,
		},
		"uninstall_artifacts broom cannot read, none in the caskfile": {
			caskfile: `{}`, receipt: `{"uninstall_artifacts":{"app":"Zed.app"}}`, flights: true, broken: true,
		},
		"a receipt that is not JSON": {caskfile: apps, receipt: `{`, read: true, known: true, apps: zed},
		"a receipt with its source": {
			caskfile: `{}`, receipt: `{"source":{"tap":"homebrew/cask"},"uninstall_artifacts":[{"app":["Zed.app"]}]}`,
			read: true, known: true, apps: zed, tap: "homebrew/cask",
		},
		`"Source" with a capital letter`: {
			caskfile: `{}`, receipt: `{"Source":{"tap":"example/tap"},"uninstall_artifacts":[{"app":["Zed.app"]}]}`,
			read: true, known: true, apps: zed,
		},
		"something else than options in the app stanza": {
			caskfile: `{"artifacts":[{"app":["Zed.app","stray"]}]}`, receipt: receipt, read: true, apps: zed, fromAPI: true,
		},
		"a target that is not a text": {
			caskfile: `{"artifacts":[{"app":["Zed.app",{"target":7}]}]}`, receipt: receipt, read: true, apps: zed,
			fromAPI: true,
		},
		"a target that is null": {
			caskfile: `{"artifacts":[{"app":["Zed.app",{"target":null}]}]}`, receipt: receipt, read: true, apps: zed,
			fromAPI: true,
		},
		`"Target" with a capital letter`: {
			caskfile: `{"artifacts":[{"app":["Zed.app",{"Target":"Elsewhere.app"}]}]}`, receipt: receipt,
			read: true, known: true, apps: zed, fromAPI: true,
		},
		`"Explicit" and "AppDir" with capital letters`: {
			caskfile: apps, receipt: receipt, config: `{"Explicit":{"AppDir":"~/Applications"}}`,
			read: true, known: true, apps: zed, fromAPI: true,
		},
		"an appdir given on the command line": {
			caskfile: apps, receipt: receipt, config: `{"explicit":{"appdir":"~/Applications"}}`,
			read: true, known: true, apps: zed, fromAPI: true, appsIn: "home",
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)

			room := record(t, e, "zed", "1.0", "20261201120000.000", tc.receipt)
			write(t, filepath.Join(room, ".metadata", "1.0", "20261201120000.000", "Casks", "zed.json"), tc.caskfile)

			if tc.config != "" {
				write(t, filepath.Join(room, ".metadata", "config.json"), tc.config)
			}

			records := Records(e)
			require.Len(t, records, 1)

			r := records[0]
			apps, known := r.Apps(e)

			assert.Equal(t, tc.read, r.Read, "read")
			assert.Equal(t, tc.known, known, "every app stanza known")
			assert.Equal(t, tc.varies, r.Varies, "varies")
			assert.Equal(t, tc.flights, r.FlightBlocks, "flight blocks")
			assert.Equal(t, tc.broken, r.BrokenReceipt, "broken receipt")
			assert.Equal(t, tc.fromAPI, r.FromAPI, "from the API")
			assert.Equal(t, tc.tap, r.Tap, "tap")

			dir := e.SysPath("Applications")
			if tc.appsIn == "home" {
				dir = e.HomePath("Applications")
			}

			var want []string
			for _, a := range tc.apps {
				want = append(want, filepath.Join(dir, a))
			}

			assert.Equal(t, want, apps)
		})
	}
}

// Every version and timestamp of a record is looked at, and every entry
// of the folder of the installed version: the latest is the latest.
func TestEveryVersionOfARecordIsLookedAt(t *testing.T) {
	e := envtest.New(t)

	room := record(t, e, "zed", "9.0", "20261201120000.000", `{"uninstall_artifacts":[{"app":["Zed.app"]}]}`)
	for i := range 250 {
		write(t, filepath.Join(room, ".metadata", fmt.Sprintf("1.%03d", i), "20250101120000.000", "Casks", "zed.json"),
			`{"artifacts":[{"app":["Old.app"]}]}`)
		write(t, filepath.Join(room, "9.0", fmt.Sprintf("file%03d", i)), "")
	}

	envtest.Symlink(t, "/Applications/Zed.app", filepath.Join(room, "9.0", "zed.app"))

	records := Records(e)
	require.Len(t, records, 1)
	assert.True(t, records[0].Read)
	assert.Equal(t, "9.0", records[0].Version)
	assert.Equal(t, []string{"zed.app"}, records[0].Staged)

	apps, known := records[0].Apps(e)
	assert.True(t, known)
	assert.Equal(t, []string{e.SysPath("Applications", "Zed.app")}, apps)
}

func TestTheTargetsOfAppStanzas(t *testing.T) {
	e := envtest.New(t)
	appdir := e.SysPath("Applications")

	type want struct {
		path  string
		exact bool
	}

	for args, w := range map[string]want{
		`["Zed.app",{"target":"Zed Preview.app"},null]`: {filepath.Join(appdir, "Zed Preview.app"), true},
		`["0 A.D..app"]`: {filepath.Join(appdir, "0 A.D..app"), true},
		`["Doukutsu.app",{"target":"Cave Story.app"}]`: {filepath.Join(appdir, "Cave Story.app"), true},
		`["Zed.app","stray"]`:                          {filepath.Join(appdir, "Zed.app"), false},
		`["Zed.app",{"target":""}]`:                    {filepath.Join(appdir, "Zed.app"), false},
		`["Zed.app",{"target":7}]`:                     {filepath.Join(appdir, "Zed.app"), false},
		`["../Zed.app"]`:                               {},
		`["x/../Zed.app",{"target":"Zed.app"}]`:        {},
		`["Zed.app",{"target":"a/../Zed.app"}]`:        {},
		`["Zed.app",{"target":".."}]`:                  {},
		`["Zed"]`:                                      {},
	} {
		path, exact := target(e, appdir, json.RawMessage(args))
		assert.Equal(t, w.path, path, args)
		assert.Equal(t, w.exact, exact, args)
	}
}

// A caskfile is a regular file of the record: one that is a link, to a
// file however good, is not opened, and a record that has no other is
// not a cask Homebrew counts. The next kind of caskfile still counts.
func TestACaskfileThatIsALinkIsNotRead(t *testing.T) {
	e := envtest.New(t)

	room := record(t, e, "zed", "1.0", "20261201120000.000", `{"uninstall_artifacts":[{"app":["Zed.app"]}]}`)
	casks := filepath.Join(room, ".metadata", "1.0", "20261201120000.000", "Casks")
	elsewhere := filepath.Join(e.Root, "elsewhere.json")
	write(t, elsewhere, `{"artifacts":[{"app":["Zed.app"]}]}`)
	require.NoError(t, os.Remove(filepath.Join(casks, "zed.json")))
	envtest.Symlink(t, elsewhere, filepath.Join(casks, "zed.json"))

	assert.Empty(t, Records(e), "a record whose only caskfile is a link")

	write(t, filepath.Join(casks, "zed.internal.json"), `{"artifacts":[{"app":["Zed.app"]}]}`)

	records := Records(e)
	require.Len(t, records, 1)
	assert.Equal(t, filepath.Join(casks, "zed.internal.json"), records[0].Caskfile)
}

// broom looks at no more than maxCasks entries of one Caskroom, the
// first by name: a record past them is not read.
func TestTheEntriesOfACaskroomAreBounded(t *testing.T) {
	e := envtest.New(t)
	room := e.SysPath("opt", "homebrew", "Caskroom")

	for _, token := range []string{"a-first", "z-last"} {
		write(t, filepath.Join(room, token, ".metadata", "1.0", "1", "Casks", token+".json"), `{}`)
	}

	for i := range maxCasks - 1 {
		write(t, filepath.Join(room, fmt.Sprintf("f%05d", i)), "")
	}

	records := Records(e)
	require.Len(t, records, 1)
	assert.Equal(t, "a-first", records[0].Token)

	require.NoError(t, os.Remove(filepath.Join(room, "f00000")))
	assert.Len(t, Records(e), 2)
}
