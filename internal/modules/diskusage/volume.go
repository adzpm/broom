package diskusage

import (
	"os"
	"path/filepath"
	"slices"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/env"
)

// Volume is what the system says about the filesystem a path is on.
type Volume struct {
	// Capacity is the size of the filesystem; Available is what a user
	// can still write; Free also counts blocks reserved for the system.
	Capacity, Free, Available int64
	// Type is the filesystem type where the system reports one: "apfs".
	Type string
	// Mount is where the filesystem is mounted, where reported.
	Mount string
}

// Used is what is taken on the filesystem.
func (v Volume) Used() int64 { return v.Capacity - v.Free }

// APFS reports whether the totals include space APFS shares between
// volumes, holds in snapshots or can purge on its own.
func (v Volume) APFS() bool { return v.Type == "apfs" }

// apfsNote says why the totals of an APFS volume are approximate.
const apfsNote = "APFS: purgeable space and snapshots make these totals approximate, " +
	"and the volumes of one container share the free space. broom cannot read purgeable space " +
	"without macOS frameworks, so it is not shown."

// VolumeOf asks the system about the filesystem of path. It reads
// nothing but the filesystem statistics. It is a variable for the
// captures of the screens, which must not change with the disk of the
// machine they are made on.
var VolumeOf = systemVolumeOf

// systemVolumeOf is what VolumeOf is.
func systemVolumeOf(path string) (Volume, error) {
	var st unix.Statfs_t

	err := unix.Statfs(path, &st)
	if err != nil {
		return Volume{}, err
	}

	return volumeFrom(&st), nil
}

// Location is a place the user can choose to measure.
type Location struct {
	Title string
	Path  string
	// Note is shown under the title.
	Note string
	// Volume is set for another mounted volume.
	Volume bool
}

// locations lists what can be measured: the home folder, the whole
// system volume, and every other mounted volume.
func locations(e env.Env) []Location {
	mounts := volumes(e)

	out := make([]Location, 0, 2+len(mounts)) //nolint:mnd // home and the whole disk
	out = append(out,
		Location{Title: "Home folder", Path: e.Home, Note: "Everything in " + e.Tilde(e.Home) + "."},
		Location{
			Title: "Whole disk", Path: e.Root,
			Note: "The system volume, read-only: outside your home folder broom only measures.",
		},
	)

	for _, path := range mounts {
		out = append(out, Location{
			Title: filepath.Base(path), Path: path, Volume: true,
			Note: "Another volume, measured on its own.",
		})
	}

	return out
}

// volumes returns the mount points of other filesystems in the
// Volumes folder of the system. The link macOS keeps there to the
// system volume is a link, and is left out, and so is a plain folder.
//
// Every command of broom asks this when it starts (the rules of the
// module name the volumes), so it must never wait for a volume: where
// the system has a table of what is mounted, the answer is read from
// that (see mountedIn), and no mount point is looked at.
func volumes(e env.Env) []string {
	out := mountedIn(e.Root, e.SysPath("Volumes"))

	slices.Sort(out)

	return out
}

// statVolumes finds the mount points in dir by looking at each entry:
// a folder there that is on another filesystem than root. It is what
// is done where the system offers no table of mounts to read without
// waiting, and it waits for a volume that does not answer.
func statVolumes(root, dir string) []string {
	var top unix.Stat_t
	if unix.Lstat(root, &top) != nil {
		return nil
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var out []string

	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())

		var st unix.Stat_t
		if unix.Lstat(path, &st) != nil || !isDir(&st) || devOf(&st) == devOf(&top) {
			continue
		}

		out = append(out, path)
	}

	return out
}
