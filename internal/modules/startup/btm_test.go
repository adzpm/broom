package startup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/launchd"
)

// Types and dispositions as System Settings writes them.
const (
	typeApp          = 0x2
	typeLoginItem    = 0x4
	typeAgent        = 0x8
	typeDeveloper    = 0x20
	typeQuickLook    = 0x800
	typeLegacyAgent  = 0x10008
	typeLegacyDaemon = 0x10010

	on         = 11 // enabled, allowed, notified
	switchedOf = 9  // enabled, not allowed
	registered = 2  // allowed, registered nothing to start
)

func TestLoginItemsComeFromTheBackgroundItemsStore(t *testing.T) {
	f := newFixture(t)

	f.program("/Applications/Example.app/Contents/MacOS/Example")
	f.program("/Applications/Example.app/Contents/Library/LoginItems/Helper.app/Contents/MacOS/Helper")
	f.program("/Applications/Notes Plus.app/Contents/MacOS/Notes Plus")
	f.job(f.real("/Applications/Example.app/Contents/Library/LaunchAgents/com.example.embedded.plist"),
		"com.example.embedded", "")
	f.load("com.example.embedded", launchd.SimService{PID: 9})

	f.writeStore(18, userUUID,
		storeRecord{
			Type: typeApp, Disposition: on, Identifier: "2.com.example.app", Name: "Example",
			Developer: "Example Inc", Team: "EXAMPLE123", URL: "file:///Applications/Example.app/",
		},
		storeRecord{
			Type: typeApp, Disposition: switchedOf, Identifier: "2.com.notesplus", Name: "Notes Plus",
			Developer: "Notes Plus GmbH", URL: "file:///Applications/Notes%20Plus.app/",
		},
		storeRecord{
			Type: typeApp, Disposition: on, Identifier: "2.org.gone", Name: "Gone",
			URL: "file:///Applications/Gone.app/",
		},
		storeRecord{
			Type: typeLoginItem, Disposition: on, Identifier: "4.com.example.helper", Name: "Helper",
			Developer: "Example Inc", Team: "EXAMPLE123",
			URL: "Contents/Library/LoginItems/Helper.app", Container: "2.com.example.app",
		},
		storeRecord{
			Type: typeAgent, Disposition: on, Identifier: "8.com.example.embedded", Name: "Example Agent",
			Developer: "Example Inc", Team: "EXAMPLE123",
			URL: "Contents/Library/LaunchAgents/com.example.embedded.plist", Container: "2.com.example.app",
		},
		// Not startup items: registered nothing, a developer, an extension.
		storeRecord{Type: typeApp, Disposition: registered, Identifier: "2.com.quiet", Name: "Quiet",
			URL: "file:///Applications/Quiet.app/"},
		storeRecord{Type: typeDeveloper, Disposition: registered, Identifier: "Example Inc", Name: "Example Inc"},
		storeRecord{Type: typeQuickLook, Disposition: on, Identifier: "2048.com.example.ql", Name: "Preview.appex"},
		// A helper that is not registered to start.
		storeRecord{Type: typeLoginItem, Disposition: 8, Identifier: "4.com.example.unused", Name: "Unused",
			URL: "Contents/Library/LoginItems/Unused.app", Container: "2.com.example.app"},
	)

	inv := f.scan()
	assert.Empty(t, inv.Notes)
	assert.Equal(t, []string{"Example", "Gone", "Helper", "Notes Plus", "com.example.embedded"}, labels(inv))

	app := f.item("Example")
	assert.Equal(t, KindLoginItem, app.Kind)
	assert.Equal(t, f.real("/Applications/Example.app"), app.Path)
	assert.Equal(t, "Example Inc (EXAMPLE123), recorded by macOS", app.Maker(),
		"the name is the store's: broom read it there and verified nothing")
	assert.True(t, app.Recorded)
	assert.Equal(t, SourceStore, app.MakerSource())
	assert.Equal(t, wordOn, app.Standing().Word)
	assert.True(t, app.InSettings)
	assert.False(t, changeable(app), "login items are switched in System Settings")

	off := f.item("Notes Plus")
	assert.True(t, off.SettingsOff)
	assert.Equal(t, wordSettingsOff, off.Standing().Word)
	assert.Equal(t, f.real("/Applications/Notes Plus.app"), off.Path, "the URL is decoded")

	gone := f.item("Gone")
	assert.True(t, gone.Broken())
	assert.Equal(t, goneApplication, gone.GoneWhat)
	assert.Equal(t, "/Applications/Gone.app", gone.Gone)

	helper := f.item("Helper")
	assert.Equal(t, KindLoginItem, helper.Kind)
	assert.Equal(t, f.real("/Applications/Example.app/Contents/Library/LoginItems/Helper.app"), helper.Path,
		"a helper lives inside the application that contains it")
	assert.Equal(t, "Example", helper.Owner)
	assert.False(t, helper.Broken())

	agent := f.item("com.example.embedded")
	assert.Equal(t, KindBackground, agent.Kind)
	assert.Equal(t, wordRunning, agent.Standing().Word, "launchd is asked by the label in the identifier")
	assert.Equal(t, "Example", agent.Owner)
	assert.False(t, changeable(agent))

	// None of them can be acted on.
	for _, p := range f.worker().planAll(t.Context(), ActDisable, inv.Items) {
		require.ErrorIs(t, p.Refused, errNotYours)
		assert.Empty(t, p.Steps)
	}
}

