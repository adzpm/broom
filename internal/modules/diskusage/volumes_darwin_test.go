package diskusage

// Tests from the independent review of pull request #3, kept: each one
// states what a safe module does, on real disk images.
// Everything happens inside the test's temporary directory, on disk
// images created there and detached afterwards.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/modules/junk"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

var volDevice = regexp.MustCompile(`/dev/disk\d+`)

// volImage creates a disk image inside dir (not attached).
func volImage(t *testing.T, dir, name, fs string) string {
	t.Helper()

	if runtime.GOOS != "darwin" || testing.Short() {
		t.Skip("mounts a disk image with hdiutil")
	}

	image := filepath.Join(dir, name+".dmg")

	out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "create", "-size", "40m", "-fs", fs,
		"-volname", name, image).CombinedOutput()
	if err != nil {
		t.Skipf("cannot create a disk image: %v: %s", err, out)
	}

	return image
}

// volAttach mounts image at mount and returns a function that
// detaches it by device, wherever the mount point went meanwhile.
func volAttach(t *testing.T, image, mount string, options ...string) func() {
	t.Helper()

	envtest.Mkdir(t, mount)

	args := append([]string{"attach", "-nobrowse", "-mountpoint", mount}, options...)

	out, err := exec.CommandContext(context.Background(), "/usr/bin/hdiutil", append(args, image)...).CombinedOutput()
	if err != nil {
		t.Skipf("cannot mount a disk image: %v: %s", err, out)
	}

	// An APFS image shows up as two devices: the image, and the
	// container made from it, which holds the volume.
	devices := volDevice.FindAllString(string(out), -1)
	require.NotEmpty(t, devices, string(out))

	done := false
	detach := func() {
		if done {
			return
		}

		done = true

		// A mount point that was renamed (that is what one of these tests
		// is about) is no longer where hdiutil left it: unmount it where
		// it is now, then let go of the image.
		for _, device := range devices {
			for _, at := range volMountedAt(device) {
				_ = exec.CommandContext(context.Background(), "/sbin/umount", at).Run()
			}
		}

		// An image that stays attached is not something to pass over: the
		// test that goes on would look at the wrong volume, and the image
		// would outlive its temporary directory.
		diagT = t
		err := volDetach(devices, volPatience)
		diagT = nil
		if err != nil {
			t.Errorf("the disk image is still attached: %v", err)
		}
	}

	t.Cleanup(detach)

	return detach
}

var errStillMounted = errors.New("still mounted")

// diagT is the test a detach is for (TEMPORARY, the measuring job).
var diagT testing.TB

// volPatience is how long a detach waits, attempt by attempt, for a
// volume the system calls busy before it uses force.
var volPatience = []time.Duration{250 * time.Millisecond, 500 * time.Millisecond, time.Second}

// volForceWindow is how long a forced detach that still hears "busy"
// is tried again, volForcePause apart.
const (
	volForceWindow = 30 * time.Second
	volForcePause  = 500 * time.Millisecond
)

// volBusy reports whether hdiutil failed because something still uses
// the volume. Its exit status says so: it is the number of the system
// error, EBUSY. The words it prints ("Resource busy") are not looked
// at: they come in the language of the user.
func volBusy(err error) bool {
	var exit *exec.ExitError

	return errors.As(err, &exit) && exit.ExitCode() == int(unix.EBUSY)
}

// volDetach lets go of a disk image by its devices (the first is the
// image itself).
//
// A volume that was mounted a moment ago is looked at by the system
// (Spotlight, the file events daemon), and for as long as that lasts
// hdiutil answers that the resource is busy. That passes by itself, so the
// detach is tried again after each wait; if the volume is busy still,
// it is detached by force, which is what a test wants of a volume it
// made, and force is tried again for a while if it hears "busy" too.
// Any other failure is not waited on and not forced: it comes
// back as it is, with what hdiutil said. And a detach that reports
// success is believed only when nothing of the image is mounted any
// more.
func volDetach(devices []string, waits []time.Duration) error {
	device := devices[0]

	run := func(args ...string) ([]byte, error) {
		return exec.CommandContext(context.Background(), "/usr/bin/hdiutil", append(args, device)...).CombinedOutput()
	}

	out, err := run("detach")
	if diagT != nil {
		envtest.BusyDiag(diagT, "plain detach", out, err, false)
	}

	for _, wait := range waits {
		if !volBusy(err) {
			break
		}

		time.Sleep(wait)

		out, err = run("detach")
	}

	// Force itself can meet "busy" while the system is still letting go
	// of what it held on the volume (a file event, an index): it is
	// tried again, for a bounded time, and only then is it a failure.
	for deadline := time.Now().Add(volForceWindow); volBusy(err); {
		out, err = run("detach", "-force")

		if !volBusy(err) || time.Now().After(deadline) {
			break
		}

		time.Sleep(volForcePause)
	}

	if err != nil {
		return fmt.Errorf("hdiutil detach %s: %w: %s", device, err, strings.TrimSpace(string(out)))
	}

	for _, d := range devices {
		if at := volMountedAt(d); len(at) > 0 {
			return fmt.Errorf("%w: hdiutil detach %s reported success, and %s is still mounted at %v",
				errStillMounted, device, d, at)
		}
	}

	return nil
}

