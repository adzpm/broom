package docker

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The test against a real daemon runs only where the workflow asks for
// it: on a hosted runner, whose daemon nobody else uses. Everything it
// builds is named with its own prefix, and it removes only those.
const (
	daemonTestEnv    = "BROOM_DAEMON_TEST"
	daemonTestValue  = "hosted-runner"
	daemonTestPrefix = "broom-daemon-test/"
	daemonSocket     = "/var/run/docker.sock"
	// daemonSlack is how far the size broom shows may be from what the
	// daemon's disk usage says went. Counting the layers of the image it
	// is built on, as the listing does, is megabytes off.
	daemonSlack = 64 << 10
)

// On a real daemon an image built on another goes alone: its parent
// stays and is listed as dangling once nothing is built on it. At each
// level, the size broom shows (and reports as freed: the daemon does
// not say what a removal frees) is what the daemon's disk usage says
// went, on the classic store.
func TestOnADaemonAnImageGoesAloneAndIsSizedAsWhatGoes(t *testing.T) {
	if !daemonTestAsked(os.Getenv) {
		t.Skipf("only on a GitHub-hosted Linux runner, where the workflow sets %s=%s", daemonTestEnv,
			daemonTestValue)
	}

	// Asked for, the test does not go quiet: no docker, or no daemon,
	// fails it.
	cli, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal("asked for, but there is no docker command")
	}

	// System sends only to a socket in the temporary directory from a
	// test: one there passes the requests on to the daemon.
	socket := relay(t, daemonSocket)
	c := New(System{}, socket)
	ctx := t.Context()

	err = c.speaks(ctx)
	if err != nil {
		t.Fatalf("asked for, but no daemon answers at %s: %v", daemonSocket, err)
	}

	// Sizes are what goes on the classic store, the runner's own. On the
	// containerd store an image's size counts its layer compressed while
	// its unpacked copy goes too, and the disk usage the daemon reports
	// counts only the latter: there the sizes are shown, not checked.
	classic := !strings.Contains(runDocker(t, cli, nil, "info", "--format", "{{json .DriverStatus}}"),
		"io.containerd.snapshotter")

	chain := buildChain(t, cli)

	for level, id := range slices.Backward(chain) {
		inv, err := c.Inventory(ctx)
		require.NoError(t, err)

		img, ok := imageIn(inv, id)
		require.True(t, ok, "level %d is listed", level+1)

		if level < len(chain)-1 {
			assert.True(t, img.Dangling, "level %d is listed as dangling once the one built on it went", level+1)
		}

		if level > 0 {
			assert.Equal(t, chain[level-1], img.Parent, "level %d names the one it is built on", level+1)
			assert.False(t, img.Unsized, "the size of level %d's parent is read", level+1)
		}

		before := layersSize(ctx, t, c)
		ran, err := c.Run(ctx, RemoveRequest(socket, img.ID).Argv())
		require.NoError(t, err)
		require.Equal(t, 1, ran.Went)

		freed := img.Size
		if ran.Reported {
			freed = ran.Freed
		}

		went := before - layersSize(ctx, t, c)
		t.Logf("level %d: shown %d bytes, reported freed %d, the daemon's disk usage says %d went",
			level+1, img.Size, freed, went)

		if classic {
			assert.InDelta(t, went, img.Size, daemonSlack, "level %d: shown and what went", level+1)
			assert.InDelta(t, went, freed, daemonSlack, "level %d: reported freed and what went", level+1)
		}

		if level > 0 {
			_, err = c.look(ctx, chain[level-1])
			assert.NoError(t, err, "the removal of level %d left the one it is built on", level+1)
		}
	}
}

// daemonTestAsked reports whether the workflow asked for the test
// against a daemon, on the runner it is meant for: the variable only
// the workflow sets, and a GitHub-hosted Linux runner, as GitHub names
// it. A tool that runs workflows elsewhere sets GITHUB_ACTIONS and may
// hand on a daemon of its machine, but it is no hosted runner.
func daemonTestAsked(getenv func(string) string) bool {
	return getenv(daemonTestEnv) == daemonTestValue && getenv("GITHUB_ACTIONS") == "true" &&
		getenv("RUNNER_ENVIRONMENT") == "github-hosted" && getenv("RUNNER_OS") == "Linux"
}

// The test against a daemon is asked for by all four variables, and by
// nothing less.
func TestTheDaemonTestIsAskedForOnAHostedLinuxRunnerOnly(t *testing.T) {
	all := map[string]string{
		daemonTestEnv: daemonTestValue, "GITHUB_ACTIONS": "true",
		"RUNNER_ENVIRONMENT": "github-hosted", "RUNNER_OS": "Linux",
	}

	assert.True(t, daemonTestAsked(func(k string) string { return all[k] }))

	for key := range all {
		for _, value := range []string{"", "self-hosted", "macOS", "false", "yes"} {
			env := maps.Clone(all)
			env[key] = value
			assert.False(t, daemonTestAsked(func(k string) string { return env[k] }), "%s=%q", key, value)
		}
	}
}

