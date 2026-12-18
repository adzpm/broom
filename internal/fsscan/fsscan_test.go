package fsscan

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// onDisk is what a file really occupies on this filesystem.
func onDisk(t *testing.T, path string) int64 {
	t.Helper()

	info, err := os.Lstat(path)
	require.NoError(t, err)

	st, ok := info.Sys().(*syscall.Stat_t)
	require.True(t, ok)

	return st.Blocks * blockSize
}

func TestMeasureAFileAndATree(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "tree", "a")
	b := filepath.Join(dir, "tree", "sub", "deep", "b")

	envtest.Write(t, a, 100_000)
	envtest.Write(t, b, 5)

	u, err := Measure(context.Background(), a, nil)
	require.NoError(t, err)
	assert.Equal(t, Usage{Bytes: onDisk(t, a), Entries: 1}, u)
	assert.GreaterOrEqual(t, u.Bytes, int64(100_000), "allocated size, not length")

	u, err = Measure(context.Background(), filepath.Join(dir, "tree"), NewLinks())
	require.NoError(t, err)
	assert.Equal(t, int64(5), u.Entries, "two files and three directories")
	assert.GreaterOrEqual(t, u.Bytes, onDisk(t, a)+onDisk(t, b))
	assert.Equal(t, core.AccessFull, u.Access())
}

func TestMeasureCountsHardLinksOnce(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "one", "a")

	envtest.Write(t, a, 200_000)
	envtest.Mkdir(t, filepath.Join(dir, "two"))
	require.NoError(t, os.Link(a, filepath.Join(dir, "one", "again")))
	require.NoError(t, os.Link(a, filepath.Join(dir, "two", "elsewhere")))

	single := onDisk(t, a)
	links := NewLinks()

	one, err := Measure(context.Background(), filepath.Join(dir, "one"), links)
	require.NoError(t, err)
	assert.Equal(t, int64(3), one.Entries)
	assert.Less(t, one.Bytes, 2*single, "two names, one file")

	two, err := Measure(context.Background(), filepath.Join(dir, "two"), links)
	require.NoError(t, err)
	assert.Less(t, two.Bytes, single, "already counted in the same scan")

	fresh, err := Measure(context.Background(), filepath.Join(dir, "two"), NewLinks())
	require.NoError(t, err)
	assert.GreaterOrEqual(t, fresh.Bytes, single, "a new scan counts it again")
}

func TestMeasureDoesNotFollowSymbolicLinks(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "outside", "big")

	envtest.Write(t, big, 1<<20)
	envtest.Symlink(t, filepath.Join(dir, "outside"), filepath.Join(dir, "tree", "dir-link"))
	envtest.Symlink(t, big, filepath.Join(dir, "tree", "file-link"))

	u, err := Measure(context.Background(), filepath.Join(dir, "tree"), nil)
	require.NoError(t, err)
	assert.Equal(t, int64(3), u.Entries)
	assert.Less(t, u.Bytes, int64(1<<20))

	u, err = Measure(context.Background(), filepath.Join(dir, "tree", "dir-link"), nil)
	require.NoError(t, err)
	assert.Equal(t, int64(1), u.Entries, "a link is measured as a link")
}

func TestMeasureCountsWhatItCannotRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	dir := t.TempDir()
	shut := filepath.Join(dir, "tree", "shut")

	envtest.Write(t, filepath.Join(dir, "tree", "open", "a"), 10)
	envtest.Write(t, filepath.Join(shut, "b"), 10)
	require.NoError(t, os.Chmod(shut, 0))

	t.Cleanup(func() { _ = os.Chmod(shut, 0o700) })

	u, err := Measure(context.Background(), filepath.Join(dir, "tree"), nil)
	require.NoError(t, err)
	assert.Equal(t, int64(1), u.Denied)
	assert.Equal(t, core.AccessPartial, u.Access())

	require.Error(t, Readable(shut))
	assert.True(t, Denied(Readable(shut)))
	require.NoError(t, Readable(filepath.Join(dir, "tree")))
}

