package safedelete

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// record writes the record Homebrew keeps of a cask in a Caskroom and
// returns its path.
func record(t *testing.T, room, token string) string {
	t.Helper()

	path := filepath.Join(room, token)
	write(t, filepath.Join(path, ".metadata", "1.0", "20261201000000.000", "Casks", token+".json"), "{}")
	write(t, filepath.Join(path, ".metadata", "INSTALL_RECEIPT.json"), "{}")
	envtest.Symlink(t, "/Applications/Zed.app", filepath.Join(path, "1.0", "Zed.app"))

	return path
}

// recordRule is the rule the uninstaller writes for the record of one
// cask: the Caskroom as its root, the token as its one entry.
func recordRule(room string, entries ...string) core.Rule {
	return core.Rule{
		ID: "uninstall-dev-zed-zed", Disposal: core.DisposalTrash,
		Roots: []core.Root{{Path: room, Entries: entries}},
	}
}

// Intel's Caskroom lies inside /usr, which nothing may touch: the
// record of one cask, named exactly, goes to the Trash all the same,
// and comes back.
func TestTheRecordOfACaskGoesAndComesBack(t *testing.T) {
	for _, prefix := range [][]string{{"usr", "local"}, {"opt", "homebrew"}} {
		t.Run(filepath.Join(prefix...), func(t *testing.T) {
			u := newUndoFixture(t)
			room := filepath.Join(append(append([]string{u.env.Root}, prefix...), "Caskroom")...)
			path := record(t, room, "zed")
			other := record(t, room, "other")

			rule := recordRule(room, "zed")
			checks := u.engine.Plan([]Item{u.itemFor(rule, path, core.DisposalTrash)})
			require.NoError(t, checks[0].Err)

			results := u.run(u.itemFor(rule, path, core.DisposalTrash))
			require.NoError(t, results[0].Err)
			assert.Equal(t, OutcomeTrashed, results[0].Outcome)
			assert.NoDirExists(t, path)
			assert.DirExists(t, other, "the record of another cask stays")
			assert.DirExists(t, room)

			entry := u.newest()
			require.Equal(t, path, entry.Path)

			for _, check := range u.engine.PlanRestore([]RestoreItem{{Entry: entry}}) {
				require.NoError(t, check.Err)
			}

			restored := u.restore(RestoreItem{Entry: entry})
			require.NoError(t, restored[0].Err)
			assert.Equal(t, RestoreDone, restored[0].Outcome)
			assert.FileExists(t, filepath.Join(path, ".metadata", "INSTALL_RECEIPT.json"))
			u.preciousIntact()
		})
	}
}

// Nothing but the record of one cask, named exactly, is let through,
// and the rest of /usr stays as protected as it was.
func TestOnlyTheRecordOfOneCaskIsLetThrough(t *testing.T) {
	f := newFixture(t)
	room := f.env.SysPath("usr", "local", "Caskroom")
	path := record(t, room, "zed")
	envtest.Write(t, f.env.SysPath("usr", "local", "bin", "zed"), 64)

	cases := []struct {
		name     string
		rule     core.Rule
		path     string
		disposal core.Disposal
	}{
		{"for good", permanent(recordRule(room, "zed")), path, core.DisposalPermanent},
		{"any child", recordRule(room, "*"), path, core.DisposalTrash},
		{"a pattern", recordRule(room, "ze?"), path, core.DisposalTrash},
		{"no entries", recordRule(room), path, core.DisposalTrash},
		{"from above", recordRule(f.env.SysPath("usr", "local"), "Caskroom/zed"), path, core.DisposalTrash},
		{"deeper", recordRule(path, ".metadata"), filepath.Join(path, ".metadata"), core.DisposalTrash},
		{"the Caskroom", recordRule(f.env.SysPath("usr", "local"), "Caskroom"), room, core.DisposalTrash},
		{"the rest of /usr", recordRule(f.env.SysPath("usr", "local", "bin"), "zed"),
			f.env.SysPath("usr", "local", "bin", "zed"), core.DisposalTrash},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			checks := f.engine.Plan([]Item{f.itemFor(tc.rule, tc.path, tc.disposal)})
			require.Error(t, checks[0].Err)
			assert.ErrorIs(t, checks[0].Err, ErrProtected)
		})
	}

	assert.DirExists(t, path)
}

