package docker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

const (
	idA = "sha256:a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"
	idB = "sha256:0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0"
)

// vars is an environment for Resolve.
type vars map[string]string

func (v vars) get(k string) string { return v[k] }

func writeContext(t *testing.T, dir, name, host string) {
	t.Helper()

	sum := sha256.Sum256([]byte(name))
	meta := filepath.Join(dir, "contexts", "meta", hex.EncodeToString(sum[:]), "meta.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(meta), 0o700))
	require.NoError(t, os.WriteFile(meta, []byte(`{"Name":"`+name+`","Endpoints":{"docker":{"Host":"`+host+
		`","SkipTLSVerify":false}}}`), 0o600))
}

// The endpoint is found as docker finds it, without connecting
// anywhere: DOCKER_HOST, DOCKER_CONTEXT, the current context of
// config.json in DOCKER_CONFIG or ~/.docker, the default socket.
func TestTheEndpointIsFoundAsDockerFindsIt(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".docker")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	writeContext(t, dir, "desktop-linux", "unix://"+home+"/.docker/run/docker.sock")
	writeContext(t, dir, "server", "ssh://deploy@prod.example.invalid")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"),
		[]byte(`{"currentContext":"desktop-linux"}`), 0o600))

	other := t.TempDir()
	writeContext(t, other, "build", "tcp://10.0.0.5:2376")
	require.NoError(t, os.WriteFile(filepath.Join(other, "config.json"), []byte(`{"currentContext":"build"}`), 0o600))

	for name, c := range map[string]struct {
		env    vars
		socket string
		err    error
	}{
		"the current context":             {vars{}, home + "/.docker/run/docker.sock", nil},
		"DOCKER_CONTEXT over the current": {vars{"DOCKER_CONTEXT": "server"}, "", ErrElsewhere},
		"DOCKER_HOST over everything": {
			vars{"DOCKER_HOST": "unix:///var/run/docker.sock", "DOCKER_CONTEXT": "server"}, "/var/run/docker.sock", nil,
		},
		"DOCKER_HOST over ssh":          {vars{"DOCKER_HOST": "ssh://deploy@prod.example.invalid"}, "", ErrElsewhere},
		"DOCKER_HOST over tcp":          {vars{"DOCKER_HOST": "tcp://127.0.0.1:2375"}, "", ErrElsewhere},
		"DOCKER_HOST, a named pipe":     {vars{"DOCKER_HOST": "npipe:////./pipe/docker_engine"}, "", ErrElsewhere},
		"DOCKER_HOST, not a path":       {vars{"DOCKER_HOST": "unix://relative/docker.sock"}, "", ErrElsewhere},
		"DOCKER_CONFIG and its context": {vars{"DOCKER_CONFIG": other}, "", ErrElsewhere},
		"the context default":           {vars{"DOCKER_CONTEXT": "default"}, "/var/run/docker.sock", nil},
		"a context that is not there":   {vars{"DOCKER_CONTEXT": "gone"}, "", ErrConfig},
	} {
		t.Run(name, func(t *testing.T) {
			ep, err := Resolve(home, c.env.get)

			if c.err != nil {
				require.ErrorIs(t, err, c.err)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, c.socket, ep.Socket)
		})
	}
}

func TestNoDockerAtAllIsNotInstalled(t *testing.T) {
	old := defaultSocket
	defaultSocket = filepath.Join(t.TempDir(), "docker.sock")

	t.Cleanup(func() { defaultSocket = old })

	_, err := Resolve(t.TempDir(), vars{}.get)
	require.ErrorIs(t, err, ErrNotInstalled)

	// A socket where Docker's own would be is Docker, configured or not.
	require.NoError(t, os.WriteFile(defaultSocket, nil, 0o600))

	_, err = Resolve(t.TempDir(), vars{}.get)
	require.NoError(t, err)
}

func TestOnlyASocketOfThisMacIsUsed(t *testing.T) {
	dir := t.TempDir()

	socket := filepath.Join(dir, "d.sock")
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", socket)
	require.NoError(t, err)

	t.Cleanup(func() { _ = l.Close() })

	require.NoError(t, CheckSocket(socket))

	link := filepath.Join(dir, "link.sock")
	require.NoError(t, os.Symlink(socket, link))
	require.NoError(t, CheckSocket(link), "a link is followed, as docker follows it")

	file := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	require.ErrorIs(t, CheckSocket(file), ErrElsewhere)
	require.ErrorIs(t, CheckSocket(filepath.Join(dir, "none.sock")), ErrNotRunning)
	require.ErrorIs(t, CheckSocket("relative.sock"), ErrElsewhere)
}

