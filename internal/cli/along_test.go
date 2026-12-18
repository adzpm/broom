package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/docker"
	"github.com/adzpm/broom/internal/env"
)

// What the listing of clean says goes along with an entry besides what
// its line names.
const (
	alongParents = "1 Docker image is built on images without a name: Docker removes those that no other " +
		"image uses along with it, and the list does not name them."
	alongPair = "1 simulator device is paired with another (a watch with a phone): simctl drops the pair " +
		"when it forgets the device, and broom undo brings the device back without it."
	alongMaybe = "1 simulator device may be paired with another (broom could not read the pairs): simctl " +
		"would drop the pair, and broom undo does not bring it back."
)

// cliParent is an image without a name another image is built on, as
// Docker's classic image store keeps one.
const cliParent = "sha256:5555555555555555555555555555555555555555555555555555555555555555"

// withParent makes the images of the fixture ones built on another,
// as Docker's classic image store says it: "Parent".
func withParent(t *testing.T, e env.Env) {
	t.Helper()

	state := docker.SandboxSim(e).State()
	for i := range state.Images {
		state.Images[i].Parent = cliParent
	}

	data, err := json.Marshal(state)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(e.Root, docker.SimFile), data, 0o600))
}

// deviceSet writes the device set's device_set.plist.
func deviceSet(t *testing.T, e env.Env, content string) {
	t.Helper()

	path := e.HomePath("Library", "Developer", "CoreSimulator", "Devices", "device_set.plist")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// The listing says what else goes when, and only when, it does: an
// image of the classic store built on images without a name takes
// those along; a device in a pair loses the pair. An image of the
// containerd store, which names no parent, and a device in no pair get
// no word.
func TestTheListingSaysWhatGoesAlong(t *testing.T) {
	e := machinesFixture(t)
	device := e.HomePath("Library", "Developer", "CoreSimulator", "Devices", cliDevice)

	named := func() string {
		t.Helper()

		out, err := run(t, e, "", false, "clean", "--dry-run", "--path", "docker:image/"+cliTagged, "--path", device)
		require.NoError(t, err)

		return out
	}

	// No parent, and no device_set.plist: no pair.
	out := named()
	assert.NotContains(t, out, alongParents)
	assert.NotContains(t, out, "paired")

	// A device set whose pairs name other devices.
	deviceSet(t, e, `<plist version="1.0"><dict><key>DevicePairs</key><dict>
<key>0F1E2D3C-4B5A-6978-8796-A5B4C3D2E1F0</key><dict>
<key>companion</key><string>11111111-2222-3333-4444-555555555555</string>
<key>gizmo</key><string>66666666-7777-8888-9999-AAAAAAAAAAAA</string></dict>
</dict><key>Version</key><integer>2</integer></dict></plist>`)
	assert.NotContains(t, named(), "paired")

	// The device is the phone of a pair, and the image names a parent.
	deviceSet(t, e, `<plist version="1.0"><dict><key>DevicePairs</key><dict>
<key>0F1E2D3C-4B5A-6978-8796-A5B4C3D2E1F0</key><dict>
<key>companion</key><string>`+cliDevice+`</string>
<key>gizmo</key><string>66666666-7777-8888-9999-AAAAAAAAAAAA</string></dict>
</dict><key>Version</key><integer>2</integer></dict></plist>`)
	withParent(t, e)

	out = named()
	assert.Contains(t, out, alongParents)
	assert.Contains(t, out, alongPair)

	// A device set broom cannot read: it may be paired.
	deviceSet(t, e, "not a property list")
	assert.Contains(t, named(), alongMaybe)

	// A plain clean, which takes the dangling image, says it too.
	out, err := run(t, e, "", false, "clean", "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, out, alongParents)
	assert.NotContains(t, out, "paired", "no device is taken")
}
