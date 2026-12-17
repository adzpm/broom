package homebrew

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
)

func write(t *testing.T, path, content string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// record writes the record of a cask as Homebrew 7 keeps it: an empty
// installed caskfile, and in the receipt what uninstalling does.
func record(t *testing.T, e env.Env, token, version, stamp, receipt string) string {
	t.Helper()

	room := e.SysPath("opt", "homebrew", "Caskroom", token)
	write(t, filepath.Join(room, ".metadata", version, stamp, "Casks", token+".json"), "{}")
	write(t, filepath.Join(room, ".metadata", "INSTALL_RECEIPT.json"), receipt)
	write(t, filepath.Join(room, ".metadata", "config.json"), `{"default":{"appdir":"/Applications"},"explicit":{}}`)

	return room
}

func TestRecordsAreReadAsHomebrewReadsThem(t *testing.T) {
	e := envtest.New(t)

	record(t, e, "zed", "0.165", "20261201120000.000", `{"loaded_from_api":true,"source":{"tap":"homebrew/cask"},
		"uninstall_artifacts":[{"app":["Zed.app",{"target":"~/Applications/Zed.app"}]},{"binary":["cli"]}]}`)

	// Two versions: the latest timestamp counts, whatever the folder.
	room := record(t, e, "viewer", "1.0", "20261101120000.000", `{"uninstall_artifacts":[{"app":["Viewer.app"]}],
		"source":{"tap":"example/tap","path":"/opt/homebrew/Library/Taps/example/homebrew-tap/Casks/viewer.rb"}}`)
	write(t, filepath.Join(room, ".metadata", "0.9", "20261201120000.000", "Casks", "viewer.json"), "{}")

	// A caskfile in Ruby is not read; its applications are known from
	// the links Homebrew staged.
	room = record(t, e, "ruby", "2.0", "20261201120000.000", `{}`)
	require.NoError(t, os.Remove(filepath.Join(room, ".metadata", "2.0", "20261201120000.000", "Casks", "ruby.json")))
	write(t, filepath.Join(room, ".metadata", "2.0", "20261201120000.000", "Casks", "ruby.rb"), `cask "ruby" do end`)
	envtest.Symlink(t, "/Applications/Ruby.app", filepath.Join(room, "2.0", "Ruby.app"))

	// Not casks: a link, a name of another shape, a folder without a
	// caskfile.
	envtest.Symlink(t, filepath.Join(e.Root, "tmp"), e.SysPath("opt", "homebrew", "Caskroom", "linked"))
	record(t, e, "Bad Name", "1", "1", `{}`)
	envtest.Mkdir(t, e.SysPath("opt", "homebrew", "Caskroom", "empty", ".metadata"))

	records := Records(e)

	tokens := make([]string, 0, len(records))
	for _, r := range records {
		tokens = append(tokens, r.Token)
	}

	assert.Equal(t, []string{"ruby", "viewer", "zed"}, tokens)

	ruby, viewer, zed := records[0], records[1], records[2]

	apps, known := zed.Apps(e)
	assert.True(t, known)
	assert.Equal(t, []string{e.HomePath("Applications", "Zed.app")}, apps)
	assert.Equal(t, "0.165", zed.Version)
	assert.True(t, zed.FromAPI)

	assert.Equal(t, "0.9", viewer.Version, "the latest timestamp counts, not the highest version")
	assert.Equal(t, "example/tap", viewer.Tap)

	apps, known = ruby.Apps(e)
	assert.False(t, known)
	assert.Empty(t, apps)
	assert.Equal(t, []string{"Ruby.app"}, ruby.Staged)

	assert.Equal(t, "brew upgrade --cask zed", zed.Command("", "upgrade", "--cask", "zed"))
}

func TestACaskroomThatIsALinkIsNotRead(t *testing.T) {
	e := envtest.New(t)

	elsewhere := filepath.Join(e.Root, "elsewhere")
	record(t, env.Env{Root: elsewhere, Home: e.Home}, "zed", "1", "1", `{"uninstall_artifacts":[{"app":["Zed.app"]}]}`)
	envtest.Mkdir(t, e.SysPath("opt"))
	envtest.Symlink(t, filepath.Join(elsewhere, "opt", "homebrew"), e.SysPath("opt", "homebrew"))

	assert.Empty(t, Records(e))
}

func TestAppTargets(t *testing.T) {
	e := envtest.New(t)
	appdir := e.SysPath("Applications")

	for args, want := range map[string]string{
		`["Zed.app"]`: filepath.Join(appdir, "Zed.app"),
		`["Zed.app",{"target":"Zed Preview.app"}]`:          filepath.Join(appdir, "Zed Preview.app"),
		`["x/Zed.app",{"target":"~/Applications/Zed.app"}]`: e.HomePath("Applications", "Zed.app"),
		`["Zed.app",{"target":"../../etc/Zed.app"}]`:        "",
		`["zed"]`: "",
		`{"a":1}`: "",
		`[]`:      "",
		`[12]`:    "",
	} {
		assert.Equal(t, want, appTarget(e, appdir, json.RawMessage(args)), args)
	}
}

// casksJWS is Homebrew's public cask data: a signed payload that is a
// list of casks.
func casksJWS(casks string) string {
	return `{"payload":` + strconv.Quote(casks) + `,"signature":"x"}`
}

func TestThePublicCaskData(t *testing.T) {
	e := envtest.New(t)
	api := e.HomePath("Library", "Caches", "Homebrew", "api", "cask.jws.json")
	write(t, api, casksJWS(`[{"token":"zed","version":"0.170","auto_updates":true},{"token":"viewer","version":"1.2"}]`))

	fetched := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(api, fetched, fetched))

	c := ReadCatalog(e, []string{"zed", "other"})
	assert.Equal(t, api, c.API)
	assert.True(t, c.Updated.Equal(fetched))

	o, ok := c.Offer(e, &Record{Token: "zed", FromAPI: true})
	require.True(t, ok)
	assert.Equal(t, "0.170", o.Version)
	assert.True(t, o.AutoUpdates)
	assert.False(t, o.FromTap)

	_, ok = c.Offer(e, &Record{Token: "viewer", FromAPI: true})
	assert.False(t, ok, "only the casks asked for are read")
}

