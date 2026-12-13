package i18n

import (
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Text translates a text the code holds in English because it is data
// as well (the title of a rule, the note of a finding, the reason of an
// error): JSON output and the removal log keep it in English, and what
// is shown is translated here. The text is looked for among the keys
// under "data." of the English catalog, as it is or as the pattern of a
// text with placeholders ("Leftovers of {app}" matches "Leftovers of
// Xcode"). A text that is not there is returned as it is.
func Text(english string) string {
	if english == "" {
		return ""
	}

	s := now()
	if s.tag == Source {
		return english
	}

	if v, ok := textCache.get(s.tag, english); ok {
		return v
	}

	out := translateData(s, english)
	textCache.put(s.tag, english, out)

	return out
}

// genericPrefix starts the keys of the patterns of last resort ("{what}:
// {why}"), which match almost anything and so say nothing about
// whether a text is in the catalog.
const genericPrefix = DataPrefix + "generic."

// HasText reports whether a text the code holds in English is in the
// catalog, as it is or by a pattern of its own, so that it can be
// translated.
func HasText(english string) bool {
	idx := dataIndex()

	if _, ok := idx.exact[english]; ok {
		return true
	}

	for _, p := range idx.patterns {
		if !strings.HasPrefix(p.key, genericPrefix) && p.re.MatchString(english) {
			return true
		}
	}

	return false
}

func translateData(s *state, english string) string {
	idx := dataIndex()

	if key, ok := idx.exact[english]; ok {
		return tr(key)
	}

	// A text of several sentences that are all in the catalog is
	// translated by sentence: a pattern that ends in a placeholder
	// ("Open in {app}.") would take the sentences after it for part of
	// the value.
	if parts := sentences(english); len(parts) > 1 && allKnown(parts) {
		return bySentence(english)
	}

	for _, p := range idx.patterns {
		m := p.re.FindStringSubmatch(english)
		if m == nil {
			continue
		}

		args := make([]any, 0, 2*len(p.names)) //nolint:mnd // pairs
		for i, name := range p.names {
			// A captured value may be a text of the catalog itself
			// ("Caches of {what}"): translate it too.
			args = append(args, name, Text(m[i+1]))
		}

		return s.finish(fill(textOf(s, p.key), args, s))
	}

	return bySentence(english)
}

func allKnown(parts []string) bool {
	for _, p := range parts {
		if !HasText(p) {
			return false
		}
	}

	return true
}

// bySentence translates a text made of sentences the code put together
// ("Named after com.example.app. It stays as long as the application
// stays."), one sentence at a time, when it is not in the catalog as a
// whole. A sentence that is not there either stays in English.
func bySentence(english string) string {
	parts, sep := sentences(english), " "
	if len(parts) < 2 { //nolint:mnd // one sentence was looked for already
		// A list the code joined with commas ("at login, on demand").
		parts, sep = strings.Split(english, ", "), ", "
	}

	if len(parts) < 2 { //nolint:mnd // a single phrase was looked for already
		return english
	}

	changed := false

	for i, p := range parts {
		if t := Text(p); t != p {
			parts[i], changed = t, true
		}
	}

	if !changed {
		return english
	}

	return strings.Join(parts, sep)
}

// sentences splits a text after every full stop, question or
// exclamation mark that a space follows.
func sentences(text string) []string {
	var out []string

	start := 0

	for i := 0; i+1 < len(text); i++ {
		if (text[i] == '.' || text[i] == '!' || text[i] == '?') && text[i+1] == ' ' {
			out = append(out, text[start:i+1])
			start = i + 2 //nolint:mnd // the mark and the space
		}
	}

	if start < len(text) {
		out = append(out, text[start:])
	}

	return out
}

func textOf(s *state, key string) string {
	text, _ := lookup(s, key, 0, false)

	return text
}

// index of the data texts of the English catalog.
type index struct {
	exact    map[string]string
	patterns []pattern
}

type pattern struct {
	key   string
	re    *regexp.Regexp
	names []string
	// literal is how much of the text is fixed: longer ones are tried
	// first, so "Caches of {app} (shared)" wins over "Caches of {app}".
	literal int
}

var (
	indexOnce sync.Once
	dataIdx   index
)

func dataIndex() index {
	indexOnce.Do(func() {
		load()

		en := catalogs[Source]
		dataIdx = index{exact: map[string]string{}}

		for _, key := range en.Keys() {
			m := en.messages[key]
			if !strings.HasPrefix(key, DataPrefix) || m.plural() {
				continue
			}

			if !placeholder.MatchString(m.text) {
				dataIdx.exact[m.text] = key

				continue
			}

			dataIdx.patterns = append(dataIdx.patterns, compile(key, m.text))
		}

		sort.SliceStable(dataIdx.patterns, func(i, j int) bool {
			return dataIdx.patterns[i].literal > dataIdx.patterns[j].literal
		})
	})

	return dataIdx
}

// compile turns "Leftovers of {app}" into ^Leftovers of (.+)$.
func compile(key, text string) pattern {
	p := pattern{key: key}

	var b strings.Builder

	b.WriteString("^")

	last := 0

	for _, loc := range placeholder.FindAllStringSubmatchIndex(text, -1) {
		lit := text[last:loc[0]]
		p.literal += len(lit)
		b.WriteString(regexp.QuoteMeta(lit))
		b.WriteString("(.+?)")

		p.names = append(p.names, text[loc[2]:loc[3]])
		last = loc[1]
	}

	p.literal += len(text) - last
	b.WriteString(regexp.QuoteMeta(text[last:]))
	b.WriteString("$")

	p.re = regexp.MustCompile(b.String())

	return p
}

// cache of translated data texts: a screen asks for the same ones on
// every frame. It is bounded: paths in notes make the texts many.
type cache struct {
	mu   sync.Mutex
	lang string
	m    map[string]string
}

const cacheSize = 4096

var textCache = &cache{}

func (c *cache) get(lang, key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.lang != lang {
		return "", false
	}

	v, ok := c.m[key]

	return v, ok
}

func (c *cache) put(lang, key, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.lang != lang || len(c.m) >= cacheSize {
		c.lang, c.m = lang, make(map[string]string)
	}

	c.m[key] = value
}

func resetTextCache() {
	textCache.mu.Lock()
	textCache.lang, textCache.m = "", nil
	textCache.mu.Unlock()
}
