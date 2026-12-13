package i18n

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// speak sets a language for one test.
func speak(t *testing.T, tag string) {
	t.Helper()

	was := Lang()

	require.NoError(t, Set(tag))
	t.Cleanup(func() { _ = Set(was) })
}

func TestSizesAreWrittenTheWayTheLanguageWritesNumbers(t *testing.T) {
	speak(t, "en")
	assert.Equal(t, "512 B", Bytes(512))
	assert.Equal(t, "1.5 MB", Bytes(1_500_000))
	assert.Equal(t, "23 GB", Bytes(23_400_000_000))
	assert.Equal(t, "10 kB", Bytes(9_960))
	assert.Equal(t, "1,234", Itoa(1234))

	speak(t, "ru")
	assert.Equal(t, "1 байт", Bytes(1))
	assert.Equal(t, "2 байта", Bytes(2))
	assert.Equal(t, "5 байт", Bytes(5))
	assert.Equal(t, "1,5 МБ", Bytes(1_500_000))
	assert.Equal(t, "23 ГБ", Bytes(23_400_000_000))
	assert.Equal(t, "1 234", Itoa(1234))
}

func TestDatesAreWrittenInTheLanguage(t *testing.T) {
	day := time.Date(2006, time.January, 2, 15, 4, 5, 0, time.UTC)

	speak(t, "en")
	assert.Equal(t, "2 Jan 2006", Date(day))

	speak(t, "ru")
	assert.Equal(t, "2 янв. 2006 г.", Date(day))
}

func TestCapitalsFollowTheLanguage(t *testing.T) {
	assert.Equal(t, "İSTANBUL", Upper("tr", "istanbul"), "Turkish has a dotted capital I")
	assert.Equal(t, "ISTANBUL", Upper("en", "istanbul"))
	assert.Equal(t, "ΩΡΑ", Upper("el", "ώρα"), "Greek drops its accents in capitals")
	assert.Equal(t, "КОРЗИНА", Upper("ru", "Корзина"))
	assert.Equal(t, "废纸篓", Upper("zh-Hans", "废纸篓"), "Chinese has no case") //nolint:gosmopolitan // the point
	assert.Equal(t, "STRASSE", Upper("de", "straße"))
}

func TestPluralFormsFollowTheLanguage(t *testing.T) {
	speak(t, "ru")

	for n, want := range map[int]string{
		1: "1 байт", 2: "2 байта", 5: "5 байт", 11: "11 байт", 21: "21 байт", 22: "22 байта", 111: "111 байт",
	} {
		assert.Equal(t, want, N("size.bytes", n), n)
	}
}

func TestAMissingKeyFallsBackToEnglish(t *testing.T) {
	require.NoError(t, Set("ru"))
	t.Cleanup(func() { _ = Set("en") })

	s := now()
	s.cat = &Catalog{Tag: "ru", Lang: s.cat.Lang, messages: map[string]entry{}}

	assert.Equal(t, "{value} kB", T("size.kb"), "English, not the key")
	assert.Equal(t, "no.such.key", T("no.such.key"))
}

func TestQuotesAndListsFollowTheLanguage(t *testing.T) {
	speak(t, "en")
	assert.Equal(t, "“a”", Quote("a"))
	assert.Equal(t, "a, b and c", List([]string{"a", "b", "c"}))

	speak(t, "ru")
	assert.Equal(t, "«a»", Quote("a"))
	assert.Equal(t, "a, b и c", List([]string{"a", "b", "c"}))
	assert.Equal(t, "a", List([]string{"a"}))
}

func TestPseudoLanguagesAreLongerAndWider(t *testing.T) {
	speak(t, Pseudo)

	long := T("date.jan")
	assert.NotEqual(t, "Jan", long)
	assert.Greater(t, len([]rune(long)), len("Jan"))

	speak(t, PseudoWide)
	assert.Equal(t, "Ｊａｎ", T("date.jan"))
	assert.Equal(t, "1.5 ＭＢ", Bytes(1_500_000), "placeholders keep their values")
}
