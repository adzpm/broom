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
// A record says what was read of it and, apart, what makes it uncertain
// (variations that change the artifacts, a receipt whose artifacts are
// broken, an app stanza of a shape broom does not fully know): whether
// a record may be moved is the uninstaller's to decide, which
// application a cask belongs to is enough for the list of updates.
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
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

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
	// Varies is set when the variations of the definition (another
	// macOS, processor or language) change its artifacts: which of them
	// hold on this Mac is Homebrew's to work out.
	Varies bool
	// BrokenReceipt is set when the receipt holds uninstall_artifacts
	// that are not a list of stanzas.
	BrokenReceipt bool
	// FlightBlocks is set when the receipt says the definition has
	// blocks of Ruby that run on uninstall, or says it in a way broom
	// cannot read.
	FlightBlocks bool
	// AppDir is where this Homebrew put the cask's applications, below
	// the root of the environment, as its config.json says (appDir);
	// empty when that names it in a way broom does not take, and then
	// no app stanza that goes into it is placed. Certainty says whether
	// that is where Homebrew looks for them for certain.
	AppDir    string
	Certainty Certainty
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

	r.Caskfile, r.Version = installedCaskfile(meta, name)
	if r.Caskfile == "" {
		return nil, false
	}

	rec := readReceipt(filepath.Join(meta, receiptName))
	r.FlightBlocks, r.BrokenReceipt = rec.flights, !rec.artifactsOK
	r.Tap, r.TapFile, r.FromAPI = rec.tap, rec.tapFile, rec.fromAPI

	r.Artifacts, r.Read, r.Varies = definition(r.Caskfile, rec)
	r.AppDir, r.Certainty = appDir(e, filepath.Join(meta, configName))
	r.Staged = staged(filepath.Join(r.Path, r.Version))

	// What is shown of a record is made printable here, where it comes
	// in: the name of a folder may hold any character.
	r.Version, r.Tap = Printable(r.Version), Printable(r.Tap)

	return r, true
}

// installedCaskfile finds the definition Homebrew installed the cask
// from, as Homebrew does: in the folder of the latest timestamp of any
// version, the first of <token>.json, <token>.internal.json and
// <token>.rb. It returns the version too.
func installedCaskfile(meta, name string) (string, string) {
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
		path := filepath.Join(latest, "Casks", name+ext)
		if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() {
			return path, version
		}
	}

	return "", ""
}

// receipt is what broom reads of INSTALL_RECEIPT.json. Each part is
// taken when it has the type Homebrew writes, and left out otherwise.
type receipt struct {
	// artifacts are its uninstall_artifacts; artifactsOK is false when
	// they are there and are not a list of stanzas.
	artifacts   []Artifact
	artifactsOK bool
	// flights is set when it says the definition has flight blocks, or
	// says it in a way broom cannot read, or its artifacts are broken.
	flights bool
	// tap, tapFile and fromAPI say where the definition came from.
	tap, tapFile string
	fromAPI      bool
}

// readReceipt reads the receipt of a cask, with its keys exactly as
// Homebrew writes them. A receipt that is not a JSON object, or is over
// the limit, is not read at all.
func readReceipt(path string) receipt {
	object, ok := readObject(path)
	if !ok {
		return receipt{artifactsOK: true}
	}

	var (
		rec            receipt
		source         map[string]json.RawMessage
		api, internals bool
		tap, tapFile   string
	)

	rec.artifactsOK = decodes(object["uninstall_artifacts"], &rec.artifacts)
	if !rec.artifactsOK {
		rec.artifacts = nil
	}

	rec.flights = !decodes(object["uninstall_flight_blocks"], new(bool)) || isTrue(object["uninstall_flight_blocks"]) ||
		!rec.artifactsOK

	if decodes(object["source"], &source) {
		if decodes(source["tap"], &tap) {
			rec.tap = tap
		}

		if decodes(source["path"], &tapFile) {
			rec.tapFile = tapFile
		}
	}

	rec.fromAPI = (decodes(object["loaded_from_api"], &api) && api) ||
		(decodes(object["loaded_from_internal_api"], &internals) && internals)

	return rec
}

