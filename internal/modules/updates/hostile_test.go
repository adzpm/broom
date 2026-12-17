package updates

// Text from outside broom is untrusted. These tests came from the
// review of the pull request that added the module (each failed on its
// head then), and grew into a walk through every field of every source.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/ui"
)

// A version of macOS named by a server reaches the screen through the
// note "{version} needs macOS {system}.": an escape sequence from the
// App Store's answer, or a direction override from a feed, must not.
func TestServerTextInNotesIsPrintedSafely(t *testing.T) {
	e := envtest.New(t)

	storeURL := lookupURL("com.vendor.notes", "us")
	web := &fakeWeb{answers: map[string][]byte{
		storeURL: []byte(`{"resultCount":1,"results":[{"kind":"mac-software","bundleId":"com.vendor.notes",` +
			`"version":"9.0","minimumOsVersion":"99\u001b]0;owned\u0007\u001b[2J","trackId":42}]}`),
		"https://example.com/editor.xml": []byte(`<rss xmlns:sparkle="` + sparkleNS + `"><channel>
<item><sparkle:version>9000</sparkle:version><sparkle:shortVersionString>9.0&#x202E;txt.exe</sparkle:shortVersionString>
<sparkle:minimumSystemVersion>99&#x202E;</sparkle:minimumSystemVersion></item>
</channel></rss>`),
	}}

	apps := []App{
		{Path: bundle(t, e, "Notes"), Name: "Notes", ID: "com.vendor.notes", Short: "2.0", Store: true},
		{Path: bundle(t, e, "Editor"), Name: "Editor", ID: "com.example.editor", Short: "4.2", Build: "4200",
			Feed: "https://example.com/editor.xml"},
	}

	r := survey(e, apps, &sandboxFile{Country: "us"})
	r.Machine.system = "26.0"
	r.check(t.Context(), web, e.Now, nil)

	for _, en := range r.Entries {
		for _, line := range explain(e, en, true) {
			assert.NotContains(t, line, "\x1b", "%s: an escape from a server reaches the terminal: %q", en.App.Name, line)
			assert.NotContains(t, line, "\u202e", "%s: a direction override from a feed reaches the terminal: %q",
				en.App.Name, line)
		}
	}
}

// The application's own version, from its Info.plist, reaches the
// note "The application ({version}) is newer than Homebrew's data.".
func TestInfoPlistVersionInBrewNoteIsPrintedSafely(t *testing.T) {
	e := envtest.New(t)
	casks(t, e, `[{"token":"viewer","version":"1.2"}]`, map[string]string{"viewer": "1.0"})

	apps := []App{{Path: e.SysPath("Applications", "viewer.app"), Name: "viewer", Short: "3.0\x1b[2J"}}
	r := survey(e, apps, nil)

	for _, line := range explain(e, r.Entries[0], true) {
		assert.False(t, strings.ContainsRune(line, 0x1b), "an escape from Info.plist reaches the terminal: %q", line)
	}
}

// The same, end to end on the screen: the raw frame the terminal gets
// must not hold the server's OSC sequence (it would retitle the window).
func TestNoServerEscapeReachesTheFrame(t *testing.T) {
	e := envtest.New(t)
	web := &fakeWeb{answers: map[string][]byte{
		lookupURL("com.vendor.notes", "us"): []byte(`{"resultCount":1,"results":[{"kind":"mac-software",` +
			`"bundleId":"com.vendor.notes","version":"9.0","minimumOsVersion":"99\u001b]0;owned\u0007","trackId":42}]}`),
	}}
	apps := []App{{Path: bundle(t, e, "Notes"), Name: "Notes", ID: "com.vendor.notes", Short: "2.0", Store: true}}

	d := drive(t, e, apps, web)

	// What c brings back, on a Mac with macOS 26 (the test env has no
	// SystemVersion.plist to read it from).
	r := survey(e, apps, &sandboxFile{Country: "us"})
	r.Machine.system = "26.0"
	r.check(t.Context(), web, e.Now, nil)
	d.s.show(r)

	frame := d.s.View(100, 20)
	assert.NotContains(t, frame, "\x1b]0;owned", "the frame carries the server's escape sequence")
}