func TestSystemSettingsSwitchOfAPropertyList(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.example.allowed")
	f.healthy("com.example.switchedoff")
	f.healthy("com.example.unknown")
	f.program("/Library/PrivilegedHelperTools/helperd")
	f.job(f.env.SysPath("Library", "LaunchDaemons", "com.example.helperd.plist"), "com.example.helperd",
		programKey("/Library/PrivilegedHelperTools/helperd"))

	f.writeStore(18, userUUID,
		storeRecord{
			Type: typeLegacyAgent, Disposition: on, Identifier: "8.com.example.allowed", Name: "Example",
			Developer: "Example Inc", Team: "EXAMPLE123",
			URL: "file:///Users/test/Library/LaunchAgents/com.example.allowed.plist",
		},
		storeRecord{
			Type: typeLegacyAgent, Disposition: switchedOf, Identifier: "8.com.example.switchedoff", Name: "Example",
			Developer: "Example Inc", Team: "EXAMPLE123",
			URL: "file:///Users/test/Library/LaunchAgents/com.example.switchedoff.plist",
		},
	)

	// Daemons are in the part of the store that is everybody's.
	f.writeStore(18, btmEveryUser, storeRecord{
		Type: typeLegacyDaemon, Disposition: switchedOf, Identifier: "16.com.example.helperd", Name: "Example",
		Developer: "Example Inc", URL: "file:///Library/LaunchDaemons/com.example.helperd.plist",
	})

	inv := f.scan()
	assert.Len(t, inv.Items, 4, "a property list is listed once, not again as an item of the store")

	allowed := f.item("com.example.allowed")
	assert.True(t, allowed.InSettings)
	assert.False(t, allowed.SettingsOff)
	assert.Equal(t, "Example Inc (EXAMPLE123), recorded by macOS", allowed.Maker(), "who made it, as macOS recorded it")

	off := f.item("com.example.switchedoff")
	assert.True(t, off.SettingsOff)
	assert.Equal(t, wordSettingsOff, off.Standing().Word)

	assert.False(t, f.item("com.example.unknown").InSettings)
	assert.True(t, f.item("com.example.helperd").SettingsOff)

	// Switching it off a second time, with launchctl, would only hide
	// the switch that is already off.
	p := f.plan(ActDisable, "com.example.switchedoff")
	require.ErrorIs(t, p.Refused, errSettingsOff)
}

func TestTheNewestStoreOfTheUserIsRead(t *testing.T) {
	f := newFixture(t)

	f.program("/Applications/Old.app/x")
	f.program("/Applications/New.app/x")

	f.writeStore(16, userUUID, storeRecord{
		Type: typeApp, Disposition: on, Identifier: "2.old", Name: "Old", URL: "file:///Applications/Old.app/",
	})
	f.writeStore(18, userUUID, storeRecord{
		Type: typeApp, Disposition: on, Identifier: "2.new", Name: "New", URL: "file:///Applications/New.app/",
	})
	// Somebody else's items, in a newer format still.
	f.writeStore(19, "0B0B0B0B-0000-4000-8000-000000000502", storeRecord{
		Type: typeApp, Disposition: on, Identifier: "2.theirs", Name: "Theirs", URL: "file:///Applications/Old.app/",
	})

	assert.Equal(t, []string{"New"}, labels(f.scan()))
}

func TestAStoreThatCannotBeReadIsSaidNotGuessed(t *testing.T) {
	note := func(f *fixture) string {
		t.Helper()

		inv := f.scan()
		assert.Empty(t, inv.Items)
		require.Len(t, inv.Notes, 1)
		assert.Contains(t, inv.Notes[0], "Login items could not be read")
		assert.Contains(t, inv.Notes[0], "System Settings > General > Login Items & Extensions")

		return inv.Notes[0]
	}

	t.Run("no store", func(t *testing.T) {
		assert.Contains(t, note(newFixture(t)), "was not found")
	})

	t.Run("no file for this user", func(t *testing.T) {
		f := newFixture(t)
		f.writeStore(18, "0B0B0B0B-0000-4000-8000-000000000502", storeRecord{
			Type: typeApp, Disposition: on, Identifier: "2.x", Name: "Theirs", URL: "file:///Applications/X.app/",
		})

		assert.Contains(t, note(f), "was not found")
	})

	t.Run("the user cannot be identified", func(t *testing.T) {
		f := newFixture(t)
		f.sim.SetUserUUID("")

		assert.Contains(t, note(f), "the user's identifier is not known")
	})

	t.Run("not an archive", func(t *testing.T) {
		f := newFixture(t)
		path := filepath.Join(btmDir(f.env), "BackgroundItems-v18-"+userUUID+".btm")

		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))

		body := plistHead + "<key>version</key><integer>18</integer></dict></plist>"
		require.NoError(t, os.WriteFile(path, []byte(body), 0o644))

		assert.Contains(t, note(f), "a form broom does not know")
	})

	t.Run("an archive of something else", func(t *testing.T) {
		f := newFixture(t)
		f.writeStore(18, userUUID)

		assert.Contains(t, note(f), "a form broom does not know")
	})

	t.Run("garbage", func(t *testing.T) {
		f := newFixture(t)
		path := filepath.Join(btmDir(f.env), "BackgroundItems-v18-"+userUUID+".btm")

		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("\x00garbage", 100)), 0o644))

		note(f)
	})
}

func TestStoreRecordsDoNotCarryControlCharactersToTheScreen(t *testing.T) {
	f := newFixture(t)

	f.writeStore(18, userUUID, storeRecord{
		Type: typeApp, Disposition: on, Identifier: "2.evil", Name: "Evil\x1b[2J\nApp",
		Developer: "Dev\x07eloper", URL: "file:///Applications/Evil.app/",
	})

	inv := f.scan()
	require.Len(t, inv.Items, 1)
	assert.Equal(t, "Evil [2J App", inv.Items[0].Label)
	assert.Equal(t, "Dev eloper", inv.Items[0].Developer)
}
