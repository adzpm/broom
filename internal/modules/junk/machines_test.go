package junk

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/history"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/simctl"
)

// machines are the rules whose entries Docker and the device set on
// disk list, with their disposal: they are not found by a pattern.
var machines = map[string]core.Disposal{
	ruleDockerCache:      core.DisposalCommand,
	ruleDockerDangling:   core.DisposalCommand,
	ruleDockerImages:     core.DisposalCommand,
	ruleDockerContainers: core.DisposalNone,
	ruleDockerVolumes:    core.DisposalNone,
	ruleSimUnavailable:   core.DisposalTrash,
	ruleSimDevices:       core.DisposalTrash,
	ruleSimRuntimes:      core.DisposalNone,
}

const (
	imgUsed     = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	imgTagged   = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	imgTwoTags  = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
	imgDangling = "sha256:4444444444444444444444444444444444444444444444444444444444444444"
	imgParent   = "sha256:5555555555555555555555555555555555555555555555555555555555555555"

	devPhone  = "9B4E6D12-7A3C-4F05-8E91-2C5A7B0D3E64"
	devBooted = "E1A57C3B-9D24-4E6F-B813-0F7C2A5D9B46"
	devGone   = "3E7A1C90-52B4-4D1F-9A0C-6B2D8E4F1A07"
	devNoDate = "7C2F9A41-0D63-4B8E-B5A2-91E4C3D7F258"

	ios18 = "com.apple.CoreSimulator.SimRuntime.iOS-18-4"
	ios17 = "com.apple.CoreSimulator.SimRuntime.iOS-17-5"
	ios16 = "com.apple.CoreSimulator.SimRuntime.iOS-16-4"

	imgRuntimeUsed   = "4D8B2E6F-1C7A-4935-A0B4-5E9F3C1D7A82"
	imgRuntimeUnused = "6F3D9B85-2E71-4A0C-B547-1A8E6C4D2F39"

	socket      = "/var/run/docker.sock"
	socketPlace = "unix:///var/run/docker.sock"
)

func dockerState() docker.SimState {
	return docker.SimState{
		Images: []docker.SimImage{
			{ID: imgUsed, Tags: []string{"postgres:16"}, Size: 400_000_000, Created: "2026-09-01T10:00:00Z"},
			{ID: imgTagged, Tags: []string{"node:20-alpine"}, Size: 140_000_000, Created: "2026-11-02T10:00:00Z"},
			{ID: imgTwoTags, Tags: []string{"myapp:1.2", "myapp:old"}, Size: 512_000_000, Created: "2026-10-01T10:00:00Z"},
			{ID: imgDangling, Size: 300_000_000, Created: "2026-12-01T10:00:00Z", Dangling: true},
			{ID: imgParent, Size: 20_000_000, Created: "2026-12-01T10:00:00Z"},
		},
		Containers: []docker.SimContainer{
			{ID: "aa11", Name: "db", Image: imgUsed, State: "running", Size: 1000},
		},
		Volumes: []docker.SimVolume{
			{Name: "pgdata", Size: 1_000_000_000, Links: 1},
			{Name: "old-cache", Size: 250_000_000, Links: 0},
		},
		Cache: []docker.SimCache{
			{ID: "r1", Type: "regular", Size: 2_100_000_000, Description: "[2/2] RUN make"},
			{ID: "r2", Type: "regular", Size: 300_000_000, Shared: true},
			{ID: "r3", Type: "internal", Size: 50_000_000},
			{ID: "r4", Type: "regular", Size: 10_000_000, InUse: true},
		},
	}
}