// A cask that also names a Sparkle feed: Homebrew's data on disk, less
// than a day old, says the installed version is what it offers; the
// feed, asked a moment ago, offers a newer one. The list says update.
func TestHomebrewDataDoesNotHideALiveUpdate(t *testing.T) {
	e := envtest.New(t)
	casks(t, e, `[{"token":"viewer","version":"1.2"}]`, map[string]string{"viewer": "1.2"})

	feedURL := "https://example.com/viewer.xml"
	web := &fakeWeb{answers: map[string][]byte{feedURL: []byte(`<rss xmlns:sparkle="` + sparkleNS + `"><channel>
<item><sparkle:version>130</sparkle:version><sparkle:shortVersionString>1.3</sparkle:shortVersionString></item>
</channel></rss>`)}}

	apps := []App{{
		Path: e.SysPath("Applications", "viewer.app"), Name: "viewer", Short: "1.2", Build: "120", Feed: feedURL,
	}}

	r := survey(e, apps, nil)
	r.check(t.Context(), web, e.Now, nil)

	en := r.Entries[0]
	assert.Equal(t, StatusUpdate, en.Answers[1].Status, "the feed says 1.3 is out")
	assert.NotEqual(t, StatusUpToDate, en.Status(),
		"the list says up to date on the strength of Homebrew's data while the feed offers 1.3: %q",
		explain(e, en, false))
}

// 'r' reads the list again from disk, and goes nowhere; only c does.
func TestReadingAgainAsksNobody(t *testing.T) {
	e, apps, web := screenApps(t)
	d := drive(t, e, apps, web)

	d.keys("r", "s", "/", "esc", "down")
	assert.Zero(t, web.count(), "r, s, / and moving ask nobody")
}

// TestNoTextFromOutsideReachesTheTerminal walks every field of every
// source with hostile values (escape sequences, an OSC that retitles the
// terminal, a mark that turns the text, C1 controls, line breaks that
// would forge a line) and checks every output: the details, the frame of
// the screen, the command line, JSON, and the brew command shown.
func TestNoTextFromOutsideReachesTheTerminal(t *testing.T) {
	const (
		esc    = "\x1b[2J"
		osc    = "\x1b]0;owned\a"
		forged = "\nFORGED"
	)

	e := envtest.New(t)

	hostileHomebrew(t, e, esc)

	feedURL, storeURL := "https://example.com/feed.xml", lookupURL("com.vendor.notes", "us")
	web := &fakeWeb{answers: map[string][]byte{
		feedURL: []byte(`<rss xmlns:sparkle="` + sparkleNS + `"><channel><item>
<sparkle:version>9000</sparkle:version><sparkle:shortVersionString>9.0&#x202E;txt&#x85;</sparkle:shortVersionString>
<sparkle:minimumSystemVersion>9&#x2028;9</sparkle:minimumSystemVersion>
<sparkle:releaseNotesLink>https://example.com/&#x202E;notes</sparkle:releaseNotesLink>
</item></channel></rss>`),
		storeURL: []byte(`{"resultCount":1,"results":[{"kind":"mac-software","bundleId":"com.vendor.notes",` +
			`"version":"9.0\u001b[2J","minimumOsVersion":"99\u001b]0;owned\u0007\nFORGED","trackId":42}]}`),
	}}

	// The feed's server sends the request on, with hosts in its Location
	// headers that a terminal would turn or take for a control.
	web.locations = map[string][]string{feedURL: {
		"https://evil%E2%80%AEmoc.example.com/next", "https://a\u0085b.example.com/next",
		"https://c%C2%9Bd.example.com/next",
	}}

	apps := []App{
		{
			Path: e.SysPath("Applications", "Editor.app"), Name: "Ed" + esc + "\u202eitor" + forged,
			ID: "com.example.editor" + osc, Short: "4.2" + esc + forged, Build: "4200\u202e", Feed: feedURL + "\x1b",
		},
		{Path: e.SysPath("Applications", "Notes.app"), Name: "Notes", ID: "com.vendor.notes", Short: "2.0\u0085",
			Store: true},
		{Path: e.SysPath("Applications", "viewer.app"), Name: "viewer", Short: "1.0" + osc, Build: "1.0" + forged},
		{Path: e.SysPath("Applications", "tool.app"), Name: "tool", Short: "2.0" + esc},
	}

	clean := func(where, s string) {
		t.Helper()

		for _, r := range s {
			if !unicode.IsPrint(r) {
				t.Errorf("%s: %U reaches the output: %q", where, r, s)

				return
			}
		}
	}

	// The details and the brew command.
	r := survey(e, apps, &sandboxFile{Country: "us"})
	r.Machine.system = "26.0"
	r.check(t.Context(), web, e.Now, nil)
	require.Equal(t, 2, web.count(), "the feed and the lookup were asked")

	for _, en := range r.Entries {
		for _, line := range explain(e, en, true) {
			clean(en.App.Name, line)
		}

		clean("how", en.How())

		for _, a := range en.Answers {
			for _, s := range []string{a.Installed, a.Available, a.Note, a.Command, a.Token, a.Address, a.Host, a.Notes} {
				clean(string(a.Source), s)
			}
		}
	}

	// The frame of the screen, every application under the cursor.
	d := drive(t, e, apps, web)
	d.keys("c")

	for i := range d.s.rows {
		d.s.cursor = i
		frame := d.s.View(120, 30)

		require.Len(t, strings.Split(frame, "\n"), 30, "no line was forged")

		for _, bad := range []string{osc, esc, "\x1b]", "\u202e", "\u0085", " ", "\a"} {
			assert.NotContains(t, frame, bad, "row %d", i)
		}

		for line := range strings.SplitSeq(ansi.Strip(frame), "\n") {
			assert.False(t, strings.HasPrefix(strings.TrimSpace(line), "FORGED"), "a forged line: %q", line)
		}
	}

	// The command line, for a person and for a program.
	m, ok := New(func(env.Env) []App { return apps }, WithFetcher(func(env.Env) Fetcher { return web })).(Module)
	require.True(t, ok)

	r = m.survey(e)
	r.Machine.system = "26.0"
	r.check(t.Context(), web, e.Now, nil)

	var text bytes.Buffer
	writeText(core.TextWriter(&text), ui.Deps{Env: e}, r)

	for line := range strings.SplitSeq(text.String(), "\n") {
		assert.NotContains(t, line, "\x1b", "%q", line)
		assert.NotContains(t, line, "\u202e", "%q", line)
		assert.False(t, strings.HasPrefix(strings.TrimSpace(line), "FORGED"), "a forged line: %q", line)
	}

	var out bytes.Buffer
	require.NoError(t, writeJSON(&out, e, r))
	assert.NotContains(t, out.String(), "\x1b", "JSON escapes what it holds")

	printableJSON(t, out.Bytes(), clean)
}

