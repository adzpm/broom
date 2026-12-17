// Package config reads and saves the user's settings: the language
// and the motion of the interface, the limits of the scans, paths
// broom must never touch, and rules switched on or off.
//
// The file is JSON at ~/Library/Application Support/broom/config.json,
// written by the settings screen and by 'broom config set':
//
//	{
//	  "version": 1,
//	  "language": "ru",
//	  "motion": "auto",
//	  "exclude": ["~/Library/Caches/com.example.keep"],
//	  "rules": {"trash": false},
//	  "duplicates": {"folders": ["~/Pictures", "/Volumes/Archive"], "min_size": 1000000},
//	  "artifacts": {"folders": ["~/Projects"]},
//	  "modules": {"large": {"min-size": "1GB", "older-than": "2y"}}
//	}
//
// Settings may only add protection, never take it away: they exclude
// paths and switch rules off, and nothing in them can reach the hard
// denylist of the engine or the rule that what the user made goes to
// the Trash. Hence the way a file that cannot be read in full is
// treated: what can be read of it is used (an exclusion that is fine
// counts even when the next one is not), everything else is the
// default, and every problem is a warning in plain sight, never a
// crash. When something that may have protected a path could not be
// read (the file is not JSON, an exclusion is a pattern, a rule is
// misspelled), the configuration is Degraded, and the command line
// removes nothing until it is fixed.
//
// Earlier versions kept the file in ~/.config/broom (or under
// $XDG_CONFIG_HOME). Such a file is still read and never written: while
// there is no file in the new place it is the configuration, and
// saving moves its settings there; once there is one, what the old file
// excludes or switches off still counts (Inherited).
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
)

// Version is the format of the file this broom writes. A file without
// a version is read as this one: the fields are those of earlier files.
const Version = 1

// Errors of a configuration file. Each one is a Problem: a warning, and
// for those that may lose protection, a reason not to remove anything.
var (
	// ErrRelativeExclusion: an exclusion is neither absolute nor starts
	// with ~/.
	ErrRelativeExclusion = errors.New("exclusion is not an absolute path")
	// ErrExclusionPattern: an exclusion looks like a shell pattern.
	// Exclusions are plain paths; a pattern would protect nothing.
	ErrExclusionPattern = errors.New("exclusion is a pattern, and exclusions are plain paths")
	// ErrUnknownRule: the file switches a rule that does not exist.
	ErrUnknownRule = errors.New("unknown rule in the configuration")
	// ErrDuplicatesFolder: a folder to search for duplicates is neither
	// absolute nor starts with ~/.
	ErrDuplicatesFolder = errors.New("folder to search for duplicates is not an absolute path")
	// ErrDuplicatesMinSize: the smallest file to compare is negative.
	ErrDuplicatesMinSize = errors.New("smallest duplicate size is negative")
	// ErrArtifactsFolder: a folder to search for project artifacts is
	// neither absolute nor starts with ~/.
	ErrArtifactsFolder = errors.New("folder to search for project artifacts is not an absolute path")
	// ErrUnreadable: the file exists and cannot be read.
	ErrUnreadable = errors.New("the configuration cannot be read")
	// ErrNotJSON: the file is not JSON, so nothing in it is used.
	ErrNotJSON = errors.New("the configuration is not valid JSON; the defaults are used")
	// ErrNewer: the file was written by a newer broom.
	ErrNewer = errors.New("the configuration was written by a newer broom; only its exclusions and switched-off " +
		"rules are used, and the settings are not saved over it")
	// ErrUnknownSetting: the file has a setting this broom does not
	// know. It may be a misspelled one that was meant to protect.
	ErrUnknownSetting = errors.New("unknown setting in the configuration")
	// ErrBadValue: a setting has a value of the wrong kind.
	ErrBadValue = errors.New("a setting in the configuration has a value broom cannot use")
	// ErrBadLanguage: the language is not one broom speaks.
	ErrBadLanguage = errors.New("the configuration names a language broom has no translation for")
	// ErrBadMotion: motion is not auto, on or off.
	ErrBadMotion = errors.New("motion in the configuration is not auto, on or off")
	// ErrInherited: an exclusion or a switched-off rule comes from the
	// file of an earlier version and can only be changed there.
	ErrInherited = errors.New("it is set in the configuration file of an earlier version; change it there")
	// ErrNotInForce is returned by a command that would remove or
	// change something while part of the configuration could not be
	// read: an exclusion or a switched-off rule may be missing from
	// what is in force.
	ErrNotInForce = errors.New("nothing was changed: the configuration could not be read in full, " +
		"so an exclusion or a switched-off rule may not be in force; fix it (see 'broom config path') and run again")
	// ErrLossy: the configuration cannot be saved over because part of
	// it could not be read, and saving would lose that part.
	ErrLossy = errors.New("the configuration file could not be read in full; fix it in a text editor first, " +
		"so that nothing it says is lost")
	// ErrReadOnly: the configuration cannot be saved over (it was
	// written by a newer broom).
	ErrReadOnly = errors.New("the configuration was written by a newer broom and is not saved over")
)