// buildChain builds three images, each on the one before, with the
// legacy builder (which records the parent) and files of 1, 2 and 3 MB
// of random bytes, so that a size that counts the levels below is
// megabytes off. Each is built under a name of the test's prefix;
// then the two below lose their names, as the intermediate images of a
// build have none. Their IDs, bottom first. Whatever of them is left at
// the end is named again and removed by that name.
func buildChain(t *testing.T, cli string) []string {
	t.Helper()

	const levels = 3

	names := make([]string, levels)
	chain := make([]string, levels)

	t.Cleanup(func() { removeOwn(t, cli, names, chain) })

	dir := t.TempDir()

	for i := range levels {
		names[i] = daemonTestPrefix + "level-" + strconv.Itoa(i+1) + ":test"

		data := make([]byte, (i+1)*1_000_000)
		_, _ = rand.Read(data)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "level.bin"), data, 0o600))

		from := "scratch"
		if i > 0 {
			from = names[i-1]
		}

		dockerfile := "FROM " + from + "\nCOPY level.bin /level-" + strconv.Itoa(i+1) + ".bin\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(dockerfile), 0o600))

		runDocker(t, cli, []string{"DOCKER_BUILDKIT=0"}, "build", "-q", "-t", names[i], dir)
		chain[i] = strings.TrimSpace(runDocker(t, cli, nil, "image", "inspect", "-f", "{{.Id}}", names[i]))
		require.True(t, ValidID(chain[i]), "the ID of %s: %q", names[i], chain[i])
	}

	for _, below := range names[:levels-1] {
		runDocker(t, cli, nil, "image", "rm", "--no-prune", below)
	}

	return chain
}

// removeOwn removes what is left of the chain, each image by the name
// the test gave it (given again to an image that lost it), never
// pruning: the top first, as an image another is built on cannot go.
func removeOwn(t *testing.T, cli string, names, chain []string) {
	t.Helper()

	ctx := context.Background() // the test's own is done by now

	for i, id := range slices.Backward(chain) {
		if id == "" || exec.CommandContext(ctx, cli, "image", "inspect", id).Run() != nil {
			continue
		}

		_ = exec.CommandContext(ctx, cli, "image", "tag", id, names[i]).Run()

		out, err := exec.CommandContext(ctx, cli, "image", "rm", "--no-prune", names[i]).CombinedOutput()
		if err != nil {
			t.Errorf("removing %s: %v: %s", names[i], err, out)
		}
	}
}

// runDocker runs the docker command and gives its output.
func runDocker(t *testing.T, cli string, env []string, args ...string) string {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), cli, args...)

	cmd.Env = append(os.Environ(), env...)

	out, err := cmd.Output()
	if err != nil {
		var stderr []byte
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			stderr = exitErr.Stderr
		}

		require.NoError(t, err, "docker %s: %s", strings.Join(args, " "), stderr)
	}

	return string(out)
}

// imageIn finds an image of an inventory by its ID.
func imageIn(inv Inventory, id string) (Image, bool) {
	for _, img := range inv.Images {
		if img.ID == id {
			return img, true
		}
	}

	return Image{}, false
}

// layersSize is what the daemon's disk usage says its layers take.
func layersSize(ctx context.Context, t *testing.T, c *Client) int64 {
	t.Helper()

	var df struct {
		LayersSize int64 `json:"LayersSize"` //nolint:tagliatelle // the name the API gives
	}

	require.NoError(t, c.get(ctx, DfRequest(c.socket), &df))

	return df.LayersSize
}

// relay listens on a socket in the test's temporary directory and
// passes each connection on to the socket of the daemon.
func relay(t *testing.T, to string) string {
	t.Helper()

	socket := filepath.Join(t.TempDir(), "d.sock")

	var lc net.ListenConfig

	ln, err := lc.Listen(t.Context(), "unix", socket)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}

			go pass(in, to)
		}
	}()

	return socket
}

// pass copies one connection to the daemon and back.
func pass(in net.Conn, to string) {
	defer func() { _ = in.Close() }()

	var d net.Dialer

	out, err := d.DialContext(context.Background(), "unix", to)
	if err != nil {
		return
	}

	defer func() { _ = out.Close() }()

	go func() { _, _ = io.Copy(out, in) }()

	_, _ = io.Copy(in, out)
}
