// Package i18n is the language broom speaks: the catalogs of its
// texts, one file per language in catalog/, and the few functions the
// rest of the program asks for a text.
//
//	i18n.T("home.lead")                          // a text
//	i18n.T("config.saved", "path", p)            // with a placeholder
//	i18n.N("flow.selected", n, "size", s)        // a count: one, few, many, other
//	i18n.Text(rule.Title)                        // a text the code holds in English
//
// English (catalog/en.toml) is the source: every key exists there, and
// a key a catalog lacks is said in English. Plural forms follow the
// rules of the Unicode CLDR for each language (golang.org/x/text), so a
// catalog gives exactly the forms its language has: English one and
// other, Russian one, few, many and other, Japanese other alone.
//
// Placeholders are {name}. A number passed for one is written the way
// the language writes numbers (1,234 in English, 1 234 in Russian).
//
// What the code holds in English because it is data as well as text
// (the titles of rules, the notes of findings, the reasons of errors:
// JSON output and the removal log keep them in English) is translated
// where it is shown, by Text, which finds the English text among the
// keys under "data." and gives its translation.
//
// The language is one for the whole program, set at start (Set) and
// when the settings change it. Reading it is safe from any goroutine.
package i18n

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/BurntSushi/toml"
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// Source is the language every key exists in, and the one a missing
// text falls back to.
const Source = "en"

// DataPrefix starts the keys of texts the code holds in English (see
// Text).
const DataPrefix = "data."

// NameKey is the key of the language's own name, as the settings list
// it: "English", "Русский".
const NameKey = "language.name"

// ErrUnknownLanguage is returned for a language broom has no catalog
// for.
var ErrUnknownLanguage = errors.New("no catalog for this language")

//go:embed catalog/*.toml
var files embed.FS

// Languages are the languages broom is meant to speak, in the order
// the settings list them after English. A language is offered once
// its catalog is in catalog/.
var Languages = []string{
	"en", Simplified, "es", "hi", "pt-BR", "bn", "ru", "ja", "vi", "tr", "ko", "fr", "de",
	"id", "it", Traditional, "pl", "uk", "th", "nl", "ro", "cs", "sv", "el", "hu",
}

// The two catalogs of Chinese.
const (
	Simplified  = "zh-Hans"
	Traditional = "zh-Hant"
)

// entry is one text of a catalog: a plain one, or one per plural
// form.
type entry struct {
	text  string
	forms map[plural.Form]string
}

func (m entry) plural() bool { return m.forms != nil }

// Catalog is the texts of one language.
type Catalog struct {
	// Tag is the BCP 47 tag of the language: "ru", "zh-Hans".
	Tag string
	// Lang is the tag as golang.org/x/text knows it.
	Lang     language.Tag
	messages map[string]entry
}

var (
	loadOnce sync.Once
	catalogs map[string]*Catalog
	errLoad  error
)

// load reads every embedded catalog, once.
func load() {
	loadOnce.Do(func() {
		catalogs, errLoad = parseAll(files)
	})

	if errLoad != nil {
		// A broken catalog is a mistake of the build, caught by the
		// tests; the program cannot say anything without one.
		panic(errLoad)
	}
}

func parseAll(fsys fs.FS) (map[string]*Catalog, error) {
	names, err := fs.Glob(fsys, "catalog/*.toml")
	if err != nil {
		return nil, err
	}

	out := make(map[string]*Catalog, len(names))

	for _, name := range names {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}

		tag := strings.TrimSuffix(path.Base(name), ".toml")

		cat, err := Parse(tag, data)
		if err != nil {
			return nil, err
		}

		out[tag] = cat
	}

	if out[Source] == nil {
		return nil, fmt.Errorf("i18n: %w: the source catalog %s.toml is missing", ErrUnknownLanguage, Source)
	}

	return out, nil
}

// Parse reads the catalog of one language from its TOML text.
func Parse(tag string, data []byte) (*Catalog, error) {
	lang, err := language.Parse(tag)
	if err != nil {
		return nil, fmt.Errorf("i18n: catalog %s: %w", tag, err)
	}

	var raw map[string]any

	err = toml.Unmarshal(data, &raw)
	if err != nil {
		return nil, fmt.Errorf("i18n: catalog %s: %w", tag, err)
	}

	cat := &Catalog{Tag: tag, Lang: lang, messages: map[string]entry{}}

	err = flatten("", raw, cat.messages)
	if err != nil {
		return nil, fmt.Errorf("i18n: catalog %s: %w", tag, err)
	}

	return cat, nil
}

