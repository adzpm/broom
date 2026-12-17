package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
)

// unreadableCaches adds two caches to the fixture that broom cannot
// read in full: com.example.closed, which cannot be listed at all (a
// folder of root's), and com.example.partly, which holds a folder that
// cannot be listed. It returns the folders the system is to refuse.
func unreadableCaches(t *testing.T, e env.Env) []string {
	t.Helper()

	envtest.Write(t, e.HomePath("Library", "Caches", "com.example.closed", "x"), 4096)
	envtest.Write(t, e.HomePath("Library", "Caches", "com.example.partly", "open", "x"), 32*1024)
	envtest.Write(t, e.HomePath("Library", "Caches", "com.example.partly", "shut", "x"), 4096)

	return []string{
		e.HomePath("Library", "Caches", "com.example.closed"),
		e.HomePath("Library", "Caches", "com.example.partly", "shut"),
	}
}

// checkUnreadableCaches is what scan and clean do with the caches of
// unreadableCaches, once the system refuses them.
func checkUnreadableCaches(t *testing.T, e env.Env) {
	t.Helper()

	// The scan lists both, says how much of each it could read, and
	// selects neither.
	out, err := run(t, e, "", false, "scan")
	require.NoError(t, err)
	assert.Regexp(t, `com\.example\.closed\s+\[no access\]`, out)
	assert.Regexp(t, `com\.example\.partly\s+\[partly readable\]`, out)

	out, err = run(t, e, "", false, "scan", "--json")
	require.NoError(t, err)

	var got scanJSON

	require.NoError(t, json.Unmarshal([]byte(out), &got))

	access := map[string]string{}

	for _, f := range got.Findings {
		if name := filepath.Base(f.Path); name == "com.example.closed" || name == "com.example.partly" {
			access[name] = f.Access
			assert.False(t, f.Selected, "%s is not selected for the user", name)
		}
	}

	assert.Equal(t, map[string]string{"com.example.closed": "none", "com.example.partly": "partial"}, access)

	// A plain clean takes neither, and ends without an error.
	out, err = run(t, e, "", false, "clean", "--dry-run")
	require.NoError(t, err)
	assert.NotContains(t, out, "com.example.closed")
	assert.NotContains(t, out, "com.example.partly")

	out, err = run(t, e, "", false, "clean", "--yes")
	require.NoError(t, err, out)
	assert.NotContains(t, out, "failed")
	assert.False(t, exists(t, e, "Library/Caches/com.example.app"), "the rest is cleaned")
	assert.True(t, exists(t, e, "Library/Caches/com.example.partly/open/x"))

	// Naming the rule takes the entry that can be read in part, and
	// says that it could not go whole in the words of the scan; the
	// one that cannot be read at all cannot be chosen.
	out, err = run(t, e, "", false, "clean", "--dry-run", "--rule", "user-caches")
	require.NoError(t, err)
	assert.Regexp(t, `would remove\s+.*com\.example\.partly\s+\[partly readable\]`, out)
	assert.NotContains(t, out, "com.example.closed")

	out, err = run(t, e, "", false, "clean", "--yes", "--rule", "user-caches")
	require.ErrorIs(t, err, ErrSomeFailed)
	assert.Regexp(t, `(?m)^failed\s+.*com\.example\.partly\s+\[partly readable\]$`, out)
	assert.NotContains(t, out, "com.example.closed")
	assert.False(t, exists(t, e, "Library/Caches/com.example.partly/open"), "what could be read is removed")
}

func TestCachesThatCannotBeReadInFull(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	e := fixture(t)

	for _, dir := range unreadableCaches(t, e) {
		require.NoError(t, os.Chmod(dir, 0))

		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	}

	checkUnreadableCaches(t, e)
}
