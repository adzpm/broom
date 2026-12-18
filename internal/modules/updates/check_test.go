package updates

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
)

// errNoRoute is how a network that is not there fails.
var errNoRoute = errors.New("dial tcp: no route to host")

// fakeWeb stands for the servers. It answers from a table, records
// what it was asked, and counts how many requests run at once.
type fakeWeb struct {
	mu      sync.Mutex
	answers map[string][]byte
	fail    map[string]error
	asked   []string
	running int
	most    int
	// hang makes every request wait until it is given up.
	hang bool
	// locations are where a server sends a request on to, by address:
	// what its Location headers say, noted as the real client notes it.
	locations map[string][]string
}

func (f *fakeWeb) Fetch(ctx context.Context, address string, limit int64) ([]byte, error) {
	if _, err := secure(address); err != nil {
		return nil, err
	}

	for _, location := range f.locations[address] {
		if u, err := url.Parse(location); err == nil {
			reachedHost(ctx, u.Hostname())
		}
	}

	f.mu.Lock()
	f.asked = append(f.asked, address)
	f.running++
	f.most = max(f.most, f.running)
	f.mu.Unlock()

	defer func() {
		f.mu.Lock()
		f.running--
		f.mu.Unlock()
	}()

	if f.hang {
		<-ctx.Done()

		return nil, ctx.Err()
	}

	// Give the others a chance to start: the count of what runs at once
	// is then a real one.
	time.Sleep(10 * time.Millisecond)

	if err := f.fail[address]; err != nil {
		return nil, err
	}

	data, ok := f.answers[address]
	if !ok {
		return nil, ErrUnreachable
	}

	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}

	return data, nil
}

func (f *fakeWeb) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.asked)
}

const editorFeed = `<rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle"><channel>
<item><sparkle:version>4300</sparkle:version><sparkle:shortVersionString>4.3.0</sparkle:shortVersionString></item>
</channel></rss>`

// bundle makes an application bundle in a test environment, with the
// files that tell how it updates itself.
func bundle(t *testing.T, e env.Env, name string, inside ...string) string {
	t.Helper()

	path := e.SysPath("Applications", name+".app")
	envtest.Mkdir(t, filepath.Join(path, "Contents", "MacOS"))

	for _, rel := range inside {
		envtest.Mkdir(t, filepath.Join(path, "Contents", rel))
	}

	return path
}

func TestNothingGoesOnlineUntilAsked(t *testing.T) {
	e := envtest.New(t)
	web := &fakeWeb{answers: map[string][]byte{"https://example.com/appcast.xml": []byte(editorFeed)}}
	apps := []App{{
		Path: bundle(t, e, "Editor"), Name: "Editor", ID: "com.example.editor", Short: "4.2.1", Build: "4210",
		Feed: "https://example.com/appcast.xml",
	}}

	r := survey(e, apps, nil)

	assert.Zero(t, web.count(), "reading the list asks nobody")
	assert.Equal(t, StatusNotChecked, r.Entries[0].Status())
	assert.Equal(t, []string{"example.com"}, r.Hosts())
	assert.Equal(t, 1, r.Pending())

	r.check(t.Context(), web, e.Now, nil)
	assert.Equal(t, 1, web.count())

	en := r.Entries[0]
	assert.Equal(t, StatusUpdate, en.Status())
	assert.Equal(t, "4.3.0", en.Available())
	assert.Equal(t, ManagedByApplication, en.Manager)
	assert.Equal(t, howItself, en.How())
}

func TestAFewAtATimeAndEachOnce(t *testing.T) {
	e := envtest.New(t)
	web := &fakeWeb{answers: map[string][]byte{}}
	apps := make([]App, 0, 20)

	for i := range 20 {
		address := "https://feeds.example.com/" + strconv.Itoa(i%10) + ".xml"
		web.answers[address] = []byte(editorFeed)
		apps = append(apps, App{
			Path: e.SysPath("Applications", "A"+strconv.Itoa(i)+".app"), Name: "A" + strconv.Itoa(i),
			Build: "4210", Short: "4.2.1", Feed: address,
		})
	}

	r := survey(e, apps, nil)

	// The workers report their progress themselves: the callback is
	// called from several goroutines at once.
	var calls atomic.Int32

	r.check(t.Context(), web, e.Now, func(done, total int) {
		calls.Add(1)

		assert.Equal(t, 10, total)
		assert.LessOrEqual(t, done, total)
	})

	assert.Equal(t, 10, web.count(), "two applications that name one feed ask it once")
	assert.LessOrEqual(t, web.most, parallel)
	assert.Greater(t, calls.Load(), int32(1))

	for _, en := range r.Entries {
		assert.Equal(t, StatusUpdate, en.Status(), en.App.Name)
	}
}

