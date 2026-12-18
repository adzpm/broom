package updates

import (
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/homebrew"
)

// App is an installed application, as the uninstaller lists it: the
// registry hands this module the uninstaller's inventory, so that both
// look at the same applications.
type App struct {
	Path, Name, ID string
	// Short is CFBundleShortVersionString; Build is CFBundleVersion.
	Short, Build string
	// Feed is SUFeedURL.
	Feed        string
	Keystone    bool
	Store       bool
	Link, Alias bool
	System      bool
	Unread      bool
}

// Version is the version of the application as a person reads it.
func (a App) Version() string { return cmp.Or(a.Short, a.Build) }

// Inventory lists the installed applications.
type Inventory func(e env.Env) []App

// Source is where an answer comes from.
type Source string

// The sources.
const (
	SourceHomebrew Source = "homebrew"
	SourceSparkle  Source = "sparkle"
	SourceAppStore Source = "app_store"
)

// Status is what a source, or the list as a whole, says of an
// application.
type Status string

// The statuses. JSON output has them as they are.
const (
	StatusUpdate     Status = "update_available"
	StatusUpToDate   Status = "up_to_date"
	StatusUnknown    Status = "unknown"
	StatusFailed     Status = "could_not_check"
	StatusNotChecked Status = "not_checked"
	// StatusNoneKnown is what Homebrew's data says when it offers
	// nothing newer and is older than maxDataAge: no update was known
	// on the day of that data, which says little about today.
	StatusNoneKnown Status = "no_update_known"
)

// maxDataAge is how old Homebrew's data may be for its "nothing newer"
// to read as up to date. Applications release within a day (Zed did,
// the day after the data of the Mac this was built on).
const maxDataAge = 24 * time.Hour

// Manager is who keeps the installed copy up to date.
type Manager string

// The managers.
const (
	ManagedByHomebrew    Manager = "homebrew"
	ManagedByAppStore    Manager = "app_store"
	ManagedByApplication Manager = "application"
	ManagedByMacOS       Manager = "macos"
	ManagedByNobody      Manager = ""
)

// Answer is what one source says of one application.
type Answer struct {
	Source Source
	Status Status
	// Installed is the version this source compares with what it
	// offers: for Homebrew the version of its record, for the others the
	// application's own.
	Installed string
	// Available is the newest version the source offers this Mac.
	Available string
	// Note is a remark in English, as data: shown translated.
	Note string
	// Err is why the source could not be asked or read.
	Err error

	// Token, Command and Updated are Homebrew's: the cask, the command
	// that updates it, and when Homebrew last fetched its data.
	Token   string
	Command string
	Updated time.Time
	// Greedy is set for a cask that updates itself, which brew upgrade
	// leaves alone unless asked with --greedy.
	Greedy bool
	// Stale is set when Homebrew's data is older than maxDataAge, or of
	// an unknown date.
	Stale bool

	// Address is what is asked online, Host the server asked, and
	// Asked whether a check did ask it.
	Address string
	Host    string
	Asked   bool
	// Via are the servers the request was sent on to.
	Via []string
	// TrackID is the App Store's number of the application.
	TrackID int64
	// Notes is where the feed keeps the release notes (a link, shown
	// as text and never opened).
	Notes string
}

// Entry is one application of the list.
type Entry struct {
	App App
	// Answers are the sources that know the application, the one that
	// manages the installed copy first.
	Answers []Answer
	// Manager is who keeps the installed copy up to date.
	Manager Manager
	// Updater names how the application updates itself, where it
	// does: "Sparkle", "Squirrel".
	Updater string
	// Note says what is known where no source answers, in English.
	Note string
}

// Status is what the list says of the application: the answer of the
// source that manages it, unknown when none does.
func (e *Entry) Status() Status {
	if a := e.primary(); a != nil {
		return a.Status
	}

	return StatusUnknown
}

// Source is the source of the primary answer.
func (e *Entry) Source() Source {
	if a := e.primary(); a != nil {
		return a.Source
	}

	return ""
}

// Available is the newest version the primary answer knows of.
func (e *Entry) Available() string {
	if a := e.primary(); a != nil {
		return a.Available
	}

	return ""
}

// How is the way to update, in English (a command stays a command).
func (e *Entry) How() string {
	switch e.Manager {
	case ManagedByHomebrew:
		for _, a := range e.Answers {
			if a.Source == SourceHomebrew && a.Command != "" {
				return a.Command
			}
		}
	case ManagedByAppStore:
		return howAppStore
	case ManagedByApplication:
		return howItself
	case ManagedByMacOS:
		return howMacOS
	case ManagedByNobody:
	}

	return ""
}

