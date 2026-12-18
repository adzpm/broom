package cli

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/docker"
	"github.com/adzpm/broom/internal/env"
)

// What the listing of clean says goes along with an entry besides what
// its line names.
const (
	alongPair = "1 simulator device is paired with another (a watch with a phone): simctl drops the pair " +
		"when it forgets the device, and broom undo brings the device back without it."
	alongMaybe = "1 simulator device may be paired with another (broom could not read the pairs): simctl " +
		"would drop the pair, and broom undo does not bring it back."
)

// deviceSet writes the device set's device_set.plist.
func deviceSet(t *testing.T, e env.Env, content string) {
	t.Helper()

	path := e.HomePath("Library", "Developer", "CoreSimulator", "Devices", "device_set.plist")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// The listing says what else goes when, and only when, it does: a
// device in a pair loses the pair. A device in no pair gets no word, and
// neither does an image of Docker: broom removes it alone (noprune), so
// nothing goes along with it.
func TestTheListingSaysWhatGoesAlong(t *testing.T) {
	e := machinesFixture(t)
	device := e.HomePath("Library", "Developer", "CoreSimulator", "Devices", cliDevice)

	named := func() string {
		t.Helper()

		out, err := run(t, e, "", false, "clean", "--dry-run", "--path", "docker:image/"+cliTagged, "--path", device)
		require.NoError(t, err)

		return out
	}

	// No device_set.plist: no pair. The image goes alone.
	out := named()
	assert.NotContains(t, out, "paired")
	assert.Contains(t, out, "$ "+core.CommandLine(docker.RemoveRequest(cliSocket, cliTagged).Argv()))
	assert.Contains(t, out, "--data-urlencode noprune=1", "an image goes without its parents")

	// A device set whose pairs name other devices.
	deviceSet(t, e, `<plist version="1.0"><dict><key>DevicePairs</key><dict>
<key>0F1E2D3C-4B5A-6978-8796-A5B4C3D2E1F0</key><dict>
<key>companion</key><string>11111111-2222-3333-4444-555555555555</string>
<key>gizmo</key><string>66666666-7777-8888-9999-AAAAAAAAAAAA</string></dict>
</dict><key>Version</key><integer>2</integer></dict></plist>`)
	assert.NotContains(t, named(), "paired")

	// The device is the phone of a pair.
	deviceSet(t, e, `<plist version="1.0"><dict><key>DevicePairs</key><dict>
<key>0F1E2D3C-4B5A-6978-8796-A5B4C3D2E1F0</key><dict>
<key>companion</key><string>`+cliDevice+`</string>
<key>gizmo</key><string>66666666-7777-8888-9999-AAAAAAAAAAAA</string></dict>
</dict><key>Version</key><integer>2</integer></dict></plist>`)
	assert.Contains(t, named(), alongPair)

	// And scan --json says it of the device, and of nothing else.
	out, err := run(t, e, "", false, "scan", "--json")
	require.NoError(t, err)

	var got scanJSON

	require.NoError(t, json.Unmarshal([]byte(out), &got))

	along := map[string]string{}

	for _, f := range got.Findings {
		if f.Along != "" {
			along[f.Path] = f.Along
		}
	}

	assert.Equal(t, map[string]string{device: "pair"}, along)

	// A device set broom cannot read: it may be paired.
	deviceSet(t, e, "not a property list")
	assert.Contains(t, named(), alongMaybe)
}
