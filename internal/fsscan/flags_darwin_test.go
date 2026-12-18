package fsscan

import (
	"context"
	"os"
	"os/exec"
	"os/user"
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

// A file locked by itself is as locked as one in a folder: a crash
// report or a log file is an entry of its own.
func TestALockedFileByItself(t *testing.T) {
	file := filepath.Join(t.TempDir(), "report.ips")

	envtest.Write(t, file, 10)
	require.NoError(t, unix.Chflags(file, unix.UF_IMMUTABLE))
	t.Cleanup(func() { _ = unix.Chflags(file, 0) })

	u, err := Measure(context.Background(), file, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(1), u.Locked)
	assert.True(t, u.TopLocked)
	assert.Equal(t, core.AccessLocked, u.TrashAccess())
}

// A folder another user owns that an access control list lets this
// user add entries to is not one it may empty unless the list also
// lets it delete them (delete_child): access(2) with W_OK says yes to
// adding alone. Each entry is asked (_DELETE_OK). Here the folder is
// the test's own, mode 555, and the bits are made to read as another
// user's.
func TestADropBoxFolderIsHeld(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may empty any folder")
	}

	me, err := user.Current()
	require.NoError(t, err)

	saved := ids

	t.Cleanup(func() { ids = saved })

	stranger := saved()
	stranger.uid++
	stranger.groups = nil
	ids = func() identity { return stranger }

	for _, c := range []struct {
		acl  string
		held bool
	}{
		{"allow add_file,add_subdirectory", true},
		{"allow add_file,add_subdirectory,delete_child", false},
	} {
		tree := filepath.Join(t.TempDir(), "tree")
		dir := filepath.Join(tree, "drop")

		envtest.Write(t, filepath.Join(dir, "f"), 10)
		require.NoError(t, os.Chmod(dir, 0o555))
		out, err := exec.CommandContext(t.Context(), "/bin/chmod", "+a", me.Username+" "+c.acl, dir).CombinedOutput()
		require.NoError(t, err, string(out))
		t.Cleanup(func() {
			_ = exec.CommandContext(context.Background(), "/bin/chmod", "-N", dir).Run()
			_ = os.Chmod(dir, 0o755)
		})

		assert.True(t, mayWrite(dir), "the system lets this user add entries")

		u, err := Measure(context.Background(), tree, nil)
		require.NoError(t, err)
		assert.Equal(t, c.held, u.Held > 0, c.acl)
	}
}

// A locked file in a folder of another user's that the system lets
// this user write to is locked, not a sign that the folder is another
// user's: whatever the folder's list allows, a locked file is not
// deleted. The entry is "locked", which is what keeps it.
func TestALockedFileInAFolderTheSystemOpens(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may empty any folder")
	}

	me, err := user.Current()
	require.NoError(t, err)

	saved := ids

	t.Cleanup(func() { ids = saved })

	stranger := saved()
	stranger.uid++
	stranger.groups = nil
	ids = func() identity { return stranger }

	for _, acl := range []string{"allow add_file,add_subdirectory", "allow add_file,add_subdirectory,delete_child"} {
		tree := filepath.Join(t.TempDir(), "tree")
		dir := filepath.Join(tree, "drop")
		file := filepath.Join(dir, "f")

		envtest.Write(t, file, 10)
		require.NoError(t, unix.Chflags(file, unix.UF_IMMUTABLE))
		require.NoError(t, os.Chmod(dir, 0o555))
		out, err := exec.CommandContext(t.Context(), "/bin/chmod", "+a", me.Username+" "+acl, dir).CombinedOutput()
		require.NoError(t, err, string(out))
		t.Cleanup(func() {
			_ = unix.Chflags(file, 0)
			_ = exec.CommandContext(context.Background(), "/bin/chmod", "-N", dir).Run()
			_ = os.Chmod(dir, 0o755)
		})

		u, err := Measure(context.Background(), tree, nil)
		require.NoError(t, err)
		assert.Zero(t, u.Held, acl)
		assert.Equal(t, int64(1), u.Locked, acl)
	}
}