// A folder that cannot be listed itself (a folder of root's left in
// ~/Library/Caches by a command run with sudo) was not read at all:
// it is "no access", not "partly readable".
func TestAFolderThatCannotBeListedIsNotReadAtAll(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	closed := filepath.Join(t.TempDir(), "closed")

	envtest.Write(t, filepath.Join(closed, "a"), 4096)
	require.NoError(t, os.Chmod(closed, 0))

	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) })

	u, err := Measure(context.Background(), closed, nil)
	require.NoError(t, err, "the folder itself can be examined")
	assert.Equal(t, int64(1), u.Entries)
	assert.Equal(t, int64(1), u.Denied)
	assert.Equal(t, core.AccessNone, u.Access())
	require.ErrorIs(t, Readable(closed), syscall.EACCES)

	// File permissions closed it, which Full Disk Access does not open.
	assert.Zero(t, u.Guarded)
	assert.Equal(t, core.PermissionsHint, u.Hint())
	require.ErrorIs(t, u.Refusal(closed), syscall.EACCES)
}

func TestAccess(t *testing.T) {
	for _, c := range []struct {
		usage Usage
		want  core.Access
	}{
		{Usage{}, core.AccessFull},
		{Usage{Entries: 1}, core.AccessFull},
		{Usage{Entries: 3}, core.AccessFull},
		{Usage{Entries: 3, Denied: 1}, core.AccessPartial},
		// The folder alone was read: what is in it was refused.
		{Usage{Entries: 1, Denied: 1}, core.AccessNone},
		{Usage{Entries: 1, Denied: 4}, core.AccessNone},
	} {
		assert.Equal(t, c.want, c.usage.Access(), "%+v", c.usage)
	}
}

// A folder of root's that a command run with sudo left behind (mode
// 755) can be read in full, and what is in it cannot be removed: the
// walk counts it as held. The test makes no such folder (that needs
// root); it measures one the system has.
func TestAnotherUsersFolderIsHeld(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may empty any folder")
	}

	// root's, mode 755, never empty: /bin on macOS; on Linux /bin is a
	// link to /usr/bin.
	system := "/bin"

	info, err := os.Lstat(system)
	if err == nil && !info.IsDir() {
		system = "/usr/bin"
		info, err = os.Lstat(system)
	}

	require.NoError(t, err)

	st, ok := info.Sys().(*syscall.Stat_t)
	require.True(t, ok)
	require.Equal(t, uint32(0), st.Uid, "%s is root's", system)
	require.True(t, info.IsDir())

	u, err := Measure(context.Background(), system, nil)
	require.NoError(t, err)
	assert.Positive(t, u.Held, "the folder itself is counted")
	assert.True(t, u.TopHeld, "and it is such a folder itself")
	assert.Equal(t, core.AccessFull, u.Access(), "it was read in full")

	// A folder of one's own may be emptied, even one that is not
	// writable: the engine makes it writable first.
	dir := t.TempDir()
	envtest.Write(t, filepath.Join(dir, "tree", "ro", "a"), 10)
	require.NoError(t, os.Chmod(filepath.Join(dir, "tree", "ro"), 0o555))
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "tree", "ro"), 0o755) })

	u, err = Measure(context.Background(), filepath.Join(dir, "tree"), nil)
	require.NoError(t, err)
	assert.Zero(t, u.Held)
	assert.False(t, u.TopHeld)
}

func TestMayEmpty(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may empty any folder")
	}

	me := uint32(os.Geteuid())
	other := me + 1

	groups, err := os.Getgroups()
	require.NoError(t, err)

	mine := uint32(os.Getegid())
	foreign := mine + 1

	for slices.Contains(groups, int(foreign)) {
		foreign++
	}

	for _, c := range []struct {
		uid, gid uint32
		perm     uint32
		want     bool
	}{
		{me, mine, 0o755, true},
		{me, mine, 0o555, true}, // its owner makes it writable
		{other, foreign, 0o755, false},
		{other, foreign, 0o700, false},
		{other, foreign, 0o777, true},
		{other, mine, 0o775, true},
		{other, foreign, 0o775, false},
	} {
		st := syscall.Stat_t{Uid: c.uid, Gid: c.gid}
		setMode(&st.Mode, syscall.S_IFDIR|c.perm)
		// The system is asked about "/" when the bits say no: no.
		assert.Equal(t, c.want, MayEmpty("/", &st), "%+v", c)
	}
}

