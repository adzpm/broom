package envtest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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

// ErrNoImage is a volume that is not on a disk image hdiutil knows.
var ErrNoImage = errors.New("no disk image hdiutil knows")

// DetachImage takes off the disk image mounted at mount; see above.
// Where nothing is mounted at mount, there is nothing to do.
func DetachImage(tb testing.TB, mount string) {
	tb.Helper()

	image, err := detachImage(tb, mount)
	if err != nil {
		// What the test leaves behind is cleaned up all the same: a
		// failed test must not leave an image attached on the machine.
		if len(image.devices) > 0 {
			_ = exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force",
				image.devices[0]).Run()
		}

		tb.Fatalf("detach the disk image at %s: %v", mount, err)
	}
}

func detachImage(tb testing.TB, mount string) (attachedImage, error) {
	tb.Helper()

	image, err := imageAt(mount)
	if err != nil || len(image.devices) == 0 {
		return image, err
	}

	if held := heldOn(mount); len(held) > 0 {
		return image, fmt.Errorf("%w: this test process has descriptors open on it: %s", ErrVolumeHeld,
			strings.Join(held, ", "))
	}

	device := image.devices[0]

	detach := func() error {
		out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force",
			device).CombinedOutput()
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

	for deadline := time.Now().Add(imageRelease); err != nil && time.Now().Before(deadline); {
		attached, mounted := imageState(image)

		switch {
		case !attached:
			err = nil

			return image, nil
		case mounted:
			return image, fmt.Errorf("%w: %w", ErrVolumeHeld, err)
		case !busy(err):
			return image, err
		}

		// Unmounted, attached, and the disk busy: the system has it.
		time.Sleep(imagePoll)

		err = detach()
	}

	if err != nil {
		return image, fmt.Errorf("the disk stayed busy for %v after its volume was unmounted: %w", imageRelease, err)
	}

	if attached, _ := imageState(image); attached {
		return image, fmt.Errorf("%w: hdiutil detach %s reported success", ErrStillAttached, device)
	}

	return image, nil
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

// attachedImage is one disk image in the list hdiutil keeps: its file
// and its devices, the whole image first.
type attachedImage struct {
	path    string
	devices []string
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
		}

		images = append(images, image)
	}

	return images, nil
}

// wholeDisk is the whole-disk device of a device: /dev/disk5 of
// /dev/disk5s1.
var wholeDisk = regexp.MustCompile(`^/dev/disk\d+`)

// imageAt returns the image whose volume is mounted at mount, or none
// when nothing is mounted there. What is mounted is asked of the
// kernel: the list hdiutil keeps says where a volume is mounted only
// once Disk Arbitration has caught up, a moment after an attach.
func imageAt(mount string) (attachedImage, error) {
	var st unix.Statfs_t

	switch err := unix.Statfs(mount, &st); {
	case errors.Is(err, unix.ENOENT):
		// The mount point itself is gone: nothing is mounted there.
		return attachedImage{}, nil
	case err != nil:
		return attachedImage{}, fmt.Errorf("statfs %s: %w", mount, err)
	case resolved(unix.ByteSliceToString(st.Mntonname[:])) != resolved(mount):
		return attachedImage{}, nil
	}

	from := unix.ByteSliceToString(st.Mntfromname[:])
	disk := wholeDisk.FindString(from)

	images, err := attachedImages()
	if err != nil {
		return attachedImage{}, err
	}

	for _, image := range images {
		if disk != "" && slices.Contains(image.devices, disk) {
			return image, nil
		}
	}

	return attachedImage{}, fmt.Errorf("%w: %s is mounted from %s", ErrNoImage, mount, from)
}

// imageState says whether an image is still attached, and whether any
// of its volumes is still mounted. When that cannot be read it says
// attached and mounted, which ends a wait.
func imageState(image attachedImage) (bool, bool) {
	images, err := attachedImages()
	if err != nil {
		return true, true
	}

	attached := slices.ContainsFunc(images, func(i attachedImage) bool {
		return i.path == image.path && len(i.devices) > 0 && i.devices[0] == image.devices[0]
	})
	if !attached {
		return false, false
	}

	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return true, true
	}

	mounts := make([]unix.Statfs_t, n)

	n, err = unix.Getfsstat(mounts, unix.MNT_NOWAIT)
	if err != nil {
		return true, true
	}

	for _, m := range mounts[:n] {
		disk := wholeDisk.FindString(unix.ByteSliceToString(m.Mntfromname[:]))
		if disk != "" && slices.Contains(image.devices, disk) {
			return true, true
		}
	}

	return true, false
}

func resolved(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}

	return filepath.Clean(path)
}
