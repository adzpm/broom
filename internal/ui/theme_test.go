package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHeadingsChangeCaseTheWayTheirLanguageDoes(t *testing.T) {
	th := NewTheme(true)

	th.Lang = "en"
	assert.Equal(t, "ISTANBUL", th.Upper("istanbul"))

	th.Lang = "tr-TR"
	assert.Equal(t, "İSTANBUL", th.Upper("istanbul"), "Turkish keeps the dot on its capital I")

	// Scripts without case are left as they are.
	//nolint:gosmopolitan // the point of the case is text in other scripts
	for _, s := range []string{"清理垃圾", "ごみを掃除", "정리", "ทำความสะอาด", "सफ़ाई", "পরিষ্কার"} {
		assert.Equal(t, s, th.Upper(s))
		assert.Equal(t, s, ansi.Strip(th.Heading(s)))
	}
}

func TestAGradientNeverSplitsACharacter(t *testing.T) {
	th := NewTheme(true)

	//nolint:gosmopolitan // the point of the case is text in other scripts
	for _, s := range []string{"नमस्ते दुनिया", "สวัสดีชาวโลก", "নমস্কার", "清理垃圾", "Straße"} {
		out := th.Grad(s, 0)
		assert.Equal(t, s, ansi.Strip(out), "the text survives")
		assert.Equal(t, StringWidth(s), StringWidth(out))

		// One style per character as a reader sees it, never inside one.
		styled := 0

		for _, g := range Graphemes(s) {
			if g.Text != " " {
				styled++
			}
		}

		assert.Equal(t, styled, strings.Count(out, "\x1b[m"), "%q", s)
	}
}

func TestLinesAreMeasuredAsTheyAreSeen(t *testing.T) {
	//nolint:gosmopolitan // the point of the case is text in other scripts
	for _, s := range []string{"清理垃圾和缓存文件", "Überflüssige Zwischenspeicherdateien", "नमस्ते", "abc"} {
		for _, w := range []int{1, 5, 9, 20} {
			assert.Equal(t, w, StringWidth(Fit(s, w)), "%q in %d", s, w)
		}

		assert.Equal(t, 40, StringWidth(PadRight(s, 40)))
		assert.Equal(t, 40, StringWidth(PadLeft(s, 40)))
	}

	//nolint:gosmopolitan // the point of the case is text in other scripts
	assert.Equal(t, 4, StringWidth("清理"), "a CJK character takes two cells")
	assert.Len(t, Graphemes("स्ते"), 1, "a syllable with its marks is one character")
}

func TestTheCursorIsMarkedWithoutColor(t *testing.T) {
	SetMonochrome(true)
	t.Cleanup(func() { SetMonochrome(false) })

	line := ansi.Strip(NewTheme(true).Selected("  Junk cleanup", 20))
	assert.Equal(t, "▶ Junk cleanup      ", line, "without colors a band is not seen: a pointer says where the cursor is")
}

func TestTheCursorIsOnlyABandWithColor(t *testing.T) {
	SetMonochrome(false)

	line := ansi.Strip(NewTheme(true).Selected("  Junk cleanup", 20))
	assert.Equal(t, "  Junk cleanup      ", line, "the band alone shows the cursor, and no pointer is drawn")
}

func TestARowTooLongIsCutBeforeTheRightMargin(t *testing.T) {
	SetMonochrome(false)

	assert.Equal(t, "  a row that fits   ", FitRow("  a row that fits", 20), "a row that fits is padded, as Fit pads it")
	assert.Equal(t, "  fills its width ok", FitRow("  fills its width ok", 20),
		"what fills the width to the cell (a rule, a band) goes from edge to edge")
	assert.Equal(t, "  a row too long …  ", FitRow("  a row too long for it", 20),
		"what is cut ends two cells before the edge, where text between the margins ends")

	assert.Equal(t, "  a row too long …  \n                    ", Box([]string{"  a row too long for it"}, 20, 2),
		"a box cuts its lines so")
	assert.Equal(t, "  a row too long …  ", ansi.Strip(NewTheme(true).Selected("  a row too long for it", 20)),
		"and so does the band of the cursor, which still fills the width")
}

func TestBigDigits(t *testing.T) {
	th := NewTheme(true)

	rows := th.Big("1.5 GB")
	for _, r := range rows {
		assert.NotEmpty(t, strings.TrimSpace(ansi.Strip(r)))
	}

	assert.True(t, strings.HasSuffix(ansi.Strip(rows[BigRows-1]), "GB"), "the unit is written")

	for d := '0'; d <= '9'; d++ {
		g, ok := bigGlyph(d)
		require.True(t, ok)

		for _, row := range g {
			assert.Equal(t, 3, StringWidth(row))
		}

		assert.NotEqual(t, [3]string{"   ", "   ", "   "}, g)
	}

	// What big digits cannot draw is written plainly.
	rows = th.Big("1٫5 GB")
	assert.Equal(t, "1٫5 GB", ansi.Strip(rows[BigRows-1]))
}

func TestThemeLanguageFollowsTheSetting(t *testing.T) {
	SetLanguage("tr")
	t.Cleanup(func() { SetLanguage("en") })

	assert.Equal(t, "İ", NewTheme(true).Upper("i"))
}
