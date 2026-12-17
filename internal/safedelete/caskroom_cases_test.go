package safedelete

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// What the opening for the record of a cask in /usr/local/Caskroom
// lets through when the disk is not what the rule assumes.

// A Caskroom, or a folder on the way to it, that is a link leads
// somewhere else: nothing goes through it, although the protection of
// /usr is lifted for the record.
func TestNoLinkOnTheWayToARecord(t *testing.T) {
	for name, link := range map[string][]string{
		"the Caskroom is a link": {"usr", "local", "Caskroom"},
		"usr/local is a link":    {"usr", "local"},
		"usr is a link":          {"usr"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			room := f.env.SysPath("usr", "local", "Caskroom")

			// The real folders are in elsewhere/usr/local/Caskroom; one
			// component of the way from the root is a link to its
			// counterpart there.
			elsewhere := filepath.Join(f.env.Root, "elsewhere")
			victim := filepath.Join(elsewhere, "usr", "local", "Caskroom", "zed")
			write(t, filepath.Join(victim, "precious.txt"), "x")

			at := filepath.Join(append([]string{f.env.Root}, link...)...)
			envtest.Mkdir(t, filepath.Dir(at))
			envtest.Symlink(t, filepath.Join(append([]string{elsewhere}, link...)...), at)

			path := filepath.Join(room, "zed")
			require.DirExists(t, path, "the fixture leads to the victim through the link")

			item := f.itemFor(recordRule(room, "zed"), path, core.DisposalTrash)
			checks := f.engine.Plan([]Item{item})
			require.Error(t, checks[0].Err)

			results := f.run(item)
			assert.NotEqual(t, OutcomeTrashed, results[0].Outcome)
			assert.FileExists(t, filepath.Join(victim, "precious.txt"))
		})
	}
}

// A record that is a link into /usr is not the record of a cask: the
// link is refused like any link into a tree nothing may enter.
func TestARecordThatIsALinkIntoTheSystemStays(t *testing.T) {
	f := newFixture(t)
	room := f.env.SysPath("usr", "local", "Caskroom")
	envtest.Write(t, f.env.SysPath("usr", "bin", "tool"), 64)
	envtest.Mkdir(t, room)
	envtest.Symlink(t, f.env.SysPath("usr", "bin"), filepath.Join(room, "zed"))

	item := f.itemFor(recordRule(room, "zed"), filepath.Join(room, "zed"), core.DisposalTrash)
	checks := f.engine.Plan([]Item{item})
	require.ErrorIs(t, checks[0].Err, ErrProtected)
}

// A record on another volume than its Caskroom does not go.
func TestARecordOnAnotherVolumeStays(t *testing.T) {
	f := newFixture(t)
	room := f.env.SysPath("usr", "local", "Caskroom")
	path := record(t, room, "zed")

	var st unix.Stat_t

	require.NoError(t, unix.Lstat(path, &st))

	mounted := idOf(&st)
	f.engine.device = func(s *unix.Stat_t) uint64 {
		if idOf(s) == mounted {
			return devOf(s) + 1
		}

		return devOf(s)
	}

	checks := f.engine.Plan([]Item{f.itemFor(recordRule(room, "zed"), path, core.DisposalTrash)})
	require.ErrorIs(t, checks[0].Err, ErrCrossDevice)
}

// The record that was confirmed is the one that goes: a folder that
// took its name meanwhile stays.
func TestARecordReplacedAfterTheScanStays(t *testing.T) {
	f := newFixture(t)
	room := f.env.SysPath("usr", "local", "Caskroom")
	path := record(t, room, "zed")

	item := f.itemFor(recordRule(room, "zed"), path, core.DisposalTrash)

	require.NoError(t, os.Rename(path, filepath.Join(room, "zed-old")))
	write(t, filepath.Join(path, "other.txt"), "x")

	results := f.run(item)
	require.ErrorIs(t, results[0].Err, ErrChanged)
	assert.FileExists(t, filepath.Join(path, "other.txt"))
}