// A volume in use is "busy" for as long as it is in use: here a file
// on it is held open, which no wait ends. The detach gets through all
// the same, and the volume is gone afterwards.
func TestDetachGetsPastABusyVolume(t *testing.T) {
	dir := t.TempDir()
	mount := filepath.Join(dir, "mnt")
	detach := volAttach(t, volImage(t, dir, "busy", "HFS+"), mount)

	envtest.Write(t, filepath.Join(mount, "held.bin"), 4096)

	held, err := os.Open(filepath.Join(mount, "held.bin"))
	require.NoError(t, err)

	defer func() { _ = held.Close() }()

	// What the plain command says about it, so that the test is about
	// the failure it names.
	device := volDeviceOf(t, mount)

	out, err := exec.CommandContext(t.Context(), "/usr/bin/hdiutil", "detach", device).CombinedOutput()
	require.Error(t, err, "a volume with an open file does not detach without force: %s", out)
	require.True(t, volBusy(err), "and the failure is the one the helper waits on: %v: %s", err, out)

	detach()

	assert.False(t, t.Failed(), "the detach reported no failure")
	assert.Empty(t, volMountedAt(device), "and the volume is gone")

	_, err = os.Stat(filepath.Join(mount, "held.bin"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

// What is not "busy" is not retried and not forced: it is reported.
func TestDetachReportsWhatIsNotBusy(t *testing.T) {
	if runtime.GOOS != "darwin" || testing.Short() {
		t.Skip("runs hdiutil")
	}

	start := time.Now()

	err := volDetach([]string{"/dev/disk98765"}, []time.Duration{time.Minute})
	require.Error(t, err)
	assert.False(t, volBusy(errors.Unwrap(err)))
	assert.Contains(t, err.Error(), "hdiutil detach /dev/disk98765")
	assert.Less(t, time.Since(start), 30*time.Second, "it did not wait as for a busy volume")
}

// volDeviceOf returns the whole-disk device a mount point is on:
// /dev/disk5 for /dev/disk5s1.
func volDeviceOf(t *testing.T, mount string) string {
	t.Helper()

	var st unix.Statfs_t

	require.NoError(t, unix.Statfs(mount, &st))

	device := volDevice.FindString(unix.ByteSliceToString(st.Mntfromname[:]))
	require.NotEmpty(t, device)

	return device
}

// volMountedAt lists where the volumes of a device are mounted now.
func volMountedAt(device string) []string {
	n, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil
	}

	mounts := make([]unix.Statfs_t, n)

	n, err = unix.Getfsstat(mounts, unix.MNT_NOWAIT)
	if err != nil {
		return nil
	}

	var out []string

	for i := range mounts[:n] {
		from := unix.ByteSliceToString(mounts[i].Mntfromname[:])
		if strings.HasPrefix(from, device+"s") || from == device {
			out = append(out, unix.ByteSliceToString(mounts[i].Mntonname[:]))
		}
	}

	return out
}

// A folder that has another volume mounted somewhere inside is offered
// like any other: the scan marks only the mount point itself, and does
// not count what is on it. The move is one rename of the folder, so the
// mounted volume travels with it into the Trash; whatever empties the
// Trash recursively then reaches the files of that volume.
func TestAFolderWithAVolumeMountedInsideIsNotMovedToTheTrash(t *testing.T) {
	for _, fs := range []string{"HFS+", "APFS"} {
		t.Run(fs, func(t *testing.T) { folderWithAVolumeInside(t, fs) })
	}
}

func folderWithAVolumeInside(t *testing.T, fs string) {
	t.Helper()

	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())
	envtest.Write(t, e.HomePath("work", "notes.txt"), 4096)

	image := volImage(t, e.Root, "inner", fs)
	mount := e.HomePath("work", "mnt")
	volAttach(t, image, mount)

	onVolume := filepath.Join(mount, "on-the-volume.txt")
	envtest.Write(t, onVolume, 300_000)

	res := scan(t, e.Home)

	parent, r := row(t, res, "work")
	t.Logf("the row shown for ~/work: %d bytes, %d items; the volume inside holds 300000 more", r.Size, r.Items)

	f, err := finding(e, config.Config{}, trashRule(e), res, parent, r)
	if err != nil {
		return // refused by the module: safe
	}

	engine := safedelete.New(e)
	item := safedelete.Item{Rule: trashRule(e), Finding: f}

	if engine.Plan([]safedelete.Item{item})[0].Err != nil {
		return // refused by the engine: safe
	}

	results, err := engine.Execute(context.Background(), []safedelete.Item{item}, nil)
	require.NoError(t, err)
	t.Logf("outcome: %s, error: %v", results[0].Outcome, results[0].Err)

	travelled := filepath.Join(e.TrashDir(), "work", "mnt", "on-the-volume.txt")

	assert.NotEqual(t, safedelete.OutcomeTrashed, results[0].Outcome,
		"a folder with a mounted volume inside went to the Trash in one rename")
	assert.False(t, envtest.Exists(t, travelled),
		"the files of the mounted volume are now inside the Trash: %s", e.Tilde(travelled))

	if results[0].Outcome != safedelete.OutcomeTrashed {
		return
	}

	// What 'rm -rf' of the trashed folder does, inside this test's own
	// temporary directory and on this test's own disk image.
	trashed := results[0].TrashPath
	require.True(t, strings.HasPrefix(trashed, e.Root+"/"), trashed)

	_ = exec.CommandContext(context.Background(), "/bin/rm", "-rf", trashed).Run()

	assert.True(t, envtest.Exists(t, travelled),
		"emptying the Trash removed a file of the mounted volume, which the confirmation never counted")
}

// The same folder named on the command line.
func TestResolveRefusesAFolderWithAVolumeMountedInside(t *testing.T) {
	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())
	envtest.Write(t, e.HomePath("work", "notes.txt"), 4096)

	image := volImage(t, e.Root, "inner", "HFS+")
	mount := e.HomePath("work", "mnt")
	volAttach(t, image, mount)
	envtest.Write(t, filepath.Join(mount, "on-the-volume.txt"), 300_000)

	f, _, err := Module{}.Resolve(context.Background(), moduleOptions(e), e.HomePath("work"))
	require.Error(t, err, "'broom clean --module diskusage --path ~/work' accepts it, as %d bytes", f.Size)
}

