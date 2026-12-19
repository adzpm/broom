package junk

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
)

// Categories, in display order.
const (
	catSystem   = "System junk"
	catBrowsers = "Browsers"
	catDev      = "Developer"
	catOther    = "Other"
)

// target says where a rule looks: a root directory and a pattern below
// it. Pattern segments are matched with path.Match against one name
// each; the last segment names the entries the rule reports, the ones
// before it must be real directories. The pattern wholeDir reports the
// root directory itself as a single entry.
type target struct {
	root    string
	pattern string
}

// wholeDir is the pattern of a target that reports its root directory
// as one entry, for directories whose content is meaningless to list.
const wholeDir = "."

// spec is a rule together with how to find its entries.
type spec struct {
	core.Rule

	targets []target
	// catchAll rules list a whole shared directory (~/Library/Caches)
	// and leave out whatever another rule declares as its own.
	catchAll bool
	// knownOwnersOnly rules preselect an entry only when its name is a
	// bundle identifier, the way applications name their cache folder.
	// Anything else is listed for the user to judge.
	knownOwnersOnly bool
	// skip lists entry names the rule never reports.
	skip []string
	// checkFirst rules hold every entry back for the user to judge
	// (core.RiskCaution on the finding), whatever its name.
	checkFirst bool
	// tagged rules look for a CACHEDIR.TAG in an entry they hold back,
	// and say so when there is one. A tag is never a reason to select.
	tagged bool
	// keep, when set, says why an entry is listed and never selected
	// for the user: the note that says what it holds and what removing
	// it costs, or "" for an entry the rule may select (see keep.go).
	keep func(path string) string
	// open, when set, is asked which files the user's processes hold
	// open: an entry that is or holds one is in use (see openfiles.go).
	// Every rule that removes for good asks it, unless it asks lsof
	// about its own files.
	open *openFiles

	// accept, when set, has the last word on an entry a pattern found:
	// one it does not accept is not listed.
	accept func(path string) bool
	// list, when set, finds the entries instead of the targets'
	// patterns; fill, when set, measures one instead of fsscan.Measure.
	// inspect has a last say about a measured finding.
	list    func(s *spec) []candidate
	fill    func(ctx context.Context, c candidate, f *core.Finding, links *fsscan.Links) bool
	inspect func(ctx context.Context, c candidate, f *core.Finding, running env.Snapshot)
	// listed are folders the rule lists and declares to nobody: a
	// catch-all rule leaves out what is, holds or lies inside one, so
	// that the listing rule's row is the only place it appears.
	listed []string
	// unscanned are places the rule would look at and does not, with
	// the reason: listed for the user, never taken.
	unscanned []unscanned
}

// unscanned is a place a rule does not look at, and why: the
// variable that names it, its value, and the reason.
type unscanned struct {
	name, value, reason string
}

// row is the path of the row that says so in the interface: the
// place, when the value is an absolute path, and the home folder
// otherwise; the row's name and note say the variable and its value.
func (u *unscanned) row(e env.Env) string {
	value := u.value
	if value == "~" || strings.HasPrefix(value, "~/") {
		value = e.Home + value[1:]
	}

	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}

	return e.Home
}

// toTrash makes a rule move its entries to the Trash: for data that
// does not come back by itself.
func toTrash(s spec) spec {
	s.Disposal = core.DisposalTrash

	return s
}

type builder struct {
	env   env.Env
	specs []spec
	// open is what the rules of one scan know of the open files.
	open *openFiles
}

// at builds a target below the home directory.
func (b *builder) at(root, pattern string) target {
	return target{root: b.env.HomePath(filepath.FromSlash(root)), pattern: pattern}
}

// sys builds a target below the filesystem root.
func (b *builder) sys(root, pattern string) target {
	return target{root: b.env.SysPath(filepath.FromSlash(root)), pattern: pattern}
}

