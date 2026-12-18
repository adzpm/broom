package uninstall

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/homebrew"
	"github.com/adzpm/broom/internal/safedelete"
)

// Homebrew installs an application as a cask: it puts the bundle into
// the Applications folder and keeps its own record of the cask in
// <prefix>/Caskroom/<token>. internal/homebrew reads those records, as
// Homebrew does and without running brew; this file decides what they
// mean for removing an application.

// What else removing a cask does that broom does not do, as the
// details say it. A cask whose definition names any of it is more than
// its application.
const (
	moreCommands  = "command links and shell completions"
	moreInstaller = "what an installer or a script put on the system"
	moreServices  = "background items"
	moreOther     = "what its {stanza} stanza installed"
)

// cask is an application Homebrew installed, as its record says.
type cask struct {
	// token names the cask: "zed".
	token string
	// prefix is where that Homebrew is installed: /opt/homebrew.
	prefix string
	// record is the folder of the cask in the Caskroom: Homebrew lists
	// the cask exactly while it is there.
	record string
	// apps are the bundles the definition puts into place, absolute.
	apps []string
	// read is set when the definition could be read. A cask whose
	// definition broom could not read is taken for one that does more
	// than install its application.
	read bool
	// more says what else removing the cask does: the parts of its
	// definition broom does not do.
	more []string
	// stuck is set when the user may not move the record.
	stuck bool
	// brew is the command of this Homebrew: "brew", or its full path
	// when more than one Homebrew has casks, or it is the one only
	// HOMEBREW_PREFIX names.
	brew string
	// fromEnv is set for a Homebrew that only HOMEBREW_PREFIX names. An
	// environment variable does not decide what broom moves: such a
	// record is shown, and left to Homebrew.
	fromEnv bool
	// stops is set when the uninstall stanza quits or signals the
	// application: brew uninstall does that by bundle identifier,
	// wherever the application runs.
	stops bool
	// certainty says how sure broom is of where Homebrew looks for the
	// applications (homebrew.Certainty), and folderUnknown that the
	// definition was left unread because its application folder is one
	// broom does not take.
	certainty     homebrew.Certainty
	folderUnknown bool
	// listed are the applications of the list named like one of apps,
	// wherever they are: one moved by hand from where Homebrew put it is
	// still installed (attachCasks).
	listed []string
}

// command is what removes the cask completely.
func (c *cask) command(force bool) string {
	command := cmp.Or(c.brew, "brew") + " uninstall --cask "
	if force {
		command += "--force "
	}

	return command + c.token
}

// whole reports whether moving the application and the record is all
// that removing the cask takes.
func (c *cask) whole() bool { return c.read && len(c.more) == 0 && !c.stuck }

// brewPrefixes are the folders Homebrew may be installed in
// (homebrew.Prefixes).
func brewPrefixes(e env.Env) []string { return homebrew.Prefixes(e) }

// readCasks reads the records of the casks in every Caskroom. It reads
// files and lists folders, and runs nothing.
func readCasks(e env.Env) []*cask { return readCasksFrom(e, brewPrefixes(e)) }

// readCasksFrom reads the Caskrooms of the given prefixes. A record
// under a prefix that is not one of the two standard ones is marked as
// coming from the environment.
func readCasksFrom(e env.Env, prefixes []string) []*cask {
	records := homebrew.RecordsFrom(e, prefixes)
	casks := make([]*cask, 0, len(records))

	// With casks in more than one Homebrew, the command names the brew
	// of each.
	var withCasks []string

	for _, r := range records {
		casks = append(casks, newCask(e, r))

		if !slices.Contains(withCasks, r.Prefix) {
			withCasks = append(withCasks, r.Prefix)
		}
	}

	for _, c := range casks {
		// Every part of the command is checked: the path of brew, in a
		// sandbox as on the real machine (homebrew.SafePath), and the
		// token (homebrew.ValidToken, as the record was read). A path
		// that fails is not printed: plain brew is.
		c.brew = "brew"
		if brew := filepath.Join(c.prefix, "bin", "brew"); (len(withCasks) > 1 || c.fromEnv) && homebrew.SafePath(brew) {
			c.brew = brew
		}
	}

	return casks
}