// primary is the answer the list goes by. A source that knows of a
// newer version wins, whichever it is: Homebrew's data may not have it
// yet when the vendor's feed already offers it. Then a source that says
// up to date on fresh data; then one that says so on old Homebrew data
// ("no update known"). The source that manages the installed copy goes
// first among equals; when no source could tell, it is that source's
// answer (not asked yet, not reachable, not comparable).
func (e *Entry) primary() *Answer {
	if len(e.Answers) == 0 {
		return nil
	}

	for _, wins := range []func(a *Answer) bool{
		func(a *Answer) bool { return a.Status == StatusUpdate },
		func(a *Answer) bool { return a.Status == StatusUpToDate && !a.Stale },
		func(a *Answer) bool { return a.Status == StatusUpToDate || a.Status == StatusNoneKnown },
	} {
		for i := range e.Answers {
			if wins(&e.Answers[i]) {
				return &e.Answers[i]
			}
		}
	}

	return &e.Answers[0]
}

// How an application is updated, as data.
const (
	howAppStore = "App Store"
	howItself   = "the application's own updater"
	howMacOS    = "Software Update"
)

// Notes of the list, as data.
const (
	noteMacOS        = "Part of macOS: Software Update keeps it up to date."
	noteUnread       = "Its Info.plist could not be read."
	noteNoSource     = "broom knows no source of updates for it."
	noteItself       = "It updates itself ({updater}); broom cannot ask that updater."
	noteNoFeed       = "It updates itself with Sparkle, and does not name its feed in Info.plist."
	noteBrewUnknown  = "Homebrew's data on this Mac says nothing about this cask."
	noteBrewLatest   = "The cask is not versioned (latest): Homebrew cannot tell."
	noteBrewOutside  = "Homebrew's record says {version}: the application was updated outside Homebrew."
	noteBrewNewer    = "The application ({version}) is newer than Homebrew's data."
	noteBrewSelf     = "The cask says the application updates itself."
	noteBrewRefresh  = "Homebrew's data is more than a day old: run brew update, then look again."
	noteFeedNoMatch  = "The feed numbers its versions in a way that cannot be compared with the installed one."
	noteFeedNothing  = "The feed lists nothing this Mac can install."
	noteNeedsSystem  = "{version} needs macOS {system}."
	noteStoreMissing = "The App Store of {country} does not list it."
	noteStoreNoMatch = "The App Store's version cannot be compared with the installed one."
	noteStopped      = "The check was stopped before this was asked."
)

// homebrewInfo is what the list says of Homebrew as a whole.
type homebrewInfo struct {
	// Data is the file of cask data read, Updated when Homebrew fetched
	// it. Empty when there is none.
	Data    string
	Updated time.Time
	Problem string
	// Casks counts the casks Homebrew has installed.
	Casks int
}

// Report is the list of applications and what is known of each.
type Report struct {
	Entries  []*Entry
	Homebrew homebrewInfo
	Country  string
	Machine  machine
	// Checked is set once a check went online; Took is how long it took,
	// Stopped whether it was cancelled.
	Checked bool
	Took    time.Duration
	Stopped bool
}

// survey builds the list from what is on disk. It changes nothing and
// goes nowhere.
func survey(e env.Env, apps []App, fixture *sandboxFile) *Report {
	r := &Report{Country: country(e, fixture), Machine: thisMachine(e, fixture)}

	records := homebrew.Records(e)
	tokens := make([]string, 0, len(records))

	for _, rec := range records {
		tokens = append(tokens, rec.Token)
	}

	catalog := homebrew.ReadCatalog(e, tokens)
	r.Homebrew = homebrewInfo{
		Data: catalog.API, Updated: catalog.Updated, Problem: catalog.Problem, Casks: len(records),
	}

	brew := brewCommands(e, records)

	for _, a := range apps {
		// A link to an application of the list is that application.
		if a.Alias {
			continue
		}

		a = a.trusted()
		r.Entries = append(r.Entries, entry(e, a, casksOf(e, a, records), catalog, brew, r.Country))
	}

	return r
}

// brewCommands is how each Homebrew is named in a command: "brew" when
// one has casks, its full path when several do.
func brewCommands(e env.Env, records []*homebrew.Record) map[string]string {
	names := make(map[string]string)

	var prefixes []string

	for _, rec := range records {
		if !slices.Contains(prefixes, rec.Prefix) {
			prefixes = append(prefixes, rec.Prefix)
		}
	}

	for _, p := range prefixes {
		names[p] = "brew"
		if len(prefixes) > 1 {
			names[p] = untrusted(shownPath(e, filepath.Join(p, "bin", "brew")))
		}
	}

	return names
}

