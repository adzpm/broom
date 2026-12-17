package envtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/plist"
)

// Taking off a disk image a test attached (macOS, hdiutil).
//
// A detach is two steps: the volume is unmounted, then the disk is
// ejected. They fail for different reasons, and are treated apart:
//
//   - The unmount is refused while something holds the volume: an open
//     file or folder on it. When that is this process, where broom's code
//     runs in a test, it is a leak: before anything is tried, the
//     descriptors of this process are looked at, and one that is open on
//     the volume fails the test and is named. What other processes hold
//     (the system looks at a volume that was just written to) is not the
//     test's to wait for: the unmount is forced, as it always was.
//   - The eject is refused while a process holds the disk device itself,
//     after the volume is gone. On the runners that is storagekitd, the
//     daemon behind Disk Utility, which opens the raw device of the disks
//     it looks at when disks come and go (other tests attach images at
//     the same time) and lets go after a moment: from a few milliseconds
//     to a few seconds on a loaded runner. Force does not get past it,
//     a test cannot keep it away, and cannot see it either (lsof of a
//     root process needs root). So the eject waits for it: it is asked
//     again until it gets through, for imageRelease at most, and only
//     while the volume is unmounted, the image still attached and the
//     answer EBUSY. Any other failure comes back at once.

// imageRelease bounds the wait for the system to let go of an unmounted
// disk; imagePoll is how often the eject is asked again meanwhile. The
// longest hold measured on the runners was 8 seconds.
const (
	imageRelease = 60 * time.Second
	imagePoll    = 100 * time.Millisecond
)

// imageLimits bounds what is read of the list of attached images.
var imageLimits = plist.Limits{Size: 8 << 20, Depth: 16, Nodes: 200_000} //nolint:gochecknoglobals,mnd // a fixed bound

// ErrVolumeHeld is a volume that this process still holds when the test
// is done with it, or that stayed mounted after a forced unmount.
var ErrVolumeHeld = errors.New("the volume is still in use")

// ErrStillAttached is a disk image that hdiutil said it detached, and
// that is attached all the same.
var ErrStillAttached = errors.New("the disk image is still attached")

// DetachImage takes off the disk image mounted at mount; see above. A
// mount point that no image is mounted at is left as it is.
func DetachImage(tb testing.TB, mount string) {
	tb.Helper()

	if err := detachImage(tb, mount); err != nil {
		// What the test leaves behind is cleaned up all the same: a
		// failed test must not leave an image attached on the machine.
		if _, device, _ := imageAt(mount); device != "" {
			_ = exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", device).Run()
		}

		tb.Fatalf("detach the disk image at %s: %v", mount, err)
	}
}

func detachImage(tb testing.TB, mount string) error {
	image, device, err := imageAt(mount)
	if err != nil || image == "" {
		return err
	}

	if held := heldOn(mount); len(held) > 0 {
		return fmt.Errorf("%w: this test process has descriptors open on it: %s", ErrVolumeHeld,
			strings.Join(held, ", "))
	}

	detach := func() error {
		out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", device).CombinedOutput()
		if err != nil {
			return fmt.Errorf("hdiutil detach %s: %w: %s", device, err, strings.TrimSpace(string(out)))
		}

		return nil
	}

	err = detach()
	start := time.Now()

	if first := err; first != nil {
		defer func() { noteWait(tb, start, first, err) }() // TEMPORARY
	}

	diagnosed := false // TEMPORARY

	for deadline := time.Now().Add(imageRelease); err != nil && time.Now().Before(deadline); {
		attached, mounted := imageState(image)

		switch {
		case !attached:
			err = nil

			return nil
		case mounted || !busy(err):
			// Not even force unmounted it, or it is not the system
			// holding the disk: not something to wait for.
			if mounted {
				return fmt.Errorf("%w: %w", ErrVolumeHeld, err)
			}

			return err
		}

		if !diagnosed { // TEMPORARY
			diagnosed = true
			BusyDiag(tb, "eject (helper)", []byte(err.Error()), err, false)
		}

		time.Sleep(imagePoll)

		err = detach()
	}

	if err != nil {
		return fmt.Errorf("the disk stayed busy for %v after its volume was unmounted: %w", imageRelease, err)
	}

	if attached, _ := imageState(image); attached {
		return fmt.Errorf("%w: hdiutil detach %s reported success", ErrStillAttached, device)
	}

	return nil
}

// busy reports whether hdiutil failed because something still uses the
// volume or the disk: its exit status is the number of the system error,
// EBUSY. The words it prints come in the language of the user.
func busy(err error) bool {
	var exit *exec.ExitError

	return errors.As(err, &exit) && exit.ExitCode() == int(unix.EBUSY)
}

// heldOn lists the descriptors of this process that are open on the
// volume mounted at mount.
func heldOn(mount string) []string {
	var volume unix.Stat_t
	if unix.Stat(mount, &volume) != nil {
		return nil
	}

	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		return nil
	}

	var held []string

	for _, entry := range entries {
		fd, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}

		var st unix.Stat_t
		if unix.Fstat(fd, &st) == nil && st.Dev == volume.Dev {
			held = append(held, fmt.Sprintf("descriptor %d (inode %d)", fd, st.Ino))
		}
	}

	return held
}

// attachedImage is one disk image in the list hdiutil keeps.
type attachedImage struct {
	path     string
	devices  []string
	mountsAt []string
}

// attachedImages lists the disk images attached now.
func attachedImages() ([]attachedImage, error) {
	out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "info", "-plist").Output()
	if err != nil {
		return nil, fmt.Errorf("hdiutil info: %w", err)
	}

	root, err := plist.DecodeDict(out, imageLimits)
	if err != nil {
		return nil, fmt.Errorf("hdiutil info: %w", err)
	}

	list, _ := root["images"].([]any)
	images := make([]attachedImage, 0, len(list))

	for _, item := range list {
		dict, _ := item.(map[string]any)
		path, _ := dict["image-path"].(string)
		entities, _ := dict["system-entities"].([]any)
		image := attachedImage{path: path}

		for _, entity := range entities {
			e, _ := entity.(map[string]any)

			if device, ok := e["dev-entry"].(string); ok {
				image.devices = append(image.devices, device)
			}

			if at, ok := e["mount-point"].(string); ok {
				image.mountsAt = append(image.mountsAt, at)
			}
		}

		images = append(images, image)
	}

	return images, nil
}

// imageAt returns the path and the whole-disk device of the image whose
// volume is mounted at mount, or no path when there is none.
func imageAt(mount string) (string, string, error) {
	want := resolved(mount)

	images, err := attachedImages()
	if err != nil {
		return "", "", err
	}

	for _, image := range images {
		for _, at := range image.mountsAt {
			if resolved(at) == want && image.path != "" && len(image.devices) > 0 {
				return image.path, image.devices[0], nil
			}
		}
	}

	return "", "", nil
}

// imageState says whether an image is attached, and whether any of its
// volumes is mounted. When the list cannot be read it says attached and
// mounted, which ends a wait.
func imageState(path string) (bool, bool) {
	images, err := attachedImages()
	if err != nil {
		return true, true
	}

	for _, image := range images {
		if image.path == path {
			return true, len(image.mountsAt) > 0
		}
	}

	return false, false
}

func resolved(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}

	return filepath.Clean(path)
}
