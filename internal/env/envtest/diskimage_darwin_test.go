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

// attachImage creates and mounts a small disk image with the given
// filesystem at <temp>/mnt.
func attachImage(t *testing.T, fs string) (diskImage, string, string) {
	t.Helper()

	if testing.Short() {
		t.Skip("mounts a disk image with hdiutil")
	}

	dir := t.TempDir()
	file := filepath.Join(dir, "held.dmg")
	mount := filepath.Join(dir, "mnt")
	Mkdir(t, mount)

	out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "create", "-size", "40m", "-fs", fs,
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
	require.True(t, image.attached(), "the image is found by what is mounted, at once")

	// Whatever is mounted there when the test ends goes, even when the
	// test failed half-way.
	t.Cleanup(func() {
		if now, err := imageAt(mount); err == nil && now.attached() {
			_ = exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", now.store).Run()
		}
	})

	return image, mount, file
}

// A file this process left open on the volume is a leak: the detach
// names it, and does not force its way past it.
func TestADescriptorLeftOpenOnTheVolumeIsNamed(t *testing.T) {
	image, mount, _ := attachImage(t, "HFS+")

	Write(t, filepath.Join(mount, "held.bin"), 10)

	held, err := os.Open(filepath.Join(mount, "held.bin"))
	require.NoError(t, err)

	_, err = detachImage(t, mount)
	require.ErrorIs(t, err, ErrVolumeHeld)
	assert.Contains(t, err.Error(), "this test process")

	assert.True(t, image.mounted(), "nothing was forced")

	require.NoError(t, held.Close())

	_, err = detachImage(t, mount)
	require.NoError(t, err)
	assert.False(t, image.attached(), "once let go of, it detaches")
}

// What another process holds on the volume is not a leak of the test:
// the detach gets past it.
func TestAVolumeHeldByAnotherProcessIsDetached(t *testing.T) {
	image, mount, _ := attachImage(t, "HFS+")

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
	assert.False(t, image.attached())
}

// Right after an attach, the image is found from what the kernel says
// is mounted; once it is attached again it is another disk.
func TestAnImageIsFoundAtOnceAfterItIsAttachedAgain(t *testing.T) {
	for _, fs := range []string{"HFS+", "APFS"} {
		t.Run(fs, func(t *testing.T) {
			image, mount, file := attachImage(t, fs)

			_, err := detachImage(t, mount)
			require.NoError(t, err)
			assert.False(t, image.attached())

			out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "attach", "-nobrowse",
				"-mountpoint", mount, file).CombinedOutput()
			require.NoError(t, err, string(out))

			again, err := detachImage(t, mount)
			require.NoError(t, err)
			assert.NotZero(t, again.node)
			assert.False(t, again.attached())
		})
	}
}

// A folder where nothing is mounted is nothing to do.
func TestNoImageAtTheMountPoint(t *testing.T) {
	if testing.Short() {
		t.Skip("runs hdiutil")
	}

	image, err := detachImage(t, t.TempDir())
	require.NoError(t, err)
	assert.Empty(t, image.store)
}