// shownPath is a path as the Mac has it, without the root of a sandbox.
func shownPath(e env.Env, path string) string {
	if path == e.Home || homebrew.Inside(path, e.Home) {
		return e.Tilde(path)
	}

	rel, err := filepath.Rel(e.Root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return path
	}

	return "/" + filepath.ToSlash(rel)
}

// casksOf finds the casks that put an application into place: by the
// app stanzas of their definitions, or, where a definition could not
// be read or its application folder is one broom does not take
// (homebrew.Record.AppDir), by the bundles staged in their records.
func casksOf(e env.Env, a App, records []*homebrew.Record) []*homebrew.Record {
	var out []*homebrew.Record

	for _, rec := range records {
		apps, _ := rec.Apps(e)

		match := slices.ContainsFunc(apps, func(p string) bool { return strings.EqualFold(p, a.Path) })
		if !match && (!rec.Read || rec.AppDir == "") {
			match = slices.ContainsFunc(rec.Staged, func(n string) bool {
				return strings.EqualFold(n, filepath.Base(a.Path))
			})
		}

		if match {
			out = append(out, rec)
		}
	}

	return out
}

// entry says what is known of one application from disk.
func entry(
	e env.Env, a App, casks []*homebrew.Record, catalog *homebrew.Catalog, brew map[string]string, cc string,
) *Entry {
	en := &Entry{App: a, Updater: updater(a)}

	switch {
	case a.System:
		en.Manager, en.Note = ManagedByMacOS, noteMacOS

		return en
	case a.Unread:
		en.Note = noteUnread

		return en
	}

	var (
		brewAnswers []Answer
		greedy      bool
	)

	for _, rec := range casks {
		ans := brewAnswer(e, a, rec, catalog, brew[rec.Prefix])
		greedy = greedy || ans.Greedy
		brewAnswers = append(brewAnswers, ans)
	}

	sparkle := sparkleAnswer(a)
	store := storeAnswer(a, cc)

	switch {
	case len(brewAnswers) > 0 && !greedy:
		en.Manager = ManagedByHomebrew
		en.Answers = slices.Concat(brewAnswers, sparkle)
	case len(brewAnswers) > 0:
		// The cask says the application updates itself: it does, and
		// Homebrew's answer is the second word.
		en.Manager = ManagedByApplication
		en.Answers = slices.Concat(sparkle, brewAnswers)
	case len(store) > 0:
		en.Manager = ManagedByAppStore
		en.Answers = store
	case len(sparkle) > 0:
		en.Manager = ManagedByApplication
		en.Answers = sparkle
	case en.Updater != "":
		en.Manager = ManagedByApplication
		en.Note = strings.ReplaceAll(noteItself, "{updater}", en.Updater)

		if en.Updater == updaterSparkle {
			en.Note = noteNoFeed
		}
	default:
		en.Note = noteNoSource
	}

	return en
}

// brewAnswer is what Homebrew's data on disk says of a cask: what it
// installed, as its record says, and what it would install today.
func brewAnswer(e env.Env, a App, rec *homebrew.Record, catalog *homebrew.Catalog, brew string) Answer {
	ans := Answer{
		Source: SourceHomebrew, Token: rec.Token, Installed: rec.Version,
		Command: rec.Command(brew, "upgrade", "--cask", rec.Token),
	}

	offer, ok := catalog.Offer(e, rec)
	if !ok {
		ans.Status, ans.Note = StatusUnknown, noteBrewUnknown

		return ans
	}

	ans.Available, ans.Updated = offer.Version, offer.Updated
	ans.Stale = offer.Updated.IsZero() || e.Now().Sub(offer.Updated) > maxDataAge

	if offer.AutoUpdates {
		ans.Greedy = true
		ans.Command = rec.Command(brew, "upgrade", "--cask", "--greedy", rec.Token)
	}

	if offer.Version == "latest" || rec.Version == "latest" {
		ans.Status, ans.Note = StatusUnknown, noteBrewLatest

		return ans
	}

	ans.Status, ans.Note = brewStatus(offer.Version, rec.Version, a.Version(), offer.AutoUpdates)

	if offer.AutoUpdates && ans.Note == "" {
		ans.Note = noteBrewSelf
	}

	// Nothing newer in old data is not "up to date": it says so as of
	// the day of the data, and how to look again.
	if ans.Stale && ans.Status == StatusUpToDate {
		ans.Status, ans.Note = StatusNoneKnown, joinNotes(ans.Note, noteBrewRefresh)
	}

	return ans
}

