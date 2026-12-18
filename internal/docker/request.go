package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/adzpm/broom/internal/core"
)

// Errors of the requests. Compare with errors.Is.
var (
	// ErrNotRunning: the socket is not there, or nobody listens on it.
	ErrNotRunning = errors.New("the Docker daemon is not running")
	// ErrNoAnswer: the daemon did not answer within its time.
	ErrNoAnswer = errors.New("the Docker daemon did not answer in time")
	// ErrNotAllowed: the request is not one of the shapes broom sends.
	ErrNotAllowed = errors.New("not a request broom sends to Docker")
	// ErrTestGuard: a test binary tried to reach a socket outside its
	// temporary folder.
	ErrTestGuard = errors.New("test binary refused to reach a socket outside the temporary directory")
	// ErrTooLong: the daemon answered with more than broom reads.
	ErrTooLong = errors.New("the Docker daemon answered with more than broom reads")
	// ErrUnreadable: the daemon answered with what broom cannot read.
	ErrUnreadable = errors.New("the Docker daemon answered with something broom cannot read")
	// ErrRefused: the daemon answered with an error status.
	ErrRefused = errors.New("the Docker daemon refused")
	// ErrVersion: the daemon does not speak the version of the API
	// broom speaks.
	ErrVersion = errors.New("the Docker daemon does not speak the version of its API broom speaks")
	// ErrOtherRecords: a prune took records the request did not name.
	// The run stops there (core.ErrStopRun).
	ErrOtherRecords = errors.New("the Docker daemon removed records the request did not name")
)

// The methods and statuses of HTTP the requests and answers have, named
// here: only system.go speaks HTTP, and only it imports net/http.
const (
	methodGet         = "GET"
	methodDelete      = "DELETE"
	methodPost        = "POST"
	statusOK          = 200
	statusBadRequest  = 400
	statusNotFound    = 404
	statusConflict    = 409
	statusServerError = 500
)

// APIVersion is the version of the Engine API broom speaks, named in
// every request but the one that asks the daemon which versions it
// speaks: the fields broom reads mean what they mean in it, whatever a
// later Docker adds or drops in its newest version. Docker 25 and
// later speak it.
const APIVersion = "1.44"

// Request is one request to the Docker Engine API over a unix socket.
type Request struct {
	// Socket is the path of the socket it goes to: named in every
	// request, never taken from the environment when it is sent.
	Socket string
	// Method is GET, DELETE or POST.
	Method string
	// Path is the path of the API, without a version: "/system/df".
	Path string
	// Version is the version of the API the request is written for,
	// APIVersion; empty only for GET /version, which every version
	// answers.
	Version string
	// Query holds the parameters of the request.
	Query url.Values
}

// Response is what the daemon answered.
type Response struct {
	Status int
	Body   []byte
}

// Runner sends one request. It returns an error only when the request
// could not be sent or answered; an answer with an error status is a
// Response.
type Runner interface {
	Send(ctx context.Context, r Request) (Response, error)
}

// curlHost is the host curl is given for a socket: the API ignores it.
const curlHost = "http://localhost"

// Argv writes the request as the curl command that sends the same
// request: what a person can read, and repeat. broom does not run
// curl; it sends this very request itself.
func (r Request) Argv() []string {
	argv := []string{"curl", "--unix-socket", r.Socket, "-X", r.Method}

	keys := make([]string, 0, len(r.Query))
	for k := range r.Query {
		keys = append(keys, k)
	}

	slices.Sort(keys)

	if len(keys) > 0 {
		argv = append(argv, "-G")
	}

	for _, k := range keys {
		for _, v := range r.Query[k] {
			argv = append(argv, "--data-urlencode", k+"="+v)
		}
	}

	return append(argv, curlHost+r.versioned())
}

// versioned is the path with its version: "/v1.44/system/df".
func (r Request) versioned() string {
	if r.Version == "" {
		return r.Path
	}

	return "/v" + r.Version + r.Path
}

// ParseArgv reads a request back from its curl form, exactly as Argv
// writes it, and refuses anything else.
func ParseArgv(argv []string) (Request, error) {
	const head = 5 // curl --unix-socket <socket> -X <method>

	if len(argv) < head+1 || argv[0] != "curl" || argv[1] != "--unix-socket" || argv[3] != "-X" {
		return Request{}, ErrNotAllowed
	}

	r := Request{Socket: argv[2], Method: argv[4]}
	rest := argv[head : len(argv)-1]

	if len(rest) > 0 {
		if rest[0] != "-G" {
			return Request{}, ErrNotAllowed
		}

		r.Query = url.Values{}

		for rest = rest[1:]; len(rest) > 0; rest = rest[2:] {
			if len(rest) < 2 || rest[0] != "--data-urlencode" {
				return Request{}, ErrNotAllowed
			}

			k, v, ok := strings.Cut(rest[1], "=")
			if !ok {
				return Request{}, ErrNotAllowed
			}

			r.Query.Add(k, v)
		}
	}

	path, ok := strings.CutPrefix(argv[len(argv)-1], curlHost)
	if !ok || !strings.HasPrefix(path, "/") {
		return Request{}, ErrNotAllowed
	}

	r.Path = path

	if m := versionedPath.FindStringSubmatch(path); m != nil {
		r.Version, r.Path = m[1], m[2]
	}

	if !slices.Equal(r.Argv(), argv) {
		return Request{}, ErrNotAllowed // not written the way broom writes it
	}

	return r, nil
}