// A request is shown as the curl command that sends it, and read back
// from it: what is shown is what is sent.
func TestARequestIsWhatItsCommandSays(t *testing.T) {
	for _, r := range []Request{
		VersionRequest("/s"), DfRequest("/s"), DanglingRequest("/s"), UsersRequest("/s", idA),
		ImageRequest("/s", idA), RemoveRequest("/s", idA), RemoveRequest("/s", "registry.example.com:5000/team/app:1"),
		RemoveRequest("/s", "hello-world@sha256:"+strings.Repeat("ab", 32)),
		PruneRequest("/s", []string{"q4w8e2r6t0y3u7i1o5p9a2s6d"}), PruneRequest("/s", []string{"a1", "b2", "c3"}),
	} {
		back, err := ParseArgv(r.Argv())
		require.NoError(t, err)
		assert.Equal(t, r.Argv(), back.Argv())
		assert.True(t, Allowed(back), "%q", r.Argv())
	}

	assert.Equal(t, []string{
		"curl", "--unix-socket", "/s", "-X", "POST", "-G", "--data-urlencode", `filters={"id":["^(abc|def)$"]}`,
		"http://localhost/v1.44/build/prune",
	}, PruneRequest("/s", []string{"abc", "def"}).Argv())
	assert.Equal(t, "http://localhost/version", VersionRequest("/s").Argv()[5], "the one request without a version")

	prune := PruneRequest("/s", []string{"abc"}).Argv()

	for _, argv := range [][]string{
		{"docker", "builder", "prune", "--force"},
		{"curl", "--unix-socket", "/s", "-X", "DELETE", "http://elsewhere/v1.44/images/" + idA},
		{
			"curl", "--unix-socket", "/s", "-X", "DELETE", "-G", "--data-urlencode", "force=1",
			"http://localhost/v1.44/images/" + idA,
		},
		{"curl", "-X", "DELETE", "http://localhost/v1.44/images/" + idA},
		nil,
		// Not written the way broom writes it, though curl would send
		// the same: never read back.
		{"curl", "-X", "DELETE", "--unix-socket", "/s", "http://localhost/v1.44/images/" + idA},
		{"curl", "--unix-socket", "/s", "-X", "DELETE", "http://localhost/v1.44/images/" + idA, "-v"},
		{"curl", "--unix-socket", "/s", "-X", "POST", "-G", "--data-urlencode", prune[7], "--data-urlencode",
			prune[7], prune[8]},
		{"curl", "--unix-socket", "/s", "-X", "POST", "--data-urlencode", prune[7], prune[8]},
		{"curl", "--unix-socket", "/s", "-X", "POST", "-G", "-d", prune[7], prune[8]},
		{"curl", "--unix-socket", "/s", "-X", "POST", "-G", "--data-urlencode", prune[7], "localhost/v1.44/build/prune"},
		// Without its version, or in another, a request means what that
		// version means: refused.
		{"curl", "--unix-socket", "/s", "-X", "DELETE", "http://localhost/images/" + idA},
		{"curl", "--unix-socket", "/s", "-X", "DELETE", "http://localhost/v1.24/images/" + idA},
		{"curl", "--unix-socket", "/s", "-X", "DELETE", "http://localhost/v1.44"},
	} {
		r, err := ParseArgv(argv)
		assert.True(t, err != nil || !Allowed(r), "%q", argv)
	}
}

func TestOnlyTheRequestsBroomSendsAreAllowed(t *testing.T) {
	ids := func(n int) []string {
		out := make([]string, 0, n)
		for i := range n {
			out = append(out, fmt.Sprintf("rec%03d", i))
		}

		return out
	}

	filters := func(value string) map[string][]string {
		return map[string][]string{"filters": {`{"id":["` + value + `"]}`}}
	}

	assert.True(t, Allowed(PruneRequest("/s", ids(MaxPruned))))
	assert.False(t, Allowed(PruneRequest("/s", ids(MaxPruned+1))), "a request names a bounded number of records")
	assert.False(t, Allowed(PruneRequest("/s", []string{"a1", "a1"})), "an ID named twice")
	assert.False(t, Allowed(PruneRequest("/s", []string{"a.*"})), "an ID is letters and digits")
	assert.False(t, Allowed(PruneRequest("/s", nil)))

	v := APIVersion
	refused := []Request{
		// A prune of the right filter sent anywhere but /build/prune.
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prunex", Version: v, Query: filters("^(a1)$")},
		{Socket: "/s", Method: http.MethodPost, Path: "/images/prune", Version: v, Query: filters("^(a1)$")},
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune/../prune", Version: v, Query: filters("^(a1)$")},
		// In another version, or none.
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune", Version: "1.24", Query: filters("^(a1)$")},
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune", Query: filters("^(a1)$")},
		{Socket: "/s", Method: http.MethodGet, Path: "/system/df"},
		{Socket: "/s", Method: http.MethodGet, Path: "/version", Version: v},
		// IDs not anchored at both ends, or anything else in the filter.
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune", Version: v, Query: filters("^a1$")},
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune", Version: v, Query: filters("^(a1|)$")},
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune", Version: v, Query: filters("^(a1)$|b")},
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune", Version: v, Query: filters("(a1)")},
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune"}, // all of it
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune", Query: map[string][]string{"all": {"1"}}},
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune",
			Query: map[string][]string{"filters": {`{"id":["a","b"]}`}}},
		// An ID not anchored at both ends matches every ID it is part of.
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune",
			Query: map[string][]string{"filters": {`{"id":["a1"]}`}}},
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune",
			Query: map[string][]string{"filters": {`{"id":["^a1"]}`}}},
		{Socket: "/s", Method: http.MethodPost, Path: "/build/prune",
			Query: map[string][]string{"filters": {`{"id":["^a.*$"]}`}}},
		{Socket: "/s", Method: http.MethodPost, Path: "/images/prune"},
		{Socket: "/s", Method: http.MethodPost, Path: "/system/prune"},
		{Socket: "/s", Method: http.MethodPost, Path: "/volumes/prune"},
		{Socket: "/s", Method: http.MethodDelete, Path: "/images/" + idA, Version: v,
			Query: map[string][]string{"force": {"1"}}},
		{Socket: "/s", Method: http.MethodDelete, Path: "/images/app@sha256:abc", Version: v},
		{Socket: "/s", Method: http.MethodDelete, Path: "/images/sha256:abc"},
		{Socket: "/s", Method: http.MethodDelete, Path: "/images/My App:latest"},
		{Socket: "/s", Method: http.MethodDelete, Path: "/containers/abc"},
		{Socket: "/s", Method: http.MethodDelete, Path: "/volumes/data"},
		{Socket: "", Method: http.MethodGet, Path: "/system/df"},
		{Socket: "/s", Method: http.MethodGet, Path: "/containers/json"},
	}

	for _, r := range refused {
		assert.False(t, Allowed(r), "%+v", r)
	}
}