// When the permission bits say no, the system decides: it knows the
// access control lists and every group of the user, which the bits
// and the list of groups do not tell. Here the bits are made to say
// another user's (mode 700), and the system, asked about a folder this
// user owns, says yes.
func TestMayEmptyAsksTheSystem(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may empty any folder")
	}

	dir := t.TempDir()

	info, err := os.Lstat(dir)
	require.NoError(t, err)

	st, ok := info.Sys().(*syscall.Stat_t)
	require.True(t, ok)

	st.Uid++
	setMode(&st.Mode, syscall.S_IFDIR|0o700)
	assert.True(t, MayEmpty(dir, st))
	assert.False(t, MayEmpty("/", st))
}

// A sticky folder of another user's (/tmp is one) lets only the owner
// of an entry remove it: its entries of other users are held, its
// entries of this user are not.
func TestAStickyFolderHoldsOthersEntries(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may empty any folder")
	}

	me := uint32(os.Geteuid())
	st := syscall.Stat_t{Uid: me + 1}
	setMode(&st.Mode, syscall.S_IFDIR|0o1777)

	h := holdingOf("/", &st)
	require.Equal(t, holdsOthers, h)
	assert.True(t, h.holds("/x", &syscall.Stat_t{Uid: me + 1}))
	assert.False(t, h.holds("/x", &syscall.Stat_t{Uid: me}))

	// The same folder without the sticky bit lets its entries go.
	setMode(&st.Mode, syscall.S_IFDIR|0o777)
	assert.Equal(t, holdsNothing, holdingOf("/", &st))
}

// Refusals of both kinds name both hints.
func TestRefusalsOfBothKinds(t *testing.T) {
	for _, c := range []struct {
		u    Usage
		want string
	}{
		{Usage{Denied: 2, Guarded: 2}, core.FullDiskAccessHint},
		{Usage{Denied: 2}, core.PermissionsHint},
		{Usage{Denied: 2, Guarded: 1}, core.BothHints},
	} {
		assert.Equal(t, c.want, c.u.Hint(), "%+v", c.u)
	}

	assert.Equal(t, core.RefusedByPrivacy|core.RefusedByPermissions, (&Usage{Denied: 2, Guarded: 1}).Refused())
}

// Stranger refuses to run outside a test binary; here it runs.
func TestStrangerIsForTests(t *testing.T) {
	undo := Stranger()
	defer undo()

	dir := t.TempDir()
	envtest.Write(t, filepath.Join(dir, "tree", "x"), 10)

	u, err := Measure(context.Background(), filepath.Join(dir, "tree"), nil)
	require.NoError(t, err)
	assert.True(t, u.TopHeld, "the system is not asked either")
}

// setMode sets the mode of a Stat_t, a uint16 on Darwin and a uint32
// on Linux.
func setMode[M uint16 | uint32](m *M, mode uint32) { *m = M(mode) }

// A folder that goes away while it is measured is not one that could
// not be read: there is nothing left to read.
func TestWhatVanishesIsNotDenied(t *testing.T) {
	var u Usage

	gone := &fs.PathError{Op: "lstat", Path: "/x/gone", Err: syscall.ENOENT}
	require.NoError(t, u.visit("/x/gone", nil, gone, 0, nil, map[string]holding{}))
	assert.Zero(t, u.Denied)
	assert.Equal(t, core.AccessFull, u.Access())

	shut := &fs.PathError{Op: "open", Path: "/x/shut", Err: syscall.EPERM}
	require.NoError(t, u.visit("/x/shut", nil, shut, 0, nil, map[string]holding{}))
	assert.Equal(t, int64(1), u.Denied)
}

func TestMeasureErrors(t *testing.T) {
	dir := t.TempDir()

	_, err := Measure(context.Background(), filepath.Join(dir, "missing"), nil)
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.False(t, Denied(err))

	envtest.Write(t, filepath.Join(dir, "tree", "a"), 10)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = Measure(ctx, filepath.Join(dir, "tree"), nil)
	require.ErrorIs(t, err, context.Canceled)

	assert.True(t, Denied(syscall.EPERM), "macOS privacy protection reports EPERM")
	assert.True(t, Denied(syscall.EACCES))
	assert.False(t, Denied(nil))

	require.NoError(t, Readable(dir))
	envtest.Mkdir(t, filepath.Join(dir, "empty"))
	require.NoError(t, Readable(filepath.Join(dir, "empty")), "an empty directory is readable")
}
