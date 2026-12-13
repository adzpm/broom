package dupes

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/safedelete"
)

// DefaultMinSize is the smallest file compared unless the user says
// otherwise: below it, duplicates free little and number in the
// thousands.
const DefaultMinSize int64 = 1_000_000

// Options say where a search looks and what it compares.
type Options struct {
	// Folders are searched, each with everything below it. They are
	// absolute and clean.
	Folders []string
	// MinSize is the size in bytes of the smallest file compared. Files
	// of no length are never compared.
	MinSize int64
	// Swept are folders that other parts of broom empty: the roots of
	// the rules of the other modules. They are never searched, chosen
	// or not, so that no copy in one of them is ever the one that
	// stays. The Trash, caches, logs and temporary folders are left
	// out without being named here.
	Swept []string
}

// DefaultOptions are the folders and the size the configuration asks
// for; without one, the home directory and DefaultMinSize.
func DefaultOptions(e env.Env, cfg config.Config) Options {
	opts := Options{Folders: slices.Clone(cfg.Duplicates.Folders), MinSize: cfg.Duplicates.MinSize}

	if len(opts.Folders) == 0 {
		opts.Folders = []string{e.Home}
	}

	if opts.MinSize <= 0 {
		opts.MinSize = DefaultMinSize
	}

	return opts
}

// Reasons a chosen folder is not searched.
const (
	whyMissing    = "not found"
	whyNotFolder  = "not a folder"
	whyNoAccess   = "no access"
	whyOutside    = "outside the sandbox"
	whyRelative   = "not an absolute path"
	whyPackage    = "inside an application bundle or a package"
	whyTrash      = "the Trash: a copy there is not one to keep"
	whyDisposable = "a place that gets emptied (caches, logs, temporary files): a copy there is not one to keep"
	whyRepo       = "inside a repository, where every file is needed in its place"
	whyOffline    = "not downloaded to this Mac"
)

// resolve turns the chosen folders into the ones to walk: real
// directories, symbolic links resolved, each once. It reports the
// ones that cannot be searched, and why.
func resolve(e env.Env, skip *skipper, chosen []string) ([]string, []Unsearched) {
	var (
		folders []string
		left    []Unsearched
	)

	for _, folder := range chosen {
		path, why := resolveFolder(e, skip, folder)
		if why != "" {
			left = append(left, Unsearched{Path: folder, Why: why})

			continue
		}

		folders = append(folders, path)
	}

	slices.Sort(folders)

	// A folder chosen twice, or under two names, is searched once. One
	// inside another stays on the list: it may lie where the search of
	// the outer one does not go, like a folder of ~/Library. The walk
	// enters each chosen folder from the list only.
	return slices.Compact(folders), left
}

// resolveFolder checks one chosen folder and returns the path to
// walk, or why it is not searched.
func resolveFolder(e env.Env, skip *skipper, folder string) (string, string) {
	if !filepath.IsAbs(folder) {
		return "", whyRelative
	}

	path, err := filepath.EvalSymlinks(filepath.Clean(folder))

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", whyMissing
	case err != nil && fsscan.Denied(err):
		return "", whyNoAccess
	case err != nil:
		return "", err.Error()
	}

	var st unix.Stat_t

	err = unix.Lstat(path, &st)

	switch {
	case err != nil && fsscan.Denied(err):
		return "", whyNoAccess
	case err != nil:
		return "", whyMissing
	case !isDir(&st):
		return "", whyNotFolder
	case dataless(&st):
		return "", whyOffline // listing it would make macOS download it
	}

	// Inside the home directory the path is spelled from the home the
	// environment names, which is how the engine reaches it.
	if home, err := filepath.EvalSymlinks(e.Home); err == nil && within(path, home) {
		path = filepath.Join(e.Home, strings.TrimPrefix(path, home))
	}

	if !within(path, e.Root) {
		return "", whyOutside
	}

	return path, skip.chosen(path)
}

