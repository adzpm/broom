package uninstall

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// bundleShape is the shape of a bundle identifier with at least three
// labels. Shorter names are too common to be taken for one.
var bundleShape = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*(\.[A-Za-z0-9_-]+){2,}$`)

// teamPrefix is how an application group that starts with a team
// identifier looks. Its owner cannot be told without the application.
var teamPrefix = regexp.MustCompile(`^[A-Z0-9]{10}\.`)

// domains are the first labels a bundle identifier starts with: it is
// a domain name written backwards. Settings of libraries and command
// line tools are named in other ways ("jetbrains.go.251"), and are
// not taken for the leftovers of an application.
var domains = []string{
	"com", "org", "net", "io", "dev", "app", "co", "me", "info", "tv", "ai", "edu", "biz", "xyz", "tech",
	"sh", "cc", "fm", "im", "is", "it", "to", "ly", "gg", "so", "us", "uk", "de", "fr", "es", "pt", "nl",
	"be", "ch", "at", "se", "no", "dk", "fi", "pl", "cz", "ru", "ua", "jp", "cn", "kr", "tw", "in", "au",
	"nz", "ca", "br", "mx", "ar", "il", "tr", "gr", "hu", "ro", "ie", "eu", "sg", "hk", "za", "pro", "one",
}

// libraries are developers of frameworks and tools that applications
// embed, and that keep settings and caches under their own name
// whichever application runs them. Such an entry has an owner that is
// not an application: it is never an orphan.
var libraries = []string{
	"org.sparkle-project", "com.github", "io.github", "com.onevcat", "com.segment", "com.juce", "org.codehaus",
	"org.cups", "com.yourcompany", "com.mycompany", "org.qt-project", "com.trolltech", "com.oracle", "com.sun",
	"org.openjdk", "org.python", "com.crashlytics", "io.sentry", "com.bugsnag", "net.hockeyapp", "org.chromium",
	"com.electron", "org.gnu", "org.freedesktop", "org.kde",
}

// commonWords are parts of identifiers and names that say nothing
// about whose they are.
var commonWords = []string{
	"app", "mac", "macos", "osx", "desktop", "client", "helper", "launcher", "agent", "main", "the", "pro",
	"lite", "free", "beta", "dev", "release", "debug", "store", "service", "extension", "widget", "widgets",
}

// minWord is the shortest part of an identifier that is compared.
const minWord = 3

var wordBreak = regexp.MustCompile(`[^a-z0-9]+`)

// words returns the parts of a bundle identifier or a name that could
// tell whose it is: lower-cased, without the domain label, without
// what is short or common.
func words(s string, identifier bool) []string {
	parts := wordBreak.Split(strings.ToLower(s), -1)
	if identifier && len(parts) > 0 {
		parts = parts[1:]
	}

	return slices.DeleteFunc(parts, func(w string) bool {
		return len(w) < minWord || slices.Contains(commonWords, w)
	})
}

// kin is what an identifier is compared with to decide whether it
// belongs to something that is still here.
type kin struct {
	// vendors are the developers of everything installed, and of
	// everything Spotlight knows.
	vendors map[string]bool
	// words are the telling parts of the identifiers and the names of
	// the installed applications.
	words map[string]bool
}

// kin collects the developers and the words of what is installed.
func (s *survey) kin() kin {
	k := kin{vendors: make(map[string]bool), words: make(map[string]bool)}

	for v := range s.ix.vendors {
		k.vendors[v] = true
	}

	for id := range s.known {
		if v := vendor(id); v != "" {
			k.vendors[v] = true
		}
	}

	for id := range s.ix.inner {
		for _, w := range words(id, true) {
			k.words[w] = true
		}
	}

	for _, a := range s.apps {
		for _, name := range a.names {
			for _, w := range words(name, false) {
				k.words[w] = true
			}
		}
	}

	return k
}

// orphanItems lists the leftovers of applications that are gone:
// entries named after a bundle identifier that nothing on this Mac
// has. It errs on the side of leaving things alone.
func (s *survey) orphanItems() []item {
	// An installed application whose Info.plist could not be read has
	// an identifier nobody here knows. What is named after it looks
	// exactly like a leftover of an application that is gone, so while
	// there is one, nothing is called an orphan.
	if slices.ContainsFunc(s.apps, func(a *app) bool { return a.unread }) {
		return nil
	}

	k := s.kin()
	found := make(map[string][]*entry)

	for _, en := range s.lib.entries {
		if !s.claimed[en] && s.orphan(en, k) {
			id := strings.ToLower(en.stem)
			found[id] = append(found[id], en)
		}
	}

	var items []item

	for _, group := range family(found) {
		// A preferences file alone is not evidence of an application:
		// plug-ins, libraries and command line tools write them too.
		if !slices.ContainsFunc(group.entries, func(en *entry) bool { return !en.loc.prefs }) {
			continue
		}

		for _, en := range group.entries {
			items = append(items, item{
				path: en.path, label: en.label(), why: s.orphanWhy(en), ruleID: orphansID, id: group.name,
			})
		}
	}

	return items
}

// orphanGroup is the entries named after one identifier, and after
// identifiers that extend it: an application and its extensions.
type orphanGroup struct {
	name    string
	entries []*entry
}

// family joins the entries of an identifier with those of the
// identifiers that extend it, in the order of the identifiers.
func family(found map[string][]*entry) []orphanGroup {
	ids := make([]string, 0, len(found))
	for id := range found {
		ids = append(ids, id)
	}

	slices.Sort(ids)

	var groups []orphanGroup

	for _, id := range ids {
		entries := found[id]

		// Sorted, an identifier comes right before those that extend it.
		if n := len(groups); n > 0 && strings.HasPrefix(id, strings.ToLower(groups[n-1].name)+".") {
			groups[n-1].entries = append(groups[n-1].entries, entries...)

			continue
		}

		groups = append(groups, orphanGroup{name: entries[0].stem, entries: entries})
	}

	for i := range groups {
		slices.SortStableFunc(groups[i].entries, func(a, b *entry) int { return cmp.Compare(a.path, b.path) })
	}

	return groups
}

func (s *survey) orphanWhy(en *entry) string {
	why := "No installed application, and none of their helpers, has the bundle identifier " + en.stem
	if s.knownOK {
		return why + ", and Spotlight knows nothing with it anywhere on this Mac."
	}

	return why + ". Spotlight could not be asked, so an application outside the Applications folders is not ruled out."
}

// orphan reports whether an unclaimed entry is named after a bundle
// identifier that nothing here has, or is related to.
func (s *survey) orphan(en *entry, k kin) bool {
	loc, id := en.loc, strings.ToLower(en.stem)
	labels := strings.Split(id, ".")

	switch {
	case !loc.ids || loc.agents || loc.admin:
		// Launch agents are not offered here: an agent that is left
		// behind is the business of the startup items.
		return false
	case !bundleShape.MatchString(en.stem), teamPrefix.MatchString(en.stem), !slices.Contains(domains, labels[0]):
		return false
	case slices.Contains(labels, "apple"):
		return false // a component of macOS
	case s.cfg.Excludes(en.path):
		return false
	case s.ix.owned(id), k.vendors[vendor(id)], s.knownAs(id):
		// A helper or an extension of something installed, or
		// something else its developer ships.
		return false
	case slices.ContainsFunc(libraries, func(lib string) bool { return id == lib || strings.HasPrefix(id, lib+".") }):
		return false // a library has no application to be the leftover of
	case slices.ContainsFunc(words(id, true), func(w string) bool { return k.words[w] }):
		// It shares a telling word with an installed application: the
		// same product under another identifier, or something it
		// installed.
		return false
	case s.running.Owner(en.stem) != "", s.command(id):
		return false
	}

	return !s.agentOf(id)
}

// command reports whether the identifier is named after a command
// line tool that is installed: an executable on PATH or a Homebrew
// formula carries, as its name, one of the labels after the domain
// (com.openai.codex and codex, org.swift.swiftpm and swift), or a
// telling word of them. Such a tool has no bundle for Spotlight to
// know, and what it keeps in the Library is not left behind by
// anything.
func (s *survey) command(id string) bool {
	labels := strings.Split(id, ".")
	if len(labels) < 2 { //nolint:mnd // a domain and something after it
		return false
	}

	names := labels[1:]
	names = append(names, words(id, true)...)

	return slices.ContainsFunc(names, func(name string) bool {
		return len(name) >= minWord && !slices.Contains(commonWords, name) && s.commands[name]
	})
}

// knownAs reports whether Spotlight knows a bundle the identifier is,
// or extends.
func (s *survey) knownAs(id string) bool {
	for prefix := id; ; {
		if _, ok := s.known[prefix]; ok {
			return true
		}

		cut := strings.LastIndexByte(prefix, '.')
		if cut < 0 {
			return false
		}

		prefix = prefix[:cut]
	}
}

// agentOf reports whether launchd has an agent loaded that the
// identifier is, extends, or is extended by.
func (s *survey) agentOf(id string) bool {
	for label := range s.loaded {
		lower := strings.ToLower(label)
		if lower == id || strings.HasPrefix(lower, id+".") || strings.HasPrefix(id, lower+".") {
			return true
		}
	}

	return false
}