// Forms of what goes into a request.
var (
	// imageID is a full image ID.
	imageID = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	// reference is an image reference broom names in a request: a
	// repository of lower-case letters, digits and separators, a
	// registry host with a port allowed, and a tag.
	reference = regexp.MustCompile(
		`^[a-z0-9]+(?:[._-]+[a-z0-9]+)*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)*:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	// digestReference is a reference of an image by digest, which the
	// containerd image store lists among the tags of an image pulled
	// by digest: a repository and the digest.
	digestReference = regexp.MustCompile(
		`^[a-z0-9]+(?:[._-]+[a-z0-9]+)*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)*@sha256:[0-9a-f]{64}$`)
	// recordID is the ID of a record of the build cache.
	recordID = regexp.MustCompile(`^[a-z0-9]{1,64}$`)
	// versionedPath is a path of the API with its version: "/v1.44/...".
	versionedPath = regexp.MustCompile(`^/v([0-9]+\.[0-9]+)(/.*)$`)
)

// maxReference bounds a reference: Docker's own limit is 255.
const maxReference = 255

// ValidID reports whether id is a full image ID.
func ValidID(id string) bool { return imageID.MatchString(id) }

// ValidReference reports whether ref is an image reference broom may
// put into a request: a tag, or a reference by digest. "sha256:..."
// reads as a repository and a tag, and Docker takes it for an ID: an
// ID is never named as a tag.
func ValidReference(ref string) bool {
	return len(ref) <= maxReference && !strings.HasPrefix(ref, "sha256:") &&
		(reference.MatchString(ref) || digestReference.MatchString(ref))
}

// IsDigestReference reports whether ref names an image by digest.
func IsDigestReference(ref string) bool { return digestReference.MatchString(ref) }

// ValidRecord reports whether id is the ID of a record of the build
// cache.
func ValidRecord(id string) bool { return recordID.MatchString(id) }

// Filters of the requests, as the API takes them: JSON in a parameter.
func filter(key, value string) string {
	data, err := json.Marshal(map[string][]string{key: {value}})
	if err != nil {
		return ""
	}

	return string(data)
}

// The paths of the API broom reads, and the parameter its filters go in.
const (
	pathVersion    = "/version"
	pathDf         = "/system/df"
	pathImages     = "/images/json"
	pathContainers = "/containers/json"
	paramFilters   = "filters"
)

// The requests broom sends, and nothing else.

// VersionRequest asks the daemon which versions of the API it speaks.
// It is the one request without a version: every version answers it.
func VersionRequest(socket string) Request {
	return Request{Socket: socket, Method: methodGet, Path: pathVersion}
}

// DfRequest asks what Docker keeps.
func DfRequest(socket string) Request {
	return Request{Socket: socket, Method: methodGet, Path: pathDf, Version: APIVersion}
}

// DanglingRequest lists the dangling images.
func DanglingRequest(socket string) Request {
	return Request{Socket: socket, Method: methodGet, Path: pathImages, Version: APIVersion,
		Query: url.Values{paramFilters: {filter("dangling", "true")}}}
}

// UsersRequest lists the containers, running or not, made from an
// image or from an image built on it.
func UsersRequest(socket, id string) Request {
	return Request{Socket: socket, Method: methodGet, Path: pathContainers, Version: APIVersion,
		Query: url.Values{"all": {"1"}, paramFilters: {filter("ancestor", id)}}}
}

// ImageRequest asks about one image.
func ImageRequest(socket, id string) Request {
	return Request{Socket: socket, Method: methodGet, Path: "/images/" + id + "/json", Version: APIVersion}
}

// RemoveRequest removes one image by its ID, or one reference of it (a
// tag, or a reference by digest), never forced: Docker refuses an image
// a container uses, or an image of several references named by its ID.
// And never pruning (noprune=1): on the classic image store an unforced
// removal would also take the untagged parent images nothing else uses,
// which no line names. With noprune they stay, without a child and
// without a name, and the next scan lists each as a dangling image.
func RemoveRequest(socket, ref string) Request {
	return Request{Socket: socket, Method: methodDelete, Path: "/images/" + ref, Version: APIVersion,
		Query: url.Values{"noprune": {"1"}}}
}

// MaxPruned is how many records one prune names at most: the request
// stays a few kilobytes long.
const MaxPruned = 100

// PruneRequest removes records of the build cache, named by their IDs,
// from the daemon's own builder, and no other record. The daemon keeps a
// record a build uses or an image shares, and one another record is
// built on while that one stays; it takes a whole chain of records
// named together, whatever their order (its builder prunes again until
// nothing more goes).
//
// The daemon hands the id filter to BuildKit as "id~=<value>", a
// regular expression that matches anywhere in an ID: "r1" would take
// "r10" too. So the value is the IDs as alternatives, anchored at both
// ends: "^(id1|id2)$", which matches those records and no other (an ID
// is letters and digits only, nothing a regular expression reads as
// more). Tried on Docker Desktop 29.10.1 with records made for it: one
// request naming a chain of three records, the leaf of another chain
// and 395 IDs that were not there took exactly those four records.
func PruneRequest(socket string, ids []string) Request {
	return Request{Socket: socket, Method: methodPost, Path: "/build/prune", Version: APIVersion,
		Query: url.Values{paramFilters: {filter("id", "^("+strings.Join(ids, "|")+")$")}}}
}

// PrunedIDs are the IDs of the records a prune request names, or none
// when the request is not written the way PruneRequest writes it.
func PrunedIDs(r Request) []string {
	value := firstFilter(r.Query, "id")

	inner, ok := strings.CutPrefix(value, "^(")
	if !ok {
		return nil
	}

	inner, ok = strings.CutSuffix(inner, ")$")
	if !ok {
		return nil
	}

	ids := strings.Split(inner, "|")

	for i, id := range ids {
		if !ValidRecord(id) || slices.Contains(ids[:i], id) {
			return nil
		}
	}

	if len(ids) > MaxPruned {
		return nil
	}

	return ids
}

// Allowed reports whether a request is one broom sends, exactly: the
// reads above, a removal of one image by ID or by one reference with no
// parameter (no force), and a prune of records named by their IDs, each
// in the version of the API broom speaks.
func Allowed(r Request) bool {
	if r.Socket == "" {
		return false
	}

	want, ok := shape(r)

	return ok && want.Method == r.Method && want.Path == r.Path && want.Version == r.Version &&
		equalQuery(want.Query, r.Query)
}

// shape is the request broom would build for the target r names.
func shape(r Request) (Request, bool) {
	switch r.Method {
	case methodGet:
		return shapeRead(r)
	case methodDelete:
		ref, ok := strings.CutPrefix(r.Path, "/images/")

		return RemoveRequest(r.Socket, ref), ok && (ValidID(ref) || ValidReference(ref))
	case methodPost:
		ids := PrunedIDs(r)

		return PruneRequest(r.Socket, ids), r.Path == "/build/prune" && len(ids) > 0
	default:
		return Request{}, false
	}
}

// shapeRead is shape for a request that only reads.
func shapeRead(r Request) (Request, bool) {
	switch {
	case r.Path == pathVersion:
		return VersionRequest(r.Socket), true
	case r.Path == pathDf:
		return DfRequest(r.Socket), true
	case r.Path == pathImages:
		return DanglingRequest(r.Socket), true
	case r.Path == pathContainers:
		id := firstFilter(r.Query, "ancestor")

		return UsersRequest(r.Socket, id), ValidID(id)
	case strings.HasPrefix(r.Path, "/images/") && strings.HasSuffix(r.Path, "/json"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.Path, "/images/"), "/json")

		return ImageRequest(r.Socket, id), ValidID(id)
	default:
		return Request{}, false
	}
}

// firstFilter is the one value of a filter of a request, or "".
func firstFilter(q url.Values, key string) string {
	var filters map[string][]string

	if len(q[paramFilters]) != 1 || json.Unmarshal([]byte(q.Get(paramFilters)), &filters) != nil ||
		len(filters) != 1 || len(filters[key]) != 1 {
		return ""
	}

	return filters[key][0]
}

func equalQuery(a, b url.Values) bool {
	if len(a) != len(b) {
		return false
	}

	for k, v := range a {
		if !slices.Equal(v, b[k]) {
			return false
		}
	}

	return true
}

// Command names a request for the log: what it does.
func Command(r Request) string {
	switch r.Method {
	case methodDelete:
		return "image rm"
	case methodPost:
		return "build prune"
	default:
		return "read"
	}
}

// Limits of what broom reads from the daemon.
const (
	maxItems  = 100_000
	maxName   = 512
	maxDetail = 200
	maxBody   = 32 << 20
)

// name is a name from the daemon made fit to keep and show: bounded
// and on one line.
func name(text string) string {
	return core.OneLine(bound(text, maxName))
}

// detail is a little of what the daemon said, on one line and bounded.
func detail(text string) string {
	return core.OneLine(bound(strings.Join(strings.Fields(text), " "), maxDetail))
}

// bound cuts text to at most n bytes, at a character.
func bound(text string, n int) string {
	if len(text) <= n {
		return text
	}

	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}

	return text[:n] + "…"
}

// refused is the error of an answer with an error status: the status
// and a little of the daemon's message.
func refused(resp Response) error {
	var msg struct {
		Message string `json:"message"`
	}

	text := string(resp.Body)
	if json.Unmarshal(resp.Body, &msg) == nil && msg.Message != "" {
		text = msg.Message
	}

	return fmt.Errorf("%w with status %d: %s", ErrRefused, resp.Status, detail(text))
}