// One feed that cannot be read is that application's trouble; the
// others are checked all the same.
func TestOneBadFeedIsOneApplication(t *testing.T) {
	e := envtest.New(t)
	web := &fakeWeb{
		answers: map[string][]byte{
			"https://good.example.com/a.xml":   []byte(editorFeed),
			"https://broken.example.com/a.xml": []byte("<rss><channel><item>"),
			"https://huge.example.com/a.xml":   make([]byte, maxFeed+1),
		},
		fail: map[string]error{"https://down.example.com/a.xml": ErrTimeout},
	}

	apps := make([]App, 0, 6)
	for _, host := range []string{"good", "broken", "huge", "down", "nowhere"} {
		apps = append(apps, App{
			Path: e.SysPath("Applications", host+".app"), Name: host, Build: "4210", Short: "4.2.1",
			Feed: "https://" + host + ".example.com/a.xml",
		})
	}

	apps = append(apps, App{Path: e.SysPath("Applications", "plain.app"), Name: "plain", Build: "1",
		Feed: "http://plain.example.com/a.xml"})

	r := survey(e, apps, nil)
	assert.Equal(t, StatusFailed, r.Entries[5].Status(), "an insecure feed is known not to be asked before the check")
	assert.NotContains(t, r.Hosts(), "plain.example.com")

	r.check(t.Context(), web, e.Now, nil)

	want := map[string]error{
		"good": nil, "broken": errFeed, "huge": ErrTooLarge, "down": ErrTimeout, "nowhere": ErrUnreachable,
		"plain": ErrInsecure,
	}

	for _, en := range r.Entries {
		a := en.Answers[0]
		if want[en.App.Name] == nil {
			assert.Equal(t, StatusUpdate, a.Status)

			continue
		}

		assert.Equal(t, StatusFailed, a.Status, en.App.Name)
		require.ErrorIs(t, a.Err, want[en.App.Name], en.App.Name)
	}

	assert.NotContains(t, web.asked, "http://plain.example.com/a.xml", "an address without HTTPS is never asked")
	assert.Equal(t, []string{"broken.example.com", "down.example.com", "good.example.com", "huge.example.com",
		"nowhere.example.com"}, r.servers())
}

// Every request has a limit of time, and so has the check: requests
// that never answer cost the check its limit and no more. The clock is
// the bubble's, so nothing waits for real.
func TestTheCheckHasALimitOfTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := envtest.New(t)
		web := &fakeWeb{hang: true}

		apps := make([]App, 0, 40)
		for i := range 40 {
			apps = append(apps, App{
				Path: e.SysPath("Applications", strconv.Itoa(i)+".app"), Name: strconv.Itoa(i), Build: "1",
				Feed: "https://example.com/" + strconv.Itoa(i) + ".xml",
			})
		}

		r := survey(e, apps, nil)
		start := time.Now()

		r.check(t.Context(), web, time.Now, nil)

		assert.Equal(t, wholeCheck, time.Since(start), "the check ends at its limit")
		assert.Equal(t, wholeCheck, r.Took)
		assert.False(t, r.Stopped)
		// Four rounds of four; a request that starts at the very moment
		// the check ends is given up at once.
		rounds := int(wholeCheck/perRequest) * parallel
		assert.GreaterOrEqual(t, web.count(), rounds)
		assert.LessOrEqual(t, web.count(), rounds+parallel)

		for _, en := range r.Entries {
			assert.Equal(t, StatusFailed, en.Status())
			assert.ErrorIs(t, en.Answers[0].Err, ErrTimeout)
		}
	})
}

func TestACheckCanBeStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := envtest.New(t)
		web := &fakeWeb{hang: true}
		apps := []App{
			{Path: e.SysPath("Applications", "a.app"), Name: "a", Build: "1", Feed: "https://a.example.com/x"},
			{Path: e.SysPath("Applications", "b.app"), Name: "b", Build: "1", Feed: "https://b.example.com/x"},
		}

		r := survey(e, apps, nil)
		ctx, cancel := context.WithCancel(t.Context())

		time.AfterFunc(time.Second, cancel)
		r.check(ctx, web, time.Now, nil)

		assert.True(t, r.Stopped)
		assert.Equal(t, time.Second, r.Took)

		for _, en := range r.Entries {
			assert.Equal(t, StatusNotChecked, en.Status(), "what a stopped check did not get is not checked, not failed")
			assert.Equal(t, noteStopped, en.Answers[0].Note)
		}
	})
}

// The answer of the App Store is held against the version of macOS:
// what this Mac cannot install is not offered.
func TestTheAppStoreAnswer(t *testing.T) {
	e := envtest.New(t)
	address := lookupURL("com.apple.dt.Xcode", "am")
	web := &fakeWeb{answers: map[string][]byte{address: lookup(t, "lookup-xcode-am.json")}}

	apps := []App{{
		Path: bundle(t, e, "Xcode"), Name: "Xcode", ID: "com.apple.dt.Xcode", Short: "27.2", Build: "1", Store: true,
	}}

	for _, c := range []struct {
		system string
		status Status
		note   string
	}{
		{"27.2", StatusUpdate, ""},
		{"", StatusUpdate, ""},
		{"26.1", StatusUpToDate, "27.3 needs macOS 26.6."},
	} {
		r := survey(e, apps, &sandboxFile{Country: "am"})
		r.Machine.system = c.system
		r.check(t.Context(), web, e.Now, nil)

		en := r.Entries[0]
		assert.Equal(t, ManagedByAppStore, en.Manager)
		assert.Equal(t, c.status, en.Status(), c.system)
		assert.Equal(t, c.note, en.Answers[0].Note, c.system)
		assert.EqualValues(t, 497799835, en.Answers[0].TrackID)
	}

	// Not listed in that country.
	web.answers[address] = lookup(t, "lookup-keynote-am.json")
	r := survey(e, apps, &sandboxFile{Country: "am"})
	r.check(t.Context(), web, e.Now, nil)
	assert.Equal(t, StatusUnknown, r.Entries[0].Status())
	assert.Equal(t, "The App Store of AM does not list it.", r.Entries[0].Answers[0].Note)
}

func TestWhatIsKnownWithoutASource(t *testing.T) {
	e := envtest.New(t)

	apps := []App{
		{Path: e.SysPath("System", "Applications", "Safari.app"), Name: "Safari", Short: "18.0", System: true},
		{Path: e.SysPath("Applications", "Broken.app"), Name: "Broken", Unread: true},
		{Path: bundle(t, e, "Chat", "Frameworks/Squirrel.framework"), Name: "Chat", Short: "1.0"},
		{Path: bundle(t, e, "Notes", "Frameworks/Sparkle.framework"), Name: "Notes", Short: "1.0"},
		{Path: bundle(t, e, "Browser"), Name: "Browser", Short: "131.0", Keystone: true},
		{Path: bundle(t, e, "Plain"), Name: "Plain", Short: "1.0"},
		{Path: e.SysPath("Applications", "Alias.app"), Name: "Alias", Link: true, Alias: true},
	}

	r := survey(e, apps, nil)
	require.Len(t, r.Entries, 6, "a link to an application of the list is that application")

	notes := map[string]string{}

	for _, en := range r.Entries {
		assert.Equal(t, StatusUnknown, en.Status(), en.App.Name)
		notes[en.App.Name] = en.Note
	}

	assert.Equal(t, map[string]string{
		"Safari":  noteMacOS,
		"Broken":  noteUnread,
		"Chat":    "It updates itself (Squirrel); broom cannot ask that updater.",
		"Notes":   noteNoFeed,
		"Browser": "It updates itself (Google Software Update); broom cannot ask that updater.",
		"Plain":   noteNoSource,
	}, notes)
	assert.Zero(t, r.Pending())
}

