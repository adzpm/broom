package registry

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUninstallIsRegistered(t *testing.T) {
	m, ok := Find("uninstall")
	require.True(t, ok)

	assert.Equal(t, 20, m.Info().Order, "the place reserved for the uninstaller on the main screen")
}