// The Caskroom of Apple silicon was open to rules before; now only
// the record of one cask goes from it as well, and never the Caskroom.
func TestNothingDeeperInACaskroomGoes(t *testing.T) {
	f := newFixture(t)
	room := f.env.SysPath("opt", "homebrew", "Caskroom")
	path := record(t, room, "zed")

	checks := f.engine.Plan([]Item{
		f.itemFor(recordRule(path, "1.0"), filepath.Join(path, "1.0"), core.DisposalTrash),
		f.itemFor(recordRule(f.env.SysPath("opt", "homebrew"), "Caskroom"), room, core.DisposalTrash),
		f.itemFor(recordRule(room, "zed"), path, core.DisposalTrash),
	})

	require.ErrorIs(t, checks[0].Err, ErrProtected)
	require.ErrorIs(t, checks[1].Err, ErrProtected)
	require.NoError(t, checks[2].Err)
}

// The user's exclusion holds inside a Caskroom as everywhere.
func TestAnExclusionHoldsForTheRecordOfACask(t *testing.T) {
	f := newFixture(t)
	room := f.env.SysPath("usr", "local", "Caskroom")
	path := record(t, room, "zed")

	f.engine = New(f.env, WithExclusions([]string{path}))

	checks := f.engine.Plan([]Item{f.itemFor(recordRule(room, "zed"), path, core.DisposalTrash)})
	assert.ErrorIs(t, checks[0].Err, ErrProtected)
}

// A record comes back under its own name or not at all: never under
// another name, which Homebrew would read as another cask, and never
// over a link that took its place meanwhile.
func TestARecordComesBackOnlyUnderItsOwnName(t *testing.T) {
	u := newUndoFixture(t)
	room := u.env.SysPath("usr", "local", "Caskroom")
	path := record(t, room, "zed")

	results := u.run(u.itemFor(recordRule(room, "zed"), path, core.DisposalTrash))
	require.NoError(t, results[0].Err)

	entry := u.newest()

	record(t, room, "zed") // Homebrew installed the cask again meanwhile

	restored := u.restore(RestoreItem{Entry: entry, KeepBoth: true})
	require.Error(t, restored[0].Err)
	require.ErrorIs(t, restored[0].Err, ErrOccupied)
	assert.NoDirExists(t, filepath.Join(room, "zed 2"))

	// A link where the record was: not walked through, not replaced.
	require.NoError(t, os.RemoveAll(path))

	elsewhere := filepath.Join(u.env.Root, "elsewhere")
	envtest.Mkdir(t, elsewhere)
	envtest.Symlink(t, elsewhere, path)

	restored = u.restore(RestoreItem{Entry: entry, KeepBoth: true})
	require.ErrorIs(t, restored[0].Err, ErrOccupied)

	target, err := os.Readlink(path)
	require.NoError(t, err)
	assert.Equal(t, elsewhere, target, "the link is left as it was")
	assert.NoDirExists(t, filepath.Join(elsewhere, ".metadata"), "nothing went through the link")
	assert.DirExists(t, entry.TrashPath, "the record is still in the Trash")
}

func permanent(r core.Rule) core.Rule {
	r.Disposal = core.DisposalPermanent

	return r
}

func TestLiteralEntries(t *testing.T) {
	for pattern, want := range map[string]bool{
		"zed": true, `firefox@developer-edition`: true, `a\*b`: true, `a\[b`: true,
		"": false, "*": false, "z?d": false, "[a]": false, "a/b": false, `a\`: false,
	} {
		assert.Equal(t, want, literal(pattern), pattern)
	}
}
