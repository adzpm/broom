// Package userfiles says what in a home folder is not the user's own
// file to judge one at a time, however large it is and however many
// copies of it there are.
//
// Two modules work on the user's own files, the large-files module and
// the duplicate finder, and both offer single files for the Trash. A
// file inside an application, among the dependencies of a project, in
// a Python environment, in the working tree of a repository or in the
// folder of a sync client is part of something: the thing breaks
// without it, or the file is gone on every device. A library is not a
// document either, whoever downloaded it. Both modules ask this
// package, so that what one of them leaves out the other does not
// offer.
//
// Everything here is told from names, and from what a folder holds
// directly. No file is read.
//
// What stays with each module is what follows from its own work: the
// large-files module scans the home folder and nothing else; the
// duplicate finder lets the user add a folder, which answers for a
// sync folder or a hidden one, and never keeps a copy in a place that
// gets emptied.
package userfiles

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/safedelete"
)

// Owner is whose a folder is, when it is not the user's own to sort
// out file by file.
type Owner int

const (
	// User is the answer when nothing says the folder is anything but
	// the user's.
	User Owner = iota
	// Package is a bundle or a document package. Its insides are one
	// whole: a file taken out breaks the rest.
	Package
	// Project is the dependencies, the environment or the build output of
	// a project (node_modules, a Python or conda environment). Their
	// tools put them back, and the programs that use them break without
	// them.
	Project
	// Sync is the folder of a sync client. Trashing a file there removes
	// it on every device.
	Sync
	// Application is a folder an application keeps its own data and code
	// in inside ~/Documents.
	Application
	// Repository is the working tree of a repository, or a repository
	// without one. Every file in it is needed where it is.
	Repository
	// VersionControl is where version control keeps its own objects.
	// Identical files there are how it works.
	VersionControl
	// ToolCache is what a tool downloaded and the junk module cleans.
	ToolCache
)

// String names the owner the way a list of what was left out does.
func (o Owner) String() string {
	switch o {
	case User:
		return ""
	case Package:
		return "application bundles and packages"
	case Project:
		return "dependencies and environments of projects"
	case Sync:
		return "cloud storage"
	case Application:
		return "folders applications keep in Documents"
	case Repository:
		return "repositories"
	case VersionControl:
		return "version control internals"
	case ToolCache:
		return "tool caches"
	default:
		return ""
	}
}

// packageSuffixes end the names of folders that macOS shows as one
// file: applications and their parts, libraries, projects, documents,
// disk images and virtual machines that are folders. Library packages
// and backup stores are covered by the engine's denylist
// (safedelete.ProtectedName) as well, and a folder Finder shows as one
// item is recognized on disk besides (see OnDisk).
var packageSuffixes = []string{
	// Applications and their parts.
	".app", ".appex", ".bundle", ".framework", ".xcframework", ".plugin", ".kext", ".xpc",
	".prefpane", ".qlgenerator", ".mdimporter", ".saver", ".component", ".vst", ".vst3",
	".clap", ".aaxplugin", ".driver", ".dext", ".systemextension", ".service", ".osax",
	".colorpicker", ".wdgt", ".action", ".workflow", ".scptd", ".docset", ".docc",
	".doccarchive", ".dsym", ".lproj", ".nib", ".storyboardc", ".swiftmodule",
	// What Xcode and Swift keep as folders.
	".xcodeproj", ".xcworkspace", ".xcassets", ".xcdatamodel", ".xcdatamodeld", ".xcarchive",
	".xcresult", ".xcappdata", ".xctest", ".xcuserdatad", ".playground", ".playgroundbook",
	".swiftpm", ".mlpackage", ".mlmodelc",
	// Libraries and projects of media applications.
	".photoslibrary", ".photolibrary", ".migratedphotolibrary", ".aplibrary", ".musiclibrary",
	".tvlibrary", ".imovielibrary", ".imovieproject", ".fcpbundle", ".fcpxbundle", ".fcpproject",
	".dvdproj", ".motn", ".theater", ".logicx", ".band", ".lrlibrary", ".lrdata", ".cocatalog",
	".cocatalogdb", ".cosessiondb", ".screenflow", ".pxd", ".pxm", ".sketch",
	// Disk images, backups and mail stores that are folders.
	".sparsebundle", ".backupbundle", ".backupdb", ".dmgpart", ".abbu", ".mbox",
	// Documents that are folders.
	".rtfd", ".pages", ".numbers", ".key", ".scriv", ".ofocus", ".oo3", ".graffle",
	".textbundle", ".tmbundle", ".savedstate", ".dtbase2",
	// Downloads Safari has not finished.
	".download",
	// Virtual machines and installer packages that are folders.
	".vmwarevm", ".pvm", ".utm", ".parallels", ".pkg", ".mpkg",
}