// casks writes a Caskroom and Homebrew's cask data into a test
// environment.
func casks(t *testing.T, e env.Env, data string, records map[string]string) {
	t.Helper()

	for token, version := range records {
		room := e.SysPath("opt", "homebrew", "Caskroom", token)
		meta := filepath.Join(room, ".metadata")
		envtest.Mkdir(t, filepath.Join(meta, version, "20261201120000.000", "Casks"))
		require.NoError(t, os.WriteFile(filepath.Join(meta, version, "20261201120000.000", "Casks", token+".json"),
			[]byte("{}"), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(meta, "INSTALL_RECEIPT.json"), []byte(
			`{"loaded_from_api":true,"uninstall_artifacts":[{"app":["`+token+`.app"]}]}`), 0o600))
	}

	api := e.HomePath("Library", "Caches", "Homebrew", "api")
	envtest.Mkdir(t, api)
	require.NoError(t, os.WriteFile(filepath.Join(api, "cask.jws.json"),
		[]byte(`{"payload":`+strconv.Quote(data)+`}`), 0o600))
}

func TestHomebrewFromDisk(t *testing.T) {
	e := envtest.New(t)
	casks(t, e, `[{"token":"viewer","version":"1.2"},{"token":"zed","version":"0.170","auto_updates":true},
		{"token":"current","version":"2.0"},{"token":"moved","version":"3.1"},{"token":"ahead","version":"5.0"},
		{"token":"nightly","version":"latest"},{"token":"build","version":"3.9.0,5736"},
		{"token":"built","version":"3.9.0,5736"}]`,
		map[string]string{
			"viewer": "1.0", "zed": "0.165", "current": "2.0", "moved": "3.0", "ahead": "4.0", "nightly": "latest",
			"build": "3.8.0,5600", "built": "3.8.0,5600", "gone": "1.0",
		})

	app := func(token, short string, feed ...string) App {
		a := App{Path: e.SysPath("Applications", token+".app"), Name: token, Short: short, Build: short}
		if len(feed) > 0 {
			a.Feed = feed[0]
		}

		return a
	}

	r := survey(e, []App{
		app("viewer", "1.0", "https://example.com/viewer.xml"),
		app("zed", "0.165"),
		app("current", "2.0"),
		app("moved", "3.1"),
		app("ahead", "5.1"),
		app("nightly", "1.0"),
		app("build", "3.8.0"),
		app("built", "3.9.0"),
	}, nil)

	byName := map[string]*Entry{}
	for _, en := range r.Entries {
		byName[en.App.Name] = en
	}

	viewer := byName["viewer"]
	assert.Equal(t, ManagedByHomebrew, viewer.Manager)
	assert.Equal(t, StatusUpdate, viewer.Status())
	assert.Equal(t, "brew upgrade --cask viewer", viewer.How())
	require.Len(t, viewer.Answers, 2, "a cask that names a feed as well: both are shown")
	assert.Equal(t, SourceHomebrew, viewer.Answers[0].Source, "Homebrew manages it, and comes first")
	assert.Equal(t, SourceSparkle, viewer.Answers[1].Source)

	zed := byName["zed"]
	assert.Equal(t, ManagedByApplication, zed.Manager, "the cask says the application updates itself")
	assert.Equal(t, StatusUpdate, zed.Status())
	assert.Equal(t, "brew upgrade --cask --greedy zed", zed.Answers[0].Command)
	assert.Equal(t, howItself, zed.How())

	assert.Equal(t, StatusUpToDate, byName["current"].Status())

	moved := byName["moved"]
	assert.Equal(t, StatusUpToDate, moved.Status(), "updated outside Homebrew to what Homebrew offers")
	assert.Equal(t, "Homebrew's record says 3.0: the application was updated outside Homebrew.", moved.Answers[0].Note)

	assert.Equal(t, StatusUpToDate, byName["ahead"].Status(), "newer than Homebrew's data")
	assert.Equal(t, StatusUnknown, byName["nightly"].Status())
	assert.Equal(t, StatusUpdate, byName["build"].Status())
	assert.Equal(t, StatusUpToDate, byName["built"].Status(),
		"3.9.0 installed is what \"3.9.0,5736\" offers: the build after the comma is not part of the release")

	assert.Equal(t, 9, r.Homebrew.Casks)
	assert.NotEmpty(t, r.Homebrew.Data)
}

