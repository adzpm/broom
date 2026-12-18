// Package designer holds the tests of the screen designer, a page of
// plain HTML and JavaScript in this directory (see docs/DESIGNER.md).
// The page reads two files these tests write: js/theme.js, the Bristle
// theme as broom draws it, and js/captures.js, the captured screens it
// opens with (captures/*.ans, which the tests of internal/screens draw
// from the interface itself). Run `go test ./tools/designer -update`
// to write all of them again after the interface changes; without
// -update the tests fail when the theme, a capture or the page's file
// of captures is not what the interface draws now, so that the designer
// cannot fall behind. When node is installed, the tests also run the
// page's own tests (test/*.test.js) with it, and compare what the page
// draws with the captures cell by cell (cells_test.go).
package designer

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

var update = flag.Bool("update", false, "write js/theme.js, captures/*.ans and js/captures.js again")

// rampSteps is how many colors the gradient of broom is blended into
// (ui.gradient uses 64).
const rampSteps = 64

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

// glyphs are the drawings broom makes of its big digits, as plain
// text: the page colors them itself.
func glyphs() ([ui.BigRows]string, map[string][ui.BigRows]string) {
	th := ui.NewTheme(true)

	var digits [ui.BigRows]string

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

	return digits, marks
}

// themeJS is js/theme.js as the theme of broom makes it.
func themeJS(t *testing.T) []byte {
	t.Helper()

	ramp := func(dark bool) []string {
		th := ui.NewTheme(dark)

		out := make([]string, 0, rampSteps)
		for _, c := range lipgloss.Blend1D(rampSteps, th.Ramp...) {
			out = append(out, hex(c))
		}

		return out
	}

	digits, marks := glyphs()
	theme := map[string]any{
		"tokens":   colorTokens,
		"dark":     map[string]any{"colors": palette(ui.NewTheme(true)), "ramp": ramp(true)},
		"light":    map[string]any{"colors": palette(ui.NewTheme(false)), "ramp": ramp(false)},
		"styles":   styles(t),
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

// parallel runs a slow test (Chrome, node, the screens drawn again) at
// the same time as the other slow ones: without -update they only read
// the files of this folder, and write in folders of their own. With
// -update they write what the next ones read (captures/ before
// js/captures.js), so they run one after another, in the order of the
// files.
func parallel(t *testing.T) {
	t.Helper()

	if !*update {
		t.Parallel()
	}
}

func TestThemeFileIsBroomsTheme(t *testing.T) {
	same(t, filepath.Join("js", "theme.js"), themeJS(t))
}

// order is the order the captured screens open in: the way through
// junk cleanup first, then the settings, then the other modules, each
// with the screens that differ in what they draw.
var order = []string{
	"01-home", "18-scanning", "02-review", "03-details", "04-filter", "05-help", "08-confirm",
	"10-summary", "13-summary-with-problems", "20-nothing-to-clean", "16-confirm-wide",
	"settings-01-main", "settings-02-motion", "settings-03-limit", "settings-05-exclusions",
	"settings-07-rules", "settings-08-wide",
	"uninstall-02-applications", "uninstall-08-application", "uninstall-14-confirm", "uninstall-24-orphans",
	"large-03-by-type", "large-05-in-use", "large-08-limits",
	"dupes-01-home", "dupes-06-review", "dupes-07-details", "dupes-17-confirm",
	"startup-02-list", "startup-03-details-pane", "startup-05-confirm-disable",
	"diskusage/02-home", "diskusage/04-downloads", "diskusage/19-volume-page", "diskusage/23-snapshot-confirm",
	"updates-04-checked", "updates-05-two-sources-checked",
	"undo-02-runs", "undo-09-confirm",
	"artifacts-02-review", "artifacts-03-details", "artifacts-09-confirm",
}

// resized are captures of screens of order in a larger terminal that
// keeps the same frame: the designer resizes the screen of 80x24 to them
// by the constraints of its blocks alone and compares
// (test/resize.test.js). They are captured with the others, not opened
// by the page.
var resized = map[string]string{
	"19-home-wider":          "01-home",
	"21-review-wider":        "02-review",
	"22-confirm-wider":       "08-confirm",
	"settings-11-main-wider": "settings-01-main",
	"dupes-24-wide-confirm":  "dupes-17-confirm",
}

// captured is every screen captured in captures/: those the page opens
// with, then the larger ones.
func captured() []string {
	out := slices.Clone(order)
	more := make([]string, 0, len(resized))

	for name := range resized {
		more = append(more, name)
	}

	slices.Sort(more)

	return append(out, more...)
}

// capture is one screen of js/captures.js.
type capture struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Cols   int    `json:"cols"`
	Rows   int    `json:"rows"`
	ANSI   string `json:"ansi"`
}

// listed is one screen of scripts/screens.sh --list, the one list of
// the screens: the window it is taken in, and whether only a terminal
// can capture it (it is caught half way).
type listed struct {
	cols, rows int
	terminal   bool
}

// screensList reads the list of screens from scripts/screens.sh.
func screensList(t *testing.T) map[string]listed {
	t.Helper()

	cmd := exec.CommandContext(t.Context(), "bash", filepath.Join("..", "..", "scripts", "screens.sh"), "--list")

	out, err := cmd.Output()
	require.NoError(t, err)

	list := map[string]listed{}

	for line := range strings.SplitSeq(string(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 6 {
			continue
		}

		cols, err1 := strconv.Atoi(f[1])
		rows, err2 := strconv.Atoi(f[2])
		require.NoError(t, errors.Join(err1, err2), line)

		list[f[0]] = listed{cols: cols, rows: rows, terminal: f[5] == "1"}
	}

	require.NotEmpty(t, list)

	return list
}

// sizes is the window each screen is taken at.
func sizes(t *testing.T) map[string][2]int {
	t.Helper()

	out := map[string][2]int{}
	for name, l := range screensList(t) {
		out[name] = [2]int{l.cols, l.rows}
	}

	return out
}

// drawn draws the screens with the tests of internal/screens (the real
// interface, in the process) and returns the folder of their .ans files.
func drawn(t *testing.T) (string, []byte) {
	t.Helper()

	if runtime.GOOS != "darwin" {
		t.Skip("the screens are drawn over a macOS sandbox")
	}

	goBin, err := exec.LookPath("go")
	require.NoError(t, err)

	dir := t.TempDir()

	cmd := exec.CommandContext(t.Context(), goBin, "test", "-count=1", "-timeout", "10m",
		"../../internal/screens", "-lang", "en", "-ansi", dir)

	cmd.Env = append(os.Environ(), "BROOM_SCREENS_UPDATE=", "BROOM_SCREENS_SCREEN=", "BROOM_SCREENS_ANSI=")

	// Whether docs/screens is up to date is the business of that test;
	// here only the colored copies it writes count.
	log, _ := cmd.CombinedOutput()

	return dir, log
}

// trimBlanks takes the blanks off the end of each row of a capture
// where they are only the room the window leaves (they follow a reset of
// the style, or no style at all): the interface fills the window row by
// row, and how many blanks it adds after the number of a process in the
// name of a run (broom's log of removals) depends on how many digits
// that number has. Blanks in a style (a band that runs to the edge)
// stay.
func trimBlanks(ans []byte) []byte {
	rows := strings.Split(string(ans), "\n")

	for i, row := range rows {
		bare := strings.TrimRight(row, " ")
		if bare == row {
			continue
		}

		if strings.HasSuffix(bare, "\x1b[m") || strings.HasSuffix(bare, "\x1b[0m") || !strings.Contains(bare, "\x1b") {
			rows[i] = bare
		}
	}

	return []byte(strings.Join(rows, "\n"))
}

// TestCapturesAreWhatBroomDraws fails when a capture in captures/ is
// not what the interface draws now, byte for byte, with its colors:
// the designer opens with these screens, so a change to the interface
// that is not followed by `go test ./tools/designer -update` leaves it
// behind. The screens only a terminal can capture (18-scanning is
// caught half way) cannot be drawn in the process: their text must be
// that of docs/screens, which scripts/screens.sh --terminal writes.
func TestCapturesAreWhatBroomDraws(t *testing.T) {
	parallel(t)

	dir, log := drawn(t)
	list := screensList(t)

	var stale []string

	for _, name := range captured() {
		rel := filepath.FromSlash(name) + ".ans"
		file := filepath.Join("captures", rel)

		if list[name].terminal {
			checkTerminalCapture(t, name, file)

			continue
		}

		raw, err := os.ReadFile(filepath.Join(dir, rel))
		require.NoError(t, err, "the tests of internal/screens did not draw %s:\n%s", name, log)

		want := trimBlanks(raw)

		if *update {
			require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
			require.NoError(t, os.WriteFile(file, want, 0o644))

			continue
		}

		got, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(got, want) {
			stale = append(stale, name)
		}
	}

	assert.Empty(t, stale, "these captures are not what broom draws now: go test ./tools/designer -update")

	if *update {
		removeUnlisted(t)
	}
}

// removeUnlisted deletes the captures that are not in the list any more.
func removeUnlisted(t *testing.T) {
	t.Helper()

	require.NoError(t, filepath.WalkDir("captures", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".ans") {
			return err
		}

		rel, _ := filepath.Rel("captures", path)
		if !slices.Contains(captured(), filepath.ToSlash(strings.TrimSuffix(rel, ".ans"))) {
			return os.Remove(path)
		}

		return nil
	}))
}

