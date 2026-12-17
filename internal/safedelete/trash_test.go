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

func trashFixture(t *testing.T) (*fixture, core.Rule) {
	t.Helper()

	f := newFixture(t)
	rule := core.Rule{
		ID:       "user-files",
		Disposal: core.DisposalTrash,
		Roots:    []core.Root{{Path: f.env.Home}},
	}

	return f, rule
}

func TestTrashMovesTheEntry(t *testing.T) {
	f, rule := trashFixture(t)

	dir := f.env.HomePath("Movies", "holiday")
	envtest.Write(t, filepath.Join(dir, "clip.mov"), 8192)

	results := f.run(f.itemFor(rule, dir, core.DisposalTrash))

	require.NoError(t, results[0].Err)
	assert.Equal(t, OutcomeTrashed, results[0].Outcome)
	assert.Equal(t, filepath.Join(f.env.TrashDir(), "holiday"), results[0].TrashPath)
	assert.NoDirExists(t, dir)
	assert.FileExists(t, filepath.Join(f.env.TrashDir(), "holiday", "clip.mov"), "content travels intact")

	info, err := os.Stat(f.env.TrashDir())
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), info.Mode().Perm(), "a Trash that had to be created is private")

	records := f.logRecords()
	require.Len(t, records, 1)
	assert.Equal(t, "trashed", records[0].Result)
	assert.Equal(t, "trash", records[0].Disposal)
	assert.Equal(t, dir, records[0].Path)
	assert.Equal(t, results[0].TrashPath, records[0].TrashPath)
}

func TestTrashNeverOverwrites(t *testing.T) {
	f, rule := trashFixture(t)

	trash := f.env.TrashDir()
	envtest.Write(t, filepath.Join(trash, "report.pdf"), 1)
	require.NoError(t, os.WriteFile(filepath.Join(trash, "report.pdf"), []byte("first"), 0o600))

	paths := make([]string, 0, 3)

	for i := range 3 {
		file := f.env.HomePath("work", "report.pdf")
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
		require.NoError(t, os.WriteFile(file, []byte{byte('a' + i)}, 0o600))

		results := f.run(f.itemFor(rule, file, core.DisposalTrash))
		require.NoError(t, results[0].Err)

		paths = append(paths, results[0].TrashPath)
	}

	assert.Equal(t, []string{
		filepath.Join(trash, "report 15.04.05.pdf"),
		filepath.Join(trash, "report 15.04.05 2.pdf"),
		filepath.Join(trash, "report 15.04.05 3.pdf"),
	}, paths)

	first, err := os.ReadFile(filepath.Join(trash, "report.pdf"))
	require.NoError(t, err)
	assert.Equal(t, "first", string(first), "what was in the Trash is untouched")

	for i, path := range paths {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, []byte{byte('a' + i)}, data)
	}
}

func TestTrashNames(t *testing.T) {
	tests := []struct {
		name    string
		attempt int
		want    string
	}{
		{"file.txt", 0, "file.txt"},
		{"file.txt", 1, "file 10.20.30.txt"},
		{"file.txt", 2, "file 10.20.30 2.txt"},
		{"archive.tar.gz", 1, "archive.tar 10.20.30.gz"},
		{"folder", 1, "folder 10.20.30"},
		{".hidden", 1, ".hidden 10.20.30"},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.want, trashName(tt.name, tt.attempt, "10.20.30"))
	}
}

func TestTrashASymlinkMovesTheLink(t *testing.T) {
	f, rule := trashFixture(t)

	link := f.env.HomePath("work", "shortcut")
	envtest.Symlink(t, f.outside, link)

	results := f.run(f.itemFor(rule, link, core.DisposalTrash))

	require.NoError(t, results[0].Err)
	assert.False(t, envtest.Exists(t, link))

	target, err := os.Readlink(results[0].TrashPath)
	require.NoError(t, err)
	assert.Equal(t, f.outside, target)
	f.preciousIntact()
}

