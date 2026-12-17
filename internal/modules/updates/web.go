package updates

// The one place of broom that goes online (TestOnlyOneFileGoesOnline
// holds it to that). It asks for one document at a time, over HTTPS
// only, and sends nothing but what the request needs: a generic user
// agent, no cookies, no referrer, no identifier of the user or the Mac.
// Certificates are verified as Go verifies them, and the proxy is the
// one the environment names (HTTPS_PROXY, NO_PROXY), as Go's client
// takes it by default; the proxy sees the same user agent.
//
// Inside a test binary it reaches loopback addresses and nothing else:
// the tests run it against a TLS server of their own (web_test.go).

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// userAgent says what asks, and nothing about who.
const userAgent = "broom"

// maxHeaders bounds the headers of an answer.
const maxHeaders = 64 << 10

// lookupTimeout bounds the name lookup that decides whether a redirect
// leads to a local address.
const lookupTimeout = 5 * time.Second

// ErrRedirectLocal is a public server that sent a request on to this
// Mac, its network or a link-local address.
var ErrRedirectLocal = errors.New("the server sent it on to a local address")

// ErrCertificate is a server whose certificate could not be verified.
var ErrCertificate = errors.New("the server's certificate could not be verified")

// web is the real way online.
type web struct {
	client *http.Client
}

// newWeb is the way online of the real machine.
func newWeb() *web { return newWebFor(nil) }

// newWebFor is the way online with the certificates of roots, or the
// system's when roots is nil.
func newWebFor(roots *x509.CertPool) *web {
	transport := http.DefaultTransport.(*http.Transport).Clone() //nolint:forcetypeassert // the standard library's own
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	transport.MaxResponseHeaderBytes = maxHeaders
	transport.ResponseHeaderTimeout = perRequest
	transport.ProxyConnectHeader = http.Header{"User-Agent": {userAgent}}

	return &web{client: &http.Client{
		Transport: transport,
		Timeout:   perRequest,
		// No cookie jar: nothing a server sets is sent back.
		Jar:           nil,
		CheckRedirect: redirect,
	}}
}

// CloseIdleConnections lets go of the connections a check kept open.
func (w *web) CloseIdleConnections() { w.client.CloseIdleConnections() }

// redirect follows a redirect only to HTTPS, only a few times, never
// from a public server to a local address, and without the referrer
// Go's client would add. It notes every server the request goes on to.
func redirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return ErrRedirects
	}

	if req.URL.Scheme != "https" {
		return ErrRedirectHTTP
	}

	host := req.URL.Hostname()
	if testing.Testing() && !loopback(host) {
		return ErrTestGuard
	}

	if len(via) > 0 && !local(req.Context(), via[0].URL.Hostname()) && local(req.Context(), host) {
		return ErrRedirectLocal
	}

	req.Header.Del("Referer")
	reachedHost(req.Context(), host)

	return nil
}

// Fetch asks for one document.
func (w *web) Fetch(ctx context.Context, address string, limit int64) ([]byte, error) {
	host, err := secure(address)
	if err != nil {
		return nil, err
	}

	// A test never goes online, whatever environment it builds: it may
	// reach a server of its own on this Mac, and nothing else.
	if testing.Testing() && !loopback(host) {
		return nil, ErrTestGuard
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrBadAddress
	}

	req.Header.Set("User-Agent", userAgent)

	resp, err := w.client.Do(req)
	if err != nil {
		return nil, failure(ctx, err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, ErrStatus
	}

	if resp.ContentLength > limit {
		return nil, ErrTooLarge
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, failure(ctx, err)
	}

	if int64(len(data)) > limit {
		return nil, ErrTooLarge
	}

	return data, nil
}

// failure names what went wrong in the words of the module; a
// cancelled check stays cancelled.
func failure(ctx context.Context, err error) error {
	var netErr net.Error

	for _, known := range []error{ErrRedirects, ErrRedirectHTTP, ErrRedirectLocal, ErrTestGuard} {
		if errors.Is(err, known) {
			return known
		}
	}

	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &netErr) && netErr.Timeout():
		return ErrTimeout
	default:
		if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
			return ErrCertificate
		}

		return ErrUnreachable
	}
}

// loopback reports whether a host is this Mac: the name localhost or a
// loopback address.
func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}

	ip, err := netip.ParseAddr(host)

	return err == nil && ip.IsLoopback()
}

// local reports whether a host is this Mac, its network or a
// link-local address, by its name or by what the name resolves to. A
// name that cannot be resolved here (behind a proxy, say) is not taken
// for local.
func local(ctx context.Context, host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return localAddr(ip)
	}

	lower := strings.ToLower(strings.TrimSuffix(host, "."))
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") || strings.HasSuffix(lower, ".local") {
		return true
	}

	if testing.Testing() {
		return false // a test resolves nothing
	}

	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()

	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return false
	}

	return slices.ContainsFunc(addrs, localAddr)
}

func localAddr(ip netip.Addr) bool {
	ip = ip.Unmap()

	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsInterfaceLocalMulticast()
}

// reached records the servers a request went on to.
type reached struct {
	mu    sync.Mutex
	hosts []string
}

type reachedKey struct{}

// withReached gives a request a record of the servers it goes on to.
func withReached(ctx context.Context) (context.Context, *reached) {
	r := &reached{}

	return context.WithValue(ctx, reachedKey{}, r), r
}

// reachedHost notes a server a request went on to.
func reachedHost(ctx context.Context, host string) {
	if r, ok := ctx.Value(reachedKey{}).(*reached); ok {
		r.mu.Lock()
		r.hosts = append(r.hosts, strings.ToLower(host))
		r.mu.Unlock()
	}
}

// list is what was noted.
func (r *reached) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]string(nil), r.hosts...)
}
