package designer

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/ui"
)

// cell is one cell of a terminal: its character (a grapheme; "" for
// the second cell of a wide one) and how it is drawn.
type cell struct {
	ch                              string
	fg, bg                          string
	bold, faint, reverse, underline bool
}

// grid is a screen of cells, rows by columns.
type grid [][]cell

// basic are the sixteen colors of a terminal (xterm's), as the
// designer reads them.
var basic = []string{
	"#000000", "#CD0000", "#00CD00", "#CDCD00", "#0000EE", "#CD00CD", "#00CDCD", "#E5E5E5",
	"#7F7F7F", "#FF0000", "#00FF00", "#FFFF00", "#5C5CFF", "#FF00FF", "#00FFFF", "#FFFFFF",
}

// attributes are what the plain codes of a Select Graphic Rendition do
// to a cell's look.
var attributes = map[int]func(c *cell){
	0:  func(c *cell) { *c = cell{} },
	1:  func(c *cell) { c.bold = true },
	2:  func(c *cell) { c.faint = true },
	22: func(c *cell) { c.bold, c.faint = false, false },
	4:  func(c *cell) { c.underline = true },
	24: func(c *cell) { c.underline = false },
	7:  func(c *cell) { c.reverse = true },
	27: func(c *cell) { c.reverse = false },
	39: func(c *cell) { c.fg = "" },
	49: func(c *cell) { c.bg = "" },
}

// basicColor is the color a code of the sixteen sets, and whether it
// is the foreground's.
func basicColor(n int) (string, bool, bool) {
	switch {
	case n >= 30 && n <= 37:
		return basic[n-30], true, true
	case n >= 90 && n <= 97:
		return basic[n-90+8], true, true
	case n >= 40 && n <= 47:
		return basic[n-40], false, true
	case n >= 100 && n <= 107:
		return basic[n-100+8], false, true
	}

	return "", false, false
}

// sgr applies the parameters of a Select Graphic Rendition to a cell's
// look.
func sgr(c *cell, params string) {
	if params == "" {
		params = "0"
	}

	p := strings.FieldsFunc(params, func(r rune) bool { return r == ';' || r == ':' })
	num := func(i int) int {
		if i >= len(p) {
			return 0
		}

		n, _ := strconv.Atoi(p[i])

		return n
	}

	for i := 0; i < len(p); i++ {
		n := num(i)

		if f, ok := attributes[n]; ok {
			f(c)

			continue
		}

		if color, fg, ok := basicColor(n); ok {
			if fg {
				c.fg = color
			} else {
				c.bg = color
			}

			continue
		}

		if (n == 38 || n == 48) && num(i+1) == 2 {
			color := fmt.Sprintf("#%02X%02X%02X", num(i+2), num(i+3), num(i+4))
			if n == 38 {
				c.fg = color
			} else {
				c.bg = color
			}

			i += 4
		}
	}
}

// screenParser reads the lines of a capture into a grid.
type screenParser struct {
	g    grid
	look cell
	x, y int
}

// put writes a character of width w at the cursor, in the look of now.
func (p *screenParser) put(ch string, w int) {
	cols := len(p.g[p.y])
	if p.x+w > cols {
		p.x += w

		return
	}

	c := p.look
	c.ch = ch
	p.g[p.y][p.x] = c

	if w == 2 {
		c.ch = ""
		p.g[p.y][p.x+1] = c
	}

	p.x += w
}

// line reads one line: escape sequences change the look, a tab goes to
// the next stop of eight columns, the rest is graphemes.
func (p *screenParser) line(line string) {
	for len(line) > 0 {
		switch {
		case strings.HasPrefix(line, "\x1b["):
			end := strings.IndexFunc(line[2:], func(r rune) bool { return r >= 0x40 && r <= 0x7e })
			if end < 0 {
				return
			}

			if line[2+end] == 'm' {
				sgr(&p.look, line[2:2+end])
			}

			line = line[3+end:]
		case line[0] == '\t':
			for to := (p.x/8 + 1) * 8; p.x < to && p.x < len(p.g[p.y]); {
				p.put(" ", 1)
			}

			line = line[1:]
		default:
			next := strings.IndexAny(line, "\x1b\t")
			if next < 0 {
				next = len(line)
			}

			for _, gr := range ui.Graphemes(line[:next]) {
				p.put(gr.Text, gr.Width)
			}

			line = line[next:]
		}
	}
}

// parseANSI reads a capture (text with escape sequences, as the
// terminal or the tests of internal/screens wrote it) into a grid of
// cols by rows: what a terminal shows.
func parseANSI(text string, cols, rows int) grid {
	p := screenParser{g: make(grid, rows)}
	for y := range p.g {
		p.g[y] = make([]cell, cols)
		for x := range p.g[y] {
			p.g[y][x] = cell{ch: " "}
		}
	}

	for y, line := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		if y >= rows {
			break
		}

		p.look, p.x, p.y = cell{}, 0, y
		p.line(line)
	}

	return p.g
}

// sameCell compares two cells as a terminal shows them.
func sameCell(a, b cell) bool {
	if a.ch != b.ch {
		return false
	}

	if !a.visible() && !b.visible() {
		return true
	}

	return a == b
}

func (c cell) String() string {
	var attrs []string

	for _, a := range []struct {
		on   bool
		name string
	}{{c.bold, "bold"}, {c.faint, "faint"}, {c.reverse, "reverse"}, {c.underline, "underline"}} {
		if a.on {
			attrs = append(attrs, a.name)
		}
	}

	return fmt.Sprintf("%q fg %s bg %s %s", c.ch, c.fg, c.bg, strings.Join(attrs, " "))
}

