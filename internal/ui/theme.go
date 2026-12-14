package ui

import (
	"image/color"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/adzpm/broom/internal/i18n"
)

// Theme is the set of styles every screen draws with: the Bristle
// design, a warm gradient from ember to lime on a quiet ground.
// Meaning never depends on color alone, so the interface reads the
// same with NO_COLOR: the cursor is a reversed band, states are words.
type Theme struct {
	Dark bool
	// Mono is true where colors are off (NO_COLOR, a terminal without
	// colors): there a band is not seen, and the row of the cursor
	// carries a pointer too.
	Mono bool
	// Lang is the BCP 47 tag of the language the interface speaks. It
	// decides how headings change case (Turkish has a dotted capital I;
	// Chinese, Japanese, Korean, Thai, Hindi and Bengali have no case).
	Lang string
	// Ramp is the brand gradient, from ember through saffron to lime.
	Ramp []color.Color

	Brand   lipgloss.Style // the application name
	Title   lipgloss.Style // headings
	Text    lipgloss.Style // ordinary text
	Muted   lipgloss.Style // secondary text
	Faint   lipgloss.Style // tracks, rules, what is barely there
	Accent  lipgloss.Style // highlights
	Hot     lipgloss.Style // the strongest color of the brand
	Good    lipgloss.Style // safe, done
	Warn    lipgloss.Style // caution, in use
	Bad     lipgloss.Style // failed, no access
	Key     lipgloss.Style // a key name in hints
	Rule    lipgloss.Style // separator lines
	Current lipgloss.Style // the row under the cursor, where not a band

	text, muted, faint color.Color
}

// language is the language new themes speak, until a setting changes
// it with SetLanguage.
var language = "en"

// SetLanguage sets the language of the themes made from now on.
func SetLanguage(tag string) { language = tag }

// NewTheme builds the theme for a dark or a light background.
func NewTheme(dark bool) Theme {
	pick := lipgloss.LightDark(dark)
	c := func(light, dark string) color.Color {
		return pick(lipgloss.Color(light), lipgloss.Color(dark))
	}

	ramp := []color.Color{c("#C2410C", "#FF6B35"), c("#B45309", "#FFB627"), c("#4D7C0F", "#C5E063")}
	text, muted, faint := c("#1F1B16", "#F3EEE7"), c("#6B6258", "#A0978C"), c("#D6CFC6", "#3E3833")
	plain := lipgloss.NewStyle()

	return Theme{
		Dark:    dark,
		Mono:    monochrome(),
		Lang:    language,
		Ramp:    ramp,
		Brand:   plain.Bold(true).Foreground(ramp[0]),
		Title:   plain.Bold(true).Foreground(text),
		Text:    plain.Foreground(text),
		Muted:   plain.Foreground(muted),
		Faint:   plain.Foreground(faint),
		Accent:  plain.Foreground(ramp[1]),
		Hot:     plain.Bold(true).Foreground(ramp[0]),
		Good:    plain.Foreground(ramp[2]),
		Warn:    plain.Bold(true).Foreground(c("#9A3412", "#FFB627")),
		Bad:     plain.Bold(true).Foreground(c("#B91C1C", "#FF7A70")),
		Key:     plain.Bold(true).Foreground(text),
		Rule:    plain.Foreground(faint),
		Current: plain.Bold(true).Foreground(text),
		text:    text,
		muted:   muted,
		faint:   faint,
	}
}

// Upper puts text in capitals the way its language does (Turkish has
// a dotted capital İ, Greek drops its accents). It is the one place
// that changes case: views never call strings.ToUpper.
func (t Theme) Upper(s string) string {
	return i18n.Upper(t.Lang, s)
}

// Heading draws a heading: in capitals, bold, in the brand gradient.
func (t Theme) Heading(s string) string {
	return t.Grad(t.Upper(s), 0)
}

// Label draws a short label in capitals and one style: a badge, a
// column head.
func (t Theme) Label(s string, style lipgloss.Style) string {
	return style.Render(t.Upper(s))
}

// Grad colors text along the brand ramp, one color per character as
// the eye sees it (a letter with its marks is one), shifted by phase
// (0..1) so that the gradient can travel.
func (t Theme) Grad(s string, phase float64) string {
	return gradient(s, phase, true, false, t.Ramp)
}

// Band draws text as a solid band in the brand gradient: every cell is
// reversed, so the color fills it. Without colors it is still a band.
func (t Theme) Band(s string, phase float64) string {
	return gradient(s, phase, true, true, t.Ramp)
}

