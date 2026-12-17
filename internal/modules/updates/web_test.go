package updates

import (
	"bytes"
	"compress/gzip"
	"crypto/x509"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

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

	w := newWebFor(roots)
	t.Cleanup(w.CloseIdleConnections)

	return s, w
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
	t.Cleanup(w.CloseIdleConnections)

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
