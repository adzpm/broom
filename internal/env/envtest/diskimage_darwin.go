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
//     test's to wait for: the unmount is forced, as it always was. On
//     the runners that is Time Machine, whose backupd-helper writes a
//     test file on a volume that holds a Backups.backupdb.
//   - The eject is refused while a process holds the disk device itself,
//     after the volume is gone. On the runners that is storagekitd, the
//     daemon behind Disk Utility, which opens the raw device of the disks
//     it looks at when disks come and go (other tests attach images at
//     the same time) and lets go after a while: from a few milliseconds
//     to half a minute on a loaded runner. Force does not get past it,
//     a test cannot keep it away, and cannot see it either (lsof of a
//     root process needs root). So the eject waits for it: it is asked
//     again until it gets through, for imageRelease at most, and only
//     while the volume is unmounted, the image still attached and the
//     answer EBUSY. Any other failure comes back at once.

// imageRelease bounds the wait for the system to let go of an unmounted
// disk; imagePoll is how often the eject is asked again meanwhile. The
// longest hold measured on the runners, with the whole suite running,
// was 28 seconds.
const (
	imageRelease = 60 * time.Second
	imagePoll    = 100 * time.Millisecond
)

// infoLimits bounds what is read of what diskutil says of a disk.
var infoLimits = plist.Limits{Size: 1 << 20, Depth: 16, Nodes: 20_000} //nolint:gochecknoglobals,mnd // a fixed bound

// ErrVolumeHeld is a volume that this process still holds when the test
// is done with it, or that stayed mounted after a forced unmount.
var ErrVolumeHeld = errors.New("the volume is still in use")

// ErrNoImage is a volume that is not on a disk image.
var ErrNoImage = errors.New("not on a disk image")

// Image is an attached disk image, as the kernel and Disk Arbitration
// know it. The list hdiutil keeps (hdiutil info) is not asked: on a
// loaded runner it lags behind, and misses images that are mounted
// while it still lists some that are gone.
type Image struct {
	// disk is the whole disk the volume is mounted from: the image
	// itself, or for APFS the container made from it.
	disk string
	// store is the image's own disk: the same as disk, or for APFS the
	// physical store of the container.
	store string
	// node and diskNode are the inodes of the device nodes of store and
	// disk. Device numbers are reused as soon as an image goes; the node
	// of a new disk is a new one, so they tell the image apart from the
	// next one.
	node, diskNode uint64
}

// ImageAt returns the disk image whose volume is mounted at mount. It
// fails the test when none is.
func ImageAt(tb testing.TB, mount string) Image {
	tb.Helper()

	image, err := imageAt(mount)
	if err == nil && image.store == "" {
		err = fmt.Errorf("%w: nothing is mounted at %s", ErrNoImage, mount)
	}

	if err != nil {
		tb.Fatalf("the disk image at %s: %v", mount, err)
	}

	return image
}

// DetachImage takes off the disk image mounted at mount; see above.
// Where nothing is mounted at mount, there is nothing to do.
func DetachImage(tb testing.TB, mount string) {
	tb.Helper()

	image, err := imageAt(mount)
	if err != nil {
		tb.Fatalf("the disk image at %s: %v", mount, err)
	}

	if image.store != "" {
		image.Detach(tb)
	}
}

// Detach takes the image off, wherever its volumes are mounted now (a
// test may have moved a mount point); see above. An image that is gone
// already is left as it is.
func (d Image) Detach(tb testing.TB) {
	tb.Helper()

	if err := d.detach(); err != nil {
		// What the test leaves behind is cleaned up all the same: a
		// failed test must not leave an image attached on the machine.
		d.forget()

		tb.Fatalf("detach the disk image %s: %v", d.store, err)
	}
}

// forget takes the image off by force, wherever it is mounted, without
// asking what holds it: for a test that failed.
func (d Image) forget() {
	for _, at := range d.mountPoints() {
		_ = exec.CommandContext(context.Background(), "/sbin/umount", "-f", at).Run()
	}

	if d.attached() {
		_ = exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force", d.store).Run()
	}
}

// detachImage takes off the image mounted at mount, and says which it
// was.
func detachImage(mount string) (Image, error) {
	image, err := imageAt(mount)
	if err != nil || image.store == "" {
		return image, err
	}

	return image, image.detach()
}

