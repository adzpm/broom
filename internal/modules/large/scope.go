package large

import (
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/userfiles"
)

// What the scan never enters, and what it never lists. Other modules,
// the system, applications and synced storage own what is there; a
// file inside is not the user's to trash one at a time. Program code
// is left out too: a program needs it, whoever downloaded it.
//
// What is not the user's own is told by internal/userfiles, which the
// duplicate finder asks as well: bundles and packages, the
// dependencies and environments of projects, the folders of sync
// clients, what applications keep in ~/Documents, repositories, and
// program code. What follows here is the large-files module's own:
// it scans the home folder, so it stays out of the library and the
// applications at its top, and out of everything hidden.

// topLevel are folders directly in the home directory that are never
// entered: the library (caches, application data, iCloud Drive, cloud
// storage) and applications.
var topLevel = []string{"Library", "Applications"}

// enters reports whether the scan goes into a directory, given its
// path relative to the home directory, by names alone.
func enters(rel string) bool {
	comps := strings.Split(rel, "/")
	name := comps[len(comps)-1]

	switch {
	case hidden(name):
		return false
	case userfiles.ByName(name) != userfiles.User, userfiles.AtHome(rel) != userfiles.User:
		return false
	case len(comps) == 1 && slices.Contains(topLevel, strings.TrimSuffix(name, ".localized")):
		return false
	}

	return true
}

// lists reports whether the scan reports a regular file of this name.
// Hidden files belong to the tools that made them; program code to the
// programs.
func lists(name string) bool {
	return !hidden(name) && !userfiles.Code(name)
}

// inScope reports whether a path, relative to the home directory, is
// one the scan would report as far as names tell: every folder on the
// way is entered and the file is listed.
func inScope(rel string) bool {
	if rel == "" || rel == "." || strings.HasPrefix(rel, "../") || rel == ".." || filepath.IsAbs(rel) {
		return false
	}

	comps := strings.Split(rel, "/")

	for i := range len(comps) - 1 {
		if comps[i] == "" || !enters(strings.Join(comps[:i+1], "/")) {
			return false
		}
	}

	return lists(comps[len(comps)-1])
}

// inScopeOnDisk is inScope, and what the disk tells besides, without
// reading any file: no folder on the way is owned (see ownedDir), and
// the file is not program code.
func inScopeOnDisk(home, rel string) bool {
	if !inScope(rel) {
		return false
	}

	dir := home
	comps := strings.Split(rel, "/")

	for _, c := range comps[:len(comps)-1] {
		dir = filepath.Join(dir, c)

		if ownedDir(dir) {
			return false
		}
	}

	var st unix.Stat_t
	if unix.Lstat(filepath.Join(home, rel), &st) != nil {
		return false
	}

	return !programFile(filepath.Base(rel), &st)
}

// ownedDir reports whether a folder belongs to something that is not
// the user's to sort out file by file, by what the disk tells: it
// holds the mark of an environment, of a sync folder or of a
// repository, or macOS shows it as a package. The walk, which lists
// every folder anyway, asks the listing instead (see scanner.walk).
func ownedDir(dir string) bool {
	return userfiles.OnDisk(dir) != userfiles.User
}

// programFile reports whether a file is program code by what can be
// told without reading it: its name (userfiles.Code, shared with the
// duplicate finder), or the permission to run it on a file of no
// known user type (a movie copied from a disk that marks every file
// executable stays a movie). Spotlight's content type adds what it
// knows (see Recorded.Program). The permission is this module's own
// sign: the duplicate finder compares what files hold, and a photo
// copied from a camera card is marked executable as often as not.
func programFile(name string, st *unix.Stat_t) bool {
	const anyExecute = 0o111

	return !lists(name) || (st.Mode&anyExecute != 0 && kindOf(name) == KindOther)
}

func hidden(name string) bool { return strings.HasPrefix(name, ".") }