// The tree remembers an entry by inode number (and, for a folder, its
// modification time): not by device, not by creation time. The stamp
// the engine checks is taken when t is pressed, so the engine compares
// the disk with itself, and "what is removed is what the user saw"
// rests on the inode number alone. A tree measured on one volume acts
// on another volume mounted at the same place later, when the numbers
// agree; on freshly made volumes filled in the same order they do.
func TestATreeOfOneVolumeDoesNotActOnAnotherMountedInItsPlace(t *testing.T) {
	e := homeFixture(t)
	mount := e.SysPath("Volumes", "Untitled")
	target := filepath.Join(mount, "data", "video.bin")

	// Two different volumes with the same name, as two sticks are.
	first := volImage(t, e.Root, "first", "HFS+")
	detach := volAttach(t, first, mount)
	envtest.Write(t, target, 8192)

	res := scan(t, mount)
	parent, r := row(t, res, "data/video.bin")
	atScan, err := safedelete.Stamp(target)
	require.NoError(t, err)
	detach()

	// The other one takes its place while the tree stays on screen.
	second := volImage(t, e.Root, "second", "HFS+")
	volAttach(t, second, mount)
	envtest.Write(t, target, 600_000)

	now, err := safedelete.Stamp(target)
	require.NoError(t, err)
	t.Logf("stamp at the scan: %+v", atScan)
	t.Logf("stamp now:         %+v", now)

	if now.Ino != atScan.Ino {
		t.Skip("the two volumes did not hand out the same inode number this time")
	}

	require.NotEqual(t, atScan, now, "the engine's own stamp tells the two apart")

	f, err := finding(e, config.Config{}, trashRule(e), res, parent, r)
	if err == nil {
		t.Logf("offered as %d bytes; on the volume now it is 600000 bytes", f.Size)

		check := safedelete.New(e).Plan([]safedelete.Item{{Rule: trashRule(e), Finding: f}})[0]
		t.Logf("the engine's verdict on the stamp taken now: %v", check.Err)

		f.Stamp = atScan
		check = safedelete.New(e).Plan([]safedelete.Item{{Rule: trashRule(e), Finding: f}})[0]
		t.Logf("the engine's verdict on the stamp of the scan: %v", check.Err)
	}

	require.Error(t, err, "the entry of a volume that was not measured is offered with the size of another")
}

