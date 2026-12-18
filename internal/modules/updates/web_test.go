package updates

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The real way online, against a TLS server on this Mac: the only
// address a test binary lets it reach. Each test fails when the
// promise it is named after is broken in web.go.

// server starts a TLS server and gives the way online that trusts it.
func server(t *testing.T, handler http.Handler) (*httptest.Server, *web) {
	t.Helper()

	s := httptest.NewUnstartedServer(handler)
	// A refused handshake is what some tests are about: not a log line.
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	t.Cleanup(s.Close)

	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())

	return s, newWebFor(roots)
}

func TestTheRequestSaysNothingButWhatItNeeds(t *testing.T) {
	var (
		mu      sync.Mutex
		headers []http.Header
	)

	s, w := server(t, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()

		headers = append(headers, r.Header.Clone())
		mu.Unlock()

		switch r.URL.Path {
		case "/set":
			http.SetCookie(rw, &http.Cookie{Name: "id", Value: "42", Path: "/"})
			http.Redirect(rw, r, "/doc", http.StatusFound)
		default:
			_, _ = rw.Write([]byte("<rss/>"))
		}
	}))

	data, err := w.Fetch(t.Context(), s.URL+"/set", maxFeed)
	require.NoError(t, err)
	assert.Equal(t, "<rss/>", string(data))

	_, err = w.Fetch(t.Context(), s.URL+"/doc", maxFeed)
	require.NoError(t, err)

	require.Len(t, headers, 3)

	for _, h := range headers {
		assert.Equal(t, http.Header{"User-Agent": {"broom"}, "Accept-Encoding": {"gzip"}}, h,
			"a user agent of no one in particular, and no cookie, no referrer, nothing else")
	}
}

func TestAnAnswerIsReadUpToItsLimit(t *testing.T) {
	const limit = 64 << 10

	var bomb bytes.Buffer

	gz := gzip.NewWriter(&bomb)
	_, err := gz.Write(make([]byte, 16<<20))
	require.NoError(t, err)
	require.NoError(t, gz.Close())

	s, w := server(t, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/endless":
			chunk := bytes.Repeat([]byte("x"), 32<<10)
			for {
				if _, err := rw.Write(chunk); err != nil {
					return
				}
			}
		case "/bomb":
			rw.Header().Set("Content-Encoding", "gzip")
			_, _ = rw.Write(bomb.Bytes())
		case "/headers":
			for i := range 2000 {
				rw.Header().Set("X-Filler-"+strings.Repeat("a", 8)+string(rune('a'+i%26))+strings.Repeat("b", i%50),
					strings.Repeat("v", 100))
			}

			_, _ = rw.Write([]byte("<rss/>"))
		case "/missing":
			http.NotFound(rw, r)
		default:
			_, _ = rw.Write(make([]byte, limit))
		}
	}))

	data, err := w.Fetch(t.Context(), s.URL+"/exact", limit)
	require.NoError(t, err)
	assert.Len(t, data, limit, "an answer of exactly the limit is read")

	for path, want := range map[string]error{
		"/endless": ErrTooLarge, "/bomb": ErrTooLarge, "/headers": ErrUnreachable, "/missing": ErrStatus,
	} {
		_, err := w.Fetch(t.Context(), s.URL+path, limit)
		require.ErrorIs(t, err, want, path)
	}
}

func TestCertificatesAreVerified(t *testing.T) {
	s, _ := server(t, http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write([]byte("<rss/>"))
	}))

	// A server whose certificate no trusted authority signed.
	w := newWebFor(x509.NewCertPool())

	_, err := w.Fetch(t.Context(), s.URL+"/", maxFeed)
	require.ErrorIs(t, err, ErrCertificate)
}

