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
// are read: the file in ~/.config/broom is found when XDG_CONFIG_HOME
// points elsewhere, and the other way round.
func TestConfigurationIsFoundWhereverXDGPoints(t *testing.T) {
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

	cfg, err := Load(e)
	require.NoError(t, err)
	require.Len(t, cfg.Exclude, 1, "read without the variable")
	assert.Equal(t, filepath.Join(dir, "config.json"), cfg.Path)

	// The same user, the same file, a shell that sets XDG_CONFIG_HOME.
	xdg := filepath.Join(home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)

	e, err = env.System()
	require.NoError(t, err)

	cfg, err = Load(e)
	require.NoError(t, err)
	require.Len(t, cfg.Exclude, 1, "the exclusion in ~/.config/broom is still honored")
	assert.Equal(t, filepath.Join(dir, "config.json"), cfg.Path)

	// A file in both places is ambiguous, and an error.
	require.NoError(t, os.MkdirAll(filepath.Join(xdg, "broom"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(xdg, "broom", "config.json"), []byte(`{}`), 0o600))

	_, err = Load(e)
	require.ErrorIs(t, err, ErrTwoFiles)

	// Only the one under XDG_CONFIG_HOME: that one is read.
	require.NoError(t, os.Rename(filepath.Join(dir, "config.json"), filepath.Join(dir, "config.json.off")))

	cfg, err = Load(e)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(xdg, "broom", "config.json"), cfg.Path)
}

func TestExclusionThatIsAPatternIsAnError(t *testing.T) {
	for _, exclusion := range []string{
		"~/Library/Caches/com.example.*", "~/Library/Caches/?", "~/Library/Caches/[ab]",
	} {
		e := envtest.New(t)
		write(t, e, `{"exclude": ["`+exclusion+`"]}`)

		_, err := Load(e)
		require.ErrorIs(t, err, ErrExclusionPattern, exclusion)
	}
}

func TestUnknownRuleInTheConfigurationIsAnError(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{"rules": {"user_caches": false, "trash": false, "user-log": true}}`)

	cfg, err := Load(e)
	require.NoError(t, err)

	err = cfg.Validate([]string{"user-caches", "user-logs", "trash"})
	require.ErrorIs(t, err, ErrUnknownRule)
	assert.Contains(t, err.Error(), "user-log, user_caches", "every unknown rule is named")
	assert.Contains(t, err.Error(), e.ConfigPath())

	require.NoError(t, cfg.Validate([]string{"user_caches", "user-log", "trash"}))
	require.NoError(t, Config{}.Validate(nil))
}

func TestExclusionsThatNameNothingAreReported(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.HomePath("Library", "Caches", "pip"))
	write(t, e, `{"exclude": ["~/Library/Caches/pip", "~/Library/Cache/pip"]}`)

	cfg, err := Load(e)
	require.NoError(t, err)

	assert.Equal(t, []string{e.HomePath("Library", "Cache", "pip")}, cfg.Missing())
}
