package simctl

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Xcode 27.3 names the time of the last boot "lastUsedAt"; Xcode 16 and
// the Xcode of iOS 26 name it "lastBootedAt" (see the device listings
// people post from those versions). Read under one name only, a device
// that ran yesterday is listed as "Never booted." on the other Xcode,
// which is the one thing the user is told to judge a device by. broom
// reads the device's own device.plist, under both names.
func TestTheLastBootIsReadUnderBothNamesXcodeGivesIt(t *testing.T) {
	const udid = "9B4E6D12-7A3C-4F05-8E91-2C5A7B0D3E64"

	for _, key := range []string{"lastBootedAt", "lastUsedAt"} {
		t.Run(key, func(t *testing.T) {
			folder := filepath.Join(t.TempDir(), udid)
			require.NoError(t, os.MkdirAll(folder, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(folder, "device.plist"), []byte(devicePlist(udid,
				"<key>"+key+"</key><date>2024-09-18T16:30:06Z</date><key>state</key><integer>1</integer>")), 0o600))

			d, ok := ReadDevice(folder)
			require.True(t, ok)
			assert.False(t, d.LastBooted.IsZero(), "a device that booted is read as never booted")
			assert.Equal(t, "2024-09-18", d.LastBooted.Format("2006-01-02"))
		})
	}
}