// checkTerminalCapture checks a capture only a terminal makes against
// the text of docs/screens: the same screen, and its progress lane the
// one the theme draws.
func checkTerminalCapture(t *testing.T, name, file string) {
	t.Helper()

	raw, err := os.ReadFile(file)
	require.NoError(t, err, "capture it with scripts/screens.sh --ansi tools/designer/captures %s", name)

	text, err := os.ReadFile(filepath.Join("..", "..", "docs", "screens", filepath.FromSlash(name)+".txt"))
	require.NoError(t, err)

	plain := func(s string) []string {
		var lines []string
		for line := range strings.SplitSeq(ansi.Strip(s), "\n") {
			lines = append(lines, strings.TrimRight(expandTabs(line), " "))
		}

		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}

		return lines
	}

	assert.Equal(t, plain(string(text)), plain(string(raw)),
		"%s is not the screen of docs/screens: scripts/screens.sh --ansi tools/designer/captures %s", name, name)

	// The lane is drawn by the theme: the same glyphs for the same
	// fraction.
	th := ui.NewTheme(true)

	for _, line := range plain(string(raw)) {
		lane := strings.TrimSpace(line)
		if n := len([]rune(lane)); n > 20 && strings.Trim(lane, "█▏▎▍▌▋▊▉░") == "" {
			found := false

			// By eighths of a cell, as the lane grows.
			for i := 0; i <= 8*n && !found; i++ {
				found = ansi.Strip(th.Lane(n, float64(i)/float64(8*n))) == lane
			}

			assert.True(t, found, "%s: the progress lane is not one the theme draws:\n%s", name, lane)
		}
	}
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
		assert.True(t, slices.Contains(captured(), name), "%s is captured but not in the lists of the designer", name)
	}
}

