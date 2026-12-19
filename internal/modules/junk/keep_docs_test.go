package junk

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The table of docs/RULES.md that lists the applications held back out
// of caution is keptApps, row for row: the same bundle identifiers, and
// the same data folders where there are some.
func TestTheDocumentedTableIsKeptApps(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "RULES.md"))
	require.NoError(t, err)

	text := string(doc)
	start := strings.Index(text, "### Held back out of caution")
	require.NotEqual(t, -1, start)

	section := text[start:]
	if end := strings.Index(section, "\n## "); end >= 0 {
		section = section[:end]
	}

	row := regexp.MustCompile("(?m)^\\| [^|]+ \\| [^|]+ \\| `([^`]+)` \\| [^|]+ \\| (`([^`]+)`|—) \\|")

	documented := map[string]string{}
	for _, m := range row.FindAllStringSubmatch(section, -1) {
		documented[m[1]] = m[3]
	}

	require.Len(t, documented, len(keptApps), "one row for each application of keptApps")

	for _, app := range keptApps {
		folder, ok := documented[app.id]
		if assert.True(t, ok, "%s is not in the table of docs/RULES.md", app.id) {
			assert.Equal(t, strings.Join(app.folders, ", "), folder, app.id)
		}
	}
}