// daemon is a stand-in Docker daemon on a unix socket in the test's
// folder, answering as the Engine API does: the real System sends to
// it, so that the real transport is what is tested.
type daemon struct {
	mu       sync.Mutex
	socket   string
	requests []string
	answers  map[string]string
}

func newDaemon(t *testing.T, answers map[string]string) *daemon {
	t.Helper()

	d := &daemon{answers: answers}

	dir, err := os.MkdirTemp("", "bd") //nolint:usetesting // short: a socket path has a limit, t.TempDir is long
	require.NoError(t, err)

	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	d.socket = filepath.Join(dir, "d.sock")

	l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", d.socket)
	require.NoError(t, err)

	version, err := readRecorded("version.json")
	require.NoError(t, err)

	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, versioned := strings.CutPrefix(r.URL.Path, "/v"+APIVersion)

		switch {
		case r.URL.Path == "/version" && d.answers["GET /version"] == "":
			_, _ = w.Write(version)

			return
		case !versioned && r.URL.Path != "/version":
			w.WriteHeader(http.StatusBadRequest) // every request but /version names its version
			_, _ = io.WriteString(w, `{"message":"no version"}`)

			return
		}

		key := r.Method + " " + path

		switch q := r.URL.Query(); {
		case q.Has("noprune"):
			key += "?noprune=" + q.Get("noprune")
		case r.URL.RawQuery != "":
			key += "?" + q.Get("filters")
		}

		d.mu.Lock()
		d.requests = append(d.requests, key)
		body, ok := d.answers[key]
		d.mu.Unlock()

		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"No such image"}`)

			return
		}

		_, _ = io.WriteString(w, body)
	}), ReadHeaderTimeout: 0}

	go func() { _ = srv.Serve(l) }()

	t.Cleanup(func() { _ = srv.Close() })

	return d
}

func (d *daemon) sent() []string {
	d.mu.Lock()
	defer d.mu.Unlock()

	return append([]string(nil), d.requests...)
}

// recordedAnswer is a recorded answer of Docker Desktop 29.10.1, as it
// was written (recorded/README.md).
func recordedAnswer(t *testing.T, name string) string {
	t.Helper()

	data, err := readRecorded(name)
	require.NoError(t, err)

	return string(data)
}

// The recorded answer about objects made for it: an image of two tags
// a stopped container uses, that container, a volume no container uses,
// the three records of the image's build (shared with the image) and a
// build of two records kept as cache only, the second built on the
// first, under " Parents".
func TestTheInventoryIsReadOverTheSocket(t *testing.T) {
	d := newDaemon(t, map[string]string{
		"GET /system/df":                         recordedAnswer(t, "system-df.json"),
		`GET /images/json?{"dangling":["true"]}`: recordedAnswer(t, "images-dangling.json"),
	})

	inv, err := New(System{}, d.socket).Inventory(context.Background())
	require.NoError(t, err)

	require.Len(t, inv.Images, 1)
	assert.Equal(t, []string{"broom-fixture:one", "broom-fixture:two"}, inv.Images[0].Refs)
	assert.Equal(t, 1, inv.Images[0].Containers)
	assert.Equal(t, int64(55861-2), inv.Images[0].Size, "what no other image shares")
	assert.False(t, inv.Images[0].Dangling)

	require.Len(t, inv.Stopped, 1)
	assert.Equal(t, Container{
		ID: "d5e5d90791f66cb07c21e5c9e434931c469d7bb2920a9174d93abbbdfcd3694a", Name: "broom-fixture-c",
		Image: "broom-fixture:one", State: "created", Size: 4096,
	}, inv.Stopped[0])
	require.Len(t, inv.Volumes, 1)
	assert.Equal(t, Volume{Name: "broom-fixture-vol"}, inv.Volumes[0])

	require.Len(t, inv.Cache, 2, "the records the image shares are not the prune's")
	assert.Equal(t, "drazvzn3klwt74hsziesfhk2b", inv.Cache[0].ID, "a record goes before the one it is built on")
	assert.Equal(t, []string{"oyyitez7d4qwa4z1b5i8ihaav"}, inv.Cache[0].Parents, `read under " Parents"`)
	assert.Equal(t, "oyyitez7d4qwa4z1b5i8ihaav", inv.Cache[1].ID)

	assert.Equal(t, []string{"GET /system/df", `GET /images/json?{"dangling":["true"]}`}, d.sent(),
		"an image a container uses is not looked at again")
}

// An older daemon names one parent, under "Parent", and a later one
// might drop the space of " Parents": each is read, and a chain comes
// out the leaf first whatever order the daemon lists it in.
func TestTheParentsAreReadUnderEveryName(t *testing.T) {
	d := newDaemon(t, map[string]string{
		"GET /system/df": `{"Images":[],"Containers":[],"Volumes":[],"BuildCache":[
 {"ID":"root","Type":"regular","Size":1},
 {"ID":"mid","Parent":"root","Type":"regular","Size":1},
 {"ID":"leaf","Parents":["mid"],"Type":"regular","Size":1},
 {"ID":"top"," Parents":["leaf"],"Type":"regular","Size":1}]}`,
		`GET /images/json?{"dangling":["true"]}`: `[]`,
	})

	inv, err := New(System{}, d.socket).Inventory(context.Background())
	require.NoError(t, err)
	require.Len(t, inv.Cache, 4)
	assert.Equal(t, []string{"top", "leaf", "mid", "root"},
		[]string{inv.Cache[0].ID, inv.Cache[1].ID, inv.Cache[2].ID, inv.Cache[3].ID})
}

// A daemon that does not speak the version broom speaks is not asked
// anything else, and is asked which versions it speaks once a run.
func TestADaemonOfAnotherVersionIsNotAsked(t *testing.T) {
	for name, versions := range map[string][]string{"too old": {"1.43", "1.24"}, "too new": {"1.60", "1.45"}} {
		t.Run(name, func(t *testing.T) {
			sim := NewSim(SimState{APIVersions: versions, Cache: []SimCache{{ID: "r1", Type: "regular", Size: 1}}})
			c := New(sim, "/var/run/docker.sock")

			_, err := c.Inventory(context.Background())
			require.ErrorIs(t, err, ErrVersion)
			assert.Contains(t, Reason(err), versions[1]+" to "+versions[0])

			_, err = c.Run(context.Background(), PruneRequest("/var/run/docker.sock", []string{"r1"}).Argv())
			require.ErrorIs(t, err, ErrVersion)
			assert.Len(t, sim.State().Cache, 1)
			assert.Len(t, sim.Sent(), 1, "asked once which versions it speaks, and nothing more")
		})
	}

	sim := NewSim(SimState{})
	c := New(sim, "/var/run/docker.sock")

	for range 3 {
		_, err := c.Inventory(context.Background())
		require.NoError(t, err)
	}

	versionAsked := 0

	for _, argv := range sim.Sent() {
		if argv[len(argv)-1] == "http://localhost/version" {
			versionAsked++
		}
	}

	assert.Equal(t, 1, versionAsked, "once a run")
}

// What the daemon answers is not trusted: malformed answers are an
// error, hostile names are bounded and cannot draw on the terminal.
func TestHostileAnswersAreReadAsUntrusted(t *testing.T) {
	d := newDaemon(t, map[string]string{
		"GET /system/df": `{"Images":[{"Id":"` + idA +
			`","RepoTags":["evil\u001b[2J\nrepo:x","app:--force"],"Containers":0}],` +
			`"Containers":[{"Id":"c\u001b]0;t\u0007","Names":["/` + strings.Repeat("n", 5000) + `"],"State":"exited"}],` +
			`"Volumes":[{"Name":"v\u202eol","UsageData":{"Size":-5,"RefCount":0}}],` +
			`"BuildCache":[{"ID":"z9","Type":"regular","Size":-1,"Description":"\u001b[2Jdesc"}]}`,
		`GET /images/json?{"dangling":["true"]}`: `[]`,
	})

	inv, err := New(System{}, d.socket).Inventory(context.Background())
	require.NoError(t, err)

	require.Len(t, inv.Images, 1)
	assert.True(t, inv.Images[0].Odd, "a tag of the wrong form is never named")

	for _, text := range []string{inv.Images[0].Refs[0], inv.Stopped[0].ID, inv.Stopped[0].Name, inv.Volumes[0].Name,
		inv.Cache[0].Description} {
		assert.NotContains(t, text, "\x1b")
		assert.NotContains(t, text, "\n")
		assert.NotContains(t, text, "\u202e")
		assert.LessOrEqual(t, len(text), 3*maxName)
	}

	assert.Zero(t, inv.Volumes[0].Size)
	assert.Zero(t, inv.Cache[0].Size)

	for _, body := range []string{"", "not json", `{"Images":"all"}`, `{"Images":` + strings.Repeat("[", 20000)} {
		d.answers["GET /system/df"] = body

		_, err := New(System{}, d.socket).Inventory(context.Background())
		require.ErrorIs(t, err, ErrUnreadable, "%.40q", body)
	}
}