// The engine keeps library packages and backup stores where they are
// when it removes a folder for good: it walks the folder and leaves
// them. A move to the Trash is one rename and looks at the names of
// the path only, so the package goes with the folder around it, while
// the package itself is refused.
func TestAFolderHoldingALibraryPackageIsTreatedLikeThePackage(t *testing.T) {
	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())
	tree(t, e.Home, map[string]int{
		"Pictures/2020/Family.photoslibrary/database/Photos.sqlite": 10_000,
		"Pictures/2020/scan.jpg":                                    10_000,
	})

	res := scan(t, e.Home)
	engine := safedelete.New(e)

	verdict := func(rel string) error {
		t.Helper()

		f, err := offer(t, e, config.Config{}, res, rel)
		require.NoError(t, err, rel)

		return engine.Plan([]safedelete.Item{{Rule: trashRule(e), Finding: f}})[0].Err
	}

	require.ErrorIs(t, verdict("Pictures/2020/Family.photoslibrary"), safedelete.ErrProtected, "the package itself")
	require.ErrorIs(t, verdict("Pictures/2020"), safedelete.ErrProtected,
		"the folder around it goes to the Trash, package included")
}

// What the review found sound on another volume. These pass.
func TestAnotherVolume(t *testing.T) {
	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())

	mount := e.SysPath("Volumes", "ext")
	image := volImage(t, e.Root, "ext", "HFS+")
	detach := volAttach(t, image, mount)

	envtest.Write(t, filepath.Join(mount, "data", "a.bin"), 8192)
	envtest.Write(t, filepath.Join(mount, "data", "b.bin"), 8192)
	envtest.Write(t, filepath.Join(mount, "Backups.backupdb", "mac", "x"), 100)
	envtest.Symlink(t, e.HomePath("Documents"), e.SysPath("Volumes", "link-to-documents"))
	envtest.Mkdir(t, e.SysPath("Volumes", "stale-folder"))

	engine := safedelete.New(e)
	rule := trashRule(e)

	assert.Equal(t, []string{mount}, volumes(e), "a link and a plain folder in Volumes are not volumes")

	// From the integration review of main: the volumes are read from the
	// table of mounts, which is asked without waiting, and no mount
	// point is looked at: every command asks this when it starts, and a
	// network volume that does not answer would hold all of them. The
	// table says what looking at each entry says.
	assert.Equal(t, statVolumes(e.Root, e.SysPath("Volumes")), mountedIn(e.Root, e.SysPath("Volumes")))
	assert.Empty(t, mountedIn(e.Root, e.SysPath("NoSuchFolder")))
	assert.Empty(t, mountedIn(e.Root, mount), "the volume is in Volumes, nothing is mounted in the volume")

	plan := func(f core.Finding) error {
		return engine.Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0].Err
	}

	t.Run("the whole-disk view does not act on a mount point", func(t *testing.T) {
		res := scan(t, e.Root)

		_, err := offer(t, e, config.Config{}, res, "Volumes/ext")
		require.ErrorIs(t, err, errMount)

		_, err = offer(t, e, config.Config{}, res, "Volumes/link-to-documents")
		require.ErrorIs(t, err, errOutside)

		_, err = offer(t, e, config.Config{}, res, "Volumes")
		require.ErrorIs(t, err, errHoldsMount, "a volume is mounted inside, so that is the first answer")

		_, err = offer(t, e, config.Config{}, res, "Users/test")
		require.ErrorIs(t, err, errOutside, "the home folder itself")

		_, err = offer(t, e, config.Config{}, res, "Users")
		require.ErrorIs(t, err, errOutside)
	})

	t.Run("the volume root and a path through a link are refused by name", func(t *testing.T) {
		for _, path := range []string{mount, e.Home, e.Root, e.SysPath("Volumes")} {
			_, _, err := Module{}.Resolve(context.Background(), moduleOptions(e), path)
			require.ErrorIs(t, err, errOutside, path)
		}

		// A link in Volumes that leads into the home folder: what is
		// resolved and listed is the real path, under the home root.
		f, _, err := Module{}.Resolve(context.Background(), moduleOptions(e),
			e.SysPath("Volumes", "link-to-documents", "report.pdf"))
		require.NoError(t, err)
		assert.Equal(t, e.HomePath("Documents", "report.pdf"), f.Path)
	})

	t.Run("backup stores stay", func(t *testing.T) {
		res := scan(t, mount)

		f, err := offer(t, e, config.Config{}, res, "Backups.backupdb")
		require.NoError(t, err)
		require.ErrorIs(t, plan(f), safedelete.ErrProtected)

		f, err = offer(t, e, config.Config{}, res, "Backups.backupdb/mac")
		require.NoError(t, err)
		require.ErrorIs(t, plan(f), safedelete.ErrProtected)
	})

	t.Run("an entry goes to the Trash of its own volume", func(t *testing.T) {
		res := scan(t, mount)

		f, err := offer(t, e, config.Config{}, res, "data/a.bin")
		require.NoError(t, err)
		require.NoError(t, plan(f))

		results, err := engine.Execute(context.Background(), []safedelete.Item{{Rule: rule, Finding: f}}, nil)
		require.NoError(t, err)
		require.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome, "%v", results[0].Err)
		assert.Equal(t, filepath.Join(mount, ".Trashes", strconv.Itoa(os.Getuid()), "a.bin"), results[0].TrashPath)

		entries, _ := os.ReadDir(e.TrashDir())
		assert.Empty(t, entries, "nothing crossed to the home volume")
	})

	t.Run("a read-only volume is refused before the confirmation", func(t *testing.T) {
		res := scan(t, mount)
		parent, r := row(t, res, "data/b.bin")

		detach()
		volAttach(t, image, mount, "-readonly")

		f, err := finding(e, config.Config{}, trashRule(e), res, parent, r)
		if err == nil {
			err = plan(f)
		}

		require.Error(t, err)
		t.Logf("read-only: %s", safedelete.Explain(err))
	})
}