// The real way online refuses inside a test, whatever it is asked.
func TestATestNeverGoesOnline(t *testing.T) {
	_, err := newWeb().Fetch(t.Context(), "https://example.com/appcast.xml", maxFeed)
	require.ErrorIs(t, err, ErrTestGuard)
}

func TestAddressesThatAreNotAsked(t *testing.T) {
	for address, want := range map[string]error{
		"https://example.com/a.xml":         nil,
		"HTTPS://Example.COM/a.xml":         nil,
		"http://example.com/a.xml":          ErrInsecure,
		"ftp://example.com/a.xml":           ErrBadAddress,
		"file:///etc/passwd":                ErrBadAddress,
		"https://user:secret@example.com/a": ErrBadAddress,
		"https:///a.xml":                    ErrBadAddress,
		"https://example.com/a b":           ErrBadAddress,
		"example.com/a.xml":                 ErrBadAddress,
		"https://example.com/\n":            ErrBadAddress,
		"https://exa\x1bmple.com/":          ErrBadAddress,
	} {
		_, err := secure(address)
		if want == nil {
			assert.NoError(t, err, address)
		} else {
			assert.ErrorIs(t, err, want, address)
		}
	}
}

func TestRedirects(t *testing.T) {
	req := func(address string) *http.Request {
		r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
		require.NoError(t, err)
		r.Header.Set("Referer", "https://127.0.0.1/from")

		return r
	}

	next := req("https://127.0.0.2/a.xml")
	require.NoError(t, redirect(next, []*http.Request{req("https://127.0.0.1/a.xml")}))
	assert.Empty(t, next.Header.Get("Referer"), "no referrer goes with a redirect")

	require.ErrorIs(t, redirect(req("http://127.0.0.2/a.xml"), []*http.Request{req("https://127.0.0.1/")}),
		ErrRedirectHTTP)

	via := make([]*http.Request, maxRedirects+1)
	require.ErrorIs(t, redirect(req("https://127.0.0.1/"), via), ErrRedirects)

	for host, want := range map[string]bool{
		"127.0.0.1": true, "10.1.2.3": true, "172.16.0.1": true, "192.168.0.1": true, "169.254.1.1": true,
		"::1": true, "fe80::1": true, "fd00::1": true, "fc00::1": true, "0.0.0.0": true, "::": true,
		"::ffff:192.168.0.1": true, "::ffff:127.0.0.1": true, "100.64.0.1": true, "100.127.255.254": true,
		"::ffff:100.64.0.1": true,
		"93.184.216.34":     false, "2606:4700::1111": false, "100.128.0.1": false, "100.63.255.255": false,
	} {
		assert.Equal(t, want, localAddr(netip.MustParseAddr(host)), host)
	}

	require.ErrorIs(t, failure(t.Context(), &url.Error{Err: ErrRedirects}), ErrRedirects)
	require.ErrorIs(t, failure(t.Context(), errNoRoute), ErrUnreachable)
}

// Homebrew's data says what Homebrew offered on the day it was fetched.
// Nothing newer in data older than a day is not "up to date": no update
// was known as of that day, and the details say how to look again.
func TestOldHomebrewDataIsNotUpToDate(t *testing.T) {
	for _, c := range []struct {
		age    time.Duration
		status Status
	}{
		{maxDataAge - time.Hour, StatusUpToDate},
		{maxDataAge - time.Second, StatusUpToDate},
		{maxDataAge + time.Second, StatusNoneKnown},
		{maxDataAge + time.Hour, StatusNoneKnown},
	} {
		e := envtest.New(t)
		casks(t, e, `[{"token":"zed","version":"1.32.0"}]`, map[string]string{"zed": "1.32.0"})
		dated(t, e, e.Now().Add(-c.age))

		r := survey(e, []App{{Path: e.SysPath("Applications", "zed.app"), Name: "zed", Short: "1.32.0"}}, nil)
		en := r.Entries[0]

		assert.Equal(t, c.status, en.Status(), c.age)
		assert.Equal(t, c.status == StatusNoneKnown, en.Answers[0].Stale, c.age)

		if c.status == StatusNoneKnown {
			assert.Contains(t, en.Answers[0].Note, "run brew update", c.age)
			assert.Equal(t, "Homebrew (cask zed, data of "+i18n.Date(e.Now().Add(-c.age))+
				"): 1.32.0 installed, no update known as of "+i18n.Date(e.Now().Add(-c.age)),
				said(e, en.Answers[0], en.App))
		} else {
			assert.Empty(t, en.Answers[0].Note, c.age)
		}
	}
}

