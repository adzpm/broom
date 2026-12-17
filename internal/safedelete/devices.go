package safedelete

import (
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
)

// The two exceptions to the names the engine protects everywhere
// (protectedNames, protectedSuffixes), both here and nowhere else.
//
// A simulator device is a folder of CoreSimulator's device set, and in
// it, under data, the file system of a simulated iPhone. iOS keeps its
// own volume stores there: .DocumentRevisions-V100 at the root of that
// file system, made on the first boot, and Library/Photos/Libraries/
// Syndication.photoslibrary, made within a minute of running. Every
// device that ever ran holds them, and they are the simulated
// system's, not the Mac's. So when the rule of simulator devices moves
// a whole device to the Trash, and only then, these and nothing else
// go with it:
//
//   - .DocumentRevisions-V100, .Spotlight-V100 and .fseventsd standing
//     directly in Devices/<UDID>/data/;
//   - a .photoslibrary standing directly in
//     Devices/<UDID>/data/Library/Photos/Libraries/.
//
// Each must be a real directory on the device's volume, reached
// through real directories (the look through a folder never follows a
// link and stays on its volume). The same names anywhere deeper, and
// everywhere else, stay protected; a device that holds anything else
// the engine protects is refused like any folder.
//
// DeviceExceptions switches both off: a device that ran is then
// refused, and the scan lists it as staying, with the reason and the
// command to remove it by hand.

// DeviceStores are the places, below a device folder, where the
// engine lets a protected name go with the device. A pattern is
// matched one path segment at a time, as core.Root.Entries are.
var DeviceStores = []string{ //nolint:gochecknoglobals // the one table of the exceptions
	"data/.DocumentRevisions-V100",
	"data/.Spotlight-V100",
	"data/.fseventsd",
	"data/Library/Photos/Libraries/*.photoslibrary",
}

// DeviceExceptions switches the exceptions on. Tests switch it off to
// keep the way a device is refused without them working.
var DeviceExceptions = true //nolint:gochecknoglobals // the switch of the exceptions

// deviceFolder is the form of the folder of one device: its UDID.
var deviceFolder = regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$`)

// devicesPath is the device set, below the home directory.
var devicesPath = []string{"Library", "Developer", "CoreSimulator", "Devices"}

// deviceStores returns the places below the entry where the exceptions
// hold, or nothing: only for a whole device folder of the default device
// set, moved to the Trash under the rule of simulator devices.
func (e *Engine) deviceStores(it Item) []string {
	f := it.Finding

	switch {
	case !DeviceExceptions, !it.Rule.SimulatorDevices, f.Disposal != core.DisposalTrash,
		it.Rule.Disposal != core.DisposalTrash:
		return nil
	case filepath.Dir(f.Path) != e.env.HomePath(devicesPath...), !deviceFolder.MatchString(filepath.Base(f.Path)):
		return nil
	default:
		return DeviceStores
	}
}

// sheltered reports whether a protected name met inside an entry that
// is moving is one the exceptions let go: at one of the places of
// deviceStores (path is below the entry, its first segment the entry's
// own name), and a real directory on the entry's volume.
func (e *Engine) sheltered(fd int, name, path string, dev uint64) bool {
	if e.look == nil || len(e.look.stores) == 0 {
		return false
	}

	_, rel, ok := strings.Cut(path, "/")
	if !ok || !(core.Root{Entries: e.look.stores}).Declares(rel) {
		return false
	}

	var st unix.Stat_t

	if unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
		return false
	}

	return isDir(&st) && e.device(&st) == dev
}
