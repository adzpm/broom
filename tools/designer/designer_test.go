// Package designer holds the tests of the screen designer, a page of
// plain HTML and JavaScript in this directory (see docs/DESIGNER.md).
// The page reads two files these tests write: js/theme.js, the Bristle
// theme as broom draws it, and js/captures.js, the captured screens it
// opens with. Run `go test ./tools/designer -update` to write them
// again after the theme or the captures change; without -update the
// tests fail when either is out of date. When node is installed, the
// tests also run the page's own tests (test/core.test.js) with it.
package designer

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/ui"
)

var update = flag.Bool("update", false, "write js/theme.js and js/captures.js again")

// rampSteps is how many colors the gradient of broom is blended into
// (ui.gradient and ui.Theme.Logo use 64).
const rampSteps = 64

// mixSteps is how many colors ui.Mix blends two colors into.
const mixSteps = 33

// hex writes a color as #RRGGBB.
func hex(c color.Color) string {
	if c == nil {
		return ""
	}

	r, g, b, _ := c.RGBA()

	return fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
}

// palette is the colors of one theme by token name.
func palette(th ui.Theme) map[string]string {
	return map[string]string{
		"ember":   hex(th.Ramp[0]),
		"saffron": hex(th.Ramp[1]),
		"lime":    hex(th.Ramp[2]),
		"text":    hex(th.Text.GetForeground()),
		"muted":   hex(th.Muted.GetForeground()),
		"faint":   hex(th.Faint.GetForeground()),
		"warn":    hex(th.Warn.GetForeground()),
		"bad":     hex(th.Bad.GetForeground()),
	}
}

// colorTokens are the token names in the order the page lists them.
var colorTokens = []string{"text", "muted", "faint", "ember", "saffron", "lime", "warn", "bad"}

// style is a style of the theme as the page knows it: a color token
// (or "gradient", the brand ramp) and whether it is bold.
type style struct {
	Fg   string `json:"fg"`
	Bold bool   `json:"bold"`
	Note string `json:"note"`
}

// token finds the color token a style's foreground is, in both themes.
func token(t *testing.T, dark, light lipgloss.Style) string {
	t.Helper()

	d, l := palette(ui.NewTheme(true)), palette(ui.NewTheme(false))
	for _, name := range colorTokens {
		if d[name] == hex(dark.GetForeground()) && l[name] == hex(light.GetForeground()) {
			return name
		}
	}

	require.Failf(t, "no token", "dark %s, light %s", hex(dark.GetForeground()), hex(light.GetForeground()))

	return ""
}

// styles are the named styles of ui.Theme, read from the theme itself.
func styles(t *testing.T) map[string]style {
	t.Helper()

	d, l := ui.NewTheme(true), ui.NewTheme(false)
	named := []struct {
		name     string
		dark     lipgloss.Style
		light    lipgloss.Style
		bold     bool
		describe string
	}{
		{"brand", d.Brand, l.Brand, d.Brand.GetBold(), "the application name"},
		{"title", d.Title, l.Title, d.Title.GetBold(), "headings"},
		{"text", d.Text, l.Text, d.Text.GetBold(), "ordinary text"},
		{"muted", d.Muted, l.Muted, d.Muted.GetBold(), "secondary text"},
		{"faint", d.Faint, l.Faint, d.Faint.GetBold(), "tracks, rules, what is barely there"},
		{"accent", d.Accent, l.Accent, d.Accent.GetBold(), "highlights"},
		{"hot", d.Hot, l.Hot, d.Hot.GetBold(), "the strongest color of the brand"},
		{"good", d.Good, l.Good, d.Good.GetBold(), "safe, done"},
		{"warn", d.Warn, l.Warn, d.Warn.GetBold(), "caution, in use"},
		{"bad", d.Bad, l.Bad, d.Bad.GetBold(), "failed, no access"},
		{"key", d.Key, l.Key, d.Key.GetBold(), "a key name in hints"},
		{"rule", d.Rule, l.Rule, d.Rule.GetBold(), "separator lines"},
		{"current", d.Current, l.Current, d.Current.GetBold(), "the row under the cursor, where not a band"},
	}

	out := map[string]style{}
	for _, n := range named {
		out[n.name] = style{Fg: token(t, n.dark, n.light), Bold: n.bold, Note: n.describe}
	}

	return out
}

