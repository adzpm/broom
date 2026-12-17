package uninstall

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
	"github.com/adzpm/broom/internal/safedelete"
)

// appSuffix is how an application bundle is named.
const appSuffix = ".app"

// maxFolderDepth is how many folders below an Applications directory
// are looked into: /Applications/Utilities, and a vendor's folder with
// one folder per product inside.
const maxFolderDepth = 2

// maxPlist bounds how much of a property list is read.
const maxPlist = 4 << 20

// What reading one property list may cost, whatever the file says:
// an Info.plist nests a handful of levels and holds a few thousand
// values at most. Any application, and anything dropped among the
// launch agents, is a file nobody vouches for.
const (
	maxPlistDepth  = 32
	maxPlistValues = 200_000
	// maxArguments is how many of a launch agent's arguments are kept:
	// only the first, the program, is ever looked at.
	maxArguments = 16
)

// block is why an application is not offered for removal.
type block int

const (
	// blockNone: the application may go.
	blockNone block = iota
	// blockSystem: it ships with macOS.
	blockSystem
	// blockLink: a symbolic link stands where the bundle should be.
	blockLink
	// blockRunning: it is running, or nothing can tell whether it is.
	blockRunning
	// blockLocked: the user cannot move the bundle (owned by root).
	blockLocked
	// blockFlagged: the bundle is locked in Finder. No administrator
	// is needed, only the box unticked.
	blockFlagged
	// blockConfig: the configuration excludes it or switches it off.
	blockConfig
	// blockUnread: its Info.plist is there and broom could not read it,
	// so nothing tells what belongs to the application.
	blockUnread
)

// app is one installed application.
type app struct {
	// path is absolute and clean: /Applications/Zed.app.
	path string
	// name is what Finder shows: the file name without its extension.
	name string
	// names are all the names the application goes by, lower-cased:
	// the file name, CFBundleName and CFBundleDisplayName.
	names   []string
	version string
	// about is what its Info.plist says, as read.
	about info
	// id is the bundle identifier; empty when Info.plist says none.
	id string
	// helpers are the identifiers of bundles inside the application
	// that belong to the same developer: helpers, extensions, login
	// items. What is named after one of them is the application's.
	helpers []string
	// inner are the identifiers of every bundle inside, the developer's
	// or not (an updater framework brings its own). They count as
	// installed; nothing is attributed to the application by them.
	inner []string
	// bundles are the paths of the bundles inside: their signatures
	// name application groups the application itself may not.
	bundles []string
	// copies are other bundles with the same identifier that Spotlight
	// knows outside the Applications folders (a Downloads folder, a
	// mounted disk image). While one is there, what the application
	// left behind is that copy's as well.
	copies []string
	// store is set for an application from the Mac App Store.
	store bool
	// casks are the Homebrew casks that put the application into place:
	// one, as a rule; more when several Homebrews list it.
	casks []*cask
	// unread is set when the bundle has an Info.plist that could not be
	// read: broken, too large, not a file, or written in the old text
	// form, which broom does not read. The identifier is then unknown,
	// not absent: the application is not offered, nothing is listed as
	// its own, and no leftover is called an orphan while it is
	// installed.
	unread bool
	// link is set when the entry is a symbolic link, not a bundle.
	link bool
	// target is where a link leads, with every link on the way
	// resolved: the bundle itself. Empty when it leads nowhere.
	target string
	// aliasOf is the application in the list a link leads to: a
	// shortcut to it, not a second installation of it.
	aliasOf *app
	// system is set for an application that ships with macOS.
	system bool
	// locked is set when the user has no right to move the bundle.
	locked bool
	// flagged is set when the bundle carries the flag Finder's
	// "Locked" box sets: nobody moves it until that is cleared.
	flagged bool
	// ruleID is the ID of the rule generated for the application.
	ruleID string
	// baseID is that ID without the number a second copy with the same
	// bundle identifier gets. A switch in the configuration under it
	// holds for every copy.
	baseID string
	// running is the name of the running application, when it runs.
	running string
	// block and reason say whether, and why, it is not offered.
	block  block
	reason string
}

