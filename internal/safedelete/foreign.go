package safedelete

import (
	"slices"
	"strings"
)

// reasonInstallation explains the protection of another macOS
// installation on a volume.
const reasonInstallation = "part of another macOS installation on this volume"

// systemTop are the folders at the root of a volume that hold a macOS
// installation (or a backup of one).
var systemTop = []string{
	"Applications", "Library", "System", "Users", "Volumes", "private", "usr", "bin", "sbin",
	"cores", "opt", "etc", "var", "tmp", "dev", "home", "Network",
}

// otherInstallation refuses, on any volume but the system's own, the
// top-level folders of a macOS installation, the home folders in its
// Users folder with their Library, and everything in their .ssh and
// Library/Keychains. Checked by name and case-insensitively, as the
// volume may hold a copy of a Mac, or a Mac's disk in target mode.
func (e *Engine) otherInstallation(path string) error {
	mount := ""

	for _, m := range mountPoints() {
		if m != "/" && inside(path, m) && len(m) > len(mount) {
			mount = m
		}
	}

	if mount == "" || mount == e.env.Root {
		return nil
	}

	if !installationPart(strings.Split(strings.TrimPrefix(path, mount+"/"), "/")) {
		return nil
	}

	return &DeniedError{Path: path, Reason: reasonInstallation}
}

// installationPart reports whether a path, given by its components
// below the root of a volume, is part of a macOS installation there.
func installationPart(comps []string) bool {
	is := func(i int, name string) bool { return len(comps) > i && strings.EqualFold(comps[i], name) }

	const (
		top      = 1 // a folder at the root of the volume
		home     = 2 // Users/<name>
		inHome   = 3 // Users/<name>/<entry>
		keychain = 3 // index of Keychains in Users/<name>/Library/Keychains
	)

	switch {
	case len(comps) == top:
		return slices.ContainsFunc(systemTop, func(n string) bool { return strings.EqualFold(n, comps[0]) })
	case !is(0, "Users"):
		return false
	case len(comps) == home:
		return true
	case len(comps) == inHome && is(home, "Library"):
		return true
	default:
		return is(home, ".ssh") || is(home, "Library") && is(keychain, "Keychains")
	}
}
