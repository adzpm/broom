package updates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

func lookup(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)

	return data
}

// Answers of Apple's lookup as it gave them on 17 December 2026.
func TestRecordedLookups(t *testing.T) {
	item, found, err := parseLookup(lookup(t, "lookup-xcode-am.json"), "com.apple.dt.Xcode")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "27.3", item.Version)
	assert.Equal(t, "26.6", item.MinSystem)
	assert.EqualValues(t, 497799835, item.TrackID)

	// The identifier is compared without regard to case, as macOS does.
	_, found, err = parseLookup(lookup(t, "lookup-unarchiver-am.json"), "CX.C3.TheUnarchiver")
	require.NoError(t, err)
	assert.True(t, found)

	// No result: the App Store of that country does not list it.
	_, found, err = parseLookup(lookup(t, "lookup-keynote-am.json"), "com.apple.iWork.Keynote")
	require.NoError(t, err)
	assert.False(t, found)

	// An answer for the iPhone and iPad (kind "software") is not the
	// Mac's: its version may not be the Mac's version.
	_, found, err = parseLookup(lookup(t, "lookup-testflight-us.json"), "com.apple.TestFlight")
	require.NoError(t, err)
	assert.False(t, found)

	// Another application's answer is not this one's.
	_, found, err = parseLookup(lookup(t, "lookup-xcode-am.json"), "com.example.other")
	require.NoError(t, err)
	assert.False(t, found)
}

func TestHostileLookups(t *testing.T) {
	for name, doc := range map[string]string{
		"not JSON":       "<html>busy</html>",
		"cut short":      `{"resultCount":1,"results":[{"kind":"mac-software"`,
		"empty":          "",
		"results absent": `{"resultCount":3}`,
	} {
		_, _, err := parseLookup([]byte(doc), "com.example.app")
		require.Error(t, err, name)
	}

	// A version too long to be one is passed over.
	_, found, err := parseLookup([]byte(`{"resultCount":1,"results":[{"kind":"mac-software","bundleId":"a.b","version":"`+
		strings.Repeat("1.", 200)+`"}]}`), "a.b")
	require.NoError(t, err)
	assert.False(t, found)

	// Only digits reach the page that open is given.
	assert.Equal(t, "macappstore://apps.apple.com/app/id42?mt=12", storePage(42))
	assert.Empty(t, storePage(-1))
	assert.Empty(t, storePage(0))
}

func TestTheQuestionNamesOnlyTheApplicationAndTheCountry(t *testing.T) {
	assert.Equal(t, "https://itunes.apple.com/lookup?bundleId=com.example.app&country=am&entity=macSoftware",
		lookupURL("com.example.app", "am"))
	assert.False(t, bundleID.MatchString("com.example.app&country=us"))
	assert.False(t, bundleID.MatchString(""))
}

func TestCountryOfTheAppStore(t *testing.T) {
	e := envtest.New(t)
	prefs := e.HomePath("Library", "Preferences")
	require.NoError(t, os.MkdirAll(prefs, 0o755))

	assert.Equal(t, "us", country(e, nil), "nothing known: the United States")

	writePlist(t, filepath.Join(prefs, ".GlobalPreferences.plist"), "AppleLocale", "ru_AM")
	assert.Equal(t, "am", country(e, nil), "the region of the Mac")

	writePlist(t, filepath.Join(prefs, "com.apple.itunesstored.plist"),
		"AccountsNotificationPlugin.ActiveStorefrontIdentifier", "143443-4,29")
	assert.Equal(t, "de", country(e, nil), "the storefront of the account wins")

	writePlist(t, filepath.Join(prefs, "com.apple.itunesstored.plist"),
		"AccountsNotificationPlugin.ActiveStorefrontIdentifier", "999999-1,1")
	assert.Equal(t, "am", country(e, nil), "a storefront broom does not know falls back to the region")

	assert.Equal(t, "fr", country(e, &sandboxFile{Country: "FR"}))
	assert.Equal(t, "us", country(e, &sandboxFile{Country: "x/../"}))
}

func writePlist(t *testing.T, path, key, value string) {
	t.Helper()

	require.NoError(t, os.WriteFile(path, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>`+key+`</key><string>`+value+`</string></dict></plist>`), 0o600))
}
