package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
)

// startupFixture is a home with a healthy launch agent and a broken
// one. Neither is loaded: a test environment has a simulated launchd
// with nothing in it.
func startupFixture(t *testing.T) env.Env {
	t.Helper()

	e := envtest.New(t)
	dir := e.HomePath("Library", "LaunchAgents")

	envtest.Mkdir(t, dir)

	envtest.Write(t, filepath.Join(e.Root, "Applications", "Example.app", "Contents", "MacOS", "agent"), 16)

	for label, program := range map[string]string{
		"com.example.agent":  "/Applications/Example.app/Contents/MacOS/agent",
		"org.oldtool.helper": "/Applications/OldTool.app/Contents/MacOS/helper",
	} {
		body := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
	<key>Label</key><string>` + label + `</string>
	<key>Program</key><string>` + program + `</string>
</dict></plist>
`

		require.NoError(t, os.WriteFile(filepath.Join(dir, label+".plist"), []byte(body), 0o644))
	}

	// A file some updaters leave behind: a property list with nothing in it.
	placeholder := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict/></plist>
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "com.vendor.placeholder.plist"), []byte(placeholder), 0o644))

	return e
}

func TestModulesBringTheirOwnCommands(t *testing.T) {
	e := startupFixture(t)

	out, err := run(t, e, "", false, "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "startup")
	assert.Contains(t, out, "scan")
	assert.Contains(t, out, "clean")

	out, err = run(t, e, "", false, "startup")
	require.NoError(t, err)
	assert.Contains(t, out, "Your launch agents (~/Library/LaunchAgents)")
	assert.Contains(t, out, "com.example.agent")
	assert.Contains(t, out, "org.oldtool.helper")

	out, err = run(t, e, "", false, "startup", "disable", "--dry-run", "com.example.agent")
	require.NoError(t, err)
	assert.Contains(t, out, "would run    launchctl disable gui/")
	assert.Contains(t, out, "Nothing was changed.")
}

// The generic commands see the one thing of the module the engine can
// take: the property list of a broken agent that is not loaded.
func TestGenericCommandsOnStartupItems(t *testing.T) {
	e := startupFixture(t)
	broken := "Library/LaunchAgents/org.oldtool.helper.plist"
	empty := "Library/LaunchAgents/com.vendor.placeholder.plist"

	out, err := run(t, e, "", false, "rules", "--module", "startup")
	require.NoError(t, err)
	assert.Contains(t, out, "startup-broken-agent")
	assert.Contains(t, out, "caution")
	assert.Contains(t, out, "trash")

	out, err = run(t, e, "", false, "scan", "--module", "startup")
	require.NoError(t, err)
	assert.Contains(t, out, "~/"+broken)
	assert.NotContains(t, out, "com.example.agent.plist")
	assert.Contains(t, out, "~/"+empty)
	assert.Contains(t, out, "Empty launch agent files (startup-empty-agent) · caution · 1 item")
	assert.Contains(t, out, "'broom clean' would take 0 items", "a caution rule is never taken without being named")

	// Without the rule named, nothing goes.
	out, err = run(t, e, "", false, "clean", "--module", "startup", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing to clean.")
	assert.True(t, exists(t, e, broken))
	assert.True(t, exists(t, e, empty))

	out, err = run(t, e, "", false, "clean", "--module", "startup", "--rule", "startup-broken-agent", "--dry-run")
	require.NoError(t, err)
	assert.Equal(t, []string{"trash ~/" + broken}, actions(out, "would ", "remove|trash"))
	assert.True(t, exists(t, e, broken))

	out, err = run(t, e, "", false, "clean", "--module", "startup", "--rule", "startup-broken-agent", "--yes")
	require.NoError(t, err)
	assert.Equal(t, []string{"trashed ~/" + broken}, actions(out, "", "removed|trashed"))
	assert.False(t, exists(t, e, broken))
	assert.True(t, exists(t, e, ".Trash/org.oldtool.helper.plist"), "to the Trash, never removed for good")
	assert.True(t, exists(t, e, "Library/LaunchAgents/com.example.agent.plist"))

	// The empty file is a rule of its own, taken only when named.
	assert.True(t, exists(t, e, empty), "cleaning the other rule left it alone")

	out, err = run(t, e, "", false, "clean", "--module", "startup", "--rule", "startup-empty-agent", "--yes")
	require.NoError(t, err)
	assert.Equal(t, []string{"trashed ~/" + empty}, actions(out, "", "removed|trashed"))
	assert.False(t, exists(t, e, empty))
	assert.True(t, exists(t, e, ".Trash/com.vendor.placeholder.plist"))
}
