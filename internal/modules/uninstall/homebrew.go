package uninstall

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
	"github.com/adzpm/broom/internal/safedelete"
)

// Homebrew installs an application as a cask: it puts the bundle into
// the Applications folder and keeps its own record of the cask in
// <prefix>/Caskroom/<token>. Homebrew counts a cask as installed while
// that folder is a real folder (not a link) that holds
// .metadata/<version>/<timestamp>/Casks/<token>.json (or .internal.json,
// or .rb), the latest timestamp counting (Library/Homebrew/cask/
// caskroom.rb: Caskroom.paths, Caskroom.cask_installed_caskfile). What
// uninstalling it does is the definition kept there: the artifacts of
// the installed caskfile, or, where that has none, the
// uninstall_artifacts of .metadata/INSTALL_RECEIPT.json (cask_loader.rb:
// FromAPILoader#load, recover_from_installed_caskfile).
//
// broom reads those files and runs no brew command: brew is slow to
// start, and may update itself.

// Where Homebrew keeps what it knows of the casks it installed.
const (
	caskroomName = "Caskroom"
	metadataName = ".metadata"
	receiptName  = "INSTALL_RECEIPT.json"
	configName   = "config.json"
	// homebrewPrefixVar names Homebrew's prefix when it is installed
	// somewhere else.
	homebrewPrefixVar = "HOMEBREW_PREFIX"
	// maxCaskFile bounds how much of one file of Homebrew is read.
	maxCaskFile = 4 << 20
	// maxCasks bounds how many records of one Caskroom are read.
	maxCasks = 5000
)

// What else removing a cask does that broom does not do, as the
// details say it. A cask whose definition names any of it is more than
// its application.
const (
	moreCommands  = "command links and shell completions"
	moreInstaller = "what an installer or a script put on the system"
	moreServices  = "background items"
	moreOther     = "what its {stanza} stanza installed"
)

// stanzaApp is the stanza of a definition that puts an application
// into place.
const stanzaApp = "app"

// cask is an application Homebrew installed, as its record says.
type cask struct {
	// token names the cask: "zed".
	token string
	// prefix is where that Homebrew is installed: /opt/homebrew.
	prefix string
	// record is the folder of the cask in the Caskroom: Homebrew lists
	// the cask exactly while it is there.
	record string
	// version is the version the record was written for.
	version string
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
	// when more than one Homebrew has casks.
	brew string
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

// brewPrefixes are the folders Homebrew may be installed in: Apple
// silicon's, Intel's and, on the real machine, the one HOMEBREW_PREFIX
// names. A sandbox and a test never look at the real machine.
func brewPrefixes(e env.Env) []string {
	prefixes := []string{e.SysPath("opt", "homebrew"), e.SysPath("usr", "local")}

	if e.Sandboxed || e.Root != "/" {
		return prefixes
	}

	if p := os.Getenv(homebrewPrefixVar); filepath.IsAbs(p) && filepath.Clean(p) == p && !slices.Contains(prefixes, p) {
		prefixes = append(prefixes, p)
	}

	return prefixes
}

// readCasks reads the records of the casks in every Caskroom. It reads
// files and lists folders, and runs nothing.
func readCasks(e env.Env) []*cask {
	var casks []*cask

	for _, prefix := range brewPrefixes(e) {
		room := filepath.Join(prefix, caskroomName)

		base := e.Root
		if inside(room, e.Home) {
			base = e.Home
		}

		// A Caskroom that is a link, or is reached through one, is not
		// one broom knows the place of.
		if !realDir(base, room) {
			continue
		}

		entries, err := os.ReadDir(room)
		if err != nil {
			continue
		}

		for _, d := range entries[:min(len(entries), maxCasks)] {
			// Homebrew passes over a link in the Caskroom, and so does
			// broom: a record is a real folder.
			if strings.HasPrefix(d.Name(), ".") || !d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				continue
			}

			// A name that is not the shape of a token is no cask broom
			// knows how to name: its record is left alone, and the
			// command shown can hold nothing but a token.
			if !caskToken.MatchString(d.Name()) {
				continue
			}

			if c, ok := readCask(e, prefix, room, d.Name()); ok {
				casks = append(casks, c)
			}
		}
	}

	// With casks in more than one Homebrew, the command names the brew
	// of each.
	var prefixes []string

	for _, c := range casks {
		if !slices.Contains(prefixes, c.prefix) {
			prefixes = append(prefixes, c.prefix)
		}
	}

	for _, c := range casks {
		c.brew = "brew"
		if len(prefixes) > 1 {
			c.brew = shownPath(e, filepath.Join(c.prefix, "bin", "brew"))
		}
	}

	return casks
}

// caskToken is the shape of the token of a cask, as Homebrew writes
// them: lower-case letters, digits, and a few marks.
var caskToken = regexp.MustCompile(`^[a-z0-9][a-z0-9@._+-]{0,127}$`)

