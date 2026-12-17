// Package homebrew reads what Homebrew keeps on disk about the casks it
// installed, and about the casks it could install: the records in its
// Caskroom, and the cask data of its local API cache and its taps. It
// reads files and lists folders; it runs no brew command, because brew
// may update itself when it starts, and it changes nothing. It is the
// one reader of the Caskroom: the uninstaller and the list of updates
// both take their records from Records.
//
// Everything here is a file nobody vouches for: only regular files are
// opened, never through a link, and never more than a limit of each.
// Where a file could be read more than one way, it is read the stricter
// way, as broom's two uses of it need: a definition broom is not sure
// of is one it did not read.
//
// What Homebrew reads to decide that a cask is installed (checked in its
// source, Library/Homebrew/cask/caskroom.rb: Caskroom.paths,
// Caskroom.cask_installed_caskfile): the folder <prefix>/Caskroom/<token>,
// a real folder and not a link, that holds
// .metadata/<version>/<timestamp>/Casks/<token>.json (or .internal.json,
// or .rb), the latest timestamp counting. What uninstalling does is the
// definition kept there: the artifacts of the installed caskfile, or,
// where that has none (Homebrew 7 writes {}), the uninstall_artifacts of
// .metadata/INSTALL_RECEIPT.json (cask_loader.rb: FromAPILoader#load,
// recover_from_installed_caskfile).
package homebrew

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
)

// Where Homebrew keeps what it knows of the casks it installed.
const (
	caskroomName = "Caskroom"
	metadataName = ".metadata"
	receiptName  = "INSTALL_RECEIPT.json"
	configName   = "config.json"
	appSuffix    = ".app"
	// prefixVar names Homebrew's prefix when it is installed somewhere
	// else.
	prefixVar = "HOMEBREW_PREFIX"
	// maxFile bounds how much of one small file of Homebrew is read.
	maxFile = 4 << 20
	// maxCasks bounds how many records of one Caskroom are read.
	maxCasks = 5000
	// maxVersionFolders bounds the folders looked at in a record: the
	// versions in its .metadata, the timestamps of one version, the
	// entries of the folder of the installed version.
	maxVersionFolders = 200
	// maxPrefix bounds the length of a prefix taken from the
	// environment.
	maxPrefix = 1024
)

// StanzaApp is the stanza of a definition that puts an application
// into place.
const StanzaApp = "app"

// token is the shape of the token of a cask, as Homebrew writes them:
// lower-case letters, digits, and a few marks. A name of another shape
// is no cask broom knows how to name, and a command broom prints can
// hold nothing but a token.
var token = regexp.MustCompile(`^[a-z0-9][a-z0-9@._+-]{0,127}$`)

// ValidToken reports whether a name has the shape of a cask's token.
func ValidToken(name string) bool { return token.MatchString(name) }

// safePath is the shape of a path broom puts into a command it prints:
// absolute, of letters, digits and . _ + @ - only.
var safePath = regexp.MustCompile(`^/[A-Za-z0-9._+@/-]+$`)

// SafePath reports whether a path may stand in a command the user is
// told to paste: an absolute path of letters, digits and . _ + @ -
// only. A space, a control character, a quote or shell syntax may not.
func SafePath(path string) bool { return safePath.MatchString(path) }

// Artifact is one stanza of a cask's definition: {"app": ["Zed.app"]}.
type Artifact map[string]json.RawMessage

// Record is what Homebrew keeps of one installed cask.
type Record struct {
	// Token names the cask: "zed".
	Token string
	// Prefix is where that Homebrew is installed: /opt/homebrew.
	Prefix string
	// FromEnv is set for a Homebrew that is not in one of the two
	// standard places: one only HOMEBREW_PREFIX names.
	FromEnv bool
	// Path is the folder of the cask in the Caskroom: Homebrew lists the
	// cask exactly while it is there.
	Path string
	// Version is the version Homebrew installed, as its record says.
	Version string
	// Caskfile is the definition the cask was installed from.
	Caskfile string
	// Artifacts are the stanzas of that definition: those of the
	// installed caskfile, or those the receipt recorded. Read tells
	// whether either could be read (see definition).
	Artifacts []Artifact
	Read      bool
	// FlightBlocks is set when the receipt says the definition has
	// blocks of Ruby that run on uninstall, or says it in a way broom
	// cannot read.
	FlightBlocks bool
	// AppDir is where this Homebrew put applications, below the root of
	// the environment.
	AppDir string
	// Staged are the names of the application bundles in the folder of
	// the installed version: Homebrew leaves a link there to each
	// application it moved into place.
	Staged []string
	// Tap is the tap the cask came from ("homebrew/cask"), TapFile the
	// file of its definition there as the receipt names it, and FromAPI
	// whether Homebrew loaded it from its API instead.
	Tap     string
	TapFile string
	FromAPI bool
}

