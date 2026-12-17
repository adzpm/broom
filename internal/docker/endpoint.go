// Package docker is the one place in broom that speaks to a Docker
// daemon. It reads what Docker keeps (images, containers, volumes,
// build cache) and removes two kinds of it: images, one tag or one ID
// at a time, and records of the build cache, one ID at a time.
//
// broom does not run the docker command line. It finds the endpoint
// docker would use the way docker does (DOCKER_HOST, DOCKER_CONTEXT,
// DOCKER_CONFIG and the current context), without connecting
// anywhere, and goes on only when that endpoint is a unix socket of
// this Mac. It then sends the Docker Engine API's requests over that
// socket itself: no PATH, no plugin, no ssh, no credential helper, no
// builder but the daemon's own. Every request names the socket it goes
// to, and is shown as the curl command that sends the same request.
//
// What the daemon answers is read as untrusted: bounded, decoded field
// by field, and every identifier checked against its form before it
// goes into another request.
package docker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/plist"
)

// Errors of the endpoint. Compare with errors.Is.
var (
	// ErrElsewhere: Docker here is set to use a daemon that is not
	// reached through a unix socket of this Mac.
	ErrElsewhere = errors.New("Docker is set to use another machine") //nolint:staticcheck // Docker is a name
	// ErrConfig: Docker's configuration could not be read, or names a
	// context that is not there.
	ErrConfig = errors.New("Docker's configuration could not be read") //nolint:staticcheck // Docker is a name
	// ErrNotInstalled: there is no Docker configuration and no socket
	// where Docker's own would be.
	ErrNotInstalled = errors.New("docker is not installed")
	// ErrUnsafeSocket: the socket, or a folder on the way to it, may be
	// changed by another user, or another user answers on it.
	ErrUnsafeSocket = errors.New("broom does not use this socket")
)

// Endpoint is where docker would send its requests.
type Endpoint struct {
	// Host is the endpoint as configured: "unix:///var/run/docker.sock",
	// "ssh://deploy@server", "tcp://10.0.0.5:2376".
	Host string
	// Socket is the path of the socket, for a unix socket.
	Socket string
}

// defaultSocket is the socket of the context "default" when DOCKER_HOST
// is not set; tests point it elsewhere.
var defaultSocket = "/var/run/docker.sock" //nolint:gochecknoglobals // the one default

// exists reports whether something is at a path, link or not.
func exists(path string) bool {
	_, err := os.Lstat(path)

	return err == nil
}

// maxConfig bounds a configuration file of docker that broom reads.
const maxConfig = 1 << 20

// Resolve finds the endpoint docker would use, as docker does it:
// DOCKER_HOST, then DOCKER_CONTEXT, then the current context of
// config.json (in DOCKER_CONFIG, or .docker in the home folder), then
// the default socket. It reads files and connects to nothing.
func Resolve(home string, getenv func(string) string) (Endpoint, error) {
	if host := getenv("DOCKER_HOST"); host != "" {
		return endpoint(host)
	}

	dir := getenv("DOCKER_CONFIG")
	if dir == "" {
		dir = filepath.Join(home, ".docker")
	}

	name := getenv("DOCKER_CONTEXT")
	if name == "" {
		current, err := currentContext(dir)
		if err != nil {
			return Endpoint{}, err
		}

		name = current
	}

	if name == "" || name == "default" {
		// No word of Docker anywhere, and no socket where Docker's own
		// would be: Docker is not installed.
		if getenv("DOCKER_CONTEXT") == "" && getenv("DOCKER_CONFIG") == "" && !exists(dir) &&
			!exists(defaultSocket) {
			return Endpoint{}, ErrNotInstalled
		}

		return endpoint("unix://" + defaultSocket)
	}

	host, err := contextHost(dir, name)
	if err != nil {
		return Endpoint{}, err
	}

	return endpoint(host)
}

// currentContext reads the current context of config.json; empty when
// there is no such file or it names none.
func currentContext(dir string) (string, error) {
	data, err := plist.ReadFollowing(filepath.Join(dir, "config.json"), maxConfig)

	switch {
	case errors.Is(err, os.ErrNotExist):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("%w: %s cannot be read", ErrConfig, quoted(filepath.Join(dir, "config.json")))
	}

	var config struct {
		CurrentContext string `json:"currentContext"` //nolint:tagliatelle // Docker's name
	}

	err = json.Unmarshal(data, &config)
	if err != nil {
		return "", fmt.Errorf("%w: %s is not what Docker writes", ErrConfig, quoted(filepath.Join(dir, "config.json")))
	}

	return config.CurrentContext, nil
}

