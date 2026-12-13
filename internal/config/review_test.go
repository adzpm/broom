package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
)

// These tests come from the independent review of the deletion path:
// a configuration that cannot be honored is never a silent no-op.

// Which shell a run starts from must not decide whether the exclusions
// are read: the file of an earlier version in ~/.config/broom is found
// when XDG_CONFIG_HOME points elsewhere, and one under XDG_CONFIG_HOME
// is found too. Two of them add up: neither protection is lost.
func TestOldConfigurationsAreFoundWhereverXDGPoints(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	t.Setenv("HOME", home)
	t.Setenv(env.SandboxVar, "")
	t.Setenv("XDG_CONFIG_HOME", "")

	dir := filepath.Join(home, ".config", "broom")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"),
		[]byte(`{"exclude": ["~/Library/Caches/com.example.keep"]}`), 0o600))

	e, err := env.System()
	require.NoError(t, err)

	cfg := Load(e)
	require.Len(t, cfg.Exclude, 1, "read without the variable")
	assert.Equal(t, filepath.Join(dir, "config.json"), cfg.Path)
	assert.True(t, cfg.Moving, "saving moves it to the new place")

	// The same user, the same file, a shell that sets XDG_CONFIG_HOME.
	xdg := filepath.Join(home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)

	e, err = env.System()
	require.NoError(t, err)

	cfg = Load(e)
	require.Len(t, cfg.Exclude, 1, "the exclusion in ~/.config/broom is still honored")

	// A file in both old places: both count.
	require.NoError(t, os.MkdirAll(filepath.Join(xdg, "broom"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(xdg, "broom", "config.json"),
		[]byte(`{"exclude": ["/opt/other"], "rules": {"trash": false}}`), 0o600))

	cfg = Load(e)
	assert.Equal(t, []string{filepath.Join(home, "Library", "Caches", "com.example.keep"), "/opt/other"}, cfg.Exclude)
	assert.False(t, cfg.Enabled("trash"))
	assert.Empty(t, cfg.Problems)
}

// Once there is a file in the new place, an old one still adds its
// exclusions and switched-off rules: settings only ever add
// protection. What it adds is marked, cannot be undone here, and is
// not copied into the new file.
func TestAnOldFileOnlyAddsProtection(t *testing.T) {
	e := envtest.New(t)
	old := writeLegacy(t, e, `{"exclude": ["/opt/old", "/opt/both"], "rules": {"trash": false, "logs": true},
		"motion": "off", "language": "en"}`)
	write(t, e, `{"version": 1, "exclude": ["/opt/both", "/opt/new"], "rules": {"logs": false}, "language": "ru"}`)

	cfg := Load(e)
	require.Empty(t, cfg.Problems)
	assert.Equal(t, e.ConfigPath(), cfg.Path)
	assert.False(t, cfg.Moving)
	assert.ElementsMatch(t, []string{"/opt/old", "/opt/both", "/opt/new"}, cfg.Exclude)
	assert.False(t, cfg.Enabled("trash"), "switched off in the old file")
	assert.False(t, cfg.Enabled("logs"), "switched on in the old file and off in the new one: off")
	assert.Equal(t, "ru", cfg.Language, "the values are the new file's")
	assert.Empty(t, cfg.Motion)

	assert.Equal(t, []string{"/opt/old"}, cfg.Inherited.Exclude)
	assert.Equal(t, []string{"trash"}, cfg.Inherited.Off)
	assert.Equal(t, []string{old}, cfg.Inherited.From)

	require.ErrorIs(t, cfg.RemoveExclusion(e, "/opt/old"), ErrInherited)
	require.ErrorIs(t, cfg.SetRule("trash", true), ErrInherited)
	require.NoError(t, cfg.RemoveExclusion(e, "/opt/new"))
	require.NoError(t, cfg.SetRule("logs", true))

	require.NoError(t, Save(e, cfg))

	again := Load(e)
	assert.ElementsMatch(t, []string{"/opt/old", "/opt/both"}, again.Exclude)
	assert.False(t, again.Enabled("trash"))
	assert.True(t, again.Enabled("logs"))

	data, err := os.ReadFile(e.ConfigPath())
	require.NoError(t, err)
	assert.NotContains(t, string(data), "/opt/old", "what the old file adds stays in the old file")
	assert.NotContains(t, string(data), "trash")
}

// Saving a configuration read from an old file moves it: the new file
// has all of it.
func TestSavingMovesAnOldConfiguration(t *testing.T) {
	e := envtest.New(t)
	writeLegacy(t, e, `{"exclude": ["~/Music/keep"], "rules": {"trash": false}, "duplicates": {"min_size": 5}}`)

	cfg := Load(e)
	require.True(t, cfg.Moving)
	require.NoError(t, Save(e, cfg))

	again := Load(e)
	assert.Equal(t, e.ConfigPath(), again.Path)
	assert.False(t, again.Moving)
	assert.Equal(t, []string{e.HomePath("Music", "keep")}, again.Exclude)
	assert.False(t, again.Enabled("trash"))
	assert.Equal(t, int64(5), again.Duplicates.MinSize)
	assert.Empty(t, again.Inherited.Exclude, "the old file adds nothing the new one lacks")

	data, err := os.ReadFile(e.ConfigPath())
	require.NoError(t, err)
	assert.Contains(t, string(data), `"~/Music/keep"`, "paths in the home folder are saved in the ~ form")
	assert.Contains(t, string(data), `"version": 1`)
}

func TestSettingsSurviveASaveAndALoad(t *testing.T) {
	e := envtest.New(t)

	var cfg Config

	cfg.Language, cfg.Motion = "ru", MotionOn
	require.NoError(t, cfg.AddExclusion(e, "~/Projects/keep"))
	require.ErrorIs(t, cfg.AddExclusion(e, "~/Projects/*"), ErrExclusionPattern)
	require.ErrorIs(t, cfg.AddExclusion(e, "Projects"), ErrRelativeExclusion)
	require.NoError(t, cfg.SetRule("trash", false))
	cfg.SetModule("large", "min-size", "1GB")
	cfg.Duplicates.MinSize = 2_000_000

	require.NoError(t, Save(e, cfg))

	again := Load(e)
	require.Empty(t, again.Problems)
	assert.Equal(t, "ru", again.Language)
	assert.Equal(t, MotionOn, again.Motion)
	assert.Equal(t, []string{e.HomePath("Projects", "keep")}, again.Exclude)
	assert.False(t, again.Enabled("trash"))
	assert.Equal(t, "1GB", again.Module("large")["min-size"])
	assert.Equal(t, int64(2_000_000), again.Duplicates.MinSize)

	require.NoError(t, again.SetRule("trash", true))
	again.SetModule("large", "min-size", "")
	require.NoError(t, Save(e, again))

	data, err := os.ReadFile(e.ConfigPath())
	require.NoError(t, err)
	assert.NotContains(t, string(data), "trash", "a rule that is on is not named")
	assert.NotContains(t, string(data), "min-size", "a default is not written")

	fi, err := os.Stat(e.ConfigPath())
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())
}
