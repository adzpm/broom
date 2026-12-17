package artifacts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/userfiles"
)

// Reasons a folder of the configuration is not searched.
const (
	whyMissing   = "not found"
	whyNotFolder = "not a folder"
	whyNoAccess  = "no access"
	whyOffline   = "not downloaded to this Mac"
	whyOutside   = "outside the home folder"
	whyVolume    = "on another volume than the home folder"
	whyLeftOut   = "in a place that holds no projects of yours: the Library, the Trash, a hidden folder, " +
		"a bundle or package, the home of a tool, synced storage, or the dependencies of a project"
)

// unsearched is a folder of the configuration that is not searched,
// and why.
type unsearched struct {
	path, why string
}

// Folders are the folders a scan searches: those of the configuration
// (artifacts.folders), or the home directory.
func Folders(e env.Env, cfg config.Config) []string {
	if len(cfg.Artifacts.Folders) == 0 {
		return []string{e.Home}
	}

	return slices.Clone(cfg.Artifacts.Folders)
}

// resolve turns the folders to search into the ones to walk: real
// folders of the home volume, inside the home folder and in a place
// the walk would enter, each once and none inside another. It says
// which are not searched, and why.
func resolve(e env.Env, cfg config.Config, dev uint64) ([]string, []unsearched) {
	var (
		folders []string
		left    []unsearched
	)

	for _, folder := range Folders(e, cfg) {
		path, why := resolveFolder(e, dev, folder)
		if why != "" {
			left = append(left, unsearched{path: folder, why: why})

			continue
		}

		folders = append(folders, path)
	}

	slices.Sort(folders)
	folders = slices.Compact(folders)

	// One inside another is walked with the outer one.
	return slices.DeleteFunc(folders, func(f string) bool {
		return slices.ContainsFunc(folders, func(outer string) bool {
			return outer != f && strings.HasPrefix(f, outer+string(filepath.Separator))
		})
	}), left
}

// resolveFolder checks one folder to search and returns the path to
// walk, or why it is not searched.
func resolveFolder(e env.Env, dev uint64, folder string) (string, string) {
	if !filepath.IsAbs(folder) {
		return "", whyMissing
	}

	path, err := filepath.EvalSymlinks(filepath.Clean(folder))

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", whyMissing
	case err != nil && fsscan.Denied(err):
		return "", whyNoAccess
	case err != nil:
		return "", whyMissing
	}

	// Inside the home directory the path is spelled from the home the
	// environment names, which is how the engine reaches it.
	home, err := filepath.EvalSymlinks(e.Home)
	if err != nil {
		return "", whyMissing
	}

	// Compared as the volume compares names: /users/x is the home
	// folder /Users/x.
	switch {
	case fold(path) == fold(home):
		return e.Home, ""
	case len(path) <= len(home) || path[len(home)] != filepath.Separator || fold(path[:len(home)]) != fold(home):
		return "", whyOutside
	}

	path = spelledOnDisk(e.Home, path[len(home)+1:])

	return path, checkFolder(e, dev, path)
}

// spelledOnDisk is a folder below the home directory, spelled as the
// volume spells it: "~/developer" names ~/Developer on a Mac volume,
// and what is compared with the folder later (the paths lsof prints,
// the exclusions) has the volume's spelling. Each name is replaced by
// the entry of its folder that is the same object.
func spelledOnDisk(home, rel string) string {
	path := home

	for c := range strings.SplitSeq(rel, string(filepath.Separator)) {
		if c == "" {
			continue
		}

		path = filepath.Join(path, sameEntry(path, c))
	}

	return path
}

// sameEntry is the name under which a folder lists the entry it finds
// under name, or name.
func sameEntry(dir, name string) string {
	var want unix.Stat_t
	if unix.Lstat(filepath.Join(dir, name), &want) != nil {
		return name
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return name
	}

	for _, entry := range entries {
		if entry.Name() == name {
			return name
		}
	}

	for _, entry := range entries {
		var st unix.Stat_t

		if fold(entry.Name()) == fold(name) && unix.Lstat(filepath.Join(dir, entry.Name()), &st) == nil &&
			st.Ino == want.Ino && st.Dev == want.Dev {
			return entry.Name()
		}
	}

	return name
}

// checkFolder says why a folder inside the home directory is not
// searched, or nothing when it is.
func checkFolder(e env.Env, dev uint64, path string) string {
	var st unix.Stat_t

	err := unix.Lstat(path, &st)

	switch {
	case err != nil && fsscan.Denied(err):
		return whyNoAccess
	case err != nil:
		return whyMissing
	case st.Mode&unix.S_IFMT != unix.S_IFDIR:
		return whyNotFolder
	case devOf(&st) != dev:
		return whyVolume
	case dataless(&st):
		return whyOffline
	}

	rel, _ := filepath.Rel(e.Home, path)
	rel = filepath.ToSlash(rel)

	// The folder itself and every folder on the way from the home
	// directory must be one the walk would enter.
	comps := strings.Split(rel, "/")
	for i := range comps {
		dir := filepath.Join(e.Home, filepath.FromSlash(strings.Join(comps[:i+1], "/")))

		if !enters(strings.Join(comps[:i+1], "/")) || userfiles.Packaged(dir) || owned(dir) {
			return whyLeftOut
		}
	}

	return ""
}

// owned reports whether what a folder holds makes it a place the walk
// does not enter: an environment, the root of a sync folder.
func owned(dir string) bool {
	switch userfiles.OnDisk(dir) {
	case userfiles.Project, userfiles.Sync:
		return true
	case userfiles.User, userfiles.Package, userfiles.Application, userfiles.Repository, userfiles.VersionControl,
		userfiles.ToolCache:
	}

	return false
}