// formNames are the plural forms by the names a catalog gives them.
var formNames = map[string]plural.Form{
	"zero": plural.Zero, "one": plural.One, "two": plural.Two,
	"few": plural.Few, "many": plural.Many, "other": plural.Other,
}

// FormName is the name a catalog gives a plural form.
func FormName(f plural.Form) string {
	for name, form := range formNames {
		if form == f {
			return name
		}
	}

	return "other"
}

var errBadEntry = errors.New("an entry is neither a text nor a table of texts")

// flatten turns nested tables into keys joined by dots. A table whose
// keys are all plural forms, "other" among them, is one plural text.
func flatten(prefix string, raw map[string]any, out map[string]entry) error {
	for k, v := range raw {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}

		switch v := v.(type) {
		case string:
			out[key] = entry{text: v}
		case map[string]any:
			if forms, ok := pluralForms(v); ok {
				out[key] = entry{forms: forms}

				continue
			}

			err := flatten(key, v, out)
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("%w: %s", errBadEntry, key)
		}
	}

	return nil
}

func pluralForms(table map[string]any) (map[plural.Form]string, bool) {
	if _, ok := table["other"]; !ok {
		return nil, false
	}

	forms := make(map[plural.Form]string, len(table))

	for name, v := range table {
		form, known := formNames[name]
		text, isText := v.(string)

		if !known || !isText {
			return nil, false
		}

		forms[form] = text
	}

	return forms, true
}

// Keys lists the keys of the catalog, sorted.
func (c *Catalog) Keys() []string {
	keys := make([]string, 0, len(c.messages))
	for k := range c.messages {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return keys
}

// Plural reports whether the key is a text with plural forms.
func (c *Catalog) Plural(key string) bool { return c.messages[key].plural() }

// Forms returns the texts of a key by plural form: one entry, Other,
// for a plain text.
func (c *Catalog) Forms(key string) map[plural.Form]string {
	m, ok := c.messages[key]
	if !ok {
		return nil
	}

	if !m.plural() {
		return map[plural.Form]string{plural.Other: m.text}
	}

	return m.forms
}

// Has reports whether the catalog has the key.
func (c *Catalog) Has(key string) bool {
	_, ok := c.messages[key]

	return ok
}

// Catalogs returns the catalog of every language broom has one for.
func Catalogs() map[string]*Catalog {
	load()

	return catalogs
}

// Available lists the languages that have a catalog, English first,
// then in the order of Languages.
func Available() []string {
	load()

	var out []string

	for _, tag := range Languages {
		if catalogs[tag] != nil {
			out = append(out, tag)
		}
	}

	for tag := range catalogs {
		if !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}

	return out
}

// Name is the language's own name, as its speakers write it.
func Name(tag string) string {
	load()

	if c := catalogs[tag]; c != nil {
		if m, ok := c.messages[NameKey]; ok && m.text != "" {
			return m.text
		}
	}

	return tag
}

// state is the language in force.
type state struct {
	tag    string
	cat    *Catalog
	pseudo pseudo
	num    numbers
}

var current atomic.Pointer[state]

// Set makes a language the one broom speaks. It takes a tag that has
// a catalog, or one of the pseudo-languages that check the layout
// (Pseudo, PseudoWide).
func Set(tag string) error {
	load()

	s := &state{tag: tag}

	switch tag {
	case Pseudo:
		s.cat, s.pseudo = catalogs[Source], pseudoLong
	case PseudoWide:
		s.cat, s.pseudo = catalogs[Source], pseudoWide
	default:
		s.cat = catalogs[tag]
		if s.cat == nil {
			return fmt.Errorf("%w: %q", ErrUnknownLanguage, tag)
		}
	}

	s.num = newNumbers(s.cat.Lang)
	current.Store(s)
	resetTextCache()

	return nil
}

func now() *state {
	if s := current.Load(); s != nil {
		return s
	}

	load()

	s := &state{tag: Source, cat: catalogs[Source], num: newNumbers(language.English)}
	current.CompareAndSwap(nil, s)

	return current.Load()
}

// Lang is the tag of the language in force.
func Lang() string { return now().tag }

// T returns the text of a key in the language in force, with its
// placeholders filled from args: name, value, name, value.
func T(key string, args ...any) string { return tr(key, args...) }

// tr is T for a key the code computes: the size units, the months.
func tr(key string, args ...any) string {
	s := now()

	text, ok := lookup(s, key, plural.Other, false)
	if !ok {
		return key
	}

	return s.finish(fill(text, args, s))
}

// Integer is any type a count can have.
type Integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

// N returns the text of a plural key for count, in the form the
// language uses for it, with {count} written as the language writes
// numbers and the other placeholders filled from args.
func N[C Integer](key string, count C, args ...any) string {
	s := now()
	n := int64(count)

	text, ok := lookup(s, key, formOf(s.cat.Lang, n), true)
	if !ok {
		return key
	}

	all := append([]any{"count", n}, args...)

	return s.finish(fill(text, all, s))
}

// formOf is the plural form of an integer in a language.
func formOf(lang language.Tag, n int64) plural.Form {
	if n < 0 {
		n = -n
	}

	// The rules only look at the last digits of a large number.
	const big = 1_000_000

	i := int(n % big)
	if n >= big {
		i += big
	}

	return plural.Cardinal.MatchPlural(lang, i, 0, 0, 0, 0)
}

// lookup finds a key in the catalog in force, falling back to English.
func lookup(s *state, key string, form plural.Form, counted bool) (string, bool) {
	for _, cat := range []*Catalog{s.cat, catalogs[Source]} {
		m, ok := cat.messages[key]
		if !ok {
			continue
		}

		if !m.plural() {
			return m.text, true
		}

		if text, ok := m.forms[form]; ok {
			return text, true
		}

		if !counted {
			return m.forms[plural.Other], true
		}

		if cat != catalogs[Source] {
			// A form the catalog lacks: English rather than a
			// wrong form.
			continue
		}

		return m.forms[plural.Other], true
	}

	return "", false
}

// Has reports whether English has the key.
func Has(key string) bool {
	load()

	return catalogs[Source].Has(key)
}

// placeholder matches {name} in a text.
var placeholder = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)