// Command is the brew command of this record's Homebrew, followed by
// the arguments: "brew upgrade --cask zed". brew names it as found on
// PATH when one Homebrew has casks, and by its full path otherwise.
func (r *Record) Command(brew string, args ...string) string {
	return strings.Join(append([]string{cmp.Or(brew, "brew")}, args...), " ")
}

// Standard are the two places Homebrew is installed in: Apple
// silicon's and Intel's.
func Standard(e env.Env) []string {
	return []string{e.SysPath("opt", "homebrew"), e.SysPath("usr", "local")}
}

// Prefixes are the folders Homebrew may be installed in: Apple
// silicon's, Intel's and, on the real machine, the one HOMEBREW_PREFIX
// names, when it passes the check of envPrefix and is not one of the
// two standard folders under another spelling. A sandbox and a test
// never look at the real machine.
func Prefixes(e env.Env) []string {
	prefixes := Standard(e)

	if p, ok := envPrefix(e); ok && !slices.ContainsFunc(prefixes, func(std string) bool { return sameDir(std, p) }) {
		prefixes = append(prefixes, p)
	}

	return prefixes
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

	p := os.Getenv(prefixVar)

	return p, len(p) <= maxPrefix && SafePath(p) && filepath.Clean(p) == p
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

// Records reads the records of the casks in every Caskroom, in the
// order of Prefixes and by token. It reads files and lists folders, and
// runs nothing.
func Records(e env.Env) []*Record { return RecordsFrom(e, Prefixes(e)) }

// RecordsFrom reads the Caskrooms of the given prefixes; the same
// Caskroom under another spelling is read once. A record under a prefix
// that is not one of the two standard ones is marked FromEnv.
func RecordsFrom(e env.Env, prefixes []string) []*Record {
	var (
		records []*Record
		read    []string
	)

	standard := Standard(e)

	for _, prefix := range prefixes {
		if slices.ContainsFunc(read, func(done string) bool {
			return sameDir(filepath.Join(done, caskroomName), filepath.Join(prefix, caskroomName))
		}) {
			continue
		}

		read = append(read, prefix)

		for _, r := range readRoom(e, prefix) {
			r.FromEnv = !slices.Contains(standard, prefix)
			records = append(records, r)
		}
	}

	return records
}

// readRoom reads the Caskroom of one prefix.
func readRoom(e env.Env, prefix string) []*Record {
	room := filepath.Join(prefix, caskroomName)

	base := e.Root
	if Inside(room, e.Home) {
		base = e.Home
	}

	// A Caskroom that is a link, or is reached through one, is not
	// one broom knows the place of.
	if !RealDir(base, room) {
		return nil
	}

	entries, err := os.ReadDir(room)
	if err != nil {
		return nil
	}

	var records []*Record

	for _, d := range entries[:min(len(entries), maxCasks)] {
		// Homebrew passes over a link in the Caskroom, and so does
		// broom: a record is a real folder. A name that is not the
		// shape of a token is no cask broom knows how to name: its
		// record is left alone, and a command shown can hold nothing
		// but a token.
		if strings.HasPrefix(d.Name(), ".") || !d.IsDir() || d.Type()&os.ModeSymlink != 0 ||
			!ValidToken(d.Name()) {
			continue
		}

		if r, ok := readRecord(e, prefix, room, d.Name()); ok {
			records = append(records, r)
		}
	}

	return records
}

// readRecord reads the record of one cask. It reports false for a
// folder Homebrew does not count as an installed cask.
func readRecord(e env.Env, prefix, room, name string) (*Record, bool) {
	r := &Record{Token: name, Prefix: prefix, Path: filepath.Join(room, name)}
	meta := filepath.Join(r.Path, metadataName)

	caskfile, version, whole := installedCaskfile(meta, name)
	if caskfile == "" {
		return nil, false
	}

	r.Caskfile, r.Version = caskfile, version

	rec := readReceipt(filepath.Join(meta, receiptName))
	r.FlightBlocks = rec.flights

	if rec.sound {
		r.Tap, r.TapFile, r.FromAPI = rec.tap, rec.tapFile, rec.fromAPI
	}

	// With more versions or timestamps than broom looks at, the latest
	// may be one it did not see: the definition is not read.
	if whole {
		r.Artifacts, r.Read = definition(r.Caskfile, rec)
	}

	r.AppDir = appDir(e, filepath.Join(meta, configName))
	r.Staged = staged(filepath.Join(r.Path, r.Version))

	// What is shown of a record is made printable here, where it comes
	// in: the name of a folder may hold any character.
	r.Version, r.Tap = Printable(r.Version), Printable(r.Tap)

	return r, true
}

// installedCaskfile finds the definition Homebrew installed the cask
// from, as Homebrew does: in the folder of the latest timestamp of any
// version, the first of <token>.json, <token>.internal.json and
// <token>.rb. It returns the version too, and whether every version and
// timestamp was looked at.
func installedCaskfile(meta, name string) (string, string, bool) {
	if !realDirOf(meta) {
		return "", "", false
	}

	var latest, version string

	versions, whole := folders(meta)
	for _, v := range versions {
		stamps, all := folders(filepath.Join(meta, v))
		whole = whole && all

		for _, s := range stamps {
			if s > filepath.Base(latest) {
				latest, version = filepath.Join(meta, v, s), v
			}
		}
	}

	if latest == "" {
		return "", "", false
	}

	for _, ext := range []string{".json", ".internal.json", ".rb"} {
		path := filepath.Join(latest, "Casks", name+ext)
		if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() {
			return path, version, whole
		}
	}

	return "", "", false
}

// folders names the real folders in a folder of a record, not the
// hidden ones and not links, up to the bound. It reports false when
// there are more.
func folders(dir string) ([]string, bool) {
	entries, _ := os.ReadDir(dir)

	var names []string

	for _, d := range entries {
		if !d.IsDir() || d.Type()&os.ModeSymlink != 0 || strings.HasPrefix(d.Name(), ".") {
			continue
		}

		if len(names) == maxVersionFolders {
			return names, false
		}

		names = append(names, d.Name())
	}

	return names, true
}

// receipt is what broom reads of INSTALL_RECEIPT.json.
type receipt struct {
	// read is set when the receipt is a JSON object; sound when every
	// field broom reads of it has the type Homebrew writes.
	read, sound bool
	// artifacts are its uninstall_artifacts; artifactsOK is false when
	// they are there and are not a list of stanzas.
	artifacts   []Artifact
	artifactsOK bool
	// flights is set when it says the definition has flight blocks, or
	// says it in a way broom cannot read.
	flights bool
	// tap, tapFile and fromAPI say where the definition came from.
	tap, tapFile string
	fromAPI      bool
}

// readReceipt reads the receipt of a cask, with its keys exactly as
// Homebrew writes them.
func readReceipt(path string) receipt {
	object, ok := readObject(path)
	if !ok {
		return receipt{artifactsOK: true}
	}

	var (
		rec            = receipt{read: true}
		source         map[string]json.RawMessage
		api, internals bool
	)

	rec.artifactsOK = decodes(object["uninstall_artifacts"], &rec.artifacts)
	flightsOK := decodes(object["uninstall_flight_blocks"], new(bool))
	rec.flights = !flightsOK || isTrue(object["uninstall_flight_blocks"]) || !rec.artifactsOK

	rec.sound = rec.artifactsOK && flightsOK &&
		decodes(object["loaded_from_api"], &api) && decodes(object["loaded_from_internal_api"], &internals) &&
		decodes(object["source"], &source) &&
		decodes(source["tap"], &rec.tap) && decodes(source["path"], &rec.tapFile)
	rec.fromAPI = api || internals

	return rec
}

// definition reads what uninstalling the cask does: the artifacts of
// the installed caskfile when it has them, otherwise the
// uninstall_artifacts of a sound receipt. It reports whether anything
// could be read at all.
//
// Keys are read exactly as Homebrew reads them: "artifacts", not
// "Artifacts". A definition in Ruby (.rb) is not read: broom does not
// run Ruby. Nor is one whose receipt holds uninstall_artifacts broom
// cannot read, nor one whose variations (what differs on another macOS
// or processor, which Homebrew lays over the top level before it
// uninstalls: Homebrew::API.merge_variations) change the artifacts:
// which of them holds on this Mac is Homebrew's to work out.
func definition(caskfile string, rec receipt) ([]Artifact, bool) {
	if !rec.artifactsOK || strings.HasSuffix(caskfile, ".rb") {
		return nil, false
	}

	installed, ok := readObject(caskfile)
	if !ok || variesInArtifacts(installed["variations"]) || variesInArtifacts(installed["language_variations"]) {
		return nil, false
	}

	if raw, has := installed["artifacts"]; has && string(raw) != "null" {
		var artifacts []Artifact
		if !decodes(raw, &artifacts) {
			return nil, false
		}

		return artifacts, true
	}

	if rec.sound && rec.artifacts != nil {
		return rec.artifacts, true
	}

	return nil, false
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

	return RealPath(e, cmp.Or(appdir("explicit"), appdir("default"), "/Applications"))
}

// staged names the application bundles in the folder of the installed
// version.
func staged(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var names []string

	for _, d := range entries[:min(len(entries), maxVersionFolders)] {
		if strings.EqualFold(filepath.Ext(d.Name()), appSuffix) {
			names = append(names, d.Name())
		}
	}

	return names
}

// Apps are the application bundles the definition puts into place,
// absolute and below the root of the environment. It reports false
// when the definition was not read, or has an app stanza of a shape
// broom does not know: the applications are then not all known.
func (r *Record) Apps(e env.Env) ([]string, bool) {
	if !r.Read {
		return nil, false
	}

	var apps []string

	known := true

	for _, artifact := range r.Artifacts {
		args, ok := artifact[StanzaApp]
		if !ok {
			continue
		}

		if app := appTarget(e, r.AppDir, args); app != "" {
			apps = append(apps, app)
		} else {
			known = false
		}
	}

	return apps, known
}

// appTarget is where an app stanza puts its bundle: ["Zed.app"] goes
// into the application folder under its own name, ["Zed.app",
// {"target": "Zed Preview.app"}] under the target's. Anything else in
// the stanza, a target that is not a name, a name that does not end in
// .app or holds two dots in a row, or a path through "..", and the
// stanza is of a shape broom does not know.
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
		path = RealPath(e, name)
	default:
		path = filepath.Join(appdir, name)
	}

	if !strings.EqualFold(filepath.Ext(path), appSuffix) || strings.Contains(name, "..") ||
		slices.Contains(strings.Split(source, "/"), "..") {
		return ""
	}

	return path
}

