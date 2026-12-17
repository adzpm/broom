package uninstall

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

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

	if p, ok := envPrefix(e); ok && !slices.ContainsFunc(prefixes, func(std string) bool { return sameDir(std, p) }) {
		prefixes = append(prefixes, p)
	}

	return prefixes
}

// sameDir reports whether two paths are the same folder: spelled alike,
// or the same folder on disk under another spelling (/opt/Homebrew on
// a volume that does not tell letter cases apart).
func sameDir(a, b string) bool {
	if a == b {
		return true
	}

	x, err := os.Stat(a)
	if err != nil {
		return false
	}

	y, err := os.Stat(b)

	return err == nil && os.SameFile(x, y)
}

// envPrefix is the prefix HOMEBREW_PREFIX names, on the real machine,
// when it passes a strict check: an absolute, clean path of letters,
// digits and . _ + @ - only. Anything else (a space, a control
// character, a quote, shell syntax) and the variable is not used: the
// path ends up in a command the user is told to paste.
func envPrefix(e env.Env) (string, bool) {
	if e.Sandboxed || e.Root != "/" {
		return "", false
	}

	p := os.Getenv(homebrewPrefixVar)

	return p, len(p) <= maxPrefix && safePrefix.MatchString(p) && filepath.Clean(p) == p
}

// safePrefix is the shape of a prefix broom takes from the environment.
var safePrefix = regexp.MustCompile(`^/[A-Za-z0-9._+@/-]+$`)

// maxPrefix bounds the length of a prefix taken from the environment.
const maxPrefix = 1024

// readCasks reads the records of the casks in every Caskroom. It reads
// files and lists folders, and runs nothing.
func readCasks(e env.Env) []*cask { return readCasksFrom(e, brewPrefixes(e)) }

// readRoom reads the Caskroom of one prefix.
func readRoom(e env.Env, prefix string) []*cask {
	room := filepath.Join(prefix, caskroomName)

	base := e.Root
	if inside(room, e.Home) {
		base = e.Home
	}

	// A Caskroom that is a link, or is reached through one, is not
	// one broom knows the place of.
	if !realDir(base, room) {
		return nil
	}

	entries, err := os.ReadDir(room)
	if err != nil {
		return nil
	}

	casks := make([]*cask, 0, min(len(entries), maxCasks))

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

	return casks
}