// Reasons a folder met on the way is left out. They are counted in
// Stats.Skipped.
const (
	SkipLibrary    = "the Library folder"
	SkipTrash      = "the Trash"
	SkipDisposable = "caches, logs and other places that get emptied"
	SkipPackage    = "application bundles and packages"
	SkipCloud      = "cloud storage"
	SkipRepo       = "repositories"
	SkipVCS        = "version control internals"
	SkipTools      = "tool caches"
	SkipHidden     = "hidden folders"
	SkipExcluded   = "excluded in the configuration"
	SkipProtected  = "protected by broom"
	SkipVolume     = "other volumes"
	SkipOffline    = "folders not downloaded"
)

// What a search leaves out, as the interface says it.
const (
	// LeftOut is left out of a folder that holds it, and searched
	// when the user adds it as a folder of its own.
	LeftOut = "~/Library, hidden folders, cloud storage, other volumes"
	// NeverSearched is left out even when the user adds it.
	NeverSearched = "the Trash, caches, logs and temporary folders; repositories (any folder with .git in " +
		"it) and tool caches; application bundles and packages; files not downloaded from iCloud; " +
		"symbolic links"
)

// packageSuffixes end the names of folders that macOS shows as one
// file: applications, libraries, projects, documents. A file inside
// one is part of the whole and is never a duplicate to remove. A
// folder is also a package when the Finder says so, see packaged.
var packageSuffixes = []string{
	".app", ".appex", ".bundle", ".framework", ".xcframework", ".plugin", ".kext", ".xpc",
	".prefpane", ".qlgenerator", ".mdimporter", ".saver", ".component", ".vst", ".vst3",
	".clap", ".aaxplugin", ".driver", ".dext", ".systemextension", ".service", ".osax",
	".colorpicker", ".wdgt", ".action", ".workflow", ".scptd", ".docset", ".docc",
	".doccarchive", ".dsym", ".lproj", ".nib", ".storyboardc", ".swiftmodule",
	".xcodeproj", ".xcworkspace", ".xcassets", ".xcdatamodel", ".xcdatamodeld", ".xcarchive",
	".xcresult", ".xcappdata", ".xctest", ".xcuserdatad", ".playground", ".playgroundbook",
	".swiftpm", ".mlpackage", ".mlmodelc",
	".photoslibrary", ".photolibrary", ".migratedphotolibrary", ".aplibrary", ".musiclibrary",
	".tvlibrary", ".imovielibrary", ".fcpbundle", ".theater", ".logicx", ".band",
	".lrlibrary", ".lrdata", ".cocatalog", ".cosessiondb", ".screenflow", ".pxd", ".pxm",
	".sparsebundle", ".backupbundle", ".backupdb", ".dmgpart", ".abbu", ".mbox",
	".rtfd", ".pages", ".numbers", ".key", ".scriv", ".ofocus", ".oo3", ".graffle",
	".textbundle", ".tmbundle", ".download", ".savedstate",
	".vmwarevm", ".pvm", ".utm", ".parallels", ".dtbase2", ".pkg", ".mpkg",
}

// packageNames are packages that carry no suffix.
var packageNames = []string{"Photo Booth Library"}

// repoMarks are what a folder holds when it is the working tree of a
// repository: a folder of that name, or, in a linked working tree or
// a submodule, a file. Every file of a working tree is needed where
// it is, so the tree is left out whole.
var repoMarks = []string{".git", ".hg", ".svn", ".jj", ".bzr"}

// vcsNames are the folders in which version control keeps its own
// objects. Identical files there are how it works.
var vcsNames = []string{".git", ".hg", ".svn", ".bzr", ".jj", ".repo", "CVS"}

// toolNames are folders that tools fill and rebuild: dependencies,
// build output, caches. Hidden ones are covered by the hidden rule.
var toolNames = []string{
	"node_modules", "bower_components", "Pods", "Carthage", "DerivedData", "__pycache__",
	"site-packages", "venv",
}

// cloudNames are the folders synced storage keeps directly in the
// home directory. Removing a file there removes it everywhere.
var cloudNames = []string{
	"Dropbox", "Google Drive", "GoogleDrive", "OneDrive", "Box", "Box Sync", "pCloud Drive",
	"MEGA", "Yandex.Disk", "Nextcloud", "Creative Cloud Files", "iCloud Drive (Archive)",
}

