package env

import (
	"path"
	"slices"
	"strings"
)

// What macOS opens on its own only to read a file: Spotlight's importers
// read a file to index it, Quick Look's thumbnail makers to draw its icon,
// each right after the file is written or downloaded and at any moment
// after. Such a process holding a file is no sign that the file is in
// use: it loses nothing if the file goes (it reads, and stops), and
// what it read it reads again from wherever the file is next. An entry
// that one of them holds open is therefore not "in use" for broom's
// open-file checks (the large files and project artifacts modules, and
// the junk rules that remove for good); counting them made a file the
// user named refused at random, and an entry of a plain scan silently
// not selected, whenever an indexer happened to be reading it.
//
// Not among them: Quick Look's previewer (QuickLookUIService), which
// holds a file while the user has its preview on screen, something the
// user is doing; Time Machine (backupd) and Spotlight's servers (mds,
// mds_stores), which run as root and which the user's lsof never sees;
// XProtect's scanning service, whose program lies in /Library/Apple,
// protected but not on the sealed volume; mediaanalysisd and
// photoanalysisd, added only on evidence of a refusal; the iCloud and
// File Provider agents, which write; and everything outside macOS
// (antivirus, sync clients), which cannot be told by where it lives.

// systemReaders are the names of the executables of those readers.
var systemReaders = []string{
	"mdworker_shared",                     // Spotlight's importer, one a user session
	"mdworker",                            // the same, before macOS 10.13
	"com.apple.quicklook.ThumbnailsAgent", // Quick Look's thumbnails
	"QuickLookSatellite",                  // Quick Look's generators, before QuickLookThumbnailing
	"quicklookd",                          // the same
}

// systemReaderDirs are where macOS keeps them: folders of the sealed
// system volume, which nothing but an update of macOS writes to. A
// program of the same name anywhere else, in the user's home or on the
// writable data volume (/System/Volumes/Data), is not one of them.
var systemReaderDirs = []string{
	"/System/Library/Frameworks/",
	"/System/Library/PrivateFrameworks/",
	"/System/Library/CoreServices/",
}

// writableSystemDirs are the folders below those that are firmlinks to
// the writable data volume (/usr/share/firmlinks): not sealed.
var writableSystemDirs = []string{
	"/System/Library/CoreServices/CoreTypes.bundle/Contents/Library/",
}

// IsSystemReader reports whether the executable at exe, the program
// the kernel loaded for a process (which lsof lists first among its
// "txt" entries; not its command name, nor argv[0], which any program
// can set), is one of macOS's readers that only read a file to index it or
// draw it. The path is compared as it is, cleaned: a link or ".." on
// the way is not one of them.
func IsSystemReader(exe string) bool {
	if exe == "" || path.Clean(exe) != exe || !slices.Contains(systemReaders, path.Base(exe)) {
		return false
	}

	for _, dir := range writableSystemDirs {
		if strings.HasPrefix(exe, dir) {
			return false
		}
	}

	for _, dir := range systemReaderDirs {
		if strings.HasPrefix(exe, dir) {
			return true
		}
	}

	return false
}
