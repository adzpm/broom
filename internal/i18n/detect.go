package i18n

import (
	"strings"

	"golang.org/x/text/language"
)

// EnvVar names the environment variable that chooses the language, as
// --lang does.
const EnvVar = "BROOM_LANG"

// Auto is the setting that lets the system decide the language.
const Auto = "auto"

// Sources are the places the language may come from, in the order they
// are asked.
type Sources struct {
	// Flag is the value of --lang.
	Flag string
	// Setting is the language of the configuration ("" or Auto: none).
	Setting string
	// Getenv reads the environment: BROOM_LANG, LC_ALL, LC_MESSAGES,
	// LANG.
	Getenv func(string) string
	// AppleLanguages are the languages of macOS, preferred first.
	AppleLanguages func() []string
}

// Where says which source decided the language.
type Where string

// The sources, as Detect reports them.
const (
	FromFlag    Where = "--lang"
	FromEnv     Where = EnvVar
	FromSetting Where = "setting"
	FromLocale  Where = "locale"
	FromSystem  Where = "macOS"
	FromDefault Where = "default"
)

// Detect decides the language: --lang or BROOM_LANG, then the setting,
// then LC_ALL, LC_MESSAGES and LANG, then the languages of macOS, then
// English. The first that names a language broom has a catalog for
// wins; one it has none for is passed over.
func Detect(src Sources) (string, Where) {
	getenv := src.Getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}

	explicit := []struct {
		value string
		where Where
	}{
		{src.Flag, FromFlag},
		{getenv(EnvVar), FromEnv},
		{src.Setting, FromSetting},
	}

	for _, c := range explicit {
		if tag := Match(c.value); tag != "" {
			return tag, c.where
		}
	}

	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if tag := Match(getenv(name)); tag != "" {
			return tag, FromLocale
		}
	}

	if src.AppleLanguages != nil {
		for _, l := range src.AppleLanguages() {
			if tag := Match(l); tag != "" {
				return tag, FromSystem
			}
		}
	}

	return Source, FromDefault
}

// Match finds the catalog for a language as a locale or a tag names
// it: "ru_RU.UTF-8", "pt-PT", "zh_TW", "zh-Hant-HK", "en". Traditional
// Chinese (Hant, Taiwan, Hong Kong, Macau) is zh-Hant, other Chinese
// zh-Hans, and every Portuguese pt-BR. It returns "" for none, for C
// and POSIX, and for a language without a catalog.
func Match(locale string) string {
	load()

	name := strings.TrimSpace(locale)

	// The pseudo-languages are taken as they are spelled.
	for _, p := range []string{Pseudo, PseudoWide} {
		if strings.EqualFold(name, p) {
			return p
		}
	}

	tag, ok := parseLocale(name)
	if !ok {
		return ""
	}

	return have(canonical(tag))
}

// parseLocale reads a locale or a tag: "ru_RU.UTF-8@euro" is ru-RU (the
// encoding and the modifier say nothing of the language). C, POSIX and
// auto name no language.
func parseLocale(locale string) (language.Tag, bool) {
	name := strings.TrimSpace(locale)
	if i := strings.IndexAny(name, ".@"); i >= 0 {
		name = name[:i]
	}

	name = strings.ReplaceAll(name, "_", "-")

	switch strings.ToUpper(name) {
	case "", "C", "POSIX", strings.ToUpper(Auto):
		return language.Und, false
	}

	tag, err := language.Parse(name)
	if err != nil {
		// "en-XYZ123" is no tag; its language may still be one.
		tag, err = language.Parse(strings.SplitN(name, "-", 2)[0]) //nolint:mnd // language and the rest
	}

	return tag, err == nil
}

// canonical is the catalog name of a language.
func canonical(tag language.Tag) string {
	base, _ := tag.Base()
	script, _ := tag.Script()
	region, _ := tag.Region()

	switch base.String() {
	case "zh":
		switch {
		case script.String() == "Hant":
			return Traditional
		case script.String() == "Hans":
			return Simplified
		}

		switch region.String() {
		case "TW", "HK", "MO":
			return Traditional
		}

		return Simplified
	case "pt":
		return "pt-BR"
	default:
		return base.String()
	}
}

func have(tag string) string {
	if catalogs[tag] != nil {
		return tag
	}

	return ""
}
