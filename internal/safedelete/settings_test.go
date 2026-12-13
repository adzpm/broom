package safedelete

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

func TestSettingsAreWrittenWholeAndForTheUserAlone(t *testing.T) {
	e := envtest.New(t)

	require.NoError(t, WriteSettings(e, []byte(`{"version": 1}`)))

	data, err := os.ReadFile(e.ConfigPath())
	require.NoError(t, err)
	assert.JSONEq(t, `{"version": 1}`, string(data))

	fi, err := os.Stat(e.ConfigPath())
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())

	dir, err := os.Stat(e.ConfigDir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), dir.Mode().Perm(), "the folder made for it too")

	// Written again: the new text replaces the old, and nothing is
	// left beside it.
	require.NoError(t, os.Chmod(e.ConfigPath(), 0o644))
	require.NoError(t, WriteSettings(e, []byte(`{"version": 1, "motion": "off"}`)))

	data, err = os.ReadFile(e.ConfigPath())
	require.NoError(t, err)
	assert.JSONEq(t, `{"version": 1, "motion": "off"}`, string(data))

	fi, err = os.Stat(e.ConfigPath())
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm(), "0600 whatever it was before")

	entries, err := os.ReadDir(e.ConfigDir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file stays")
}

func TestSettingsAreNotWrittenThroughALink(t *testing.T) {
	e := envtest.New(t)
	elsewhere := filepath.Join(e.Root, "elsewhere")
	envtest.Mkdir(t, elsewhere)
	envtest.Mkdir(t, e.HomePath("Library"))
	envtest.Symlink(t, elsewhere, e.HomePath("Library", "Application Support"))

	err := WriteSettings(e, []byte(`{}`))
	require.ErrorIs(t, err, ErrSettingsPath)

	entries, err := os.ReadDir(elsewhere)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestSettingsDoNotReplaceWhatIsNotAFile(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.ConfigPath())

	require.ErrorIs(t, WriteSettings(e, []byte(`{}`)), ErrSettingsPath)

	e2 := envtest.New(t)
	target := filepath.Join(e2.Root, "target.json")
	require.NoError(t, os.WriteFile(target, []byte("keep"), 0o600))
	envtest.Mkdir(t, e2.ConfigDir)
	envtest.Symlink(t, target, e2.ConfigPath())

	require.ErrorIs(t, WriteSettings(e2, []byte(`{}`)), ErrSettingsPath)

	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "keep", string(data), "the file a link points at is not written")
}
