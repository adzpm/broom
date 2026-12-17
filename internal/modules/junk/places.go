package junk

import (
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/safedelete"
)

// Why a folder an environment variable names is not looked at. {var}
// is the variable with its value, {why} what the place holds. Without a
// final period: the command line prints them as warnings, which end in
// one of their own.
const (
	varNotAbsolute = "{var} is not an absolute path, so broom does not look there"
	varOutside     = "{var} points outside your home folder, so broom does not look there"
	varHome        = "{var} is your home folder itself, so broom does not look there"
	varLink        = "{var} leads through a symbolic link, so broom does not look there"
	varOtherVolume = "{var} points to another volume than your home folder, so broom does not look there"
	varProtected   = "{var} points to a folder broom protects ({why}), so broom does not look there"
	varCovered     = "{var} is a folder another rule of broom already looks through, " +
		"so broom does not look there a second time"
)

// notScanned is what a place broom does not look at says, in place of
// a reason to keep it: a badge.
const notScanned = "not scanned"

// fromVar returns the folder an environment variable names, elem
// joined to it, when the variable is set and the folder may be looked
// at; otherwise "" and, for a variable that is set, why not. See place.
func fromVar(e env.Env, name string, elem ...string) (string, *unscanned) {
	value := e.Var(name)
	if value == "" {
		return "", nil
	}

	return place(e, name, value, elem...)
}

// place judges the folder a variable names, the way the program that
// reads the variable finds it: a leading ~ is the home folder, as
// Python's os.path.expanduser makes it. The folder (and the one elem
// leads to inside it) is looked at only when it is an absolute path
// inside the home folder, not the home folder itself, on the home
// volume, reached without a symbolic link, and neither at nor above a
// place of the engine's hard denylist, nor inside one that protects
// what is below it (the user's own folders, synced storage, keys), nor
// inside a library package. Otherwise nothing there is declared,
// listed or opened, and the place is said not to be scanned.
func place(e env.Env, name, value string, elem ...string) (string, *unscanned) {
	shown := name + "=" + core.Visible(value)
	refuse := func(why, what string) (string, *unscanned) {
		reason := strings.ReplaceAll(strings.ReplaceAll(why, "{var}", shown), "{why}", what)

		return "", &unscanned{name: name, value: value, reason: reason}
	}

	expanded := value
	if value == "~" || strings.HasPrefix(value, "~/") {
		expanded = e.Home + value[1:]
	}

	if !filepath.IsAbs(expanded) {
		return refuse(varNotAbsolute, "")
	}

	clean := filepath.Clean(expanded)
	dir := filepath.Join(append([]string{clean}, elem...)...)

	rel, err := filepath.Rel(e.Home, clean)

	switch {
	case err != nil || rel == ".." || strings.HasPrefix(rel, "../"):
		return refuse(varOutside, "")
	case rel == ".":
		return refuse(varHome, "")
	}

	if why := onHomeVolume(e.Home, clean); why != "" {
		return refuse(why, "")
	}

	// ~/Library/Caches and ~/Library/Logs are on the denylist (they are
	// never removed themselves) and are what the rules over application
	// caches and logs look through, entry by entry: a model cache below
	// them would be listed by those rules already.
	for _, covered := range [][]string{{"Library", "Caches"}, {"Library", "Logs"}} {
		if strings.EqualFold(clean, e.HomePath(covered...)) {
			return refuse(varCovered, "")
		}
	}

	for _, p := range []string{clean, dir} {
		if what := protects(e, p); what != "" {
			return refuse(varProtected, what)
		}
	}

	return dir, nil
}

// protects says what the hard denylist protects at, below or around
// dir, or "". The comparison ignores the letter case, as the volume of
// a Mac does.
func protects(e env.Env, dir string) string {
	lower := strings.ToLower(dir)

	for _, p := range safedelete.HardDenylist(e.Root, e.Home) {
		at := strings.ToLower(p.Path)

		switch {
		case lower == at, strings.HasPrefix(at, lower+"/"):
			// At it, or above it: what the rule would take holds it.
			return p.Reason
		case strings.HasPrefix(lower, at+"/") && p.Level != safedelete.ProtectSelf:
			// Inside a place whose content is protected.
			return p.Reason
		}
	}

	if slices.ContainsFunc(strings.Split(dir, string(filepath.Separator)), safedelete.ProtectedName) {
		return "inside a library package or a backup store"
	}

	return ""
}

// onHomeVolume checks the part of dir that exists, from the home folder
// down: no symbolic link on the way, and no other volume. A folder that
// does not exist yet has nothing in it to find, and is no reason to
// warn.
func onHomeVolume(home, dir string) string {
	var top unix.Stat_t
	if lstat(home, &top) != nil {
		return varOtherVolume
	}

	rel, _ := filepath.Rel(home, dir)
	path := home

	for comp := range strings.SplitSeq(rel, string(filepath.Separator)) {
		path = filepath.Join(path, comp)

		var st unix.Stat_t

		// What does not exist, or cannot be looked at, holds nothing the
		// scan would find: the scan itself stops there.
		if lstat(path, &st) != nil {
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

// lstat looks at a path without following a link. A test that cannot
// mount a volume replaces it to see another device.
var lstat = unix.Lstat

// orHome returns dir when it is set, and otherwise the default below
// the home folder.
func orHome(e env.Env, dir string, def ...string) string {
	if dir != "" {
		return dir
	}

	return e.HomePath(def...)
}