// packageNames are packages that carry no suffix.
var packageNames = []string{"Photo Booth Library"}

// projectNames are folders that tools fill and rebuild, wherever they
// are: dependencies, environments, build output.
var projectNames = []string{
	"node_modules", "bower_components", "site-packages", "dist-packages", "venv", "__pycache__",
	"vendor", "Pods", "Carthage", "DerivedData",
}

// projectMarks are entries whose presence makes a folder an
// environment: a Python virtual environment, a conda environment.
var projectMarks = []string{"pyvenv.cfg", "conda-meta"}

// syncNames are the folders of sync clients, wherever they are: a
// client can be told to keep its folder in ~/Documents. Compared
// without a ".localized" ending.
var syncNames = []string{
	"Dropbox", "Google Drive", "GoogleDrive", "OneDrive", "Box Sync", "Creative Cloud Files",
	"pCloud Drive", "Yandex.Disk", "Nextcloud", "ownCloud", "SynologyDrive", "Tresorit", "Insync",
	"Resilio Sync", "Seafile", "iCloud Drive", "iCloud Drive (Archive)",
}

// syncPrefixes catch the folders sync clients name per account:
// "Dropbox (Work)", "OneDrive - Company".
var syncPrefixes = []string{"Dropbox (", "OneDrive - ", "OneDrive-", "Creative Cloud Files "}

// syncAtHome are names sync clients use that are too plain to take
// for a sync folder anywhere but directly in the home folder.
var syncAtHome = []string{"Box", "MEGA", "Sync", "My Drive"}

// syncHomePrefix starts whatever OneDrive keeps directly in the home
// folder, under names of its own making.
const syncHomePrefix = "OneDrive"

// syncMarks are entries whose presence makes a folder the root of a
// sync folder, wherever it was moved and whatever it was renamed to.
var syncMarks = []string{".dropbox"}

// applicationFolders are folders applications keep their own data and
// code in inside ~/Documents (FL Studio's Image-Line, plug-in makers):
// not the user's files, though they are in Documents.
var applicationFolders = []string{
	"Image-Line", "Native Instruments", "Arturia", "Steinberg", "iZotope", "Celemony",
}

// documents is the folder of the home directory applicationFolders
// are looked for in.
const documents = "Documents"

// toolCaches are folders below the home directory, relative to it,
// that hold what a tool downloaded and the junk module cleans.
var toolCaches = []string{"go/pkg"}