// packages writes the data of Homebrew 7: the signed packages, the
// payload on its own after a line that names the file it was made from,
// and the index of where each cask lies in it.
func packages(t *testing.T, dir string, casks map[string]string) string {
	t.Helper()

	path := filepath.Join(dir, "packages.arm64_sequoia.jws.json")

	var body strings.Builder

	body.WriteString(`{"metadata":{},"formulae":{},"casks":{`)

	offsets := map[string][2]int64{}
	first := true

	for _, token := range []string{"viewer", "zed"} {
		k, ok := casks[token]
		if !ok {
			continue
		}

		if !first {
			body.WriteString(",")
		}

		first = false

		body.WriteString(`"` + token + `":`)
		offsets[token] = [2]int64{int64(body.Len()), int64(len(k))}
		body.WriteString(k)
	}

	body.WriteString(`}}`)
	payload := body.String()

	write(t, path, casksJWS(payload))

	st, err := os.Stat(path)
	require.NoError(t, err)

	head := fmt.Sprintf(`{"source_size":%d,"source_mtime_ns":%d}`, st.Size(), st.ModTime().UnixNano())
	write(t, path+".payload", head+"\n"+payload)

	index, err := json.Marshal(map[string]any{
		"version": 1, "source_size": st.Size(), "source_mtime_ns": st.ModTime().UnixNano(),
		"payload_bytesize": len(payload), "casks": offsets,
	})
	require.NoError(t, err)
	write(t, path+".payload.index", string(index))

	return path
}

func TestTheDataOfHomebrew7ThroughItsIndex(t *testing.T) {
	e := envtest.New(t)
	dir := e.HomePath("Library", "Caches", "Homebrew", "api", "internal")
	path := packages(t, dir, map[string]string{
		"zed":    `{"auto_updates":true,"version":"1.32.0"}`,
		"viewer": `{"version":"3.9.0,573639681"}`,
	})

	c := ReadCatalog(e, []string{"zed", "viewer"})
	assert.Equal(t, path, c.API)

	o, ok := c.Offer(e, &Record{Token: "viewer", Tap: "homebrew/cask"})
	require.True(t, ok)
	assert.Equal(t, "3.9.0,573639681", o.Version)

	// The index is what is read: break the signed file's payload, and
	// the casks still come from the index.
	casks, ok := readIndexed(path, []string{"zed"})
	require.True(t, ok)
	assert.Equal(t, "1.32.0", casks[0].Version)

	// An index made for another file is not trusted: the file is read
	// in one piece instead, and gives the same answer.
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(path, later, later))

	_, ok = readIndexed(path, []string{"zed"})
	assert.False(t, ok)

	c = ReadCatalog(e, []string{"zed"})
	o, ok = c.Offer(e, &Record{Token: "zed", FromAPI: true})
	require.True(t, ok)
	assert.Equal(t, "1.32.0", o.Version)
}

func TestAnIndexThatPointsOutsideIsRefused(t *testing.T) {
	e := envtest.New(t)
	dir := e.HomePath("Library", "Caches", "Homebrew", "api", "internal")
	path := packages(t, dir, map[string]string{"zed": `{"version":"1"}`})

	data, err := os.ReadFile(path + ".payload.index")
	require.NoError(t, err)

	var idx map[string]any
	require.NoError(t, json.Unmarshal(data, &idx))

	for _, at := range [][2]int64{{-5, 10}, {0, 1 << 40}, {1 << 40, 4}, {0, 0}} {
		idx["casks"] = map[string][2]int64{"zed": at}
		bad, err := json.Marshal(idx)
		require.NoError(t, err)
		write(t, path+".payload.index", string(bad))

		_, ok := readIndexed(path, []string{"zed"})
		assert.False(t, ok, "%v", at)
	}
}