// readCasksFrom reads the Caskrooms of the given prefixes. A record
// under a prefix that is not one of the two standard ones is marked as
// coming from the environment.
func readCasksFrom(e env.Env, prefixes []string) []*cask {
	rooms := make([][]*cask, 0, len(prefixes))
	read := make([]string, 0, len(prefixes))

	for _, prefix := range prefixes {
		// The same Caskroom under another spelling is read once.
		if slices.ContainsFunc(read, func(done string) bool {
			return sameDir(filepath.Join(done, caskroomName), filepath.Join(prefix, caskroomName))
		}) {
			continue
		}

		read = append(read, prefix)
		rooms = append(rooms, readRoom(e, prefix))
	}

	casks := slices.Concat(rooms...)

	// With casks in more than one Homebrew, the command names the brew
	// of each.
	var withCasks []string

	for _, c := range casks {
		if !slices.Contains(withCasks, c.prefix) {
			withCasks = append(withCasks, c.prefix)
		}
	}

	standard := []string{e.SysPath("opt", "homebrew"), e.SysPath("usr", "local")}

	for _, c := range casks {
		c.fromEnv = !slices.Contains(standard, c.prefix)

		// Every part of the command is checked: the path of brew, in a
		// sandbox as on the real machine (safePrefix), and the token
		// (caskToken). A path that fails is not printed: plain brew is.
		c.brew = "brew"
		if brew := filepath.Join(c.prefix, "bin", "brew"); (len(withCasks) > 1 || c.fromEnv) && safePrefix.MatchString(brew) {
			c.brew = brew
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
// uninstall, and whether anything could be read at all.
//
// Keys are read exactly as Homebrew reads them: "artifacts", not
// "Artifacts". A definition in Ruby (.rb) is not read: broom does not
// run Ruby. Nor is one whose variations (what differs on another
// macOS or processor, which Homebrew lays over the top level before it
// uninstalls: Homebrew::API.merge_variations) change the artifacts:
// which of them holds on this Mac is Homebrew's to work out.
//
//nolint:nonamedreturns // three results of different meaning
func definition(caskfile, receipt string) (artifacts []artifact, flights, read bool) {
	rec, recRead := readObject(receipt)

	var recArtifacts []artifact

	if recRead {
		flights = !decodes(rec["uninstall_flight_blocks"], new(bool)) || isTrue(rec["uninstall_flight_blocks"])
		if raw, ok := rec["uninstall_artifacts"]; ok && !decodes(raw, &recArtifacts) {
			return nil, true, false
		}
	}

	if strings.HasSuffix(caskfile, ".rb") {
		return nil, flights, false
	}

	installed, ok := readObject(caskfile)
	if !ok || variesInArtifacts(installed["variations"]) || variesInArtifacts(installed["language_variations"]) {
		return nil, flights, false
	}

	if raw, has := installed["artifacts"]; has && string(raw) != "null" {
		if !decodes(raw, &artifacts) {
			return nil, flights, false
		}

		return artifacts, flights, true
	}

	if recArtifacts != nil {
		return recArtifacts, flights, true
	}

	return nil, flights, false
}

// variesInArtifacts reports whether variations of a definition change
// what broom reads of it: their artifacts. Homebrew lays two kinds over
// the top level before it uninstalls, those of a platform
// ("variations") and those of a language ("language_variations",
// CaskStructGenerator.generate_cask_struct_hash and CaskStruct#localise),
// and either may sit inside the other. An "artifacts" key anywhere below
// them counts; variations of the download (url, sha256, version) do
// not. Variations broom cannot read are taken to change everything.
func variesInArtifacts(raw json.RawMessage) bool {
	if raw == nil || string(raw) == "null" {
		return false
	}

	var tree any
	if json.Unmarshal(raw, &tree) != nil {
		return true
	}

	switch tree.(type) {
	case map[string]any, []any: // the variations of a platform, of a language
		return hasKey(tree, "artifacts")
	default:
		return true
	}
}

// hasKey reports whether an object anywhere in a decoded JSON value has
// the key.
func hasKey(v any, key string) bool {
	switch v := v.(type) {
	case map[string]any:
		if _, ok := v[key]; ok {
			return true
		}

		for _, inner := range v {
			if hasKey(inner, key) {
				return true
			}
		}
	case []any:
		for _, inner := range v {
			if hasKey(inner, key) {
				return true
			}
		}
	}

	return false
}

// readObject reads a regular file of Homebrew, within the limit, as a
// JSON object whose keys are taken as they are written.
func readObject(path string) (map[string]json.RawMessage, bool) {
	data, err := plist.ReadRegular(path, maxCaskFile)
	if err != nil {
		return nil, false
	}

	var object map[string]json.RawMessage

	return object, json.Unmarshal(data, &object) == nil && object != nil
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

// text is the string a value holds, or nothing.
func textOf(raw json.RawMessage) string {
	var str string
	if json.Unmarshal(raw, &str) != nil {
		return ""
	}

	return str
}

// appDir is where this Homebrew puts applications: the appdir of the
// cask's config.json, as given on the command line or by default;
// /Applications when it says nothing.
func appDir(e env.Env, config string) string {
	cfg, _ := readObject(config)

	appdir := func(section string) string {
		var values map[string]json.RawMessage
		if json.Unmarshal(cfg[section], &values) != nil {
			return ""
		}

		return textOf(values["appdir"])
	}

	return realPath(e, cmp.Or(appdir("explicit"), appdir("default"), "/Applications"))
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
		var opts map[string]json.RawMessage
		if json.Unmarshal(extra, &opts) != nil {
			return ""
		}

		if target, ok := opts["target"]; ok {
			name = textOf(target)
			if name == "" {
				return ""
			}
		}
	}

	var path string

	switch {
	case strings.HasPrefix(name, "~/") || filepath.IsAbs(name):
		path = realPath(e, name)
	default:
		path = filepath.Join(appdir, name)
	}

	if !strings.EqualFold(filepath.Ext(path), appSuffix) || slices.Contains(strings.Split(source+"/"+name, "/"), "..") {
		return ""
	}

	return path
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
				if !a.link && samePath(a.path, path) && !slices.Contains(a.casks, c) {
					a.casks = append(a.casks, c)
				}
			}
		}
	}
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
	case slices.ContainsFunc(c.apps, func(other string) bool { return !samePath(other, a.path) && exists(other) }):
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
	it.hold = "The complete way is " + c.command(false) + "; once the application is gone, it needs --force. " + why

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

// installedApp reports whether an application of a cask is there:
// on disk, or in the list under another spelling.
func (s *survey) installedApp(path string) bool {
	return exists(path) || slices.ContainsFunc(s.apps, func(a *app) bool { return samePath(a.path, path) })
}

// orphanCasks are the records of casks whose application is gone:
// Homebrew still lists them. They are shown with the command that
// clears them, and stay: what else such a cask put in place is
// Homebrew's to undo.
func (s *survey) orphanCasks() []item {
	var items []item

	for _, c := range s.casks {
		if !c.read || len(c.apps) == 0 || s.cfg.Excludes(c.record) || slices.ContainsFunc(c.apps, s.installedApp) {
			continue
		}

		items = append(items, item{
			path: c.record, label: s.shown(c.record), ruleID: orphansID, state: stateKept, stays: leftToBrew, cask: true,
			why:  "Homebrew still lists the cask " + c.token + "; its application is gone.",
			hold: c.command(true) + " clears the record.",
		})
	}

	return items
}
