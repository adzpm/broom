//go:build demo

package shell

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A recording is drawn as a user sees broom: no sandbox chip.
func TestADemoBuildDrawsNoSandboxChip(t *testing.T) {
	app, _ := newHome(t, 7, 80, 24)
	require.True(t, app.deps.Env.Sandboxed)

	top := strings.Split(text(app), "\n")[1]
	assert.NotContains(t, top, "SANDBOX")
	assert.True(t, strings.HasPrefix(top, "   BROOM "), "the brand chip stays: %q", top)
}