// newCask is what a record of Homebrew means for removing its
// application: which applications the cask put into place, and what
// else removing it does.
func newCask(e env.Env, r *homebrew.Record) *cask {
	c := &cask{token: r.Token, prefix: r.Prefix, record: r.Path, fromEnv: r.FromEnv, certainty: r.Certainty}

	c.stuck = !movable(c.record) || safedelete.Locked(c.record)

	if r.FlightBlocks {
		c.more = append(c.more, moreInstaller)
	}

	// A definition whose variations change its artifacts, or whose
	// receipt holds artifacts broom cannot read, is taken for unread:
	// which artifacts hold on this Mac is Homebrew's to work out.
	c.read = r.Read && !r.Varies && !r.BrokenReceipt

	if c.read {
		// An application of a shape broom does not fully know leaves
		// the definition unread.
		for _, t := range r.Targets(e) {
			if t.Exact {
				c.apps = append(c.apps, t.Path)
			} else {
				c.read = false
			}
		}

		for _, artifact := range r.Artifacts {
			for stanza, args := range artifact {
				c.take(stanza, args)
			}
		}
	}

	if !c.read {
		c.apps = append(c.apps, stagedApps(r.Staged, e)...)
		c.folderUnknown = r.Read && !r.Varies && !r.BrokenReceipt && r.AppDir == "" &&
			slices.ContainsFunc(r.Targets(e), func(t homebrew.Target) bool { return t.Path == "" })
	}

	c.more = inOrder(compactStrings(c.more))

	return c
}

// inOrder puts what else a cask does in one order, that of the parts in
// the catalog and then the stanzas by name, so that a text listing them
// is the same on every scan: the stanzas and directives of a definition
// come as the keys of JSON objects, which have none.
func inOrder(more []string) []string {
	rank := func(part string) int {
		if i := slices.Index([]string{moreCommands, moreInstaller, moreServices}, part); i >= 0 {
			return i
		}

		return 3 //nolint:mnd // after the three parts above
	}

	slices.SortStableFunc(more, func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a, b))
	})

	return more
}

// decodes reports whether a value, when there is one, decodes into v.
// No value decodes into anything.
func decodes(raw json.RawMessage, v any) bool {
	return raw == nil || json.Unmarshal(raw, v) == nil
}

// isTrue reports whether a value is the JSON true.
func isTrue(raw json.RawMessage) bool {
	var b bool

	return json.Unmarshal(raw, &b) == nil && b
}

// textOf is the string a value holds, or nothing.
func textOf(raw json.RawMessage) string {
	var str string
	if json.Unmarshal(raw, &str) != nil {
		return ""
	}

	return str
}

// take files one stanza of the definition: what else it does on
// uninstall.
func (c *cask) take(stanza string, args json.RawMessage) {
	switch stanza {
	case homebrew.StanzaApp:
		// The applications are the record's (homebrew.Record.Apps).
	case "zap", "preflight", "postflight", "stage_only":
		// zap runs only when asked for (brew uninstall --zap); the flight
		// blocks of an installation run when it is installed; a cask
		// that is only staged has nothing outside its record.
	case "preflight_steps", "postflight_steps":
		// Steps of an installation do one thing when it is removed: a
		// link marked for it goes.
		if unlinks(args) {
			c.more = append(c.more, moreCommands)
		}
	case "uninstall":
		c.more = append(c.more, directives(args)...)
		c.stops = c.stops || stopsApp(args)
	case "binary", "manpage", "bash_completion", "zsh_completion", "fish_completion", "pwsh_completion",
		"generate_completions_from_executable":
		c.more = append(c.more, moreCommands)
	case "pkg", "installer", "uninstall_preflight", "uninstall_postflight",
		"uninstall_preflight_steps", "uninstall_postflight_steps":
		c.more = append(c.more, moreInstaller)
	default:
		c.more = append(c.more, other(stanza))
	}
}

// other is what an unknown stanza leaves, named the way Homebrew names
// it. The name is bounded and must look like one.
func other(stanza string) string {
	const maxStanza = 40

	if len(stanza) > maxStanza || strings.ContainsFunc(stanza, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_'
	}) {
		stanza = "?"
	}

	return strings.ReplaceAll(moreOther, "{stanza}", stanza)
}

// unlinks reports whether steps of an installation remove a link when
// the cask is uninstalled.
func unlinks(args json.RawMessage) bool {
	var blocks []map[string]json.RawMessage
	if json.Unmarshal(args, &blocks) != nil {
		return true // not understood: assume it does
	}

	for _, b := range blocks {
		var steps []map[string]json.RawMessage
		if json.Unmarshal(b["steps"], &steps) != nil {
			return true
		}

		for _, step := range steps {
			// What Homebrew's runner does on uninstall: a link whose step
			// says so goes (install_steps.rb, Runner#run). A mark broom
			// cannot read counts as one that says so.
			marked := isTrue(step["uninstall"]) || !decodes(step["uninstall"], new(bool))
			if textOf(step["type"]) == "symlink" && marked {
				return true
			}
		}
	}

	return false
}

