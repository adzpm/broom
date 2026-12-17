package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/docker"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/simctl"
)

const (
	cliTagged   = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	cliDangling = "sha256:4444444444444444444444444444444444444444444444444444444444444444"
	cliDevice   = "9B4E6D12-7A3C-4F05-8E91-2C5A7B0D3E64"
	cliBooted   = "E1A57C3B-9D24-4E6F-B813-0F7C2A5D9B46"
	cliRuntime  = "6F3D9B85-2E71-4A0C-B547-1A8E6C4D2F39"
	cliSocket   = "/var/run/docker.sock"
)

func cliDevicePlist(udid, state string) string {
	return `<plist version="1.0"><dict><key>UDID</key><string>` + udid + `</string>
<key>name</key><string>iPhone 16 Pro</string><key>isDeleted</key><false/>
<key>runtime</key><string>com.apple.CoreSimulator.SimRuntime.iOS-18-4</string>
<key>state</key><integer>` + state + `</integer></dict></plist>`
}

// machinesFixture is the usual home with a simulated Docker and a
// simulated Xcode next to it, as a sandbox has them.
func machinesFixture(t *testing.T) env.Env {
	t.Helper()

	e := fixture(t)

	data, err := json.Marshal(docker.SimState{
		Images: []docker.SimImage{
			{ID: cliTagged, Tags: []string{"node:20-alpine"}, Size: 140_000_000, Created: "2026-11-02T10:00:00Z"},
			{ID: cliDangling, Size: 300_000_000, Created: "2026-12-01T10:00:00Z", Dangling: true},
		},
		Volumes: []docker.SimVolume{{Name: "old-cache", Size: 250_000_000}},
		Cache:   []docker.SimCache{{ID: "r1", Type: "regular", Size: 2_100_000_000, Description: "[2/2] RUN make"}},
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(e.Root, docker.SimFile), data, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(e.Root, simctl.SimFile), []byte(`{}`), 0o600))

	for udid, state := range map[string]string{cliDevice: "1", cliBooted: "3"} {
		folder := e.HomePath("Library", "Developer", "CoreSimulator", "Devices", udid)
		envtest.Write(t, filepath.Join(folder, "data", "blob"), 64<<10)
		require.NoError(t, os.WriteFile(filepath.Join(folder, "device.plist"), []byte(cliDevicePlist(udid, state)), 0o600))
	}

	images := e.SysPath("Library", "Developer", "CoreSimulator", "Images", "images.plist")
	envtest.Write(t, e.SysPath("Library", "Developer", "CoreSimulator", "17.dmg"), 64<<10)
	envtest.Mkdir(t, filepath.Dir(images))
	require.NoError(t, os.WriteFile(images, []byte(`<plist version="1.0"><dict><key>images</key><array>
<dict><key>uuid</key><string>`+cliRuntime+`</string>
<key>path</key><dict><key>relative</key><string>file:///Library/Developer/CoreSimulator/17.dmg</string></dict>
<key>runtimeInfo</key><dict><key>bundleIdentifier</key><string>com.apple.CoreSimulator.SimRuntime.iOS-17-5</string>
<key>build</key><string>21F79</string></dict></dict></array></dict></plist>`), 0o600))

	return e
}

func TestScanListsDockerAndSimulatorsByName(t *testing.T) {
	e := machinesFixture(t)

	out, err := run(t, e, "", false, "scan")
	require.NoError(t, err)

	assert.Contains(t, out, "docker:build-cache  (Records: 1)")
	assert.Contains(t, out, "r1  [2/2] RUN make", "every record of the build cache, under it")
	assert.Contains(t, out, "docker:image/"+cliTagged+"  (node:20-alpine · 2026-11-02)")
	assert.Contains(t, out, "docker:volume/old-cache  (old-cache)  [stays: shown only]")
	assert.Contains(t, out, cliDevice+"  (iPhone 16 Pro · iOS 18.4)")
	assert.Contains(t, out, cliBooted+"  (iPhone 16 Pro · iOS 18.4)  [stays: booted]")
	assert.Contains(t, out, "simctl:runtime/"+cliRuntime+"  (iOS 17.5 (21F79))  [stays: shown only]")
}

