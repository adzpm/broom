package shell

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/ui"
)

func TestTheMastheadIsDrawnAsTheOwnerDrewIt(t *testing.T) {
	drawsTheSandboxChip(t)

	app, _ := newHome(t, 7, 80, 24)
	lines := strings.Split(text(app), "\n")
	require.Len(t, lines, 24)

	assert.Empty(t, strings.TrimSpace(lines[0]), "row 0 is air")
	assert.Equal(t, "   BROOM ", lines[1][:9], "the brand chip at x=2")
	assert.True(t, strings.HasSuffix(lines[1], " SANDBOX   "),
		"the sandbox chip ends 2 cells from the right edge: %q", lines[1])
	assert.Equal(t, 80-2-len(" SANDBOX "), strings.LastIndex(lines[1], " SANDBOX "), "and is padded as the brand chip")
	assert.Empty(t, strings.TrimSpace(lines[2]), "row 2 is air")

	for i, label := range []string{"HOME", "VOLUME", "LAST RUN", "CONFIG"} {
		assert.Equal(t, "  "+label, strings.TrimRight(lines[3+i][:11], " "), "the facts at x=2")
		assert.NotEqual(t, " ", string(lines[3+i][11]), "their values at x=11: %q", lines[3+i])
	}

	assert.Empty(t, strings.TrimSpace(lines[7]))
	assert.True(t, strings.HasPrefix(lines[8], "  Sweeps"), "the introduction at x=2")
	assert.True(t, strings.HasPrefix(lines[9], "  Nothing"))
	assert.Empty(t, strings.TrimSpace(lines[10]))
	assert.True(t, strings.HasPrefix(lines[11], "▶ 01  Module 1"), "the menu from row 11")
	assert.True(t, strings.HasPrefix(lines[22], "   ↑/k  up "), "the keys on row 22, their chips at x=2")
	assert.Empty(t, strings.TrimSpace(lines[23]), "over a row of air")
	assert.NotContains(t, text(app), "Configuration")
}

func TestTheMastheadOnASmallTerminal(t *testing.T) {
	drawsTheSandboxChip(t)

	// The smallest terminal: no air over the masthead and under the
	// keys, and no facts.
	app, _ := newHome(t, 8, minWidth, minHeight)
	lines := strings.Split(text(app), "\n")

	assert.True(t, strings.HasPrefix(lines[0], "   BROOM "), "the top row is the first: %q", lines[0])
	assert.True(t, strings.HasSuffix(lines[0], " SANDBOX   "), "the chips keep their margins: %q", lines[0])
	assert.False(t, hasFacts(text(app)))
	assert.Contains(t, lines[len(lines)-1], "↑/k", "the keys are the last row")

	// Wide and short: the chip stays at the right; the facts need 24 rows.
	app.Update(tea.WindowSizeMsg{Width: 160, Height: 20})
	lines = strings.Split(text(app), "\n")
	assert.True(t, strings.HasSuffix(lines[0], " SANDBOX   "))
	assert.False(t, hasFacts(text(app)))

	// Narrow and tall: the facts need 80 columns.
	app.Update(tea.WindowSizeMsg{Width: 79, Height: 40})
	assert.False(t, hasFacts(text(app)))
	assert.True(t, strings.HasPrefix(rowOf(t, text(app)), "   BROOM "))
}

// todaysTitleBar is the title bar this masthead replaced, as a
// reference: the brand at the edge, then the title; the sandbox badge
// and the status at the right, a cell from the edge; the parts set
// apart by dots, or by blanks where the dots leave the title too
// little room.
func todaysTitleBar(th ui.Theme, title, status, sandbox string, width int) string {
	brand := th.Band(" "+th.Upper(Name)+" ", 0)

	var rights []string
	if sandbox != "" {
		rights = append(rights, sandbox)
	}

	if status != "" {
		rights = append(rights, status)
	}

	join := func(sep string) (string, string) {
		left, right := brand, ""
		if title != "" {
			left += sep + title
		}

		if len(rights) > 0 {
			right = strings.Join(rights, sep) + " "
		}

		return left, right
	}

	left, right := join(" " + dot + " ")
	if ui.StringWidth(left)+ui.StringWidth(right) >= width {
		left, right = join("  ")
	}

	return spread(left, right, width)
}

