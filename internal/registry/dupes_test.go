package registry

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/modules/dupes"
	"github.com/adzpm/broom/internal/ui"
)

// The duplicate finder keeps one copy of each set, and that copy must
// not be one another module removes. As registered, it is told the
// roots of every other module's rules and never searches them, even
// when the user adds such a folder: for every root there is, an older
// copy inside it does not make the user's own file an "extra copy".
func TestDuplicateFinderNeverSearchesWhatOtherModulesSweep(t *testing.T) {
	m, ok := Find(dupes.ModuleID)
	require.True(t, ok)

	e := envtest.New(t)

	roots := swept(e)
	require.NotEmpty(t, roots, "the junk module declares its roots")

	content := make([]byte, 64<<10)
	for i := range content {
		content[i] = byte(i * 7)
	}

	write := func(path string, daysOld int) {
		envtest.Mkdir(t, filepath.Dir(path))
		require.NoError(t, os.WriteFile(path, content, 0o644))

		at := envtest.Epoch.Add(-time.Duration(daysOld) * 24 * time.Hour)
		require.NoError(t, os.Chtimes(path, at, at))
	}

	live := e.HomePath("Documents", "thesis.pdf")
	write(live, 5)

	folders := make([]string, 0, 2+2*len(roots))
	folders = append(folders, e.Home, e.HomePath("Library"))

	for _, root := range roots {
		write(filepath.Join(root, "entry", "thesis.pdf"), 300)

		folders = append(folders, root, filepath.Join(root, "entry"))
	}

	cfg := config.Config{Duplicates: config.Duplicates{Folders: folders, MinSize: 1}}

	findings, err := m.Scan(context.Background(), module.ScanOptions{Env: e, Config: cfg}, func(ui.ScanEvent) {})
	require.NoError(t, err)

	assert.Empty(t, findings, "the only live copy has no duplicate that could be kept instead of it")

	// A second live copy is found, and it is the newer one that is extra.
	spare := e.HomePath("Desktop", "thesis copy.pdf")
	write(spare, 1)

	findings, err = m.Scan(context.Background(), module.ScanOptions{Env: e, Config: cfg}, func(ui.ScanEvent) {})
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, spare, findings[0].Path)
}

// The caches of Electron applications lie in ~/Library/Application
// Support, next to what the applications cannot rebuild. The caches
// get emptied, and the duplicate finder never searches them; the
// folder around them does not, and a folder chosen there is searched
// (or refused for a reason of its own).
func TestTheDuplicateFinderSkipsTheCachesInApplicationSupportOnly(t *testing.T) {
	e := envtest.New(t)

	support := e.HomePath("Library", "Application Support")
	slack := filepath.Join(support, "Slack")

	for _, f := range []string{"Preferences", "Network Persistent State", "Code Cache/js/x", "Cache/Cache_Data/y"} {
		envtest.Write(t, filepath.Join(slack, filepath.FromSlash(f)), 4096)
	}

	roots := swept(e)

	assert.Contains(t, roots, filepath.Join(slack, "Code Cache"))
	assert.Contains(t, roots, filepath.Join(slack, "Cache", "Cache_Data"))
	assert.NotContains(t, roots, support)
	assert.NotContains(t, roots, slack)
}