// directives says what an uninstall stanza does beyond quitting the
// application, which broom needs quit anyway.
func directives(args json.RawMessage) []string {
	var list []map[string]json.RawMessage
	if json.Unmarshal(args, &list) != nil {
		return []string{moreInstaller} // not understood: assume the worst
	}

	var more []string

	for _, d := range list {
		for key := range d {
			switch key {
			case "quit", "signal":
				// They stop the application, which broom leaves alone
				// while it runs.
			case "launchctl", "login_item":
				more = append(more, moreServices)
			case "pkgutil", "kext", "script", "early_script", "delete", "trash", "rmdir":
				more = append(more, moreInstaller)
			default:
				more = append(more, other("uninstall_"+key))
			}
		}
	}

	return more
}

// stopsApp reports whether an uninstall stanza quits or signals the
// application.
func stopsApp(args json.RawMessage) bool {
	var list []map[string]json.RawMessage
	if json.Unmarshal(args, &list) != nil {
		return true
	}

	return slices.ContainsFunc(list, func(d map[string]json.RawMessage) bool {
		_, quit := d["quit"]
		_, signal := d["signal"]

		return quit || signal
	})
}

// stagedApps names the bundles in the staged version of a record whose
// definition was not read: Homebrew leaves a link there to the
// application it moved into place. They say which application the
// cask is about; what else it did remains unknown.
func stagedApps(staged []string, e env.Env) []string {
	dirs := applicationDirs(e)
	apps := make([]string, 0, len(staged)*len(dirs))

	for _, name := range staged {
		for _, dir := range dirs {
			apps = append(apps, filepath.Join(dir, name))
		}
	}

	return apps
}

// compactStrings drops repeated values, keeping the first of each.
func compactStrings(list []string) []string {
	var out []string

	for _, s := range list {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}

	return out
}

// attachCasks tells every application in the list which casks put it
// into place, and every cask which applications of the list have the
// name of one of its own.
func attachCasks(apps []*app, casks []*cask) {
	for _, c := range casks {
		for _, path := range c.apps {
			for _, a := range apps {
				if !a.link && samePath(a.path, path) && !slices.Contains(a.casks, c) {
					a.casks = append(a.casks, c)
				}

				if sameName(a.path, path) && !slices.Contains(c.listed, a.path) {
					c.listed = append(c.listed, a.path)
				}
			}
		}
	}
}

// sameName reports whether two bundles have the same name, the way the
// volume sees names (samePath).
func sameName(a, b string) bool { return samePath(filepath.Base(a), filepath.Base(b)) }

// installed reports whether an application of the cask may be
// installed: on disk where the cask put it, or under its name anywhere
// in the list (in either Unicode form and any letter case). The last is
// an application moved by hand from where Homebrew put it, or another
// copy of the same name: broom cannot tell them apart, and neither is
// an application that is gone.
func (c *cask) installed(path string) bool {
	return exists(path) || slices.ContainsFunc(c.listed, func(p string) bool { return sameName(p, path) })
}

// installedBesides is installed for another application of the cask
// than a: one of the list named like it, other than a itself.
func (c *cask) installedBesides(a *app, path string) bool {
	return !samePath(path, a.path) && (exists(path) || slices.ContainsFunc(c.listed, func(p string) bool {
		return !samePath(p, a.path) && sameName(p, path)
	}))
}

// samePath reports whether two paths name the same entry the way the
// volume of macOS and Homebrew see them: in any letter case, and with
// an accented letter written as one character or as two.
func samePath(a, b string) bool {
	return strings.EqualFold(norm.NFC.String(a), norm.NFC.String(b))
}

// shown is how a path outside the Library is named on screen: below
// the home folder with a tilde, elsewhere as the Mac has it, without
// the root of a sandbox.
func (s *survey) shown(path string) string { return shownPath(s.env, path) }

func shownPath(e env.Env, path string) string {
	if path == e.Home || inside(path, e.Home) {
		return e.Tilde(path)
	}

	rel, err := filepath.Rel(e.Root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return path
	}

	return "/" + filepath.ToSlash(rel)
}