// A volume whose filesystem cannot rename without replacing has no
// Trash: the entry is refused before the confirmation, not removed.
func TestAVolumeWithoutATrash(t *testing.T) {
	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())

	mount := e.SysPath("Volumes", "card")
	volAttach(t, volImage(t, e.Root, "CARD", "ExFAT"), mount)
	envtest.Write(t, filepath.Join(mount, "DCIM", "IMG_0001.MOV"), 8192)

	res := scan(t, mount)

	f, err := offer(t, e, config.Config{}, res, "DCIM/IMG_0001.MOV")
	require.NoError(t, err)

	err = safedelete.New(e).Plan([]safedelete.Item{{Rule: trashRule(e), Finding: f}})[0].Err
	require.ErrorIs(t, err, safedelete.ErrNoTrash)

	_, _, err = Module{}.Resolve(context.Background(), moduleOptions(e), filepath.Join(mount, "DCIM", "IMG_0001.MOV"))
	require.ErrorIs(t, err, safedelete.ErrNoTrash)
	assert.True(t, envtest.Exists(t, filepath.Join(mount, "DCIM", "IMG_0001.MOV")))
}

// The same in the interface: t on the folder, y on the confirmation.
// Neither the listing nor the confirmation says that a volume is
// inside; only the row of the mount point itself is marked.
func TestTheInterfaceDoesNotMoveAFolderWithAVolumeInside(t *testing.T) {
	x := newScreenFixture(t, config.Config{})
	e := x.env

	envtest.Write(t, e.HomePath("work", "notes.txt"), 4096)

	mount := e.HomePath("work", "mnt")
	volAttach(t, volImage(t, e.Root, "inner", "HFS+"), mount)
	envtest.Write(t, filepath.Join(mount, "on-the-volume.txt"), 300_000)

	x.open()
	x.at("work")

	for line := range strings.SplitSeq(x.view(), "\n") {
		if strings.Contains(line, "work/") {
			t.Logf("the listing:      %s", strings.TrimSpace(line))
		}
	}

	assert.Regexp(t, `work/\s+\[volume inside\]  \n`, x.view(), "the listing says a volume is inside")

	x.run(x.keys("t"))

	if x.s.child == nil {
		assert.Contains(t, x.view(), "Not moved: another volume is mounted inside it")

		return // refused: safe
	}

	for line := range strings.SplitSeq(x.view(), "\n") {
		if strings.Contains(line, "~/work") || strings.Contains(line, "CLEAN 1 ITEM") {
			t.Logf("the confirmation: %s", strings.TrimSpace(line))
		}
	}

	assert.Contains(t, x.view(), "volume", "the confirmation does not mention the volume inside")

	x.run(x.keys("y"))
	x.run(x.keys("esc"))

	assert.False(t, envtest.Exists(t, filepath.Join(e.TrashDir(), "work", "mnt", "on-the-volume.txt")),
		"the mounted volume went into the Trash with the folder")
}

