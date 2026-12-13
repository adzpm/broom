package i18n

import (
	"strings"
	"unicode/utf8"
)

// Pseudo-languages: English, changed so that a screen that would break
// in another language breaks in them first. Neither is offered in the
// settings; --lang and BROOM_LANG take them.
const (
	// Pseudo makes every text about 40 per cent longer and gives its
	// letters accents: German and Finnish words are that much longer,
	// and an accent above or below a letter must not cost a cell.
	Pseudo = "en-XA"
	// PseudoWide writes every letter as a full-width one, two cells
	// wide, as Chinese, Japanese and Korean characters are.
	PseudoWide = "en-XW"
)

type pseudo int

const (
	pseudoNone pseudo = iota
	pseudoLong
	pseudoWide
)

// accented are look-alike letters with marks, one cell wide each.
var accented = map[rune]rune{
	'a': 'á', 'b': 'ƀ', 'c': 'ç', 'd': 'đ', 'e': 'é', 'f': 'ƒ', 'g': 'ĝ', 'h': 'ĥ', 'i': 'í',
	'j': 'ĵ', 'k': 'ķ', 'l': 'ĺ', 'm': 'ɱ', 'n': 'ñ', 'o': 'ö', 'p': 'þ', 'q': 'ʠ', 'r': 'ŕ',
	's': 'š', 't': 'ţ', 'u': 'ü', 'v': 'ṽ', 'w': 'ŵ', 'x': 'ẋ', 'y': 'ý', 'z': 'ž',
	'A': 'Å', 'B': 'Ɓ', 'C': 'Ç', 'D': 'Ð', 'E': 'É', 'F': 'Ƒ', 'G': 'Ĝ', 'H': 'Ĥ', 'I': 'Î',
	'J': 'Ĵ', 'K': 'Ķ', 'L': 'Ĺ', 'M': 'Ṁ', 'N': 'Ñ', 'O': 'Ö', 'P': 'Þ', 'Q': 'Ǫ', 'R': 'Ŕ',
	'S': 'Š', 'T': 'Ţ', 'U': 'Û', 'V': 'Ṽ', 'W': 'Ŵ', 'X': 'Ẋ', 'Y': 'Ý', 'Z': 'Ž',
}

// apply changes a text, and leaves its placeholders' values, which
// were filled in before, as they are: only the letters of the
// catalog's text change.
func (p pseudo) apply(text string) string {
	switch p {
	case pseudoLong:
		return lengthen(text)
	case pseudoWide:
		return widen(text)
	case pseudoNone:
		return text
	default:
		return text
	}
}

// lengthen accents the letters of every word and makes it longer by
// about 40 per cent, repeating its vowels.
func lengthen(text string) string {
	var b strings.Builder

	b.Grow(len(text) * 2) //nolint:mnd // accents take two bytes

	letters := 0

	for _, r := range text {
		a, ok := accented[r]
		if !ok {
			// A word ends: lengthen it by repeating a few letters.
			if letters > 0 {
				b.WriteString(strings.Repeat("~", (letters*2+4)/5)) //nolint:mnd // 40 per cent
			}

			letters = 0

			b.WriteRune(r)

			continue
		}

		letters++

		b.WriteRune(a)
	}

	if letters > 0 {
		b.WriteString(strings.Repeat("~", (letters*2+4)/5)) //nolint:mnd // 40 per cent
	}

	return b.String()
}

// widen writes ASCII letters and digits in their full-width forms.
func widen(text string) string {
	const offset = 0xFF01 - '!'

	var b strings.Builder

	b.Grow(len(text) * utf8.UTFMax)

	for _, r := range text {
		if r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' {
			r += offset
		}

		b.WriteRune(r)
	}

	return b.String()
}
