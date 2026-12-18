package simctl

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/adzpm/broom/internal/plist"
)

// What a scan knows of the simulators, read from disk: the device set
// (a folder of device folders, each with its device.plist) and the
// runtime images CoreSimulator keeps. Reading these starts nothing.

// States of a device as device.plist writes them.
const (
	// StateUnknown: device.plist does not say.
	StateUnknown = -1
	// StateShutdown is a device that does not run.
	StateShutdown = 1
	// StateBooted is a device that runs.
	StateBooted = 3
)

// Device is a simulator device as its folder says.
type Device struct {
	UDID, Name string
	// Runtime is the identifier of its runtime:
	// "com.apple.CoreSimulator.SimRuntime.iOS-18-4".
	Runtime string
	// Type is the identifier of its device type:
	// "com.apple.CoreSimulator.SimDeviceType.iPhone-16"; "" when
	// device.plist does not say.
	Type string
	// State is StateShutdown, StateBooted, another state, or
	// StateUnknown.
	State int
	// LastBooted is when it last booted; zero when device.plist does not
	// say, which is not "never".
	LastBooted time.Time
}

// Shutdown reports whether device.plist says the device is shut down.
func (d Device) Shutdown() bool { return d.State == StateShutdown }

// MayPair reports whether a device of its type can be paired: a phone
// with a watch. One whose type device.plist does not say may.
func (d Device) MayPair() bool {
	const prefix = "com.apple.CoreSimulator.SimDeviceType."

	return d.Type == "" || strings.HasPrefix(d.Type, prefix+"iPhone") || strings.HasPrefix(d.Type, prefix+"Apple-Watch")
}

// plistLimits bound one property list of a device or of the runtime
// images.
var plistLimits = plist.Limits{Size: 1 << 20, Depth: 16, Nodes: 20_000} //nolint:gochecknoglobals,mnd // a fixed bound

// ErrNoSet says that there is no device set at that folder.
var ErrNoSet = errors.New("no device set")

// ReadSet reads the devices of a device set from disk: every folder
// named like a UDID whose device.plist names the same UDID. A folder
// whose device.plist cannot be read, or names another device, is not a
// device of the set.
func ReadSet(dir string) ([]Device, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, ErrNoSet
	}

	var devices []Device

	for _, entry := range entries {
		if !entry.IsDir() || !ValidID(entry.Name()) || len(devices) >= maxItems {
			continue
		}

		d, ok := ReadDevice(filepath.Join(dir, entry.Name()))
		if ok {
			devices = append(devices, d)
		}
	}

	return devices, nil
}

// ReadPairs reads which devices of a device set are paired with another
// (a watch with a phone), from the set's device_set.plist, under
// DevicePairs: each pair names its two devices, "companion" and
// "gizmo". It starts nothing. known is false when the file is there and
// cannot be read: then no one can tell from disk which devices are
// paired. No file is no pair.
func ReadPairs(dir string) (map[string]bool, bool) {
	paired := make(map[string]bool)

	values, err := plist.ReadDict(filepath.Join(dir, "device_set.plist"), plistLimits)

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return paired, true
	case err != nil:
		return paired, false
	}

	pairs, ok := values["DevicePairs"].(map[string]any)
	if !ok {
		_, there := values["DevicePairs"]

		return paired, !there // there, and not a dictionary: unreadable
	}

	for _, v := range pairs {
		pair, ok := v.(map[string]any)
		if !ok {
			return paired, false
		}

		for _, key := range []string{"companion", "gizmo"} {
			if udid, _ := pair[key].(string); ValidID(udid) {
				paired[udid] = true
			}
		}
	}

	return paired, true
}

// ReadDevice reads one device folder's device.plist.
func ReadDevice(folder string) (Device, bool) {
	values, err := plist.ReadDict(filepath.Join(folder, "device.plist"), plistLimits)
	if err != nil {
		return Device{}, false
	}

	udid, _ := values["UDID"].(string)
	if udid != filepath.Base(folder) || !ValidID(udid) {
		return Device{}, false
	}

	if deleted, _ := values["isDeleted"].(bool); deleted {
		return Device{}, false
	}

	d := Device{UDID: udid, State: StateUnknown, LastBooted: lastBoot(values)}
	d.Name, _ = values["name"].(string)
	d.Runtime, _ = values["runtime"].(string)
	d.Type, _ = values["deviceType"].(string)
	d.Name, d.Runtime, d.Type = name(d.Name), name(d.Runtime), name(d.Type)

	if state, ok := values["state"].(int64); ok {
		d.State = int(state)
	}

	return d, true
}