// What the details say of a cask.
const (
	caskGoes      = "Without it Homebrew no longer lists the cask, and broom undo puts it back with the application."
	caskUnread    = "broom could not read what Homebrew keeps of the cask, so it cannot tell what else removing it takes."
	caskTwice     = "More than one Homebrew lists this application."
	caskStuck     = "You have no right to move this record."
	caskOthers    = "Another application of this cask stays installed."
	caskEnv       = "broom moves records only in Homebrew's standard places, and this one comes from HOMEBREW_PREFIX."
	leftToBrew    = "left to Homebrew"
	recordLabel   = "Homebrew's record that the cask "
	recordInstall = " is installed."
)

// fate is what happens to the record of a cask when its application
// goes, and why.
type fate int

const (
	// recordGoes: the cask is its application and nothing else.
	recordGoes fate = iota
	// recordFromEnv: the Homebrew only HOMEBREW_PREFIX names.
	recordFromEnv
	// recordUnread: broom could not read the definition.
	recordUnread
	// recordMore: the cask put more in place than its application.
	recordMore
	// recordTwice: more than one Homebrew lists the application.
	recordTwice
	// recordOthers: another application of the cask stays installed.
	recordOthers
	// recordStuck: the user may not move the record.
	recordStuck
)

// recordFate decides about the record of a cask when the application
// a goes, alone.
func recordFate(a *app, c *cask) fate {
	switch {
	case c.fromEnv:
		return recordFromEnv
	case !c.read:
		return recordUnread
	case len(c.more) > 0:
		return recordMore
	case len(a.casks) > 1:
		return recordTwice
	case slices.ContainsFunc(c.apps, func(other string) bool { return c.installedBesides(a, other) }):
		return recordOthers
	case c.stuck:
		return recordStuck
	default:
		return recordGoes
	}
}

// caskItem is the record of a cask that put an application into
// place. It goes with the application when that is all removing the
// cask takes; otherwise it stays, and the details say first the
// command that removes the cask completely, then why broom does not.
// The pane under the list is a few lines high.
func (s *survey) caskItem(a *app, c *cask) item {
	it := item{
		path: c.record, label: s.shown(c.record), why: recordLabel + c.token + recordInstall,
		ruleID: a.ruleID, home: a.path, owner: a.owner(),
	}

	switch a.block {
	case blockRunning:
		it.state, it.user, it.hold = stateInUse, a.running, a.reason

		return it
	case blockLocked, blockFlagged:
		it.state, it.stays, it.hold = stateKept, "the application stays", holdStays

		return it
	case blockNone, blockSystem, blockLink, blockConfig, blockUnread:
	}

	why := map[fate]string{
		recordFromEnv: caskEnv,
		recordUnread:  caskUnread,
		recordMore:    "broom does not remove what else the cask put in place: " + strings.Join(c.more, ", ") + ".",
		recordTwice:   caskTwice,
		recordOthers:  caskOthers,
		recordStuck:   caskStuck,
	}[recordFate(a, c)]

	if why == "" {
		it.why += " " + caskGoes

		return it
	}

	it.state, it.stays, it.why = stateKept, leftToBrew, ""
	it.hold = strings.ReplaceAll(caskComplete, "{command}", c.command(false)) + " " + why

	return it
}

// recordExcluded is the sentence that says a record stays because the
// configuration excludes it, or nothing.
func (s *survey) recordExcluded(c *cask) string {
	if !s.cfg.Excludes(c.record) {
		return ""
	}

	return " Homebrew's record of the cask " + c.token + " is excluded in the configuration, and stays."
}

// What the leftovers of removed applications say of a cask's record.
const (
	caskGone      = "Homebrew still lists the cask {token}; its application is gone."
	caskClear     = "{command} clears the record."
	caskClearMore = "{command} removes the record, and also runs the cask's own uninstall steps " +
		"against whatever of it is still on this Mac: {what}."
	moreStops  = "quitting or signalling the application wherever it runs"
	caskUnsure = "Homebrew still lists the cask {token}; broom cannot tell whether its application is installed."
	caskShell  = "Homebrew keeps no folder for it that broom can read, and then takes the one " +
		"HOMEBREW_CASK_OPTS names in the shell brew runs in, which broom cannot see."
	caskOddCfg = "Its config.json, where Homebrew keeps the folder of the application, " +
		"is not one broom can read the way Homebrew does."
	caskElsewise = "Homebrew put it where broom does not look: outside /Applications and ~/Applications, " +
		"in a folder inside them that broom does not list, or behind a link."
	caskAutoremove = "Unless HOMEBREW_NO_AUTOREMOVE is set, brew also removes the formulae that only the cask needed."
	// caskComplete is said of a record that stays while its application
	// is installed: what clears it once the application is gone is the
	// leftovers' to say, by the rule of orphanCasks.
	caskComplete = "The complete way is {command}, while the application is installed; what clears the record " +
		"once it is gone is shown with the leftovers of removed applications."
)