// What the review found sound when the tree is old. These pass.
func TestAnOldTree(t *testing.T) {
	t.Run("a folder moved away with a link left in its place", func(t *testing.T) {
		x := newScreenFixture(t, config.Config{}).open()
		e := x.env

		// ~/Projects/app moves into Documents; a link takes its place.
		// The entry below is still the object the scan saw.
		require.NoError(t, os.Rename(e.HomePath("Projects", "app"), e.HomePath("Documents", "app")))
		envtest.Symlink(t, e.HomePath("Documents", "app"), e.HomePath("Projects", "app"))

		x.at("Projects")
		x.keys("enter")
		x.at("app")
		x.keys("enter")
		x.at("build")
		x.run(x.keys("t"))

		require.Nil(t, x.s.child)
		assert.Contains(t, x.view(), "reached through a symbolic link")
		assert.True(t, envtest.Exists(t, e.HomePath("Documents", "app", "build", "out.bin")))
	})

	t.Run("an entry swapped for a link, a folder swapped for another", func(t *testing.T) {
		x := newScreenFixture(t, config.Config{}).open()
		e := x.env

		require.NoError(t, os.Rename(e.HomePath("Movies"), e.HomePath("Movies.real")))
		envtest.Symlink(t, e.HomePath("Documents"), e.HomePath("Movies"))

		x.at("Movies")
		x.run(x.keys("t"))
		require.Nil(t, x.s.child)
		assert.Contains(t, x.view(), "changed since the scan")

		require.NoError(t, os.Rename(e.HomePath("Projects", "logs"), e.HomePath("Projects", "logs.old")))
		envtest.Write(t, e.HomePath("Projects", "logs", "other.log"), 10)

		x.at("Projects")
		x.keys("enter")
		x.at("logs")
		x.run(x.keys("t"))
		require.Nil(t, x.s.child)
		assert.Contains(t, x.view(), "changed since the scan")
	})

	t.Run("the confirmation says when the measure is old", func(t *testing.T) {
		x := newScreenFixture(t, config.Config{}).open()

		x.s.deps.Env.Now = func() time.Time { return envtest.Epoch.Add(11 * time.Minute) }

		x.at("Movies")
		x.keys("enter")
		x.at("film.mov")
		x.run(x.keys("t"))

		require.NotNil(t, x.s.child)
		assert.Contains(t, x.view(), "The scan is 11 minutes old")
	})

	t.Run("a change between the confirmation and the answer is refused", func(t *testing.T) {
		x := newScreenFixture(t, config.Config{}).open()
		e := x.env

		x.at("Movies")
		x.keys("enter")
		x.at("film.mov")
		x.run(x.keys("t"))
		require.NotNil(t, x.s.child)

		// Replaced while the question is on screen.
		envtest.Write(t, e.HomePath("Movies", "film.new"), 10)
		require.NoError(t, os.Rename(e.HomePath("Movies", "film.new"), e.HomePath("Movies", "film.mov")))

		x.run(x.keys("y"))
		assert.Contains(t, x.view(), "changed since the scan")
		assert.True(t, envtest.Exists(t, e.HomePath("Movies", "film.mov")))
	})
}

// The engine knows two filesystems by name that cannot rename without
// replacing (ExFAT, FAT). Any other one that cannot passes the dry run
// and the confirmation, and fails when the move is tried, after the
// Trash folders were made on the volume.
func TestAVolumeThatCannotRenameExclusivelyIsRefusedUpFront(t *testing.T) {
	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())

	mount := e.SysPath("Volumes", "disc")
	volAttach(t, volImage(t, e.Root, "DISC", "UDF"), mount)

	target := filepath.Join(mount, "data", "a.bin")

	err := os.MkdirAll(filepath.Dir(target), 0o755)
	if err == nil {
		err = os.WriteFile(target, make([]byte, 8192), 0o644)
	}

	if err != nil {
		t.Skipf("cannot write to the UDF volume: %v", err)
	}

	res := scan(t, mount)

	f, err := offer(t, e, config.Config{}, res, "data/a.bin")
	require.NoError(t, err)

	engine := safedelete.New(e)
	item := safedelete.Item{Rule: trashRule(e), Finding: f}

	planned := engine.Plan([]safedelete.Item{item})[0].Err

	results, err := engine.Execute(context.Background(), []safedelete.Item{item}, nil)
	require.NoError(t, err)

	t.Logf("dry run: %v; real run: %s (%v)", planned, results[0].Outcome, results[0].Err)

	assert.Equal(t, planned == nil, results[0].Outcome == safedelete.OutcomeTrashed,
		"the dry run and the real run disagree")

	if results[0].Outcome != safedelete.OutcomeTrashed {
		assert.False(t, envtest.Exists(t, filepath.Join(mount, ".Trashes")),
			"a move that could not happen left .Trashes on the volume")
	}
}

// A file rewritten in place keeps its inode number. The view looks at
// the file again when t is pressed, and still offers it with the size
// it measured before.
func TestAFileRewrittenInPlaceIsNotOfferedWithItsOldSize(t *testing.T) {
	e := homeFixture(t)
	path := e.HomePath("Movies", "film.mov")

	res := scan(t, e.Home)

	require.NoError(t, os.WriteFile(path, make([]byte, 5_000_000), 0o644))

	var st unix.Stat_t
	require.NoError(t, unix.Lstat(path, &st))

	f, err := offer(t, e, config.Config{}, res, "Movies/film.mov")
	if err != nil {
		return // refused as changed: safe
	}

	assert.Equal(t, allocated(&st), f.Size, "the confirmation shows the size of a file that is no longer this one")
}