// glyphs are the drawings broom makes of its logo and its big digits,
// as plain text: the page colors them itself.
func glyphs() ([]string, [ui.BigRows]string, map[string][ui.BigRows]string) {
	th := ui.NewTheme(true)

	var digits [ui.BigRows]string

	lines := th.Logo(0, 1)
	logo := make([]string, 0, len(lines))

	for _, l := range lines {
		logo = append(logo, ansi.Strip(l))
	}

	big := th.Big("0123456789 X")
	for i, r := range big {
		digits[i] = strings.TrimRight(ansi.Strip(r), " X")
	}

	marks := map[string][ui.BigRows]string{}

	for _, m := range []string{".", ","} {
		rows := th.Big("0" + m + "0 X")

		var g [ui.BigRows]string

		for i, r := range rows {
			plain := []rune(ansi.Strip(r))
			g[i] = string(plain[4:5]) // after the first digit and its gap
		}

		marks[m] = g
	}

	return logo, digits, marks
}

// themeJS is js/theme.js as the theme of broom makes it.
func themeJS(t *testing.T) []byte {
	t.Helper()

	// The dust of the progress lane is a blend of faint into muted
	// (ui.Mix blends 33 steps).
	dust := func(dark bool) []string {
		th := ui.NewTheme(dark)

		out := make([]string, 0, mixSteps)
		for _, c := range lipgloss.Blend1D(mixSteps, th.Faint.GetForeground(), th.Muted.GetForeground()) {
			out = append(out, hex(c))
		}

		return out
	}

	ramp := func(dark bool) []string {
		th := ui.NewTheme(dark)

		out := make([]string, 0, rampSteps)
		for _, c := range lipgloss.Blend1D(rampSteps, th.Ramp...) {
			out = append(out, hex(c))
		}

		return out
	}

	logo, digits, marks := glyphs()
	theme := map[string]any{
		"tokens":   colorTokens,
		"dark":     map[string]any{"colors": palette(ui.NewTheme(true)), "ramp": ramp(true), "dust": dust(true)},
		"light":    map[string]any{"colors": palette(ui.NewTheme(false)), "ramp": ramp(false), "dust": dust(false)},
		"styles":   styles(t),
		"logo":     logo,
		"big":      digits,
		"bigMarks": marks,
		"pointer":  ui.Pointer,
	}

	body, err := json.MarshalIndent(theme, "", "  ")
	require.NoError(t, err)

	var b bytes.Buffer

	b.WriteString("// The Bristle theme of broom (internal/ui), for the screen designer.\n")
	b.WriteString("// Written by `go test ./tools/designer -update`; do not edit by hand.\n")
	b.WriteString("window.BROOM_THEME = ")
	b.Write(body)
	b.WriteString(";\n")

	return b.Bytes()
}

// same writes a generated file with -update, and otherwise checks that
// the file on disk is what would be written.
func same(t *testing.T, path string, want []byte) {
	t.Helper()

	if *update {
		require.NoError(t, os.WriteFile(path, want, 0o644))

		return
	}

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got), "%s is out of date: go test ./tools/designer -update", path)
}

func TestThemeFileIsBroomsTheme(t *testing.T) {
	same(t, filepath.Join("js", "theme.js"), themeJS(t))
}

// order is the order the captured screens open in: the way through
// junk cleanup first, then the settings and the other modules.
var order = []string{
	"01-home", "18-scanning", "02-review", "03-details", "04-filter", "05-help", "08-confirm",
	"10-summary", "16-confirm-wide", "settings-01-main", "uninstall-02-applications",
	"uninstall-08-application", "large-03-by-type", "dupes-06-review", "startup-02-list",
	"diskusage/02-home", "undo-02-runs",
}

// capture is one screen of js/captures.js.
type capture struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Cols   int    `json:"cols"`
	Rows   int    `json:"rows"`
	ANSI   string `json:"ansi"`
}