// What undo puts back into a Caskroom is a direct child and nothing
// else, and it never replaces what appeared meanwhile, not even at the
// last moment.
func TestARestoreIntoACaskroom(t *testing.T) {
	u := newUndoFixture(t)
	room := u.env.SysPath("usr", "local", "Caskroom")
	path := record(t, room, "zed")

	results := u.run(u.itemFor(recordRule(room, "zed"), path, core.DisposalTrash))
	require.NoError(t, results[0].Err)

	entry := u.newest()

	t.Run("not deeper, not beside, not the Caskroom", func(t *testing.T) {
		record(t, room, "other")
		envtest.Mkdir(t, u.env.SysPath("usr", "local", "bin"))

		original := entry

		for _, dest := range []string{
			filepath.Join(room, "other", "planted"),
			u.env.SysPath("usr", "local", "bin", "planted"),
			u.env.SysPath("usr", "local", "planted"),
			u.env.SysPath("USR", "LOCAL", "CASKROOM", "other", "planted"),
		} {
			// The log is what a restore acts on: write the destination there.
			data, err := os.ReadFile(LogPath(u.env))
			require.NoError(t, err)

			forged := strings.ReplaceAll(string(data), `"path":"`+entry.Path+`"`, `"path":"`+dest+`"`)
			require.NoError(t, os.WriteFile(LogPath(u.env), []byte(forged), 0o600))

			entry = u.newest()
			require.Equal(t, dest, entry.Path)

			restored := u.restore(RestoreItem{Entry: entry})
			require.ErrorIs(t, restored[0].Err, ErrProtected, dest)
			assert.NoFileExists(t, dest)
		}

		data, err := os.ReadFile(LogPath(u.env))
		require.NoError(t, err)

		back := strings.ReplaceAll(string(data), `"path":"`+entry.Path+`"`, `"path":"`+original.Path+`"`)
		require.NoError(t, os.WriteFile(LogPath(u.env), []byte(back), 0o600))

		entry = u.newest()
		require.Equal(t, original.Path, entry.Path)
	})

	t.Run("a name taken at the last moment is not replaced", func(t *testing.T) {
		u.engine.beforeMove = func() { write(t, filepath.Join(path, "new.txt"), "installed again") }
		defer func() { u.engine.beforeMove = nil }()

		restored := u.restore(RestoreItem{Entry: entry})
		require.ErrorIs(t, restored[0].Err, ErrOccupied)
		assert.Equal(t, "installed again", read(t, filepath.Join(path, "new.txt")))
		assert.DirExists(t, entry.TrashPath, "what was in the Trash is still there")

		require.NoError(t, os.RemoveAll(path))
	})

	t.Run("not through a Caskroom that became a link", func(t *testing.T) {
		elsewhere := filepath.Join(u.env.Root, "elsewhere")
		envtest.Mkdir(t, elsewhere)
		require.NoError(t, os.Rename(room, filepath.Join(u.env.Root, "room-aside")))
		envtest.Symlink(t, elsewhere, room)

		restored := u.restore(RestoreItem{Entry: entry})
		require.Error(t, restored[0].Err)
		assert.NoDirExists(t, filepath.Join(elsewhere, "zed"))
	})
}

// The conditions of the opening, each on its own: removing any one of
// them from caskroom.go fails a case here.
func TestEachConditionOfTheOpeningIsHeld(t *testing.T) {
	t.Run("nothing permanent from the Caskroom of Apple silicon", func(t *testing.T) {
		f := newFixture(t)
		room := f.env.SysPath("opt", "homebrew", "Caskroom")
		path := record(t, room, "zed")

		checks := f.engine.Plan([]Item{f.itemFor(permanent(recordRule(room, "zed")), path, core.DisposalPermanent)})
		require.ErrorIs(t, checks[0].Err, ErrProtected)
	})

	t.Run("not under a root that is the record itself", func(t *testing.T) {
		for _, prefix := range [][]string{{"usr", "local"}, {"opt", "homebrew"}} {
			f := newFixture(t)
			room := filepath.Join(append(append([]string{f.env.Root}, prefix...), "Caskroom")...)
			path := record(t, room, "zed")

			rule := core.Rule{
				ID: "any", Disposal: core.DisposalTrash,
				Roots: []core.Root{{Path: path, AllowSelf: true, Entries: []string{"zed"}}},
			}

			checks := f.engine.Plan([]Item{f.itemFor(rule, path, core.DisposalTrash)})
			require.ErrorIs(t, checks[0].Err, ErrProtected, filepath.Join(prefix...))
		}
	})

	t.Run("an exclusion above the Caskroom holds", func(t *testing.T) {
		for _, excluded := range [][]string{{"usr"}, {"usr", "local"}, {"usr", "local", "Caskroom"}} {
			f := newFixture(t)
			room := f.env.SysPath("usr", "local", "Caskroom")
			path := record(t, room, "zed")

			f.engine = New(f.env, WithExclusions([]string{filepath.Join(append([]string{f.env.Root}, excluded...)...)}))

			checks := f.engine.Plan([]Item{f.itemFor(recordRule(room, "zed"), path, core.DisposalTrash)})
			require.ErrorIs(t, checks[0].Err, ErrProtected, filepath.Join(excluded...))
		}
	})
}
