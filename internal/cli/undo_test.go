package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/history/historytest"
	"github.com/adzpm/broom/internal/safedelete"
)

// undoFixture is a home with a history: a run that only removed a
// cache for good, one that removed another and trashed two documents,
// and a later one that trashed a folder.
type undoFixture struct {
	t                      *testing.T
	env                    env.Env
	report, photo, project string
	cache                  string
	older, newer           []safedelete.Result
}

func newUndoFixture(t *testing.T) *undoFixture {
	t.Helper()

	e := historytest.Ticking(envtest.New(t))
	engine := safedelete.New(e)

	u := &undoFixture{
		t: t, env: e,
		report:  e.HomePath("Documents", "report.pdf"),
		photo:   e.HomePath("Pictures", "photo.jpg"),
		project: e.HomePath("Documents", "project"),
		cache:   e.HomePath("Library", "Caches", "com.example.app"),
	}

	u.put(u.report, "the report")
	u.put(u.photo, "a photo")
	u.put(filepath.Join(u.project, "src", "main.go"), "package main")
	u.put(filepath.Join(u.cache, "blob"), "cache")

	other := e.HomePath("Library", "Caches", "com.example.other")
	u.put(filepath.Join(other, "blob"), "cache")

	historytest.Remove(t, e, engine, other)
	u.older = historytest.Run(t, e, engine, []string{u.cache}, []string{u.report, u.photo})[1:]
	u.newer = historytest.Trash(t, e, engine, u.project)

	return u
}

func (u *undoFixture) put(path, content string) {
	u.t.Helper()

	envtest.Mkdir(u.t, filepath.Dir(path))
	require.NoError(u.t, os.WriteFile(path, []byte(content), 0o644))
}

func (u *undoFixture) content(path string) string {
	u.t.Helper()

	data, err := os.ReadFile(path)
	require.NoError(u.t, err)

	return string(data)
}

func (u *undoFixture) run(stdin string, interactive bool, args ...string) (string, error) {
	u.t.Helper()

	return run(u.t, u.env, stdin, interactive, append([]string{"undo"}, args...)...)
}

// runIDs returns the identifiers of the runs, most recent first.
func (u *undoFixture) runIDs() []string {
	u.t.Helper()

	h, err := safedelete.ReadHistory(u.env)
	require.NoError(u.t, err)

	var ids []string

	for _, r := range h.Runs {
		if len(r.Trashed) > 0 {
			ids = append(ids, r.ID)
		}
	}

	return ids
}

// undoRows returns the rows of the list of runs, with single spaces
// and without the seconds (the test clock moves with every reading).
func undoRows(output string) []string {
	row := regexp.MustCompile(`^\d+ \d{4}-\d\d-\d\d \d\d:\d\d(:\d\d) `)

	var rows []string

	for l := range strings.Lines(output) {
		l = strings.Join(strings.Fields(l), " ")

		if m := row.FindStringSubmatchIndex(l + " "); m != nil {
			rows = append(rows, l[:m[2]]+l[m[3]:])
		}
	}

	return rows
}

// spaces collapses runs of spaces, so that a test does not depend on
// the width of a column.
func spaces(s string) string {
	return regexp.MustCompile(` +`).ReplaceAllString(s, " ")
}

// undoActions extracts "verb path" pairs from the lines of undo
// output that begin with one of the verbs.
func undoActions(output, verbs string) []string {
	line := regexp.MustCompile(`(?m)^(` + verbs + `)\s+(?:\S+ \S+)?\s+(~\S.*?)(\s+\[.*\])?$`)

	matches := line.FindAllStringSubmatch(output, -1)
	out := make([]string, 0, len(matches))

	for _, m := range matches {
		out = append(out, m[1]+" "+m[2])
	}

	return out
}

func TestUndoListsNothingOnAMachineWithoutHistory(t *testing.T) {
	out, err := run(t, envtest.New(t), "", true, "undo")
	require.NoError(t, err)
	assert.Contains(t, out, "Nothing to undo")
	assert.NotContains(t, out, "Restore which run")
}

func TestUndoListsTheRunsThatTrashedSomething(t *testing.T) {
	u := newUndoFixture(t)

	require.NoError(t, os.Remove(u.older[1].TrashPath))

	out, err := u.run("", false)
	require.NoError(t, err)

	ids := u.runIDs()
	require.Len(t, ids, 2)

	assert.Equal(t, []string{
		"1 2026-01-02 15:04 test 1 item, 4.1 kB 1 item, 4.1 kB " + ids[0],
		"2 2026-01-02 15:04 test 2 items, 8.2 kB 1 item, 4.1 kB " + ids[1],
	}, undoRows(out), "time, module, count, size, what is still in the Trash, and the identifier to restore by")

	assert.Contains(t, out, "1 other run removed entries permanently")
	assert.Contains(t, out, "broom undo --run")
	assert.NotContains(t, out, "Restore which run", "nobody to ask without a terminal")

	for _, path := range []string{u.report, u.project} {
		assert.False(t, envtest.Exists(t, path), "listing restores nothing")
	}
}

