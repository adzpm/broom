package macprefs

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"howett.net/plist"

	"github.com/adzpm/broom/internal/env/envtest"
)

func TestLanguagesAndMotionAreReadFromThePreferences(t *testing.T) {
	e := envtest.New(t)

	assert.Empty(t, Languages(e), "nothing to read: nothing")
	assert.False(t, ReduceMotion(e))

	envtest.Mkdir(t, e.HomePath("Library", "Preferences"))

	global, err := plist.Marshal(map[string]any{"AppleLanguages": []any{"ru-RU", 3, "en-US"}}, plist.BinaryFormat)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(e.HomePath("Library", "Preferences", ".GlobalPreferences.plist"), global, 0o600))

	access, err := plist.Marshal(map[string]any{"reduceMotion": true}, plist.XMLFormat)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(e.HomePath("Library", "Preferences", "com.apple.universalaccess.plist"),
		access, 0o600))

	assert.Equal(t, []string{"ru-RU", "en-US"}, Languages(e))
	assert.True(t, ReduceMotion(e))
}
