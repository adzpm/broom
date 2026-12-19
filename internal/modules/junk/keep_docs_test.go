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

// A test cannot know an application's real bundle identifier; what it
// can hold is that the identifier the tests use for each application
// built on Electron is the one docs/RULES.md cites for it, with its
// source, on the row of its data folder. A wrong identifier then has to
// be wrong in the documented source as well, where a reader checks it.
func TestEachElectronApplicationsBundleIsTheDocumentedOne(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "RULES.md"))
	require.NoError(t, err)

	rows := map[string]string{}

	for line := range strings.SplitSeq(string(doc), "\n") {
		cells := strings.Split(line, " | ")
		if len(cells) == 6 && strings.HasPrefix(cells[4], "`") {
			rows[strings.Trim(cells[4], "`")] = line
		}
	}

	for _, app := range electronKeptApps {
		row, ok := rows[app.folder]
		if assert.True(t, ok, "no row of docs/RULES.md has the data folder %s", app.folder) {
			assert.Contains(t, row, "`"+app.id+"`", "%s: the row does not cite the bundle identifier the tests use", app.folder)
		}
	}
}

// Applications packaged without a bundle identifier of their own get
// one of Electron's (com.electron.<name>): a pattern there names one
// application exactly, never every unbranded Electron application.
func TestNoPatternTakesEveryUnbrandedElectronApplication(t *testing.T) {
	for _, app := range keptApps {
		if strings.HasPrefix(strings.ToLower(app.id), "com.electron.") || strings.HasPrefix(app.id, "*") {
			assert.Empty(t, keptNote(keptAppCaches(), "com.electron.someotherapp"),
				"%s holds back another application's cache", app.id)
		}

		if strings.HasPrefix(strings.ToLower(app.id), "com.electron.") {
			assert.NotContains(t, app.id, "*", "%s: name the application exactly", app.id)
		}
	}
}
