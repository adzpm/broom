package updates

// The one place of broom that goes online (TestOnlyOneFileGoesOnline
// holds it to that). It asks for one document at a time, over HTTPS
// only, and sends nothing but what the request needs: a generic user
// agent, no cookies, no referrer, no identifier of the user or the Mac.
// Certificates are verified as Go verifies them, and the proxy is the
// one the environment names (HTTPS_PROXY, NO_PROXY), as Go's client
// takes it by default; the proxy sees the same user agent.
//
// Inside a test binary it resolves only localhost and connects only to
// loopback addresses: the tests run it against a TLS server of their own
// (web_test.go), or give it a resolver and a network of their own.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// userAgent says what asks, and nothing about who.
const userAgent = "broom"

// maxHeaders bounds the headers of an answer.
const maxHeaders = 64 << 10

// ErrRedirectLocal is a public server that sent a request on to this
// Mac, its network or a link-local address.
var ErrRedirectLocal = errors.New("the server sent it on to a local address")

// ErrCertificate is a server whose certificate could not be verified.
var ErrCertificate = errors.New("the server's certificate could not be verified")

// web is the real way online.
type web struct {
	roots *x509.CertPool
	// proxy is the proxy of a request: the environment's.
	proxy func(*http.Request) (*url.URL, error)
	// lookup resolves a name, and connect opens a connection to an
	// address. Tests put their own in; nothing else does.
	lookup  func(ctx context.Context, host string) ([]netip.Addr, error)
	connect func(ctx context.Context, addr netip.AddrPort) (net.Conn, error)
}

// newWeb is the way online of the real machine.
func newWeb() *web { return newWebFor(nil) }

// newWebFor is the way online with the certificates of roots, or the
// system's when roots is nil.
func newWebFor(roots *x509.CertPool) *web {
	return &web{roots: roots, proxy: http.ProxyFromEnvironment, lookup: resolveHost, connect: connectTo}
}

// redirect follows a redirect only to HTTPS, only a few times, and
// without the referrer Go's client would add. It notes every server the
// request goes on to; where the connection then goes is judged when it
// is made (dial).
func redirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return ErrRedirects
	}

	if req.URL.Scheme != "https" {
		return ErrRedirectHTTP
	}

	req.Header.Del("Referer")
	reachedHost(req.Context(), req.URL.Hostname())

	if p := policyOf(req.Context()); p != nil {
		p.redirect()
	}

	return nil
}

// Fetch asks for one document.
func (w *web) Fetch(ctx context.Context, address string, limit int64) ([]byte, error) {
	if _, err := secure(address); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(withPolicy(ctx), http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrBadAddress
	}

	req.Header.Set("User-Agent", userAgent)

	client, transport := w.client()
	defer transport.CloseIdleConnections()

	resp, err := client.Do(req)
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

// client is the client of one request and its redirects. Each request
// has a transport of its own, closed when it is done: no connection is
// kept from one request to the next, so that every connection a request
// uses was opened, and judged, for that request.
func (w *web) client() (*http.Client, *http.Transport) {
	transport := http.DefaultTransport.(*http.Transport).Clone() //nolint:forcetypeassert // the standard library's own
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: w.roots}
	transport.MaxResponseHeaderBytes = maxHeaders
	transport.ResponseHeaderTimeout = perRequest
	transport.ProxyConnectHeader = http.Header{"User-Agent": {userAgent}}
	transport.Proxy = w.proxy
	transport.DialContext = w.dial

	return &http.Client{
		Transport: transport,
		Timeout:   perRequest,
		// No cookie jar: nothing a server sets is sent back.
		Jar:           nil,
		CheckRedirect: redirect,
	}, transport
}

// dial opens the connection of a request. It resolves the name once,
// and judges each address it is about to connect to: a request that
// followed a redirect from a public server does not connect to this
// Mac, its network or a link-local address. Whether the server first
// asked was public is where its own connection really went. Through a
// proxy the connection is to the proxy, and this says nothing about
// where the request leads.
func (w *web) dial(ctx context.Context, _, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}

	portNumber, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return nil, err
	}

	addrs := []netip.Addr{}
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = append(addrs, ip)
	} else if addrs, err = w.lookup(ctx, host); err != nil {
		return nil, err
	}

	p := policyOf(ctx)
	failed := ErrUnreachable

	for _, ip := range addrs {
		if p != nil && !p.allows(ip) {
			failed = ErrRedirectLocal

			continue
		}

		conn, err := w.connect(ctx, netip.AddrPortFrom(ip, uint16(portNumber)))
		if err != nil {
			failed = err

			continue
		}

		if p != nil {
			p.connected(ip)
		}

		return conn, nil
	}

	return nil, failed
}

// resolveHost resolves a name as the system does. A test resolves only
// localhost.
func resolveHost(ctx context.Context, host string) ([]netip.Addr, error) {
	if testing.Testing() {
		if strings.EqualFold(host, "localhost") {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}

		return nil, ErrTestGuard
	}

	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// connectTo opens a connection. A test reaches loopback addresses and
// nothing else.
func connectTo(ctx context.Context, addr netip.AddrPort) (net.Conn, error) {
	if testing.Testing() && !addr.Addr().Unmap().IsLoopback() {
		return nil, ErrTestGuard
	}

	d := net.Dialer{Timeout: perRequest, KeepAlive: perRequest}

	return d.DialContext(ctx, "tcp", addr.String())
}

// dialPolicy is what the connections of one request and its redirects
// are judged by.
type dialPolicy struct {
	mu         sync.Mutex
	redirected bool
	// decided is set once the first connection was made, before any
	// redirect; public says whether it went to a public address.
	decided, public bool
}

type policyKey struct{}

func withPolicy(ctx context.Context) context.Context {
	return context.WithValue(ctx, policyKey{}, &dialPolicy{})
}

func policyOf(ctx context.Context) *dialPolicy {
	p, _ := ctx.Value(policyKey{}).(*dialPolicy)

	return p
}

func (p *dialPolicy) redirect() {
	p.mu.Lock()
	p.redirected = true
	p.mu.Unlock()
}

// allows reports whether the request may connect to an address.
func (p *dialPolicy) allows(ip netip.Addr) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return !p.redirected || !p.public || !localAddr(ip)
}

// connected notes where a connection went: the first one is the
// server first asked.
func (p *dialPolicy) connected(ip netip.Addr) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.decided && !p.redirected {
		p.decided, p.public = true, !localAddr(ip)
	}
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

// carrierNAT is the shared address space of carrier-grade NAT, which
// also holds the addresses of networks like Tailscale's.
var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

// localAddr reports whether an address is this Mac, its network or a
// link-local address: loopback, private, unique-local, link-local,
// unspecified, or carrier-grade NAT, in IPv4-mapped form too.
func localAddr(ip netip.Addr) bool {
	ip = ip.Unmap()

	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() || carrierNAT.Contains(ip)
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

// reachedHost notes a server a request went on to, as the Location
// header of a server named it: untrusted text, made printable here.
func reachedHost(ctx context.Context, host string) {
	if r, ok := ctx.Value(reachedKey{}).(*reached); ok {
		r.mu.Lock()
		r.hosts = append(r.hosts, strings.ToLower(untrusted(host)))
		r.mu.Unlock()
	}
}

// list is what was noted.
func (r *reached) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]string(nil), r.hosts...)
}
