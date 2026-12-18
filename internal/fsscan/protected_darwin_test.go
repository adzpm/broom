package fsscan

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// macOS privacy protection refuses a folder with EPERM, not EACCES: a
// folder it closes is "no access" as well, and one with a closed
// folder inside is "partly readable".
func TestFoldersUnderPrivacyProtection(t *testing.T) {
	if root, child := envtest.ProtectedRoot(); child {
		closed, partly := filepath.Join(root, "closed"), filepath.Join(root, "partly")

		require.ErrorIs(t, Readable(closed), syscall.EPERM)
		assert.True(t, Denied(Readable(closed)))

		u, err := Measure(context.Background(), closed, nil)
		require.NoError(t, err)
		assert.Equal(t, core.AccessNone, u.Access())

		// Privacy protection closed it: Full Disk Access opens it.
		assert.Equal(t, int64(1), u.Guarded)
		assert.Equal(t, core.FullDiskAccessHint, u.Hint())
		require.ErrorIs(t, u.Refusal(closed), syscall.EPERM)

		u, err = Measure(context.Background(), partly, nil)
		require.NoError(t, err)
		assert.Equal(t, core.AccessPartial, u.Access())
		assert.Equal(t, int64(1), u.Denied)

		return
	}

	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	envtest.Write(t, filepath.Join(root, "closed", "a"), 4096)
	envtest.Write(t, filepath.Join(root, "partly", "open", "a"), 4096)
	envtest.Write(t, filepath.Join(root, "partly", "shut", "a"), 4096)

	envtest.Protected(t, root, filepath.Join(root, "closed"), filepath.Join(root, "partly", "shut"))
}
