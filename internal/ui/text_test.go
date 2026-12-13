package ui

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"

	"github.com/adzpm/broom/internal/i18n"
)

// widthCases are text whose width terminals disagree about, with the
// width broom lays it out in: the wider of what a terminal that counts
// code points and one that counts graphemes draws.
//
//nolint:gosmopolitan // the point of the cases is text in other scripts
var widthCases = []struct {
	name string
	text string
	want int
}{
	{"Latin", "Junk cleanup", 12},
	{"a letter with a combining accent", "é", 1},
	{"German", "Straße", 6},
	{"CJK", "清理垃圾", 8},
	{"Japanese", "ごみを掃除", 10},
	{"Korean", "정리", 4},
	{"Thai", "ภาษาไทย", 7},
	{"Thai SARA AM", "กำ", 2},
	{"Thai SARA AM after a tone mark", "น้ำ", 2},
	{"Thai with marks above and below", "ที่", 1},
	{"Thai word", "ทำความสะอาด", 11},
	{"Devanagari letter", "क", 1},
	{"Devanagari spacing vowel sign", "का", 2},
	{"Devanagari conjunct", "क्ष", 2},
	{"Devanagari word", "हिन्दी", 5},
	{"Devanagari nasal mark", "कं", 1},
	{"Bengali conjunct", "ক্ষ", 2},
	{"Bengali word", "বাংলা", 5},
	{"emoji", "👍", 2},
	{"emoji with a skin tone", "👍🏽", 4},
	{"emoji made wide by a variation selector", "❤️", 2},
	{"emoji joined by ZWJ", "👨‍👩‍👧", 6},
	{"flag", "🇺🇸", 2},
	{"keycap", "1️⃣", 2},
}

func TestTextIsMeasuredByTheWiderCount(t *testing.T) {
	for _, c := range widthCases {
		assert.Equal(t, c.want, StringWidth(c.text), c.name)

		// Never narrower than either way the renderer counts.
		assert.GreaterOrEqual(t, StringWidth(c.text), ansi.StringWidthWc(c.text), c.name)
		assert.GreaterOrEqual(t, StringWidth(c.text), ansi.StringWidth(c.text), c.name)

		styled := lipgloss.NewStyle().Bold(true).Render(c.text)
		assert.Equal(t, c.want, StringWidth(styled), "%s: escape sequences take no cells", c.name)

		sum := 0
		for _, g := range Graphemes(c.text) {
			sum += g.Width
		}

		assert.Equal(t, c.want, sum, "%s: the characters add up to the line", c.name)
	}
}

func TestEveryTranslationIsMeasuredWideEnough(t *testing.T) {
	for tag, catalog := range i18n.Catalogs() {
		for _, key := range catalog.Keys() {
			for _, text := range catalog.Forms(key) {
				for l := range strings.SplitSeq(text, "\n") {
					w := StringWidth(l)
					if w < ansi.StringWidthWc(l) || w < ansi.StringWidth(l) {
						t.Errorf("%s %s: %q measured %d", tag, key, l, w)
					}
				}
			}
		}
	}
}

func TestLayoutHoldsForEveryScript(t *testing.T) {
	for _, c := range widthCases {
		line := "▶ " + lipgloss.NewStyle().Bold(true).Render(c.text) + " · 12 MB"
		total := StringWidth(line)

		widest := 0
		for _, g := range Graphemes(ansi.Strip(line)) {
			widest = max(widest, g.Width)
		}

		for w := 1; w <= total+3; w++ {
			assert.Equal(t, w, StringWidth(Fit(line, w)), "%s: fit to %d", c.name, w)
			assert.LessOrEqual(t, StringWidth(Truncate(line, w, "…")), w, "%s: truncate to %d", c.name, w)
			assert.LessOrEqual(t, StringWidth(FitMiddle(line, w)), max(w, 0), "%s: middle to %d", c.name, w)
			assert.Equal(t, max(w, total), StringWidth(PadRight(line, w)), c.name)
			assert.Equal(t, max(w, total), StringWidth(PadLeft(line, w)), c.name)

			for _, l := range Wrap(line, w) {
				assert.LessOrEqual(t, StringWidth(l), max(w, widest), "%s: wrap at %d: %q", c.name, w, l)
			}
		}

		for n := 0; n <= total; n++ {
			assert.Equal(t, total-n, StringWidth(TruncateLeft(line, n, "")), "%s: drop %d", c.name, n)

			if n < total {
				assert.Equal(t, total, StringWidth(Splice(line, n, "x")), "%s: splice at %d", c.name, n)
			}
		}
	}
}

func TestCuttingKeepsCharactersWhole(t *testing.T) {
	assert.Equal(t, "กำ…", Truncate("กำกำกำ", 3, "…"), "SARA AM stays with its letter")
	assert.Equal(t, "ก…", Truncate("กกำ", 2, "…"), "or goes with it")
	assert.Equal(t, "清… ", Fit("清理清", 4), "a wide character that does not fit leaves a blank") //nolint:gosmopolitan // CJK
	assert.Equal(t, " 理", TruncateLeft("清理", 1, ""), "half a cut wide character is a blank")   //nolint:gosmopolitan // CJK
	assert.Equal(t, "\x1b[1mab\x1b[m", Truncate("\x1b[1mabc\x1b[m", 2, ""), "a style is still closed")
}

func TestWrappedLinesFitAndKeepTheirStyle(t *testing.T) {
	text := lipgloss.NewStyle().Bold(true).Render("हिन्दी में सफ़ाई का काम हो गया")

	lines := Wrap(text, 12)
	assert.Greater(t, len(lines), 1)

	for _, l := range lines {
		assert.LessOrEqual(t, StringWidth(l), 12, "%q", l)
		assert.Contains(t, l, "\x1b[1m", "every line is bold")
	}

	// Wide emoji the per code point count makes narrow still fit.
	for _, l := range Wrap(strings.Repeat("❤️", 10), 5) {
		assert.LessOrEqual(t, StringWidth(l), 5, "%q", l)
	}
}

func TestBlocksAreJoinedByTheirWidth(t *testing.T) {
	out := JoinHorizontal("กำ\nabc", "|", "x\ny\nz")
	assert.Equal(t, "กำ |x\nabc y\n    z", out)
}

// TestLayoutMeasuresInOnePlace keeps lipgloss and ansi from measuring
// text for layout: they count by graphemes alone, and a row laid out
// by them spills over the edge in a terminal that counts code points.
func TestLayoutMeasuresInOnePlace(t *testing.T) {
	banned := []string{
		"lipgloss.Width(", "lipgloss.Height(", "lipgloss.Size(", "lipgloss.JoinHorizontal(", "lipgloss.Wrap(",
		"lipgloss.Place", "ansi.StringWidth(", "ansi.Truncate(", "ansi.TruncateLeft(", "ansi.Wrap(",
		"ansi.Wordwrap(", "ansi.Hardwrap(", "ansi.Cut(", "runewidth.", "uniseg.",
	}

	root := filepath.Join("..", "..")

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() && strings.HasPrefix(d.Name(), ".") && path != root {
			return filepath.SkipDir
		}

		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
			path == filepath.Join(root, "internal", "ui", "text.go") {
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}

		for _, b := range banned {
			assert.NotContains(t, string(data), b, "%s measures text outside internal/ui/text.go", path)
		}

		return nil
	})
	assert.NoError(t, err)
}
