package junk

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/docker"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/simctl"
)

// elsewhere answers as simctl does on a Mac whose device set is not the
// folder below the home broom was given (HOME points at a copy of a
// home, say): simctl prints where each device's data really is
// ("dataPath"), and "simctl delete" deletes the data there.
type elsewhere struct {
	*simctl.Sim

	set string
}

func (r elsewhere) Run(ctx context.Context, argv []string) (simctl.Output, error) {
	if len(argv) == 4 && argv[2] == "delete" {
		// What CoreSimulator does: the device's data goes, for good.
		_ = os.RemoveAll(filepath.Join(r.set, argv[3]))
	}

	out, err := r.Sim.Run(ctx, argv)
	if err != nil || !slices.Equal(argv, []string{"xcrun", "simctl", "list", "--json", "devices"}) {
		return out, err
	}

	var listing struct {
		Devices map[string][]map[string]any `json:"devices"`
	}

	if json.Unmarshal([]byte(out.Stdout), &listing) != nil {
		return out, nil //nolint:nilerr // an answer it cannot read goes on as it is
	}

	for _, devices := range listing.Devices {
		for _, d := range devices {
			d["dataPath"] = filepath.Join(r.set, d["udid"].(string), "data") //nolint:forcetypeassert // a test
		}
	}

	data, err := json.Marshal(listing)
	if err != nil {
		return out, err
	}

	out.Stdout = string(data)

	return out, nil
}

// simctl delete deletes a device's data when the data is in place. The
// folder broom moved must therefore be the folder simctl means by that
// UDID, and simctl says which that is. Shown on a real Mac with a device
// made for it: HOME=<copy of a home> broom clean --path <copy>/Library/
// Developer/CoreSimulator/Devices/<UDID> moved the copy to the Trash and
// then "xcrun simctl delete <UDID>" deleted the device's real data.
func TestSimctlIsNeverToldToDeleteADeviceWhoseDataIsElsewhere(t *testing.T) {
	e, sim := machinesWithSim(t, docker.Missing())

	// Where CoreSimulator really keeps the device, with data in it.
	set := filepath.Join(t.TempDir(), "Devices")
	data := filepath.Join(set, devPhone, "data", "app-data")
	require.NoError(t, os.MkdirAll(filepath.Dir(data), 0o700))
	require.NoError(t, os.WriteFile(data, []byte("the only copy"), 0o600))

	simctlFor = func(env.Env) simctl.Runner { return elsewhere{Sim: sim, set: set} }

	device := e.HomePath(filepath.FromSlash(devicesDir), devPhone)

	var items []safedelete.Item

	for _, f := range run(t, e, config.Config{}) {
		if f.Path == device && f.Stays == "" {
			items = itemsOf(e, []core.Finding{f})
		}
	}

	// Not listing the device at all is as good an answer.
	if len(items) > 0 {
		_, err := safedelete.New(e).Execute(context.Background(), items, nil)
		require.NoError(t, err)
	}

	assert.FileExists(t, data, "simctl delete ran while the device's data was in place, and deleted it")
	assert.Empty(t, changes(sim.Calls()), "simctl was told to delete a device whose data broom did not move")
}

// The user is shown one line, "Build cache", with the size of the
// records the scan summed. "docker builder prune --force" takes whatever
// can be pruned when it runs: a record that came after the confirmation
// goes too, unseen.
func TestThePruneTakesNoRecordTheUserDidNotSee(t *testing.T) {
	d := docker.NewSim(dockerState())
	e, _ := machinesWithSim(t, d)

	cache := byPath(t, run(t, e, config.Config{}), dockerCache)
	require.Equal(t, int64(2_100_000_000), cache.Size)

	// A build finishes between the confirmation and the command.
	d.Update(func(st *docker.SimState) {
		st.Cache = append(st.Cache, docker.SimCache{ID: "later", Type: "regular", Size: 9_000_000_000})
	})

	results, err := safedelete.New(e).Execute(context.Background(), itemsOf(e, []core.Finding{cache}), nil)
	require.NoError(t, err)
	require.Equal(t, safedelete.OutcomeRemoved, results[0].Outcome)

	left := make([]string, 0, len(d.State().Cache))
	for _, r := range d.State().Cache {
		left = append(left, r.ID)
	}

	assert.Contains(t, left, "later", "a record the user never saw was pruned (9 GB, reported as 2.1 GB)")
	assert.Equal(t, int64(2_100_000_000), results[0].Freed)
}

// digests answers "GET /images/{id}/json" as a daemon with the
// containerd image store does for an image that has a tag and was also
// pulled by digest: the digest reference stands among RepoTags.
type digests struct{ *docker.Sim }

func (r digests) Send(ctx context.Context, req docker.Request) (docker.Response, error) {
	resp, err := r.Sim.Send(ctx, req)
	if err == nil && req.Method == http.MethodGet && strings.HasSuffix(req.Path, "/json") &&
		strings.HasPrefix(req.Path, "/images/sha256:") && resp.Status == http.StatusOK {
		resp.Body = []byte(`{"RepoTags":["node:20-alpine","node@sha256:` + imgTagged[len("sha256:"):] + `"]}`)
	}

	return resp, err
}

// Seen on Docker 29.10.1 (containerd image store): docker pull
// hello-world@sha256:..., docker tag ... broom-review:one, and broom
// answers "the tags of this image changed since the scan" for an image
// nobody touched.
func TestAnImageAlsoPulledByDigestIsNotCalledRetagged(t *testing.T) {
	d := docker.NewSim(dockerState())
	e, _ := machinesWithSim(t, d)

	dockerFor = func(env.Env) (docker.Runner, docker.Endpoint, error) {
		ep, err := d.Endpoint()

		return digests{d}, ep, err
	}

	image := byPath(t, run(t, e, config.Config{}), dockerImage+imgTagged)

	require.NoError(t, safedelete.New(e).Plan(itemsOf(e, []core.Finding{image}))[0].Err)
}