// file is the name of the bundle in its folder: "Zed.app".
func (a *app) file() string { return filepath.Base(a.path) }

// ids returns the identifiers that are the application's own: its
// bundle identifier and those of its helpers.
func (a *app) ids() []string {
	if a.id == "" {
		return a.helpers
	}

	return append([]string{a.id}, a.helpers...)
}

// info is what broom reads from an Info.plist.
type info struct {
	ID          string // CFBundleIdentifier
	Name        string // CFBundleName
	DisplayName string // CFBundleDisplayName
	Short       string // CFBundleShortVersionString
	Version     string // CFBundleVersion
	// What the update check asks of an application (see Inventory).
	Feed     string // SUFeedURL: where Sparkle looks for updates
	Keystone string // KSProductID: Google's updater keeps it up to date
}

// readPlist reads the dictionary a property list holds, XML or
// binary. It reports false for a file that is missing, too large,
// broken or not a file at all: only a regular file is opened (a link
// is resolved first), so a named pipe left among the launch agents
// is never waited on, and the decoder is the bounded one, which a
// crafted file can neither crash nor make unfold without end.
func readPlist(path string) (map[string]any, bool) {
	data, err := plist.ReadFollowing(path, maxPlist)
	if err != nil {
		return nil, false
	}

	dict, err := plist.DecodeDict(data, plist.Limits{Size: maxPlist, Depth: maxPlistDepth, Nodes: maxPlistValues})

	return dict, err == nil
}

// text is the string under a key; anything else there reads as none.
func text(dict map[string]any, key string) string {
	s, _ := dict[key].(string)

	return s
}

// readInfo reads what broom wants of an Info.plist.
func readInfo(path string) (info, bool) {
	dict, ok := readPlist(path)
	if !ok {
		return info{}, false
	}

	return info{
		ID:          text(dict, "CFBundleIdentifier"),
		Name:        text(dict, "CFBundleName"),
		DisplayName: text(dict, "CFBundleDisplayName"),
		Short:       text(dict, "CFBundleShortVersionString"),
		Version:     text(dict, "CFBundleVersion"),
		Feed:        text(dict, "SUFeedURL"),
		Keystone:    text(dict, "KSProductID"),
	}, true
}

// bundleInfo reads the Info.plist of a bundle. An iOS application
// installed on a Mac keeps it one level down, inside a wrapper.
//
// It also reports whether the bundle has an Info.plist that could not
// be read. That is not the same as having none: such a bundle has an
// identifier, and broom does not know it. The reader takes the XML
// and the binary form; the old text form (OpenStep), which macOS
// still accepts, is one of the things it does not read.
func bundleInfo(bundle string) (info, bool) {
	own := filepath.Join(bundle, "Contents", "Info.plist")
	if in, ok := readInfo(own); ok {
		return in, false
	}

	unread := exists(own)

	wrapped, _ := filepath.Glob(filepath.Join(globEscape(bundle), "Wrapper", "*"+appSuffix, "Info.plist"))
	for _, path := range wrapped {
		if in, ok := readInfo(path); ok {
			return in, false
		}

		unread = true
	}

	return info{}, unread
}

// globMeta are the characters filepath.Glob and path.Match treat as
// patterns.
var globMeta = regexp.MustCompile(`[\\*?\[\]]`)

// globEscape makes a literal name safe to use inside a pattern.
func globEscape(name string) string {
	return globMeta.ReplaceAllString(name, `\$0`)
}

// applicationDirs are the folders applications are installed in.
func applicationDirs(e env.Env) []string {
	return []string{e.SysPath("Applications"), e.HomePath("Applications")}
}

// discover lists the installed applications, sorted by name. It reads
// names and Info.plist files and nothing else.
func discover(e env.Env) []*app {
	var apps []*app

	for _, dir := range applicationDirs(e) {
		// Only a real folder reached through real folders: a link in
		// its place leads somewhere the rules know nothing about.
		if !realDir(e.Root, dir) {
			continue
		}

		apps = append(apps, appsIn(e, dir, 0)...)
	}

	slices.SortFunc(apps, func(a, b *app) int {
		return cmp.Or(
			cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)),
			cmp.Compare(a.path, b.path),
		)
	})

	// A link to an application that is itself in the list is a
	// shortcut to it, not another installation.
	for _, a := range apps {
		if i := slices.IndexFunc(apps, func(b *app) bool { return !b.link && a.target != "" && a.target == b.path }); i >= 0 {
			a.aliasOf = apps[i]
		}
	}

	assignRuleIDs(apps)

	return apps
}

