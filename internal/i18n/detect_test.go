package i18n

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLocalesFindTheirCatalog(t *testing.T) {
	cases := map[string]string{
		"ru_RU.UTF-8": "ru", "ru": "ru", "en_US.UTF-8": "en", "en-GB": "en", "C": "", "POSIX": "",
		"": "", "auto": "", "xx_YY": "", "ru_RU@euro": "ru", "en-XA": Pseudo, "en-xw": PseudoWide,
	}

	for locale, want := range cases {
		assert.Equal(t, want, Match(locale), locale)
	}
}

func TestChineseAndPortugueseMapToTheirCatalogs(t *testing.T) {
	cases := map[string]string{
		"zh_TW": "zh-Hant", "zh_HK.UTF-8": "zh-Hant", "zh-Hant": "zh-Hant", "zh-MO": "zh-Hant",
		"zh-Hant-HK": "zh-Hant", "zh_CN": "zh-Hans", "zh": "zh-Hans", "zh-Hans-SG": "zh-Hans",
		"zh-SG": "zh-Hans", "pt_PT": "pt-BR", "pt": "pt-BR", "pt-BR": "pt-BR",
	}

	for locale, want := range cases {
		tag, ok := parseLocale(locale)
		if assert.True(t, ok, locale) {
			assert.Equal(t, want, canonical(tag), locale)
		}
	}
}

func TestDetectionOrder(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(k string) string { return vars[k] }
	}
	apple := func() []string { return []string{"eo-001", "ru-RU", "en-RU"} }

	cases := []struct {
		name  string
		src   Sources
		tag   string
		where Where
	}{
		{"flag first", Sources{Flag: "en", Setting: "ru", Getenv: env(map[string]string{EnvVar: "ru"})}, "en", FromFlag},
		{"then BROOM_LANG", Sources{Setting: "en", Getenv: env(map[string]string{EnvVar: "ru"})}, "ru", FromEnv},
		{
			"then the setting", Sources{Setting: "ru", Getenv: env(map[string]string{"LANG": "en_US.UTF-8"})}, "ru",
			FromSetting,
		},
		{"auto passes", Sources{Setting: Auto, Getenv: env(map[string]string{"LANG": "ru_RU.UTF-8"})}, "ru", FromLocale},
		{"LC_ALL over LANG", Sources{Getenv: env(map[string]string{"LC_ALL": "ru_RU", "LANG": "en_US"})}, "ru", FromLocale},
		{
			"LC_MESSAGES over LANG",
			Sources{Getenv: env(map[string]string{"LC_MESSAGES": "en_US", "LANG": "ru_RU"})}, "en", FromLocale,
		},
		{"C passes to macOS", Sources{Getenv: env(map[string]string{"LANG": "C"}), AppleLanguages: apple}, "ru", FromSystem},
		{"nothing: English", Sources{}, "en", FromDefault},
		{"unknown flag passes", Sources{Flag: "xx", Setting: "ru"}, "ru", FromSetting},
	}

	for _, c := range cases {
		tag, where := Detect(c.src)
		assert.Equal(t, c.tag, tag, c.name)
		assert.Equal(t, c.where, where, c.name)
	}
}
