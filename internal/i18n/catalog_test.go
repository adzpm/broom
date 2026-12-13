package i18n

import (
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// formsNeeded are the plural forms a language uses, by CLDR: those of
// the whole numbers, and of numbers with one or two decimal places.
func formsNeeded(lang language.Tag) []plural.Form {
	seen := map[plural.Form]bool{}

	for i := range 1000 {
		seen[plural.Cardinal.MatchPlural(lang, i, 0, 0, 0, 0)] = true
		seen[plural.Cardinal.MatchPlural(lang, i, 1, 1, i%10, i%10)] = true
		seen[plural.Cardinal.MatchPlural(lang, i, 2, 2, i%100, i%100)] = true
	}

	out := make([]plural.Form, 0, len(seen))
	for f := range seen {
		out = append(out, f)
	}

	slices.Sort(out)

	return out
}

func TestEveryCatalogParsesAndNamesItsLanguage(t *testing.T) {
	cats := Catalogs()
	require.Contains(t, cats, Source)

	for tag, cat := range cats {
		assert.Contains(t, Languages, tag, "%s.toml is a language broom is meant to speak", tag)
		assert.True(t, cat.Has(NameKey), "%s names itself", tag)
		assert.NotEqual(t, tag, Name(tag), "%s has a name of its own", tag)
	}
}

func TestEveryKeyOfACatalogIsInEnglish(t *testing.T) {
	en := Catalogs()[Source]

	for tag, cat := range Catalogs() {
		for _, key := range cat.Keys() {
			if !assert.True(t, en.Has(key), "%s.toml: %s is not in en.toml", tag, key) {
				continue
			}

			assert.Equal(t, en.Plural(key), cat.Plural(key),
				"%s.toml: %s is a plural text in one catalog and a plain one in the other", tag, key)
		}
	}
}

func TestPlaceholdersMatchEnglish(t *testing.T) {
	en := Catalogs()[Source]

	for tag, cat := range Catalogs() {
		for _, key := range cat.Keys() {
			if !en.Has(key) {
				continue
			}

			want := unionOfPlaceholders(en.Forms(key))

			for form, text := range cat.Forms(key) {
				got := Placeholders(text)

				// A form for exactly one may say "one" in words
				// rather than the number.
				need := want
				if cat.Plural(key) && form != plural.Other && form != plural.Few && form != plural.Many {
					need = without(want, "count")
				}

				assert.Subset(t, want, got, "%s.toml: %s (%s) has a placeholder English does not",
					tag, key, FormName(form))
				assert.Subset(t, got, need, "%s.toml: %s (%s) drops a placeholder", tag, key, FormName(form))
			}
		}
	}
}

func unionOfPlaceholders(forms map[plural.Form]string) []string {
	var out []string

	for _, text := range forms {
		for _, p := range Placeholders(text) {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}

	sort.Strings(out)

	return out
}

func without(list []string, item string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(s string) bool { return s == item })
}

func TestEveryPluralTextHasTheFormsItsLanguageNeeds(t *testing.T) {
	for tag, cat := range Catalogs() {
		need := formsNeeded(cat.Lang)

		for _, key := range cat.Keys() {
			if !cat.Plural(key) {
				continue
			}

			forms := cat.Forms(key)
			for _, f := range need {
				assert.Contains(t, forms, f, "%s.toml: %s lacks the form %q", tag, key, FormName(f))
			}

			for f := range forms {
				assert.Contains(t, need, f, "%s.toml: %s has the form %q, which %s does not use",
					tag, key, FormName(f), tag)
			}
		}
	}
}

func TestRussianNeedsFourFormsAndJapaneseOne(t *testing.T) {
	names := func(fs []plural.Form) []string {
		out := make([]string, 0, len(fs))
		for _, f := range fs {
			out = append(out, FormName(f))
		}

		sort.Strings(out)

		return out
	}

	assert.Equal(t, []string{"few", "many", "one", "other"}, names(formsNeeded(language.Russian)))
	assert.Equal(t, []string{"one", "other"}, names(formsNeeded(language.English)))
	assert.Equal(t, []string{"other"}, names(formsNeeded(language.Japanese)))
	assert.Equal(t, []string{"few", "many", "one", "other"}, names(formsNeeded(language.Polish)))
}

func TestNoTextIsEmpty(t *testing.T) {
	for tag, cat := range Catalogs() {
		for _, key := range cat.Keys() {
			for form, text := range cat.Forms(key) {
				assert.NotEmpty(t, strings.TrimSpace(text), "%s.toml: %s (%s) is empty", tag, key, FormName(form))
			}
		}
	}
}

func TestEnglishIsComplete(t *testing.T) {
	en := Catalogs()[Source]

	for _, key := range en.Keys() {
		if en.Plural(key) {
			forms := en.Forms(key)
			assert.Contains(t, forms, plural.One, key)
			assert.Contains(t, forms, plural.Other, key)
		}
	}
}

// TestShippedCatalogsAreComplete holds the catalogs that are meant to
// be whole to it: every key of English is translated.
func TestShippedCatalogsAreComplete(t *testing.T) {
	en := Catalogs()[Source]

	for _, tag := range complete {
		cat := Catalogs()[tag]
		require.NotNil(t, cat, tag)

		var missing []string

		for _, key := range en.Keys() {
			if !cat.Has(key) {
				missing = append(missing, key)
			}
		}

		assert.Empty(t, missing, "%s.toml lacks these keys", tag)
	}
}

// complete are the catalogs that translate every key. A language joins
// when its catalog is whole.
var complete = []string{
	"en", "ru", "de", "nl", "sv", "pl", "cs", "es", "pt-BR",
	"fr", "it", "ro", "id", "vi", "th", "hi", "bn",
	"tr", "uk", "el", "hu",
	"zh-Hans", "zh-Hant", "ja", "ko",
}
