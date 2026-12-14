package ui

import "strings"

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
