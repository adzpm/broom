package dupes

import (
	"strings"
	"unicode"
)

// printable makes a path safe to put on screen. A file name may hold
// any byte but a slash and a zero: a line feed, a carriage return, an
// escape sequence that moves the cursor or erases a line, a mark that
// reverses the direction of the text after it. Shown as it is, such a
// name could redraw the screen and say something else than what is
// about to happen. Every such character is replaced, so that the name
// stays one line of plain text.
func printable(text string) string {
	// Bytes that are not text at all become the replacement character.
	text = strings.ToValidUTF8(text, string(unicode.ReplacementChar))

	if strings.IndexFunc(text, unsafeRune) < 0 {
		return text
	}

	return strings.Map(func(r rune) rune {
		if unsafeRune(r) {
			return unicode.ReplacementChar
		}

		return r
	}, text)
}

// unsafeRune reports whether a character can change what a terminal
// shows beyond its own cell.
func unsafeRune(r rune) bool {
	switch {
	case unicode.IsControl(r): // C0, DEL and C1: escape, line feed, carriage return, tab...
		return true
	case r == '\u2028' || r == '\u2029': // line and paragraph separators
		return true
	case r >= '\u202a' && r <= '\u202e', r >= '\u2066' && r <= '\u2069': // direction overrides and isolates
		return true
	case r == '\u200e' || r == '\u200f' || r == '\u061c': // direction marks
		return true
	default:
		return false
	}
}