// A folder with parts the scan could not read cannot be looked through
// in full by the engine either: it cannot tell whether a library
// package or a mounted volume is inside, so the folder is refused, with
// the reason, before any confirmation. (A file in it still goes.)
func TestAFolderThatCannotBeLookedThroughIsRefusedWithTheReason(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not stop root")
	}

	x := newScreenFixture(t, config.Config{})
	e := x.env

	locked := e.HomePath("Projects", "old", "locked")
	envtest.Write(t, filepath.Join(locked, "x"), 500_000)
	envtest.Write(t, e.HomePath("Projects", "old", "readable.txt"), 1000)
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	x.open()
	x.at("Projects")
	x.keys("enter")
	x.at("old")
	assert.Contains(t, x.view(), "partly readable", "the listing says so before t")

	x.run(x.keys("t"))
	require.Nil(t, x.s.child, "refused before the confirmation")
	assert.Contains(t, x.view(), "could not look through all of it")
	assert.Contains(t, x.view(), "old/locked")

	x.keys("enter")
	x.at("readable.txt")
	x.run(x.keys("t"))
	require.NotNil(t, x.s.child, "a readable file next to it is offered")
}

// Second round of the independent review.

// The engine protects a folder by identity as well as by name: ~/.ssh
// that is a link to a folder elsewhere protects that folder. Permanent
// removal checks every folder it enters and leaves that one. The new
// look through a folder before a move to the Trash checks names and
// devices only, so the protected folder goes with the folder around it.
func TestAProtectedFolderBehindALinkDoesNotGoWithItsParent(t *testing.T) {
	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())

	// Keys kept with the dotfiles; ~/.ssh points there.
	require.NoError(t, os.RemoveAll(e.HomePath(".ssh")))
	envtest.Write(t, e.HomePath("dotfiles", "ssh", "id_ed25519"), 100)
	envtest.Write(t, e.HomePath("dotfiles", "zshrc"), 100)
	envtest.Symlink(t, e.HomePath("dotfiles", "ssh"), e.HomePath(".ssh"))

	res := scan(t, e.Home)
	engine := safedelete.New(e)
	rule := trashRule(e)

	verdict := func(rel string) error {
		t.Helper()

		f, err := offer(t, e, config.Config{}, res, rel)
		require.NoError(t, err, rel)

		return engine.Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0].Err
	}

	require.ErrorIs(t, verdict("dotfiles/ssh"), safedelete.ErrProtected, "the folder the link leads to")
	require.ErrorIs(t, verdict("dotfiles/ssh/id_ed25519"), safedelete.ErrProtected, "a key in it")

	// What permanent removal does with the folder around it.
	f, err := offer(t, e, config.Config{}, res, "dotfiles")
	require.NoError(t, err)

	removal := core.Rule{ID: "test-permanent", Disposal: core.DisposalPermanent, Roots: []core.Root{{Path: e.Home}}}
	gone := f
	gone.RuleID, gone.Disposal = removal.ID, core.DisposalPermanent

	results, err := engine.Execute(context.Background(), []safedelete.Item{{Rule: removal, Finding: gone}}, nil)
	require.NoError(t, err)
	t.Logf("permanent removal of ~/dotfiles: %s (%s)", results[0].Outcome, safedelete.Explain(results[0].Err))
	require.True(t, envtest.Exists(t, e.HomePath("dotfiles", "ssh", "id_ed25519")), "permanent removal leaves the keys")

	// The move to the Trash of the same folder.
	res = scan(t, e.Home)

	require.ErrorIs(t, verdict("dotfiles"), safedelete.ErrProtected,
		"the folder around the protected one goes to the Trash, keys included")
}

// A volume mounted after the scan: the tree does not know, the engine does.
func TestAVolumeMountedAfterTheScanIsNoticedByTheEngine(t *testing.T) {
	x := newScreenFixture(t, config.Config{})
	e := x.env

	envtest.Write(t, e.HomePath("work", "notes.txt"), 4096)
	envtest.Mkdir(t, e.HomePath("work", "mnt"))

	x.open()

	volAttach(t, volImage(t, e.Root, "late", "HFS+"), e.HomePath("work", "mnt"))
	envtest.Write(t, e.HomePath("work", "mnt", "on-the-volume.txt"), 4096)

	x.at("work")
	x.run(x.keys("t"))

	require.Nil(t, x.s.child, "no confirmation")
	t.Logf("message: %s", x.s.message)
	assert.Contains(t, x.s.message, "another volume is mounted inside it")
	assert.True(t, envtest.Exists(t, e.HomePath("work", "notes.txt")))
}

