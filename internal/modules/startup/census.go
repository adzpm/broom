package startup

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/plist"
)

// census maps every launchd label that a property list on this Mac
// defines onto the files that define it.
//
// It exists because launchd knows a service by its label and nothing
// else. Any file may claim any label: a copy of a property list from
// /Library, a pair of installers that share a name, or a file put
// there on purpose with the label of Apple's Dock. A launchctl
// command names a label, so before broom runs one for a file of the
// user it makes sure that no other file defines that label.
type census map[string][]string

// takeCensus reads the label of every property list that can define
// a service: the user's and the two system-wide folders, Apple's own
// folders, the agents and daemons applications keep inside their
// bundle, and those the background items store knows. It only reads.
func takeCensus(e env.Env, store btmStore) census {
	c := make(census)

	for _, dir := range definitionFolders(e) {
		for _, path := range first(propertyLists(dir)) {
			for _, label := range readLabels(path) {
				c.add(label, path)
			}
		}
	}

	for _, rec := range store.Records {
		// A legacy record is a file of the folders above.
		if rec.is(btmLegacy) || (!rec.is(btmAgent) && !rec.is(btmDaemon)) {
			continue
		}

		// The identifier is the type and the label: "8.com.example.agent".
		_, label, ok := strings.Cut(rec.Identifier, ".")
		if !ok {
			continue
		}

		// A record whose file is gone defines nothing any more.
		location := realPath(e, storeLocation(store, rec))
		if _, err := os.Lstat(location); location == "" || err != nil {
			continue
		}

		c.add(label, location)
	}

	return c
}

// definitionFolders are the folders whose property lists launchd, or
// an application through macOS, can load a service from.
func definitionFolders(e env.Env) []string {
	folders := []string{
		e.HomePath("Library", "LaunchAgents"),
		e.SysPath("Library", "LaunchAgents"),
		e.SysPath("Library", "LaunchDaemons"),
		e.SysPath("System", "Library", "LaunchAgents"),
		e.SysPath("System", "Library", "LaunchDaemons"),
		e.SysPath("Library", "Apple", "System", "Library", "LaunchAgents"),
		e.SysPath("Library", "Apple", "System", "Library", "LaunchDaemons"),
	}

	// Agents and daemons inside application bundles, registered with
	// macOS or not.
	for _, apps := range []string{e.SysPath("Applications"), e.HomePath("Applications")} {
		entries, err := os.ReadDir(apps)
		if err != nil {
			continue
		}

		for _, entry := range entries {
			if !entry.IsDir() || !strings.HasSuffix(entry.Name(), ".app") {
				continue
			}

			library := filepath.Join(apps, entry.Name(), "Contents", "Library")
			folders = append(folders, filepath.Join(library, "LaunchAgents"), filepath.Join(library, "LaunchDaemons"))
		}
	}

	return folders
}

// readLabels reads the labels a property list gives its service:
// one, or, when the file gives the key more than once, every value it
// gives, because which of them launchd takes is not known. None when
// the file gives no label or cannot be read.
func readLabels(path string) []string {
	// Through a link as well: what a link in one of these folders
	// leads to defines a service like any other file there.
	data, err := plist.ReadFollowing(path, jobLimits.Size)
	if err != nil {
		return nil
	}

	parsed, err := plist.Parse(data, jobLimits)
	if err != nil {
		return nil
	}

	doc, err := parsed.Dict()
	if err != nil {
		return nil
	}

	labels := []string{str(doc["Label"])}

	for _, value := range parsed.Repeated["Label"] {
		labels = append(labels, str(value))
	}

	return labels
}

// storeLocation is where the item of a record lives, given the
// records it may be contained in.
func storeLocation(store btmStore, rec btmRecord) string {
	for _, container := range store.Records {
		if container.Identifier == rec.Container {
			return location(rec, container)
		}
	}

	return location(rec, btmRecord{})
}

func (c census) add(label, path string) {
	if label == "" || !launchd.ValidLabel(label) {
		return
	}

	for _, known := range c[label] {
		if sameFile(known, path) {
			return
		}
	}

	c[label] = append(c[label], path)
}

// rivals returns the files other than self that define the label.
func (c census) rivals(label, self string) []string {
	var others []string

	for _, path := range c[label] {
		if !sameFile(path, self) {
			others = append(others, path)
		}
	}

	return others
}
