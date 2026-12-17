package updates

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func feed(t *testing.T, name string) []appcastItem {
	t.Helper()

	data, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err)

	items, err := parseAppcast(data)
	require.NoError(t, err)

	return items
}

// Feeds as their servers answered on 17 December 2026, judged against
// the copies installed on the Mac they were recorded on.
func TestRecordedFeeds(t *testing.T) {
	mac := machine{system: "27.2", arch: "arm64"}

	for _, c := range []struct {
		file, build, short string
		newer              bool
		best               string
	}{
		// The newest release is the second item, not the first.
		{"iterm.xml", "3.7.10", "3.7.10", false, "3.7.10"},
		// Build numbers of three parts; the newest of eight items first.
		{"transmission.xml", "14718.1.499", "4.1.4", true, "4.1.5"},
		// Release notes in the feed, as markup, which is never shown;
		// sparkle:os on every enclosure.
		{"prismlauncher.xml", "11.0.3", "11.0.3", true, "12.0.0"},
		// Items of other channels ("internal", "pre") are newer and are
		// not offered: the newest of the default channel is 5.4.1.
		{"betterdisplay.xml", "54635", "5.3.3", true, "5.4.1"},
		// Several builds of one marketing version.
		{"telegram.xml", "283726", "13.5.0", false, "13.5.0"},
	} {
		v := judge(feed(t, c.file), c.build, c.short, mac)
		require.NotNil(t, v.best, c.file)
		assert.Equal(t, c.newer, v.newer, c.file)
		assert.Equal(t, c.best, v.best.shown(), c.file)
	}
}

// What the Mac cannot run is not offered: the newest of the default
// channel needs a newer macOS, and the one before is what this Mac
// would get. The list says what the newer one needs.
func TestTheNewestTheMacCanRun(t *testing.T) {
	items := feed(t, "betterdisplay.xml")

	v := judge(items, "50131", "4.3.7", machine{system: "15.4", arch: "arm64"})
	require.NotNil(t, v.best)
	assert.Equal(t, "4.3.7", v.best.shown())
	assert.False(t, v.newer)
	assert.Equal(t, "26.3", v.needs)
	assert.Equal(t, "5.4.1", v.needsShown)

	// An unknown version of macOS holds nothing back.
	v = judge(items, "50131", "4.3.7", machine{})
	assert.Equal(t, "5.4.1", v.best.shown())
}

func TestHardwareAndOperatingSystem(t *testing.T) {
	items := []appcastItem{
		{Version: "300", Short: "3.0", Hardware: []string{"arm64"}},
		{Version: "250", Short: "2.5", OS: "windows"},
		{Version: "200", Short: "2.0"},
	}

	v := judge(items, "100", "1.0", machine{system: "15.0", arch: "x86_64"})
	assert.Equal(t, "2.0", v.best.shown(), "an Intel Mac is not offered what needs Apple silicon")

	v = judge(items, "100", "1.0", machine{system: "15.0", arch: "arm64"})
	assert.Equal(t, "3.0", v.best.shown())

	v = judge([]appcastItem{{Version: "300", MaxSystem: "13.9"}, {Version: "200"}}, "100", "1.0", machine{system: "15.0"})
	assert.Equal(t, "200", v.best.shown(), "a maximum version of macOS holds")
}

func TestSparkleTwoElementsAndEnclosureAttributes(t *testing.T) {
	items, err := parseAppcast([]byte(`<?xml version="1.0"?>
<rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle"><channel>
<item><sparkle:version>12</sparkle:version><sparkle:shortVersionString>1.2</sparkle:shortVersionString>
<enclosure url="https://x/1.2.zip" sparkle:version="99" sparkle:shortVersionString="9.9"/></item>
<item><enclosure url="https://x/1.1.zip" sparkle:version="11" sparkle:shortVersionString="1.1"
 sparkle:os="macos"/></item>
</channel></rss>`))
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Equal(t, "12", items[0].Version, "the element wins over the attribute")
	assert.Equal(t, "1.2", items[0].Short)
	assert.Equal(t, "11", items[1].Version)

	// Another prefix for Sparkle's namespace is the same namespace.
	items, err = parseAppcast([]byte(`<rss xmlns:s="http://www.andymatuschak.org/xml-namespaces/sparkle"><channel>
<item><enclosure s:version="7"/></item></channel></rss>`))
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "7", items[0].Version)
}

