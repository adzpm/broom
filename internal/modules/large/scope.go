package large

import (
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/safedelete"
)

// What the scan never enters, and what it never lists. Other modules,
// the system, applications and synced storage own what is there; a
// file inside is not the user's to trash one at a time. Program code
// is left out too: a program needs it, whoever downloaded it.

// topLevel are folders directly in the home directory that are never
// entered: the library (caches, application data, iCloud Drive, cloud
// storage), applications, and names sync clients use that are too
// plain to skip anywhere else.
var topLevel = []string{"Library", "Applications", "Box", "MEGA", "Sync", "My Drive"}

// syncFolders are the folders of sync clients, wherever they are (a
// client can be told to keep its folder in ~/Documents). Trashing a
// file there removes it on every device. Compared without a
// ".localized" ending.
var syncFolders = []string{
	"Dropbox", "Google Drive", "OneDrive", "Box Sync", "Creative Cloud Files", "pCloud Drive", "Yandex.Disk",
	"Nextcloud", "ownCloud", "SynologyDrive", "Tresorit", "Insync", "Resilio Sync", "Seafile", "iCloud Drive",
}

// syncPrefixes catch the folders sync clients name per account:
// "Dropbox (Work)", "OneDrive - Company".
var syncPrefixes = []string{"Dropbox (", "OneDrive - ", "OneDrive-", "Creative Cloud Files "}

// nested are folders below the home directory, relative to it, that
// the junk module covers.
var nested = []string{"go/pkg"}

// appFolders are folders applications keep their own data and code in
// inside ~/Documents (FL Studio's Image-Line, plug-in makers): not the
// user's files, though they are in Documents.
var appFolders = []string{"Image-Line", "Native Instruments", "Arturia", "Steinberg", "iZotope", "Celemony"}

// dependencies are folder names of the dependencies of a project or an
// environment, never entered wherever they are: their tools put them
// back, and the programs that use them break without them.
var dependencies = []string{
	"node_modules", "bower_components", "site-packages", "dist-packages", "venv", "__pycache__",
	"vendor", "Pods", "Carthage",
}

// markers are entries whose presence makes a folder something the scan
// stays out of: a Python virtual environment, a conda environment, the
// root of a Dropbox folder wherever it was moved.
var markers = []string{"pyvenv.cfg", "conda-meta", ".dropbox"}

// packageSuffixes end the names of bundles and document packages.
// Their insides are one whole: a file taken out breaks the rest.
// Library packages and backup stores are covered by the engine's
// denylist (safedelete.ProtectedName) as well, and a folder Finder
// shows as one item is recognized by its Finder flag besides.
var packageSuffixes = []string{
	// Applications and their parts.
	".app", ".appex", ".framework", ".bundle", ".plugin", ".kext", ".xpc", ".prefpane", ".qlgenerator",
	".mdimporter", ".saver", ".component", ".vst", ".vst3", ".aaxplugin", ".driver", ".systemextension",
	".dsym",
	// Documents and libraries that are folders.
	".key", ".pages", ".numbers", ".rtfd", ".logicx", ".band", ".imovieproject", ".fcpbundle",
	".fcpproject", ".dvdproj", ".xcodeproj", ".xcworkspace", ".xcarchive", ".playground", ".lrdata",
	".lrlibrary", ".cocatalog", ".cocatalogdb", ".aplibrary", ".dtbase2", ".scriv", ".sketch",
	".fcpxbundle", ".motn", ".abbu", ".mbox", ".docset", ".photolibrary", ".migratedphotolibrary",
	".theater", ".graffle",
	// Downloads Safari has not finished.
	".download",
	// Disk images and virtual machines that are folders.
	".sparsebundle", ".vmwarevm", ".pvm", ".utm",
}

// codeExtensions are names of program code: libraries, objects and
// executables of other systems.
var codeExtensions = []string{
	".dylib", ".so", ".a", ".o", ".node", ".exe", ".dll", ".jnilib", ".pyd", ".wasm",
}

// enters reports whether the scan goes into a directory, given its
// path relative to the home directory, by names alone.
func enters(rel string) bool {
	comps := strings.Split(rel, "/")
	name := comps[len(comps)-1]
	plain := strings.TrimSuffix(name, ".localized")

	switch {
	case hidden(name), isPackage(name), slices.Contains(dependencies, name):
		return false
	case slices.Contains(syncFolders, plain), hasAnyPrefix(plain, syncPrefixes):
		return false
	case len(comps) == 1 && slices.Contains(topLevel, plain):
		return false
	case len(comps) == 2 && comps[0] == "Documents" && slices.Contains(appFolders, name):
		return false
	}

	return !slices.Contains(nested, rel)
}

// lists reports whether the scan reports a regular file of this name.
// Hidden files belong to the tools that made them; program code to the
// programs.
func lists(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))

	return !hidden(name) && !slices.Contains(codeExtensions, ext) &&
		!strings.Contains(strings.ToLower(name), ".so.") // libfoo.so.1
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
// the user's to sort out file by file: it carries a marker, or Finder
// shows it as a package.
func ownedDir(dir string) bool {
	for _, m := range markers {
		var st unix.Stat_t
		if unix.Lstat(filepath.Join(dir, m), &st) == nil {
			return true
		}
	}

	return bundleBit(dir)
}

// programFile reports whether a file is program code by what can be
// told without reading it: its name, or the permission to run it on a
// file of no known user type (a movie copied from a disk that marks
// every file executable stays a movie). Spotlight's content type adds
// what it knows (see Recorded.Program).
func programFile(name string, st *unix.Stat_t) bool {
	const anyExecute = 0o111

	return !lists(name) || (st.Mode&anyExecute != 0 && kindOf(name) == KindOther)
}

func hidden(name string) bool { return strings.HasPrefix(name, ".") }

func isPackage(name string) bool {
	if safedelete.ProtectedName(name) {
		return true
	}

	lower := strings.ToLower(name)

	return slices.ContainsFunc(packageSuffixes, func(s string) bool { return strings.HasSuffix(lower, s) })
}

func hasAnyPrefix(s string, prefixes []string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(s, p) })
}
