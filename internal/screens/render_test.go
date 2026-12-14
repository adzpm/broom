package screens

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
)

// Drawing is what the window holds after a key: the text of each row,
// and the same with the colors and styles as a terminal holds them.
type Drawing struct {
	Text string
	ANSI string
}

// Draw draws what the interface shows now into a window of the size of
// the session, as the renderer of a program does: lines are cut at the
// width, wide characters take two cells, and what is not drawn is blank.
// sandbox is the place of the sandbox, to be written as /sandbox; token
// the random part of its name. noColor draws as for NO_COLOR.
func (s *Session) draw(sandbox, token string, noColor bool) Drawing {
	view := s.view()
	cols, rows := s.size()

	screen := uv.NewScreenBuffer(cols, rows)
	uv.NewStyledString(view.Content).Draw(screen, screen.Bounds())

	d := Drawing{Text: screen.String(), ANSI: screen.Render()}

	if noColor {
		var out bytes.Buffer

		w := &colorprofile.Writer{Forward: &out, Profile: colorprofile.Ascii}
		_, _ = w.WriteString(d.ANSI)
		d.ANSI = out.String()
	}

	d.Text = trimRows(normalize(d.Text, sandbox, token)) + "\n"
	d.ANSI = normalize(d.ANSI, sandbox, token) + "\n"

	return d
}

// runID is a run in the log of removals: the time it began, and the
// process that did it. The process is not the same twice.
var runID = regexp.MustCompile(`(\d{8}T\d{6}\.\d{9}Z)-\d+`)

// normalize makes a capture the same wherever it is made: the sandbox's
// own path is /sandbox (as screens.sh writes it), the random part of
// its name, which a path cut short may still show, is the same in every
// capture (the digits stay in every language), and so is the number of the process in the name of a run.
func normalize(text, sandbox, token string) string {
	text = strings.ReplaceAll(text, "/private"+sandbox, "/sandbox")
	text = strings.ReplaceAll(text, sandbox, "/sandbox")
	text = strings.ReplaceAll(text, token, "bs.0000")

	// A language that changes letters (the pseudo-language of accents)
	// has changed the name too, and left the digits.
	text = strings.ReplaceAll(text, "."+strings.TrimPrefix(token, "bs."), ".0000")

	return runID.ReplaceAllString(text, "${1}-12345")
}

// trimRows takes the blanks off the end of each row: a terminal's text
// is saved that way, whatever the style of the blanks.
func trimRows(text string) string {
	rows := strings.Split(text, "\n")
	for i, r := range rows {
		rows[i] = strings.TrimRight(r, " ")
	}

	return strings.Join(rows, "\n")
}
