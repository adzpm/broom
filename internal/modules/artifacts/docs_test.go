package artifacts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// docs/ARTIFACTS.md lists the table for the user: every row of kinds
// has a row there with its tool, its folder names, its project files
// and its rule, and the page has no row that the table does not.
func TestThePageListsTheTable(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "ARTIFACTS.md"))
	require.NoError(t, err)

	var rows []string

	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "| ") && strings.Count(line, "|") == 7 && !strings.HasPrefix(line, "| Kind") {
			rows = append(rows, line)
		}
	}

	require.Len(t, rows, len(kinds), "one row of the page per row of the table")

	for i, k := range kinds {
		cells := strings.Split(rows[i], "|")
		require.Len(t, cells, 8, rows[i])

		assert.Equal(t, k.Tool, strings.TrimSpace(cells[1]), rows[i])

		for _, name := range k.Names {
			assert.Contains(t, cells[2], "`"+name+"`", rows[i])
		}

		for _, file := range append(append([]string{}, k.Next...), k.Holds...) {
			assert.Contains(t, cells[3], "`"+file+"`", rows[i])
		}

		for _, mark := range pythonMarks {
			if k.Python {
				assert.Contains(t, cells[3], "`"+mark+"`", rows[i])
			}
		}

		git := "not tracked"
		if k.Ordinary {
			git = "ignored"
		}

		assert.Equal(t, git, strings.TrimSpace(cells[4]), rows[i])
		assert.Equal(t, strings.TrimPrefix(k.Rule, "artifacts-"), strings.TrimSpace(cells[5]), rows[i])

		if k.Again != "" {
			assert.Equal(t, "`"+k.Again+"`", strings.TrimSpace(cells[6]), rows[i])
		}
	}
}
