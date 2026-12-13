package core

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVisibleLeavesOrdinaryNamesAlone(t *testing.T) {
	for _, name := range []string{
		"", "report.pdf", "~/Documents/My Report (final).pdf", "Café", "Cafe\u0301", "файл.txt", "\u65e5\u672c\u8a9e",
		"📦 box",
		"Screenshot 2026-12-13 at 10.15.30\u202fAM.png", // macOS itself writes a narrow no-break space there
		"no\u00a0break", `back\slash`, `"quoted"`, "tilde~", "a\u3000b",
	} {
		assert.Equal(t, name, Visible(name), "%q", name)
		assert.Equal(t, name, OneLine(name), "%q", name)
	}
}

func TestVisibleQuotesWhatDoesNotDraw(t *testing.T) {
	for name, want := range map[string]string{
		"a\nb":                    `"a\nb"`,
		"a\rb":                    `"a\rb"`,
		"a\tb":                    `"a\tb"`,
		"\x1b[2J\x1b[31mred":      `"\x1b[2J\x1b[31mred"`,
		"bell\a":                  `"bell\a"`,
		"del\x7f":                 `"del\x7f"`,
		"c1\u009b31m":             `"c1\u009b31m"`,
		"gpj.\u202eexe":           `"gpj.\u202eexe"`,
		"zero\u200bwidth":         `"zero\u200bwidth"`,
		"line\u2028sep":           `"line\u2028sep"`,
		"bad\xffbyte":             `"bad\xffbyte"`,
		"a\\x1b[2J and a real \n": `"a\\x1b[2J and a real \n"`,
		"quote \" and \x00":       `"quote \" and \x00"`,
	} {
		got := Visible(name)

		assert.Equal(t, want, got, "%q", name)
		assert.True(t, plainText(got), "what comes back is plain: %q", got)
	}

	// The quotes are what keeps a backslash in a name apart from an
	// escape: two different names never read the same.
	assert.NotEqual(t, Visible("a\\nb"), Visible("a\nb"))
}

func TestOneLineEscapesInPlace(t *testing.T) {
	assert.Equal(t, `in use by Evil\x1b[31m\nApp; add --include-running`,
		OneLine("in use by Evil\x1b[31m\nApp; add --include-running"))
	assert.Equal(t, `tab\there \u202e \xff`, OneLine("tab\there \u202e \xff"))

	once := OneLine("a\x1bb\nc")
	assert.Equal(t, once, OneLine(once), "escaping what is escaped changes nothing")
}

func TestTextWriterLetsNothingThroughThatMovesTheCursor(t *testing.T) {
	var out bytes.Buffer

	w := TextWriter(&out)

	text := []byte("removed  4 kB  ~/a\x1b[2Jb\rc\u202e d\x07 \xff \u009b\n\tnext line: Café 📦\n")

	n, err := w.Write(text)
	require.NoError(t, err)
	assert.Equal(t, len(text), n, "the bytes it was given, not the bytes it wrote")

	assert.Equal(t, "removed  4 kB  ~/a\\x1b[2Jb\\rc\\u202e d\\a \\xff \\u009b\n\tnext line: Café 📦\n", out.String())
	assert.Same(t, w, TextWriter(w), "wrapping twice is wrapping once")
}

func TestTextWriterKeepsACharacterThatComesInTwoWrites(t *testing.T) {
	text := "Café 📦 \u65e5\u672c \x1b done\n"

	for cut := range len(text) {
		var out bytes.Buffer

		w := TextWriter(&out)

		for _, part := range []string{text[:cut], text[cut:]} {
			n, err := w.Write([]byte(part))
			require.NoError(t, err)
			require.Equal(t, len(part), n)
		}

		require.Equal(t, "Café 📦 \u65e5\u672c \\x1b done\n", out.String(), "cut at %d", cut)
	}

	// One byte at a time.
	var out bytes.Buffer

	w := TextWriter(&out)
	for i := range len(text) {
		_, err := w.Write([]byte{text[i]})
		require.NoError(t, err)
	}

	assert.Equal(t, "Café 📦 \u65e5\u672c \\x1b done\n", out.String())
}

type failing struct{}

var errWrite = errors.New("no room")

func (failing) Write([]byte) (int, error) { return 0, errWrite }

func TestTextWriterReportsAFailedWrite(t *testing.T) {
	_, err := TextWriter(failing{}).Write([]byte("text"))
	require.ErrorIs(t, err, errWrite)
}

// Whatever bytes go in, what comes out is valid text without a single
// character that does not draw, except the line feeds and tabs that
// were there.
func FuzzTextWriter(f *testing.F) {
	for _, seed := range []string{"plain", "a\x1b[2Jb", "\xff\xfe", "\u202e", "é\n\tü", "\xe2\x80", "\x00"} {
		f.Add(seed, 1)
	}

	f.Fuzz(func(t *testing.T, text string, cut int) {
		var out bytes.Buffer

		w := TextWriter(&out)
		cut = min(max(cut, 0), len(text))

		for _, part := range []string{text[:cut], text[cut:]} {
			if _, err := w.Write([]byte(part)); err != nil {
				t.Fatal(err)
			}
		}

		got := out.String()
		if !utf8.ValidString(got) {
			t.Fatalf("not valid text: %q", got)
		}

		if !plainText(strings.NewReplacer("\n", "", "\t", "").Replace(got)) {
			t.Fatalf("something that does not draw got through: %q", got)
		}

		if strings.Count(got, "\n") != strings.Count(text, "\n") {
			t.Fatalf("line feeds were added or lost: %q -> %q", text, got)
		}

		if v := Visible(text); !plainText(v) {
			t.Fatalf("Visible(%q) = %q is not plain", text, v)
		}

		if v := OneLine(text); !plainText(v) {
			t.Fatalf("OneLine(%q) = %q is not plain", text, v)
		}
	})
}