// fileName is the configuration file inside a configuration folder.
const fileName = "config.json"

// Motion settings.
const (
	MotionAuto = "auto"
	MotionOn   = "on"
	MotionOff  = "off"
)

// Config is the user's configuration. The zero value is the default:
// the language and motion of the system, nothing excluded, every rule
// on, the modules' own limits.
//
//nolint:recvcheck // what reads takes a copy; what reads the file in, or changes it, a pointer
type Config struct {
	// Language is the tag of the language of the interface; empty for
	// the system's.
	Language string
	// Motion is MotionAuto (or empty), MotionOn or MotionOff.
	Motion string
	// Exclude lists paths that are never touched: neither they, nor
	// anything below them. Absolute and clean once loaded.
	Exclude []string
	// Rules switches single rules off (false) by ID. Rules not named
	// are on.
	Rules map[string]bool
	// Duplicates configures the duplicate finder.
	Duplicates Duplicates
	// Artifacts configures the project-artifacts module.
	Artifacts Artifacts
	// Modules holds the settings of the modules' scans, by module and
	// name, as the flags of scan and clean take them (module.Tunable):
	// {"large": {"min-size": "1GB"}}.
	Modules map[string]map[string]string

	// Path is the file the configuration was read from; empty when
	// there is none.
	Path string
	// Absent lists the rule switches that name nothing right now and
	// are not a mistake for it: rules a module writes for things that
	// come and go (the uninstaller has one per installed application).
	// Whoever validates the configuration fills it, see AbsentRules.
	Absent []string
	// Problems are what could not be used, in the order found.
	Problems []Problem
	// Inherited is what the files of earlier versions add.
	Inherited Inherited
	// ReadOnly is set when the file must not be saved over.
	ReadOnly bool
	// Moving is set while the configuration is read from the file of
	// an earlier version: saving writes the new file.
	Moving bool
	// Lossy is set when part of the file could not be read: saving
	// over it would lose what it says (a misspelled key, an exclusion
	// written as a pattern), so it is not saved over until it is fixed.
	Lossy bool
}

// Duplicates is what the duplicate finder searches. The zero value is
// the default: the home directory, files of 1 MB and more.
type Duplicates struct {
	// Folders are searched instead of the home directory. A leading ~
	// means the home directory. To leave a folder out, exclude it.
	Folders []string `json:"folders,omitempty"`
	// MinSize is the size in bytes of the smallest file compared.
	// Zero means the default.
	MinSize int64 `json:"min_size,omitempty"`
}

// Artifacts is where the project-artifacts module looks. The zero
// value is the default: the home directory.
type Artifacts struct {
	// Folders are searched instead of the home directory. A leading ~
	// means the home directory. To leave a folder out, exclude it.
	Folders []string `json:"folders,omitempty"`
}

// Inherited is the protection the files of earlier versions add to the
// configuration: their exclusions and switched-off rules that the file
// in the new place does not have.
type Inherited struct {
	Exclude []string
	Off     []string
	// From are the files they come from.
	From []string
}

// Problem is one thing in a configuration file that could not be used.
type Problem struct {
	// Err says what, with the file and the value.
	Err error
	// Protective is set when what was lost may have protected a path:
	// an exclusion, a switched-off rule, or anything unread.
	Protective bool
}

// Degraded reports whether something that may have protected a path
// could not be read: the command line then removes nothing.
func (c Config) Degraded() bool {
	return slices.ContainsFunc(c.Problems, func(p Problem) bool { return p.Protective })
}

// Warnings are the problems as text, in English: what the interface
// shows is translated where it is shown.
func (c Config) Warnings() []string {
	out := make([]string, 0, len(c.Problems))
	for _, p := range c.Problems {
		out = append(out, p.Err.Error())
	}

	return out
}