// readCask reads the record of one cask. It reports false for a folder
// Homebrew does not count as an installed cask.
func readCask(e env.Env, prefix, room, token string) (*cask, bool) {
	c := &cask{token: token, prefix: prefix, record: filepath.Join(room, token)}
	meta := filepath.Join(c.record, metadataName)

	caskfile, version := installedCaskfile(meta, token)
	if caskfile == "" {
		return nil, false
	}

	c.version = version
	c.stuck = !movable(c.record) || safedelete.Locked(c.record)

	artifacts, flights, read := definition(caskfile, filepath.Join(meta, receiptName))
	c.read = read

	if flights {
		c.more = append(c.more, moreInstaller)
	}

	appdir := appDir(e, filepath.Join(meta, configName))

	for _, artifact := range artifacts {
		for stanza, args := range artifact {
			c.take(e, appdir, stanza, args)
		}
	}

	if !c.read {
		c.apps = append(c.apps, stagedApps(c.record, version, e)...)
	}

	c.more = compactStrings(c.more)

	return c, true
}

// installedCaskfile finds the definition Homebrew installed the cask
// from, as Homebrew does: in the folder of the latest timestamp of any
// version, the first of <token>.json, <token>.internal.json and
// <token>.rb. It returns the version too.
func installedCaskfile(meta, token string) (string, string) {
	if !realDirOf(meta) {
		return "", ""
	}

	var latest, version string

	versions, _ := os.ReadDir(meta)
	for _, v := range versions {
		if !v.IsDir() || v.Type()&os.ModeSymlink != 0 || strings.HasPrefix(v.Name(), ".") {
			continue
		}

		stamps, _ := os.ReadDir(filepath.Join(meta, v.Name()))
		for _, s := range stamps {
			if s.IsDir() && s.Type()&os.ModeSymlink == 0 && !strings.HasPrefix(s.Name(), ".") &&
				s.Name() > filepath.Base(latest) {
				latest, version = filepath.Join(meta, v.Name(), s.Name()), v.Name()
			}
		}
	}

	if latest == "" {
		return "", ""
	}

	for _, ext := range []string{".json", ".internal.json", ".rb"} {
		path := filepath.Join(latest, "Casks", token+ext)
		if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() {
			return path, version
		}
	}

	return "", ""
}

// realDirOf reports whether a path is a directory itself, not a link.
func realDirOf(path string) bool {
	st, err := os.Lstat(path)

	return err == nil && st.IsDir()
}

// artifact is one stanza of a cask's definition: {"app": ["Zed.app"]}.
type artifact map[string]json.RawMessage

// definition reads what uninstalling the cask does: the artifacts of
// the installed caskfile when it has them, otherwise the
// uninstall_artifacts the receipt recorded. It also reports whether
// the receipt says the definition has blocks of Ruby that run on
// uninstall, and whether anything could be read at all. A definition
// in Ruby (.rb) is not read: broom does not run Ruby.
//
//nolint:nonamedreturns // three results of different meaning
func definition(caskfile, receipt string) (artifacts []artifact, flights, read bool) {
	var rec struct {
		Artifacts    []artifact `json:"uninstall_artifacts"`
		FlightBlocks bool       `json:"uninstall_flight_blocks"`
	}

	recRead := readJSON(receipt, &rec)
	flights = recRead && rec.FlightBlocks

	if strings.HasSuffix(caskfile, ".rb") {
		return nil, flights, false
	}

	var installed struct {
		Artifacts []artifact `json:"artifacts"`
	}

	if !readJSON(caskfile, &installed) {
		return nil, flights, false
	}

	if installed.Artifacts != nil {
		return installed.Artifacts, flights, true
	}

	if recRead && rec.Artifacts != nil {
		return rec.Artifacts, flights, true
	}

	return nil, flights, false
}

// readJSON decodes a regular file of Homebrew, within the limit. It
// reports false for anything else.
func readJSON(path string, v any) bool {
	data, err := plist.ReadRegular(path, maxCaskFile)
	if err != nil {
		return false
	}

	return json.Unmarshal(data, v) == nil
}

// appDir is where this Homebrew puts applications: the appdir of the
// cask's config.json, as given on the command line or by default;
// /Applications when it says nothing.
func appDir(e env.Env, config string) string {
	var cfg struct {
		Explicit struct {
			AppDir string `json:"appdir"`
		} `json:"explicit"`
		Default struct {
			AppDir string `json:"appdir"`
		} `json:"default"`
	}

	readJSON(config, &cfg)

	return realPath(e, cmp.Or(cfg.Explicit.AppDir, cfg.Default.AppDir, "/Applications"))
}

// realPath places a path Homebrew wrote below the root of the
// environment: a sandbox's Homebrew writes the paths of a Mac.
func realPath(e env.Env, path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return e.HomePath(filepath.FromSlash(rest))
	}

	path = filepath.Clean(path)
	if e.Root == "/" || path == e.Root || inside(path, e.Root) {
		return path
	}

	return e.SysPath(path)
}

