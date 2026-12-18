package updates

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
)

// writeRecord writes the record of a cask whose installed caskfile is
// given.
func writeRecord(t *testing.T, e env.Env, token, version, caskfile string) {
	t.Helper()

	casks := filepath.Join(e.SysPath("opt", "homebrew", "Caskroom", token), ".metadata", version,
		"20261201120000.000", "Casks")
	envtest.Mkdir(t, casks)
	require.NoError(t, os.WriteFile(filepath.Join(casks, token+".json"), []byte(caskfile), 0o600))
}

// The application of a cask is found by its app stanza: a name with two
// dots in a row is a name (cask 0-ad), and a cask whose variations
// change its artifacts still names its application (cask cave-story,
// whose application is renamed on the way).
func TestCasksAreFoundByTheirApplications(t *testing.T) {
	e := envtest.New(t)

	writeRecord(t, e, "0-ad", "0.27.1", `{"artifacts":[{"app":["0 A.D..app"]}]}`)
	writeRecord(t, e, "cave-story", "1.0", `{"artifacts":[{"app":["Doukutsu.app",{"target":"Cave Story.app"}]}],`+
		`"language_variations":[{"languages":["ja"],"artifacts":[{"app":["Doukutsu.app"]}]}]}`)

	api := e.HomePath("Library", "Caches", "Homebrew", "api")
	envtest.Mkdir(t, api)
	require.NoError(t, os.WriteFile(filepath.Join(api, "cask.jws.json"), []byte(`{"payload":`+
		strconv.Quote(`[{"token":"0-ad","version":"0.28.0"},{"token":"cave-story","version":"1.0"}]`)+`}`), 0o600))

	r := survey(e, []App{
		{Path: e.SysPath("Applications", "0 A.D..app"), Name: "0 A.D.", Short: "0.27.1"},
		{Path: e.SysPath("Applications", "Cave Story.app"), Name: "Cave Story", Short: "1.0"},
	}, nil)
	require.Len(t, r.Entries, 2)

	for _, en := range r.Entries {
		assert.Equal(t, ManagedByHomebrew, en.Manager, en.App.Name)
		require.NotEmpty(t, en.Answers, en.App.Name)
		assert.Equal(t, SourceHomebrew, en.Answers[0].Source, en.App.Name)
	}

	assert.Equal(t, "brew upgrade --cask 0-ad", r.Entries[0].How())
	assert.Equal(t, StatusUpdate, r.Entries[0].Status())
	assert.Equal(t, "brew upgrade --cask cave-story", r.Entries[1].How())
}