// Protective returns the problems that may have cost protection,
// joined: the reason the command line removes nothing.
func (c Config) Protective() error {
	var errs []error

	for _, p := range c.Problems {
		if p.Protective {
			errs = append(errs, p.Err)
		}
	}

	return errors.Join(errs...)
}

// Report adds a problem found by whoever checks the configuration
// further than this package can: the settings of a module.
func (c *Config) Report(p Problem) { c.Problems = append(c.Problems, p) }

// Load reads the configuration of an environment. It never fails:
// what cannot be used is a Problem, and the rest is the default.
func Load(e env.Env) Config {
	primary := e.ConfigPath()

	cfg, found := readFile(e, primary)
	if found {
		cfg.Path = primary
	}

	for _, dir := range e.LegacyConfigDirs {
		path := filepath.Join(dir, fileName)

		old, exists := readFile(e, path)
		if !exists {
			continue
		}

		if !found {
			// No file in the new place: the old one is the
			// configuration, and saving moves it.
			// The old file is never written, so saving loses nothing
			// of it, read in full or not.
			old.Path, old.Moving, old.Lossy = path, true, false
			cfg, found = old, true

			continue
		}

		cfg.inherit(old, path)
	}

	return cfg
}

// readFile reads one configuration file; found is false when there is
// none.
func readFile(e env.Env, path string) (Config, bool) {
	var cfg Config

	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, false
	}

	data, err := os.ReadFile(path)
	if err != nil {
		cfg.problemf(true, "%s: %w: %w", path, ErrUnreadable, err)
		cfg.Lossy = true

		return cfg, true
	}

	cfg.parse(e, path, data)

	return cfg, true
}

// fields are the top-level keys of the file.
var fields = []string{"version", "language", "motion", "exclude", "rules", "duplicates", "modules", "artifacts"}

var errValue = errors.New("value")

func errOr(err error, text string) error {
	if err != nil {
		return err
	}

	return fmt.Errorf("%w: %s", errValue, text)
}

// CheckExclusion turns an exclusion as the user writes it (~/Music/x)
// into the absolute, clean path broom compares, or says why it would
// protect nothing.
func CheckExclusion(e env.Env, exclusion string) (string, error) {
	if strings.ContainsAny(exclusion, "*?[") {
		return "", ErrExclusionPattern
	}

	expanded := e.Expand(strings.TrimSpace(exclusion))
	if !filepath.IsAbs(expanded) {
		return "", ErrRelativeExclusion
	}

	return filepath.Clean(expanded), nil
}

// CheckRules checks the rule switches against the rules that exist: a
// switch for a rule that does not exist is a Problem, and one that
// may have protected (a misspelled rule stays on).
func (c *Config) CheckRules(known []string) {
	var unknown []string

	for id := range c.Rules {
		if !slices.Contains(known, id) {
			unknown = append(unknown, id)
		}
	}

	if len(unknown) == 0 {
		return
	}

	sort.Strings(unknown)

	c.problemf(true, "%s: %w: %s (see 'broom rules')", c.Path, ErrUnknownRule, strings.Join(unknown, ", "))
}

// AbsentRules returns the rule switches that name no known rule and
// start with one of the prefixes: rules of things that come and go.
// A switch for an application that was removed since says nothing
// wrong, so it is worth a warning; any other unknown rule stays the
// problem CheckRules makes of it. To check, pass the known rules
// together with these.
func (c Config) AbsentRules(known, prefixes []string) []string {
	var absent []string

	for id := range c.Rules {
		if slices.Contains(known, id) {
			continue
		}

		if slices.ContainsFunc(prefixes, func(p string) bool { return p != "" && strings.HasPrefix(id, p) }) {
			absent = append(absent, id)
		}
	}

	sort.Strings(absent)

	return absent
}

// Missing returns the exclusions that name nothing on disk right now.
// Such an exclusion may be a typo; it is worth a warning, not an
// error, because the path may simply not exist yet.
func (c Config) Missing() []string {
	var missing []string

	for _, path := range c.Exclude {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, path)
		}
	}

	return missing
}

// Off returns the number of rules the configuration switches off.
func (c Config) Off() int {
	n := 0

	for _, on := range c.Rules {
		if !on {
			n++
		}
	}

	return n
}

