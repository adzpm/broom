package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

func TestArtifactsSettings(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{"artifacts": {"folders": ["~/Projects/", "~/work"]}}`)

	cfg := Load(e)
	require.Empty(t, cfg.Problems)

	assert.Equal(t, []string{e.HomePath("Projects"), e.HomePath("work")}, cfg.Artifacts.Folders)

	data, err := cfg.Encode(e)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"artifacts": {`)
	assert.Contains(t, string(data), `"~/Projects"`, "saved as the user writes it")

	clone := cfg.Clone()
	clone.Artifacts.Folders[0] = "/elsewhere"
	assert.Equal(t, e.HomePath("Projects"), cfg.Artifacts.Folders[0], "a clone shares nothing")
}

func TestArtifactsSettingsDefault(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{}`)

	cfg := Load(e)
	require.Empty(t, cfg.Problems)
	assert.Empty(t, cfg.Artifacts.Folders)

	data, err := cfg.Encode(e)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "artifacts", "nothing is written for the default")
}

func TestArtifactsSettingsThatCannotBeHonoredAreWarnings(t *testing.T) {
	e := envtest.New(t)

	write(t, e, `{"artifacts": {"folders": ["Projects", "~/work"]}}`)

	cfg := Load(e)
	require.ErrorIs(t, cfg.Problems[0].Err, ErrArtifactsFolder)
	assert.Equal(t, []string{e.HomePath("work")}, cfg.Artifacts.Folders)
	assert.False(t, cfg.Degraded(), "where to search protects nothing")

	write(t, e, `{"artifacts": {"folder": ["~/Projects"]}}`)

	cfg = Load(e)
	require.NotEmpty(t, cfg.Problems, "a misspelled setting is a warning, not a silent default")
	assert.Empty(t, cfg.Artifacts.Folders)
}
