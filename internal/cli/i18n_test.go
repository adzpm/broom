package cli

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
)

// runIn runs the command line with locale variables and the languages
// of macOS.
func runIn(t *testing.T, e env.Env, vars map[string]string, apple []string, args ...string) (string, error) {
	t.Helper()

	t.Cleanup(func() { _ = i18n.Set(i18n.Source) })

	var out bytes.Buffer

	root := New(WithEnv(e), WithOutput(&out), WithInput(strings.NewReader(""), false),
		WithLocale(func(k string) string { return vars[k] }, apple)).Root()
	root.ErrWriter = &out

	err := root.Run(context.Background(), append([]string{"broom"}, args...))

	return out.String(), err
}

func TestTheLanguageComesFromTheFlagTheEnvironmentTheSettingOrMacOS(t *testing.T) {
	e := fixture(t)

	out, err := runIn(t, e, nil, nil, "--lang", "ru", "scan")
	require.NoError(t, err)
	assert.Contains(t, out, "Кэши программ", "rule titles are shown translated")
	assert.Contains(t, out, "КБ", "and sizes in Russian units")

	out, err = runIn(t, e, map[string]string{i18n.EnvVar: "ru"}, nil, "scan")
	require.NoError(t, err)
	assert.Contains(t, out, "Найдено")

	out, err = runIn(t, e, map[string]string{"LANG": "ru_RU.UTF-8"}, nil, "scan")
	require.NoError(t, err)
	assert.Contains(t, out, "Найдено")

	out, err = runIn(t, e, map[string]string{"LANG": "C"}, []string{"ru-RU", "en-US"}, "scan")
	require.NoError(t, err)
	assert.Contains(t, out, "Найдено", "the languages of macOS come after the locale")

	out, err = runIn(t, e, map[string]string{"LANG": "ru_RU.UTF-8"}, nil, "--lang", "en", "scan")
	require.NoError(t, err)
	assert.Contains(t, out, "Found", "the flag wins")

	require.NoError(t, config.Save(e, config.Config{Language: "ru"}))

	out, err = runIn(t, e, map[string]string{"LANG": "en_US.UTF-8"}, nil, "scan")
	require.NoError(t, err)
	assert.Contains(t, out, "Найдено", "the setting wins over the locale")

	_, err = runIn(t, e, nil, nil, "--lang", "xx", "scan")
	require.ErrorIs(t, err, ErrUnknownLanguage)
}

// JSON stays English whatever the language: it is for programs.
func TestJSONStaysEnglish(t *testing.T) {
	e := fixture(t)

	out, err := runIn(t, e, nil, nil, "--lang", "ru", "rules", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, `"title": "Application caches"`)
	assert.NotContains(t, out, "Кэш")
}

func TestConfigCommandShowsAndChangesTheSettings(t *testing.T) {
	e := fixture(t)

	out, err := run(t, e, "", false, "config", "path")
	require.NoError(t, err)
	assert.Equal(t, e.ConfigPath()+"\n", out)

	out, err = run(t, e, "", false, "config", "get")
	require.NoError(t, err)
	assert.Contains(t, out, "Settings: none saved yet")
	assert.Contains(t, out, "language")
	assert.Contains(t, out, "large.min-size")
	assert.Contains(t, out, "rule.user-caches")

	for _, kv := range [][2]string{
		{"language", "ru"}, {"motion", "off"}, {"exclude.add", "~/Projects/keep"}, {"rule.trash", "off"},
		{"large.min-size", "1GB"}, {"duplicates.min-size", "5MB"},
	} {
		_, err = run(t, e, "", false, "config", "set", kv[0], kv[1])
		require.NoError(t, err, kv)
	}

	cfg := config.Load(e)
	assert.Equal(t, "ru", cfg.Language)
	assert.Equal(t, config.MotionOff, cfg.Motion)
	assert.Equal(t, []string{e.HomePath("Projects", "keep")}, cfg.Exclude)
	assert.False(t, cfg.Enabled("trash"))
	assert.Equal(t, "1GB", cfg.Module("large")["min-size"])
	assert.Equal(t, int64(5_000_000), cfg.Duplicates.MinSize)

	out, err = run(t, e, "", false, "--lang", "en", "config", "get", "motion")
	require.NoError(t, err)
	assert.Equal(t, "off\n", out)

	fi, err := os.Stat(e.ConfigPath())
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fi.Mode().Perm())

	for _, kv := range [][2]string{
		{"language", "xx"}, {"motion", "fast"}, {"exclude.add", "~/a/*"}, {"rule.nope", "off"},
		{"large.min-size", "huge"}, {"nothing", "1"}, {"rule.trash", "maybe"},
	} {
		_, err = run(t, e, "", false, "config", "set", kv[0], kv[1])
		require.Error(t, err, kv)
	}

	_, err = run(t, e, "", false, "config", "set", "exclude.remove", "~/Projects/keep")
	require.NoError(t, err)
	assert.Empty(t, config.Load(e).Exclude)
}

// Every text of --help is in the catalog, so that it is translated.
func TestEveryHelpTextCanBeTranslated(t *testing.T) {
	var walk func(c *cli.Command)

	check := func(text string) {
		if text != "" {
			assert.True(t, i18n.HasText(text), "not under data. in en.toml: %q", text)
		}
	}

	walk = func(c *cli.Command) {
		check(c.Usage)
		check(c.Description)

		for _, f := range c.Flags {
			switch f := f.(type) {
			case *cli.StringFlag:
				check(f.Usage)
			case *cli.BoolFlag:
				check(f.Usage)
			case *cli.IntFlag:
				check(f.Usage)
			case *cli.StringSliceFlag:
				check(f.Usage)
			}
		}

		for _, s := range c.Commands {
			walk(s)
		}
	}

	_ = i18n.Set(i18n.Source)

	walk(New(WithEnv(envtest.New(t))).Root())
}
