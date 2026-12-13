package ui

import (
	"math"
	"strings"

	"charm.land/lipgloss/v2"
)

// The logo is a pixel drawing: the mark (two strokes, the bristles of
// the "╱╱" of the title bar) and the word, two pixel rows to a line of
// text. It is the same in every language.
var logoPixels = []string{
	"...##.##  ##                              ",
	"...##.##  ##                              ",
	"..##.##.  ####. #### .###.  .###. #######.",
	"..##.##.  ##.## ##.. ##.##  ##.## ##.##.##",
	".##.##..  ##.## ##.. ##.##  ##.## ##.##.##",
	".##.##..  ##.## ##.. ##.##  ##.## ##.##.##",
	"##.##...  ##.## ##.. ##.##  ##.## ##.##.##",
	"##.##...  ####. ##.. .###.  .###. ##.##.##",
}

// LogoRows is the height of the logo in lines.
const LogoRows = 4

// LogoWidth is the width of the logo in cells.
func LogoWidth() int { return len(logoPixels[0]) }

// Logo draws the logo in the brand gradient. phase moves the gradient;
// flash, from 0 to 1, runs a glint across it (1 for none).
func (t Theme) Logo(phase, flash float64) []string {
	w := float64(LogoWidth())
	colors := blend(64, t.Ramp...) //nolint:mnd // smooth enough

	glint := lipgloss.Color("#FFF8E7")
	if !t.Dark {
		glint = lipgloss.Color("#3A1A00")
	}

	return pixelArt(logoPixels, func(x, y int) lipgloss.Style {
		v := math.Mod(float64(x)/w*rampSpan+phase+float64(y)*logoSlant, 1)
		v = 1 - math.Abs(2*v-1)
		c := colors[int(v*float64(len(colors)-1))]

		if flash < 1 {
			// The glint travels a little past both ends.
			d := math.Abs(float64(x) - (flash*glintRun-glintLead)*w)
			c = Mix(c, glint, math.Max(0, 1-d/glintWidth))
		}

		return lipgloss.NewStyle().Foreground(c)
	})
}

// How the logo's gradient leans and how its glint runs.
const (
	logoSlant  = 0.03
	glintRun   = 1.3
	glintLead  = 0.15
	glintWidth = 4.0
)

// pixelArt draws a bitmap in half blocks; paint styles the cell at
// column x of line y.
func pixelArt(pixels []string, paint func(x, y int) lipgloss.Style) []string {
	on := func(row, x int) bool {
		return row < len(pixels) && x < len(pixels[row]) && pixels[row][x] == '#'
	}

	const perLine = 2 // pixel rows to a line of text

	out := make([]string, 0, (len(pixels)+1)/perLine)

	for y := 0; y*perLine < len(pixels); y++ {
		var b strings.Builder

		for x := range len(pixels[y*perLine]) {
			top, bottom := on(y*perLine, x), on(y*perLine+1, x)

			switch {
			case top && bottom:
				b.WriteString(paint(x, y).Render("█"))
			case top:
				b.WriteString(paint(x, y).Render("▀"))
			case bottom:
				b.WriteString(paint(x, y).Render("▄"))
			default:
				b.WriteByte(' ')
			}
		}

		out = append(out, b.String())
	}

	return out
}

// Big digits, three lines high, for sizes that matter: what was found,
// what is about to go, what was freed. Each digit is three cells wide,
// in order from 0 to 9; the decimal point and comma one cell.
var bigFont = [3]string{
	"█▀█▀█ ▀▀█▀▀██ ██▀▀█▀▀▀▀██▀██▀█",
	"█ █ █ █▀▀ ▀█▀▀█▀▀██▀█  ██▀█▀▀█",
	"▀▀▀▀▀▀▀▀▀▀▀▀  ▀▀▀▀▀▀▀  ▀▀▀▀▀▀▀",
}

// bigMarks are the decimal point and comma of big digits.
var bigMarks = map[rune][3]string{'.': {" ", " ", "▀"}, ',': {" ", " ", "▜"}}

// bigGlyph is the big form of a digit or mark, and whether it has one.
func bigGlyph(r rune) ([3]string, bool) {
	const width = 3

	if g, ok := bigMarks[r]; ok {
		return g, true
	}

	if r < '0' || r > '9' {
		return [3]string{}, false
	}

	var g [3]string

	at := int(r-'0') * width
	for i, row := range bigFont {
		g[i] = string([]rune(row)[at : at+width])
	}

	return g, true
}

// BigRows is the height of big digits.
const BigRows = 3

// Big draws a formatted size, "83 MB", as big digits in the gradient
// with the unit after them in ordinary bold text; a sign before the
// number, "≈ 83 MB", stands at its middle. A size with anything big
// digits cannot draw is written plainly on the last line.
func (t Theme) Big(size string) [BigRows]string {
	sign := ""
	if first, rest, ok := strings.Cut(size, " "); ok && !strings.ContainsAny(first, "0123456789") {
		sign, size = first, rest
	}

	num, unit, _ := strings.Cut(size, " ")

	var digits [BigRows]string

	for _, r := range num {
		g, ok := bigGlyph(r)
		if !ok {
			return [BigRows]string{"", "", t.Title.Render(strings.TrimSpace(sign + " " + size))}
		}

		for i := range digits {
			digits[i] += g[i] + " "
		}
	}

	var rows [BigRows]string

	for i := range rows {
		if sign != "" {
			lead := strings.Repeat(" ", StringWidth(sign)+1)
			if i == 1 {
				lead = t.Muted.Render(sign) + " "
			}

			rows[i] = lead
		}

		rows[i] += t.Grad(digits[i], 0)
	}

	rows[BigRows-1] += t.Title.Render(unit)

	return rows
}
