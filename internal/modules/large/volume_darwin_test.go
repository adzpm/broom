package large

// A real second filesystem, from a disk image created, mounted (no
// sudo), detached and deleted inside the test's temporary directory.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env/envtest"
)

// The scan does not enter a volume mounted below the home directory,
// and lists nothing that lies on it.
func TestScanStaysOffAMountedVolume(t *testing.T) {
	if runtime.GOOS != "darwin" || testing.Short() {
		t.Skip("mounts a disk image with hdiutil")
	}

	e := envtest.New(t)

	mount := e.HomePath("Documents", "Mounted")
	image := filepath.Join(e.Root, "volume.dmg")

	envtest.Mkdir(t, mount)

	out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "create", "-size", "8m", "-fs", "HFS+",
		"-volname", "broomtest", image).CombinedOutput()
	if err != nil {
		t.Skipf("cannot create a disk image: %v: %s", err, out)
	}

	out, err = exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "attach", "-nobrowse",
		"-mountpoint", mount, image).CombinedOutput()
	if err != nil {
		t.Skipf("cannot mount a disk image: %v: %s", err, out)
	}

	t.Cleanup(func() {
		out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", mount).CombinedOutput()
		envtest.BusyDiag(t, "cleanup", out, err, true)
		_ = os.Remove(image)
	})

	onVolume := filepath.Join(mount, "sub", "on-volume.mov")
	envtest.Write(t, onVolume, 256*kb)
	require.NoError(t, os.Chtimes(onVolume, longAgo, longAgo))

	local := file(t, e, "Documents/local.mov", 256*kb, longAgo)

	res := run(t, e, config.Config{}, small)
	found := paths(res.findings())

	assert.Contains(t, found, local)
	assert.NotContains(t, found, onVolume, "a file on another volume is listed")
	assert.NotContains(t, found, image, "outside the home")
}