// whole builds a target that is one directory below the home
// directory, reported and removed as a whole.
func (b *builder) whole(dir string) target {
	return target{root: b.env.HomePath(filepath.FromSlash(dir)), pattern: wholeDir}
}

func (b *builder) add(s spec, targets ...target) {
	if s.Disposal == "" {
		s.Disposal = core.DisposalPermanent
	}

	// What goes for good is in use while a process holds it open. The
	// rules over Safari's files ask lsof about those files themselves.
	if s.Disposal == core.DisposalPermanent && s.inspect == nil {
		s.open = b.open
		s.Guard = b.open.notHeldOpen(s.Guard)
	}

	s.targets = targets

	// A root is declared to the engine together with the patterns the
	// rule looks for below it, so the engine refuses anything else
	// there even if a scan were to report it.
	index := make(map[string]int, len(targets))

	for _, t := range targets {
		i, seen := index[t.root]
		if !seen {
			i = len(s.Roots)
			index[t.root] = i

			s.Roots = append(s.Roots, core.Root{Path: t.root})
		}

		if t.pattern == wholeDir {
			s.Roots[i].AllowSelf = true
		} else {
			s.Roots[i].Entries = append(s.Roots[i].Entries, t.pattern)
		}
	}

	b.specs = append(b.specs, s)
}

func safe(id, title, category, description string, apps ...core.App) spec {
	return spec{Rule: core.Rule{ //nolint:modernize // the embedded type is named for clarity
		ID: id, Title: title, Category: category, Description: description,
		Risk: core.RiskSafe, Apps: apps,
	}}
}

func caution(id, title, category, description, loss string, apps ...core.App) spec {
	return spec{Rule: core.Rule{ //nolint:modernize // the embedded type is named for clarity
		ID: id, Title: title, Category: category, Description: description,
		Risk: core.RiskCaution, Caution: loss, Apps: apps,
	}}
}

func app(name, bundleID string, bundles ...string) core.App {
	return core.App{Name: name, BundleIDs: []string{bundleID}, Bundles: bundles}
}

// specs returns every junk rule for an environment, in display order.
func specs(e env.Env) []spec {
	b := &builder{env: e, open: newOpenFiles(e)}

	b.system()
	b.browsers()
	b.xcode()
	b.packageManagers()
	b.ides()
	b.models()
	b.docker()
	b.other()

	return b.specs
}

func (b *builder) system() {
	caches := safe("user-caches", "Application caches", catSystem,
		"Per-application caches in ~/Library/Caches. Applications rebuild them when needed.")
	caches.catchAll = true
	caches.OwnerByName = true
	caches.knownOwnersOnly = true
	// Folders that tools keep in ~/Library/Caches without their content
	// being a cache: Poetry's virtual environments, Deno's local
	// storage, browsers installed by Playwright and Cypress, and the
	// working files of running programs.
	caches.skip = []string{"pypoetry", "deno", "ms-playwright", "Cypress", "TemporaryItems"}
	caches.tagged = true
	caches.keep = keepByName(slices.Concat(keptCaches, keptAppCaches()))
	b.add(caches, b.at("Library/Caches", "*"))

	b.electron()

	logs := safe("user-logs", "Application logs", catSystem,
		"Log files applications wrote to ~/Library/Logs.")
	logs.catchAll = true
	logs.OwnerByName = true
	logs.skip = []string{"broom"} // the removal log of broom itself
	b.add(logs, b.at("Library/Logs", "*"))

	b.add(safe("crash-reports", "Crash and diagnostic reports", catSystem,
		"Reports written when an application crashed or hung. Useful only while investigating that crash."),
		b.at("Library/Logs/DiagnosticReports", "*"),
		b.at("Library/Logs/CrashReporter", "*"))

	b.dotCache()

	b.add(caution("trash", "Trash", catSystem,
		"Everything in the Trash of your home volume.",
		"Items in the Trash can no longer be put back once it is emptied."),
		b.at(".Trash", "*"))
}