// An update that old data knows of is still an update.
func TestOldHomebrewDataStillKnowsAnUpdate(t *testing.T) {
	e := envtest.New(t)
	casks(t, e, `[{"token":"zed","version":"1.33.0"}]`, map[string]string{"zed": "1.32.0"})
	dated(t, e, e.Now().Add(-3*maxDataAge))

	r := survey(e, []App{{Path: e.SysPath("Applications", "zed.app"), Name: "zed", Short: "1.32.0"}}, nil)
	assert.Equal(t, StatusUpdate, r.Entries[0].Status())
	assert.True(t, r.Entries[0].Answers[0].Stale)
}

// A source that knows of a newer version wins, whichever source it is
// and however fresh Homebrew's data: in the hours after a release the
// vendor's feed has it and Homebrew's data may not. Among sources that
// know of nothing newer, a fresh answer goes before old Homebrew data.
// Homebrew still manages the copy, and its command is the way.
func TestASourceThatKnowsANewerVersionWins(t *testing.T) {
	feed := func(short, build string) []byte {
		return []byte(`<rss xmlns:sparkle="` + sparkleNS + `"><channel><item><sparkle:version>` + build +
			`</sparkle:version><sparkle:shortVersionString>` + short + `</sparkle:shortVersionString></item>
</channel></rss>`)
	}

	for _, c := range []struct {
		age        time.Duration
		feed       []byte
		source     Source
		status     Status
		notYetLine bool
	}{
		{maxDataAge + time.Hour, feed("1.33.0", "1330"), SourceSparkle, StatusUpdate, true},
		{maxDataAge - time.Hour, feed("1.33.0", "1330"), SourceSparkle, StatusUpdate, true},
		{maxDataAge - time.Hour, feed("1.32.0", "1320"), SourceHomebrew, StatusUpToDate, false},
		{maxDataAge + time.Hour, feed("1.32.0", "1320"), SourceSparkle, StatusUpToDate, false},
	} {
		e := envtest.New(t)
		casks(t, e, `[{"token":"zed","version":"1.32.0"}]`, map[string]string{"zed": "1.32.0"})
		dated(t, e, e.Now().Add(-c.age))

		web := &fakeWeb{answers: map[string][]byte{"https://zed.example.com/appcast.xml": c.feed}}
		apps := []App{{
			Path: e.SysPath("Applications", "zed.app"), Name: "zed", Short: "1.32.0", Build: "1320",
			Feed: "https://zed.example.com/appcast.xml",
		}}

		r := survey(e, apps, nil)
		en := r.Entries[0]
		assert.Equal(t, SourceHomebrew, en.Source(), "before the check, Homebrew's is the only answer")

		r.check(t.Context(), web, e.Now, nil)

		assert.Equal(t, c.source, en.Source(), "%v %s", c.age, c.feed)
		assert.Equal(t, c.status, en.Status(), "%v %s", c.age, c.feed)
		assert.Equal(t, ManagedByHomebrew, en.Manager)
		assert.Equal(t, "brew upgrade --cask zed", en.How(), "Homebrew still manages the copy")
		assert.Equal(t, c.notYetLine, slices.Contains(explain(e, en, false),
			"Homebrew does not offer it yet: run brew update first."), "%v %s", c.age, c.feed)
	}
}

// dated gives Homebrew's cask data the moment it was fetched.
func dated(t *testing.T, e env.Env, at time.Time) {
	t.Helper()

	api := filepath.Join(e.HomePath("Library", "Caches", "Homebrew", "api"), "cask.jws.json")
	require.NoError(t, os.Chtimes(api, at, at))
}