// clean without --rule takes what the interface preselects: the records
// of the build cache and the dangling image, and nothing of what is
// never preselected. The listing shows the exact requests, to the
// socket they go to, and says that they cannot be undone.
func TestCleanTakesOnlyTheBuildCacheAndDanglingImages(t *testing.T) {
	e := machinesFixture(t)

	out, err := run(t, e, "", false, "clean", "--dry-run")
	require.NoError(t, err)

	assert.Contains(t, out, "$ "+core.CommandLine(docker.PruneRequest(cliSocket, []string{"r1"}).Argv()))
	assert.Contains(t, out, "r1  [2/2] RUN make", "the dry run lists every record")
	assert.Contains(t, out, "$ "+core.CommandLine(docker.RemoveRequest(cliSocket, cliDangling).Argv()))
	assert.Contains(t, out, "--unix-socket "+cliSocket, "the socket is named")
	assert.NotContains(t, out, cliTagged)
	assert.NotContains(t, out, "volume")
	assert.NotContains(t, out, cliDevice)
	assert.NotContains(t, out, "runtime delete")
	assert.Contains(t, out, "2 entries are removed by commands of the programs that keep them")
	assert.Contains(t, out, "broom undo cannot bring them back")

	out, err = run(t, e, "", false, "clean", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, cliDangling)

	sim := docker.SandboxSim(e)
	assert.Len(t, sim.State().Images, 1, "the tagged image stays")
	assert.Empty(t, sim.State().Cache)
}

// What is never preselected goes only when named with --path: naming
// its rule takes nothing, and says why.
func TestImagesAndDevicesGoOnlyWhenNamed(t *testing.T) {
	e := machinesFixture(t)
	device := e.HomePath("Library", "Developer", "CoreSimulator", "Devices", cliDevice)
	booted := e.HomePath("Library", "Developer", "CoreSimulator", "Devices", cliBooted)

	out, err := run(t, e, "", false, "clean", "--dry-run", "--rule", "docker-unused-images",
		"--rule", "simulator-unavailable")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing to clean")
	assert.Contains(t, out, "simulator-unavailable takes entries only by path")
	assert.Contains(t, out, "docker-unused-images takes entries only by path")

	out, err = run(t, e, "", false, "clean", "--dry-run", "--path", "docker:image/"+cliTagged, "--path", device)
	require.NoError(t, err)
	assert.Contains(t, out, core.CommandLine(docker.RemoveRequest(cliSocket, cliTagged).Argv()))
	assert.Contains(t, out, "then $ xcrun simctl delete "+cliDevice)

	// A runtime, a booted device and what is only listed are refused by
	// name, and then nothing goes.
	for _, p := range []string{"simctl:runtime/" + cliRuntime, booted, "docker:volume/old-cache"} {
		out, err = run(t, e, "", false, "clean", "--yes", "--path", p, "--path", "docker:image/"+cliTagged)
		require.ErrorIs(t, err, ErrPathsRefused, p)
		assert.Contains(t, out, "stays", p)
	}

	assert.Len(t, docker.SandboxSim(e).State().Images, 2)
	assert.DirExists(t, booted)

	out, err = run(t, e, "", false, "clean", "--yes", "--path", device)
	require.NoError(t, err)
	assert.Contains(t, out, "then $ xcrun simctl delete "+cliDevice)
	assert.NoDirExists(t, device)

	// And undo says what brings the device back into Xcode.
	out, err = run(t, e, "", false, "undo", "--last", "--yes")
	require.NoError(t, err)
	assert.DirExists(t, device)
	assert.Contains(t, out, "1 simulator device is back in its folder")
	assert.Contains(t, out, "restart of the Mac")
}

func TestRulesSayACommandRemovesThem(t *testing.T) {
	e := machinesFixture(t)

	out, err := run(t, e, "", false, "rules")
	require.NoError(t, err)
	assert.Regexp(t, `docker-build-cache\s+safe\s+command`, out)
	assert.Regexp(t, `simulator-devices\s+caution\s+trash`, out)
	assert.Regexp(t, `docker-volumes\s+caution\s+listed`, out)
	assert.Regexp(t, `simulator-runtimes\s+caution\s+listed`, out)
}

// The exceptions for a device's own stores are the junk cleanup's, for
// a device simctl listed: no other route reaches them.
func TestOtherRoutesToAUsedDeviceAreRefused(t *testing.T) {
	e := machinesFixture(t)
	device := e.HomePath("Library", "Developer", "CoreSimulator", "Devices", cliDevice)
	envtest.Write(t, filepath.Join(device, "data", ".DocumentRevisions-V100", "db"), 4096)

	// The disk usage analyzer takes any path named: not this one.
	out, err := run(t, e, "", false, "clean", "--module", "diskusage", "--yes", "--path", device)
	require.ErrorIs(t, err, ErrPathsRefused)
	assert.Contains(t, out, "refused")
	assert.DirExists(t, filepath.Join(device, "data", ".DocumentRevisions-V100"))

	// Nor something inside a device, nor the device set itself.
	for _, p := range []string{filepath.Join(device, "data"), filepath.Dir(device)} {
		_, err = run(t, e, "", false, "clean", "--yes", "--path", p)
		require.ErrorIs(t, err, ErrPathsRefused, p)
	}

	// The junk cleanup's own --path of the device simctl listed moves it.
	out, err = run(t, e, "", false, "clean", "--yes", "--path", device)
	require.NoError(t, err, out)
	assert.NoDirExists(t, device)
}