// devicePlist is a device.plist as CoreSimulator writes it.
func devicePlist(udid, name, runtime, more string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>UDID</key><string>` + udid + `</string>
<key>deviceType</key><string>com.apple.CoreSimulator.SimDeviceType.iPhone-16</string>
<key>isDeleted</key><false/>
<key>name</key><string>` + name + `</string>
<key>runtime</key><string>` + runtime + `</string>
` + more + `
</dict></plist>
`
}

const shutdown = `<key>state</key><integer>1</integer>`

// writeDevice makes a device folder of the set in the home, with its
// data.
func writeDevice(t *testing.T, e env.Env, udid, name, runtime, more string) {
	t.Helper()

	folder := e.HomePath(filepath.FromSlash(devicesDir), udid)
	envtest.Write(t, filepath.Join(folder, "data", "Containers", "blob"), 64<<10)
	require.NoError(t, os.WriteFile(filepath.Join(folder, "device.plist"),
		[]byte(devicePlist(udid, name, runtime, more)), 0o600))
}

// writeRuntimes makes the runtime images of the Mac of e.
func writeRuntimes(t *testing.T, e env.Env) {
	t.Helper()

	base := e.SysPath("Library", "Developer", "CoreSimulator")
	envtest.Write(t, filepath.Join(base, "Cryptex", "18.dmg"), 128<<10)
	envtest.Write(t, filepath.Join(base, "Cryptex", "17.dmg"), 96<<10)

	image := func(id, runtime, build, dmg string) string {
		return `<dict><key>uuid</key><string>` + id + `</string>
<key>path</key><dict><key>relative</key>
<string>file:///Library/Developer/CoreSimulator/Cryptex/` + dmg + `</string></dict>
<key>runtimeInfo</key><dict><key>bundleIdentifier</key><string>` + runtime + `</string>
<key>build</key><string>` + build + `</string></dict></dict>`
	}

	require.NoError(t, os.MkdirAll(filepath.Join(base, "Images"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(base, "Images", "images.plist"), []byte(
		`<plist version="1.0"><dict><key>images</key><array>`+
			image(imgRuntimeUsed, ios18, "22E238", "18.dmg")+image(imgRuntimeUnused, ios17, "21F79", "17.dmg")+
			`</array></dict></plist>`), 0o600))
}

// machinesEnv is a home with a Docker and an Xcode of its own: a
// simulated daemon, and a simulated simctl over the device set of the
// home, which the scan and the rules both reach.
func machinesEnv(t *testing.T, d *docker.Sim, s *simctl.Sim) env.Env {
	t.Helper()

	e := envtest.New(t)
	envtest.Mkdir(t, e.HomePath(".Trash"))

	writeDevice(t, e, devPhone, "iPhone 16 Pro", ios18,
		shutdown+`<key>lastUsedAt</key><date>2026-12-10T09:00:00Z</date>`)
	writeDevice(t, e, devBooted, "iPad Air", ios18, `<key>state</key><integer>3</integer>`)
	writeDevice(t, e, devGone, "iPhone 14", ios16, shutdown+`<key>lastBootedAt</key><date>2025-03-02T09:00:00Z</date>`)
	writeDevice(t, e, devNoDate, "iPhone SE", ios18, shutdown)
	envtest.Write(t, e.HomePath(filepath.FromSlash(devicesDir), "device_set.plist"), 1024)
	writeRuntimes(t, e)

	oldDocker, oldSimctl := dockerFor, simctlFor
	dockerFor = func(env.Env) (docker.Runner, docker.Endpoint, error) {
		ep, err := d.Endpoint()

		return d, ep, err
	}
	simctlFor = func(env.Env) simctl.Runner { return s }

	t.Cleanup(func() { dockerFor, simctlFor = oldDocker, oldSimctl })

	return e
}

// simFor is a simulated simctl over the device set of e.
func simFor(e env.Env) *simctl.Sim {
	return simctl.NewSim(e.HomePath(filepath.FromSlash(devicesDir)), e.Home, simctl.SimState{}).DeletesWith(os.RemoveAll)
}

// machinesWithSim is machinesEnv with a simulated simctl over its own
// device set.
func machinesWithSim(t *testing.T, d *docker.Sim) (env.Env, *simctl.Sim) {
	t.Helper()

	var sim *simctl.Sim

	e := machinesEnv(t, d, nil)
	sim = simFor(e)
	simctlFor = func(env.Env) simctl.Runner { return sim }

	return e, sim
}

func rulesOf(e env.Env) map[string]core.Rule {
	rules := make(map[string]core.Rule)
	for _, s := range specs(e) {
		rules[s.ID] = s.Rule
	}

	return rules
}

func itemsOf(e env.Env, findings []core.Finding) []safedelete.Item {
	rules := rulesOf(e)
	items := make([]safedelete.Item, 0, len(findings))

	for _, f := range findings {
		items = append(items, safedelete.Item{Rule: rules[f.RuleID], Finding: f})
	}

	return items
}

func byPath(t *testing.T, findings []core.Finding, path string) core.Finding {
	t.Helper()

	for _, f := range findings {
		if f.Path == path {
			return f
		}
	}

	t.Fatalf("no finding %s in %v", path, byRule(findings))

	return core.Finding{}
}

// changes are the requests and commands that change something.
func changes(calls [][]string) [][]string {
	var out [][]string

	for _, c := range calls {
		removes := len(c) > 4 && c[0] == "curl" && (c[4] == "DELETE" || c[4] == "POST")
		forgets := len(c) > 3 && c[0] == "xcrun" && c[2] == "delete"

		if removes || forgets {
			out = append(out, c)
		}
	}

	return out
}

func execute(t *testing.T, e env.Env, findings ...core.Finding) []safedelete.Result {
	t.Helper()

	results, err := safedelete.New(e).Execute(context.Background(), itemsOf(e, findings), nil)
	require.NoError(t, err)

	return results
}

func TestDockerIsListedAndOnlyWhatABuildMakesAgainIsPreselected(t *testing.T) {
	d := docker.NewSim(dockerState())
	e, _ := machinesWithSim(t, d)

	findings := run(t, e, config.Config{})
	found := byRule(findings)

	cache := byPath(t, findings, dockerCache)
	assert.Equal(t, int64(2_100_000_000), cache.Size)
	assert.Equal(t, "Records: 1", cache.Name)
	assert.Equal(t, []core.Part{{ID: "r1", Name: "[2/2] RUN make", Size: 2_100_000_000}}, cache.Parts,
		"not what is shared, internal or in use")
	assert.Equal(t, socketPlace, cache.Place, "where it was found, and where its request goes")
	assert.True(t, cache.Preselected())
	assert.Equal(t, []string{"Records: 1"}, found[ruleDockerCache], "the build cache is one entry")

	dangling := byPath(t, findings, dockerImage+imgDangling)
	assert.Equal(t, ruleDockerDangling, dangling.RuleID)
	assert.True(t, dangling.Preselected())

	tagged := byPath(t, findings, dockerImage+imgTagged)
	assert.Equal(t, ruleDockerImages, tagged.RuleID)
	assert.Equal(t, "node:20-alpine · 2026-11-02", tagged.Name, "name, tag and age")
	assert.False(t, tagged.Preselected())
	assert.True(t, rulesOf(e)[ruleDockerImages].Separately, "each image is a judgment of its own")

	assert.Equal(t, "myapp:1.2, myapp:old · 2026-10-01", byPath(t, findings, dockerImage+imgTwoTags).Name)

	for _, f := range findings {
		assert.NotEqual(t, dockerImage+imgUsed, f.Path, "an image a container uses is not junk")
		assert.NotEqual(t, dockerImage+imgParent, f.Path, "an untagged image that is not dangling goes with its child")
	}

	volume := byPath(t, findings, dockerVolume+"old-cache")
	assert.Equal(t, stayListed, volume.Stays)
	assert.Contains(t, volume.Note, "docker volume rm old-cache")
	assert.Empty(t, found[ruleDockerContainers], "a running container is not listed")

	assert.Empty(t, changes(d.Sent()), "a scan changes nothing")

	// What the interface preselects is what clean without --rule takes:
	// the record of the build cache and the dangling image, each by a
	// request to the socket it was found at.
	var chosen []core.Finding

	for _, f := range findings {
		if f.Preselected() && strings.HasPrefix(f.Path, "docker:") {
			chosen = append(chosen, f)
		}
	}

	for _, r := range execute(t, e, chosen...) {
		assert.Equal(t, safedelete.OutcomeRemoved, r.Outcome, "%s: %v", r.Item.Finding.Path, r.Err)
	}

	assert.ElementsMatch(t, [][]string{
		docker.PruneRequest(socket, []string{"r1"}).Argv(),
		docker.RemoveRequest(socket, imgDangling).Argv(),
	}, changes(d.Sent()))

	state := d.State()
	assert.Len(t, state.Images, 4)
	assert.Len(t, state.Cache, 3, "shared, internal and in use stay")
}

// The records the user saw are what is pruned, by ID: a record that
// appeared since is not, and what is reported freed is what the daemon
// says it freed.
func TestThePruneTakesTheRecordsSeenAndReportsWhatTheDaemonFreed(t *testing.T) {
	d := docker.NewSim(dockerState())
	e, _ := machinesWithSim(t, d)

	cache := byPath(t, run(t, e, config.Config{}), dockerCache)

	d.Update(func(st *docker.SimState) {
		st.Cache = append(st.Cache, docker.SimCache{ID: "later", Type: "regular", Size: 9_000_000_000})
		st.Cache[0].Size = 1_000_000_000 // the daemon counts it so now
	})

	results := execute(t, e, cache)

	assert.Equal(t, safedelete.OutcomeRemoved, results[0].Outcome, "%v", results[0].Err)
	assert.Equal(t, int64(1_000_000_000), results[0].Freed, "what the daemon says, not what the scan summed")
	assert.Equal(t, [][]string{docker.PruneRequest(socket, []string{"r1"}).Argv()}, changes(d.Sent()))
	assert.True(t, slices.ContainsFunc(d.State().Cache, func(r docker.SimCache) bool { return r.ID == "later" }))
}

// A record a build started using since the scan, or an image started
// sharing, the daemon keeps: the run says that it stayed, and why, from
// one look at the build cache after it, and is not a removal.
func TestARecordHeldSinceTheScanStaysAndIsSaidSo(t *testing.T) {
	for name, c := range map[string]struct {
		hold   func(*docker.SimCache)
		reason string
	}{
		"in use": {func(r *docker.SimCache) { r.InUse = true }, stayedUsed},
		"shared": {func(r *docker.SimCache) { r.Shared = true }, stayedShared},
	} {
		t.Run(name, func(t *testing.T) {
			state := dockerState()
			state.Cache = append(state.Cache, docker.SimCache{ID: "r9", Type: "regular", Size: 7, Description: "COPY"})
			d := docker.NewSim(state)
			e, _ := machinesWithSim(t, d)

			cache := byPath(t, run(t, e, config.Config{}), dockerCache)
			require.Len(t, cache.Parts, 2)

			d.Update(func(st *docker.SimState) { c.hold(&st.Cache[0]) })

			results := execute(t, e, cache)

			assert.Equal(t, safedelete.OutcomeFailed, results[0].Outcome)

			stayed, ok := errors.AsType[*safedelete.StayedError](results[0].Err)
			require.True(t, ok, "%v", results[0].Err)
			assert.Equal(t, 1, stayed.Count)
			assert.Equal(t, c.reason, stayed.First.Reason)
			assert.Equal(t, []safedelete.Left{{Path: "r1 [2/2] RUN make", Reason: c.reason}}, results[0].Left)
			assert.Equal(t, int64(7), results[0].Freed, "what the daemon freed: the other record")
			assert.Len(t, changes(d.Sent()), 2,
				"the other record went, so the request is asked once more, takes nothing, and the run stops")
		})
	}
}

// Records are listed so that one goes before the one it is built on,
// which the daemon keeps while another stands on it; named together in
// one request, the daemon takes the whole chain.
func TestARecordGoesBeforeTheOneItIsBuiltOn(t *testing.T) {
	state := dockerState()
	state.Cache = []docker.SimCache{
		{ID: "base", Type: "regular", Size: 100},
		{ID: "top", Type: "regular", Size: 10, Parents: []string{"base"}},
	}
	d := docker.NewSim(state)
	e, _ := machinesWithSim(t, d)

	cache := byPath(t, run(t, e, config.Config{}), dockerCache)
	require.Len(t, cache.Parts, 2)
	assert.Equal(t, "top", cache.Parts[0].ID)

	results := execute(t, e, cache)
	require.Equal(t, safedelete.OutcomeRemoved, results[0].Outcome, "%v", results[0].Err)
	assert.Equal(t, int64(110), results[0].Freed)
	assert.Empty(t, d.State().Cache)
	assert.Equal(t, [][]string{docker.PruneRequest(socket, []string{"top", "base"}).Argv()}, changes(d.Sent()),
		"one request: nothing was left to ask again")
}

// More records than one request names go in several, those built on
// others first. A record the daemon kept because a record built on it
// was still there (here: in a later request, as when the scan could not
// tell which record is built on which) is asked again once that one
// went, until a pass takes nothing.
func TestAKeptRecordIsAskedAgainOnceTheOneOnItWent(t *testing.T) {
	state := dockerState()
	state.Cache = nil

	for i := range docker.MaxPruned + 1 {
		state.Cache = append(state.Cache, docker.SimCache{ID: fmt.Sprintf("rec%03d", i), Type: "regular", Size: 1})
	}

	d := docker.NewSim(state)
	e, _ := machinesWithSim(t, d)

	cache := byPath(t, run(t, e, config.Config{}), dockerCache)
	require.Len(t, cache.Parts, docker.MaxPruned+1)
	require.Len(t, safedelete.Commands(itemsOf(e, []core.Finding{cache})[0]), 2)

	// Built on rec000, which the first request names, the last record is
	// named only in the second.
	d.Update(func(st *docker.SimState) { st.Cache[docker.MaxPruned].Parents = []string{"rec000"} })

	results := execute(t, e, cache)

	assert.Equal(t, safedelete.OutcomeRemoved, results[0].Outcome, "%v", results[0].Err)
	assert.Empty(t, d.State().Cache)
	assert.Equal(t, int64(docker.MaxPruned+1), results[0].Freed)
	assert.Len(t, changes(d.Sent()), 4,
		"two requests; the first, which left a record, again; and once more to see that nothing more goes")
}

func TestStoppedContainersAndVolumesAreOnlyListed(t *testing.T) {
	state := dockerState()
	state.Containers = append(state.Containers, docker.SimContainer{
		ID: "bb22", Name: "old-run", Image: imgTagged, State: "exited", Size: 24_000_000,
	})
	d := docker.NewSim(state)
	e, _ := machinesWithSim(t, d)

	findings := run(t, e, config.Config{})

	stopped := byPath(t, findings, dockerContainer+"bb22")
	assert.Equal(t, stayListed, stopped.Stays)
	assert.False(t, stopped.Preselected())
	assert.Contains(t, stopped.Note, "docker container rm bb22")

	for _, f := range findings {
		assert.NotEqual(t, dockerImage+imgTagged, f.Path, "a stopped container still uses its image")
	}

	// Asked for anyway, the engine refuses them: no rule removes them.
	for _, it := range itemsOf(e, findings) {
		if it.Finding.Stays != "" && strings.HasPrefix(it.Finding.Path, "docker:") {
			require.ErrorIs(t, safedelete.New(e).Plan([]safedelete.Item{it})[0].Err, safedelete.ErrBadDisposal)
		}
	}
}

// An image whose tag broom does not put into a request is listed and
// stays: no request names it.
func TestAnImageOfAnOddTagIsHeldBack(t *testing.T) {
	state := dockerState()
	state.Images[1].Tags = []string{"Node:20 alpine"}
	d := docker.NewSim(state)
	e, _ := machinesWithSim(t, d)

	odd := byPath(t, run(t, e, config.Config{}), dockerImage+imgTagged)
	assert.Equal(t, stayListed, odd.Stays)
	assert.False(t, odd.Preselected())

	results := execute(t, e, odd)
	assert.Equal(t, safedelete.OutcomeRefused, results[0].Outcome)
	assert.Empty(t, changes(d.Sent()))
}

func dockerLines(findings []core.Finding) []core.Finding {
	var mine []core.Finding

	for _, f := range findings {
		if strings.HasPrefix(f.Path, "docker:") {
			mine = append(mine, f)
		}
	}

	return mine
}

func TestDockerThatIsNotRunningIsSaidSoAndNotStarted(t *testing.T) {
	state := dockerState()
	state.Stopped = true
	d := docker.NewSim(state)
	e, _ := machinesWithSim(t, d)

	mine := dockerLines(run(t, e, config.Config{}))

	require.Len(t, mine, 1)
	assert.Equal(t, "Docker is not running", mine[0].Name)
	assert.Equal(t, staysNotRunning, mine[0].Stays)
	assert.Len(t, d.Sent(), 1, "one question, and nothing started")
}

// Docker set to use another machine is one line, and nothing is asked
// anywhere.
func TestDockerOfAnotherMachineIsNotAsked(t *testing.T) {
	for _, host := range []string{"ssh://deploy@prod.example.invalid", "tcp://127.0.0.1:2375"} {
		t.Run(host, func(t *testing.T) {
			state := dockerState()
			state.Host = host
			d := docker.NewSim(state)
			e, _ := machinesWithSim(t, d)

			mine := dockerLines(run(t, e, config.Config{}))

			require.Len(t, mine, 1)
			assert.Equal(t, "Docker here points at another machine", mine[0].Name)
			assert.Equal(t, staysNotAsked, mine[0].Stays)
			assert.Contains(t, mine[0].Note, host)
			assert.Empty(t, d.Sent(), "nothing was asked")
		})
	}
}

func TestWithoutDockerNothingOfItIsListed(t *testing.T) {
	e, _ := machinesWithSim(t, docker.Missing())

	assert.Empty(t, dockerLines(run(t, e, config.Config{})))
}

// broken answers every request with what a daemon gave on a bad day.
type broken struct{}

func (broken) Send(context.Context, docker.Request) (docker.Response, error) {
	return docker.Response{Status: 200, Body: []byte("\x1b[2J{\"Images\": \"all of them\"}")}, nil
}

func TestADaemonThatAnswersNonsenseIsNotBelieved(t *testing.T) {
	e, _ := machinesWithSim(t, docker.Missing())
	dockerFor = func(env.Env) (docker.Runner, docker.Endpoint, error) {
		return broken{}, docker.Endpoint{Host: socketPlace, Socket: socket}, nil
	}

	mine := dockerLines(run(t, e, config.Config{}))

	require.Len(t, mine, 1)
	assert.Equal(t, "Docker did not answer", mine[0].Name, "not 'not running': that was not established")
	assert.NotEmpty(t, mine[0].Stays)
	assert.NotContains(t, mine[0].Note, "\x1b")
}

// An image a container started using between the confirmation and the
// request stays: the rule looks once more, and nothing is sent.
func TestAnImageThatBecameUsedAfterTheConfirmationStays(t *testing.T) {
	d := docker.NewSim(dockerState())
	e, _ := machinesWithSim(t, d)
	engine := safedelete.New(e)

	tagged := byPath(t, run(t, e, config.Config{}), dockerImage+imgTagged)
	items := itemsOf(e, []core.Finding{tagged})

	require.NoError(t, engine.Plan(items)[0].Err, "the confirmation lists it")

	d.Update(func(s *docker.SimState) {
		s.Containers = append(s.Containers, docker.SimContainer{ID: "cc33", Name: "new", Image: imgTagged, State: "created"})
	})

	results, err := engine.Execute(context.Background(), items, nil)
	require.NoError(t, err)

	assert.Equal(t, safedelete.OutcomeRefused, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, errImageUsed)
	assert.Empty(t, changes(d.Sent()))
	assert.Len(t, d.State().Images, 5)
}

// An image that is gone by the time it would go is said to be gone.
func TestAnImageGoneSinceTheConfirmationIsSaidToBeGone(t *testing.T) {
	d := docker.NewSim(dockerState())
	e, _ := machinesWithSim(t, d)

	tagged := byPath(t, run(t, e, config.Config{}), dockerImage+imgTagged)

	d.Update(func(s *docker.SimState) { s.Images = append(s.Images[:1], s.Images[2:]...) })

	results := execute(t, e, tagged)
	require.ErrorIs(t, results[0].Err, errImageGone)
	assert.Empty(t, changes(d.Sent()))
}

// An image of several tags goes by its tags, one request a tag, and
// only while they are the ones the user saw: a tag that moved to
// another image is never removed with this one.
func TestAnImageOfSeveralTagsGoesByTheTagsTheUserSaw(t *testing.T) {
	d := docker.NewSim(dockerState())
	e, _ := machinesWithSim(t, d)
	engine := safedelete.New(e)

	two := byPath(t, run(t, e, config.Config{}), dockerImage+imgTwoTags)
	items := itemsOf(e, []core.Finding{two})

	assert.Equal(t, [][]string{
		docker.RemoveRequest(socket, "myapp:1.2").Argv(), docker.RemoveRequest(socket, "myapp:old").Argv(),
	}, safedelete.Commands(items[0]))

	d.Update(func(s *docker.SimState) {
		// myapp:old was built again: the tag is on another image now.
		s.Images[2].Tags = []string{"myapp:1.2"}
		s.Images = append(s.Images, docker.SimImage{ID: imgParent[:len(imgParent)-1] + "6", Tags: []string{"myapp:old"}})
	})

	results, err := engine.Execute(context.Background(), items, nil)
	require.NoError(t, err)
	require.ErrorIs(t, results[0].Err, errImageRetagged)
	assert.Empty(t, changes(d.Sent()))

	d.Update(func(s *docker.SimState) {
		s.Images[2].Tags = []string{"myapp:1.2", "myapp:old"}
		s.Images = s.Images[:5]
	})

	results, err = engine.Execute(context.Background(), items, nil)
	require.NoError(t, err)
	assert.Equal(t, safedelete.OutcomeRemoved, results[0].Outcome)
	assert.Len(t, changes(d.Sent()), 2)
}

// When the second tag is refused (a container came between the two
// requests), the first is gone and the image stays: the result says
// which request ran.
func TestAnImageOfSeveralTagsThatGoesInPartSaysSo(t *testing.T) {
	d := docker.NewSim(dockerState())
	e, _ := machinesWithSim(t, d)

	two := byPath(t, run(t, e, config.Config{}), dockerImage+imgTwoTags)

	d.BeforeSend(func(r docker.Request) {
		if r.Path == "/images/myapp:old" {
			d.Update(func(s *docker.SimState) {
				s.Containers = append(s.Containers, docker.SimContainer{ID: "dd44", Image: imgTwoTags, State: "created"})
			})
		}
	})

	results := execute(t, e, two)

	assert.Equal(t, safedelete.OutcomeFailed, results[0].Outcome)

	partly, ok := errors.AsType[*safedelete.PartlyError](results[0].Err)
	require.True(t, ok, "%v", results[0].Err)
	assert.Equal(t, [][]string{docker.RemoveRequest(socket, "myapp:1.2").Argv()}, partly.Ran)
	assert.Contains(t, results[0].Err.Error(), "being used")
	assert.Equal(t, []string{"myapp:old"}, d.State().Images[2].Tags, "the image stays, with the tag that was refused")
}

// An image the containerd store keeps as pulled by digest goes by that
// reference too: the user sees it, and it goes with the tags, one
// request each. By its ID the daemon refuses such an image ("referenced
// in multiple repositories"), and with its tags alone it stays under
// the digest.
func TestAnImageAlsoPulledByDigestGoesByEveryReference(t *testing.T) {
	digest := "node@sha256:" + strings.Repeat("ab", 32)
	state := dockerState()
	state.Images[1].Tags = []string{"node:20-alpine", digest}
	d := docker.NewSim(state)
	e, _ := machinesWithSim(t, d)

	img := byPath(t, run(t, e, config.Config{}), dockerImage+imgTagged)
	assert.Equal(t, "node:20-alpine, "+digest+" · 2026-11-02", img.Name, "every reference is seen")

	results := execute(t, e, img)

	require.Equal(t, safedelete.OutcomeRemoved, results[0].Outcome, "%v", results[0].Err)
	assert.Equal(t, int64(140_000_000), results[0].Freed)
	assert.Equal(t, [][]string{
		docker.RemoveRequest(socket, "node:20-alpine").Argv(), docker.RemoveRequest(socket, digest).Argv(),
	}, changes(d.Sent()))
	assert.Len(t, d.State().Images, 4)
}

// After its requests, an image is read again, and what the run reports
// is what is true: an image still there, under a reference given to it
// in the meantime, is not removed, and freed nothing.
func TestAnImageStillThereAfterItsRequestsIsNotRemoved(t *testing.T) {
	d := docker.NewSim(dockerState())
	e, _ := machinesWithSim(t, d)

	two := byPath(t, run(t, e, config.Config{}), dockerImage+imgTwoTags)

	d.BeforeSend(func(r docker.Request) {
		if r.Path == "/images/myapp:old" {
			d.Update(func(s *docker.SimState) { s.Images[2].Tags = append(s.Images[2].Tags, "myapp:new") })
		}
	})

	results := execute(t, e, two)

	assert.Equal(t, safedelete.OutcomeFailed, results[0].Outcome)
	assert.Zero(t, results[0].Freed)

	stayed, ok := errors.AsType[*safedelete.StayedError](results[0].Err)
	require.True(t, ok, "%v", results[0].Err)
	assert.Equal(t, stayedImageFmt+"myapp:new", stayed.First.Reason)
	assert.Len(t, changes(d.Sent()), 2, "both references the user saw went")
}

func TestSwitchedOffRulesAreNotAsked(t *testing.T) {
	d := docker.NewSim(dockerState())
	e, s := machinesWithSim(t, d)

	off := map[string]bool{}
	for id := range machines {
		off[id] = false
	}

	for _, f := range run(t, e, config.Config{Rules: off}) {
		_, mine := machines[f.RuleID]
		assert.False(t, mine, f.Path)
	}

	assert.Empty(t, d.Sent())
	assert.Empty(t, s.Calls())
}

func TestSimulatorDevicesAndRuntimesAreReadFromDisk(t *testing.T) {
	e, s := machinesWithSim(t, docker.Missing())
	devices := e.HomePath(filepath.FromSlash(devicesDir))

	findings := run(t, e, config.Config{})

	assert.Empty(t, s.Calls(), "a scan runs no simctl, and nothing else of Xcode")

	phone := byPath(t, findings, filepath.Join(devices, devPhone))
	assert.Equal(t, ruleSimDevices, phone.RuleID)
	assert.Equal(t, "iPhone 16 Pro · iOS 18.4", phone.Name)
	assert.Equal(t, "Last booted 2026-12-10.", phone.Note)
	assert.Positive(t, phone.Size)
	assert.False(t, phone.Preselected(), "a device is never preselected")
	assert.True(t, rulesOf(e)[ruleSimDevices].Separately)

	booted := byPath(t, findings, filepath.Join(devices, devBooted))
	assert.Equal(t, staysBooted, booted.Stays)

	gone := byPath(t, findings, filepath.Join(devices, devGone))
	assert.Equal(t, ruleSimUnavailable, gone.RuleID, "its runtime is not installed")
	assert.Equal(t, "Last booted 2025-03-02.", gone.Note, "read under the other name too")

	assert.Empty(t, byPath(t, findings, filepath.Join(devices, devNoDate)).Note,
		"an unknown date says nothing, and never 'never'")

	for _, f := range findings {
		assert.NotEqual(t, filepath.Join(devices, "device_set.plist"), f.Path)
	}

	used := byPath(t, findings, runtimePath+imgRuntimeUsed)
	assert.Equal(t, stayListed, used.Stays)
	assert.Contains(t, used.Note, "Used by iPad Air, iPhone 16 Pro, iPhone SE.")

	unused := byPath(t, findings, runtimePath+imgRuntimeUnused)
	assert.Equal(t, stayListed, unused.Stays, "broom does not remove a runtime")
	assert.Equal(t, "iOS 17.5 (21F79)", unused.Name)
	assert.Contains(t, unused.Note, "No device of the default set uses it")
	assert.Contains(t, unused.Note, "xcrun simctl runtime delete "+imgRuntimeUnused)
	assert.Positive(t, unused.Size)

	// Every entry that may go is one the engine accepts; a runtime is
	// none of them.
	for _, it := range itemsOf(e, findings) {
		if it.Finding.Stays == "" {
			require.NoError(t, safedelete.New(e).Plan([]safedelete.Item{it})[0].Err, it.Finding.Path)
		}
	}

	require.ErrorIs(t, safedelete.New(e).Plan(itemsOf(e, []core.Finding{unused}))[0].Err, safedelete.ErrBadDisposal)
}

// Settings only add protection: an excluded device, and one whose
// folder is a link, are not listed.
func TestAnExcludedDeviceAndALinkedOneAreNotListed(t *testing.T) {
	e, _ := machinesWithSim(t, docker.Missing())
	devices := e.HomePath(filepath.FromSlash(devicesDir))

	elsewhere := filepath.Join(e.Root, "elsewhere", devNoDate)
	require.NoError(t, os.MkdirAll(filepath.Dir(elsewhere), 0o700))
	require.NoError(t, os.Rename(filepath.Join(devices, devNoDate), elsewhere))
	envtest.Symlink(t, elsewhere, filepath.Join(devices, devNoDate))

	cfg := config.Config{Exclude: []string{filepath.Join(devices, devPhone)}}

	for _, f := range run(t, e, cfg) {
		assert.NotEqual(t, filepath.Join(devices, devPhone), f.Path, "excluded")
		assert.NotEqual(t, filepath.Join(devices, devNoDate), f.Path, "a link")
	}
}

// When HOME is not the account's home folder, CoreSimulator's device
// set is elsewhere: nothing is listed, and one line says why. (A real
// environment only; a test cannot be one, so the check is asked as the
// scan asks it.)
func TestADeviceSetOfAnotherHomeIsNotListed(t *testing.T) {
	e, _ := machinesWithSim(t, docker.Missing())

	machine := e
	machine.Root, machine.Sandboxed = "/", false

	sim := simctl.NewSim(e.HomePath(filepath.FromSlash(devicesDir)), "/Users/someone-else", simctl.SimState{})

	f, ok := notThisHome(context.Background(), machine, sim)
	require.True(t, ok)
	assert.Equal(t, "Simulators are not listed", f.Name)
	assert.Contains(t, f.Note, "/Users/someone-else")

	same := simctl.NewSim("", e.Home, simctl.SimState{})
	_, ok = notThisHome(context.Background(), machine, same)
	assert.False(t, ok)

	// When the user database cannot be asked, nothing is listed either,
	// and the line says that, not that the folders differ.
	unknown := simctl.NewSim("", e.Home, simctl.SimState{})
	unknown.Fail("id -P", simctl.Output{Exit: 1})

	f, ok = notThisHome(context.Background(), machine, unknown)
	require.True(t, ok)
	assert.Equal(t, staysNotAsked, f.Stays)
	assert.Contains(t, f.Note, "could not read the home folder of this account")
	assert.NotContains(t, f.Note, "HOME is")
}

// A device whose device.plist does not say whether it runs is held back
// by the scan itself: listed as staying, with why. The interface gives
// it no box and --path refuses it (the command line's tests hold that),
// so a dry run does not promise it; the guard would refuse it at the
// run as well.
func TestADeviceOfUnknownStateIsHeldBackByTheScan(t *testing.T) {
	e, _ := machinesWithSim(t, docker.Missing())
	writeDevice(t, e, devPhone, "iPhone 16 Pro", ios18, "") // no state

	device := byPath(t, run(t, e, config.Config{}), e.HomePath(filepath.FromSlash(devicesDir), devPhone))
	assert.Equal(t, stayListed, device.Stays)
	assert.Contains(t, device.Note, "does not say whether it runs")
	assert.False(t, device.Preselected())
}

// A device goes to the Trash, and only then, once simctl says its data
// is the folder that moved and the folder is gone, does simctl forget
// it. broom undo puts the folder back and says what makes Xcode list it
// again.
func TestADeviceGoesToTheTrashAndIsForgottenAfter(t *testing.T) {
	e, s := machinesWithSim(t, docker.Missing())
	device := e.HomePath(filepath.FromSlash(devicesDir), devPhone)

	phone := byPath(t, run(t, e, config.Config{}), device)
	items := itemsOf(e, []core.Finding{phone})

	assert.Equal(t, [][]string{{"xcrun", "simctl", "delete", devPhone}}, safedelete.Commands(items[0]))

	engine := safedelete.New(e)
	results, err := engine.Execute(context.Background(), items, nil)
	require.NoError(t, err)

	assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome)
	require.NoError(t, results[0].Then)
	assert.NoDirExists(t, device)
	assert.DirExists(t, filepath.Join(results[0].TrashPath, "data", "Containers"), "the data is whole in the Trash")
	assert.Equal(t, [][]string{{"xcrun", "simctl", "delete", devPhone}}, changes(s.Calls()))
	assert.Contains(t, s.Calls(), []string{"xcodebuild", "-checkFirstLaunchStatus"})

	// broom undo puts the folder back, and counts it as forgotten.
	overview, err := history.Load(e, engine)
	require.NoError(t, err)
	require.Len(t, overview.Runs, 1)

	plan := overview.Plan(engine, overview.Runs[0].Restorable(), false)
	restored, err := engine.Restore(context.Background(), plan.Items(), nil)
	require.NoError(t, err)
	assert.DirExists(t, device)
	assert.Equal(t, 1, history.Forgotten(restored))
}

func TestABootedDeviceIsNeverTouched(t *testing.T) {
	e, s := machinesWithSim(t, docker.Missing())
	device := e.HomePath(filepath.FromSlash(devicesDir), devPhone)
	engine := safedelete.New(e)

	phone := byPath(t, run(t, e, config.Config{}), device)
	items := itemsOf(e, []core.Finding{phone})

	require.NoError(t, engine.Plan(items)[0].Err)

	// It boots after the confirmation, before the move.
	writeDevice(t, e, devPhone, "iPhone 16 Pro", ios18, `<key>state</key><integer>3</integer>`)

	results, err := engine.Execute(context.Background(), items, nil)
	require.NoError(t, err)

	assert.Equal(t, safedelete.OutcomeRefused, results[0].Outcome)
	assert.DirExists(t, device)
	assert.Empty(t, changes(s.Calls()))

	// One that was booted at the scan is listed and stays; handed to the
	// engine anyway, the guard holds it back.
	booted := byPath(t, run(t, e, config.Config{}), e.HomePath(filepath.FromSlash(devicesDir), devBooted))
	assert.Equal(t, staysBooted, booted.Stays)

	results, err = engine.Execute(context.Background(), itemsOf(e, []core.Finding{booted}), nil)
	require.NoError(t, err)
	require.ErrorIs(t, results[0].Err, errDeviceBooted)
	assert.DirExists(t, booted.Path)
}

// A simulator that runs off a device whose device.plist still says shut
// down holds it back, and a process list that cannot be read too.
func TestADeviceASimulatorRunsOffIsNeverTouched(t *testing.T) {
	e, s := machinesWithSim(t, docker.Missing())
	device := e.HomePath(filepath.FromSlash(devicesDir), devPhone)

	phone := byPath(t, run(t, e, config.Config{}), device)

	s.Fail("ps", simctl.Output{Stdout: "launchd_sim " + filepath.Join(device, "data", "var", "run", "x.plist") + "\n"})

	results := execute(t, e, phone)
	require.ErrorIs(t, results[0].Err, errDeviceRunning)
	assert.DirExists(t, device)

	s.Fail("ps", simctl.Output{Exit: 1})

	results = execute(t, e, phone)
	assert.Equal(t, safedelete.OutcomeRefused, results[0].Outcome)
	assert.DirExists(t, device)
	assert.Empty(t, changes(s.Calls()))
}

func TestWhenSimctlCannotForgetTheDeviceStaysInTheTrash(t *testing.T) {
	e, s := machinesWithSim(t, docker.Missing())
	device := e.HomePath(filepath.FromSlash(devicesDir), devPhone)

	phone := byPath(t, run(t, e, config.Config{}), device)

	s.Fail("xcrun simctl delete", simctl.Output{Exit: 148, Stderr: "Invalid device: " + devPhone})

	results := execute(t, e, phone)

	assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome)
	require.ErrorIs(t, results[0].Then, safedelete.ErrCommand)
	assert.NoDirExists(t, device)
	assert.DirExists(t, results[0].TrashPath)

	// Nothing was forgotten, so undo has nothing to say about it.
	engine := safedelete.New(e)
	overview, err := history.Load(e, engine)
	require.NoError(t, err)

	restored, err := engine.Restore(context.Background(),
		overview.Plan(engine, overview.Runs[0].Restorable(), false).Items(), nil)
	require.NoError(t, err)
	assert.Zero(t, history.Forgotten(restored))
}

// Before Xcode's first launch is done, simctl is not asked even after
// the move: the device stays in the Trash, and nothing is installed.
func TestBeforeXcodesFirstLaunchSimctlIsNotAsked(t *testing.T) {
	e, _ := machinesWithSim(t, docker.Missing())
	sim := simctl.NewSim(e.HomePath(filepath.FromSlash(devicesDir)), e.Home, simctl.SimState{FirstLaunch: true}).
		DeletesWith(os.RemoveAll)
	simctlFor = func(env.Env) simctl.Runner { return sim }

	device := e.HomePath(filepath.FromSlash(devicesDir), devPhone)
	results := execute(t, e, byPath(t, run(t, e, config.Config{}), device))

	assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome)
	require.ErrorIs(t, results[0].Then, simctl.ErrFirstLaunch)
	assert.Equal(t, [][]string{{"ps", "-axww", "-o", "args="}, {"xcodebuild", "-checkFirstLaunchStatus"}}, sim.Calls())
}

func TestWithoutXcodeNoSimulatorIsListed(t *testing.T) {
	e := machinesEnv(t, docker.Missing(), simctl.Missing())

	for _, f := range run(t, e, config.Config{}) {
		_, mine := machines[f.RuleID]
		assert.False(t, mine, f.Path)
	}
}

func TestARuntimeInstalledTheOldWayNeedsAnAdministrator(t *testing.T) {
	e, _ := machinesWithSim(t, docker.Missing())

	bundle := e.SysPath("Library", "Developer", "CoreSimulator", "Profiles", "Runtimes", "iOS 16.4.simruntime")
	envtest.Write(t, filepath.Join(bundle, "Contents", "Resources", "x"), 4096)
	require.NoError(t, os.WriteFile(filepath.Join(bundle, "Contents", "Info.plist"), []byte(
		`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>`+ios16+`</string></dict></plist>`), 0o600))

	findings := run(t, e, config.Config{})
	old := byPath(t, findings, bundle)

	assert.Equal(t, stayListed, old.Stays)
	assert.Contains(t, old.Note, "sudo rm -rf '"+bundle+"'")
	assert.Contains(t, old.Note, "Used by iPhone 14.")
	assert.Equal(t, ruleSimDevices, byPath(t, findings, e.HomePath(filepath.FromSlash(devicesDir), devGone)).RuleID,
		"its runtime is installed after all")
	require.Error(t, safedelete.New(e).Plan(itemsOf(e, []core.Finding{old}))[0].Err)
}

// A runtime an Xcode of version 14 or older ships inside itself is
// installed: a device of it can boot, and is no unavailable simulator.
// It is part of Xcode, and is not listed.
func TestARuntimeInsideXcodeIsInstalledAndNotListed(t *testing.T) {
	e, _ := machinesWithSim(t, docker.Missing())

	bundle := e.SysPath("Applications", "Xcode.app", "Contents", "Developer", "Platforms", "iPhoneOS.platform",
		"Library", "Developer", "CoreSimulator", "Profiles", "Runtimes", "iOS.simruntime")
	envtest.Write(t, filepath.Join(bundle, "Contents", "Resources", "x"), 4096)
	require.NoError(t, os.WriteFile(filepath.Join(bundle, "Contents", "Info.plist"), []byte(
		`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>`+ios16+`</string></dict></plist>`), 0o600))

	findings := run(t, e, config.Config{})

	assert.Equal(t, ruleSimDevices, byPath(t, findings, e.HomePath(filepath.FromSlash(devicesDir), devGone)).RuleID,
		"its runtime is installed, inside Xcode")

	for _, f := range findings {
		assert.NotEqual(t, bundle, f.Path, "a part of Xcode is not listed")
	}
}

// The device support of every platform Xcode supports is found by the
// one rule.
func TestDeviceSupportOfEveryPlatform(t *testing.T) {
	e := envtest.New(t)

	platforms := []string{"iOS", "watchOS", "tvOS", "visionOS", "xrOS", "macOS"}
	want := make([]string, 0, len(platforms))

	for _, platform := range platforms {
		folder := e.HomePath("Library", "Developer", "Xcode", platform+" DeviceSupport", "18.0 (22A)")
		envtest.Write(t, filepath.Join(folder, "Symbols", "x"), 4096)

		want = append(want, platform+" DeviceSupport/18.0 (22A)")
	}

	assert.ElementsMatch(t, want, byRule(run(t, e, config.Config{}))["xcode-device-support"])
}

// usedDevice gives a device the stores iOS makes in it once it ran.
func usedDevice(t *testing.T, e env.Env, udid string) string {
	t.Helper()

	device := e.HomePath(filepath.FromSlash(devicesDir), udid)
	envtest.Write(t, filepath.Join(device, "data", ".DocumentRevisions-V100", "db-V1", "db"), 4096)
	envtest.Write(t, filepath.Join(device, "data", "Library", "Photos", "Libraries", "Syndication.photoslibrary",
		"database", "Photos.sqlite"), 4096)

	return device
}

func TestAUsedDeviceGoesToTheTrashWithItsOwnStores(t *testing.T) {
	e, _ := machinesWithSim(t, docker.Missing())
	device := usedDevice(t, e, devPhone)

	phone := byPath(t, run(t, e, config.Config{}), device)
	require.Empty(t, phone.Stays)

	results := execute(t, e, phone)
	assert.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome, "%v", results[0].Err)
}

// The fallback, kept working: without the exceptions a device that ran
// is listed as staying, with why and the command that removes it.
func TestWithoutTheExceptionsAUsedDeviceIsListedAsStaying(t *testing.T) {
	safedelete.DeviceExceptions = false

	t.Cleanup(func() { safedelete.DeviceExceptions = true })

	e, s := machinesWithSim(t, docker.Missing())
	device := usedDevice(t, e, devPhone)

	findings := run(t, e, config.Config{})
	phone := byPath(t, findings, device)

	assert.Equal(t, staysDevice, phone.Stays)
	assert.Contains(t, phone.Note, "It holds data/")
	assert.Contains(t, phone.Note, "To remove it yourself: xcrun simctl delete "+devPhone)
	assert.False(t, phone.Preselected())

	// Handed to the engine anyway, it stays.
	results := execute(t, e, phone)
	require.ErrorIs(t, results[0].Err, safedelete.ErrProtected)
	assert.DirExists(t, device)
	assert.Empty(t, changes(s.Calls()))

	// A device that never ran still goes.
	assert.Empty(t, byPath(t, findings, e.HomePath(filepath.FromSlash(devicesDir), devGone)).Stays)
}

// A device the device set on disk no longer has, right before the
// move, stays.
func TestADeviceNoLongerInTheSetStays(t *testing.T) {
	e, _ := machinesWithSim(t, docker.Missing())
	device := e.HomePath(filepath.FromSlash(devicesDir), devPhone)

	phone := byPath(t, run(t, e, config.Config{}), device)

	// Its device.plist names another device now (written in place: the
	// folder itself is the one the scan saw).
	require.NoError(t, os.WriteFile(filepath.Join(device, "device.plist"),
		[]byte(devicePlist(devGone, "other", ios18, shutdown)), 0o600))

	results := execute(t, e, phone)
	require.ErrorIs(t, results[0].Err, errDeviceUnknown)
	assert.DirExists(t, device)
}

// An image built on another says that the other stays when it goes
// (broom removes it with noprune); only when its parent's size could not
// be read does it say that its size may count layers of that other one.
func TestAnImageBuiltOnAnotherSaysSo(t *testing.T) {
	enabled := func(string) bool { return true }
	img := docker.Image{ID: imgParent, Refs: []string{"app:dev"}, Size: 10, Containers: 0}

	f, ok := imageFinding(img, enabled)
	require.True(t, ok)
	assert.Empty(t, f.Note)

	img.Parent = "sha256:" + strings.Repeat("5", 64)
	f, ok = imageFinding(img, enabled)
	require.True(t, ok)
	assert.Equal(t, noteParent, f.Note)

	// Its parent's size could not be read: its size may count layers
	// that stay, and the note says so.
	img.Unsized = true
	f, ok = imageFinding(img, enabled)
	require.True(t, ok)
	assert.Equal(t, noteParentUnsized, f.Note)

	// The command an odd name gives the user does not prune either.
	img.Odd = true
	f, _ = imageFinding(img, enabled)
	assert.Contains(t, f.Note, "docker image rm --no-prune "+imgParent)
}