// BandLight is a band in regular weight, for a second line under a
// band in bold.
func (t Theme) BandLight(s string, phase float64) string {
	return gradient(s, phase, false, true, t.Ramp)
}

// Selected draws a whole row as the cursor's band: its own colors give
// way to the band's, and it fills width. The band runs from edge to
// edge; a row too long for it is cut before the right margin.
func (t Theme) Selected(line string, width int) string {
	plain := FitRow(ansi.Strip(line), width)

	if t.Mono {
		plain = t.Point(plain)
	}

	return t.Band(plain, 0)
}

// Pointer marks the row of the cursor, but only where colors are off:
// the band shows the cursor everywhere else.
const Pointer = "▶"

// Point puts the pointer in the first cell of a cursor row when the
// theme is monochrome, and leaves the row as it is otherwise. The cell
// is the margin: the row does not move.
func (t Theme) Point(line string) string {
	if t.Mono && strings.HasPrefix(line, " ") {
		return Pointer + line[1:]
	}

	return line
}

var (
	monoOverride atomic.Pointer[bool] // nil as detected
	monoDetected = sync.OnceValue(func() bool {
		return colorprofile.Detect(os.Stdout, os.Environ()) == colorprofile.Ascii
	})
)

// SetMonochrome says that colors are off (or on) for the themes made
// from now on, instead of what the terminal says. It is for tests and
// for the screens, which are drawn without a terminal.
func SetMonochrome(on bool) { monoOverride.Store(&on) }

// monochrome says whether colors are off: NO_COLOR, or a terminal
// that has none. A pipe is not asked: it takes whatever is written.
func monochrome() bool {
	if on := monoOverride.Load(); on != nil {
		return *on
	}

	return monoDetected()
}

// Chip draws a key as a small reversed chip.
func (t Theme) Chip(k string) string {
	return lipgloss.NewStyle().Foreground(t.text).Reverse(true).Bold(true).Render(" " + k + " ")
}

// Line draws a horizontal separator.
func (t Theme) Line(width int) string {
	return t.Rule.Render(strings.Repeat("─", max(width, 0)))
}

// Bar draws a thin meter of the given width for a fraction 0..1, a
// share rather than progress (Lane draws progress): a gradient line
// over a faint track.
func (t Theme) Bar(width int, fraction float64) string {
	if width <= 0 {
		return ""
	}

	full, rest := eighths(width, fraction)

	return t.Grad(full, 0) + t.Faint.Render(strings.Repeat("─", rest))
}

// eighths fills a fraction of width cells with eighth blocks, and says
// how many cells are left.
func eighths(width int, fraction float64) (string, int) {
	fraction = min(max(fraction, 0), 1)
	cells := fraction * float64(width)
	whole := int(cells)
	part := int((cells - float64(whole)) * float64(len(partials)))

	full := strings.Repeat("━", whole)
	used := whole

	if part > 0 && whole < width {
		full += partials[part]
		used++
	}

	return full, width - used
}

// partials are the heads of a bar between whole cells.
var partials = []string{"", "╸", "╸", "╸", "━", "━", "━", "━"}

// gradient colors each grapheme of s along ramp.
func gradient(s string, phase float64, bold, reverse bool, ramp []color.Color) string {
	clusters := Graphemes(s)
	if len(clusters) == 0 {
		return ""
	}

	const steps = 64

	colors := blend(steps, ramp...)
	total := max(StringWidth(s), 1)

	var (
		b   strings.Builder
		col int
	)

	for _, g := range clusters {
		if g.Text == " " && !reverse {
			b.WriteByte(' ')

			col++

			continue
		}

		// A triangle wave over the ramp, so that a moving gradient has
		// no seam.
		x := math.Mod(float64(col)/float64(total)*rampSpan+phase, 1)
		x = 1 - math.Abs(2*x-1)

		style := lipgloss.NewStyle().Foreground(colors[int(x*float64(len(colors)-1))]).Bold(bold).Reverse(reverse)
		b.WriteString(style.Render(g.Text))

		col += g.Width
	}

	return b.String()
}

// rampSpan is how much of the ramp one line of text covers.
const rampSpan = 0.8

// Fit cuts or pads a single line to exactly width columns.
func Fit(s string, width int) string {
	if width <= 0 {
		return ""
	}

	w := StringWidth(s)
	if w > width {
		return PadRight(Truncate(s, width, "…"), width)
	}

	return s + strings.Repeat(" ", width-w)
}

