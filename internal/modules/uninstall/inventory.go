package uninstall

import (
	"github.com/adzpm/broom/internal/env"
)

// Installed is one application as the uninstaller lists it, for
// another module that works on the same applications: the list of
// outdated applications is handed this inventory by the registry
// (registry/updates.go), so that both look at the same applications
// in the same places and read them the same way.
type Installed struct {
	// Path is the bundle, absolute and clean: /Applications/Zed.app.
	Path string
	// Name is what Finder shows: the file name without its extension.
	Name string
	// ID is the bundle identifier; empty when Info.plist says none.
	ID string
	// Short is CFBundleShortVersionString, the version a person reads;
	// Build is CFBundleVersion, the one updaters compare.
	Short, Build string
	// Feed is SUFeedURL, where Sparkle looks for updates.
	Feed string
	// Keystone is set when Google's updater keeps it up to date.
	Keystone bool
	// Store is set for an application from the Mac App Store: it has
	// the App Store's receipt.
	Store bool
	// Link is set when the entry is a symbolic link; Alias when it leads
	// to another application of the list.
	Link, Alias bool
	// System is set for an application that ships with macOS.
	System bool
	// Unread is set when its Info.plist is there and could not be read.
	Unread bool
}

// Inventory lists the installed applications as the uninstaller finds
// them, sorted by name. It reads names and Info.plist files and runs
// nothing: no tool is asked, and nothing is measured.
func Inventory(e env.Env) []Installed {
	apps := discover(e)
	out := make([]Installed, 0, len(apps))

	for _, a := range apps {
		out = append(out, Installed{
			Path: a.path, Name: a.name, ID: a.id,
			Short: a.about.Short, Build: a.about.Version, Feed: a.about.Feed,
			Keystone: a.about.Keystone != "",
			Store:    a.store, Link: a.link, Alias: a.aliasOf != nil, System: a.system, Unread: a.unread,
		})
	}

	return out
}
