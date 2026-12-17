package envtest

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// attachImage creates and mounts a small disk image at <temp>/mnt.
func attachImage(t *testing.T) (attachedImage, string) {
	t.Helper()

	if testing.Short() {
		t.Skip("mounts a disk image with hdiutil")
	}

	dir := t.TempDir()
	file := filepath.Join(dir, "held.dmg")
	mount := filepath.Join(dir, "mnt")
	Mkdir(t, mount)

	out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "create", "-size", "8m", "-fs", "HFS+",
		"-volname", "broomtest", file).CombinedOutput()
	if err != nil {
		t.Skipf("cannot create a disk image: %v: %s", err, out)
	}

	out, err = exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "attach", "-nobrowse",
		"-mountpoint", mount, file).CombinedOutput()
	if err != nil {
		t.Skipf("cannot mount a disk image: %v: %s", err, out)
	}

	image, err := imageAt(mount)
	require.NoError(t, err)
	require.NotEmpty(t, image.devices, "the image is found by what is mounted at once")

	// Whatever is mounted there when the test ends goes, even when the
	// test failed half-way.
	t.Cleanup(func() {
		if now, err := imageAt(mount); err == nil && len(now.devices) > 0 {
			_ = exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force",
				now.devices[0]).Run()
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

	_, err = detachImage(t, mount)
	require.ErrorIs(t, err, ErrVolumeHeld)
	assert.Contains(t, err.Error(), "this test process")

	attached, mounted := imageState(image)
	assert.True(t, attached && mounted, "nothing was forced")

	require.NoError(t, held.Close())

	_, err = detachImage(t, mount)
	require.NoError(t, err)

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

	_, err = detachImage(t, mount)
	require.NoError(t, err)

	attached, _ := imageState(image)
	assert.False(t, attached)
}

// Right after an attach, the image is found from what the kernel says
// is mounted, before the list of hdiutil says where.
func TestAnImageIsFoundAtOnceAfterItIsAttachedAgain(t *testing.T) {
	image, mount := attachImage(t)

	_, err := detachImage(t, mount)
	require.NoError(t, err)

	out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "attach", "-nobrowse",
		"-mountpoint", mount, image.path).CombinedOutput()
	require.NoError(t, err, string(out))

	again, err := detachImage(t, mount)
	require.NoError(t, err)
	assert.Equal(t, image.path, again.path)

	attached, _ := imageState(again)
	assert.False(t, attached)
}

// A folder where nothing is mounted is nothing to do.
func TestNoImageAtTheMountPoint(t *testing.T) {
	if testing.Short() {
		t.Skip("runs hdiutil")
	}

	image, err := detachImage(t, t.TempDir())
	require.NoError(t, err)
	assert.Empty(t, image.devices)
}