func TestRemovalsGoToTheSocketTheyName(t *testing.T) {
	five := []string{
		"ii9sjv08k4isylvc7l62c09pc", "nzfmtof9maav6hwglsimw8znf", "4kgsy8e3xw9b5as8smyj2hqqx",
		"oyyitez7d4qwa4z1b5i8ihaav", "drazvzn3klwt74hsziesfhk2b",
	}
	prune := func(ids ...string) string { return `POST /build/prune?{"id":["^(` + strings.Join(ids, "|") + `)$"]}` }

	d := newDaemon(t, map[string]string{
		"DELETE /images/" + idA + "?noprune=1": recordedAnswer(t, "image-delete-tag-one.json"),
		"DELETE /images/app:1?noprune=1":       recordedAnswer(t, "image-delete-tag-two.json"),
		prune(five...):                         recordedAnswer(t, "build-prune-five.json"),
		prune("ii9sjv08k4isylvc7l62c09pc"):     recordedAnswer(t, "build-prune-kept.json"),
		"GET /images/" + idA + "/json": `{"Id":"` + idA + `","RepoTags":["node:20","node@sha256:` +
			strings.Repeat("ab", 32) + `"]}`,
		`GET /containers/json?{"ancestor":["` + idA + `"]}`: recordedAnswer(t, "containers-ancestor.json"),
	})
	c := New(System{}, d.socket)
	ctx := context.Background()

	_, err := c.Run(ctx, RemoveRequest(d.socket, idA).Argv())
	require.NoError(t, err)
	_, err = c.Run(ctx, RemoveRequest(d.socket, "app:1").Argv())
	require.NoError(t, err)

	ran, err := c.Run(ctx, PruneRequest(d.socket, five).Argv())
	require.NoError(t, err)
	assert.Equal(t, int64(68743), ran.Freed, "what the daemon says it freed")
	assert.True(t, ran.Reported)
	assert.Equal(t, 5, ran.Went)

	ran, err = c.Run(ctx, PruneRequest(d.socket, []string{"ii9sjv08k4isylvc7l62c09pc"}).Argv())
	require.NoError(t, err, "a record the daemon keeps is no failure of the request")
	assert.Zero(t, ran.Went)

	_, err = c.Run(ctx, RemoveRequest(d.socket, idB).Argv())
	require.ErrorIs(t, err, ErrRefused)

	refs, err := c.Refs(ctx, idA)
	require.NoError(t, err)
	assert.Equal(t, []string{"node:20", "node@sha256:" + strings.Repeat("ab", 32)}, refs,
		"a reference by digest is one the image goes by")

	users, err := c.Users(ctx, idA)
	require.NoError(t, err)
	assert.Equal(t, 1, users)

	_, err = c.Refs(ctx, idB)
	require.ErrorIs(t, err, ErrGone)

	// Reads are not removals, and a request of another shape is not sent.
	_, err = c.Run(ctx, DfRequest(d.socket).Argv())
	require.ErrorIs(t, err, ErrNotAllowed)
	_, err = c.Run(ctx, []string{"docker", "system", "prune", "-af"})
	require.ErrorIs(t, err, ErrNotAllowed)

	for _, sent := range d.sent() {
		assert.NotContains(t, sent, "force")
	}
}

