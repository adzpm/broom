package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Time limits of one request. Reading takes seconds even with many
// images; removing an image or a record of the build cache, a little
// more.
const (
	readTimeout   = 60 * time.Second
	changeTimeout = 5 * time.Minute
)

// System sends requests to a daemon of this Mac over its unix socket.
// It sends the requests Allowed takes and nothing else, to a socket
// CheckSocket accepts and nowhere else; inside a test binary only to a
// socket in the temporary directory.
type System struct{}

// Send sends one request.
func (System) Send(ctx context.Context, r Request) (Response, error) {
	if !Allowed(r) {
		return Response{}, ErrNotAllowed
	}

	if testing.Testing() && !inTemp(r.Socket) {
		return Response{}, ErrTestGuard
	}

	err := CheckSocket(r.Socket)
	if err != nil {
		return Response{}, err
	}

	limit := readTimeout
	if r.Method != http.MethodGet {
		limit = changeTimeout
	}

	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	return send(ctx, r)
}

// send speaks HTTP over the socket the request names, and over nothing
// else: the transport dials that path, whatever the URL says.
func send(ctx context.Context, r Request) (Response, error) {
	socket := r.Socket

	var refused error // why the connection was not used, said as it is

	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer

				conn, err := d.DialContext(ctx, "unix", socket)
				if err != nil {
					return nil, err
				}

				// The check of the socket and the dial are two looks at
				// a path; who answers on the connection is the one that
				// counts: the daemon of root, or of the user.
				err = checkPeer(conn)
				if err != nil {
					_ = conn.Close()
					refused = err

					return nil, err
				}

				return conn, nil
			},
			DisableKeepAlives: true,
			Proxy:             nil,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	u := url.URL{Scheme: "http", Host: "docker", Path: r.versioned(), RawQuery: r.Query.Encode()}

	req, err := http.NewRequestWithContext(ctx, r.Method, u.String(), nil)
	if err != nil {
		return Response{}, fmt.Errorf("%w: %w", ErrNotAllowed, err)
	}

	resp, err := client.Do(req)

	switch {
	case refused != nil:
		return Response{}, refused
	case err != nil:
		return Response{}, sendError(ctx, err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))

	switch {
	case err != nil:
		return Response{}, sendError(ctx, err)
	case len(body) > maxBody:
		return Response{}, ErrTooLong
	}

	return Response{Status: resp.StatusCode, Body: body}, nil
}

// peerOf asks the kernel who answers on a connection; tests make it say
// that another user does.
var peerOf = peerUser //nolint:gochecknoglobals // the seam of the peer check

// checkPeer makes sure that the process at the other end of a
// connection runs as root or as the user.
func checkPeer(conn net.Conn) error {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return fmt.Errorf("%w: not a unix socket", ErrUnsafeSocket)
	}

	raw, err := uc.SyscallConn()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnsafeSocket, err)
	}

	var (
		uid     int
		peerErr error
	)

	err = raw.Control(func(fd uintptr) { uid, peerErr = peerOf(fd) })

	switch {
	case err != nil:
		return fmt.Errorf("%w: %w", ErrUnsafeSocket, err)
	case peerErr != nil:
		return fmt.Errorf("%w: who answers on it cannot be told: %w", ErrUnsafeSocket, peerErr)
	case uid != 0 && uid != os.Getuid():
		return fmt.Errorf("%w: another user answers on it", ErrUnsafeSocket)
	}

	return nil
}

// sendError words why a request got no answer: nobody listens, no
// answer in time, or something else.
func sendError(ctx context.Context, err error) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return ErrNoAnswer
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.ENOENT):
		return fmt.Errorf("%w: %w", ErrNotRunning, err)
	default:
		return fmt.Errorf("%w: %s", ErrUnreadable, detail(err.Error()))
	}
}

// inTemp reports whether a socket lies in the temporary directory,
// where the tests put theirs.
func inTemp(socket string) bool {
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return false
	}

	dir, err := filepath.EvalSymlinks(filepath.Dir(socket))

	return err == nil && strings.HasPrefix(dir+string(filepath.Separator), tmp+string(filepath.Separator))
}