// sizes reads from scripts/screens.sh the size each screen is taken at.
func sizes(t *testing.T) map[string][2]int {
	t.Helper()

	script, err := os.ReadFile(filepath.Join("..", "..", "scripts", "screens.sh"))
	require.NoError(t, err)

	wide := regexp.MustCompile(`(?m)^W="(\d+) (\d+)"`).FindStringSubmatch(string(script))
	require.NotNil(t, wide, "the wide size of screens.sh")

	out := map[string][2]int{}
	shot := regexp.MustCompile(`(?m)\bshot (\S+) (?:(\d+) (\d+)|\$W)\s`)

	for _, m := range shot.FindAllStringSubmatch(string(script), -1) {
		cols, rows := m[2], m[3]
		if cols == "" {
			cols, rows = wide[1], wide[2]
		}

		c, _ := strconv.Atoi(cols)
		r, _ := strconv.Atoi(rows)
		out[m[1]] = [2]int{c, r}
	}

	return out
}

// capturesJS is js/captures.js as the captures in captures/ make it.
func capturesJS(t *testing.T) []byte {
	t.Helper()

	size := sizes(t)

	list := make([]capture, 0, len(order))

	for _, name := range order {
		raw, err := os.ReadFile(filepath.Join("captures", filepath.FromSlash(name)+".ans"))
		require.NoError(t, err, "capture it with scripts/screens.sh --ansi tools/designer/captures %s", name)

		s, ok := size[name]
		require.True(t, ok, "%s is not a screen of scripts/screens.sh", name)

		list = append(list, capture{
			Name: name, Source: "docs/screens/" + name + ".txt", Cols: s[0], Rows: s[1],
			ANSI: strings.TrimRight(string(raw), "\n"),
		})
	}

	var b bytes.Buffer

	b.WriteString("// The screens of broom as scripts/screens.sh --ansi captured them\n")
	b.WriteString("// (tools/designer/captures), for the screen designer to open with.\n")
	b.WriteString("// Written by `go test ./tools/designer -update`; do not edit by hand.\n")
	b.WriteString("window.BROOM_CAPTURES = [\n")

	for i, c := range list {
		line, err := json.Marshal(c)
		require.NoError(t, err)
		b.Write(line)

		if i < len(list)-1 {
			b.WriteString(",")
		}

		b.WriteString("\n")
	}

	b.WriteString("];\n")

	return b.Bytes()
}

func TestCapturesFileHoldsTheCaptures(t *testing.T) {
	same(t, filepath.Join("js", "captures.js"), capturesJS(t))
}

func TestEveryCaptureIsInTheList(t *testing.T) {
	var found []string

	require.NoError(t, filepath.WalkDir("captures", func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".ans") {
			rel, _ := filepath.Rel("captures", path)
			found = append(found, filepath.ToSlash(strings.TrimSuffix(rel, ".ans")))
		}

		return err
	}))

	for _, name := range found {
		assert.True(t, slices.Contains(order, name), "%s is captured but not in the list the designer opens", name)
	}
}

func TestCapturesFitTheirScreen(t *testing.T) {
	size := sizes(t)

	for _, name := range order {
		raw, err := os.ReadFile(filepath.Join("captures", filepath.FromSlash(name)+".ans"))
		require.NoError(t, err)

		lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
		assert.Len(t, lines, size[name][1], name)

		for i, l := range lines {
			plain := ansi.Strip(l)
			assert.LessOrEqual(t, ui.StringWidth(expandTabs(plain)), size[name][0], "%s, line %d", name, i+1)
		}
	}
}

// expandTabs puts tab stops every eight columns, as tmux writes runs
// of blanks.
func expandTabs(s string) string {
	const stop = 8

	var (
		b   strings.Builder
		col int
	)

	for _, r := range s {
		if r == '\t' {
			n := stop - col%stop
			b.WriteString(strings.Repeat(" ", n))
			col += n

			continue
		}

		b.WriteRune(r)
		col += ui.StringWidth(string(r))
	}

	return b.String()
}

// TestThePage runs the page's own tests (test/core.test.js) when node
// is installed: loading and saving a design, and importing captures.
func TestThePage(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed: the page's own tests are skipped")
	}

	cmd := exec.CommandContext(t.Context(), node, "--test", filepath.Join("test", "core.test.js"))

	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
}