// Another macOS installation on a volume: what the engine refuses now,
// for every module and both disposals, and what it still lets go.
func TestAnotherInstallationOnAVolume(t *testing.T) {
	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())

	mount := e.SysPath("Volumes", "Old Mac")
	volAttach(t, volImage(t, e.Root, "OldMac", "HFS+"), mount)

	for _, rel := range []string{
		"Users/anna/Documents/thesis.docx", "Users/anna/Library/Mail/inbox", "Users/anna/Library/Keychains/login.keychain-db",
		"Users/anna/.ssh/id_ed25519", "Users/anna/.gnupg/secring", "Users/Shared/x",
		"System/Library/CoreServices/boot.efi", "Applications/Mail.app/Contents/Info.plist",
		"Library/Keychains/System.keychain", "private/var/db/x", "data/a.bin",
	} {
		envtest.Write(t, filepath.Join(mount, filepath.FromSlash(rel)), 100)
	}

	engine := safedelete.New(e)
	trash := trashRule(e)
	removal := core.Rule{ID: "test-permanent", Disposal: core.DisposalPermanent, Roots: []core.Root{{Path: mount}}}

	plan := func(rule core.Rule, rel string) error {
		t.Helper()

		path := filepath.Join(mount, filepath.FromSlash(rel))

		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err, rel)

		f := core.Finding{Module: ModuleID, RuleID: rule.ID, Path: path, Disposal: rule.Disposal, Stamp: stamp}

		return engine.Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0].Err
	}

	for _, rel := range []string{
		"Users", "System", "Applications", "Library", "private",
		"Users/anna", "Users/Shared", "Users/anna/Library",
		"Users/anna/.ssh", "Users/anna/.ssh/id_ed25519",
		"Users/anna/Library/Keychains", "Users/anna/Library/Keychains/login.keychain-db",
		// The same in another letter case: the volume ignores case.
		"users/ANNA/library/keychains/login.keychain-db", "SYSTEM",
	} {
		require.ErrorIs(t, plan(trash, rel), safedelete.ErrProtected, "to the Trash: %s", rel)
		require.ErrorIs(t, plan(removal, rel), safedelete.ErrProtected, "for good: %s", rel)
	}

	// Not part of the decision, for the record: these still go.
	for _, rel := range []string{
		"Users/anna/Documents", "Users/anna/.gnupg", "Users/anna/Library/Mail",
		"System/Library", "Applications/Mail.app", "Library/Keychains", "private/var",
	} {
		t.Logf("%-28s to the Trash: %v", rel, explain(plan(trash, rel)))
	}

	require.NoError(t, plan(trash, "data/a.bin"), "an ordinary entry of the volume")
}

func explain(err error) string {
	if err == nil {
		return "accepted"
	}

	return "refused, " + safedelete.Explain(err)
}

// The junk module on a home folder that lives on another volume (a
// home on an external disk): the new refusal of "another installation"
// must not take its findings for one.
func TestJunkStillWorksOnAHomeOnAnotherVolume(t *testing.T) {
	e := envtest.New(t)

	mount := e.SysPath("Volumes", "Homes")
	volAttach(t, volImage(t, e.Root, "Homes", "APFS"), mount)

	e.Home = filepath.Join(mount, "Users", "test")
	e.ConfigDir = filepath.Join(e.Home, ".config", "broom")
	envtest.Mkdir(t, e.TrashDir())

	tree(t, e.Home, map[string]int{
		"Library/Caches/com.example.app/blob":                 50_000,
		"Library/Logs/app.log":                                8_000,
		"Library/Developer/Xcode/DerivedData/App-abc/build.o": 50_000,
		"Library/Developer/Xcode/Archives/2026-01-01/a/Info":  1_000,
		".npm/_cacache/index":                                 1_000,
		".m2/repository/org/example/lib.jar":                  1_000,
		".gradle/caches/modules/x":                            1_000,
		".cargo/registry/cache/index/x.crate":                 1_000,
		"Documents/report.pdf":                                1_000,
	})

	m := junk.New()
	rules := make(map[string]core.Rule)

	for _, r := range m.Rules(e) {
		rules[r.ID] = r
	}

	findings, err := m.Scan(context.Background(), module.ScanOptions{Env: e}, func(ui.ScanEvent) {})
	require.NoError(t, err)
	require.NotEmpty(t, findings)

	engine := safedelete.New(e)

	for _, f := range findings {
		check := engine.Plan([]safedelete.Item{{Rule: rules[f.RuleID], Finding: f}})[0]
		require.NoError(t, check.Err, "%s %s", f.RuleID, e.Tilde(f.Path))
		t.Logf("%-22s %-9s %s", f.RuleID, f.Disposal, e.Tilde(f.Path))
	}

	t.Logf("%d findings, all accepted", len(findings))
}
