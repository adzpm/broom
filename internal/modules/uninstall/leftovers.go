package uninstall

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
)

// location is a folder applications leave things in.
type location struct {
	// dir is absolute and clean.
	dir string
	// label names the folder on screen: "Caches".
	label string
	// byName is set where applications name their entry after
	// themselves, not only after their bundle identifier.
	byName bool
	// ids is set where entries are named after bundle identifiers.
	ids bool
	// groups is set where entries are named after application groups.
	groups bool
	// agents is set for the folder of launch agents.
	agents bool
	// byHost is set where a host identifier follows the bundle
	// identifier in the name.
	byHost bool
	// admin is set for a system-wide folder: what is there is listed,
	// and needs administrator rights to go.
	admin bool
	// prefs is set for the folders of preferences files, which
	// anything that runs may write.
	prefs bool
}

// userLocations are the folders in ~/Library an application leaves
// things in, in display order.
func userLocations(e env.Env) []location {
	lib := func(label string) string { return e.HomePath("Library", filepath.FromSlash(label)) }

	return []location{
		{dir: lib("Application Support"), label: "Application Support", ids: true, byName: true},
		{dir: lib("Caches"), label: "Caches", ids: true, byName: true},
		{dir: lib("Preferences"), label: "Preferences", ids: true, prefs: true},
		{dir: lib("Preferences/ByHost"), label: "Preferences/ByHost", ids: true, byHost: true, prefs: true},
		{dir: lib("Containers"), label: "Containers", ids: true},
		{dir: lib("Group Containers"), label: "Group Containers", groups: true},
		{dir: lib("Saved Application State"), label: "Saved Application State", ids: true},
		{dir: lib("HTTPStorages"), label: "HTTPStorages", ids: true},
		{dir: lib("WebKit"), label: "WebKit", ids: true},
		{dir: lib("Logs"), label: "Logs", ids: true, byName: true},
		{dir: lib("Cookies"), label: "Cookies", ids: true},
		{dir: lib("LaunchAgents"), label: "LaunchAgents", ids: true, agents: true},
		{dir: lib("Application Scripts"), label: "Application Scripts", ids: true, groups: true},
	}
}

// systemLocations are the system-wide folders an application leaves
// things in. Nothing there is removed in this stage.
func systemLocations(e env.Env) []location {
	lib := func(label string) string { return e.SysPath("Library", filepath.FromSlash(label)) }

	return []location{
		{dir: lib("Application Support"), label: "/Library/Application Support", ids: true, byName: true, admin: true},
		{dir: lib("Caches"), label: "/Library/Caches", ids: true, admin: true},
		{dir: lib("Preferences"), label: "/Library/Preferences", ids: true, admin: true},
		{dir: lib("Logs"), label: "/Library/Logs", ids: true, byName: true, admin: true},
		{dir: lib("LaunchAgents"), label: "/Library/LaunchAgents", ids: true, agents: true, admin: true},
		{dir: lib("LaunchDaemons"), label: "/Library/LaunchDaemons", ids: true, agents: true, admin: true},
		{dir: lib("PrivilegedHelperTools"), label: "/Library/PrivilegedHelperTools", ids: true, admin: true},
	}
}

// agent is what a launch agent's property list says.
type agent struct {
	Label     string
	Program   string
	Arguments []string // ProgramArguments, the first few
}

// readAgent reads a launch agent's property list.
func readAgent(path string) (agent, bool) {
	dict, ok := readPlist(path)
	if !ok {
		return agent{}, false
	}

	a := agent{Label: text(dict, "Label"), Program: text(dict, "Program")}

	list, _ := dict["ProgramArguments"].([]any)
	for _, v := range list {
		arg, isText := v.(string)
		if !isText || len(a.Arguments) == maxArguments {
			break
		}

		a.Arguments = append(a.Arguments, arg)
	}

	return a, true
}

// program is the executable the agent starts.
func (a agent) program() string {
	if a.Program != "" || len(a.Arguments) == 0 {
		return a.Program
	}

	return a.Arguments[0]
}