// FitRow cuts or pads a single line of a screen to exactly width
// columns, as Fit does, and keeps what it cuts out of the right margin:
// a line too long for the width ends two cells before the edge, where
// text between the margins ends. A line that fits is left as it is:
// what fills the width to the cell (a rule, a band) goes from edge to
// edge.
func FitRow(s string, width int) string {
	if StringWidth(s) > width {
		return Fit(Fit(s, width-len(margin)), width)
	}

	return Fit(s, width)
}

// PadRight pads a line with spaces to width columns as they are seen,
// not as they are counted in bytes or runes: a CJK character takes two,
// a letter with its combining marks one. A longer line is left as it is.
func PadRight(s string, width int) string {
	return s + strings.Repeat(" ", max(width-StringWidth(s), 0))
}

// PadLeft right-aligns a line in a column of width columns.
func PadLeft(s string, width int) string {
	return strings.Repeat(" ", max(width-StringWidth(s), 0)) + s
}

// FitMiddle shortens a single line to at most width columns by
// cutting out its middle, so that both its beginning and its end stay
// readable. Paths are shortened this way: what tells two long paths
// apart is usually at the end.
func FitMiddle(s string, width int) string {
	total := StringWidth(s)
	if total <= width {
		return s
	}

	const ellipsis = "…"

	room := width - StringWidth(ellipsis)
	if room < 2 { //nolint:mnd // not even a character on each side
		return Truncate(s, max(width, 0), "")
	}

	// The end gets the larger share; the beginning keeps something.
	head := max(room*2/5, 1) //nolint:mnd // two fifths for the beginning
	tail := room - head

	return Truncate(s, head, "") + ellipsis + TruncateLeft(s, total-tail, "")
}

// Box cuts or pads a block of lines to exactly width by height. A line
// too long for the width is cut before the right margin (FitRow).
func Box(lines []string, width, height int) string {
	out := make([]string, 0, max(height, 0))

	for i := range max(height, 0) {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}

		out = append(out, FitRow(line, width))
	}

	return strings.Join(out, "\n")
}

// Buttons draws the two answers of a confirmation as buttons, three
// lines high and framed alike: the one that acts is framed in the brand
// gradient, which breathes as seconds go by, its label in bold; the
// other is quiet.
func (t Theme) Buttons(yesKey, yes, noKey, no string, seconds float64) []string {
	phase := 0.0
	if Motion() {
		phase = seconds / breathPeriod
	}

	yes = " " + yesKey + "  " + t.Upper(yes) + " "
	no = " " + noKey + "  " + t.Upper(no) + " "
	yw, nw := StringWidth(yes), StringWidth(no)

	return []string{
		t.Grad("┌"+strings.Repeat("─", yw)+"┐", phase) + "   " + t.Muted.Render("┌"+strings.Repeat("─", nw)+"┐"),
		t.Grad("│", phase) + t.Title.Render(yes) + t.Grad("│", phase+half) + "   " +
			t.Muted.Render("│") + t.Text.Render(no) + t.Muted.Render("│"),
		t.Grad("└"+strings.Repeat("─", yw)+"┘", phase) + "   " + t.Muted.Render("└"+strings.Repeat("─", nw)+"┘"),
	}
}

// Answers are the answers of a confirmation, ready to be put under it
// with margin before each line: big buttons on a screen of at least
// roomyRows rows, else a line of keys. The button that acts breathes
// as seconds go by.
func (t Theme) Answers(height int, seconds float64, margin, yes, no string) []string {
	if height < roomyRows {
		return []string{margin + t.KeyLine("y", yes, no)}
	}

	out := t.Buttons("y", yes, "n", no, seconds)
	for i := range out {
		out[i] = margin + out[i]
	}

	return out
}

// roomyRows is the height from which a screen has room for big digits
// and buttons.
const roomyRows = 18

// Seconds is a moment in seconds that only moves on, for what breathes
// or stirs on a screen that keeps no time of its own.
func Seconds() float64 {
	return float64(time.Now().UnixMilli()) / float64(time.Second/time.Millisecond)
}

// KeyLine is the answers of a confirmation on one line, for a low
// screen: y does it, n or esc goes back.
func (t Theme) KeyLine(yesKey, yes, no string) string {
	return t.Chip(yesKey) + " " + t.Text.Render(yes) + "    " + t.Chip("n") + t.Muted.Render(" / ") +
		t.Chip("esc") + " " + t.Text.Render(no)
}

// breathPeriod is how many seconds a button takes to breathe once;
// half is the other end of its frame.
const (
	breathPeriod = 3.0
	half         = 0.5
)
