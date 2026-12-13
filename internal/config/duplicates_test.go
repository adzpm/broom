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

	cfg, err := Load(e)
	require.NoError(t, err)

	assert.Equal(t, []string{e.HomePath("Pictures"), "/Volumes/Archive"}, cfg.Duplicates.Folders)
	assert.Equal(t, int64(4096), cfg.Duplicates.MinSize)
}

func TestDuplicatesSettingsDefault(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{}`)

	cfg, err := Load(e)
	require.NoError(t, err)

	assert.Empty(t, cfg.Duplicates.Folders)
	assert.Zero(t, cfg.Duplicates.MinSize)
}

func TestDuplicatesSettingsThatCannotBeHonored(t *testing.T) {
	e := envtest.New(t)

	write(t, e, `{"duplicates": {"folders": ["Pictures"]}}`)

	_, err := Load(e)
	require.ErrorIs(t, err, ErrDuplicatesFolder)

	write(t, e, `{"duplicates": {"min_size": -1}}`)

	_, err = Load(e)
	require.ErrorIs(t, err, ErrDuplicatesMinSize)

	write(t, e, `{"duplicates": {"folder": ["~/Pictures"]}}`)

	_, err = Load(e)
	require.Error(t, err, "a misspelled setting is an error, not a silent default")
}