// chromium describes a browser built on Chromium. Its profiles live in
// dataDir under ~/Library/Application Support, and Chromium keeps the
// cache of each profile under the same relative path in
// ~/Library/Caches.
type chromium struct {
	id, name, dataDir string
	app               core.App
}

func (b *builder) browsers() {
	safari := app("Safari", "com.apple.Safari", "Safari.app")
	b.add(safe("safari-cache", "Safari cache", catBrowsers,
		"Copies of pages, images and scripts Safari keeps to load sites faster.", safari),
		b.at("Library/Caches/com.apple.Safari", "*"))
	b.safari()

	for _, c := range []chromium{
		{"chrome", "Chrome", "Google/Chrome", app("Google Chrome", "com.google.Chrome", "Google Chrome.app")},
		{"edge", "Edge", "Microsoft Edge", app("Microsoft Edge", "com.microsoft.edgemac", "Microsoft Edge.app")},
		{"brave", "Brave", "BraveSoftware/Brave-Browser", app("Brave", "com.brave.Browser", "Brave Browser.app")},
		{"arc", "Arc", "Arc/User Data", app("Arc", "company.thebrowser.Browser", "Arc.app")},
		{"vivaldi", "Vivaldi", "Vivaldi", app("Vivaldi", "com.vivaldi.Vivaldi", "Vivaldi.app")},
		{"chromium", "Chromium", "Chromium", app("Chromium", "org.chromium.Chromium", "Chromium.app")},
	} {
		b.chromium(c)
	}

	firefox := app("Firefox", "org.mozilla.firefox", "Firefox.app")
	b.add(safe("firefox-cache", "Firefox cache", catBrowsers,
		"Copies of pages, images and scripts Firefox keeps to load sites faster.", firefox),
		b.at("Library/Caches/Firefox/Profiles", "*"))
	b.add(caution("firefox-cookies", "Firefox cookies", catBrowsers,
		"Cookies of every Firefox profile.",
		"You are signed out of websites and they forget their settings.", firefox),
		b.at("Library/Application Support/Firefox/Profiles", "*/cookies.sqlite"),
		b.at("Library/Application Support/Firefox/Profiles", "*/cookies.sqlite-wal"),
		b.at("Library/Application Support/Firefox/Profiles", "*/cookies.sqlite-shm"))
	b.add(caution("firefox-sessions", "Firefox sessions", catBrowsers,
		"Open windows and tabs Firefox saved to restore them.",
		"Firefox can no longer restore the windows and tabs of the last session.", firefox),
		b.at("Library/Application Support/Firefox/Profiles", "*/sessionstore.jsonlz4"),
		b.at("Library/Application Support/Firefox/Profiles", "*/sessionstore-backups"))
}

func (b *builder) chromium(c chromium) {
	data := "Library/Application Support/" + c.dataDir

	b.add(safe(c.id+"-cache", c.name+" cache", catBrowsers,
		"Copies of pages, images and scripts "+c.name+" keeps to load sites faster.", c.app),
		b.at("Library/Caches/"+c.dataDir, "*"))
	b.add(caution(c.id+"-history", c.name+" history", catBrowsers,
		"The list of pages visited in every "+c.name+" profile.",
		"The browsing history is gone, and the address bar stops suggesting visited pages.", c.app),
		b.at(data, "*/History"),
		b.at(data, "*/History-journal"))
	b.add(caution(c.id+"-cookies", c.name+" cookies", catBrowsers,
		"Cookies of every "+c.name+" profile.",
		"You are signed out of websites and they forget their settings.", c.app),
		b.at(data, "*/Cookies"),
		b.at(data, "*/Cookies-journal"))
	b.add(caution(c.id+"-sessions", c.name+" sessions", catBrowsers,
		"Open windows and tabs "+c.name+" saved to restore them.",
		c.name+" can no longer restore the windows and tabs of the last session.", c.app),
		b.at(data, "*/Sessions/*"))
}

