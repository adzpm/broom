package fsscan

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// An entry locked in Finder (chflags uchg) stays where it is: the walk
// counts it, and says whether the tree itself is locked.
func TestLockedEntriesAreCounted(t *testing.T) {
	dir := t.TempDir()
	tree := filepath.Join(dir, "tree")
	file := filepath.Join(tree, "sub", "locked")

	envtest.Write(t, file, 10)
	envtest.Write(t, filepath.Join(tree, "open"), 10)
	require.NoError(t, unix.Chflags(file, unix.UF_IMMUTABLE))
	t.Cleanup(func() { _ = unix.Chflags(file, 0) })

	u, err := Measure(context.Background(), tree, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(1), u.Locked)
	assert.False(t, u.TopLocked)
	assert.Equal(t, core.AccessFull, u.TrashAccess(), "in one move it goes along")

	require.NoError(t, unix.Chflags(tree, unix.UF_IMMUTABLE))
	t.Cleanup(func() { _ = unix.Chflags(tree, 0) })

	u, err = Measure(context.Background(), tree, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(2), u.Locked)
	assert.True(t, u.TopLocked)
	assert.Equal(t, core.AccessLocked, u.TrashAccess(), "itself locked, it does not move")
}
