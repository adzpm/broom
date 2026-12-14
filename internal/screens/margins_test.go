package screens

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/ui"
)

// margin is the margin of every screen, in cells: nothing stands
// closer to the left edge or to the right one.
const margin = 2

// fitsToTheCell are the English captures with a row that fills its 80
// columns to the last cell or the one before: the description of the
// chosen module on the main screen, written to fit them. Such a row is
// not cut for the margin (ui.FitRow); a longer one is.
var fitsToTheCell = []string{"large-01-home", "uninstall-01-home", "diskusage/00-main"}

// A screen draws between its margins: every row of every capture, in
// every language, starts two cells in (the pointer of a screen without
// colors stands in the margin), and in English, where every text is
// written to fit, ends two cells before the edge. What runs across (a
// rule; the band of the cursor, which is blank in the margins) goes
// from edge to edge. The top row of the masthead is not looked at: it
// gives its margins up before it cuts a title (rowFits).
func TestNothingStandsInTheMargins(t *testing.T) {
	root := repository(t)

	langs, err := Languages(root)
	require.NoError(t, err)

	for _, lang := range langs {
		for _, sc := range catalog(t) {
			text, err := os.ReadFile(filepath.Join(Dir(root, lang), sc.Name+".txt"))
			if err != nil {
				continue // the language has no capture of the screen
			}

			rows := strings.Split(strings.TrimRight(string(text), "\n"), "\n")
			masthead := slices.IndexFunc(rows, func(row string) bool { return row != "" })

			for i, row := range rows {
				if i <= masthead || row == "" || strings.Trim(row, "─▔") == "" {
					continue
				}

				assert.True(t, strings.HasPrefix(row, "  ") || strings.HasPrefix(row, ui.Pointer+" "),
					"%s/%s, row %d starts in the left margin: %q", lang, sc.Name, i+1, row)

				if lang == "en" && !slices.Contains(fitsToTheCell, sc.Name) {
					assert.LessOrEqual(t, ui.StringWidth(row), sc.Cols-margin,
						"%s, row %d ends in the right margin: %q", sc.Name, i+1, row)
				}
			}
		}
	}
}