// RuntimeImage is a runtime CoreSimulator keeps, as a disk image or,
// the old way, as a folder.
type RuntimeImage struct {
	// ID is what "simctl runtime delete" takes; empty for a runtime of
	// the old way.
	ID string
	// Runtime is the identifier of the runtime it holds.
	Runtime string
	Build   string
	// Path is the disk image, or the folder of the runtime.
	Path string
	// Size is the size of the disk image on disk; zero for a folder,
	// which its caller measures.
	Size int64
	// InXcode is set for a runtime an Xcode ships inside itself: part of
	// the application, installed as long as it is, and never listed.
	InXcode bool
	// Folder is set for a runtime installed the old way, as a folder in
	// /Library that only an administrator can change.
	Folder bool
}

// dirDeveloper is the folder of Apple's developer tools, in a path.
const dirDeveloper = "Developer"

// bundledRuntimes is where an Xcode of version 14 or older keeps the
// runtimes it ships with: inside the application, one a platform.
var bundledRuntimes = []string{ //nolint:gochecknoglobals // a fixed path
	"Applications", "Xcode*.app", "Contents", dirDeveloper, "Platforms", "*.platform", "Library", dirDeveloper,
	"CoreSimulator", "Profiles", "Runtimes", "*.simruntime",
}

// ReadRuntimes reads the runtimes of a Mac whose root is root: the disk
// images of /Library/Developer/CoreSimulator/Images/images.plist, the
// folders in /Library/Developer/CoreSimulator/Profiles/Runtimes, and
// the runtimes an Xcode in /Applications ships inside itself (Xcode 14
// and older). It reports whether the images could be read: without
// them, which runtimes are installed is not known.
func ReadRuntimes(root string) ([]RuntimeImage, bool) {
	base := filepath.Join(root, "Library", dirDeveloper, "CoreSimulator")

	images, known := readImages(filepath.Join(base, "Images", "images.plist"), root)

	folders, err := filepath.Glob(filepath.Join(base, "Profiles", "Runtimes", "*.simruntime"))
	if err != nil {
		return images, known
	}

	inside, err := filepath.Glob(filepath.Join(append([]string{root}, bundledRuntimes...)...))
	if err != nil {
		inside = nil
	}

	for _, folder := range slices.Concat(folders, inside) {
		info, err := os.Lstat(folder)
		if err != nil || !info.IsDir() {
			continue
		}

		values, err := plist.ReadDict(filepath.Join(folder, "Contents", "Info.plist"), plistLimits)
		if err != nil {
			continue
		}

		id, _ := values["CFBundleIdentifier"].(string)
		images = append(images, RuntimeImage{
			Runtime: name(id), Path: folder, Folder: true, InXcode: slices.Contains(inside, folder),
		})
	}

	return images, known
}

// readImages reads images.plist. A missing file is a Mac without
// runtime images, which is known; one that cannot be read is not.
func readImages(path, root string) ([]RuntimeImage, bool) {
	values, err := plist.ReadDict(path, plistLimits)

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, true
	case err != nil:
		return nil, false
	}

	list, _ := values["images"].([]any)

	var out []RuntimeImage

	for _, item := range list {
		image, _ := item.(map[string]any)
		info, _ := image["runtimeInfo"].(map[string]any)
		uuid, _ := image["uuid"].(string)
		runtime, _ := info["bundleIdentifier"].(string)
		build, _ := info["build"].(string)

		if !ValidID(uuid) || runtime == "" || len(out) >= maxItems {
			continue
		}

		img := RuntimeImage{ID: uuid, Runtime: name(runtime), Build: name(build)}
		img.Path = fileURL(image["path"], root)

		if info, err := os.Stat(img.Path); img.Path != "" && err == nil && info.Mode().IsRegular() {
			img.Size = allocated(info)
		}

		out = append(out, img)
	}

	slices.SortFunc(out, func(a, b RuntimeImage) int { return strings.Compare(a.ID, b.ID) })

	return out, true
}

// fileURL reads a {"relative": "file:///..."} of images.plist as a
// path below root.
func fileURL(v any, root string) string {
	m, _ := v.(map[string]any)
	raw, _ := m["relative"].(string)

	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" || !filepath.IsAbs(u.Path) {
		return ""
	}

	return filepath.Join(root, filepath.Clean(u.Path))
}

// RuntimeName turns a runtime identifier into its name:
// "com.apple.CoreSimulator.SimRuntime.iOS-18-4" is "iOS 18.4".
func RuntimeName(runtime string) string {
	last := runtime[strings.LastIndex(runtime, ".")+1:]

	platform, version, ok := strings.Cut(last, "-")
	if !ok {
		return last
	}

	return platform + " " + strings.ReplaceAll(version, "-", ".")
}

// allocated is what a file takes on disk.
func allocated(info fs.FileInfo) int64 {
	const block = 512

	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return st.Blocks * block
	}

	return info.Size()
}