// take files one stanza of the definition: the applications it puts
// into place, and what else it does on uninstall.
func (c *cask) take(e env.Env, appdir, stanza string, args json.RawMessage) {
	switch stanza {
	case stanzaApp:
		if app := appTarget(e, appdir, args); app != "" {
			c.apps = append(c.apps, app)
		} else {
			c.read = false // an application of a shape broom does not know
		}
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

// appTarget is where an app stanza puts its bundle: ["Zed.app"] goes
// into the application folder under its own name, ["Zed.app",
// {"target": "Zed Preview.app"}] under the target's.
func appTarget(e env.Env, appdir string, args json.RawMessage) string {
	var list []json.RawMessage
	if json.Unmarshal(args, &list) != nil || len(list) == 0 {
		return ""
	}

	var source string
	if json.Unmarshal(list[0], &source) != nil || source == "" {
		return ""
	}

	name := filepath.Base(source)

	for _, extra := range list[1:] {
		var opts struct {
			Target string `json:"target"`
		}

		if json.Unmarshal(extra, &opts) == nil && opts.Target != "" {
			name = opts.Target
		}
	}

	var path string

	switch {
	case strings.HasPrefix(name, "~/") || filepath.IsAbs(name):
		path = realPath(e, name)
	default:
		path = filepath.Join(appdir, name)
	}

	if !strings.EqualFold(filepath.Ext(path), appSuffix) || strings.Contains(name, "..") {
		return ""
	}

	return path
}

// unlinks reports whether steps of an installation remove a link when
// the cask is uninstalled.
func unlinks(args json.RawMessage) bool {
	var blocks []struct {
		Steps []struct {
			Type      string `json:"type"`
			Uninstall bool   `json:"uninstall"`
		} `json:"steps"`
	}

	if json.Unmarshal(args, &blocks) != nil {
		return true // not understood: assume it does
	}

	for _, b := range blocks {
		for _, s := range b.Steps {
			if s.Type == "symlink" && s.Uninstall {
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

// stagedApps names the bundles in the staged version of a record whose
// definition was not read: Homebrew leaves a link there to the
// application it moved into place. They say which application the
// cask is about; what else it did remains unknown.
func stagedApps(record, version string, e env.Env) []string {
	entries, err := os.ReadDir(filepath.Join(record, version))
	if err != nil {
		return nil
	}

	var apps []string

	for _, d := range entries {
		if !strings.EqualFold(filepath.Ext(d.Name()), appSuffix) {
			continue
		}

		for _, dir := range applicationDirs(e) {
			apps = append(apps, filepath.Join(dir, d.Name()))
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
// into place.
func attachCasks(apps []*app, casks []*cask) {
	for _, c := range casks {
		for _, path := range c.apps {
			for _, a := range apps {
				if !a.link && strings.EqualFold(a.path, path) && !slices.Contains(a.casks, c) {
					a.casks = append(a.casks, c)
				}
			}
		}
	}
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
	leftToBrew    = "left to Homebrew"
	recordLabel   = "Homebrew's record that the cask "
	recordInstall = " is installed."
)

// caskItem is the record of a cask that put an application into
// place. It goes with the application when that is all removing the
// cask takes; otherwise it stays, and the details say what Homebrew
// does that broom does not, and the command that does it.
func (s *survey) caskItem(a *app, c *cask) item {
	it := item{
		path: c.record, label: s.shown(c.record), why: recordLabel + c.token + recordInstall,
		ruleID: a.ruleID, home: a.path, owner: a.owner(),
	}

	// What stays is the record: the details say first how to remove the
	// cask completely, then why broom does not. The pane under the list
	// is a few lines high.
	leave := func(why string) {
		it.state, it.stays, it.why = stateKept, leftToBrew, ""
		it.hold = "The complete way is " + c.command(false) + "; once the application is gone, it needs --force. " + why
	}

	switch {
	case a.block == blockRunning:
		it.state, it.user, it.hold = stateInUse, a.running, a.reason
	case a.block == blockLocked || a.block == blockFlagged:
		it.state, it.stays, it.hold = stateKept, "the application stays", holdStays
	case !c.read:
		leave(caskUnread)
	case len(c.more) > 0:
		leave("broom does not remove what else the cask put in place: " + strings.Join(c.more, ", ") + ".")
	case len(a.casks) > 1:
		leave(caskTwice)
	case c.stuck:
		leave(caskStuck)
	default:
		it.why += " " + caskGoes
	}

	return it
}

// orphanCasks are the records of casks whose application is gone:
// Homebrew still lists them. They are shown with the command that
// clears them, and stay: what else such a cask put in place is
// Homebrew's to undo.
func (s *survey) orphanCasks() []item {
	var items []item

	for _, c := range s.casks {
		if !c.read || len(c.apps) == 0 || s.cfg.Excludes(c.record) ||
			slices.ContainsFunc(c.apps, exists) {
			continue
		}

		items = append(items, item{
			path: c.record, label: s.shown(c.record), ruleID: orphansID, state: stateKept, stays: leftToBrew, cask: true,
			why:  "Homebrew still lists the cask " + c.token + ", whose application is gone.",
			hold: c.command(true) + " clears the record; broom leaves it.",
		})
	}

	return items
}
