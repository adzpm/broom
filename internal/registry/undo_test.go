package registry

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

func TestUndoIsRegisteredLast(t *testing.T) {
	m, ok := Find("undo")
	require.True(t, ok)
	assert.Empty(t, m.Rules(envtest.New(t)), "undo removes nothing")

	modules := Modules()
	assert.Equal(t, "undo", modules[len(modules)-1].Info().ID, "after everything that cleans")
}
