package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

// Grapheme is what a reader sees as one character: a letter with its
// combining marks, an emoji with its modifiers. Width is the number of
// terminal cells it takes: two for a CJK character, one for most else.
type Grapheme struct {
	Text  string
	Width int
}

// Graphemes splits plain text into what a reader sees as characters.
// Anything that styles text per character must go by these, never by
// bytes or runes: a Devanagari, Bengali or Thai syllable split between
// two styles falls apart on screen.
func Graphemes(s string) []Grapheme {
	var out []Grapheme

	g := uniseg.NewGraphemes(s)
	for g.Next() {
		out = append(out, Grapheme{Text: g.Str(), Width: max(g.Width(), 0)})
	}

	return out
}

// StringWidth is the number of cells a line takes on screen.
func StringWidth(s string) int { return lipgloss.Width(s) }

// Splice writes glyph over the cells of a styled line from column x.
func Splice(line string, x int, glyph string) string {
	if x < 0 {
		return line
	}

	w := lipgloss.Width(line)
	if x >= w {
		return line + strings.Repeat(" ", x-w) + glyph
	}

	return ansi.Truncate(line, x, "") + glyph + ansi.TruncateLeft(line, x+lipgloss.Width(glyph), "")
}

// blankAt reports whether the cell at column x of a styled line is
// empty, so that decoration can stay out of the text.
func blankAt(line string, x int) bool {
	col := 0

	for _, g := range Graphemes(ansi.Strip(line)) {
		if col+g.Width > x {
			return g.Text == " "
		}

		col += g.Width
	}

	return true
}