// entry is one thing found in a location.
type entry struct {
	loc  *location
	name string
	path string
	// stem is the name without what applications append to their
	// identifier: ".plist", ".savedState", a host identifier.
	stem string
	// agent is set for a launch agent whose property list was read.
	agent *agent
}

// label names the entry on screen: "Caches/com.example.editor".
func (en *entry) label() string { return en.loc.label + "/" + en.name }

// library is everything found in the locations.
type library struct {
	entries []*entry
	// denied are the locations that could not be listed.
	denied []*location
}

// readLibrary lists the locations. It reads names, and the property
// lists of launch agents; it measures nothing.
func readLibrary(e env.Env, locs []location) library {
	var lib library

	for i := range locs {
		loc := &locs[i]

		base := e.Home
		if loc.admin {
			base = e.Root
		}

		// A link in the place of a folder, or on the way to it, leads
		// somewhere the rules know nothing about.
		if !realDir(base, loc.dir) {
			continue
		}

		names, err := os.ReadDir(loc.dir)
		if err != nil {
			if fsscan.Denied(err) {
				lib.denied = append(lib.denied, loc)
			}

			continue
		}

		for _, d := range names {
			if strings.HasPrefix(d.Name(), ".") {
				continue
			}

			en := &entry{loc: loc, name: d.Name(), path: filepath.Join(loc.dir, d.Name())}
			en.stem = stemOf(en.name, loc.byHost)

			if loc.agents && !d.IsDir() {
				if a, ok := readAgent(en.path); ok {
					en.agent = &a
				}
			}

			lib.entries = append(lib.entries, en)
		}
	}

	return lib
}

// endings are what applications append to their bundle identifier
// when they name a file or a folder after it.
var endings = []string{".plist", ".savedState", ".binarycookies"}

