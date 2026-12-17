package junk

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// Why a folder an environment variable names is not looked at. Each is
// a sentence of its own; {var} is the variable with its value.
const (
	varNotAbsolute = "{var} is not an absolute path, so broom does not look there."
	varOutside     = "{var} points outside your home folder, so broom does not look there."
	varLink        = "{var} leads through a symbolic link, so broom does not look there."
	varOtherVolume = "{var} points to another volume than your home folder, so broom does not look there."
)

// notScanned is what a place broom does not look at says, in place of
// a reason to keep it: a badge.
const notScanned = "not scanned"

// fromVar returns the folder an environment variable names, elem
// joined to it, when the variable is set and the folder may be looked
// at: an absolute path inside the home folder, on the home volume,
// reached without a symbolic link. Otherwise it returns "" and, for a
// variable that is set, why it is not looked at.
func fromVar(e env.Env, name string, elem ...string) (string, *unscanned) {
	value := e.Var(name)
	if value == "" {
		return "", nil
	}

	shown := name + "=" + core.Visible(value)
	refuse := func(why string) (string, *unscanned) {
		path := value
		if filepath.IsAbs(value) {
			path = filepath.Clean(value)
		}

		return "", &unscanned{name: name, path: path, reason: strings.ReplaceAll(why, "{var}", shown)}
	}

	if !filepath.IsAbs(value) {
		return refuse(varNotAbsolute)
	}

	dir := filepath.Join(append([]string{filepath.Clean(value)}, elem...)...)

	rel, err := filepath.Rel(e.Home, filepath.Clean(value))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return refuse(varOutside)
	}

	why := onHomeVolume(e.Home, filepath.Clean(value))
	if why != "" {
		return refuse(why)
	}

	return dir, nil
}

// onHomeVolume checks the part of dir that exists, from the home folder
// down: no symbolic link on the way, and no other volume. A folder that
// does not exist yet has nothing in it to find, and is no reason to
// warn.
func onHomeVolume(home, dir string) string {
	var top unix.Stat_t
	if unix.Lstat(home, &top) != nil {
		return varOtherVolume
	}

	rel, _ := filepath.Rel(home, dir)
	path := home

	for comp := range strings.SplitSeq(rel, string(filepath.Separator)) {
		path = filepath.Join(path, comp)

		var st unix.Stat_t

		// What does not exist, or cannot be looked at, holds nothing the
		// scan would find: the scan itself stops there.
		if unix.Lstat(path, &st) != nil {
			return ""
		}

		switch {
		case st.Mode&unix.S_IFMT == unix.S_IFLNK:
			return varLink
		case st.Dev != top.Dev:
			return varOtherVolume
		}
	}

	return ""
}

// orHome returns dir when it is set, and otherwise the default below
// the home folder.
func orHome(e env.Env, dir string, def ...string) string {
	if dir != "" {
		return dir
	}

	return e.HomePath(def...)
}
