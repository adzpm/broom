package large

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/i18n"
)

// The note of a file is made of sentences, and each is in the catalog:
// in Russian nothing of it is left in English.
func TestTheNoteOfAFileIsTranslatedInEveryCombination(t *testing.T) {
	require.NoError(t, i18n.Set("ru"))
	t.Cleanup(func() { _ = i18n.Set(i18n.Source) })

	for _, holder := range []string{"", "Xcode", unknownHolder} {
		for _, names := range []uint64{1, 3} {
			for _, basis := range []Basis{BasisOpened, BasisModified, BasisUnknown} {
				f := &File{Names: names, Basis: basis}
				f.Finding.RunningApp = holder

				english := f.note()
				shown := i18n.Text(english)

				assert.NotEqual(t, english, shown, english)
				assert.NotRegexp(t, `[A-Za-z]{4,}`, withoutNames(shown), "still English in %q", shown)
			}
		}
	}
}

// withoutNames drops the words that are names, not English text.
func withoutNames(s string) string {
	for _, w := range []string{"Xcode", "macOS"} {
		for i := 0; i+len(w) <= len(s); {
			if s[i:i+len(w)] == w {
				s = s[:i] + s[i+len(w):]

				continue
			}

			i++
		}
	}

	return s
}