// trashNames are the folders in which deleted files wait to be
// emptied: the Trash of a home directory and of a volume on macOS,
// and what other systems keep on a disk or a share they also use:
// Windows, network storage, Linux desktops (see trashName for the
// ones with a user number in the name).
var trashNames = []string{
	".Trash", ".Trashes",
	"$RECYCLE.BIN", "RECYCLER", "RECYCLED",
	"#recycle", "@Recycle", ".recycle", "Network Trash Folder",
}

// trashPrefix starts the name of a Linux desktop's bin on a volume:
// ".Trash-1000".
const trashPrefix = ".trash-"

// trashName reports whether a folder of that name is a bin.
func trashName(name string) bool {
	return named(trashNames, name) || strings.HasPrefix(strings.ToLower(name), trashPrefix)
}

// named reports whether name is one of names, whatever the case of
// its letters: most Mac volumes do not tell "A" from "a".
func named(names []string, name string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, name) })
}

// isPackage reports whether a folder of that name is a bundle or a
// package.
func isPackage(name string) bool {
	lower := strings.ToLower(name)

	return named(packageNames, name) || slices.ContainsFunc(packageSuffixes, func(suffix string) bool {
		return strings.HasSuffix(lower, suffix) && len(lower) > len(suffix)
	})
}

// place is the identity of a directory. A directory is recognized by
// it under every spelling of its path: other letter case, a link.
type place struct{ dev, ino uint64 }

// verdict is why a place is not searched: as counted when the walk
// meets it, and as told when the user chose a folder in it.
type verdict struct{ skip, why string }

// skipper decides which folders a search does not enter.
type skipper struct {
	root, home string
	excluded   []string
	// atHome are folders left out, unless chosen, by their path below
	// the home directory.
	atHome map[string]string
	// never are the places no search enters, chosen or not: where
	// nothing may be touched, and where things get emptied.
	never map[place]verdict
}

func newSkipper(e env.Env, cfg config.Config, swept []string) *skipper {
	s := &skipper{
		root:     e.Root,
		home:     e.Home,
		excluded: cfg.Exclude,
		atHome: map[string]string{
			e.HomePath("Library"):   SkipLibrary,
			e.HomePath("go", "pkg"): SkipTools,
		},
		never: make(map[place]verdict),
	}

	for _, name := range cloudNames {
		s.atHome[e.HomePath(name)] = SkipCloud
	}

	for _, p := range safedelete.HardDenylist(e.Root, e.Home) {
		if p.Level == safedelete.ProtectTree {
			s.forbid(p.Path, verdict{SkipProtected, "protected: " + p.Reason})
		}
	}

	s.forbid(e.TrashDir(), verdict{SkipTrash, whyTrash})

	for _, path := range slices.Concat(emptied(e), swept) {
		// A folder that holds the home directory is not one that gets
		// emptied, whatever declared it.
		if !within(e.Home, path) {
			s.forbid(path, verdict{SkipDisposable, whyDisposable})
		}
	}

	return s
}

// emptied are the places whose content comes and goes on its own:
// caches, logs, temporary files. A copy there may be gone tomorrow.
func emptied(e env.Env) []string {
	return []string{
		e.HomePath("Library", "Caches"),
		e.HomePath("Library", "Logs"),
		e.HomePath(".cache"),
		e.SysPath("Library", "Caches"),
		e.SysPath("Library", "Logs"),
		e.SysPath("tmp"),
		e.SysPath("private", "tmp"),
		e.SysPath("private", "var", "tmp"),
		e.SysPath("private", "var", "folders"),
	}
}

// forbid notes the directory a path leads to right now, if there is
// one. The first verdict on a directory stands.
func (s *skipper) forbid(path string, v verdict) {
	var st unix.Stat_t

	// Stat follows symbolic links on purpose: the verdict belongs to
	// the directory the name leads to.
	if unix.Stat(path, &st) != nil {
		return
	}

	id := place{devOf(&st), st.Ino}
	if _, known := s.never[id]; !known {
		s.never[id] = v
	}
}