func (d Image) detach() error {
	if !d.attached() {
		return nil
	}

	for _, at := range d.mountPoints() {
		if held := heldOn(at); len(held) > 0 {
			return fmt.Errorf("%w: this test process has descriptors open on %s: %s", ErrVolumeHeld, at,
				strings.Join(held, ", "))
		}
	}

	// Unmounted where the kernel says the volumes are now: Disk
	// Arbitration, which hdiutil asks to unmount, goes by the path it
	// mounted them at, and refuses when a test has moved the folder.
	// What this leaves mounted, hdiutil tries again below.
	for _, at := range d.mountPoints() {
		_ = exec.CommandContext(context.Background(), "/sbin/umount", "-f", at).Run()
	}

	detach := func() error {
		out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", "detach", "-force",
			d.store).CombinedOutput()
		if err != nil {
			return fmt.Errorf("hdiutil detach %s: %w: %s", d.store, err, strings.TrimSpace(string(out)))
		}

		return nil
	}

	err := detach()

	for deadline := time.Now().Add(imageRelease); err != nil && time.Now().Before(deadline); {
		switch {
		case len(d.mountPoints()) > 0:
			return fmt.Errorf("%w: %w", ErrVolumeHeld, err)
		case !d.attached():
			return nil
		case !busy(err):
			return err
		}

		// Unmounted, attached, and the disk busy: the system has it.
		time.Sleep(imagePoll)

		err = detach()
	}

	if err != nil {
		return fmt.Errorf("the disk stayed busy for %v after its volume was unmounted: %w", imageRelease, err)
	}

	if at := d.mountPoints(); len(at) > 0 {
		return fmt.Errorf("%w: hdiutil detach %s reported success, and it is mounted at %v", ErrVolumeHeld,
			d.store, at)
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

// wholeDisk is the whole-disk device of a device: /dev/disk5 of
// /dev/disk5s1, disk5 of disk5s1.
var wholeDisk = regexp.MustCompile(`^(/dev/)?disk\d+`)

// imageAt returns the disk image whose volume is mounted at mount, or
// none when nothing is mounted there.
func imageAt(mount string) (Image, error) {
	var st unix.Statfs_t

	switch err := unix.Statfs(mount, &st); {
	case errors.Is(err, unix.ENOENT):
		// The mount point itself is gone: nothing is mounted there.
		return Image{}, nil
	case err != nil:
		return Image{}, fmt.Errorf("statfs %s: %w", mount, err)
	case resolved(unix.ByteSliceToString(st.Mntonname[:])) != resolved(mount):
		return Image{}, nil
	}

	from := unix.ByteSliceToString(st.Mntfromname[:])

	disk := wholeDisk.FindString(from)
	if disk == "" {
		return Image{}, fmt.Errorf("%w: %s is mounted from %s", ErrNoImage, mount, from)
	}

	info, err := diskInfo(disk)
	if err != nil {
		return Image{}, err
	}

	store := disk

	if stores, ok := info["APFSPhysicalStores"].([]any); ok && len(stores) > 0 {
		first, _ := stores[0].(map[string]any)
		name, _ := first["APFSPhysicalStore"].(string)
		store = "/dev/" + wholeDisk.FindString(name)

		if info, err = diskInfo(store); err != nil {
			return Image{}, err
		}
	}

	if protocol, _ := info["BusProtocol"].(string); protocol != "Disk Image" {
		return Image{}, fmt.Errorf("%w: %s is mounted from %s, a disk of %q", ErrNoImage, mount, store, protocol)
	}

	var node, diskNode unix.Stat_t
	if err := unix.Stat(store, &node); err != nil {
		return Image{}, fmt.Errorf("stat %s: %w", store, err)
	}

	if err := unix.Stat(disk, &diskNode); err != nil {
		return Image{}, fmt.Errorf("stat %s: %w", disk, err)
	}

	return Image{disk: disk, store: store, node: node.Ino, diskNode: diskNode.Ino}, nil
}

// diskInfo is what Disk Arbitration says of a disk.
func diskInfo(disk string) (map[string]any, error) {
	out, err := exec.CommandContext(context.Background(), "/usr/sbin/diskutil", "info", "-plist", disk).Output()
	if err != nil {
		return nil, fmt.Errorf("diskutil info %s: %w", disk, err)
	}

	info, err := plist.DecodeDict(out, infoLimits)
	if err != nil {
		return nil, fmt.Errorf("diskutil info %s: %w", disk, err)
	}

	return info, nil
}

// attached reports whether the image is still attached: its device node
// is still the one it had.
func (d Image) attached() bool {
	return d.store != "" && sameNode(d.store, d.node)
}

// sameNode reports whether the device node at path is the one with inode
// ino.
func sameNode(path string, ino uint64) bool {
	var st unix.Stat_t

	return unix.Stat(path, &st) == nil && st.Ino == ino
}

// mountPoints lists where the volumes of the image are mounted now.
// Only asked while the image is attached, when its disks are still its
// own; when the table of mounts cannot be read it says "somewhere".
func (d Image) mountPoints() []string {
	if !d.attached() {
		return nil
	}

	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return []string{"(the table of mounts could not be read)"}
	}

	mounts := make([]unix.Statfs_t, n)

	n, err = unix.Getfsstat(mounts, unix.MNT_NOWAIT)
	if err != nil {
		return []string{"(the table of mounts could not be read)"}
	}

	// The container of an APFS image may be gone, and its number taken
	// by another image, while the image itself is still attached.
	disks := []string{d.store}
	if d.disk != d.store && sameNode(d.disk, d.diskNode) {
		disks = append(disks, d.disk)
	}

	var at []string

	for _, m := range mounts[:n] {
		if slices.Contains(disks, wholeDisk.FindString(unix.ByteSliceToString(m.Mntfromname[:]))) {
			at = append(at, unix.ByteSliceToString(m.Mntonname[:]))
		}
	}

	return at
}

func resolved(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}

	return filepath.Clean(path)
}
