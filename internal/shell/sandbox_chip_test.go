//go:build !demo

package shell

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The sandbox chip is left out only by a build with the demo tag (see
// package demo). A normal build, the release included, draws it on
// every sandbox: no variable or flag can take it away.
func TestASandboxCarriesItsChipInEveryBuildButTheDemo(t *testing.T) {
	app, _ := newHome(t, 7, 80, 24)
	require.True(t, app.deps.Env.Sandboxed)

	top := strings.Split(text(app), "\n")[1]
	assert.True(t, strings.HasSuffix(top, " SANDBOX   "), "the chip at the right: %q", top)
}