// readObject reads a regular file of Homebrew, within the limit, as a
// JSON object whose keys are taken as they are written.
func readObject(path string) (map[string]json.RawMessage, bool) {
	data, err := plist.ReadRegular(path, maxFile)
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

// textOf is the string a value holds, or nothing.
func textOf(raw json.RawMessage) string {
	var str string
	if json.Unmarshal(raw, &str) != nil {
		return ""
	}

	return str
}

// Printable is a text from Homebrew's files as broom keeps it: every
// character that does not print (controls, escape sequences, line
// breaks, marks that turn the text) becomes a space, and invalid UTF-8
// too.
func Printable(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}

		return r
	}, strings.ToValidUTF8(s, " ")))
}

// RealPath places a path Homebrew wrote below the root of the
// environment: a sandbox's Homebrew writes the paths of a Mac.
func RealPath(e env.Env, path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return e.HomePath(filepath.FromSlash(rest))
	}

	path = filepath.Clean(path)
	if e.Root == "/" || path == e.Root || Inside(path, e.Root) {
		return path
	}

	return e.SysPath(path)
}

// RealDir reports whether dir, below base, is a directory and no
// component between base and dir is a symbolic link.
func RealDir(base, dir string) bool {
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

// realDirOf reports whether a path is a directory itself, not a link.
func realDirOf(path string) bool {
	st, err := os.Lstat(path)

	return err == nil && st.IsDir()
}

// Inside reports whether path lies strictly below dir.
func Inside(path, dir string) bool {
	return strings.HasPrefix(path, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}
