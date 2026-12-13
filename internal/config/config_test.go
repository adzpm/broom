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

func writeLegacy(t *testing.T, e env.Env, content string) string {
	t.Helper()

	path := filepath.Join(e.LegacyConfigDirs[0], "config.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))

	return path
}

func TestMissingFileIsTheDefault(t *testing.T) {
	cfg := Load(envtest.New(t))

	assert.Empty(t, cfg.Problems)
	assert.Empty(t, cfg.Path)
	assert.True(t, cfg.Enabled("anything"))
	assert.False(t, cfg.Excludes("/anything"))
	assert.False(t, cfg.Degraded())
}

func TestLoad(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{"version": 1, "language": "ru", "motion": "off",
		"exclude": ["~/Library/Caches/keep/", "/opt/data"], "rules": {"trash": false, "npm-cache": true},
		"modules": {"large": {"min-size": "1GB"}}}`)

	cfg := Load(e)
	require.Empty(t, cfg.Problems)
	assert.Equal(t, e.ConfigPath(), cfg.Path)
	assert.Equal(t, "ru", cfg.Language)
	assert.Equal(t, MotionOff, cfg.Motion)
	assert.Equal(t, map[string]string{"min-size": "1GB"}, cfg.Module("large"))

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

// A file without a version is one of an earlier broom, or written by
// hand: its fields are the same.
func TestAFileWithoutAVersionIsTheCurrentOne(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{"exclude": ["/opt/data"]}`)

	cfg := Load(e)
	assert.Empty(t, cfg.Problems)
	assert.Equal(t, []string{"/opt/data"}, cfg.Exclude)
	assert.False(t, cfg.ReadOnly)
}

// A broken file never stops broom: what can be read of it is used,
// the rest is the default, and every problem is a warning. What may
// have protected a path and was lost makes the configuration degraded.
func TestABrokenFileFallsBackAndSaysSo(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		is         error
		protective bool
		exclude    []string
	}{
		{"not json", `exclude: []`, ErrNotJSON, true, nil},
		{"not an object", `[]`, ErrNotJSON, true, nil},
		{"empty", ``, ErrNotJSON, true, nil},
		{"unknown field", `{"excludes": [], "exclude": ["/opt/a"]}`, ErrUnknownSetting, true, []string{"/opt/a"}},
		{
			"relative exclusion", `{"exclude": ["Library/Caches", "/opt/a"]}`, ErrRelativeExclusion, true,
			[]string{"/opt/a"},
		},
		{"exclusion of the wrong kind", `{"exclude": [1, "/opt/a"]}`, ErrBadValue, true, []string{"/opt/a"}},
		{"exclusions of the wrong kind", `{"exclude": "/opt/a"}`, ErrBadValue, true, nil},
		{
			"rule of the wrong kind", `{"rules": {"trash": "off"}, "exclude": ["/opt/a"]}`, ErrBadValue, true,
			[]string{"/opt/a"},
		},
		{"bad motion", `{"motion": "fast", "exclude": ["/opt/a"]}`, ErrBadMotion, false, []string{"/opt/a"}},
		{"unknown language", `{"language": "xx", "exclude": ["/opt/a"]}`, ErrBadLanguage, false, []string{"/opt/a"}},
		{"bad version", `{"version": "one", "exclude": ["/opt/a"]}`, ErrBadValue, false, []string{"/opt/a"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := envtest.New(t)
			write(t, e, c.content)

			cfg := Load(e)
			require.NotEmpty(t, cfg.Problems)
			require.ErrorIs(t, cfg.Problems[0].Err, c.is)
			assert.Contains(t, cfg.Problems[0].Err.Error(), e.ConfigPath(), "the warning names the file")
			assert.Equal(t, c.protective, cfg.Degraded())
			assert.Equal(t, c.exclude, cfg.Exclude, "what could be read counts")

			if c.protective {
				require.ErrorIs(t, cfg.Protective(), c.is)
				require.ErrorIs(t, Save(e, cfg), ErrLossy, "what could not be read is not written over")
			}
		})
	}
}

func TestAnUnreadableFileIsDegraded(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{}`)
	require.NoError(t, os.Chmod(e.ConfigPath(), 0o000))
	t.Cleanup(func() { _ = os.Chmod(e.ConfigPath(), 0o600) })

	if os.Getuid() == 0 {
		t.Skip("root reads every file")
	}

	cfg := Load(e)
	require.Len(t, cfg.Problems, 1)
	require.ErrorIs(t, cfg.Problems[0].Err, ErrUnreadable)
	assert.True(t, cfg.Degraded())
}

// A file of a newer broom: what it excludes and switches off counts,
// nothing else is guessed at, and it is not saved over.
func TestAFileOfANewerVersionIsReadForWhatProtectsAndNotSavedOver(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{"version": 7, "exclude": ["/opt/a"], "rules": {"trash": false}, "motion": "off", "shiny": true}`)

	cfg := Load(e)
	require.Len(t, cfg.Problems, 1, "the unknown field of a newer version is no problem of its own")
	require.ErrorIs(t, cfg.Problems[0].Err, ErrNewer)
	assert.True(t, cfg.ReadOnly)
	assert.True(t, cfg.Degraded(), "what else it protects is not known")
	assert.Equal(t, []string{"/opt/a"}, cfg.Exclude)
	assert.False(t, cfg.Enabled("trash"))
	assert.Empty(t, cfg.Motion)

	require.ErrorIs(t, Save(e, cfg), ErrReadOnly)

	data, err := os.ReadFile(e.ConfigPath())
	require.NoError(t, err)
	assert.Contains(t, string(data), `"version": 7`, "untouched")
}

func TestUnknownRuleInTheConfigurationIsAProtectiveProblem(t *testing.T) {
	e := envtest.New(t)
	write(t, e, `{"rules": {"user_caches": false, "trash": false, "user-log": true}}`)

	cfg := Load(e)
	require.Empty(t, cfg.Problems)

	cfg.CheckRules([]string{"user-caches", "user-logs", "trash"})
	require.Len(t, cfg.Problems, 1)
	require.ErrorIs(t, cfg.Problems[0].Err, ErrUnknownRule)
	assert.Contains(t, cfg.Problems[0].Err.Error(), "user-log, user_caches", "every unknown rule is named")
	assert.Contains(t, cfg.Problems[0].Err.Error(), e.ConfigPath())
	assert.True(t, cfg.Degraded(), "a misspelled rule stays on: that may cost data")

	ok := Load(e)
	ok.CheckRules([]string{"user_caches", "user-log", "trash"})
	assert.Empty(t, ok.Problems)
}

func TestExclusionThatIsAPatternProtectsNothingAndSaysSo(t *testing.T) {
	for _, exclusion := range []string{
		"~/Library/Caches/com.example.*", "~/Library/Caches/?", "~/Library/Caches/[ab]",
	} {
		e := envtest.New(t)
		write(t, e, `{"exclude": ["`+exclusion+`"]}`)

		cfg := Load(e)
		require.Len(t, cfg.Problems, 1, exclusion)
		require.ErrorIs(t, cfg.Problems[0].Err, ErrExclusionPattern, exclusion)
		assert.True(t, cfg.Degraded())
		assert.Empty(t, cfg.Exclude)
	}
}

func TestExclusionsThatNameNothingAreReported(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.HomePath("Library", "Caches", "pip"))
	write(t, e, `{"exclude": ["~/Library/Caches/pip", "~/Library/Cache/pip"]}`)

	cfg := Load(e)
	require.Empty(t, cfg.Problems)

	assert.Equal(t, []string{e.HomePath("Library", "Cache", "pip")}, cfg.Missing())
}