// visible tells whether a cell shows anything: a blank with no
// background, no reverse and no underline shows the terminal's own
// ground, whatever its color and weight.
func (c cell) visible() bool {
	return c.ch != " " || c.bg != "" || c.reverse || c.underline
}

// drawnCells is what the designer draws: every screen it opens with
// and every component it ships, as test/export.js prints them from
// the code the canvas draws with.
type drawnCells struct {
	Screens []struct {
		Name       string     `json:"name"`
		Cols       int        `json:"cols"`
		Rows       int        `json:"rows"`
		Components []string   `json:"components"`
		Cells      [][][4]any `json:"cells"`
	} `json:"screens"`
	Components []struct {
		ID   string `json:"id"`
		From string `json:"from"`
		Rect *struct {
			X int `json:"x"`
			Y int `json:"y"`
			W int `json:"w"`
			H int `json:"h"`
		} `json:"rect"`
		Cells [][][4]any `json:"cells"`
	} `json:"components"`
}

func toGrid(rows [][][4]any) grid {
	g := make(grid, len(rows))

	for y, row := range rows {
		g[y] = make([]cell, len(row))

		for x, c := range row {
			ch, _ := c[0].(string)
			fg, _ := c[1].(string)
			bg, _ := c[2].(string)
			f, _ := c[3].(float64)
			flags := int(f)
			g[y][x] = cell{
				ch: ch, fg: fg, bg: bg,
				bold: flags&1 != 0, faint: flags&2 != 0, reverse: flags&4 != 0, underline: flags&8 != 0,
			}
		}
	}

	return g
}

// diff lists the cells of the window x0,y0 (w by h) of want where got,
// read from 0,0, differs.
func diff(want, got grid, x0, y0, w, h int) []string {
	var out []string

	for y := range h {
		for x := range w {
			a := want[y0+y][x0+x]

			b := cell{ch: " "}
			if y < len(got) && x < len(got[y]) {
				b = got[y][x]
			}

			if !sameCell(a, b) {
				out = append(out, fmt.Sprintf("cell %d,%d: broom draws %s, the designer %s", x0+x, y0+y, a, b))
			}
		}
	}

	return out
}

// designerCells runs test/export.js with node. Where node is missing
// the test is skipped on a laptop and fails on CI, where it must run.
func designerCells(t *testing.T) drawnCells {
	t.Helper()

	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			require.NoError(t, err, "node is needed to check what the designer draws")
		}

		t.Skip("node is not installed: what the designer draws is not checked")
	}

	out, err := exec.CommandContext(t.Context(), node, filepath.Join("test", "export.js")).Output()
	require.NoError(t, err)

	var d drawnCells
	require.NoError(t, json.Unmarshal(out, &d))

	return d
}

// TestDesignerDrawsWhatBroomDraws renders every screen the designer
// opens with, and every component it ships, with the code its canvas
// draws with, and compares them cell by cell (character, colors, bold,
// faint, reverse, underline) with the captures of broom: there must be
// no difference. With TestCapturesAreWhatBroomDraws (the captures are
// what the interface draws now) it fails whenever broom's interface
// changes and the designer is not written again (task designer:update).
func TestDesignerDrawsWhatBroomDraws(t *testing.T) {
	d := designerCells(t)
	size := sizes(t)

	captures := map[string]grid{}

	for _, name := range order {
		raw, err := os.ReadFile(filepath.Join("captures", filepath.FromSlash(name)+".ans"))
		require.NoError(t, err)

		captures[name] = parseANSI(string(raw), size[name][0], size[name][1])
	}

	seen := map[string]bool{}

	for _, s := range d.Screens {
		want, ok := captures[s.Name]
		if !assert.True(t, ok, "the designer opens %s, which is not a capture", s.Name) {
			continue
		}

		seen[s.Name] = true

		assert.Equal(t, [2]int{s.Cols, s.Rows}, size[s.Name], s.Name)

		diffs := diff(want, toGrid(s.Cells), 0, 0, s.Cols, s.Rows)
		assert.Empty(t, diffs, "%s: the designer does not draw what broom draws (%d cells differ)", s.Name, len(diffs))
	}

	for _, name := range order {
		assert.True(t, seen[name], "the designer does not open %s", name)
	}

	for _, c := range d.Components {
		if !assert.NotNil(t, c.Rect, "%s is not found in its capture, %s", c.ID, c.From) {
			continue
		}

		want, ok := captures[c.From]
		if !assert.True(t, ok, "%s is made from %s, which is not a capture", c.ID, c.From) {
			continue
		}

		diffs := diff(want, toGrid(c.Cells), c.Rect.X, c.Rect.Y, c.Rect.W, c.Rect.H)
		assert.Empty(t, diffs, "component %s does not draw what broom draws in %s (%d cells differ)",
			c.ID, c.From, len(diffs))
	}
}

// TestTitleBarIsAComponentOfEveryScreenWithOne checks that the import
// finds broom's parts: a screen with a title bar has it as an instance
// of the Title bar, and so on.
func TestTitleBarIsAComponentOfEveryScreenWithOne(t *testing.T) {
	d := designerCells(t)

	bars := 0

	for _, s := range d.Screens {
		has := strings.Join(s.Components, " ")
		if strings.Contains(has, "k-titlebar") {
			bars++
		}

		assert.True(t, strings.Contains(has, "k-titlebar") || strings.Contains(has, "k-masthead"),
			"%s has neither a title bar nor a masthead", s.Name)
		// The help has a line of its own at its foot (App.footer, a.help).
		if s.Name != "05-help" {
			assert.Contains(t, has, "k-keyhints", "%s has no key hints", s.Name)
		}
	}

	assert.Equal(t, 31, bars, "screens with a title bar")
}
