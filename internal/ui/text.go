package ui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The width of text on screen.
//
// Terminals do not agree on how many cells some text takes. Most of the
// ones broom runs in (Terminal.app, iTerm2, kitty, WezTerm and tmux)
// still advance the cursor code point by code point, as wcwidth does,
// with their own idea of which marks take no cell; Ghostty and WezTerm
// group a letter with its marks (DEC mode 2027), and Ghostty then widens
// a cluster with a spacing mark in it. Thai SARA AM (กำ), a Devanagari
// or Bengali conjunct (क्ष) and a vowel sign (का) come out one cell wider
// in some of them than in others. The renderer of bubbletea counts text
// either way too: code point by code point (ansi.WcWidth) unless the
// terminal answers for mode 2027, and grapheme by grapheme then.
//
// broom lays out by the wider of the two counts for every grapheme. No
// terminal it runs in draws a line wider than that, so a row never
// spills over the edge or onto the next line, and the renderer never
// counts a row wider than broom did, so it never cuts its end off. Where
// a terminal draws a cluster narrower, the row ends a cell short.
//
// Everything that measures, pads, cuts or wraps text goes through the
// functions below; lipgloss and ansi measure by graphemes alone, so their
// own Width, Truncate and Wrap must not be used for layout.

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

	walk(s, func(seq string, width int, printable bool) bool {
		if printable {
			out = append(out, Grapheme{Text: seq, Width: width})
		}

		return true
	})

	return out
}

// StringWidth is the number of cells a line takes on screen, escape
// sequences left out.
func StringWidth(s string) int {
	if plainASCII(s) {
		return len(s)
	}

	total := 0

	walk(s, func(_ string, width int, _ bool) bool {
		total += width

		return true
	})

	return total
}

// Width is the number of cells of the widest line of a block.
func Width(block string) int {
	w := 0
	for l := range strings.SplitSeq(block, "\n") {
		w = max(w, StringWidth(l))
	}

	return w
}

// Truncate cuts a styled line to at most width cells, ending it with tail
// when it had to be cut. Escape sequences after the cut are kept, so that
// a style opened before it is closed.
func Truncate(s string, width int, tail string) string {
	if StringWidth(s) <= width {
		return s
	}

	room := width - StringWidth(tail)
	if room < 0 {
		room, tail = max(width, 0), ""
	}

	var (
		b    strings.Builder
		col  int
		done bool
	)

	walk(s, func(seq string, w int, printable bool) bool {
		switch {
		case !printable:
			b.WriteString(seq)
		case done:
		case col+w > room:
			done = true

			b.WriteString(tail)
		default:
			b.WriteString(seq)

			col += w
		}

		return true
	})

	if !done {
		b.WriteString(tail)
	}

	return b.String()
}

// TruncateLeft cuts the first n cells off a styled line and puts prefix
// in their place. A wide character the cut goes through leaves blanks
// for its cells past the cut, so that what follows stays in its column.
func TruncateLeft(s string, n int, prefix string) string {
	if n <= 0 {
		return s
	}

	var (
		b   strings.Builder
		col int
		cut bool
	)

	walk(s, func(seq string, w int, printable bool) bool {
		switch {
		case !printable:
			b.WriteString(seq)
		case col >= n:
			if !cut {
				cut = true

				b.WriteString(prefix)
			}

			b.WriteString(seq)
		case col+w > n:
			cut = true

			b.WriteString(prefix + strings.Repeat(" ", col+w-n))
		}

		if printable {
			col += w
		}

		return true
	})

	return b.String()
}

// Wrap breaks text into lines of at most width columns, at spaces where
// it can and inside a word where it must. A style carries over to the
// next line.
func Wrap(text string, width int) []string {
	if width <= 0 {
		return nil
	}

	// ansi counts code point by code point here, which agrees with
	// StringWidth everywhere but on an emoji that a variation selector
	// makes wide; for one of those the limit comes down until it fits.
	for limit := width; ; limit-- {
		lines := strings.Split(lipglossWrap(ansi.WrapWc(text, limit, "")), "\n")
		if limit == 1 || fits(lines, width) {
			return lines
		}
	}
}

// lipglossWrap carries the style and the link of a wrapped text over
// each line break, as lipgloss.Wrap does.
func lipglossWrap(s string) string {
	var b strings.Builder

	w := lipgloss.NewWrapWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()

	return b.String()
}

func fits(lines []string, width int) bool {
	for _, l := range lines {
		if StringWidth(l) > width {
			return false
		}
	}

	return true
}

// JoinHorizontal puts blocks of lines side by side, aligned at the top,
// as lipgloss.JoinHorizontal does: every block is padded to its width.
func JoinHorizontal(blocks ...string) string {
	split := make([][]string, len(blocks))
	widths := make([]int, len(blocks))
	height := 0

	for i, block := range blocks {
		split[i] = strings.Split(block, "\n")
		height = max(height, len(split[i]))

		for _, l := range split[i] {
			widths[i] = max(widths[i], StringWidth(l))
		}
	}

	var b strings.Builder

	for row := range height {
		if row > 0 {
			b.WriteByte('\n')
		}

		for i, lines := range split {
			line := ""
			if row < len(lines) {
				line = lines[row]
			}

			b.WriteString(PadRight(line, widths[i]))
		}
	}

	return b.String()
}

// walk goes through a styled line one escape sequence or one grapheme at
// a time, as the renderer reads it, and gives each grapheme its width.
// It stops when fn returns false.
func walk(s string, fn func(seq string, width int, printable bool) bool) {
	p := ansi.GetParser()
	defer ansi.PutParser(p)

	var state byte

	for len(s) > 0 {
		var (
			seq   string
			width int
			n     int
		)

		if c := s[0]; state == 0 && (c > 0x1f && c < 0x7f || c >= 0xc0) {
			// Text: one grapheme, cut as ansi.StringWidth cuts it. The
			// decoder takes ASCII a byte at a time, which would part a
			// keycap from its digit.
			seq, width = ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
			n = len(seq)
		} else {
			seq, width, n, state = ansi.DecodeSequence(s, state, p)
		}

		if n <= 0 {
			n, seq, width = 1, s[:1], 0
		}

		printable := isPrintable(seq)
		if printable {
			width = clusterWidth(seq, width)
		} else {
			width = 0
		}

		if !fn(seq, width, printable) {
			return
		}

		s = s[n:]
	}
}

// clusterWidth is the width of one grapheme: the wider of what a
// terminal that counts code points draws and what one that counts
// graphemes draws, given the second.
func clusterWidth(cluster string, graphemeWidth int) int {
	if len(cluster) == 1 {
		return graphemeWidth
	}

	return max(graphemeWidth, ansi.StringWidthWc(cluster))
}

// isPrintable tells a grapheme from an escape sequence or a control
// character.
func isPrintable(seq string) bool {
	r, size := utf8.DecodeRuneInString(seq)
	if r == utf8.RuneError && size <= 1 {
		return false
	}

	return !unicode.IsControl(r)
}

func plainASCII(s string) bool {
	for i := range len(s) {
		if s[i] < 0x20 || s[i] >= 0x7f {
			return false
		}
	}

	return true
}

// Splice writes glyph over the cells of a styled line from column x.
func Splice(line string, x int, glyph string) string {
	if x < 0 {
		return line
	}

	w := StringWidth(line)
	if x >= w {
		return line + strings.Repeat(" ", x-w) + glyph
	}

	head := Truncate(line, x, "")

	return PadRight(head, x) + glyph + TruncateLeft(line, x+StringWidth(glyph), "")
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