func (b *builder) xcode() {
	xcode := app("Xcode", "com.apple.dt.Xcode", "Xcode.app")

	b.add(safe("xcode-derived-data", "Xcode DerivedData", catDev,
		"Build products, indexes and logs of Xcode projects. The next build recreates them.", xcode),
		b.at("Library/Developer/Xcode/DerivedData", "*"))
	symbols := safe("xcode-device-support", "Xcode device support", catDev,
		"Debug symbols copied from connected devices, a folder per version of their system. Xcode copies "+
			"them again when a device connects. The two newest versions of each kind of device are listed "+
			"and not selected: copying them again takes minutes.", xcode)
	symbols.keep = keepNewestSymbols
	b.add(symbols, b.at("Library/Developer/Xcode", "* DeviceSupport/*"))
	b.add(toTrash(caution("xcode-archives", "Xcode archives", catDev,
		"Archived builds of your applications, kept by the Xcode Organizer.",
		"Released builds can no longer be exported again, and their crash logs can no longer be symbolicated. "+
			"They go to the Trash, not away.",
		xcode)),
		b.at("Library/Developer/Xcode/Archives", "*"))
	b.add(safe("simulator-caches", "Simulator caches", catDev,
		"Caches of the iOS Simulator runtimes.",
		xcode, app("Simulator", "com.apple.iphonesimulator", "Simulator.app")),
		b.at("Library/Developer/CoreSimulator/Caches", "*"))
	b.simulators()
}

func (b *builder) packageManagers() {
	b.add(safe("homebrew-cache", "Homebrew cache", catDev,
		"Downloaded bottles and source archives. Homebrew downloads them again when needed."),
		b.at("Library/Caches/Homebrew", "*"))
	npm := safe("npm-cache", "npm cache", catDev,
		"Downloaded packages and npm logs, which npm downloads or writes again when needed. "+
			"The packages of the commands npx runs are listed and not selected: a command started with "+
			"npx runs from them.")
	npm.keep = keepByName([]kept{{"_npx", noteNpx}})
	b.add(npm,
		b.at(".npm", "_cacache"),
		b.at(".npm", "_npx"),
		b.at(".npm", "_logs"))

	pnpm := safe("pnpm-cache", "pnpm cache", catDev,
		"Package metadata cached by pnpm, which it fetches again when needed. "+
			"The packages of the commands pnpm dlx runs are listed and not selected: a command started "+
			"with pnpm dlx runs from them.")
	pnpm.keep = keepByName([]kept{{"dlx", notePnpmDlx}})
	b.add(pnpm, b.at("Library/Caches/pnpm", "*"))
	b.add(safe("pip-cache", "pip cache", catDev,
		"Wheels and downloads cached by pip. pip downloads them again when needed."),
		b.at("Library/Caches/pip", "*"))
	b.add(safe("go-build-cache", "Go build cache", catDev,
		"Compiled packages and test results. The next build recompiles what it needs."),
		b.whole("Library/Caches/go-build"))
	b.add(caution("go-module-cache", "Go module cache", catDev,
		"Source code of every Go module downloaded so far.",
		"Every module is downloaded again on the next build, and builds fail while you are offline."),
		b.at("go/pkg/mod", "*"))
	gradle := safe("gradle-cache", "Gradle caches", catDev,
		"Build caches of Gradle, which it makes again when needed: compiled build scripts, transformed "+
			"and instrumented libraries, the local build cache. Its dependency cache (modules-2) is listed "+
			"and not selected: the next build would download every dependency again.")
	// modules-2 is what Gradle downloaded; everything else there Gradle
	// makes itself (docs.gradle.org, Gradle-managed directories).
	gradle.keep = keepByName([]kept{{"modules-*", noteGradleModules}})
	b.add(gradle, b.at(".gradle/caches", "*"))
	b.add(toTrash(caution("maven-repository", "Maven local repository", catDev,
		"Artifacts Maven downloaded or installed into ~/.m2/repository.",
		"Artifacts you built and installed locally (mvn install) are not downloaded again. "+
			"They go to the Trash, not away.")),
		b.at(".m2/repository", "*"))
	b.add(safe("cocoapods-cache", "CocoaPods cache", catDev,
		"Downloaded pods. CocoaPods downloads them again on the next install."),
		b.at("Library/Caches/CocoaPods", "*"))
	// Cargo downloads a crate whose archive is missing from
	// registry/cache, whether or not registry/src still holds it
	// unpacked (download in cargo's src/sources/registry/download.rs),
	// and unpacks a crate whose sources are missing from registry/src
	// again from that archive, without a download (unpack_package in
	// src/sources/registry/mod.rs). So the archives are kept, and the
	// unpacked sources stay selected.
	cargo := safe("cargo-registry-cache", "Cargo registry cache", catDev,
		"Downloaded crate archives and their unpacked sources. Cargo unpacks the sources again from the "+
			"archives, without a download. The archives are listed and not selected: Cargo downloads a "+
			"missing one again.")
	registry := b.env.HomePath(".cargo", "registry", "cache")
	cargo.keep = func(p string) string {
		if filepath.Dir(p) == registry {
			return noteCrateArchives
		}

		return ""
	}
	b.add(cargo,
		b.at(".cargo/registry/cache", "*"),
		b.at(".cargo/registry/src", "*"))
}