// hostID is the identifier of this Mac that follows the bundle
// identifier in ~/Library/Preferences/ByHost.
var hostID = regexp.MustCompile(`\.[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)

// stemOf strips the endings from a name.
func stemOf(name string, byHost bool) string {
	for _, ending := range endings {
		if len(name) > len(ending) && strings.EqualFold(name[len(name)-len(ending):], ending) {
			name = name[:len(name)-len(ending)]

			break
		}
	}

	if byHost {
		name = hostID.ReplaceAllString(name, "")
	}

	return name
}

// kind is how an entry was matched to an application.
type kind int

const (
	// kindID: the entry is named after the bundle identifier.
	kindID kind = iota + 1
	// kindHelper: it is named after a helper inside the application.
	kindHelper
	// kindPrefix: its name starts with the bundle identifier.
	kindPrefix
	// kindGroup: it is an application group of the developer.
	kindGroup
	// kindProgram: it is a launch agent that starts a program inside
	// the application.
	kindProgram
	// kindName: it is named after the application.
	kindName
)

// claim says whose an entry is.
type claim struct {
	entry *entry
	kind  kind
	// via is the identifier or the name that matched.
	via string
	// owners are the applications the entry belongs to. With more than
	// one it is shared, and goes with none of them.
	owners []*app
	// unsure are applications that may use the entry as well, for all
	// broom could find out. With any, it goes with none.
	unsure []*app
	// doubt says why the entry could be another application's as
	// well. With a doubt it is listed, and stays.
	doubt string
}

// why is the reason shown next to a matched entry.
func (c claim) why() string {
	switch c.kind {
	case kindID:
		return "Named after the bundle identifier " + c.via + "."
	case kindHelper:
		return "Named after " + c.via + ", a helper inside the application."
	case kindPrefix:
		return "Its name starts with the bundle identifier " + c.via + "."
	case kindGroup:
		if len(c.owners) > 1 || len(c.unsure) > 0 {
			return "The application group " + c.via + " of this developer."
		}

		return "The application group " + c.via + " of this developer. No other installed application uses it."
	case kindProgram:
		return "A launch agent that starts a program inside the application."
	case kindName:
		if c.doubt != "" {
			return "Named after the application."
		}

		return "Named after the application, and no other application has that name."
	default:
		return ""
	}
}

// index answers whose a name is.
type index struct {
	byID     map[string][]*app
	byHelper map[string][]*app
	byName   map[string][]*app
	// inner holds every identifier installed: of the applications and
	// of every bundle inside one.
	inner map[string]bool
	// vendors holds the first two labels of every installed identifier.
	vendors map[string]bool
	// reserved are names never matched by name: those of the
	// applications of macOS, and of folders several products share.
	reserved map[string]bool
	apps     []*app
	// known are the identifiers Spotlight knows anywhere on the Mac,
	// with the paths of their bundles, when it was asked.
	known map[string][]string
	// family maps every label prefix of every identifier that is
	// installed or known (com.example, com.example.editor, ...) to the
	// identifiers that start with it.
	family map[string][]string
	// root is the filesystem root of the environment: the programs a
	// launch agent names are paths of the real machine.
	root string
}

// sharedNames are folders a developer's products share, or that tools
// keep: an application that happens to carry such a name is not their
// only owner.
var sharedNames = []string{
	"adobe", "apple", "google", "jetbrains", "microsoft", "mozilla", "homebrew", "java", "python", "node",
	"crashreporter", "diagnosticreports", "addressbook", "clouddocs", "dock", "icloud", "knowledge",
	"mobilesync", "syncservices", "temporaryitems",
}

// minName is the shortest application name matched by name.
const minName = 3

// newIndex builds the index over the installed applications and what
// Spotlight knows. The names of the applications of macOS come from
// its own Applications folder: a name two applications share points
// at neither.
func newIndex(e env.Env, apps []*app, known map[string][]string) *index {
	ix := &index{
		byID: make(map[string][]*app), byHelper: make(map[string][]*app), byName: make(map[string][]*app),
		inner: make(map[string]bool), vendors: make(map[string]bool), reserved: make(map[string]bool),
		family: make(map[string][]string), apps: apps, known: known, root: e.Root,
	}

	for _, name := range sharedNames {
		ix.reserved[name] = true
	}

	for _, dir := range []string{e.SysPath("System", "Applications"), e.SysPath("System", "Applications", "Utilities")} {
		names, _ := os.ReadDir(dir)
		for _, d := range names {
			if strings.EqualFold(filepath.Ext(d.Name()), appSuffix) {
				ix.reserved[strings.ToLower(strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())))] = true
			}
		}
	}

	for _, a := range apps {
		// A shortcut to an application adds nothing to what is installed.
		if a.aliasOf == nil {
			ix.add(a)
		}
	}

	for id := range ix.inner {
		ix.relate(id)
	}

	for id := range known {
		if !ix.inner[id] {
			ix.relate(id)
		}
	}

	return ix
}

func (ix *index) add(a *app) {
	for _, name := range a.names {
		ix.byName[name] = append(ix.byName[name], a)
	}

	if a.id != "" {
		id := strings.ToLower(a.id)
		ix.byID[id] = append(ix.byID[id], a)
		ix.installed(id)
	}

	for _, helper := range a.helpers {
		id := strings.ToLower(helper)
		ix.byHelper[id] = append(ix.byHelper[id], a)
	}

	for _, inner := range a.inner {
		ix.installed(strings.ToLower(inner))
	}
}

func (ix *index) installed(id string) {
	ix.inner[id] = true

	if v := vendor(id); v != "" {
		ix.vendors[v] = true
	}
}

// relate enters an identifier into the family of each of its label
// prefixes, itself included.
func (ix *index) relate(id string) {
	for end := 0; end < len(id); {
		next := strings.IndexByte(id[end+1:], '.')
		if next < 0 {
			end = len(id)
		} else {
			end += 1 + next
		}

		ix.family[id[:end]] = append(ix.family[id[:end]], id)
	}
}

// claim says whose an entry is, by its name alone.
func (ix *index) claim(en *entry) (claim, bool) {
	if en.loc.ids {
		if c, ok := ix.claimByID(en); ok {
			return c, true
		}
	}

	if en.agent != nil {
		if owner := ix.startedFrom(en.agent.program()); owner != nil {
			return claim{entry: en, kind: kindProgram, via: owner.name, owners: []*app{owner}}, true
		}
	}

	if !en.loc.byName {
		return claim{}, false
	}

	name := strings.ToLower(en.name)
	owners := ix.byName[name]

	if len(name) < minName || ix.reserved[name] || len(owners) != 1 {
		return claim{}, false
	}

	c := claim{entry: en, kind: kindName, via: owners[0].name, owners: owners}

	// A name points at an application only when nothing else that is
	// installed could have made a folder of that name.
	if other := ix.variant(name, owners[0]); other != "" {
		c.doubt = sharedName(other)
	}

	return c, true
}

// sharedName is the doubt about a folder another application could
// have made.
func sharedName(other string) string {
	return other + " is installed and may keep its data in a folder of this name as well: not removed."
}

// claimByID matches the stem of an entry against the installed
// identifiers. It is an application's when it is named exactly after
// its identifier or after a helper inside it; or when the stem
// extends such an identifier with a dot (com.example.editor.ShipIt),
// and no other application has an identifier in between: with
// com.example.editor.plugins.Manager installed as well, what is named
// com.example.editor.plugins.cache could be either's, and is offered
// with neither.
func (ix *index) claimByID(en *entry) (claim, bool) {
	stem := strings.ToLower(en.stem)

	if owners := ix.byID[stem]; len(owners) > 0 {
		return claim{entry: en, kind: kindID, via: owners[0].id, owners: owners}, true
	}

	if owners := ix.byHelper[stem]; len(owners) > 0 {
		return claim{entry: en, kind: kindHelper, via: en.stem, owners: owners}, true
	}

	for prefix := stem; ; {
		// Named after an application that is installed where broom does
		// not look, or after a bundle another developer put inside one
		// that is: not a leftover of anything here.
		if ix.foreign(prefix) {
			return claim{}, false
		}

		cut := strings.LastIndexByte(prefix, '.')
		if cut < 0 {
			return claim{}, false
		}

		prefix = prefix[:cut]

		owners, via := ix.byID[prefix], ""
		if len(owners) > 0 {
			via = owners[0].id
		} else if owners = ix.byHelper[prefix]; len(owners) > 0 {
			via = prefix
		}

		if len(owners) == 0 {
			continue
		}

		c := claim{entry: en, kind: kindPrefix, via: via, owners: owners}

		if other := ix.contested(stem, prefix, owners); other != "" {
			c.doubt = "The identifier " + other + ", which is not this application's, starts the same way: " +
				"this could be the data of what carries it. Not removed."
		}

		return c, true
	}
}

// contested returns an identifier that is not the owners' own and
// lies between the prefix the owners were found by and the stem: any
// identifier, installed or known, that shares more labels with the
// stem than the prefix has. Its application could have written the
// entry just as well. It returns nothing when there is none.
func (ix *index) contested(stem, prefix string, owners []*app) string {
	for end := len(prefix); end < len(stem); {
		next := strings.IndexByte(stem[end+1:], '.')
		if next < 0 {
			end = len(stem)
		} else {
			end += 1 + next
		}

		for _, id := range ix.family[stem[:end]] {
			if !ix.ownOnly(id, owners) {
				return id
			}
		}
	}

	return ""
}

// ownOnly reports whether an identifier belongs to the given
// applications and to nothing else: it is their identifier or that of
// a helper inside them, or every bundle Spotlight knows it by lies
// inside one of them.
func (ix *index) ownOnly(id string, owners []*app) bool {
	holders := append(slices.Clone(ix.byID[id]), ix.byHelper[id]...)
	if len(holders) > 0 {
		return !slices.ContainsFunc(holders, func(a *app) bool { return !slices.Contains(owners, a) })
	}

	paths := ix.known[id]
	if len(paths) == 0 {
		return false // a bundle of another developer inside some application
	}

	return !slices.ContainsFunc(paths, func(path string) bool {
		return !slices.ContainsFunc(owners, func(a *app) bool { return inside(path, a.path) })
	})
}

// variant names another application in the list that could have made
// a folder with this name: another edition or variant of the same
// product, which carries the name as whole words inside its own
// (Firefox and Firefox Developer Edition keep their profiles in one
// folder, "Firefox"), or another application of the same developer.
// It returns nothing when there is none.
func (ix *index) variant(name string, owner *app) string {
	for _, other := range ix.apps {
		if other == owner || other.aliasOf != nil || strings.EqualFold(other.path, owner.path) {
			continue
		}

		if related(name, owner, other.id, other.names...) {
			return other.name
		}
	}

	return ""
}

// variantElsewhere is variant for the applications Spotlight knows
// outside the Applications folders. skip leaves out the bundles that
// are part of what the application itself keeps: a helper inside its
// own data folder is no other product.
func (ix *index) variantElsewhere(name string, owner *app, skip func(path string) bool) string {
	for id, paths := range ix.known {
		// Another copy of the application itself is not a variant of
		// it: copies are dealt with on their own (see findCopies).
		if strings.EqualFold(id, owner.id) {
			continue
		}

		for _, path := range paths {
			if !strings.EqualFold(filepath.Ext(path), appSuffix) || ix.listed(path) {
				continue
			}

			base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			if related(name, owner, id, base) && !skip(path) && !gone(path) {
				return base
			}
		}
	}

	return ""
}

// related reports whether something with the given identifier and
// names could share a folder called name with the owner: it is the
// same developer's, or carries the name as whole words in its own.
func related(name string, owner *app, id string, names ...string) bool {
	if maker := vendor(owner.id); maker != "" && vendor(id) == maker {
		return true
	}

	want := nameWords(name)

	return slices.ContainsFunc(names, func(n string) bool { return hasWords(nameWords(n), want) })
}

// listed reports whether a path is one of the applications in the
// list, or lies inside one.
func (ix *index) listed(path string) bool {
	return slices.ContainsFunc(ix.apps, func(a *app) bool {
		return strings.EqualFold(path, a.path) || inside(path, a.path)
	})
}

var notWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// nameWords splits a name into its words, lower-cased.
func nameWords(name string) []string {
	return slices.DeleteFunc(notWord.Split(strings.ToLower(name), -1), func(w string) bool { return w == "" })
}

// hasWords reports whether the words of a name contain, in a row, the
// wanted words.
func hasWords(words, want []string) bool {
	if len(want) == 0 {
		return false
	}

	for i := 0; i+len(want) <= len(words); i++ {
		if slices.Equal(words[i:i+len(want)], want) {
			return true
		}
	}

	return false
}

// foreign reports whether an identifier is someone's who is not an
// installed application or one of its helpers.
func (ix *index) foreign(id string) bool {
	if len(ix.byID[id]) > 0 || len(ix.byHelper[id]) > 0 {
		return false
	}

	_, elsewhere := ix.known[id]

	return elsewhere || ix.inner[id]
}

// startedFrom returns the application a program lies inside.
func (ix *index) startedFrom(program string) *app {
	if program == "" {
		return nil
	}

	for _, a := range ix.apps {
		if !a.link && (inside(program, a.path) || inside(filepath.Join(ix.root, program), a.path)) {
			return a
		}
	}

	return nil
}

// owned reports whether an identifier is installed, or extends one
// that is: a helper or an extension of an installed application.
func (ix *index) owned(id string) bool {
	for prefix := strings.ToLower(id); ; {
		if ix.inner[prefix] {
			return true
		}

		cut := strings.LastIndexByte(prefix, '.')
		if cut < 0 {
			return false
		}

		prefix = prefix[:cut]
	}
}

// others names the owners of a claim besides one of them.
func others(owners []*app, self *app) string {
	var names []string

	for _, o := range owners {
		if o != self && !slices.Contains(names, o.name) {
			names = append(names, o.name)
		}
	}

	return strings.Join(names, ", ")
}