// toolHomes are folders below the home directory, relative to it,
// where tools keep themselves: version managers, language toolchains
// and their package stores, editors with their extensions, Homebrew
// and conda installed in the home folder. What is inside is the tool,
// or a cache another rule covers: a node_modules there belongs to an
// extension or to a global install, not to a project of the user.
// Most of them are hidden, and the modules that walk the home folder
// do not enter hidden folders anyway; they are named so that a folder
// chosen inside one is refused too.
var toolHomes = []string{
	// Version managers and toolchains.
	".nvm", ".fnm", ".volta", ".nodenv", ".n", ".bun", ".deno", ".cargo", ".rustup", ".pyenv", ".rbenv",
	".rvm", ".gem", ".sdkman", ".asdf", ".mise", ".jenv", ".goenv", ".ghcup", ".cabal", ".stack", ".opam",
	".julia", ".nimble", ".juliaup", ".dotnet", ".nuget", ".swiftpm", ".pub-cache", ".fvm", ".gradle", ".m2",
	".ivy2", ".sbt", ".coursier", ".konan", ".android", ".espressif", ".platformio", ".arduino15",
	".conda", ".mamba", ".pixi", ".poetry", ".pdm", ".uv",
	"go", "sdk", "flutter", "development/flutter", "miniconda3", "anaconda3", "miniforge3", "mambaforge",
	"micromamba", "homebrew", ".linuxbrew",
	// Package stores and caches of tools.
	".npm", ".pnpm-store", ".yarn", ".node-gyp", ".electron-gyp", ".cache", ".local", ".config",
	// Editors and their extensions.
	".vscode", ".vscode-insiders", ".vscode-server", ".cursor", ".windsurf", ".zed", ".vim", ".emacs.d",
	".oh-my-zsh", ".docker", ".colima", ".lima", ".orbstack", ".vagrant.d", ".minikube", ".kube",
	// The Trash.
	".Trash",
}

// ToolHome reports whether a folder, given by its path below the home
// directory with forward slashes, is where a tool keeps itself, or
// lies inside one (see toolHomes). The project-artifacts module asks
// it: dependencies and build output found there are the tool's.
func ToolHome(rel string) bool {
	for _, home := range toolHomes {
		if len(rel) >= len(home) && strings.EqualFold(rel[:len(home)], home) &&
			(len(rel) == len(home) || rel[len(home)] == '/') {
			return true
		}
	}

	return false
}

// repositoryMarks are what a folder holds when it is the working tree
// of a repository: a folder of that name, or, in a linked working
// tree or a submodule, a file.
var repositoryMarks = []string{".git", ".hg", ".svn", ".jj", ".bzr"}

// bareMarks are what a repository without a working tree holds
// directly: where its head points, and its objects. Its pack files
// are how it stores things, not copies of anything.
var bareMarks = []string{"HEAD", "objects"}

// versionControlNames are the folders in which version control keeps
// its own objects.
var versionControlNames = []string{".git", ".hg", ".svn", ".bzr", ".jj", ".repo", "CVS"}

// codeExtensions end the names of program code: libraries, objects
// and executables of other systems.
var codeExtensions = []string{
	".dylib", ".so", ".a", ".o", ".node", ".exe", ".dll", ".jnilib", ".pyd", ".wasm",
}

// named reports whether name is one of names, whatever the case of
// its letters: most Mac volumes do not tell "A" from "a".
func named(names []string, name string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
}

// hasPrefixFold reports whether name begins with one of the prefixes,
// whatever the case of its letters.
func hasPrefixFold(name string, prefixes ...string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool {
		return len(name) >= len(p) && strings.EqualFold(name[:len(p)], p)
	})
}

// plain is a folder name without the ending Finder hides.
func plain(name string) string {
	return strings.TrimSuffix(name, ".localized")
}

// IsPackage reports whether a folder of that name is a bundle or a
// package.
func IsPackage(name string) bool {
	if safedelete.ProtectedName(name) || named(packageNames, name) {
		return true
	}

	lower := strings.ToLower(name)

	return slices.ContainsFunc(packageSuffixes, func(suffix string) bool {
		return strings.HasSuffix(lower, suffix) && len(lower) > len(suffix)
	})
}

// ByName says whose a folder of that name is, wherever it lies.
func ByName(name string) Owner {
	switch {
	case named(versionControlNames, name):
		return VersionControl
	case named(projectNames, name):
		return Project
	case IsPackage(name):
		return Package
	case named(syncNames, plain(name)), hasPrefixFold(plain(name), syncPrefixes...):
		return Sync
	default:
		return User
	}
}

// AtHome says whose a folder is by its place in the home directory:
// rel is its path below the home directory, with forward slashes.
// What a name alone tells is ByName's to say.
func AtHome(rel string) Owner {
	dir, name, below := strings.CutLast(rel, "/")
	if !below {
		dir, name = "", rel
	}

	switch {
	case dir == "" && (named(syncAtHome, plain(name)) || hasPrefixFold(name, syncHomePrefix)):
		return Sync
	case strings.EqualFold(dir, documents) && named(applicationFolders, name):
		return Application
	case named(toolCaches, rel):
		return ToolCache
	default:
		return User
	}
}