func TestRedirectsOfARealRequest(t *testing.T) {
	var loops atomic.Int32

	var s *httptest.Server

	s, w := server(t, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to-http":
			http.Redirect(rw, r, strings.Replace(s.URL, "https://", "http://", 1)+"/doc", http.StatusFound)
		case "/loop":
			loops.Add(1)
			http.Redirect(rw, r, "/loop", http.StatusFound)
		case "/hop":
			http.Redirect(rw, r, s.URL+"/doc", http.StatusFound)
		default:
			_, _ = rw.Write([]byte("<rss/>"))
		}
	}))

	_, err := w.Fetch(t.Context(), s.URL+"/to-http", maxFeed)
	require.ErrorIs(t, err, ErrRedirectHTTP)

	_, err = w.Fetch(t.Context(), s.URL+"/loop", maxFeed)
	require.ErrorIs(t, err, ErrRedirects)
	assert.EqualValues(t, 1+maxRedirects, loops.Load(), "the request and three redirects, not a fourth")

	ctx, via := withReached(t.Context())
	_, err = w.Fetch(ctx, s.URL+"/hop", maxFeed)
	require.NoError(t, err)
	assert.Equal(t, []string{"127.0.0.1"}, via.list(), "the servers a request went on to are counted")
}

// fakeNet stands for DNS and the network: it answers each name from a
// script of answers, one per lookup (the last one for any lookup after),
// and connects whatever address it is given to the test's server,
// noting the address.
type fakeNet struct {
	mu      sync.Mutex
	answers map[string][]string
	lookups map[string]int
	dialed  []string
	server  string
}

func (f *fakeNet) lookup(_ context.Context, host string) ([]netip.Addr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	script := f.answers[host]
	if len(script) == 0 {
		return nil, errNoRoute
	}

	n := f.lookups[host]
	f.lookups[host]++

	return []netip.Addr{netip.MustParseAddr(script[min(n, len(script)-1)])}, nil
}

func (f *fakeNet) connect(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
	f.mu.Lock()
	f.dialed = append(f.dialed, addr.Addr().String())
	f.mu.Unlock()

	var d net.Dialer

	return d.DialContext(ctx, "tcp", f.server)
}

// Whether a redirect may lead to this Mac or its network is decided by
// the address each connection really goes to, when it is made, and by
// nothing looked up apart from it: a feed whose owner answers its DNS
// one way to a check and another to the connection gets nowhere.
func TestARedirectFromAPublicServerDoesNotReachThisMac(t *testing.T) {
	var hits atomic.Int32

	var port string

	s, _ := server(t, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed":
			http.Redirect(rw, r, "https://"+r.URL.Query().Get("to")+":"+port+"/router-admin", http.StatusFound)
		case "/router-admin":
			hits.Add(1)

			_, _ = rw.Write([]byte("<rss/>"))
		}
	}))

	u, err := url.Parse(s.URL)
	require.NoError(t, err)

	port = u.Port()

	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())

	for _, c := range []struct {
		name    string
		answers map[string][]string
		to      string
		want    error
	}{
		// Public origin, public target: followed.
		{"public to public", map[string][]string{"feed.example.com": {"203.0.113.10"},
			"cdn.example.com": {"203.0.113.11"}}, "cdn.example.com", nil},
		// The target's name says 127.0.0.1 to the connection (a check of
		// its own would have been told a public address before).
		{"rebound target", map[string][]string{"feed.example.com": {"203.0.113.10"},
			"router.example.com": {"127.0.0.1"}}, "router.example.com", ErrRedirectLocal},
		// The origin's name says a private address to any lookup after
		// the one its connection used: it went to a public address, and
		// that is what counts.
		{"rebound origin", map[string][]string{"feed.example.com": {"203.0.113.10", "10.0.0.1"},
			"router.example.com": {"10.0.0.1"}}, "router.example.com", ErrRedirectLocal},
		{"carrier-grade NAT", map[string][]string{"feed.example.com": {"203.0.113.10"},
			"router.example.com": {"100.100.100.100"}}, "router.example.com", ErrRedirectLocal},
		{"IPv4-mapped", map[string][]string{"feed.example.com": {"203.0.113.10"},
			"router.example.com": {"::ffff:192.168.1.1"}}, "router.example.com", ErrRedirectLocal},
		// A feed whose own address is local may go on locally: the
		// application chose it.
		{"local origin", map[string][]string{"feed.example.com": {"192.168.1.5"},
			"router.example.com": {"127.0.0.1"}}, "router.example.com", nil},
	} {
		hits.Store(0)

		f := &fakeNet{answers: c.answers, lookups: map[string]int{}, server: u.Host}
		w := newWebFor(roots)
		w.lookup, w.connect = f.lookup, f.connect

		_, err := w.Fetch(t.Context(), "https://feed.example.com:"+port+"/feed?to="+c.to, maxFeed)

		if c.want == nil {
			require.NoError(t, err, c.name)
			assert.EqualValues(t, 1, hits.Load(), c.name)

			continue
		}

		require.ErrorIs(t, err, c.want, c.name)
		assert.Zero(t, hits.Load(), "%s: the local server was not reached", c.name)
		assert.Equal(t, 1, f.lookups["feed.example.com"], "%s: the origin's name is looked up once, to connect", c.name)
		assert.NotContains(t, f.dialed[1:], c.answers[c.to][0], "%s: nothing connected to the local address", c.name)
	}
}