func TestUndoShowsOnlyRecentRunsUnlessAskedForAll(t *testing.T) {
	e := historytest.Ticking(envtest.New(t))
	engine := safedelete.New(e)

	for range recentRuns + 2 {
		path := e.HomePath("Documents", "note.txt")
		envtest.Write(t, path, 10)
		historytest.Trash(t, e, engine, path)
	}

	out, err := run(t, e, "", false, "undo")
	require.NoError(t, err)
	assert.Len(t, undoRows(out), recentRuns)
	assert.Contains(t, out, "2 older runs not shown; list them with --all")

	out, err = run(t, e, "", false, "undo", "--all")
	require.NoError(t, err)
	assert.Len(t, undoRows(out), recentRuns+2)
}

func TestUndoDryRunListsExactlyWhatARealRunRestores(t *testing.T) {
	u := newUndoFixture(t)
	id := u.runIDs()[1]

	dry, err := u.run("", false, "--run", id, "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, dry, "Dry run: 2 items, ≈ 8.2 kB would be restored. Nothing was changed.")

	planned := undoActions(dry, "would restore")
	assert.Equal(t, []string{"would restore ~/Documents/report.pdf", "would restore ~/Pictures/photo.jpg"}, planned)

	assert.Contains(t, dry, "not restorable", "what the run removed for good is listed")
	assert.Contains(t, dry, "~/Library/Caches/com.example.app  [removed permanently]")

	assert.False(t, envtest.Exists(t, u.report), "a dry run restores nothing")

	done, err := u.run("", false, "--run", id, "--yes")
	require.NoError(t, err)

	restored := undoActions(done, "restored")
	require.Len(t, restored, len(planned))

	for i := range planned {
		assert.Equal(t, strings.TrimPrefix(planned[i], "would restore "), strings.TrimPrefix(restored[i], "restored "))
	}

	assert.Contains(t, done, "Restored 2 items, ≈ 8.2 kB. Log: ~/Library/Logs/broom/removals.jsonl")
	assert.Equal(t, "the report", u.content(u.report))
	assert.Equal(t, "a photo", u.content(u.photo))
	assert.False(t, envtest.Exists(t, u.cache), "what was removed for good stays gone")
	assert.False(t, envtest.Exists(t, u.project), "the other run was not touched")
}

func TestUndoRestoresNothingWithoutYesOrATerminal(t *testing.T) {
	u := newUndoFixture(t)

	for _, args := range [][]string{{"--last"}, {"--run", u.runIDs()[1]}, {u.report}, {"--last", "--json"}} {
		_, err := u.run("y\n", false, args...)
		require.ErrorIs(t, err, ErrUndoNeedYes, "%v", args)
	}

	for _, path := range []string{u.report, u.photo, u.project} {
		assert.False(t, envtest.Exists(t, path))
	}
}

func TestUndoAsksInATerminal(t *testing.T) {
	t.Run("which run, then whether to restore it", func(t *testing.T) {
		u := newUndoFixture(t)

		out, err := u.run("2\ny\n", true)
		require.NoError(t, err)
		assert.Contains(t, out, "Restore which run? [1-2, enter for none]")
		assert.Contains(t, out, "Restore 2 items, ≈ 8.2 kB? [y/N]")
		assert.Equal(t, "the report", u.content(u.report))
		assert.False(t, envtest.Exists(t, u.project))
	})

	t.Run("no run", func(t *testing.T) {
		u := newUndoFixture(t)

		out, err := u.run("\n", true)
		require.NoError(t, err)
		assert.NotContains(t, out, "[y/N]")
		assert.False(t, envtest.Exists(t, u.report))
	})

	t.Run("a number that is not on the list", func(t *testing.T) {
		u := newUndoFixture(t)

		for _, answer := range []string{"3\n", "0\n", "all\n"} {
			_, err := u.run(answer+"y\n", true)
			require.ErrorIs(t, err, ErrUndoDeclined)
		}

		assert.False(t, envtest.Exists(t, u.report))
	})

	t.Run("no to the question", func(t *testing.T) {
		u := newUndoFixture(t)

		_, err := u.run("n\n", true, "--last")
		require.ErrorIs(t, err, ErrUndoDeclined)
		assert.False(t, envtest.Exists(t, u.project))

		_, err = u.run("\n", true, "--last")
		require.ErrorIs(t, err, ErrUndoDeclined)
	})

	t.Run("a dry run asks nothing", func(t *testing.T) {
		u := newUndoFixture(t)

		out, err := u.run("1\ny\n", true, "--dry-run")
		require.NoError(t, err)
		assert.NotContains(t, out, "Restore which run")
	})
}

func TestUndoLast(t *testing.T) {
	u := newUndoFixture(t)

	out, err := u.run("", false, "--last", "--yes")
	require.NoError(t, err)
	assert.Equal(t, []string{"restored ~/Documents/project"}, undoActions(out, "restored"))
	assert.Equal(t, "package main", u.content(filepath.Join(u.project, "src", "main.go")))
	assert.False(t, envtest.Exists(t, u.report), "only the most recent run")

	// The most recent run is still that one: there is nothing left of it.
	out, err = u.run("", false, "--last", "--yes")
	require.ErrorIs(t, err, ErrNothingToRestore)
	assert.Contains(t, out, "not restorable")
	assert.Contains(t, out, "[restored already]")

	_, err = run(t, envtest.New(t), "", false, "undo", "--last", "--yes")
	require.ErrorIs(t, err, ErrNothingToRestore)
}

func TestUndoByOriginalPath(t *testing.T) {
	u := newUndoFixture(t)

	t.Run("one entry of a run", func(t *testing.T) {
		out, err := u.run("", false, "--yes", u.photo)
		require.NoError(t, err)
		assert.Equal(t, []string{"restored ~/Pictures/photo.jpg"}, undoActions(out, "restored"))
		assert.Equal(t, "a photo", u.content(u.photo))
		assert.False(t, envtest.Exists(t, u.report), "the rest of the run stays in the Trash")
	})

	t.Run("entries of different runs, a path with a tilde, a path named twice", func(t *testing.T) {
		out, err := u.run("", false, "--yes", "~/Documents/report.pdf", u.project, u.report)
		require.NoError(t, err)
		assert.Equal(t, []string{"restored ~/Documents/report.pdf", "restored ~/Documents/project"},
			undoActions(out, "restored"))
	})

	t.Run("a path that was never trashed", func(t *testing.T) {
		_, err := u.run("", false, "--yes", u.env.HomePath("Documents", "other.txt"))
		require.ErrorIs(t, err, ErrNeverTrashed)
	})

	t.Run("a path that was removed for good", func(t *testing.T) {
		_, err := u.run("", false, "--yes", u.cache)
		require.ErrorIs(t, err, ErrNothingToRestore)
		assert.Contains(t, err.Error(), "removed permanently")
		assert.False(t, envtest.Exists(t, u.cache))
	})

	t.Run("an entry that is back already", func(t *testing.T) {
		out, err := u.run("", false, "--yes", u.photo)
		require.ErrorIs(t, err, ErrNothingToRestore)
		assert.Contains(t, out, "[restored already]")
	})
}

func TestUndoByRunIdentifier(t *testing.T) {
	u := newUndoFixture(t)
	ids := u.runIDs()

	_, err := u.run("", false, "--run", "nope", "--yes")
	require.ErrorContains(t, err, "no run with that identifier")

	_, err = u.run("", false, "--run", ids[0][:6], "--yes")
	require.ErrorContains(t, err, "several runs begin with")

	out, err := u.run("", false, "--run", ids[0][:15], "--yes")
	require.NoError(t, err, "the beginning of an identifier is enough when it names one run")
	assert.Equal(t, []string{"restored ~/Documents/project"}, undoActions(out, "restored"))
}

func TestUndoNamesWhatToRestoreInOneWay(t *testing.T) {
	u := newUndoFixture(t)

	for _, args := range [][]string{
		{"--last", "--run", "x"},
		{"--last", u.report},
		{"--run", "x", u.report},
	} {
		_, err := u.run("", false, append(args, "--yes")...)
		require.ErrorIs(t, err, ErrUndoChoice, "%v", args)
	}

	assert.False(t, envtest.Exists(t, u.report))
}

func TestUndoNeverReplacesWhatIsAtTheOriginalPath(t *testing.T) {
	t.Run("left in the Trash by default", func(t *testing.T) {
		u := newUndoFixture(t)
		u.put(u.report, "a new report")

		out, err := u.run("", false, "--run", u.runIDs()[1], "--yes")
		require.NoError(t, err)

		assert.Equal(t, []string{"leave in Trash ~/Documents/report.pdf"}, undoActions(out, "leave in Trash"))
		assert.Contains(t, out, "something else is at the original path now; --keep-both restores it next to that")
		assert.Equal(t, []string{"restored ~/Pictures/photo.jpg"}, undoActions(out, "restored"))

		assert.Equal(t, "a new report", u.content(u.report))
		assert.Equal(t, "the report", u.content(u.older[0].TrashPath))
	})

	t.Run("put next to it with --keep-both", func(t *testing.T) {
		u := newUndoFixture(t)
		u.put(u.report, "a new report")

		dry, err := u.run("", false, u.report, "--keep-both", "--dry-run")
		require.NoError(t, err)
		assert.Contains(t, dry, "~/Documents/report 2.pdf  [~/Documents/report.pdf is taken]")

		out, err := u.run("", false, u.report, "--keep-both", "--yes")
		require.NoError(t, err)
		assert.Equal(t, []string{"restored ~/Documents/report 2.pdf"}, undoActions(out, "restored"))

		assert.Equal(t, "a new report", u.content(u.report))
		assert.Equal(t, "the report", u.content(u.env.HomePath("Documents", "report 2.pdf")))

		again, err := u.run("", false, u.report, "--yes")
		require.ErrorIs(t, err, ErrNothingToRestore)
		assert.Contains(t, again, "[restored already, as ~/Documents/report 2.pdf]")
	})

	t.Run("a terminal is asked", func(t *testing.T) {
		u := newUndoFixture(t)
		u.put(u.report, "a new report")

		out, err := u.run("yes\ny\n", true, u.report)
		require.NoError(t, err)
		assert.Contains(t, out, "1 entry has something else at the original path now. "+
			"Restore next to it under a new name? [y/N]")
		assert.Contains(t, out, "Restore 1 item, ≈ 4.1 kB? [y/N]")
		assert.Equal(t, "the report", u.content(u.env.HomePath("Documents", "report 2.pdf")))
	})

	t.Run("and may say no", func(t *testing.T) {
		u := newUndoFixture(t)
		u.put(u.report, "a new report")

		_, err := u.run("n\n", true, u.report)
		require.ErrorIs(t, err, ErrNothingToRestore)
		assert.NoFileExists(t, u.env.HomePath("Documents", "report 2.pdf"))
	})
}

func TestUndoOfARunPartlyEmptiedFromTheTrash(t *testing.T) {
	u := newUndoFixture(t)

	require.NoError(t, os.Remove(u.older[0].TrashPath))

	out, err := u.run("", false, "--run", u.runIDs()[1], "--yes")
	require.NoError(t, err, "what is still there is restored")

	assert.Equal(t, []string{"restored ~/Pictures/photo.jpg"}, undoActions(out, "restored"))
	assert.Contains(t, out, "~/Documents/report.pdf  [no longer in the Trash]", "and what is gone is named")
	assert.Equal(t, "a photo", u.content(u.photo))
	assert.False(t, envtest.Exists(t, u.report))
}

func TestUndoMakesMissingFoldersAgain(t *testing.T) {
	u := newUndoFixture(t)

	require.NoError(t, os.RemoveAll(u.env.HomePath("Pictures")))

	dry, err := u.run("", false, u.photo, "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, spaces(dry), "would create ~/Pictures [a folder that is gone]")
	assert.NoDirExists(t, u.env.HomePath("Pictures"))

	out, err := u.run("", false, u.photo, "--yes")
	require.NoError(t, err)
	assert.Contains(t, spaces(out), "created ~/Pictures\n")
	assert.Contains(t, out, "1 folder was made again.")
	assert.Equal(t, "a photo", u.content(u.photo))
}

func TestUndoLeavesInTheTrashWhatItCannotPutBack(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	u := newUndoFixture(t)

	pictures := u.env.HomePath("Pictures")
	require.NoError(t, os.Chmod(pictures, 0o500))
	t.Cleanup(func() { _ = os.Chmod(pictures, 0o700) })

	out, err := u.run("", false, "--run", u.runIDs()[1], "--yes")
	require.NoError(t, err, "what the plan leaves alone is not a failure of the run")
	assert.Equal(t, []string{"leave in Trash ~/Pictures/photo.jpg"}, undoActions(out, "leave in Trash"))
	assert.Contains(t, out, "~/Pictures/photo.jpg  [no access]")
	assert.Equal(t, "the report", u.content(u.report))
	assert.Equal(t, "a photo", u.content(u.older[1].TrashPath))
}

// One run trashed a file and then the folder that held it. The dry
// run lists what the real run restores, in the order it restores it:
// the folder first, then the file into it.
func TestUndoOfARunWithNestedEntries(t *testing.T) {
	e := historytest.Ticking(envtest.New(t))
	engine := safedelete.New(e)

	dir := e.HomePath("Documents", "proj")
	file := filepath.Join(dir, "sub", "big.bin")
	notes := filepath.Join(dir, "notes.txt")

	u := &undoFixture{t: t, env: e}
	u.put(file, "big")
	u.put(notes, "notes")

	historytest.Trash(t, e, engine, file, dir)

	dry, err := u.run("", false, "--last", "--dry-run")
	require.NoError(t, err)

	planned := undoActions(dry, "would restore")
	require.Equal(t, []string{"would restore ~/Documents/proj", "would restore ~/Documents/proj/sub/big.bin"}, planned)
	assert.NotContains(t, dry, "would create", "nothing is made in place of the folder that comes back")

	done, err := u.run("", false, "--last", "--yes")
	require.NoError(t, err)

	assert.Equal(t, []string{"restored ~/Documents/proj", "restored ~/Documents/proj/sub/big.bin"},
		undoActions(done, "restored"), "the real run restores what the dry run listed, in that order")
	assert.Equal(t, "big", u.content(file))
	assert.Equal(t, "notes", u.content(notes), "the folder came back whole")
	assert.False(t, envtest.Exists(t, e.HomePath("Documents", "proj 2")))
}

// Two runs: a file on Monday, the folder it had been in on Tuesday.
// Undoing Monday does not make an empty folder for the file: the
// folder that is in the Trash comes back first, and the plan says so.
func TestUndoBringsBackTheFolderOfAnEntryFirst(t *testing.T) {
	e := historytest.Ticking(envtest.New(t))
	engine := safedelete.New(e)

	dir := e.HomePath("Movies", "Project")
	raw := filepath.Join(dir, "raw.mov")
	cut := filepath.Join(dir, "cut.mov")

	u := &undoFixture{t: t, env: e}
	u.put(raw, "raw")
	u.put(cut, "cut")

	historytest.Trash(t, e, engine, raw) // Monday
	historytest.Trash(t, e, engine, dir) // Tuesday

	monday := u.runIDs()[1]

	out, err := u.run("", false, "--json")
	require.NoError(t, err)

	var list undoListJSON

	require.NoError(t, json.Unmarshal([]byte(out), &list), out)
	assert.Equal(t, "with_folder", list.Runs[1].Entries[0].State)
	assert.True(t, list.Runs[1].Entries[0].Restorable, "the file is offered: it comes back with its folder")

	dry, err := u.run("", false, "--run", monday, "--dry-run")
	require.NoError(t, err)
	assert.Equal(t, []string{"would restore ~/Movies/Project", "would restore ~/Movies/Project/raw.mov"},
		undoActions(dry, "would restore"))
	assert.Contains(t, dry, "~/Movies/Project  [the folder of an entry below: it is in the Trash too and comes back first")
	assert.Contains(t, dry, "Dry run: 2 items")
	assert.NotContains(t, dry, "would create")
	assert.NoDirExists(t, dir)

	out, err = u.run("", false, "--run", monday, "--dry-run", "--json")
	require.NoError(t, err)

	var res undoResultJSON

	require.NoError(t, json.Unmarshal([]byte(out), &res), out)
	require.Len(t, res.Entries, 2)
	assert.Equal(t, dir, res.Entries[0].Path)
	assert.True(t, res.Entries[0].PulledIn)
	assert.Equal(t, raw, res.Entries[1].RestoreTo)
	assert.False(t, res.Entries[1].PulledIn)

	done, err := u.run("", false, raw, "--yes")
	require.NoError(t, err)
	assert.Equal(t, []string{"restored ~/Movies/Project", "restored ~/Movies/Project/raw.mov"},
		undoActions(done, "restored"))

	assert.Equal(t, "raw", u.content(raw))
	assert.Equal(t, "cut", u.content(cut), "the real folder, with what else was in it")

	entries, err := os.ReadDir(e.TrashDir())
	require.NoError(t, err)
	assert.Empty(t, entries)
}

// "The most recent run" is, to whoever types 'broom undo --last', the
// run they just made. When that run only removed for good, --last does
// not reach back and restore an older run instead.
func TestUndoLastIsTheRunJustMade(t *testing.T) {
	e := historytest.Ticking(envtest.New(t))
	engine := safedelete.New(e)

	old := e.HomePath("Documents", "old-duplicate.pdf")
	cache := e.HomePath("Library", "Caches", "com.example.app")

	u := &undoFixture{t: t, env: e}
	u.put(old, "trashed a month ago, on purpose")
	u.put(filepath.Join(cache, "blob"), "cache")

	historytest.Trash(t, e, engine, old)    // an older run
	historytest.Remove(t, e, engine, cache) // the run just made: nothing went to the Trash

	h, err := safedelete.ReadHistory(e)
	require.NoError(t, err)

	for _, args := range [][]string{{"--last", "--yes"}, {"--last", "--dry-run"}, {"--last", "--yes", "--json"}} {
		out, err := u.run("", false, args...)

		require.ErrorIs(t, err, ErrNothingToRestore, "%v", args)
		assert.Contains(t, err.Error(), "the most recent run")
		assert.Contains(t, err.Error(), h.Runs[0].ID, "the run is named")
		assert.Contains(t, err.Error(), "--run")
		assert.NotContains(t, out, "restore", "%v", args)
	}

	assert.False(t, envtest.Exists(t, old), "the older run was not restored in its place")

	// The older run is still there to be asked for by name.
	out, err := u.run("", false, "--run", h.Runs[1].ID, "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Run of 2026-01-02 15:04:")
	assert.Contains(t, out, h.Runs[1].ID+"):", "the plan says which run it is")
	assert.Equal(t, "trashed a month ago, on purpose", u.content(old))
}

// A run that was killed after it announced a move and before it wrote
// the outcome: the entry is restored from the line that is there.
func TestUndoOfARunThatWasCutShort(t *testing.T) {
	u := newUndoFixture(t)

	data, err := os.ReadFile(safedelete.LogPath(u.env))
	require.NoError(t, err)

	var kept []string

	for line := range strings.Lines(string(data)) {
		if !strings.Contains(line, `"event":"done"`) || !strings.Contains(line, u.project) {
			kept = append(kept, line)
		}
	}

	require.NoError(t, os.WriteFile(safedelete.LogPath(u.env), []byte(strings.Join(kept, "")), 0o600))

	out, err := u.run("", false, "--json")
	require.NoError(t, err)

	var list undoListJSON

	require.NoError(t, json.Unmarshal([]byte(out), &list), out)
	require.Len(t, list.Runs, 2)
	assert.True(t, list.Runs[0].Entries[0].Unfinished)
	assert.Equal(t, "in_trash", list.Runs[0].Entries[0].State)

	out, err = u.run("", false, "--last", "--yes")
	require.NoError(t, err)
	assert.Equal(t, []string{"restored ~/Documents/project"}, undoActions(out, "restored"))
	assert.Equal(t, "package main", u.content(filepath.Join(u.project, "src", "main.go")))
}

func TestUndoSaysWhenItCannotLookIntoTheTrash(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	u := newUndoFixture(t)

	require.NoError(t, os.Chmod(u.env.TrashDir(), 0o000))
	t.Cleanup(func() { _ = os.Chmod(u.env.TrashDir(), 0o700) })

	out, err := u.run("", false)
	require.NoError(t, err)
	assert.Contains(t, out, "The Trash could not be looked into. No access. Grant Full Disk Access")
	assert.Len(t, undoRows(out), 2, "the runs are listed all the same: the log is not in the Trash")

	out, err = u.run("", false, "--last", "--yes")
	require.ErrorIs(t, err, ErrNothingToRestore)
	assert.Contains(t, out, "~/Documents/project  [no access]")
}

func TestUndoJSON(t *testing.T) {
	u := newUndoFixture(t)

	require.NoError(t, os.Remove(u.older[1].TrashPath))

	t.Run("the list", func(t *testing.T) {
		out, err := u.run("", true, "--json")
		require.NoError(t, err)

		var list undoListJSON

		require.NoError(t, json.Unmarshal([]byte(out), &list), out)
		require.Len(t, list.Runs, 2)
		assert.Equal(t, 1, list.PermanentOnlyRuns)
		assert.Equal(t, safedelete.LogPath(u.env), list.Log)

		older := list.Runs[1]
		assert.Equal(t, 2, older.Trashed)
		assert.Equal(t, 1, older.InTrash)
		assert.Equal(t, []string{"test"}, older.Modules)
		require.Len(t, older.Entries, 2)

		assert.Equal(t, u.report, older.Entries[0].Path)
		assert.Equal(t, u.older[0].TrashPath, older.Entries[0].TrashPath)
		assert.Equal(t, "in_trash", older.Entries[0].State)
		assert.True(t, older.Entries[0].Restorable)

		assert.Equal(t, "gone", older.Entries[1].State)
		assert.False(t, older.Entries[1].Restorable)
		assert.Equal(t, "no longer in the Trash", older.Entries[1].Reason)
	})

	t.Run("a dry run", func(t *testing.T) {
		out, err := u.run("", false, "--json", "--run", u.runIDs()[1], "--dry-run")
		require.NoError(t, err)

		var res undoResultJSON

		require.NoError(t, json.Unmarshal([]byte(out), &res), out)
		assert.True(t, res.DryRun)
		assert.Equal(t, 1, res.Restored)
		require.Len(t, res.Entries, 2)
		assert.Equal(t, u.report, res.Entries[0].RestoreTo)
		assert.Empty(t, res.Entries[0].Result)
		assert.Empty(t, res.Entries[1].RestoreTo)
		assert.False(t, envtest.Exists(t, u.report))
	})

	t.Run("a restore", func(t *testing.T) {
		out, err := u.run("", false, "--json", "--run", u.runIDs()[1], "--yes")
		require.NoError(t, err)

		var res undoResultJSON

		require.NoError(t, json.Unmarshal([]byte(out), &res), out)
		assert.False(t, res.DryRun)
		assert.Equal(t, 1, res.Restored)
		assert.Equal(t, int64(historytest.Size), res.RestoredSize)
		assert.Equal(t, "restored", res.Entries[0].Result)
		assert.Equal(t, u.report, res.Entries[0].RestoreTo)
		assert.Equal(t, "gone", res.Entries[1].State)
		assert.Equal(t, "the report", u.content(u.report))
	})

	t.Run("nothing left", func(t *testing.T) {
		out, err := u.run("", false, "--json", "--run", u.runIDs()[1], "--yes")
		require.ErrorIs(t, err, ErrNothingToRestore)
		assert.Contains(t, out, `"state": "restored"`)
	})
}

// Undo is listed among the modules for the main screen. The commands
// that work on a module's rules and findings have nothing to do for
// it, and say where to go instead of "Nothing to clean".
func TestScanCleanAndRulesRefuseTheUndoModule(t *testing.T) {
	u := newUndoFixture(t)

	for _, args := range [][]string{
		{"scan", "--module", "undo"},
		{"scan", "--module", "undo", "--json"},
		{"clean", "--module", "undo"},
		{"clean", "--module", "undo", "--dry-run"},
		{"clean", "--module", "undo", "--yes"},
		{"clean", "-m", "undo", "--yes"},
		{"rules", "--module", "undo"},
		{"rules", "--module", "undo", "--json"},
	} {
		out, err := run(t, u.env, "y\n", true, args...)

		require.ErrorIs(t, err, ErrOwnCommand, "%v", args)
		assert.Equal(t, "the undo module has nothing to scan, clean or list rules for: use 'broom undo'", err.Error())
		assert.NotContains(t, out, "Nothing to clean", "%v", args)
		assert.NotContains(t, out, "[]", "%v", args)
	}

	assert.False(t, envtest.Exists(t, u.report), "and nothing was restored on the way")

	// The modules that clean are served as before.
	out, err := run(t, u.env, "", false, "scan", "--module", "junk")
	require.NoError(t, err)
	assert.NotEmpty(t, out)
}

func TestUndoIsInTheHelp(t *testing.T) {
	out, err := run(t, envtest.New(t), "", false, "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "undo")
	assert.Contains(t, out, "put back what broom moved to the Trash")

	out, err = run(t, envtest.New(t), "", false, "undo", "--help")
	require.NoError(t, err)

	for _, flag := range []string{"--run", "--last", "--keep-both", "--dry-run", "--yes", "--json", "--all"} {
		assert.Contains(t, out, flag)
	}
}

// A file went to the Trash, another took its name, and then the folder
// went. Asking for the first file would bring the folder back and
// then find the name taken: the folder is not restored for it alone,
// and the command fails with the reason.
func TestUndoDoesNotRestoreAFolderForAnEntryThatCannotGoBack(t *testing.T) {
	setup := func(t *testing.T) (*undoFixture, string, string) {
		t.Helper()

		e := historytest.Ticking(envtest.New(t))
		engine := safedelete.New(e)

		dir := e.HomePath("Movies", "Project")
		raw := filepath.Join(dir, "raw.mov")

		u := &undoFixture{t: t, env: e, report: e.HomePath("Documents", "report.pdf")}
		u.put(raw, "raw")
		u.put(filepath.Join(dir, "cut.mov"), "cut")
		u.put(u.report, "the report")

		historytest.Trash(t, e, engine, raw)
		u.put(raw, "a new take")
		historytest.Trash(t, e, engine, dir, u.report)

		return u, dir, raw
	}

	inTrash := func(t *testing.T, u *undoFixture) int {
		t.Helper()

		entries, err := os.ReadDir(u.env.TrashDir())
		require.NoError(t, err)

		return len(entries)
	}

	t.Run("nothing is restored, and the command fails with the reason", func(t *testing.T) {
		u, dir, raw := setup(t)

		for _, args := range [][]string{{raw, "--dry-run"}, {raw, "--yes"}} {
			out, err := u.run("", false, args...)
			require.ErrorIs(t, err, ErrNothingToRestore, args)
			assert.Contains(t, err.Error(), "~/Movies/Project/raw.mov: something else is at the original path now", args)

			assert.Equal(t, []string{"leave in Trash ~/Movies/Project", "leave in Trash ~/Movies/Project/raw.mov"},
				undoActions(out, "leave in Trash"), args)
			assert.Contains(t, out, "nobody asked for this folder, and the entry it would be restored for cannot be restored")
			assert.Empty(t, undoActions(out, "would restore|restored"), args)
		}

		assert.NoDirExists(t, dir)
		assert.Equal(t, 3, inTrash(t, u), "the file, the folder and the report are where they were")
	})

	t.Run("the same in JSON", func(t *testing.T) {
		u, dir, raw := setup(t)

		out, err := u.run("", false, raw, "--yes", "--json")
		require.ErrorIs(t, err, ErrNothingToRestore)

		var res undoResultJSON

		require.NoError(t, json.Unmarshal([]byte(out), &res), out)
		require.Len(t, res.Entries, 2)
		assert.Equal(t, dir, res.Entries[0].Path)
		assert.True(t, res.Entries[0].PulledIn)
		assert.Contains(t, res.Entries[0].Reason, "nobody asked for this folder")
		assert.Empty(t, res.Entries[0].Result)
		assert.Equal(t, "something else is at the original path now", res.Entries[1].Reason)
		assert.Zero(t, res.Restored)
		assert.NoDirExists(t, dir)
	})

	t.Run("with --keep-both the entry can follow, and the folder comes back", func(t *testing.T) {
		u, dir, raw := setup(t)

		out, err := u.run("", false, raw, "--yes", "--keep-both")
		require.NoError(t, err)
		assert.Equal(t, []string{"restored ~/Movies/Project", "restored ~/Movies/Project/raw 2.mov"},
			undoActions(out, "restored"))
		assert.Equal(t, "a new take", u.content(raw))
		assert.Equal(t, "raw", u.content(filepath.Join(dir, "raw 2.mov")))
	})

	t.Run("what else was named is restored, without the folder, and the command fails", func(t *testing.T) {
		u, dir, raw := setup(t)

		out, err := u.run("", false, raw, u.report, "--yes")
		require.ErrorIs(t, err, ErrNamedNotRestored, "a path that was named and is not back is an error")
		assert.Contains(t, err.Error(), "~/Movies/Project/raw.mov: something else is at the original path now")
		assert.Equal(t, []string{"restored ~/Documents/report.pdf"}, undoActions(out, "restored"))
		assert.Equal(t, []string{"leave in Trash ~/Movies/Project", "leave in Trash ~/Movies/Project/raw.mov"},
			undoActions(out, "leave in Trash"))
		assert.NoDirExists(t, dir)
		assert.Equal(t, 2, inTrash(t, u))
	})
}

// Two folders had the same path one after the other and both are in
// the Trash. Undoing a file that left the first one brings back the
// first one, with what else was in it.
func TestUndoBringsBackTheFolderTheEntryCameFrom(t *testing.T) {
	e := historytest.Ticking(envtest.New(t))
	engine := safedelete.New(e)

	dir := e.HomePath("Pictures", "album")
	first := filepath.Join(dir, "first.jpg")

	u := &undoFixture{t: t, env: e}
	u.put(first, "first")
	u.put(filepath.Join(dir, "kept.jpg"), "kept")

	historytest.Trash(t, e, engine, first)
	historytest.Trash(t, e, engine, dir)

	u.put(filepath.Join(dir, "second.jpg"), "second")
	historytest.Trash(t, e, engine, dir)

	out, err := u.run("", false, first, "--yes")
	require.NoError(t, err)
	assert.Equal(t, []string{"restored ~/Pictures/album", "restored ~/Pictures/album/first.jpg"},
		undoActions(out, "restored"))

	assert.Equal(t, "first", u.content(first))
	assert.Equal(t, "kept", u.content(filepath.Join(dir, "kept.jpg")), "the folder the file was in")
	assert.NoFileExists(t, filepath.Join(dir, "second.jpg"), "not the folder that had the name later")

	entries, err := os.ReadDir(e.TrashDir())
	require.NoError(t, err)
	require.Len(t, entries, 1, "the later folder is still in the Trash")
}

// A path named on the command line is a request for that entry. When
// it is not back at the end, the command fails and says which and
// why, whatever else of the same command was restored; a dry run ends
// the same way. A run chosen whole is not held to this: what its plan
// leaves in the Trash is listed, and is not a failure.
func TestUndoOfANamedPathThatIsNotRestoredFails(t *testing.T) {
	t.Run("its place is taken: the other one is restored, the command fails", func(t *testing.T) {
		u := newUndoFixture(t)
		u.put(u.report, "a new report")

		dry, err := u.run("", false, u.report, u.photo, "--dry-run")
		require.ErrorIs(t, err, ErrNamedNotRestored)
		assert.Contains(t, err.Error(), "~/Documents/report.pdf: something else is at the original path now")
		assert.Contains(t, dry, "Dry run: 1 item", "the dry run lists what a real run does, and ends as it would")
		assert.False(t, envtest.Exists(t, u.photo), "and changes nothing")

		out, err := u.run("", false, u.report, u.photo, "--yes")
		require.ErrorIs(t, err, ErrNamedNotRestored)
		assert.Contains(t, err.Error(), "~/Documents/report.pdf: something else is at the original path now")
		assert.NotContains(t, err.Error(), "more", "one path was not restored, and it is the one named")

		assert.Equal(t, []string{"restored ~/Pictures/photo.jpg"}, undoActions(out, "restored"))
		assert.Equal(t, "a photo", u.content(u.photo), "what could be restored was")
		assert.Equal(t, "a new report", u.content(u.report))
		assert.Equal(t, "the report", u.content(u.older[0].TrashPath))
	})

	t.Run("with --keep-both the request is met", func(t *testing.T) {
		u := newUndoFixture(t)
		u.put(u.report, "a new report")

		_, err := u.run("", false, u.report, u.photo, "--yes", "--keep-both")
		require.NoError(t, err)
		assert.Equal(t, "the report", u.content(u.env.HomePath("Documents", "report 2.pdf")))
	})

	t.Run("restored already, or gone from the Trash", func(t *testing.T) {
		u := newUndoFixture(t)

		_, err := u.run("", false, u.photo, "--yes")
		require.NoError(t, err)
		require.NoError(t, os.Remove(u.older[0].TrashPath)) // the report: emptied from the Trash

		out, err := u.run("", false, u.photo, u.report, u.project, "--yes")
		require.ErrorIs(t, err, ErrNamedNotRestored)
		assert.Contains(t, err.Error(), "~/Pictures/photo.jpg: restored already (and 1 more, see above)")
		assert.Contains(t, out, "~/Documents/report.pdf  [no longer in the Trash]")
		assert.Equal(t, []string{"restored ~/Documents/project"}, undoActions(out, "restored"))
		assert.DirExists(t, u.project)
	})

	t.Run("the same in JSON, with the document still printed", func(t *testing.T) {
		u := newUndoFixture(t)
		u.put(u.report, "a new report")

		for _, mode := range []string{"--dry-run", "--yes"} {
			out, err := u.run("", false, u.report, u.photo, "--json", mode)
			require.ErrorIs(t, err, ErrNamedNotRestored, mode)
			assert.Contains(t, err.Error(), "~/Documents/report.pdf: something else is at the original path now", mode)

			var res undoResultJSON

			require.NoError(t, json.Unmarshal([]byte(out), &res), "%s: %s", mode, out)
			require.Len(t, res.Entries, 2, mode)
			assert.Equal(t, 1, res.Restored, mode)
		}

		assert.Equal(t, "a photo", u.content(u.photo))
	})

	t.Run("a run chosen whole is not held to it", func(t *testing.T) {
		u := newUndoFixture(t)
		u.put(u.report, "a new report")

		for _, args := range [][]string{{"--run", u.runIDs()[1], "--dry-run"}, {"--run", u.runIDs()[1], "--yes"}} {
			out, err := u.run("", false, args...)
			require.NoError(t, err, "%v: what the plan leaves alone is not a failure of a run", args)
			assert.Equal(t, []string{"leave in Trash ~/Documents/report.pdf"}, undoActions(out, "leave in Trash"))
		}

		assert.Equal(t, "a photo", u.content(u.photo))
	})

	t.Run("every named path restored: no error", func(t *testing.T) {
		u := newUndoFixture(t)

		_, err := u.run("", false, u.report, u.photo, u.project, "--yes")
		require.NoError(t, err)
	})
}