// Placeholders lists the names of the placeholders of a text, sorted
// and once each.
func Placeholders(text string) []string {
	var out []string

	for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}

	sort.Strings(out)

	return out
}

// fill puts the values of args into the placeholders of text. A
// placeholder without a value stays as it is.
func fill(text string, args []any, s *state) string {
	if len(args) == 0 || !strings.Contains(text, "{") {
		return text
	}

	values := make(map[string]string, len(args)/2) //nolint:mnd // pairs

	for i := 0; i+1 < len(args); i += 2 {
		name, ok := args[i].(string)
		if !ok {
			continue
		}

		values[name] = s.value(args[i+1])
	}

	return placeholder.ReplaceAllStringFunc(text, func(m string) string {
		if v, ok := values[m[1:len(m)-1]]; ok {
			return v
		}

		return m
	})
}

// value writes a value for a placeholder: numbers as the language
// writes them.
func (s *state) value(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case int:
		return s.num.integer(int64(v))
	case int64:
		return s.num.integer(v)
	case int32:
		return s.num.integer(int64(v))
	case uint64:
		return s.num.integer(int64(v)) //nolint:gosec // counts of files and bytes
	case uint32:
		return s.num.integer(int64(v))
	case fmt.Stringer:
		return v.String()
	case error:
		return v.Error()
	default:
		return fmt.Sprint(v)
	}
}

// finish applies a pseudo-language, if one is in force.
func (s *state) finish(text string) string {
	if s.pseudo == pseudoNone {
		return text
	}

	return s.pseudo.apply(text)
}

// Quote puts a name in the quotation marks of the language: “name” in
// English, «name» in Russian.
func Quote(name string) string {
	return T("format.quote", "text", name)
}

// List joins items the way the language does: "a, b and c".
func List(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	default:
		return T("format.list", "items", strings.Join(items[:len(items)-1], T("format.list_separator")),
			"last", items[len(items)-1])
	}
}

// Itoa writes an integer in the language in force.
func Itoa[C Integer](n C) string { return now().num.integer(int64(n)) }
