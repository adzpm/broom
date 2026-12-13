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

func write(t *testing.T, e env.Env, content string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(e.ConfigDir, 0o755))
	require.NoError(t, os.WriteFile(e.ConfigPath(), []byte(content), 0o600))
}

func TestMissingFileIsTheDefault(t *testing.T) {
	cfg, err := Load(envtest.New(t))

	require.NoError(t, err)
	assert.True(t, cfg.Enabled("anything"))
	assert.False(t, cfg.Excludes("/anything"))
}

func TestLoad(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{"exclude": ["~/Library/Caches/keep/", "/opt/data"], "rules": {"trash": false, "npm-cache": true}}`)

	cfg, err := Load(e)
	require.NoError(t, err)

	keep := filepath.Join(e.Home, "Library", "Caches", "keep")
	assert.Equal(t, []string{keep, "/opt/data"}, cfg.Exclude)

	assert.False(t, cfg.Enabled("trash"))
	assert.True(t, cfg.Enabled("npm-cache"))
	assert.True(t, cfg.Enabled("unnamed"))

	assert.True(t, cfg.Excludes(keep))
	assert.True(t, cfg.Excludes(filepath.Join(keep, "inner")))
	assert.True(t, cfg.Excludes(filepath.Dir(keep)), "a directory that holds an exclusion")
	assert.False(t, cfg.Excludes(keep+"-other"))
}

func TestBrokenFileIsAnError(t *testing.T) {
	for name, content := range map[string]string{
		"not json":           `exclude: []`,
		"unknown field":      `{"excludes": []}`,
		"relative exclusion": `{"exclude": ["Library/Caches"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)
			write(t, e, content)

			_, err := Load(e)
			require.Error(t, err)
		})
	}
}