// Enabled reports whether a rule is switched on.
func (c Config) Enabled(ruleID string) bool {
	on, named := c.Rules[ruleID]

	return !named || on
}

// Excludes reports whether a path is an exclusion, lies below one, or
// holds one.
func (c Config) Excludes(path string) bool {
	for _, ex := range c.Exclude {
		if path == ex || below(path, ex) || below(ex, path) {
			return true
		}
	}

	return false
}

func below(path, dir string) bool {
	return len(path) > len(dir) && path[:len(dir)] == dir && path[len(dir)] == filepath.Separator
}

// Module returns the settings of a module's scan.
func (c Config) Module(id string) map[string]string {
	return c.Modules[id]
}

// file is the form the configuration is saved in.
type file struct {
	Version    int                          `json:"version"`
	Language   string                       `json:"language,omitempty"`
	Motion     string                       `json:"motion,omitempty"`
	Exclude    []string                     `json:"exclude,omitempty"`
	Rules      map[string]bool              `json:"rules,omitempty"`
	Duplicates Duplicates                   `json:"duplicates,omitzero"`
	Modules    map[string]map[string]string `json:"modules,omitempty"`
	Artifacts  Artifacts                    `json:"artifacts,omitzero"`
}

// Encode is the text of the configuration as it is saved: its own
// settings, without what files of earlier versions add, with paths
// below the home folder in the ~ form.
func (c Config) Encode(e env.Env) ([]byte, error) {
	f := file{Version: Version, Language: c.Language, Motion: c.Motion, Duplicates: c.Duplicates}

	if f.Motion == MotionAuto {
		f.Motion = ""
	}

	for _, ex := range c.Exclude {
		if !slices.Contains(c.Inherited.Exclude, ex) {
			f.Exclude = append(f.Exclude, e.Tilde(ex))
		}
	}

	f.Duplicates.Folders = nil
	for _, folder := range c.Duplicates.Folders {
		f.Duplicates.Folders = append(f.Duplicates.Folders, e.Tilde(folder))
	}

	for _, folder := range c.Artifacts.Folders {
		f.Artifacts.Folders = append(f.Artifacts.Folders, e.Tilde(folder))
	}

	for id, on := range c.Rules {
		if !on && slices.Contains(c.Inherited.Off, id) {
			continue
		}

		if f.Rules == nil {
			f.Rules = map[string]bool{}
		}

		f.Rules[id] = on
	}

	for id, values := range c.Modules {
		for name, value := range values {
			if value == "" {
				continue
			}

			if f.Modules == nil {
				f.Modules = map[string]map[string]string{}
			}

			if f.Modules[id] == nil {
				f.Modules[id] = map[string]string{}
			}

			f.Modules[id][name] = value
		}
	}

	var b bytes.Buffer

	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)

	err := enc.Encode(f)

	return b.Bytes(), err
}

// AddExclusion adds a path to the exclusions, as the user writes it.
func (c *Config) AddExclusion(e env.Env, exclusion string) error {
	clean, err := CheckExclusion(e, exclusion)
	if err != nil {
		return err
	}

	if !slices.Contains(c.Exclude, clean) {
		c.Exclude = append(c.Exclude, clean)
	}

	return nil
}

// RemoveExclusion takes a path off the exclusions. One that a file of
// an earlier version adds stays (ErrInherited).
func (c *Config) RemoveExclusion(e env.Env, exclusion string) error {
	clean, err := CheckExclusion(e, exclusion)
	if err != nil {
		return err
	}

	if slices.Contains(c.Inherited.Exclude, clean) {
		return ErrInherited
	}

	c.Exclude = slices.DeleteFunc(c.Exclude, func(s string) bool { return s == clean })

	return nil
}

// SetRule switches a rule on or off. A rule that a file of an earlier
// version switches off stays off (ErrInherited).
func (c *Config) SetRule(id string, on bool) error {
	if on && slices.Contains(c.Inherited.Off, id) {
		return ErrInherited
	}

	if c.Rules == nil {
		c.Rules = map[string]bool{}
	}

	if on {
		// On is the default: the file only names what is off.
		delete(c.Rules, id)
	} else {
		c.Rules[id] = false
	}

	return nil
}

// SetModule sets one setting of a module's scan; an empty value is the
// module's default.
func (c *Config) SetModule(id, name, value string) {
	if c.Modules == nil {
		c.Modules = map[string]map[string]string{}
	}

	if c.Modules[id] == nil {
		c.Modules[id] = map[string]string{}
	}

	if value == "" {
		delete(c.Modules[id], name)

		return
	}

	c.Modules[id][name] = value
}

