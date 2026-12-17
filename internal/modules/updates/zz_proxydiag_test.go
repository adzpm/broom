package updates

// TEMPORARY, for the measuring job of the pull request; removed before
// it merges. The proxy of TestTheProxySeesTheSameUserAgent as it is,
// which also says what Hijack had read already, and the request's own
// error before Fetch puts it in its words.

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestZZProxyDiag(t *testing.T) {
	target, w := server(t, http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = rw.Write([]byte("<rss/>"))
	}))

	var buffered atomic.Int32
	buffered.Store(-1)

	proxy := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var d net.Dialer

		up, err := d.DialContext(r.Context(), "tcp", r.Host)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadGateway)

			return
		}

		rw.WriteHeader(http.StatusOK)

		down, buf, err := http.NewResponseController(rw).Hijack()
		if err != nil {
			_ = up.Close()

			return
		}

		buffered.Store(int32(buf.Reader.Buffered()))

		go func() { _, _ = io.Copy(up, down); _ = up.Close() }()

		_, _ = io.Copy(down, up)
		_ = down.Close()
	}))
	t.Cleanup(proxy.Close)

	proxyURL, _ := url.Parse(proxy.URL)
	w.proxy = http.ProxyURL(proxyURL)

	req, _ := http.NewRequestWithContext(withPolicy(t.Context()), http.MethodGet, target.URL+"/doc", nil)
	c, tr := w.client()

	defer tr.CloseIdleConnections()

	resp, err := c.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}

	if buffered.Load() != 0 || err != nil {
		t.Logf("PROXYDIAG buffered at hijack=%d, error=%v", buffered.Load(), err)
	}
}
