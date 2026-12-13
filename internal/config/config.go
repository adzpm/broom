// Package config reads the user's configuration: paths broom must
// never touch, and rules switched on or off.
//
// The file is JSON at ~/.config/broom/config.json (or under
// $XDG_CONFIG_HOME):
//
//	{
//	  "exclude": ["~/Library/Caches/com.example.keep"],
//	  "rules": {"trash": false},
//	  "duplicates": {"folders": ["~/Pictures", "/Volumes/Archive"], "min_size": 1000000}
//	}
//
// A configuration that says something broom cannot honor is an error,
// never a silent no-op: an exclusion that protects nothing or a rule
// that stays on because of a typo costs data.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/adzpm/broom/internal/env"
)

// Errors of a configuration file.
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
	// ErrTwoFiles: a configuration file exists in both places it may be.
	ErrTwoFiles = errors.New("two configuration files; keep one")
)

// fileName is the configuration file inside the configuration directory.
const fileName = "config.json"

// Config is the user's configuration. The zero value is the default:
// nothing excluded, every rule on.
type Config struct {
	// Exclude lists paths that are never touched: neither they, nor
	// anything below them. A leading ~ means the home directory.
	Exclude []string `json:"exclude,omitempty"`
	// Rules switches single rules off (false) by ID. Rules not named
	// are on.
	Rules map[string]bool `json:"rules,omitempty"`
	// Duplicates configures the duplicate finder.
	Duplicates Duplicates `json:"duplicates,omitzero"`

	// Path is the file the configuration was read from; empty when
	// there is none.
	Path string `json:"-"`
	// Absent lists the rule switches that name nothing right now and
	// are not a mistake for it: rules a module writes for things that
	// come and go (the uninstaller has one per installed application).
	// Whoever validates the configuration fills it, see AbsentRules.
	Absent []string `json:"-"`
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

// Load reads the configuration of an environment. A missing file is
// the default configuration; a broken one is an error, so that a typo
// never silently drops an exclusion.
func Load(e env.Env) (Config, error) {
	path, err := locate(e)
	if err != nil || path == "" {
		return Config{}, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("cannot read %s: %w", path, err)
	}

	cfg := Config{Path: path}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	err = dec.Decode(&cfg)
	if err != nil {
		return Config{}, fmt.Errorf("cannot parse %s: %w", path, err)
	}

	for i, exclusion := range cfg.Exclude {
		if strings.ContainsAny(exclusion, "*?[") {
			return Config{}, fmt.Errorf("%s: %w: %q", path, ErrExclusionPattern, exclusion)
		}

		expanded := e.Expand(exclusion)
		if !filepath.IsAbs(expanded) {
			return Config{}, fmt.Errorf("%s: %w: %q", path, ErrRelativeExclusion, exclusion)
		}

		cfg.Exclude[i] = filepath.Clean(expanded)
	}

	for i, folder := range cfg.Duplicates.Folders {
		expanded := e.Expand(folder)
		if !filepath.IsAbs(expanded) {
			return Config{}, fmt.Errorf("%s: %w: %q", path, ErrDuplicatesFolder, folder)
		}

		cfg.Duplicates.Folders[i] = filepath.Clean(expanded)
	}

	if cfg.Duplicates.MinSize < 0 {
		return Config{}, fmt.Errorf("%s: %w: %d", path, ErrDuplicatesMinSize, cfg.Duplicates.MinSize)
	}

	return cfg, nil
}

// locate finds the configuration file among the places it may be. It
// returns an empty path when there is none.
func locate(e env.Env) (string, error) {
	var found []string

	for _, dir := range []string{e.ConfigDir, e.OtherConfigDir} {
		if dir == "" {
			continue
		}

		path := filepath.Join(dir, fileName)

		_, err := os.Lstat(path)
		switch {
		case err == nil:
			found = append(found, path)
		case !errors.Is(err, fs.ErrNotExist):
			return "", fmt.Errorf("cannot read %s: %w", path, err)
		}
	}

	switch len(found) {
	case 0:
		return "", nil
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf("%w: %s", ErrTwoFiles, strings.Join(found, " and "))
	}
}

// Validate checks the rule switches against the rules that exist.
func (c Config) Validate(known []string) error {
	var unknown []string

	for id := range c.Rules {
		if !slices.Contains(known, id) {
			unknown = append(unknown, id)
		}
	}

	if len(unknown) == 0 {
		return nil
	}

	sort.Strings(unknown)

	return fmt.Errorf("%s: %w: %s (see 'broom rules')", c.Path, ErrUnknownRule, strings.Join(unknown, ", "))
}

// AbsentRules returns the rule switches that name no known rule and
// start with one of the prefixes: rules of things that come and go.
// A switch for an application that was removed since says nothing
// wrong, so it is worth a warning; any other unknown rule stays the
// error Validate makes of it. To validate, pass the known rules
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