// Clone returns a copy that shares nothing with c.
func (c Config) Clone() Config {
	out := c
	out.Exclude = slices.Clone(c.Exclude)
	out.Rules = maps.Clone(c.Rules)
	out.Duplicates.Folders = slices.Clone(c.Duplicates.Folders)
	out.Artifacts.Folders = slices.Clone(c.Artifacts.Folders)
	out.Absent = slices.Clone(c.Absent)
	out.Problems = slices.Clone(c.Problems)
	out.Inherited.Exclude = slices.Clone(c.Inherited.Exclude)
	out.Inherited.Off = slices.Clone(c.Inherited.Off)
	out.Inherited.From = slices.Clone(c.Inherited.From)

	out.Modules = make(map[string]map[string]string, len(c.Modules))
	for id, values := range c.Modules {
		out.Modules[id] = maps.Clone(values)
	}

	return out
}

func (c *Config) problemf(protective bool, format string, args ...any) {
	c.Problems = append(c.Problems, Problem{
		Err:        fmt.Errorf(format, args...), //nolint:err113 // every format wraps one of the errors above
		Protective: protective,
	})
}

// inherit adds what an older file excludes and switches off.
func (c *Config) inherit(old Config, path string) {
	c.Problems = append(c.Problems, old.Problems...)

	added := false

	for _, ex := range old.Exclude {
		if !slices.Contains(c.Exclude, ex) {
			c.Exclude = append(c.Exclude, ex)
			c.Inherited.Exclude = append(c.Inherited.Exclude, ex)
			added = true
		}
	}

	for _, id := range slices.Sorted(maps.Keys(old.Rules)) {
		if old.Rules[id] || !c.Enabled(id) {
			continue
		}

		if c.Rules == nil {
			c.Rules = map[string]bool{}
		}

		c.Rules[id] = false
		c.Inherited.Off = append(c.Inherited.Off, id)
		added = true
	}

	if added && !slices.Contains(c.Inherited.From, path) {
		c.Inherited.From = append(c.Inherited.From, path)
	}
}

// parse reads what it can of a file, field by field.
func (c *Config) parse(e env.Env, path string, data []byte) {
	var raw map[string]json.RawMessage

	err := json.Unmarshal(data, &raw)
	if err != nil || raw == nil {
		c.problemf(true, "%s: %w (%w)", path, ErrNotJSON, errOr(err, "not an object"))
		c.Lossy = true

		return
	}

	newer := c.parseVersion(path, raw["version"])

	// A newer file is read for what protects, and for nothing else:
	// what its other fields mean now is not known here.
	c.parseExclude(e, path, raw["exclude"])
	c.parseRules(path, raw["rules"])

	if newer {
		return
	}

	for _, name := range slices.Sorted(maps.Keys(raw)) {
		if !slices.Contains(fields, name) {
			c.problemf(true, "%s: %w: %q", path, ErrUnknownSetting, name)
			c.Lossy = true
		}
	}

	c.parseText(path, raw["language"], &c.Language, "language")
	c.parseText(path, raw["motion"], &c.Motion, "motion")

	if c.Language != "" && c.Language != i18n.Auto && i18n.Match(c.Language) == "" {
		c.problemf(false, "%s: %w: %q", path, ErrBadLanguage, c.Language)
		c.Language = ""
	}

	switch c.Motion {
	case "", MotionAuto, MotionOn, MotionOff:
	default:
		c.problemf(false, "%s: %w: %q", path, ErrBadMotion, c.Motion)
		c.Motion = ""
	}

	c.parseDuplicates(e, path, raw["duplicates"])
	c.parseArtifacts(e, path, raw["artifacts"])
	c.parseModules(path, raw["modules"])
}

// parseVersion reports whether the file is of a newer version.
func (c *Config) parseVersion(path string, raw json.RawMessage) bool {
	if raw == nil {
		return false
	}

	var v int

	err := json.Unmarshal(raw, &v)
	if err != nil || v < 1 {
		c.problemf(false, "%s: %w: version", path, ErrBadValue)

		return false
	}

	if v > Version {
		c.ReadOnly = true
		c.problemf(true, "%s: %w (version %d)", path, ErrNewer, v)

		return true
	}

	return false
}