// excludes reports whether the user excluded the path or a folder
// above it.
func (s *skipper) excludes(path string) bool {
	return slices.ContainsFunc(s.excluded, func(ex string) bool { return within(path, ex) })
}

// byName says why a folder of that name is never searched, chosen or
// not, or nothing.
func byName(name string) verdict {
	switch {
	case trashName(name):
		return verdict{SkipTrash, whyTrash}
	case named(vcsNames, name):
		return verdict{SkipVCS, whyRepo}
	case named(toolNames, name):
		return verdict{SkipTools, whyDisposable}
	case isPackage(name):
		return verdict{SkipPackage, whyPackage}
	default:
		return verdict{}
	}
}

// chosen says why a folder the user chose is not searched, or
// nothing when it is. Choosing a folder answers for a hidden one, for
// ~/Library and for another volume. It does not answer for the Trash
// and other places that get emptied, for the inside of a package or
// of a repository, or for what nothing may touch: the folder and
// every folder above it, up to the root of the environment, are
// asked about.
func (s *skipper) chosen(path string) string {
	for dir := path; within(dir, s.root); dir = filepath.Dir(dir) {
		if v := byName(filepath.Base(dir)); v.why != "" {
			return v.why
		}

		var st unix.Stat_t
		if unix.Lstat(dir, &st) == nil {
			if v, ok := s.never[place{devOf(&st), st.Ino}]; ok {
				return v.why
			}

			if packaged(dir) {
				return whyPackage
			}
		}

		if repositoryAt(dir) {
			return whyRepo
		}

		if dir == filepath.Dir(dir) {
			break
		}
	}

	return ""
}

// bareMarks are what a repository without a working tree holds
// directly: where its head points, and its objects. Its pack files
// are how it stores things, not copies of anything.
var bareMarks = []string{"HEAD", "objects"}

// repository reports whether a folder is the working tree of a
// repository, or a repository without one. has tells whether the
// folder holds an entry of a name.
func repository(has func(name string) bool) bool {
	return slices.ContainsFunc(repoMarks, has) || !slices.ContainsFunc(bareMarks, func(name string) bool {
		return !has(name)
	})
}

// repositoryAt is repository for a folder that was not listed.
func repositoryAt(dir string) bool {
	return repository(func(name string) bool {
		var st unix.Stat_t

		return unix.Lstat(filepath.Join(dir, name), &st) == nil
	})
}

// dir says why a folder met below a chosen one is not entered, or
// nothing when it is, from its path and name alone. The walk asks
// place about the folder itself as well.
func (s *skipper) dir(path, name string) string {
	if reason, ok := s.atHome[path]; ok {
		return reason
	}

	if v := byName(name); v.skip != "" {
		return v.skip
	}

	switch {
	case s.excludes(path):
		return SkipExcluded
	case filepath.Dir(path) == s.home && strings.HasPrefix(name, "OneDrive"):
		return SkipCloud
	case strings.HasPrefix(name, "."):
		return SkipHidden
	default:
		return ""
	}
}

// place says why the directory with that identity is not entered, or
// nothing when it is.
func (s *skipper) place(st *unix.Stat_t) string {
	return s.never[place{devOf(st), st.Ino}].skip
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

// packaged reports whether macOS treats a folder as a package for a
// reason other than its name: the Finder's bundle flag is set on it,
// or it is laid out as a bundle.
func packaged(dir string) bool {
	var info [finderInfoSize]byte

	n, err := unix.Lgetxattr(dir, finderInfo, info[:])
	if err == nil && n == finderInfoSize &&
		(uint16(info[flagsOffset])<<8|uint16(info[flagsOffset+1]))&hasBundle != 0 {
		return true
	}

	var st unix.Stat_t

	return unix.Lstat(filepath.Join(dir, "Contents", "Info.plist"), &st) == nil && regular(&st)
}

// sidecar reports whether a file of that name holds no content of its
// own: the "._name" files that carry another file's attributes on
// volumes that cannot store them, and the Finder's folder settings.
func sidecar(name string) bool {
	return strings.HasPrefix(name, "._") || name == ".DS_Store"
}
