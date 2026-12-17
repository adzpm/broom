package updates

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
)

// Fetcher gets one document over HTTPS. It is the module's only way
// online: the real one (web.go) on the real machine, a stand-in in a
// sandbox and in tests, which never go online.
type Fetcher interface {
	// Fetch returns the body of a successful answer, at most limit
	// bytes of it; a larger one is an error, not cut short.
	Fetch(ctx context.Context, address string, limit int64) ([]byte, error)
}

// Why a fetch failed, in English, as data: the interface translates
// these when it shows them.
var (
	ErrInsecure     = errors.New("insecure feed, not checked")
	ErrBadAddress   = errors.New("the address is not one broom asks")
	ErrTooLarge     = errors.New("the answer is larger than broom reads")
	ErrStatus       = errors.New("the server did not answer with the document")
	ErrRedirects    = errors.New("the server sent it on too many times")
	ErrRedirectHTTP = errors.New("the server sent it on to an address without HTTPS")
	ErrUnreachable  = errors.New("the server could not be reached")
	ErrTimeout      = errors.New("the server did not answer in time")
	ErrTestGuard    = errors.New("a test does not go online")
)

// Limits of a check.
const (
	// parallel is how many requests run at a time.
	parallel = 4
	// perRequest bounds one request, its answer included.
	perRequest = 15 * time.Second
	// wholeCheck bounds the whole check.
	wholeCheck = 60 * time.Second
	// maxRedirects is how many times a request follows a redirect.
	maxRedirects = 3
	// maxFeed bounds an appcast.
	maxFeed = 4 << 20
	// maxAddress bounds an address taken from an Info.plist.
	maxAddress = 2048
)

// secure checks an address before it is asked: HTTPS, a host, nothing
// that names a user. It returns the host.
func secure(address string) (string, error) {
	if len(address) > maxAddress || strings.ContainsAny(address, " \t\r\n") {
		return "", ErrBadAddress
	}

	u, err := url.Parse(address)
	if err != nil || u.Host == "" || u.User != nil || u.Opaque != "" {
		return "", ErrBadAddress
	}

	switch strings.ToLower(u.Scheme) {
	case "https":
		return strings.ToLower(u.Hostname()), nil
	case "http":
		return strings.ToLower(u.Hostname()), ErrInsecure
	default:
		return "", ErrBadAddress
	}
}

// sandboxFile is what a sandbox says about the world outside it:
// <sandbox>/updates.json. The answers stand in for the servers, so
// that a sandbox shows a check without going online, and the same
// sandbox gives the same answers on every Mac.
type sandboxFile struct {
	// Machine is the Mac the sandbox stands for.
	Machine struct {
		System string `json:"macos"`
		Arch   string `json:"arch"`
	} `json:"machine"`
	// Country is the App Store's country.
	Country string `json:"country"`
	// Answers are by address: a file below the sandbox to answer with,
	// or an error to fail with.
	Answers map[string]struct {
		File  string `json:"file"`
		Error string `json:"error"`
	} `json:"answers"`

	root string
}

// sandboxName is the file of a sandbox that stands for the servers.
const sandboxName = "updates.json"

// readSandbox reads what a sandbox says. It returns nil on the real
// machine; a sandbox without the file answers nothing.
func readSandbox(e env.Env) *sandboxFile {
	if !e.Sandboxed && e.Root == "/" {
		return nil
	}

	f := &sandboxFile{root: e.Root}

	data, err := plist.ReadRegular(filepath.Join(e.Root, sandboxName), maxFeed)
	if err == nil {
		_ = json.Unmarshal(data, f)
	}

	return f
}

// Fetch answers from the sandbox's file.
func (f *sandboxFile) Fetch(ctx context.Context, address string, limit int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if _, err := secure(address); err != nil {
		return nil, err
	}

	answer, ok := f.Answers[address]
	if !ok {
		return nil, ErrUnreachable
	}

	if answer.Error != "" {
		return nil, sandboxError(answer.Error)
	}

	path := filepath.Join(f.root, filepath.FromSlash(answer.File))
	if !strings.HasPrefix(path, f.root+string(filepath.Separator)) {
		return nil, ErrUnreachable
	}

	data, err := plist.ReadRegular(path, limit)
	if errors.Is(err, plist.ErrTooLarge) {
		return nil, ErrTooLarge
	}

	if err != nil {
		return nil, ErrUnreachable
	}

	return data, nil
}

// sandboxError is the error a sandbox names by a word.
func sandboxError(word string) error {
	switch word {
	case "timeout":
		return ErrTimeout
	case "status":
		return ErrStatus
	case "certificate":
		return ErrCertificate
	case "redirects":
		return ErrRedirects
	default:
		return ErrUnreachable
	}
}

// fetcherFor is the way online for an environment: the web on the real
// machine, the sandbox's answers anywhere else.
func fetcherFor(e env.Env) Fetcher {
	if f := readSandbox(e); f != nil {
		return f
	}

	return newWeb()
}