// The real sender refuses what is not allowed and what is not a socket
// of this Mac, before it connects; inside a test, also a socket
// outside the temporary directory.
func TestTheSenderRefusesBeforeItConnects(t *testing.T) {
	ctx := context.Background()

	_, err := System{}.Send(ctx, DfRequest("/var/run/docker.sock"))
	require.ErrorIs(t, err, ErrTestGuard)

	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))

	_, err = System{}.Send(ctx, DfRequest(file))
	require.ErrorIs(t, err, ErrElsewhere)

	_, err = System{}.Send(ctx, Request{Socket: file, Method: http.MethodPost, Path: "/system/prune"})
	require.ErrorIs(t, err, ErrNotAllowed)

	_, err = System{}.Send(ctx, DfRequest(filepath.Join(t.TempDir(), "none.sock")))
	require.ErrorIs(t, err, ErrNotRunning)
}

func TestTheSimAnswersLikeTheDaemon(t *testing.T) {
	sim := NewSim(SimState{
		Images: []SimImage{
			{ID: idA, Tags: []string{"app:1", "app:old"}, Size: 512_000_000, Created: "2026-10-01T10:00:00Z"},
			{ID: idB, Size: 300_000_000, Created: "2026-11-01T10:00:00Z", Dangling: true},
		},
		Containers: []SimContainer{{ID: "77aa", Name: "old", Image: idB, State: "exited", Size: 1000}},
		Cache: []SimCache{
			{ID: "r1", Type: "regular", Size: 2_100_000_000, Parents: []string{"r2"}},
			{ID: "r2", Type: "regular", Size: 10},
		},
	})
	c := New(sim, "/var/run/docker.sock")
	ctx := context.Background()

	inv, err := c.Inventory(ctx)
	require.NoError(t, err)
	require.Len(t, inv.Images, 2)
	assert.Equal(t, 1, inv.Images[1].Containers)
	assert.Equal(t, []string{"r1", "r2"}, []string{inv.Cache[0].ID, inv.Cache[1].ID})

	_, err = c.Run(ctx, RemoveRequest("/var/run/docker.sock", idA).Argv())
	require.ErrorContains(t, err, "multiple repositories", "by ID, an image of several tags is refused")

	_, err = c.Run(ctx, RemoveRequest("/var/run/docker.sock", idB).Argv())
	require.ErrorContains(t, err, "being used by stopped container")

	ran, err := c.Run(ctx, PruneRequest("/var/run/docker.sock", []string{"r2"}).Argv())
	require.NoError(t, err)
	assert.Zero(t, ran.Went, "a record another is built on stays")

	ran, err = c.Run(ctx, PruneRequest("/var/run/docker.sock", []string{"r2", "r1"}).Argv())
	require.NoError(t, err)
	assert.Equal(t, 2, ran.Went, "named together, a chain goes whole, whatever the order")
	assert.Empty(t, sim.State().Cache)
}

