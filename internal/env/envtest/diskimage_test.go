package envtest

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// attachImage creates and mounts a small disk image at dir/mnt.
func attachImage(t *testing.T) (string, string) {
	t.Helper()

	if runtime.GOOS != "darwin" || testing.Short() {
		t.Skip("mounts a disk image with hdiutil")
	}

	dir := t.TempDir()
	image := filepath.Join(dir, "held.dmg")
	mount := filepath.Join(dir, "mnt")
	Mkdir(t, mount)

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
		if _, device, _ := imageAt(mount); device != "" {
			_ = exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", device).Run()
		}
	})

	return image, mount
}

// A file this process left open on the volume is a leak: the detach
// names it, and does not force its way past it.
func TestADescriptorLeftOpenOnTheVolumeIsNamed(t *testing.T) {
	image, mount := attachImage(t)

	Write(t, filepath.Join(mount, "held.bin"), 10)

	held, err := os.Open(filepath.Join(mount, "held.bin"))
	require.NoError(t, err)

	err = detachImage(t, mount)
	require.ErrorIs(t, err, ErrVolumeHeld)
	assert.Contains(t, err.Error(), "this test process")

	attached, mounted := imageState(image)
	assert.True(t, attached && mounted, "nothing was forced")

	require.NoError(t, held.Close())
	require.NoError(t, detachImage(t, mount))

	attached, _ = imageState(image)
	assert.False(t, attached, "once let go of, it detaches")
}

// What another process holds on the volume is not a leak of the test:
// the detach gets past it.
func TestAVolumeHeldByAnotherProcessIsDetached(t *testing.T) {
	image, mount := attachImage(t)

	Write(t, filepath.Join(mount, "held.bin"), 10)

	// The shell holds the file open on its descriptor 3, says so, and
	// keeps it until its standard input closes.
	holder := exec.CommandContext(t.Context(), "/bin/sh", "-c", `exec 3<"$1"; echo open; read -r _; exit 0`, "sh",
		filepath.Join(mount, "held.bin"))
	stdin, err := holder.StdinPipe()
	require.NoError(t, err)

	ready, err := holder.StdoutPipe()
	require.NoError(t, err)

	require.NoError(t, holder.Start())

	defer func() {
		_ = stdin.Close()
		_ = holder.Wait()
	}()

	line, err := bufio.NewReader(ready).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "open\n", line, "the holder opened the file")

	require.NoError(t, detachImage(t, mount))

	attached, _ := imageState(image)
	assert.False(t, attached)
}

// A mount point where no image is mounted is nothing to do.
func TestNoImageAtTheMountPoint(t *testing.T) {
	if runtime.GOOS != "darwin" || testing.Short() {
		t.Skip("runs hdiutil")
	}

	require.NoError(t, detachImage(t, t.TempDir()))
}
