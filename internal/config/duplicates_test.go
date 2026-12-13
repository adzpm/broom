package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

func TestDuplicatesSettings(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{"duplicates": {"folders": ["~/Pictures/", "/Volumes/Archive"], "min_size": 4096}}`)

	cfg := Load(e)
	require.Empty(t, cfg.Problems)

	assert.Equal(t, []string{e.HomePath("Pictures"), "/Volumes/Archive"}, cfg.Duplicates.Folders)
	assert.Equal(t, int64(4096), cfg.Duplicates.MinSize)
}

func TestDuplicatesSettingsDefault(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{}`)

	cfg := Load(e)
	require.Empty(t, cfg.Problems)

	assert.Empty(t, cfg.Duplicates.Folders)
	assert.Zero(t, cfg.Duplicates.MinSize)
}

func TestDuplicatesSettingsThatCannotBeHonoredAreWarnings(t *testing.T) {
	e := envtest.New(t)

	write(t, e, `{"duplicates": {"folders": ["Pictures", "/Volumes/A"]}}`)

	cfg := Load(e)
	require.ErrorIs(t, cfg.Problems[0].Err, ErrDuplicatesFolder)
	assert.Equal(t, []string{"/Volumes/A"}, cfg.Duplicates.Folders)
	assert.False(t, cfg.Degraded(), "where to search protects nothing")

	write(t, e, `{"duplicates": {"min_size": -1}}`)

	cfg = Load(e)
	require.ErrorIs(t, cfg.Problems[0].Err, ErrDuplicatesMinSize)
	assert.Zero(t, cfg.Duplicates.MinSize)

	write(t, e, `{"duplicates": {"folder": ["~/Pictures"]}}`)

	cfg = Load(e)
	require.NotEmpty(t, cfg.Problems, "a misspelled setting is a warning, not a silent default")
}