// contextHost reads the docker endpoint of a named context from its
// meta.json, where docker keeps it: contexts/meta/<sha256 of the name>.
func contextHost(dir, name string) (string, error) {
	sum := sha256.Sum256([]byte(name))
	path := filepath.Join(dir, "contexts", "meta", hex.EncodeToString(sum[:]), "meta.json")

	data, err := plist.ReadFollowing(path, maxConfig)

	switch {
	case errors.Is(err, os.ErrNotExist):
		return "", fmt.Errorf("%w: there is no context %s", ErrConfig, quoted(name))
	case err != nil:
		return "", fmt.Errorf("%w: the context %s cannot be read", ErrConfig, quoted(name))
	}

	var meta struct {
		Endpoints struct {
			Docker struct {
				Host string `json:"Host"` //nolint:tagliatelle // the name docker writes
			} `json:"docker"`
		} `json:"Endpoints"` //nolint:tagliatelle // the name docker writes
	}

	err = json.Unmarshal(data, &meta)
	if err != nil || meta.Endpoints.Docker.Host == "" {
		return "", fmt.Errorf("%w: the context %s names no endpoint", ErrConfig, quoted(name))
	}

	return meta.Endpoints.Docker.Host, nil
}

// endpoint takes a host apart: a unix socket of this Mac, or anything
// else, which broom does not use.
func endpoint(host string) (Endpoint, error) {
	ep := Endpoint{Host: bound(host, maxName)}

	u, err := url.Parse(host)
	if err != nil || u.Scheme != "unix" || u.Host != "" || !filepath.IsAbs(u.Path) {
		return ep, fmt.Errorf("%w: %s", ErrElsewhere, quoted(ep.Host))
	}

	ep.Socket = filepath.Clean(u.Path)

	return ep, nil
}

// CheckSocket makes sure that a path is a socket of this Mac: what it
// leads to (links followed, as docker follows them) is a socket on a
// volume of this Mac, not a network one, owned by the system or by the
// user. It connects to nothing.
func CheckSocket(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return fmt.Errorf("%w: %s is not an absolute path", ErrElsewhere, quoted(path))
	}

	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrNotRunning, quoted(path)) // nothing there: no daemon
	}

	var st unix.Stat_t

	err = unix.Lstat(target, &st)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrNotRunning, quoted(path))
	}

	if st.Mode&syscall.S_IFMT != syscall.S_IFSOCK {
		return fmt.Errorf("%w: %s is not a socket", ErrElsewhere, quoted(path))
	}

	if st.Uid != 0 && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%w: %s belongs to another user", ErrElsewhere, quoted(path))
	}

	if !localVolume(target) {
		return fmt.Errorf("%w: %s is not on a volume of this Mac", ErrElsewhere, quoted(path))
	}

	// The folders on the way, to the link and to what it leads to: one
	// another user may change could hold another socket under the same
	// name by the time it is dialed. The dial then asks who answers.
	err = safeFolders(filepath.Dir(target))
	if err != nil {
		return err
	}

	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return fmt.Errorf("%w: %s", ErrNotRunning, quoted(path))
	}

	return safeFolders(dir)
}

// Groups whose members are system accounts only, which may write to a
// folder on the way to a socket: /private/var/run, behind
// /var/run/docker.sock, belongs to root and the group daemon, and the
// group may write to it.
const (
	groupWheel  = 0
	groupDaemon = 1
)

// safeFolders makes sure that no other user may change a folder from
// dir up to the root: each belongs to root or to the user, others may
// not write to it, and its group may only when it is a group of system
// accounts, unless the folder keeps each entry to its owner (the sticky
// bit, as /tmp has). dir is a path without links, as EvalSymlinks
// gives it.
func safeFolders(dir string) error {
	for {
		var st unix.Stat_t

		err := unix.Lstat(dir, &st)
		if err != nil {
			return fmt.Errorf("%w: %s", ErrNotRunning, quoted(dir))
		}

		sticky := st.Mode&syscall.S_ISVTX != 0
		othersWrite := st.Mode&syscall.S_IWOTH != 0
		groupWrite := st.Mode&syscall.S_IWGRP != 0 && st.Gid != groupWheel && st.Gid != groupDaemon

		switch {
		case st.Mode&syscall.S_IFMT != syscall.S_IFDIR:
			return fmt.Errorf("%w: %s is not a folder", ErrUnsafeSocket, quoted(dir))
		case st.Uid != 0 && int(st.Uid) != os.Getuid():
			return fmt.Errorf("%w: %s belongs to another user", ErrUnsafeSocket, quoted(dir))
		case (othersWrite || groupWrite) && !sticky:
			return fmt.Errorf("%w: other users may change %s", ErrUnsafeSocket, quoted(dir))
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}

		dir = parent
	}
}

// Reason is why an error of this package happened, without the words
// that name its kind: "there is no context “x”", for a message that
// says the kind in its own words.
func Reason(err error) string {
	for _, kind := range []error{ErrConfig, ErrUnsafeSocket, ErrElsewhere, ErrNotRunning, ErrVersion} {
		if errors.Is(err, kind) {
			return strings.TrimPrefix(err.Error(), kind.Error()+": ")
		}
	}

	return err.Error()
}

// quoted writes a name from docker's configuration as it can stand in
// a message: on one line, bounded.
func quoted(text string) string {
	return name(strings.TrimSpace(text))
}