// The daemon reads the id filter of a prune as a regular expression
// that matches anywhere in an ID, and the stand-in does the same: the
// ID broom sends is anchored, so a record whose ID holds it stays.
func TestAPruneTakesTheOneRecordItNames(t *testing.T) {
	sim := NewSim(SimState{Cache: []SimCache{
		{ID: "r1", Type: "regular", Size: 10},
		{ID: "r10", Type: "regular", Size: 1000},
		{ID: "xr1", Type: "regular", Size: 2000},
	}})
	c := New(sim, "/var/run/docker.sock")

	ran, err := c.Run(context.Background(), PruneRequest("/var/run/docker.sock", []string{"r1"}).Argv())
	require.NoError(t, err)
	assert.Equal(t, int64(10), ran.Freed)
	assert.Len(t, sim.State().Cache, 2, "r10 and xr1 stay")

	// What the same ID would take without the anchors, which broom
	// never sends (Allowed refuses it): the stand-in matches as the
	// daemon does.
	resp := sim.prune("r1")
	assert.Contains(t, string(resp.Body), `"r10"`)
	assert.Contains(t, string(resp.Body), `"xr1"`)
	assert.Empty(t, sim.State().Cache)
}

func TestASandboxWithoutDockerHasNone(t *testing.T) {
	_, _, err := For(envtest.New(t))
	require.ErrorIs(t, err, ErrNotInstalled)
}

func TestAnswersAreBounded(t *testing.T) {
	d := newDaemon(t, map[string]string{"GET /system/df": `{"Images":[],"x":"` + strings.Repeat("a", maxBody) + `"}`})

	_, err := New(System{}, d.socket).Inventory(context.Background())
	require.ErrorIs(t, err, ErrTooLong)
}

// A prune whose answer names a record the request did not name stops
// the run: the error says which, and marks the run to stop.
func TestAPruneThatTookMoreStopsTheRun(t *testing.T) {
	d := newDaemon(t, map[string]string{
		`POST /build/prune?{"id":["^(a1|b2)$"]}`: `{"CachesDeleted":["b2","zz"],"SpaceReclaimed":5}`,
	})

	ran, err := New(System{}, d.socket).Run(context.Background(), PruneRequest(d.socket, []string{"a1", "b2"}).Argv())
	require.ErrorIs(t, err, ErrOtherRecords)
	require.ErrorIs(t, err, core.ErrStopRun)
	assert.Equal(t, "the Docker daemon removed records the request did not name: zz", err.Error())
	assert.Equal(t, int64(5), ran.Freed, "what it freed is still said")
}

