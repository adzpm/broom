package uninstall

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// The inventory the list of outdated applications is handed is the
// uninstaller's own: the same applications, with what their Info.plist
// says about how they update.
func TestTheInventoryIsTheUninstallersList(t *testing.T) {
	e := envtest.New(t)

	editor := e.SysPath("Applications", "Editor.app")
	writeBundle(t, editor, `<key>CFBundleIdentifier</key><string>com.example.editor</string>
<key>CFBundleShortVersionString</key><string>4.2.1</string><key>CFBundleVersion</key><string>4210</string>
<key>SUFeedURL</key><string>https://example.com/appcast.xml</string>`)

	notes := e.SysPath("Applications", "Utilities", "Notes.app")
	writeBundle(t, notes, `<key>CFBundleIdentifier</key><string>com.vendor.notes</string>
<key>CFBundleShortVersionString</key><string>2.0</string><key>KSProductID</key><string>x</string>`)
	envtest.Write(t, filepath.Join(notes, "Contents", "_MASReceipt", "receipt"), 4)

	envtest.Symlink(t, editor, e.SysPath("Applications", "Editor Link.app"))

	apps := Inventory(e)
	require.Len(t, apps, 3)

	byName := map[string]Installed{}
	for _, a := range apps {
		byName[a.Name] = a
	}

	assert.Equal(t, Installed{
		Path: editor, Name: "Editor", ID: "com.example.editor", Short: "4.2.1", Build: "4210",
		Feed: "https://example.com/appcast.xml",
	}, byName["Editor"])
	assert.True(t, byName["Notes"].Store)
	assert.True(t, byName["Notes"].Keystone)
	assert.True(t, byName["Editor Link"].Alias, "a link to an application of the list is that application")
}

func writeBundle(t *testing.T, bundle, keys string) {
	t.Helper()

	envtest.Mkdir(t, filepath.Join(bundle, "Contents", "MacOS"))
	require.NoError(t, os.WriteFile(filepath.Join(bundle, "Contents", "Info.plist"), []byte(`<?xml version="1.0"?>
<plist version="1.0"><dict>`+keys+`</dict></plist>`), 0o600))
}
