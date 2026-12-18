package updates

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// A cask installed with HOMEBREW_CASK_OPTS=--appdir=~/Applications put
// its application there, and config.json says so in "env": Homebrew's
// answer is that application's. One with "explicit" set goes where that
// says, before "env". One whose folder broom does not take is matched
// by the link Homebrew staged, as a definition broom could not read.
func TestACaskIsFoundInTheFolderItsConfigNames(t *testing.T) {
	e := envtest.New(t)
	casks(t, e, `[{"token":"viewer","version":"1.2"},{"token":"work","version":"3.0"},`+
		`{"token":"odd","version":"5.0"},{"token":"plain","version":"7.0"}]`,
		map[string]string{"viewer": "1.0", "work": "3.0", "odd": "4.0", "plain": "7.0"})

	configs := map[string]string{
		"viewer": `{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},"explicit":{}}`,
		"work": `{"default":{"appdir":"/Applications"},"env":{"appdir":"~/Applications"},` +
			`"explicit":{"appdir":"/Applications/Work"}}`,
		"odd":   `{"default":{"appdir":"/Applications"},"env":{"appdir":"Applications"},"explicit":{}}`,
		"plain": `{"default":{"appdir":"/Applications"},"env":{},"explicit":{}}`,
	}
	for token, config := range configs {
		meta := filepath.Join(e.SysPath("opt", "homebrew", "Caskroom", token), ".metadata")
		require.NoError(t, os.WriteFile(filepath.Join(meta, "config.json"), []byte(config), 0o600))
	}

	staged := filepath.Join(e.SysPath("opt", "homebrew", "Caskroom", "odd"), "4.0")
	envtest.Mkdir(t, staged)
	envtest.Symlink(t, "/Applications/odd.app", filepath.Join(staged, "odd.app"))

	r := survey(e, []App{
		{Path: e.HomePath("Applications", "viewer.app"), Name: "viewer", Short: "1.0"},
		{Path: e.SysPath("Applications", "Work", "work.app"), Name: "work", Short: "3.0"},
		{Path: e.HomePath("Applications", "work.app"), Name: "work copy", Short: "3.0"},
		{Path: e.HomePath("Applications", "odd.app"), Name: "odd", Short: "4.0"},
		{Path: e.HomePath("Applications", "plain.app"), Name: "plain", Short: "7.0"},
	}, nil)

	byName := map[string]*Entry{}
	for _, en := range r.Entries {
		byName[en.App.Name] = en
	}

	for name, how := range map[string]string{
		"viewer": "brew upgrade --cask viewer",
		"work":   "brew upgrade --cask work",
		"odd":    "brew upgrade --cask odd",
	} {
		require.Contains(t, byName, name)
		assert.Equal(t, ManagedByHomebrew, byName[name].Manager, name)
		assert.Equal(t, how, byName[name].How(), name)
	}

	assert.Equal(t, StatusUpdate, byName["viewer"].Status())
	assert.NotEqual(t, ManagedByHomebrew, byName["work copy"].Manager, "explicit comes before env")
	assert.NotEqual(t, ManagedByHomebrew, byName["plain"].Manager,
		"an application of the same name elsewhere than the cask put it is not the cask's")
}