// orphanCasks are the records of casks whose application broom did not
// find: Homebrew still lists them. They stay; what else such a cask put
// in place is Homebrew's to undo.
//
// brew uninstall --cask --force removes what is still where the cask
// put its application, and runs the cask's own uninstall steps against
// whatever of it is still on this Mac. So it is printed, with the
// application called gone, only when all of this holds:
//
//  1. where Homebrew looks for the application is certain: the
//     definition was read, and its config.json the way Homebrew reads
//     it (homebrew.Certain);
//  2. every application of the cask is in a folder broom looks at
//     (lookable), is not there, and none of its name is in the list;
//  3. the cask is only its application, or the command says what else
//     it does (caskClearMore).
//
// When 2 finds an application of the cask, the record is not listed.
// When 1 or the rest of 2 does not hold, the record is listed as one
// broom cannot judge, with the reason and without a command. Every
// such record stays.
func (s *survey) orphanCasks() []item {
	var items []item

	for _, c := range s.casks {
		if !c.read && !c.folderUnknown || len(c.apps) == 0 && !c.folderUnknown || s.cfg.Excludes(c.record) ||
			slices.ContainsFunc(c.apps, c.installed) {
			continue
		}

		it := item{
			path: c.record, label: s.shown(c.record), ruleID: orphansID, state: stateKept, stays: leftToBrew, cask: true,
		}

		if doubt := s.doubt(c); doubt != "" {
			it.unsure = true
			it.why = strings.ReplaceAll(caskUnsure, "{token}", c.token)
			it.hold = doubt
		} else {
			it.why = strings.ReplaceAll(caskGone, "{token}", c.token)
			it.hold = strings.ReplaceAll(caskClear, "{command}", c.command(true))

			if also := c.alsoDoes(); also != "" {
				it.hold = strings.NewReplacer("{command}", c.command(true), "{what}", also).Replace(caskClearMore)
			}

			it.hold += " " + caskAutoremove
		}

		items = append(items, it)
	}

	return items
}

// doubt is why broom cannot tell whether the application of a cask is
// installed (points 1 and 2 of orphanCasks), or nothing.
func (s *survey) doubt(c *cask) string {
	switch {
	case c.folderUnknown || c.certainty == homebrew.Unreadable:
		return caskOddCfg
	case c.certainty == homebrew.FromShell:
		return caskShell
	case slices.ContainsFunc(c.apps, func(path string) bool { return !lookable(s.env, path) }):
		return caskElsewise
	default:
		return ""
	}
}

// alsoDoes is what brew uninstall --cask --force does besides clearing
// the record of a cask whose application is gone: the parts the
// details name for a cask that is more than its application, and
// quitting or signalling the application. Nothing for a cask that is
// only its application.
func (c *cask) alsoDoes() string {
	also := slices.Clone(c.more)
	if c.stops {
		also = append(also, moreStops)
	}

	return strings.Join(also, ", ")
}

// lookable reports whether an application is in a folder broom lists
// applications in, so that it not being there means it is not
// installed there: /Applications or ~/Applications, or a plain folder
// inside them no deeper than the list goes, reached through real
// folders. A folder that is not there holds nothing; one reached
// through a link may lead to a volume that is not mounted.
func lookable(e env.Env, path string) bool {
	dir := filepath.Dir(path)

	for _, root := range applicationDirs(e) {
		if dir != root && !inside(dir, root) {
			continue
		}

		rel, _ := filepath.Rel(root, dir)

		names := strings.Split(rel, string(filepath.Separator))
		if rel == "." {
			names = nil
		}

		if len(names) > maxFolderDepth || slices.ContainsFunc(names, func(n string) bool {
			return strings.HasPrefix(n, ".") || !plainFolder(n)
		}) {
			return false
		}

		return realFolders(e.Root, dir)
	}

	return false
}

// realFolders reports whether no folder between base and dir is a
// link: each is a real folder, or is not there, and then neither is
// anything below it.
func realFolders(base, dir string) bool {
	rel, err := filepath.Rel(base, dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}

	path := base

	for comp := range strings.SplitSeq(rel, string(filepath.Separator)) {
		path = filepath.Join(path, comp)

		st, err := os.Lstat(path)

		switch {
		case errors.Is(err, fs.ErrNotExist):
			return true
		case err != nil || st.Mode()&fs.ModeSymlink != 0:
			return false
		case !st.IsDir():
			return true
		}
	}

	return true
}
