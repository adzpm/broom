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
// their own way. Where the two differed, the stricter reading is the
// one: a file either of them refused is refused.
func TestTheStricterReadingWins(t *testing.T) {
	const (
		apps     = `{"artifacts":[{"app":["Zed.app"]}]}`
		receipt  = `{"loaded_from_api":true,"uninstall_flight_blocks":false}`
		withApps = `{"uninstall_artifacts":[{"app":["Zed.app"]}]}`
	)

	for name, tc := range map[string]struct {
		caskfile, receipt, config string
		read, known, flights      bool
		tap                       string
	}{
		"a plain definition": {caskfile: apps, receipt: receipt, read: true, known: true},
		"two dots in a row in the name of the application": {
			caskfile: `{"artifacts":[{"app":["0 A.D..app"]}]}`, receipt: receipt, read: true,
		},
		"a path through .. to the application": {
			caskfile: `{"artifacts":[{"app":["../Zed.app"]}]}`, receipt: receipt, read: true,
		},
		"variations that change the artifacts": {
			caskfile: `{"artifacts":[{"app":["Zed.app"]}],"variations":{"sonoma":{"artifacts":[]}}}`, receipt: receipt,
		},
		"variations broom cannot read": {
			caskfile: `{"artifacts":[{"app":["Zed.app"]}],"variations":7}`, receipt: receipt,
		},
		"a caskfile that is null":           {caskfile: `null`, receipt: withApps},
		"a caskfile that is a list":         {caskfile: `[]`, receipt: withApps},
		`"Artifacts" with a capital letter`: {caskfile: `{"Artifacts":[{"app":["Zed.app"]}]}`, receipt: receipt},
		"artifacts that are not stanzas":    {caskfile: `{"artifacts":[1]}`, receipt: withApps},
		"a receipt whose source is not an object": {
			caskfile: `{}`, receipt: `{"source":"homebrew/cask","uninstall_artifacts":[{"app":["Zed.app"]}]}`,
		},
		"a receipt whose tap is not a text": {
			caskfile: `{}`, receipt: `{"source":{"tap":7},"uninstall_artifacts":[{"app":["Zed.app"]}]}`,
		},
		"a receipt whose loaded_from_api is not true or false": {
			caskfile: `{}`, receipt: `{"loaded_from_api":"yes","uninstall_artifacts":[{"app":["Zed.app"]}]}`,
		},
		"flight blocks said with a text": {
			caskfile: `{}`, receipt: `{"uninstall_flight_blocks":"yes","uninstall_artifacts":[{"app":["Zed.app"]}]}`,
			flights: true,
		},
		"flight blocks said with a text, the artifacts in the caskfile": {
			caskfile: apps, receipt: `{"uninstall_flight_blocks":"yes"}`, read: true, known: true, flights: true,
		},
		"uninstall_artifacts broom cannot read": {
			caskfile: apps, receipt: `{"uninstall_artifacts":{"app":"Zed.app"}}`, flights: true,
		},
		"a sound receipt": {
			caskfile: `{}`, receipt: `{"source":{"tap":"homebrew/cask"},"uninstall_artifacts":[{"app":["Zed.app"]}]}`,
			read: true, known: true, tap: "homebrew/cask",
		},
		`"Source" with a capital letter`: {
			caskfile: `{}`, receipt: `{"Source":{"tap":"example/tap"},"uninstall_artifacts":[{"app":["Zed.app"]}]}`,
			read: true, known: true,
		},
		"something else than options in the app stanza": {
			caskfile: `{"artifacts":[{"app":["Zed.app","stray"]}]}`, receipt: receipt, read: true,
		},
		"a target that is not a text": {
			caskfile: `{"artifacts":[{"app":["Zed.app",{"target":7}]}]}`, receipt: receipt, read: true,
		},
		"a target that is null": {
			caskfile: `{"artifacts":[{"app":["Zed.app",{"target":null}]}]}`, receipt: receipt, read: true,
		},
		`"Target" with a capital letter`: {
			caskfile: `{"artifacts":[{"app":["Zed.app",{"Target":"Elsewhere.app"}]}]}`, receipt: receipt,
			read: true, known: true,
		},
		`"Explicit" and "AppDir" with capital letters`: {
			caskfile: apps, receipt: receipt, config: `{"Explicit":{"AppDir":"~/Applications"}}`, read: true, known: true,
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
			assert.Equal(t, tc.known, known, "every application known")
			assert.Equal(t, tc.flights, r.FlightBlocks, "flight blocks")
			assert.Equal(t, tc.tap, r.Tap, "tap")

			if tc.known {
				assert.Equal(t, []string{e.SysPath("Applications", "Zed.app")}, apps)
			}
		})
	}
}

// broom looks at no more than a bound of versions and timestamps in a
// record. With more, the latest may be one it did not see: the
// definition is not read.
func TestARecordOfTooManyVersionsIsNotRead(t *testing.T) {
	e := envtest.New(t)

	room := record(t, e, "zed", "9.0", "20261201120000.000", `{"uninstall_artifacts":[{"app":["Zed.app"]}]}`)
	for i := range maxVersionFolders {
		write(t, filepath.Join(room, ".metadata", fmt.Sprintf("1.%03d", i), "20250101120000.000", "Casks", "zed.json"),
			`{"artifacts":[{"app":["Zed.app"]}]}`)
	}

	records := Records(e)
	require.Len(t, records, 1)
	assert.False(t, records[0].Read)

	// One version less, and it is read.
	require.NoError(t, os.RemoveAll(filepath.Join(room, ".metadata", "1.000")))

	records = Records(e)
	require.Len(t, records, 1)
	assert.True(t, records[0].Read)
	assert.Equal(t, "9.0", records[0].Version)
}

func TestAppTargetsOfAShapeBroomDoesNotKnow(t *testing.T) {
	e := envtest.New(t)
	appdir := e.SysPath("Applications")

	for args, want := range map[string]string{
		`["Zed.app",{"target":"Zed Preview.app"},null]`: filepath.Join(appdir, "Zed Preview.app"),
		`["Zed.app","stray"]`:                           "",
		`["Zed.app",{"target":""}]`:                     "",
		`["Zed.app",{"target":7}]`:                      "",
		`["0 A.D..app"]`:                                "",
		`["../Zed.app"]`:                                "",
		`["x/../Zed.app",{"target":"Zed.app"}]`:         "",
	} {
		assert.Equal(t, want, appTarget(e, appdir, json.RawMessage(args)), args)
	}
}