// definition reads what uninstalling the cask does: the artifacts of
// the installed caskfile when it has them, otherwise the
// uninstall_artifacts of the receipt. It reports whether anything could
// be read, and whether the variations of the caskfile change its
// artifacts.
//
// Keys are read exactly as Homebrew reads them: "artifacts", not
// "Artifacts". A definition in Ruby (.rb) is not read: broom does not
// run Ruby. Nor is a caskfile that is not a JSON object. Variations are
// what differs on another macOS, processor or language, which Homebrew
// lays over the top level before it uninstalls
// (Homebrew::API.merge_variations); the top level is read all the same.
func definition(caskfile string, rec receipt) ([]Artifact, bool, bool) {
	if strings.HasSuffix(caskfile, ".rb") {
		return nil, false, false
	}

	installed, ok := readObject(caskfile)
	if !ok {
		return nil, false, false
	}

	varies := variesInArtifacts(installed["variations"]) || variesInArtifacts(installed["language_variations"])

	if raw, has := installed["artifacts"]; has && string(raw) != "null" {
		var artifacts []Artifact
		if !decodes(raw, &artifacts) {
			return nil, false, varies
		}

		return artifacts, true, varies
	}

	if rec.artifacts != nil {
		return rec.artifacts, true, varies
	}

	return nil, false, varies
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

// What Homebrew keeps in config.json about where a cask's artifacts
// went, read as Homebrew reads it (Library/Homebrew/cask/config.rb:
// Config.from_json and the method of each folder, DEFAULT_DIRS; and
// cask/cask.rb: config_path, which Homebrew reads through a link as
// well): a folder is the one of "explicit" (a flag of brew install
// --cask), otherwise of "env" (HOMEBREW_CASK_OPTS, as it was when the
// cask was installed), otherwise of "default", otherwise Homebrew's own
// default; a key is spelled as Homebrew spells it, and a "~" at the
// start is the home folder (Pathname#expand_path). broom places one
// kind of artifact, app, whose folder is appdir
// (cask/artifact/relocated.rb: resolve_target, with the folder named
// after the stanza).
const (
	keyAppDir     = "appdir"
	defaultAppDir = "/Applications"
	// maxDir bounds the length of a folder taken from config.json.
	maxDir = 1024
	// maxNesting is how deep Homebrew's JSON parser goes before it
	// fails (JSON.parse, max_nesting).
	maxNesting = 100
)

// The sections of config.json.
const (
	sectionExplicit = "explicit"
	sectionEnv      = "env"
	sectionDefault  = "default"
)

// configSections are the sections of config.json, in the order
// Homebrew looks a folder up in them; withoutEnv is the order broom
// read them in before, when it is not certain.
var (
	configSections = []string{sectionExplicit, sectionEnv, sectionDefault}
	withoutEnv     = []string{sectionExplicit, sectionDefault}
)

// dirKeys are the keys of Homebrew's folders (Cask::Config::DEFAULT_DIRS):
// a list as the value of any of them makes Homebrew fail to load the
// cask (Config.canonicalize).
var dirKeys = []string{
	"appdir", "appimagedir", "keyboard_layoutdir", "colorpickerdir", "prefpanedir", "qlplugindir",
	"mdimporterdir", "dictionarydir", "fontdir", "servicedir", "input_methoddir", "internet_plugindir",
	"audio_unit_plugindir", "vst_plugindir", "vst3_plugindir", "screen_saverdir",
}

// Certainty says how sure broom is of where Homebrew looks for a cask's
// application.
type Certainty int

const (
	// Certain is a config.json read exactly as Homebrew reads it.
	Certain Certainty = iota
	// FromShell is no config.json, or one whose "env" is null: Homebrew
	// then takes HOMEBREW_CASK_OPTS from the shell brew runs in, which
	// broom cannot see.
	FromShell
	// Unreadable is a config.json broom cannot read the way Homebrew
	// does, or one Homebrew fails to load the cask with: not a regular
	// file, over the limit, not JSON broom and Homebrew both parse alike
	// (duplicate keys, invalid UTF-8, an escaped half of a surrogate
	// pair, too deep), or a section of a type Homebrew does not take.
	Unreadable
)

// appDir is where this Homebrew put the applications of the cask, below
// the root of the environment, and how sure broom is of it. It is empty
// when the section that decides names the folder in a way broom does
// not take (folderOf). When broom is not certain, it is the folder as
// broom read it before: "explicit", then "default", then /Applications,
// without "env"; the uninstaller then never calls the application gone.
func appDir(e env.Env, path string) (string, Certainty) {
	sections, certainty := readConfig(path)

	order := configSections
	if certainty != Certain {
		order = withoutEnv
	}

	for _, name := range order {
		if raw, has := sections[name][keyAppDir]; has {
			dir, _ := folderOf(e, raw)

			return dir, certainty
		}
	}

	return RealPath(e, defaultAppDir), certainty
}

// readConfig reads the sections of config.json as Homebrew's
// Config.from_json takes them: a section that is absent, and "explicit"
// that is null or an empty list, and "env" that is an empty list, are
// empty; "default" that is null is Homebrew's defaults alone. It also
// says how sure that reading is (Certainty); the sections that are
// objects are given even when it is not sure.
func readConfig(path string) (map[string]map[string]json.RawMessage, Certainty) {
	data, err := plist.ReadFollowing(path, maxFile)
	if errors.Is(err, fs.ErrNotExist) {
		// Homebrew asks config_path.exist?, which a link to nothing
		// fails as well.
		return nil, FromShell
	}

	var top map[string]json.RawMessage
	if err != nil || !sameInRuby(data) || json.Unmarshal(data, &top) != nil || top == nil {
		return nil, Unreadable
	}

	sections := make(map[string]map[string]json.RawMessage, len(configSections))
	certainty := Certain

	for _, name := range configSections {
		raw, has := top[name]
		if !has {
			continue
		}

		values, sure := section(name, raw)
		if values != nil {
			sections[name] = values
		}

		// With "env" null, Homebrew reads the shell's HOMEBREW_CASK_OPTS,
		// but an appdir of "explicit" still decides.
		if _, decided := sections[sectionExplicit][keyAppDir]; sure == FromShell && decided {
			sure = Certain
		}

		certainty = max(certainty, sure)
	}

	if !expandable(sections) {
		certainty = Unreadable
	}

	return sections, certainty
}

// expandable reports whether Homebrew can expand every folder of the
// sections (Config.canonicalize: Pathname#expand_path fails on a NUL,
// and on "~name" for a user who does not exist, which broom cannot
// tell, so every "~name" counts). The appdir that decides is left to
// folderOf, which does not take such a folder: the record is then one
// broom cannot judge anyway.
func expandable(sections map[string]map[string]json.RawMessage) bool {
	deciding := ""

	for _, name := range configSections {
		if _, has := sections[name][keyAppDir]; has {
			deciding = name

			break
		}
	}

	for _, name := range configSections {
		for _, key := range dirKeys {
			var dir string
			if (name == deciding && key == keyAppDir) || json.Unmarshal(sections[name][key], &dir) != nil {
				continue
			}

			if strings.ContainsRune(dir, 0) || strings.HasPrefix(dir, "~") && dir != "~" && !strings.HasPrefix(dir, "~/") {
				return false
			}
		}
	}

	return true
}

// section is one section of config.json as Homebrew takes it, and how
// sure broom is of that: an object, whose folders are no lists
// (Config.canonicalize fails on one); "explicit" null or an empty
// list, and "env" an empty list, which are empty; "default" null,
// which is Homebrew's defaults alone; "env" null, for which Homebrew
// reads its own environment. Anything else fails Config.from_json.
func section(name string, raw json.RawMessage) (map[string]json.RawMessage, Certainty) {
	var (
		values map[string]json.RawMessage
		list   []json.RawMessage
	)

	if json.Unmarshal(raw, &values) == nil && values != nil {
		for _, key := range dirKeys {
			if strings.HasPrefix(string(values[key]), "[") {
				return values, Unreadable
			}
		}

		return values, Certain
	}

	empty := json.Unmarshal(raw, &list) == nil && list != nil && len(list) == 0

	switch {
	case string(raw) == jsonNull && name == sectionEnv:
		return nil, FromShell
	case string(raw) == jsonNull, empty && name != sectionDefault:
		return nil, Certain
	default:
		return nil, Unreadable
	}
}

// jsonNull is null in JSON, as a value of an object holds it.
const jsonNull = "null"

// surrogate is an escaped half of a surrogate pair, which Homebrew's
// parser refuses and Go's replaces.
var surrogate = regexp.MustCompile(`\\u[dD][89a-fA-F][0-9a-fA-F]{2}`)

// sameInRuby reports whether Homebrew's JSON parser reads a text that
// Go's reads the same way: it is valid UTF-8 (Ruby keeps invalid bytes,
// Go replaces them), escapes no half of a surrogate pair, repeats no
// key in an object, and is not nested deeper than Ruby goes (each of
// which makes Ruby fail). A text Go cannot parse is Unmarshal's to
// refuse.
func sameInRuby(data []byte) bool {
	if !utf8.Valid(data) || surrogate.Match(data) {
		return false
	}

	ok, err := plainValue(json.NewDecoder(bytes.NewReader(data)), 0)

	return ok || err != nil
}

// plainValue reads one value and reports whether it, and everything in
// it, repeats no key and is nested no deeper than maxNesting.
func plainValue(dec *json.Decoder, depth int) (bool, error) {
	tok, err := dec.Token()
	if err != nil {
		return false, err
	}

	delim, ok := tok.(json.Delim)
	if !ok {
		return true, nil
	}

	if depth >= maxNesting {
		return false, nil
	}

	keys := make(map[string]bool)

	for dec.More() {
		if delim == '{' {
			tok, err := dec.Token()
			if err != nil {
				return false, err
			}

			key, _ := tok.(string)
			if keys[key] {
				return false, nil
			}

			keys[key] = true
		}

		if ok, err := plainValue(dec, depth+1); !ok || err != nil {
			return ok, err
		}
	}

	_, err = dec.Token() // the closing delimiter

	return err == nil, err
}

// folderOf is a folder of config.json below the root of the
// environment, when broom takes it. The folder decides nothing but
// where to look for the application the cask names: it is not taken
// when it is not a string, not absolute once a leading "~" is expanded
// (Homebrew would make it absolute from the folder brew runs in, or
// expand "~user"), has a ".." element, a character that does not
// print, or is over the limit.
func folderOf(e env.Env, raw json.RawMessage) (string, bool) {
	var dir string
	if json.Unmarshal(raw, &dir) != nil || len(dir) > maxDir ||
		strings.ContainsFunc(dir, func(r rune) bool { return !unicode.IsPrint(r) }) ||
		slices.Contains(strings.Split(dir, "/"), "..") {
		return "", false
	}

	switch {
	case dir == "~" || strings.HasPrefix(dir, "~/"):
		return e.HomePath(dir[1:]), true
	case filepath.IsAbs(dir):
		return RealPath(e, dir), true
	default: // relative, or "~user"
		return "", false
	}
}

// staged names the application bundles in the folder of the installed
// version.
func staged(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var names []string

	for _, d := range entries {
		if strings.EqualFold(filepath.Ext(d.Name()), appSuffix) {
			names = append(names, d.Name())
		}
	}

	return names
}

// Target is where one app stanza of the definition puts its bundle.
type Target struct {
	// Path is the bundle, absolute and below the root of the
	// environment; empty when the stanza names none broom can place.
	Path string
	// Exact is set when the stanza has nothing broom passed over: a
	// name, and options whose target is a name.
	Exact bool
}

// Targets are the app stanzas of the definition, in order. There are
// none when the definition was not read.
func (r *Record) Targets(e env.Env) []Target {
	if !r.Read {
		return nil
	}

	var targets []Target

	for _, artifact := range r.Artifacts {
		if args, ok := artifact[StanzaApp]; ok {
			path, exact := target(e, r.AppDir, args)
			targets = append(targets, Target{Path: path, Exact: exact})
		}
	}

	return targets
}

// Apps are the application bundles the definition puts into place,
// absolute and below the root of the environment: which application a
// cask belongs to. It reports false when the definition was not read,
// or has an app stanza broom does not fully know or cannot place.
func (r *Record) Apps(e env.Env) ([]string, bool) {
	if !r.Read {
		return nil, false
	}

	var apps []string

	known := true

	for _, t := range r.Targets(e) {
		if t.Path != "" {
			apps = append(apps, t.Path)
		}

		known = known && t.Exact
	}

	return apps, known
}

// appTarget is where an app stanza puts its bundle, or nothing.
func appTarget(e env.Env, appdir string, args json.RawMessage) string {
	path, _ := target(e, appdir, args)

	return path
}

// target is where an app stanza puts its bundle: ["Zed.app"] goes into
// the application folder under its own name, ["Zed.app", {"target":
// "Zed Preview.app"}] under the target's. Something after the name that
// is not an object of options, or a target that is not a name, is
// passed over, and the stanza is not exact. A stanza without a name, a
// name that does not end in .app and a path through ".." (as a whole
// element: "0 A.D..app" is a name) place nothing, and neither does one
// that goes into an application folder broom does not know (an empty
// appdir), which is not exact either.
func target(e env.Env, appdir string, args json.RawMessage) (string, bool) {
	var list []json.RawMessage
	if json.Unmarshal(args, &list) != nil || len(list) == 0 {
		return "", false
	}

	var source string
	if json.Unmarshal(list[0], &source) != nil || source == "" {
		return "", false
	}

	name := filepath.Base(source)
	exact := true

	for _, extra := range list[1:] {
		var opts map[string]json.RawMessage
		if json.Unmarshal(extra, &opts) != nil {
			exact = false

			continue
		}

		if raw, ok := opts["target"]; ok {
			if t := textOf(raw); t != "" {
				name = t
			} else {
				exact = false
			}
		}
	}

	var path string

	switch {
	case strings.HasPrefix(name, "~/") || filepath.IsAbs(name):
		path = RealPath(e, name)
	case appdir == "":
		return "", false
	default:
		path = filepath.Join(appdir, name)
	}

	if !strings.EqualFold(filepath.Ext(path), appSuffix) || slices.Contains(strings.Split(source+"/"+name, "/"), "..") {
		return "", false
	}

	return path, exact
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