// A feed is untrusted. One that cannot be read safely is an error for
// that application, never a crash and never a long wait.
func TestHostileFeeds(t *testing.T) {
	for name, doc := range map[string]string{
		"an entity of the document's own": `<?xml version="1.0"?>
<!DOCTYPE rss [<!ENTITY a "aaaaaaaaaa"><!ENTITY b "&a;&a;&a;&a;&a;&a;&a;&a;&a;&a;">]>
<rss><channel><item><title>&b;</title></item></channel></rss>`,
		"an external entity": `<?xml version="1.0"?>
<!DOCTYPE rss [<!ENTITY x SYSTEM "file:///etc/passwd">]>
<rss><channel><item><title>&x;</title></item></channel></rss>`,
		"nested too deep":  "<rss>" + strings.Repeat("<a>", 100) + strings.Repeat("</a>", 100) + "</rss>",
		"too many items":   "<rss><channel>" + strings.Repeat("<item></item>", maxFeedItems+1) + "</channel></rss>",
		"cut short":        `<rss><channel><item><sparkle:version>1`,
		"not closed right": `<rss><channel><item></channel></item></rss>`,
		"a web page":       `<!DOCTYPE html><html><head><title>Moved</title></head><body>gone</body></html>`,
		"not XML":          "\x00\x01\x02 binary",
		"another charset":  `<?xml version="1.0" encoding="ISO-8859-1"?><rss><channel></channel></rss>`,
		"empty":            "",
	} {
		_, err := parseAppcast([]byte(doc))
		assert.Error(t, err, name)
	}
}

// Text in a feed is bounded, and what is kept of it is shown only
// through printable: no control character reaches the terminal.
func TestTextOfAFeedIsBoundedAndPrintedSafely(t *testing.T) {
	long := strings.Repeat("9", maxFeedText+10)

	items, err := parseAppcast([]byte(`<rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle"><channel>
<item><sparkle:version>` + long + `</sparkle:version>
<sparkle:shortVersionString>1.0&#x202E;&#x85;b</sparkle:shortVersionString></item>
</channel></rss>`))
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Empty(t, items[0].Version, "a text over the limit is not kept")
	assert.Equal(t, "1.0  b", items[0].Short,
		"a mark that turns the text and a control character, made spaces as they come in")
	assert.Equal(t, "1.0 [2J ", printable("1.0\x1b[2J\x07"))

	// The XML reader refuses control characters outright.
	_, err = parseAppcast([]byte("<rss><channel><item><title>\x1b[2J</title></item></channel></rss>"))
	require.Error(t, err)
	assert.Empty(t, clipVersion(strings.Repeat("1.", 100)))
}

// What a feed says about its releases is never rendered: only the link
// to the notes is kept, and only an HTTPS one.
func TestReleaseNotesAreALinkAtMost(t *testing.T) {
	assert.Equal(t, "https://example.com/notes.html", clipNotes("https://example.com/notes.html"))
	assert.Empty(t, clipNotes("javascript:alert(1)"))
	assert.Empty(t, clipNotes("http://example.com/notes.html"))
	assert.Empty(t, clipNotes("https://example.com/"+strings.Repeat("a", maxNotesLink)))
}

// A feed within its size can still be made of countless tokens.
func TestAFeedOfTooManyTokens(t *testing.T) {
	_, err := parseAppcast([]byte("<rss>" + strings.Repeat("<a/>", maxFeedTokens/2+1) + "</rss>"))
	require.ErrorIs(t, err, errFeedLimits)
}

// open is given a page of the App Store and nothing else.
func TestOnlyAnAppStorePageIsOpened(t *testing.T) {
	for _, page := range []string{
		"https://apps.apple.com/app/id42", "file:///Applications/Calculator.app", "/bin/sh",
		"macappstore://evil.example/app/id42", "", "-a Terminal",
	} {
		require.ErrorIs(t, openStorePage(t.Context(), page), ErrBadAddress, page)
	}
}