func TestCapturesFitTheirScreen(t *testing.T) {
	size := sizes(t)

	for _, name := range captured() {
		raw, err := os.ReadFile(filepath.Join("captures", filepath.FromSlash(name)+".ans"))
		require.NoError(t, err)

		// Blank lines at the bottom are left out of the file.
		lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
		assert.LessOrEqual(t, len(lines), size[name][1], name)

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

// fixtures are what the interface draws, for the page's own tests to
// compare with what the page draws: the progress lane and the share
// bar of ui.Theme at some widths and fractions, as plain text.
func fixtures(t *testing.T) string {
	t.Helper()

	th := ui.NewTheme(true)

	type drawing struct {
		Width    int     `json:"width"`
		Fraction float64 `json:"fraction"`
		Text     string  `json:"text"`
	}

	const total = 3 * 20

	lanes, bars := make([]drawing, 0, total), make([]drawing, 0, total)

	for _, width := range []int{10, 37, 72} {
		for i := range 17 {
			f := float64(i) / 16
			lanes = append(lanes, drawing{width, f, ansi.Strip(th.Lane(width, f))})
			bars = append(bars, drawing{width, f, ansi.Strip(th.Bar(width, f))})
		}

		for _, f := range []float64{0.0123, 0.3623, 0.999} {
			lanes = append(lanes, drawing{width, f, ansi.Strip(th.Lane(width, f))})
			bars = append(bars, drawing{width, f, ansi.Strip(th.Bar(width, f))})
		}
	}

	body, err := json.Marshal(map[string]any{"lanes": lanes, "bars": bars})
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "fixtures.json")
	require.NoError(t, os.WriteFile(path, body, 0o644))

	return path
}

// TestThePage runs the page's own tests when node is installed: the
// model of version 5 (test/core.test.js: the import, components and
// overrides, files, migration, the brief; test/clipboard.test.js: copy
// and paste; test/constraints.test.js and test/resize.test.js: how blocks
// follow a resize, against broom's larger captures) and the designer of
// version 4
// that opens older files (test/legacy.test.js).
func TestThePage(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed: the page's own tests are skipped")
	}

	parallel(t)

	cmd := exec.CommandContext(t.Context(), node, "--test",
		filepath.Join("test", "core.test.js"), filepath.Join("test", "clipboard.test.js"),
		filepath.Join("test", "constraints.test.js"), filepath.Join("test", "resize.test.js"),
		filepath.Join("test", "legacy.test.js"))
	cmd.Env = append(os.Environ(), "BROOM_DESIGNER_FIXTURES="+fixtures(t))

	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
}