// shownTitle is how much of the title a top row shows, in cells.
func shownTitle(row, title string) int {
	plain := ansi.Strip(row)

	for n := len([]rune(title)); n > 0; n-- {
		prefix := string([]rune(title)[:n])
		if strings.Contains(plain, prefix) {
			return ui.StringWidth(prefix)
		}
	}

	return 0
}

func TestLongTitlesAreNotCutMoreThanBefore(t *testing.T) {
	th := ui.NewTheme(true)
	statuses := []string{"", "SCANNING", "SCANNED IN 0.0S", "12 APPLICATIONS SELECTED"}

	//nolint:gosmopolitan // titles in other scripts are the point
	titles := []string{
		"JUNK CLEANUP",
		"UNINSTALL › LEFTOVERS OF REMOVED APPS",
		"PROGRAMME DEINSTALLIEREN › ÜBERRESTE ENTFERNTER PROGRAMME",
		"УДАЛЕНИЕ ПРИЛОЖЕНИЙ › ОСТАТКИ УДАЛЁННЫХ ПРИЛОЖЕНИЙ",
		"卸载应用 › 已删除应用的残留",
		"ถอนการติดตั้งแอป › สิ่งที่เหลือของแอปที่ลบแล้ว",
	}

	for width := minWidth; width <= 120; width++ {
		for _, title := range titles {
			for _, status := range statuses {
				for _, sandboxed := range []bool{false, true} {
					sandbox := ""
					if sandboxed {
						sandbox = "SANDBOX"
					}

					row := topRow(th, title, status, sandbox, width)
					before := todaysTitleBar(th, title, status, sandbox, width)

					require.Equal(t, width, ui.StringWidth(row), "%q at %d", title, width)
					require.GreaterOrEqual(t, shownTitle(row, title), shownTitle(before, title),
						"%q, %q at %d:\nnow    %q\nbefore %q", title, status, width, ansi.Strip(row), ansi.Strip(before))

					if sandboxed {
						assert.Contains(t, ansi.Strip(row), "SANDBOX", "the chip always shows")
					}
				}
			}
		}
	}
}

func TestTheTopRowGivesRoomStepByStep(t *testing.T) {
	th := ui.NewTheme(true)
	title := "UNINSTALL › LEFTOVERS OF REMOVED APPS"

	row := ansi.Strip(topRow(th, title, "SCANNING", "SANDBOX", 80))
	assert.Equal(t, "   BROOM  · "+title+"         SCANNING ·  SANDBOX   ", row, "with room, as drawn")

	row = ansi.Strip(topRow(th, title, "SCANNING", "SANDBOX", 70))
	assert.Equal(t, "   BROOM   "+title+" SCANNING   SANDBOX   ", row, "a little short: blanks for the dots")

	row = ansi.Strip(topRow(th, title, "SCANNING", "SANDBOX", 68))
	assert.Equal(t, "  BROOM   "+title+" SCANNING   SANDBOX  ", row, "shorter: the margins narrow")

	row = ansi.Strip(topRow(th, title, "SCANNING", "SANDBOX", 67))
	assert.Equal(t, " BROOM   "+title+" SCANNING   SANDBOX  ", row, "and the brand goes to the edge")

	row = ansi.Strip(topRow(th, title, "SCANNING", "SANDBOX", 65))
	assert.Equal(t, " BROOM   "+title+" SCANNING  SANDBOX ", row, "shorter still: the chip loses its padding")

	row = ansi.Strip(topRow(th, title, "SCANNING", "SANDBOX", 60))
	assert.Equal(t, " BROOM   UNINSTALL › LEFTOVERS OF REMOVE… SCANNING  SANDBOX ", row, "shortest: the title gives way")
}