func TestBrokenCaskData(t *testing.T) {
	e := envtest.New(t)
	api := e.HomePath("Library", "Caches", "Homebrew", "api", "cask.jws.json")

	for _, doc := range []string{"", "{", `{"payload":""}`, `{"payload":"not json"}`, `{"payload":"{\"casks\":7}"}`} {
		write(t, api, doc)

		c := ReadCatalog(e, []string{"zed"})
		assert.NotEmpty(t, c.Problem, doc)
		assert.Empty(t, c.API, doc)
	}

	require.NoError(t, os.Remove(api))
	assert.Empty(t, ReadCatalog(e, []string{"zed"}).Problem, "no data is not a problem with it")
}

func TestACaskOfATapIsReadFromItsClone(t *testing.T) {
	e := envtest.New(t)
	tap := e.SysPath("opt", "homebrew", "Library", "Taps", "example", "homebrew-tap")
	rb := filepath.Join(tap, "Casks", "viewer.rb")
	rec := &Record{
		Token: "viewer", Prefix: e.SysPath("opt", "homebrew"), Tap: "example/tap",
		TapFile: "/opt/homebrew/Library/Taps/example/homebrew-tap/Casks/viewer.rb",
	}

	write(t, rb, "cask \"viewer\" do\n  version \"1.4.2\"\n  sha256 \"x\"\nend\n")
	write(t, filepath.Join(tap, ".git", "FETCH_HEAD"), "x")

	fetched := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(filepath.Join(tap, ".git", "FETCH_HEAD"), fetched, fetched))

	c := ReadCatalog(e, nil)

	o, ok := c.Offer(e, rec)
	require.True(t, ok)
	assert.Equal(t, "1.4.2", o.Version)
	assert.True(t, o.FromTap)
	assert.True(t, o.Updated.Equal(fetched), "when Homebrew last fetched the tap")

	for _, rubyText := range []string{
		"cask \"viewer\" do\n  on_arm do\n    version \"1.4\"\n  end\n" +
			"  on_intel do\n    version \"1.3\"\n  end # intel\nend\n",
		"cask \"viewer\" do\n  version \"#{latest}\"\nend\n",
		"cask \"viewer\" do\nend\n",
	} {
		write(t, rb, rubyText)

		_, ok = c.Offer(e, rec)
		assert.False(t, ok, "a definition that does not give one version tells nothing: %q", rubyText)
	}

	write(t, rb, "cask \"viewer\" do\n  version :latest\nend\n")

	o, ok = c.Offer(e, rec)
	require.True(t, ok)
	assert.Equal(t, "latest", o.Version)

	// A receipt that names a file outside the taps is not followed.
	write(t, e.HomePath("secret.rb"), "version \"1\"\n")

	_, ok = c.Offer(e, &Record{Token: "viewer", Prefix: rec.Prefix, TapFile: e.HomePath("secret.rb")})
	assert.False(t, ok)

	_, ok = c.Offer(e, &Record{
		Token: "viewer", Prefix: rec.Prefix,
		TapFile: "/opt/homebrew/Library/Taps/../../../Users/test/secret.rb",
	})
	assert.False(t, ok)
}

func TestTheCacheIsWhereHomebrewIsToldItIs(t *testing.T) {
	e := envtest.New(t)
	assert.Equal(t, e.HomePath("Library", "Caches", "Homebrew"), CacheDir(e))

	write(t, e.SysPath("opt", "homebrew", "etc", "homebrew", "brew.env"),
		"# a comment\nHOMEBREW_NO_ANALYTICS=1\nexport HOMEBREW_CACHE=\"/opt/homebrew/var/cache\"\n")
	assert.Equal(t, e.SysPath("opt", "homebrew", "var", "cache"), CacheDir(e))

	// The user's own file comes after the prefix's.
	write(t, e.HomePath(".homebrew", "brew.env"), "HOMEBREW_CACHE=~/caches/brew\n")
	assert.Equal(t, e.HomePath("caches", "brew"), CacheDir(e))

	// A relative path means nothing here.
	write(t, e.HomePath(".homebrew", "brew.env"), "HOMEBREW_CACHE=caches\n")
	assert.Equal(t, e.SysPath("opt", "homebrew", "var", "cache"), CacheDir(e))

	// A test never reads the environment of the machine it runs on.
	t.Setenv("HOMEBREW_CACHE", "/somewhere")
	assert.Equal(t, e.SysPath("opt", "homebrew", "var", "cache"), CacheDir(e))
}
