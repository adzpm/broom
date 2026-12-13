// Package config reads the user's configuration: paths broom must
// never touch, and rules switched on or off.
//
// The file is JSON at ~/.config/broom/config.json (or under
// $XDG_CONFIG_HOME):
//
//	{
//	  "exclude": ["~/Library/Caches/com.example.keep"],
//	  "rules": {"trash": false}
//	}
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/adzpm/broom/internal/env"
)

// ErrRelativeExclusion is returned for an exclusion that is neither
// absolute nor starts with ~/.
var ErrRelativeExclusion = errors.New("exclusion is not an absolute path")

// Config is the user's configuration. The zero value is the default:
// nothing excluded, every rule on.
type Config struct {
	// Exclude lists paths that are never touched: neither they, nor
	// anything below them. A leading ~ means the home directory.
	Exclude []string `json:"exclude,omitempty"`
	// Rules switches single rules off (false) by ID. Rules not named
	// are on.
	Rules map[string]bool `json:"rules,omitempty"`
}

// Load reads the configuration of an environment. A missing file is
// the default configuration; a broken one is an error, so that a typo
// never silently drops an exclusion.
func Load(e env.Env) (Config, error) {
	data, err := os.ReadFile(e.ConfigPath())
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, nil
	}

	if err != nil {
		return Config{}, fmt.Errorf("cannot read %s: %w", e.ConfigPath(), err)
	}

	var cfg Config

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	err = dec.Decode(&cfg)
	if err != nil {
		return Config{}, fmt.Errorf("cannot parse %s: %w", e.ConfigPath(), err)
	}

	for i, path := range cfg.Exclude {
		expanded := e.Expand(path)
		if !filepath.IsAbs(expanded) {
			return Config{}, fmt.Errorf("%s: %w: %q", e.ConfigPath(), ErrRelativeExclusion, path)
		}

		cfg.Exclude[i] = filepath.Clean(expanded)
	}

	return cfg, nil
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