// hostileHomebrew writes Homebrew's files with escapes in them: a record
// whose version folder holds one, data whose version holds an OSC and a
// line break, and a cask of a tap whose definition does the same.
func hostileHomebrew(t *testing.T, e env.Env, esc string) {
	t.Helper()

	room := e.SysPath("opt", "homebrew", "Caskroom")
	for token, version := range map[string]string{"viewer": "1.0" + esc, "tool": "2.0" + esc} {
		meta := filepath.Join(room, token, ".metadata")
		envtest.Mkdir(t, filepath.Join(meta, version, "20261201120000.000", "Casks"))
		require.NoError(t, os.WriteFile(filepath.Join(meta, version, "20261201120000.000", "Casks", token+".json"),
			[]byte("{}"), 0o600))

		receipt := `{"loaded_from_api":true,"uninstall_artifacts":[{"app":["` + token + `.app"]}]}`
		if token == "tool" {
			receipt = `{"source":{"tap":"example/tap","path":"/opt/homebrew/Library/Taps/example/homebrew-tap/Casks/tool.rb"},` +
				`"uninstall_artifacts":[{"app":["tool.app"]}]}`
		}

		require.NoError(t, os.WriteFile(filepath.Join(meta, "INSTALL_RECEIPT.json"), []byte(receipt), 0o600))
	}

	rb := e.SysPath("opt", "homebrew", "Library", "Taps", "example", "homebrew-tap", "Casks", "tool.rb")
	envtest.Mkdir(t, filepath.Dir(rb))
	require.NoError(t, os.WriteFile(rb, []byte("cask \"tool\" do\n  version \"2.1"+esc+"\"\nend\n"), 0o600))

	api := e.HomePath("Library", "Caches", "Homebrew", "api")
	envtest.Mkdir(t, api)
	require.NoError(t, os.WriteFile(filepath.Join(api, "cask.jws.json"), []byte(`{"payload":`+
		strconv.Quote(`[{"token":"viewer","version":"1.2\u001b]0;owned\u0007\nFORGED"}]`)+`}`), 0o600))
}

// printableJSON checks every value of a JSON document but the name and
// the path, which JSON gives exactly: each was made printable where it
// came in.
func printableJSON(t *testing.T, data []byte, clean func(where, s string)) {
	t.Helper()

	var doc any
	require.NoError(t, json.Unmarshal(data, &doc))

	var walk func(key string, v any)

	walk = func(key string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				walk(k, x)
			}
		case []any:
			for _, x := range v {
				walk(key, x)
			}
		case string:
			if key != "name" && key != "path" {
				clean("json "+key, v)
			}
		}
	}

	walk("", doc)
}