// ByContent says whose a folder is by what it holds directly. has
// tells whether the folder has an entry of a name; a walk that has
// listed the folder answers from the listing, at no cost.
func ByContent(has func(name string) bool) Owner {
	bare := !slices.ContainsFunc(bareMarks, func(name string) bool { return !has(name) })

	switch {
	case slices.ContainsFunc(repositoryMarks, has), bare:
		return Repository
	case slices.ContainsFunc(projectMarks, has):
		return Project
	case slices.ContainsFunc(syncMarks, has):
		return Sync
	default:
		return User
	}
}

// OnDisk is ByContent for a folder that was not listed, and what the
// disk tells about the folder itself besides: macOS treats it as a
// package, whatever its name (the Finder's bundle flag is set on it,
// or it is laid out as a bundle).
func OnDisk(dir string) Owner {
	owner := ByContent(func(name string) bool {
		var st unix.Stat_t

		return unix.Lstat(filepath.Join(dir, name), &st) == nil
	})
	if owner != User {
		return owner
	}

	if Packaged(dir) {
		return Package
	}

	return User
}

// finderInfo is the extended attribute in which the Finder keeps its
// flags for a folder; the flags are two bytes at flagsOffset, and
// hasBundle among them marks a folder shown as one file.
const (
	finderInfo     = "com.apple.FinderInfo"
	finderInfoSize = 32
	flagsOffset    = 8
	hasBundle      = 0x2000
)

// Packaged reports whether macOS treats a folder as a package for a
// reason other than its name: the Finder's bundle flag is set on it,
// or it is laid out as a bundle.
func Packaged(dir string) bool {
	var info [finderInfoSize]byte

	n, err := unix.Lgetxattr(dir, finderInfo, info[:])
	if err == nil && n == finderInfoSize &&
		(uint16(info[flagsOffset])<<8|uint16(info[flagsOffset+1]))&hasBundle != 0 {
		return true
	}

	var st unix.Stat_t

	return unix.Lstat(filepath.Join(dir, "Contents", "Info.plist"), &st) == nil &&
		st.Mode&unix.S_IFMT == unix.S_IFREG
}

// Code reports whether a file of that name is program code: a library,
// an object file, an executable of another system. A program needs it
// where it is, whoever downloaded it and however many copies there
// are.
//
// The name is all the two modules share here, on purpose. The
// large-files module goes one step further on its own (programFile in
// internal/modules/large/scope.go): a file with the permission to run
// it and no extension of a known user type (a film, an archive, a disk
// image, an installer) counts as a program there too. The duplicate
// finder does not take that step, and must not be given it by moving
// the rule here: it compares what files hold, a photo copied from a
// camera card or any FAT or exFAT disk is marked executable as often
// as not, and with that rule exactly the duplicates people have most
// of would never be found. So an executable without a telling name is
// left out by the one module and compared by the other, and that is
// the one difference between them that is meant.
func Code(name string) bool {
	lower := strings.ToLower(name)

	return slices.Contains(codeExtensions, filepath.Ext(lower)) || versioned.MatchString(lower)
}

// versioned is how a shared library carries its version after the
// extension: libfoo.so.1, libfoo.so.1.2.3.
var versioned = regexp.MustCompile(`\.so\.[0-9]`)

// Within says whose the nearest folder above a path is that is not
// the user's, going by names and places alone: rel is the path of an
// entry below the home directory, with forward slashes, and every
// folder on the way to it is asked (not the entry itself).
func Within(rel string) Owner {
	comps := strings.Split(rel, "/")

	for i := range len(comps) - 1 {
		if owner := ByName(comps[i]); owner != User {
			return owner
		}

		if owner := AtHome(strings.Join(comps[:i+1], "/")); owner != User {
			return owner
		}
	}

	return User
}