func (c *Config) parseText(path string, raw json.RawMessage, to *string, name string) {
	if raw == nil {
		return
	}

	err := json.Unmarshal(raw, to)
	if err != nil {
		c.problemf(false, "%s: %w: %s", path, ErrBadValue, name)
	}
}

func (c *Config) parseExclude(e env.Env, path string, raw json.RawMessage) {
	if raw == nil {
		return
	}

	var list []json.RawMessage

	err := json.Unmarshal(raw, &list)
	if err != nil {
		c.problemf(true, "%s: %w: exclude", path, ErrBadValue)
		c.Lossy = true

		return
	}

	for _, item := range list {
		var exclusion string

		err := json.Unmarshal(item, &exclusion)
		if err != nil {
			c.problemf(true, "%s: %w: exclude", path, ErrBadValue)
			c.Lossy = true

			continue
		}

		clean, err := CheckExclusion(e, exclusion)
		if err != nil {
			c.problemf(true, "%s: %w: %q", path, err, exclusion)
			c.Lossy = true

			continue
		}

		if !slices.Contains(c.Exclude, clean) {
			c.Exclude = append(c.Exclude, clean)
		}
	}
}

func (c *Config) parseRules(path string, raw json.RawMessage) {
	if raw == nil {
		return
	}

	var rules map[string]json.RawMessage

	err := json.Unmarshal(raw, &rules)
	if err != nil {
		c.problemf(true, "%s: %w: rules", path, ErrBadValue)
		c.Lossy = true

		return
	}

	for _, id := range slices.Sorted(maps.Keys(rules)) {
		var on bool

		err := json.Unmarshal(rules[id], &on)
		if err != nil {
			c.problemf(true, "%s: %w: rules: %q", path, ErrBadValue, id)
			c.Lossy = true

			continue
		}

		if c.Rules == nil {
			c.Rules = map[string]bool{}
		}

		c.Rules[id] = on
	}
}

func (c *Config) parseDuplicates(e env.Env, path string, raw json.RawMessage) {
	if raw == nil {
		return
	}

	var d Duplicates

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	err := dec.Decode(&d)
	if err != nil {
		c.problemf(false, "%s: %w: duplicates (%w)", path, ErrBadValue, err)

		return
	}

	for _, folder := range d.Folders {
		expanded := e.Expand(folder)
		if !filepath.IsAbs(expanded) {
			c.problemf(false, "%s: %w: %q", path, ErrDuplicatesFolder, folder)

			continue
		}

		c.Duplicates.Folders = append(c.Duplicates.Folders, filepath.Clean(expanded))
	}

	if d.MinSize < 0 {
		c.problemf(false, "%s: %w: %d", path, ErrDuplicatesMinSize, d.MinSize)
	} else {
		c.Duplicates.MinSize = d.MinSize
	}
}

func (c *Config) parseArtifacts(e env.Env, path string, raw json.RawMessage) {
	if raw == nil {
		return
	}

	var a Artifacts

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	err := dec.Decode(&a)
	if err != nil {
		c.problemf(false, "%s: %w: artifacts (%w)", path, ErrBadValue, err)

		return
	}

	for _, folder := range a.Folders {
		expanded := e.Expand(folder)
		if !filepath.IsAbs(expanded) {
			c.problemf(false, "%s: %w: %q", path, ErrArtifactsFolder, folder)

			continue
		}

		c.Artifacts.Folders = append(c.Artifacts.Folders, filepath.Clean(expanded))
	}
}

func (c *Config) parseModules(path string, raw json.RawMessage) {
	if raw == nil {
		return
	}

	var m map[string]map[string]string

	err := json.Unmarshal(raw, &m)
	if err != nil {
		c.problemf(false, "%s: %w: modules", path, ErrBadValue)

		return
	}

	c.Modules = m
}

// Save writes the configuration to the file of the environment
// (e.ConfigPath()), atomically and for the user alone. A configuration
// read from a newer file is not saved over it (ErrReadOnly), and
// neither is one read from a file that could not be read in full
// (ErrLossy).
func Save(e env.Env, c Config) error {
	switch {
	case c.ReadOnly:
		return ErrReadOnly
	case c.Lossy:
		return ErrLossy
	}

	data, err := c.Encode(e)
	if err != nil {
		return err
	}

	return safedelete.WriteSettings(e, data)
}
