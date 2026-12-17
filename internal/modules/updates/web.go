package updates

// The one place of broom that goes online (TestOnlyOneFileGoesOnline
// holds it to that). It asks for one document at a time, over HTTPS
// only, and sends nothing but what the request needs: a generic user
// agent, no cookies, no referrer, no identifier of the user or the Mac.
// Certificates are verified as Go verifies them, and the proxy is the
// one the environment names (HTTPS_PROXY, NO_PROXY), as Go's client
// takes it by default.

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
)

// userAgent says what asks, and nothing about who.
const userAgent = "broom"

// maxHeaders bounds the headers of an answer.
const maxHeaders = 64 << 10

// web is the real way online.
type web struct {
	client *http.Client
}

func newWeb() *web {
	transport := http.DefaultTransport.(*http.Transport).Clone() //nolint:forcetypeassert // the standard library's own
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	transport.MaxResponseHeaderBytes = maxHeaders
	transport.ResponseHeaderTimeout = perRequest

	return &web{client: &http.Client{
		Transport: transport,
		Timeout:   perRequest,
		// No cookie jar: nothing a server sets is sent back.
		Jar:           nil,
		CheckRedirect: redirect,
	}}
}

// redirect follows a redirect only to HTTPS, only a few times, and
// without the referrer Go's client would add.
func redirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return ErrRedirects
	}

	if req.URL.Scheme != "https" {
		return ErrRedirectHTTP
	}

	req.Header.Del("Referer")

	return nil
}

// Fetch asks for one document.
func (w *web) Fetch(ctx context.Context, address string, limit int64) ([]byte, error) {
	// A test never goes online, whatever environment it builds.
	if testing.Testing() {
		return nil, ErrTestGuard
	}

	if _, err := secure(address); err != nil {
		return nil, err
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

	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, ErrRedirects):
		return ErrRedirects
	case errors.Is(err, ErrRedirectHTTP):
		return ErrRedirectHTTP
	case errors.As(err, &netErr) && netErr.Timeout():
		return ErrTimeout
	default:
		if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
			return ErrCertificate
		}

		return ErrUnreachable
	}
}

// ErrCertificate is a server whose certificate could not be verified.
var ErrCertificate = errors.New("the server's certificate could not be verified")