// The stand-in writes what the daemon writes: each object of its
// answers has the keys of the recorded one, in the same order, the
// space of " Parents" included, and left out of a record built on none;
// a prune that took nothing says null.
func TestTheStandInWritesWhatTheDaemonWrites(t *testing.T) {
	sim := NewSim(SimState{
		Images:     []SimImage{{ID: idA, Tags: []string{"app:1", "app:old"}, Size: 5, Created: "2026-10-01T10:00:00Z"}},
		Containers: []SimContainer{{ID: "77aa", Name: "old", Image: idA, State: "exited", Size: 1000}},
		Volumes:    []SimVolume{{Name: "data", Size: 9}},
		Cache: []SimCache{
			{ID: "r1", Type: "regular", Size: 2, Parents: []string{"r2"}},
			{ID: "r2", Type: "regular", Size: 3},
		},
	})

	keysOf := func(raw []byte) [][]string {
		var top map[string]json.RawMessage

		require.NoError(t, json.Unmarshal(raw, &top))

		out := make([][]string, 0, len(top))

		for _, kind := range []string{"Images", "Containers", "Volumes", "BuildCache"} {
			var list []json.RawMessage

			require.NoError(t, json.Unmarshal(top[kind], &list))

			for _, item := range list {
				o, err := parseObject(item)
				require.NoError(t, err)

				out = append(out, append([]string{kind}, o.keys()...))
			}
		}

		return out
	}

	recordedKeys := keysOf([]byte(recordedAnswer(t, "system-df.json")))
	resp := sim.answer(DfRequest("/s"))
	stand := keysOf(resp.Body)

	for _, got := range stand {
		assert.Contains(t, recordedKeys, got, "an object the daemon does not write")
	}

	topReal, err := parseObject([]byte(recordedAnswer(t, "system-df.json")))
	require.NoError(t, err)
	topStand, err := parseObject(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, topReal.keys(), topStand.keys())

	inspectReal, err := parseObject([]byte(recordedAnswer(t, "image-inspect.json")))
	require.NoError(t, err)
	inspectStand, err := parseObject(sim.answer(ImageRequest("/s", idA)).Body)
	require.NoError(t, err)
	assert.Equal(t, inspectReal.keys(), inspectStand.keys())

	assert.JSONEq(t, recordedAnswer(t, "build-prune-kept.json"),
		string(sim.answer(PruneRequest("/s", []string{"r2"})).Body), "kept, as the daemon says it")

	gone := sim.answer(ImageRequest("/s", idB))
	assert.Equal(t, http.StatusNotFound, gone.Status)
	assert.JSONEq(t, strings.ReplaceAll(recordedAnswer(t, "image-inspect-gone-404.json"),
		"sha256:301e31abbe5f555532c1ec003435f91228295f5c2976318c1ee9479e75c77894", idB), string(gone.Body))

	used := sim.answer(RemoveRequest("/s", "app:old"))
	assert.JSONEq(t, `[{"Untagged":"app:old"}]`, string(used.Body), "a reference besides others comes off")

	used = sim.answer(RemoveRequest("/s", "app:1"))
	assert.Equal(t, http.StatusConflict, used.Status)
	assert.JSONEq(t, strings.NewReplacer("301e31abbe5f", idA[7:19], "d5e5d90791f6", "77aa").
		Replace(recordedAnswer(t, "image-delete-by-id-409.json")), string(used.Body),
		"the last reference of an image a container uses stays, as the daemon words it")
}

// The folders on the way to the socket: one others may change is
// refused, one that keeps each entry to its owner (the sticky bit, as
// /tmp has) is not.
func TestTheFoldersOnTheWayToTheSocketAreChecked(t *testing.T) {
	for mode, refused := range map[os.FileMode]bool{
		0o700: false, 0o755: false, 0o770: true, 0o777: true,
		os.ModeSticky | 0o777: false, os.ModeSticky | 0o770: false,
	} {
		dir, err := os.MkdirTemp("", "bd") //nolint:usetesting // short: a socket path has a limit
		require.NoError(t, err)

		t.Cleanup(func() { _ = os.RemoveAll(dir) })

		require.NoError(t, os.Chmod(dir, mode))

		l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", filepath.Join(dir, "d.sock"))
		require.NoError(t, err)

		t.Cleanup(func() { _ = l.Close() })

		err = CheckSocket(filepath.Join(dir, "d.sock"))
		if refused {
			require.ErrorIs(t, err, ErrUnsafeSocket, "%o", mode)
		} else {
			require.NoError(t, err, "%o", mode)
		}
	}
}

// errNoPeer is a kernel that cannot say who answers.
var errNoPeer = errors.New("no answer")

// The sender asks who answers on the socket it reached, and sends
// nothing when that is another user than root or the user, or when it
// cannot be told: whatever the path led to, it is not another user's
// socket.
func TestTheSenderSendsNothingWhenAnotherUserAnswers(t *testing.T) {
	d := newDaemon(t, map[string]string{"GET /system/df": recordedAnswer(t, "system-df.json")})

	_, err := System{}.Send(context.Background(), DfRequest(d.socket))
	require.NoError(t, err, "the test's own daemon runs as the user")

	before := len(d.sent())

	for name, peer := range map[string]func(uintptr) (int, error){
		"another user": func(uintptr) (int, error) { return os.Getuid() + 1, nil },
		"nobody knows": func(uintptr) (int, error) { return 0, errNoPeer },
	} {
		t.Run(name, func(t *testing.T) {
			peerOf = peer

			t.Cleanup(func() { peerOf = peerUser })

			_, err := System{}.Send(context.Background(), DfRequest(d.socket))
			require.ErrorIs(t, err, ErrUnsafeSocket)
			assert.Len(t, d.sent(), before, "nothing was sent")
		})
	}

	peerOf = func(uintptr) (int, error) { return 0, nil }

	t.Cleanup(func() { peerOf = peerUser })

	_, err = System{}.Send(context.Background(), DfRequest(d.socket))
	require.NoError(t, err, "root answers: the daemon of the system")
}