// ideRebuilt are the only folders of a JetBrains IDE's system directory
// the rules take: the search indexes and the temporary files, which
// the IDE rebuilds without losing anything.
//
// Everything else there stays. In particular "caches" is not a cache
// to throw away: it is the IDE's virtual file system (content.dat,
// records.dat), where Local History keeps the content of every
// revision, and an IDE that finds it rebuilt deletes Local History on
// its next start. Local History is the IDE's record of every edit,
// which people recover lost work from.
var ideRebuilt = []string{"index", "tmp"}

func (b *builder) ides() {
	jetbrains := core.App{
		Name:         "A JetBrains IDE",
		BundlePrefix: "com.jetbrains.",
		Except:       []string{"com.jetbrains.toolbox"}, // the launcher, not an IDE
	}

	ides := make([]target, 0, len(ideRebuilt))
	studio := make([]target, 0, len(ideRebuilt))

	for _, dir := range ideRebuilt {
		ides = append(ides, b.at("Library/Caches/JetBrains", "*/"+dir))
		studio = append(studio, b.at("Library/Caches/Google", "AndroidStudio*/"+dir))
	}

	const kept = " Nothing else of the IDE is touched: its file system cache and Local History stay."

	b.add(safe("jetbrains-caches", "JetBrains indexes", catDev,
		"The index and tmp folders of JetBrains IDEs: search indexes and temporary files. "+
			"An IDE builds its indexes again on the next start, which takes a while."+kept,
		jetbrains),
		ides...)
	b.add(safe("jetbrains-logs", "JetBrains logs", catDev,
		"Log files of JetBrains IDEs.", jetbrains),
		b.at("Library/Logs/JetBrains", "*"))
	b.add(safe("android-studio-caches", "Android Studio indexes", catDev,
		"The index and tmp folders of Android Studio: search indexes and temporary files. "+
			"It builds its indexes again on the next start, which takes a while."+kept,
		app("Android Studio", "com.google.android.studio", "Android Studio.app")),
		studio...)
}

func (b *builder) other() {
	b.add(toTrash(caution("ios-backups", "iOS device backups", catOther,
		"Backups of iPhone and iPad made by Finder on this Mac.",
		"A backup that is gone cannot restore a device. Check that the device is backed up elsewhere first. "+
			"Backups go to the Trash, not away.")),
		b.at("Library/Application Support/MobileSync/Backup", "*"))

	b.firmware()
	b.installers()
}