// appsIn lists the applications in dir, and in the plain folders
// inside it down to maxFolderDepth.
func appsIn(e env.Env, dir string, depth int) []*app {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var apps []*app

	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(dir, name)

		switch {
		case strings.HasPrefix(name, "."):
		case strings.EqualFold(filepath.Ext(name), appSuffix):
			apps = append(apps, inspect(e, path, entry.Type()&os.ModeSymlink != 0))
		case entry.IsDir() && depth < maxFolderDepth && plainFolder(name):
			apps = append(apps, appsIn(e, path, depth+1)...)
		}
	}

	return apps
}

// packageSuffix is how the extension of a package looks: letters
// only. "Suite 2.5" is a folder; "Reader.plugin" is not looked into.
var packageSuffix = regexp.MustCompile(`^\.[A-Za-z]+$`)

// plainFolder reports whether a directory is a folder that may hold
// applications, not a package of some other kind.
func plainFolder(name string) bool {
	ext := filepath.Ext(name)

	return !packageSuffix.MatchString(ext) || strings.EqualFold(ext, ".localized")
}

// inspect reads what the bundle says about itself.
func inspect(e env.Env, path string, link bool) *app {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	a := &app{path: path, name: name, names: []string{strings.ToLower(name)}, link: link}

	// What the bundle says about itself is read through a link as
	// well: the application is installed, wherever its bundle lies
	// (Nix puts every application into /Applications as a link), and
	// what is named after it is its data, not a leftover. Reading is
	// all that is done through a link.
	in, unread := bundleInfo(path)

	a.id, a.unread, a.about = in.ID, unread, in
	a.version = cmp.Or(in.Short, in.Version)

	for _, other := range []string{in.Name, in.DisplayName} {
		if lower := strings.ToLower(other); lower != "" && !slices.Contains(a.names, lower) {
			a.names = append(a.names, lower)
		}
	}

	a.helpers, a.inner, a.bundles = innerBundles(path, a.id)

	if link {
		a.target, _ = filepath.EvalSymlinks(path)
		// Safari is such a link, into the system volume.
		a.system = a.target != "" && inside(a.target, e.SysPath("System"))

		return a
	}

	a.store = exists(filepath.Join(path, "Contents", "_MASReceipt", "receipt"))
	a.flagged = safedelete.Locked(path)
	a.locked = !movable(path)

	return a
}

// bundleDirs are the places inside an application where it keeps the
// bundles that belong to it.
var bundleDirs = []string{
	"PlugIns", "XPCServices", "Helpers", "Frameworks", "MacOS", "Applications", "Resources",
	"SharedSupport", "Extensions", "Library/LoginItems", "Library/SystemExtensions",
}

// bundleSuffixes are the kinds of bundle that carry an identifier of
// their own.
var bundleSuffixes = []string{appSuffix, ".appex", ".xpc", ".systemextension"}

// innerBundles returns the identifiers of the bundles inside an
// application (those of the same developer, and all of them) and
// their paths.
//
//nolint:nonamedreturns // three slices of the same type need their names
func innerBundles(bundle, id string) (helpers, all, paths []string) {
	for _, dir := range bundleDirs {
		base := filepath.Join(bundle, "Contents", filepath.FromSlash(dir))

		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}

		for _, entry := range entries {
			if !entry.IsDir() || !slices.Contains(bundleSuffixes, strings.ToLower(filepath.Ext(entry.Name()))) {
				continue
			}

			paths = append(paths, filepath.Join(base, entry.Name()))

			in, _ := bundleInfo(filepath.Join(base, entry.Name()))

			inner := in.ID
			if inner == "" || strings.EqualFold(inner, id) || containsFold(all, inner) {
				continue
			}

			all = append(all, inner)

			if sameDeveloper(inner, id) {
				helpers = append(helpers, inner)
			}
		}
	}

	return helpers, all, paths
}