// Through a proxy, the proxy sees the user agent broom too.
func TestTheProxySeesTheSameUserAgent(t *testing.T) {
	target, w := server(t, http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write([]byte("<rss/>"))
	}))

	var agent atomic.Value

	proxy := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(rw, "CONNECT only", http.StatusMethodNotAllowed)

			return
		}

		agent.Store(r.Header.Get("User-Agent"))

		var d net.Dialer

		up, err := d.DialContext(r.Context(), "tcp", r.Host)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadGateway)

			return
		}

		rw.WriteHeader(http.StatusOK)

		// Hijack sends the 200 first, and the client starts its TLS
		// handshake as soon as it has it: the server may have read the
		// first bytes of that handshake already. They are in the reader
		// Hijack hands back, so the tunnel reads from it, and not from
		// the bare connection, which would lose them.
		down, buffered, err := http.NewResponseController(rw).Hijack()
		if err != nil {
			_ = up.Close()

			return
		}

		go func() { _, _ = io.Copy(up, buffered.Reader); _ = up.Close() }()

		_, _ = io.Copy(down, up)
		_ = down.Close()
	}))
	t.Cleanup(proxy.Close)

	proxyURL, err := url.Parse(proxy.URL)
	require.NoError(t, err)

	w.proxy = http.ProxyURL(proxyURL)

	_, err = w.Fetch(t.Context(), target.URL+"/doc", maxFeed)
	require.NoError(t, err)
	assert.Equal(t, "broom", agent.Load())
}

// No connection outlives the request it was opened for.
func TestNoConnectionIsKept(t *testing.T) {
	var open atomic.Int32

	s := httptest.NewUnstartedServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write([]byte("<rss/>"))
	}))
	s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed, http.StateHijacked:
			open.Add(-1)
		case http.StateActive, http.StateIdle:
		}
	}
	s.StartTLS()
	t.Cleanup(s.Close)

	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())

	w := newWebFor(roots)

	for range 3 {
		_, err := w.Fetch(t.Context(), s.URL+"/doc", maxFeed)
		require.NoError(t, err)
	}

	require.Eventually(t, func() bool { return open.Load() == 0 }, 10*time.Second, 10*time.Millisecond,
		"the connections of the requests were closed")
}

// The servers a request was sent on to are named by a Location header:
// untrusted text, kept printable.
func TestTheHostsOfALocationAreKeptPrintable(t *testing.T) {
	s, w := server(t, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		http.Redirect(rw, r, "https://"+r.URL.Query().Get("to")+"/doc", http.StatusFound)
	}))

	for _, to := range []string{"evil%E2%80%AEmoc.example.com", "a%C2%85b.example.com", "evil\u202emoc.example.com"} {
		ctx, via := withReached(t.Context())
		_, err := w.Fetch(ctx, s.URL+"/feed?to="+url.QueryEscape(to), maxFeed)
		require.Error(t, err, to)

		for _, host := range via.list() {
			for _, r := range host {
				assert.True(t, unicode.IsPrint(r), "%q keeps %U", host, r)
			}
		}
	}
}
