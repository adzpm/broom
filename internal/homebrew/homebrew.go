// Package homebrew reads what Homebrew keeps on disk about the casks it
// installed, and about the casks it could install: the records in its
// Caskroom, and the cask data of its local API cache and its taps. It
// reads files and lists folders; it runs no brew command, because brew
// may update itself when it starts, and it changes nothing.
//
// Everything here is a file nobody vouches for: only regular files are
// opened, never through a link, and never more than a limit of each.
//
// What Homebrew reads to decide that a cask is installed (checked in its
// source, Library/Homebrew/cask/caskroom.rb and cask_loader.rb): the
// folder <prefix>/Caskroom/<token>, a real folder and not a link, that
// holds .metadata/<version>/<timestamp>/Casks/<token>.json (or
// .internal.json, or .rb), the latest timestamp counting. What
// uninstalling does is the definition kept there: the artifacts of the
// installed caskfile, or, where that has none (Homebrew 7 writes {}),
// the uninstall_artifacts of .metadata/INSTALL_RECEIPT.json.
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
	// maxVersionFolders bounds the folders looked at in a record.
	maxVersionFolders = 200
)

// token is the shape of the token of a cask, as Homebrew writes them:
// lower-case letters, digits, and a few marks. A name of another shape
// is no cask broom knows how to name, and a command broom prints can
// hold nothing but a token.
var token = regexp.MustCompile(`^[a-z0-9][a-z0-9@._+-]{0,127}$`)

// ValidToken reports whether a name has the shape of a cask's token.
func ValidToken(name string) bool { return token.MatchString(name) }

// Artifact is one stanza of a cask's definition: {"app": ["Zed.app"]}.
type Artifact map[string]json.RawMessage

// Record is what Homebrew keeps of one installed cask.
type Record struct {
	// Token names the cask: "zed".
	Token string
	// Prefix is where that Homebrew is installed: /opt/homebrew.
	Prefix string
	// Path is the folder of the cask in the Caskroom: Homebrew lists the
	// cask exactly while it is there.
	Path string
	// Version is the version Homebrew installed, as its record says.
	Version string
	// Caskfile is the definition the cask was installed from.
	Caskfile string
	// Artifacts are the stanzas of that definition: those of the
	// installed caskfile, or those the receipt recorded. Read tells
	// whether either could be read; a caskfile in Ruby is not.
	Artifacts []Artifact
	Read      bool
	// FlightBlocks is set when the receipt says the definition has
	// blocks of Ruby that run on uninstall.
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

// Prefixes are the folders Homebrew may be installed in: Apple
// silicon's, Intel's and, on the real machine, the one HOMEBREW_PREFIX
// names. A sandbox and a test never look at the real machine.
func Prefixes(e env.Env) []string {
	prefixes := []string{e.SysPath("opt", "homebrew"), e.SysPath("usr", "local")}

	if e.Sandboxed || e.Root != "/" {
		return prefixes
	}

	if p := os.Getenv(prefixVar); filepath.IsAbs(p) && filepath.Clean(p) == p && !slices.Contains(prefixes, p) {
		prefixes = append(prefixes, p)
	}

	return prefixes
}

// Records reads the records of the casks in every Caskroom, sorted by
// prefix and token. It reads files and lists folders, and runs nothing.
func Records(e env.Env) []*Record {
	var records []*Record

	for _, prefix := range Prefixes(e) {
		room := filepath.Join(prefix, caskroomName)

		base := e.Root
		if Inside(room, e.Home) {
			base = e.Home
		}

		// A Caskroom that is a link, or is reached through one, is not
		// one broom knows the place of.
		if !RealDir(base, room) {
			continue
		}

		entries, err := os.ReadDir(room)
		if err != nil {
			continue
		}

		for _, d := range entries[:min(len(entries), maxCasks)] {
			// Homebrew passes over a link in the Caskroom, and so does
			// broom: a record is a real folder.
			if strings.HasPrefix(d.Name(), ".") || !d.IsDir() || d.Type()&os.ModeSymlink != 0 ||
				!ValidToken(d.Name()) {
				continue
			}

			if r, ok := readRecord(e, prefix, room, d.Name()); ok {
				records = append(records, r)
			}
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

	var rec receipt

	recRead := readJSON(filepath.Join(meta, receiptName), &rec)
	if recRead {
		r.FlightBlocks = rec.FlightBlocks
		r.Tap, r.TapFile = rec.Source.Tap, rec.Source.Path
		r.FromAPI = rec.FromAPI || rec.FromInternalAPI
	}

	r.Artifacts, r.Read = definition(r.Caskfile, rec, recRead)
	r.AppDir = appDir(e, filepath.Join(meta, configName))
	r.Staged = staged(filepath.Join(r.Path, r.Version))

	// What is shown of a record is made printable here, where it comes
	// in: the name of a folder may hold any character.
	r.Version, r.Tap = Printable(r.Version), Printable(r.Tap)

	return r, true
}

// receipt is what broom reads of INSTALL_RECEIPT.json.
type receipt struct {
	Artifacts       []Artifact `json:"uninstall_artifacts"`
	FlightBlocks    bool       `json:"uninstall_flight_blocks"`
	FromAPI         bool       `json:"loaded_from_api"`
	FromInternalAPI bool       `json:"loaded_from_internal_api"`
	Source          struct {
		Tap  string `json:"tap"`
		Path string `json:"path"`
	} `json:"source"`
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
	for _, v := range versions[:min(len(versions), maxVersionFolders)] {
		if !v.IsDir() || v.Type()&os.ModeSymlink != 0 || strings.HasPrefix(v.Name(), ".") {
			continue
		}

		stamps, _ := os.ReadDir(filepath.Join(meta, v.Name()))
		for _, s := range stamps[:min(len(stamps), maxVersionFolders)] {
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

// definition reads what the cask installed: the artifacts of the
// installed caskfile when it has them, otherwise those the receipt
// recorded. A definition in Ruby is not read: broom does not run Ruby.
func definition(caskfile string, rec receipt, recRead bool) ([]Artifact, bool) {
	if strings.HasSuffix(caskfile, ".rb") {
		return nil, false
	}

	var installed struct {
		Artifacts []Artifact `json:"artifacts"`
	}

	if !readJSON(caskfile, &installed) {
		return nil, false
	}

	if installed.Artifacts != nil {
		return installed.Artifacts, true
	}

	if recRead && rec.Artifacts != nil {
		return rec.Artifacts, true
	}

	return nil, false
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

	return RealPath(e, cmp.Or(cfg.Explicit.AppDir, cfg.Default.AppDir, "/Applications"))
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
		args, ok := artifact["app"]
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
		path = RealPath(e, name)
	default:
		path = filepath.Join(appdir, name)
	}

	if !strings.EqualFold(filepath.Ext(path), appSuffix) || strings.Contains(name, "..") {
		return ""
	}

	return path
}

// readJSON decodes a regular file of Homebrew, within the limit. It
// reports false for anything else.
func readJSON(path string, v any) bool {
	data, err := plist.ReadRegular(path, maxFile)
	if err != nil {
		return false
	}

	return json.Unmarshal(data, v) == nil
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