// brewStatus says what Homebrew's data means for the installed copy:
// what Homebrew would install against what its record says, and
// against the application itself, which may have moved on since.
func brewStatus(offered, recorded, mine string, auto bool) (Status, string) {
	// A cask's version may carry a build after a comma: "3.9.0,5736".
	release, _, _ := strings.Cut(offered, ",")
	known := numbered(mine) && numbered(release)

	switch {
	case offered == recorded:
		return StatusUpToDate, ""
	case known && compareVersions(mine, release) == 0:
		return StatusUpToDate, strings.ReplaceAll(noteBrewOutside, "{version}", recorded)
	case known && compareVersions(mine, release) > 0:
		return StatusUpToDate, strings.ReplaceAll(noteBrewNewer, "{version}", mine)
	case auto && !known:
		return StatusUnknown, ""
	default:
		return StatusUpdate, ""
	}
}

// joinNotes puts two notes one after the other.
func joinNotes(first, second string) string {
	if first == "" {
		return second
	}

	return first + " " + second
}

// sparkleAnswer is the feed an application names, not asked yet.
func sparkleAnswer(a App) []Answer {
	if a.Feed == "" {
		return nil
	}

	ans := Answer{Source: SourceSparkle, Installed: a.Version(), Address: a.Feed, Status: StatusNotChecked}

	host, err := secure(a.Feed)
	if err != nil {
		ans.Status, ans.Err = StatusFailed, err
		if errors.Is(err, ErrInsecure) {
			ans.Host = host
		}

		return []Answer{ans}
	}

	ans.Host = host

	return []Answer{ans}
}

// storeAnswer is the App Store's lookup of an application from there,
// not asked yet.
func storeAnswer(a App, cc string) []Answer {
	if !a.Store {
		return nil
	}

	ans := Answer{Source: SourceAppStore, Installed: a.Short, Status: StatusNotChecked, Host: lookupHost}

	if !bundleID.MatchString(a.ID) {
		ans.Status, ans.Err = StatusFailed, ErrBadAddress

		return []Answer{ans}
	}

	ans.Address = lookupURL(a.ID, cc)

	return []Answer{ans}
}

// How applications update themselves, by what their bundle holds.
const (
	updaterSparkle   = "Sparkle"
	updaterSquirrel  = "Squirrel"
	updaterElectron  = "electron-updater"
	updaterKeystone  = "Google Software Update"
	updaterMicrosoft = "Microsoft AutoUpdate"
	updaterMozilla   = "Mozilla's updater"
)

// updater names how an application updates itself, from what its
// bundle holds. It only looks (lstat); nothing is opened.
func updater(a App) string {
	has := func(rel ...string) bool {
		_, err := os.Lstat(filepath.Join(append([]string{a.Path, "Contents"}, rel...)...))

		return err == nil
	}

	switch {
	case a.Feed != "" || has("Frameworks", "Sparkle.framework"):
		return updaterSparkle
	case has("Frameworks", "Squirrel.framework"):
		return updaterSquirrel
	case has("Resources", "app-update.yml"):
		return updaterElectron
	case a.Keystone:
		return updaterKeystone
	case strings.HasPrefix(strings.ToLower(a.ID), "com.microsoft."):
		return updaterMicrosoft
	case has("MacOS", "updater.app"):
		return updaterMozilla
	default:
		return ""
	}
}

// maxVersionLength bounds a version taken from what a server said.
const maxVersionLength = 128

// clipVersion is a version from outside, made printable, or nothing
// when it is too long to be one.
func clipVersion(v string) string {
	v = untrusted(v)
	if len(v) > maxVersionLength {
		return ""
	}

	return v
}

// untrusted is a text from outside broom (a feed, an answer of the App
// Store, an Info.plist, Homebrew's files) as the module keeps it: made
// printable once, where it comes in, so that nothing built from it later
// (a note, a line of the details, the command line) can carry a control
// character, an escape sequence, a line break or a mark that turns the
// text to the terminal.
func untrusted(s string) string {
	return strings.TrimSpace(printable(s))
}

// trusted is an application of the inventory with what its Info.plist
// says made printable. Its name and path stay exact: JSON gives them so,
// and they are printed through printable and core.Visible.
func (a App) trusted() App {
	a.ID, a.Short, a.Build, a.Feed = untrusted(a.ID), untrusted(a.Short), untrusted(a.Build), untrusted(a.Feed)

	return a
}

// printable is a text from outside as the terminal may show it:
// invalid UTF-8 and every character that does not print (controls,
// escapes, marks that turn the direction of text) become a space.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}

		return r
	}, strings.ToValidUTF8(s, " "))
}