// sameDeveloper reports whether a helper's identifier belongs to the
// developer of the application: it extends the application's own, or
// shares its vendor labels (com.example).
func sameDeveloper(helper, id string) bool {
	if id == "" {
		return false
	}

	if hasPrefixFold(helper, id+".") {
		return true
	}

	v := vendor(id)

	return v != "" && v == vendor(helper)
}

// vendor returns the labels of a bundle identifier that stand for its
// developer, lower-cased: "com.example" for "com.example.Editor".
// Where the first two labels are shared by many developers (Apple's
// own teams, a code hosting site, a country's "co" or "com" domain)
// it takes three. An identifier with nothing after those labels has
// no vendor.
func vendor(id string) string {
	labels := strings.Split(strings.ToLower(id), ".")

	const pair = 2

	n := pair
	if len(labels) > pair && shared(labels[0], labels[1]) {
		n++
	}

	if len(labels) <= n {
		return ""
	}

	return strings.Join(labels[:n], ".")
}

// sharedPairs are first two labels that many developers have in common.
var sharedPairs = []string{
	"com.apple", "com.github", "io.github", "com.gitlab", "io.gitlab", "com.googlecode",
	"net.sourceforge", "org.sourceforge",
}

// secondLevel are the labels a country puts between itself and the
// name of a company: jp.co.canon, uk.co.example.
var secondLevel = []string{"co", "com", "org", "net", "ac", "gov", "edu", "ne", "or"}

func shared(first, second string) bool {
	const countryCode = 2

	return slices.Contains(sharedPairs, first+"."+second) ||
		(len(first) == countryCode && slices.Contains(secondLevel, second))
}

// movable reports whether the user may move the bundle out of its
// folder: that takes the right to write to the folder and, because
// the bundle's own ".." entry changes, to the bundle itself. A bundle
// owned by root (an installer package or the App Store put it there)
// fails the second.
func movable(bundle string) bool {
	return unix.Access(bundle, unix.W_OK) == nil && unix.Access(filepath.Dir(bundle), unix.W_OK) == nil
}

// staticIDs are the rule IDs that do not stand for an application.
var staticIDs = []string{orphansID, adminID}

// assignRuleIDs gives every application a rule ID that is unique and
// stable as long as the same applications are installed.
func assignRuleIDs(apps []*app) {
	taken := make(map[string]bool, len(apps)+len(staticIDs))
	for _, id := range staticIDs {
		taken[id] = true
	}

	// Order by path, so that the ID of an application does not depend
	// on how the list happens to be sorted for display.
	byPath := slices.Clone(apps)
	slices.SortFunc(byPath, func(a, b *app) int { return cmp.Compare(a.path, b.path) })

	for _, a := range byPath {
		// A link is never offered and has no rule: it must not take the
		// ID of the application it shares an identifier with.
		if a.link {
			continue
		}

		base := rulePrefix + slug(cmp.Or(a.id, a.name))
		id := base

		for n := 2; taken[id]; n++ {
			id = base + "-" + strconv.Itoa(n)
		}

		taken[id] = true
		a.ruleID, a.baseID = id, base
	}
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slug turns a bundle identifier or a name into the lower-case,
// hyphenated form rule IDs have.
func slug(s string) string {
	out := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")

	return cmp.Or(out, "app")
}

// realDir reports whether dir, below base, is a directory and no
// component between base and dir is a symbolic link.
func realDir(base, dir string) bool {
	rel, err := filepath.Rel(base, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return false
	}

	path := base

	for comp := range strings.SplitSeq(rel, string(filepath.Separator)) {
		path = filepath.Join(path, comp)

		st, err := os.Lstat(path)
		if err != nil || !st.IsDir() {
			return false
		}
	}

	return true
}

// inside reports whether path lies strictly below dir.
func inside(path, dir string) bool {
	return strings.HasPrefix(path, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

func exists(path string) bool {
	_, err := os.Lstat(path)

	return err == nil
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func containsFold(list []string, s string) bool {
	return slices.ContainsFunc(list, func(other string) bool { return strings.EqualFold(other, s) })
}