func TestTrashIsNeverAFallbackToRemoval(t *testing.T) {
	f, rule := trashFixture(t)

	// Something that is not a directory sits where the Trash should be.
	envtest.Write(t, f.env.TrashDir(), 1)

	file := f.env.HomePath("work", "keep.txt")
	envtest.Write(t, file, 10)

	it := f.itemFor(rule, file, core.DisposalTrash)

	require.ErrorIs(t, f.engine.Plan([]Item{it})[0].Err, ErrNoTrash,
		"a dry run does not promise a Trash that is not there")

	results := f.run(it)

	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrNoTrash)
	assert.FileExists(t, file)
}

func TestPlanningATrashMoveCreatesNothing(t *testing.T) {
	f, rule := trashFixture(t)

	file := f.env.HomePath("work", "keep.txt")
	envtest.Write(t, file, 10)

	require.NoError(t, f.engine.Plan([]Item{f.itemFor(rule, file, core.DisposalTrash)})[0].Err)
	assert.NoDirExists(t, f.env.TrashDir(), "the Trash is made when something is moved there, not before")
	assert.FileExists(t, file)
}

func TestAFindingIsNeverTreatedHarsherThanItsRule(t *testing.T) {
	f, rule := trashFixture(t)

	file := f.env.HomePath("work", "keep.txt")
	envtest.Write(t, file, 10)

	// The rule says Trash; the finding asks for permanent removal.
	results := f.run(f.itemFor(rule, file, core.DisposalPermanent))

	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	require.ErrorIs(t, results[0].Err, ErrBadDisposal)
	assert.FileExists(t, file)
}

// A rule that only lists (core.DisposalNone) lets nothing go, even
// with a root that declares the entry and a finding that asks for the
// Trash or for permanent removal: the plan and the run refuse both
// with ErrBadDisposal, and the entry stays.
func TestARuleThatOnlyListsLetsNothingGo(t *testing.T) {
	f, rule := trashFixture(t)
	rule.Disposal = core.DisposalNone

	for _, disposal := range []core.Disposal{core.DisposalTrash, core.DisposalPermanent} {
		t.Run(string(disposal), func(t *testing.T) {
			file := f.env.HomePath("work", "listed-"+string(disposal)+".txt")
			envtest.Write(t, file, 10)

			item := f.itemFor(rule, file, disposal)

			require.ErrorIs(t, f.engine.Plan([]Item{item})[0].Err, ErrBadDisposal)

			results := f.run(item)
			assert.Equal(t, OutcomeRefused, results[0].Outcome)
			require.ErrorIs(t, results[0].Err, ErrBadDisposal)
			assert.FileExists(t, file)
		})
	}
}

func TestTrashRespectsTheSameChecksAsRemoval(t *testing.T) {
	f, rule := trashFixture(t)

	envtest.Write(t, f.env.HomePath(".ssh", "id"), 10)
	envtest.Symlink(t, f.outside, f.env.HomePath("redirect"))

	results := f.run(
		f.itemFor(rule, f.env.HomePath(".ssh", "id"), core.DisposalTrash),
		f.itemFor(rule, f.env.HomePath("redirect", "precious.txt"), core.DisposalTrash),
		f.itemFor(rule, filepath.Join(f.outside, "precious.txt"), core.DisposalTrash),
		f.itemFor(rule, f.env.Home, core.DisposalTrash),
	)

	require.ErrorIs(t, results[0].Err, ErrProtected)
	require.ErrorIs(t, results[1].Err, ErrSymlinkInPath)
	require.ErrorIs(t, results[2].Err, ErrOutsideRoot)
	require.ErrorIs(t, results[3].Err, ErrRootItself)

	assert.FileExists(t, f.env.HomePath(".ssh", "id"))
	f.preciousIntact()
}

func TestTrashingWhatIsAlreadyInTheTrashIsRefused(t *testing.T) {
	f, rule := trashFixture(t)

	file := filepath.Join(f.env.TrashDir(), "old.txt")
	envtest.Write(t, file, 10)

	results := f.run(f.itemFor(rule, file, core.DisposalTrash))

	require.ErrorIs(t, results[0].Err, ErrAlreadyTrashed)
	assert.FileExists(t, file)
}