// Who answers on a connection is asked of the kernel: a connection that
// is not a unix socket has nobody to ask about, and is not used.
func TestWhoAnswersIsAskedOfTheConnection(t *testing.T) {
	a, b := net.Pipe()

	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })

	require.ErrorIs(t, checkPeer(a), ErrUnsafeSocket)

	d := newDaemon(t, map[string]string{})

	conn, err := (&net.Dialer{}).DialContext(context.Background(), "unix", d.socket)
	require.NoError(t, err)

	t.Cleanup(func() { _ = conn.Close() })

	require.NoError(t, checkPeer(conn), "the test's own daemon runs as the user")
}

// An image goes alone: the removal names noprune=1, so that the classic
// image store does not take the untagged parents along, unlisted. A
// removal without it, or with pruning, is not a request broom sends.
func TestAnImageIsRemovedWithoutItsParents(t *testing.T) {
	const (
		socket = "/var/run/docker.sock"
		id     = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	)

	r := RemoveRequest(socket, id)
	assert.Equal(t, url.Values{"noprune": {"1"}}, r.Query)
	assert.True(t, Allowed(r))
	assert.Contains(t, core.CommandLine(r.Argv()), "--data-urlencode noprune=1")

	pruning := Request{Socket: socket, Method: http.MethodDelete, Path: "/images/" + id, Version: APIVersion}
	assert.False(t, Allowed(pruning))

	pruning.Query = url.Values{"noprune": {"0"}}
	assert.False(t, Allowed(pruning))

	// The command of a removal as it was before, read back, is not run.
	parsed, err := ParseArgv([]string{"curl", "--unix-socket", socket, "-X", "DELETE",
		"http://localhost/v" + APIVersion + "/images/" + id})
	if err == nil {
		assert.False(t, Allowed(parsed), "a removal that prunes is not allowed")
	}
}

// The image's own answer names the image it is built on: one the legacy
// builder made, on either image store (tried on Docker Engine 28.0.4).
// The scan keeps it for the note of the entry.
func TestTheParentOfAnImageIsRead(t *testing.T) {
	const (
		built  = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		pulled = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
		parent = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
	)

	sim := NewSim(SimState{Images: []SimImage{
		{ID: built, Tags: []string{"app:dev"}, Size: 1, Created: "2026-12-01T10:00:00Z", Parent: parent},
		{ID: pulled, Tags: []string{"node:20"}, Size: 1, Created: "2026-12-01T10:00:00Z"},
	}})

	inv, err := New(sim, "/var/run/docker.sock").Inventory(context.Background())
	require.NoError(t, err)

	parents := map[string]string{}
	for _, img := range inv.Images {
		parents[img.ID] = img.Parent
	}

	assert.Equal(t, map[string]string{built: parent, pulled: ""}, parents)
}

// An image built on another is sized as its own size less its parent's,
// as each says of itself, and never more than the listing's: on the
// containerd store the listing counts the parent's layers too, which
// stay (tried on Docker Engine 28.0.4). When the parent cannot be read
// the listing's size stands, and the image says it is unsized.
func TestAnImageBuiltOnAnotherIsSizedAsWhatGoes(t *testing.T) {
	const (
		child  = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
		parent = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
		gone   = "sha256:4444444444444444444444444444444444444444444444444444444444444444"
		orphan = "sha256:5555555555555555555555555555555555555555555555555555555555555555"
	)

	sim := NewSim(SimState{Images: []SimImage{
		{ID: child, Tags: []string{"app:dev"}, Size: 10_000, Created: "2026-12-01T10:00:00Z", Parent: parent},
		{ID: parent, Tags: []string{"base:1"}, Size: 7_000, Created: "2026-12-01T10:00:00Z"},
		{ID: orphan, Tags: []string{"app:old"}, Size: 9_000, Created: "2026-12-01T10:00:00Z", Parent: gone},
	}})

	inv, err := New(sim, "/var/run/docker.sock").Inventory(context.Background())
	require.NoError(t, err)

	byID := map[string]Image{}
	for _, img := range inv.Images {
		byID[img.ID] = img
	}

	assert.Equal(t, int64(3_000), byID[child].Size, "10,000 less the parent's 7,000")
	assert.False(t, byID[child].Unsized)
	assert.Equal(t, int64(7_000), byID[parent].Size, "an image built on none keeps the listing's size")
	assert.Equal(t, int64(9_000), byID[orphan].Size, "a parent that cannot be read: the listing's size")
	assert.True(t, byID[orphan].Unsized)
}
