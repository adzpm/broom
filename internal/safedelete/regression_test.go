package safedelete

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
)

// These tests come from the independent review of the deletion path.
// Each one pins a behavior the review asked for, or one it checked and
// found sound.

// The stamp of a directory includes its modification time, so a
// directory that gained an entry after the scan is not removed with
// content nobody saw.
func TestContentThatArrivedAfterTheScanIsNotRemoved(t *testing.T) {
	f := newFixture(t)

	dir := filepath.Join(f.root, "com.example.app")
	envtest.Write(t, filepath.Join(dir, "cache.bin"), 4096)

	// The directory was last changed long ago, so the test does not
	// depend on how fine the filesystem's clock is.
	old := envtest.Epoch.Add(-time.Hour)
	require.NoError(t, os.Chtimes(dir, old, old))

	it := f.item(dir) // the scan: one file

	require.NoError(t, f.engine.Plan([]Item{it})[0].Err) // the confirmation

	// Between the confirmation and the run something else lands inside.
	precious := filepath.Join(f.env.Home, "work", "report.docx")
	envtest.Write(t, precious, 4096)
	require.NoError(t, os.Rename(filepath.Dir(precious), filepath.Join(dir, "work")))

	results := f.run(it)

	require.ErrorIs(t, results[0].Err, ErrChanged)
	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	assert.FileExists(t, filepath.Join(dir, "work", "report.docx"))
	assert.FileExists(t, filepath.Join(dir, "cache.bin"))
}

// After a directory went only in part, the log says which entries
// directly inside it are gone, which stayed and why, and how many
// entries were removed.
func TestLogNamesWhatWentFromAPartlyRemovedDirectory(t *testing.T) {
	f := newFixture(t)

	dir := filepath.Join(f.root, "com.example.app")
	envtest.Write(t, filepath.Join(dir, "gone-1"), 4096)
	envtest.Write(t, filepath.Join(dir, "gone-2"), 4096)
	envtest.Write(t, filepath.Join(dir, "sub", "Old.photoslibrary", "db"), 4096) // refused by name

	results := f.run(f.item(dir))
	require.Equal(t, OutcomeFailed, results[0].Outcome)
	require.NoFileExists(t, filepath.Join(dir, "gone-1"))
	require.NoFileExists(t, filepath.Join(dir, "gone-2"))

	records := f.logRecords()
	require.Len(t, records, 1)

	rec := records[0]
	assert.Equal(t, "failed", rec.Result)
	assert.ElementsMatch(t, []string{"gone-1", "gone-2"}, rec.Removed)
	assert.Equal(t, int64(2), rec.Entries)
	require.Len(t, rec.Left, 1)
	assert.Equal(t, "sub/Old.photoslibrary", rec.Left[0].Path, "the entry that stopped it, not every directory above")
	assert.Contains(t, rec.Left[0].Reason, "protected")

	// The same is in the result, for the interfaces.
	assert.ElementsMatch(t, []string{"gone-1", "gone-2"}, results[0].Removed)
	assert.Equal(t, rec.Left, results[0].Left)
}

func TestLogListsAreCapped(t *testing.T) {
	f := newFixture(t)

	dir := filepath.Join(f.root, "many")

	for i := range maxNamed + 20 {
		envtest.Write(t, filepath.Join(dir, "file-"+strings.Repeat("x", i)), 1)
	}

	envtest.Write(t, filepath.Join(dir, "Old.photoslibrary", "db"), 1)

	results := f.run(f.item(dir))
	require.Equal(t, OutcomeFailed, results[0].Outcome)

	assert.Len(t, results[0].Removed, maxNamed)
	assert.Equal(t, 20, results[0].RemovedMore)
}

// A line is written before an entry is touched and another with the
// outcome, so a run that was killed in the middle still shows what it
// was doing. The records carry what an undo needs.
func TestLogRecordsTheStartAndTheOutcome(t *testing.T) {
	f, rule := trashFixture(t)

	file := f.env.HomePath("work", "report.pdf")
	envtest.Write(t, file, 8192)

	it := f.itemFor(rule, file, core.DisposalTrash)
	results := f.run(it)
	require.NoError(t, results[0].Err)

	data, err := os.ReadFile(LogPath(f.env))
	require.NoError(t, err)

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	require.Len(t, lines, 2)
	assert.Contains(t, lines[0], `"event":"start"`)
	assert.Contains(t, lines[1], `"event":"done"`)

	done := f.logRecords()[0]
	assert.Equal(t, LogVersion, done.Version)
	assert.Equal(t, file, done.Path, "the original absolute path")
	assert.Equal(t, "trash", done.Disposal)
	assert.Equal(t, "trashed", done.Result)
	assert.Equal(t, results[0].TrashPath, done.TrashPath, "the exact path in the Trash")
	assert.Equal(t, filepath.Join(f.env.TrashDir(), "report.pdf"), done.TrashPath)
	assert.Equal(t, it.Finding.Stamp.Ino, done.Ino, "the identity of what was moved")
	assert.Equal(t, it.Finding.Stamp.Dev, done.Dev)
	assert.NotEmpty(t, done.Run)
	assert.Zero(t, done.Seq)

	// What the log names is really there.
	var st unix.Stat_t
	require.NoError(t, unix.Lstat(done.TrashPath, &st))
	assert.Equal(t, done.Ino, st.Ino)
}

// The line written before a move to the Trash already names the exact
// path the entry is about to get, so the destination is known even
// when the outcome line is never written (a full disk, a killed
// process).
func TestTrashDestinationIsLoggedBeforeTheMove(t *testing.T) {
	f, rule := trashFixture(t)

	trash := f.env.TrashDir()
	envtest.Mkdir(t, trash)
	require.NoError(t, os.WriteFile(filepath.Join(trash, "report.pdf"), []byte("older"), 0o600))

	file := f.env.HomePath("work", "report.pdf")
	envtest.Write(t, file, 4096)

	log := &failingLog{failAfter: 1} // the start line is written, the outcome is not
	results := f.engine.execute(context.Background(),
		[]Item{f.itemFor(rule, file, core.DisposalTrash)}, nil, &removalLog{file: log, run: "test"})

	require.Equal(t, OutcomeTrashed, results[0].Outcome)
	require.NoFileExists(t, file)

	moved := results[0].TrashPath
	require.Equal(t, filepath.Join(trash, "report 15.04.05.pdf"), moved, "renamed because the name was taken")

	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	require.Len(t, lines, 1, "one start line: a name that is taken is not announced")

	var start LogRecord

	require.NoError(t, json.Unmarshal([]byte(lines[0]), &start))
	assert.Equal(t, EventStart, start.Event)
	assert.Equal(t, file, start.Path)
	assert.Equal(t, moved, start.TrashPath, "the exact path in the Trash, before the entry is there")
}

// A move that cannot be announced does not happen.
func TestNothingIsTrashedWithoutItsStartLine(t *testing.T) {
	f, rule := trashFixture(t)

	file := f.env.HomePath("work", "report.pdf")
	envtest.Write(t, file, 4096)

	results := f.engine.execute(context.Background(),
		[]Item{f.itemFor(rule, file, core.DisposalTrash)}, nil, &removalLog{file: &failingLog{}, run: "test"})

	require.ErrorIs(t, results[0].Err, ErrLog)
	assert.Equal(t, OutcomeFailed, results[0].Outcome)
	assert.FileExists(t, file)
	assert.NoFileExists(t, filepath.Join(f.env.TrashDir(), "report.pdf"))
}

// The identity in the log includes the creation time the engine itself
// uses to tell an entry from another one with the same inode number.
func TestLogIdentityIncludesTheCreationTime(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("stat reports a creation time only on macOS")
	}

	f, rule := trashFixture(t)

	file := f.env.HomePath("work", "report.pdf")
	envtest.Write(t, file, 4096)

	it := f.itemFor(rule, file, core.DisposalTrash)
	require.NotZero(t, it.Finding.Stamp.Born)

	results := f.run(it)
	require.NoError(t, results[0].Err)

	data, err := os.ReadFile(LogPath(f.env))
	require.NoError(t, err)

	for line := range strings.SplitSeq(strings.TrimSpace(string(data)), "\n") {
		var rec LogRecord

		require.NoError(t, json.Unmarshal([]byte(line), &rec))
		assert.Equal(t, it.Finding.Stamp.Born, rec.Born, rec.Event)
		assert.Equal(t, results[0].TrashPath, rec.TrashPath, rec.Event)
	}

	// What the log says is what is in the Trash.
	moved, err := Stamp(results[0].TrashPath)
	require.NoError(t, err)
	assert.Equal(t, it.Finding.Stamp.Born, moved.Born)
	assert.Equal(t, it.Finding.Stamp.Ino, moved.Ino)
}

func TestRefusedItemsAreLoggedWithoutAStart(t *testing.T) {
	f := newFixture(t)

	f.run(f.item(filepath.Join(f.outside, "precious.txt")))

	data, err := os.ReadFile(LogPath(f.env))
	require.NoError(t, err)
	assert.NotContains(t, string(data), `"event":"start"`, "nothing was started")
	assert.Contains(t, string(data), `"result":"refused"`)
}

// failingLog is a log file whose writes fail from a given one on, the
// way they do on a full disk.
type failingLog struct {
	bytes.Buffer

	writes    int
	failAfter int
}

var errDiskFull = errors.New("no space left on device")

func (l *failingLog) Write(p []byte) (int, error) {
	l.writes++
	if l.writes > l.failAfter {
		return 0, errDiskFull
	}

	return l.Buffer.Write(p)
}

func (l *failingLog) Sync() error  { return nil }
func (l *failingLog) Close() error { return nil }

// A removal log that cannot be written stops the run: nothing leaves
// the disk without a record.
func TestRunStopsWhenTheLogCannotBeWritten(t *testing.T) {
	f := newFixture(t)

	dirs := make([]string, 0, 3)
	items := make([]Item, 0, 3)

	for _, name := range []string{"a", "b", "c"} {
		dir := filepath.Join(f.root, name)
		envtest.Write(t, filepath.Join(dir, "x"), 4096)

		dirs = append(dirs, dir)
		items = append(items, f.item(dir))
	}

	t.Run("the line before an entry", func(t *testing.T) {
		// The first item gets both its lines; the start of the second fails.
		file := &failingLog{failAfter: 2}
		results := f.engine.execute(context.Background(), items, nil, &removalLog{file: file, run: "test"})

		assert.Equal(t, OutcomeRemoved, results[0].Outcome)
		assert.NoDirExists(t, dirs[0])

		require.ErrorIs(t, results[1].Err, ErrLog)
		assert.Equal(t, OutcomeFailed, results[1].Outcome)
		assert.DirExists(t, dirs[1], "an entry whose start cannot be recorded is not touched")

		require.ErrorIs(t, results[2].Err, ErrLog)
		assert.Equal(t, OutcomeCanceled, results[2].Outcome)
		assert.DirExists(t, dirs[2], "and the run stops there")

		assert.Equal(t, 2, strings.Count(file.String(), "\n"), "what was written is whole lines")
	})

	t.Run("the line after an entry", func(t *testing.T) {
		// The start of the next item is written, its outcome is not: the
		// entry is gone and the log at least says it was started.
		file := &failingLog{failAfter: 1}
		results := f.engine.execute(context.Background(), items[1:], nil, &removalLog{file: file, run: "test"})

		assert.Equal(t, OutcomeRemoved, results[0].Outcome)
		assert.NoDirExists(t, dirs[1])
		assert.Contains(t, file.String(), `"event":"start"`)
		assert.Contains(t, file.String(), dirs[1])

		require.ErrorIs(t, results[1].Err, ErrLog)
		assert.Equal(t, OutcomeCanceled, results[1].Outcome)
		assert.DirExists(t, dirs[2])
	})
}

// The permissions of a directory that was opened up to let its entries
// go are put back when the directory stays after all.
func TestPermissionsAreRestoredWhenADirectoryStays(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	f := newFixture(t)

	dir := filepath.Join(f.root, "mod")
	sub := filepath.Join(dir, "example@v1.0.0")

	envtest.Write(t, filepath.Join(sub, "a.go"), 10)
	envtest.Write(t, filepath.Join(sub, "Old.photoslibrary", "db"), 10) // stays: refused by name
	require.NoError(t, os.Chmod(sub, 0o555))

	t.Cleanup(func() { _ = os.Chmod(sub, 0o755) })

	results := f.run(f.item(dir))
	require.Equal(t, OutcomeFailed, results[0].Outcome)
	assert.NoFileExists(t, filepath.Join(sub, "a.go"), "what could go went")

	info, err := os.Stat(sub)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o555), info.Mode().Perm())
}

// An exclusion spelled in another Unicode normalization than the name
// on disk still protects it: macOS treats both as the same name, and
// the engine compares file identities.
func TestExclusionInAnotherNormalizationIsHonored(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the two spellings are one name only on a macOS volume")
	}

	e := envtest.New(t)
	root := e.HomePath("Library", "Caches")

	const (
		composed   = "Café"  // what a user types into the config
		decomposed = "Café" // what an application may have created
	)

	onDisk := filepath.Join(root, decomposed)
	envtest.Write(t, filepath.Join(onDisk, "keep.db"), 4096)

	engine := New(e, WithExclusions([]string{filepath.Join(root, composed)}))
	rule := core.Rule{ID: "c", Disposal: core.DisposalPermanent, Roots: []core.Root{{Path: root}}}

	stamp, err := Stamp(onDisk)
	require.NoError(t, err)

	results, err := engine.Execute(context.Background(), []Item{{Rule: rule, Finding: core.Finding{
		RuleID: "c", Path: onDisk, Disposal: core.DisposalPermanent, Stamp: stamp,
	}}}, nil)
	require.NoError(t, err)

	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	assert.FileExists(t, filepath.Join(onDisk, "keep.db"))
}

// An excluded file deep inside a finding keeps the whole finding,
// whichever way the finding is spelled.
func TestExcludedFileDeepInsideAFinding(t *testing.T) {
	e := envtest.New(t)
	root := e.HomePath("Library", "Caches")
	dir := filepath.Join(root, "com.example.app")
	keep := filepath.Join(dir, "a", "b", "keep.db")

	envtest.Write(t, keep, 4096)
	envtest.Write(t, filepath.Join(dir, "junk"), 4096)

	engine := New(e, WithExclusions([]string{keep}))
	rule := core.Rule{ID: "c", Disposal: core.DisposalPermanent, Roots: []core.Root{{Path: root}}}

	spellings := []string{dir}
	if runtime.GOOS == "darwin" {
		spellings = append(spellings, filepath.Join(root, "COM.EXAMPLE.APP")) // the same folder there
	}

	for _, path := range spellings {
		stamp, err := Stamp(path)
		require.NoError(t, err)

		results, err := engine.Execute(context.Background(), []Item{{Rule: rule, Finding: core.Finding{
			RuleID: "c", Path: path, Disposal: core.DisposalPermanent, Stamp: stamp,
		}}}, nil)
		require.NoError(t, err)

		assert.Equal(t, OutcomeRefused, results[0].Outcome, path)
		assert.FileExists(t, keep)
		assert.FileExists(t, filepath.Join(dir, "junk"))
	}
}

// An entry that became something else under the same name is refused.
func TestTypeChangesAreRefused(t *testing.T) {
	f := newFixture(t)

	t.Run("directory became a file", func(t *testing.T) {
		path := filepath.Join(f.root, "d2f")
		envtest.Write(t, filepath.Join(path, "x"), 10)

		it := f.item(path)

		require.NoError(t, os.RemoveAll(path))
		envtest.Write(t, path, 10)

		results := f.run(it)
		require.ErrorIs(t, results[0].Err, ErrChanged)
		assert.FileExists(t, path)
	})

	t.Run("file became a directory", func(t *testing.T) {
		path := filepath.Join(f.root, "f2d")
		envtest.Write(t, path, 10)

		it := f.item(path)

		require.NoError(t, os.Remove(path))
		envtest.Write(t, filepath.Join(path, "x"), 10)

		results := f.run(it)
		require.ErrorIs(t, results[0].Err, ErrChanged)
		assert.FileExists(t, filepath.Join(path, "x"))
	})

	t.Run("file rewritten by rename", func(t *testing.T) {
		path := filepath.Join(f.root, "atomic")
		envtest.Write(t, path, 10)

		it := f.item(path)

		envtest.Write(t, path+".tmp", 20)
		require.NoError(t, os.Rename(path+".tmp", path))

		results := f.run(it)
		require.ErrorIs(t, results[0].Err, ErrChanged)
		assert.FileExists(t, path)
	})
}

// A rule root that is a symbolic link into a folder of user files is
// refused, and the files stay.
func TestRootLinkedIntoUserDataIsRefused(t *testing.T) {
	e := envtest.New(t)
	docs := e.HomePath("Documents", "npm-backup")
	envtest.Write(t, filepath.Join(docs, "_cacache", "thesis.docx"), 4096)

	root := e.HomePath(".npm")
	envtest.Symlink(t, docs, root)

	rule := core.Rule{ID: "npm", Disposal: core.DisposalPermanent, Roots: []core.Root{{Path: root}}}
	path := filepath.Join(root, "_cacache")

	stamp, err := Stamp(path)
	require.NoError(t, err)

	results, err := New(e).Execute(context.Background(), []Item{{Rule: rule, Finding: core.Finding{
		RuleID: "npm", Path: path, Disposal: core.DisposalPermanent, Stamp: stamp,
	}}}, nil)
	require.NoError(t, err)

	assert.Equal(t, OutcomeRefused, results[0].Outcome)
	assert.FileExists(t, filepath.Join(docs, "_cacache", "thesis.docx"))
}

// Paths that only look like they are inside a root.
func TestLookAlikePathsAreRefused(t *testing.T) {
	f := newFixture(t)

	sibling := f.root + "-backup" // ~/Library/Caches-backup
	envtest.Write(t, filepath.Join(sibling, "x"), 10)
	envtest.Write(t, filepath.Join(f.root, "real", "x"), 10)

	// Another spelling of the root on a case-insensitive volume.
	upper := filepath.Join(filepath.Dir(f.root), "CACHES", "real")

	for _, path := range []string{
		filepath.Join(sibling, "x"),
		sibling,
		f.root + "/",
		f.root + "//real",
		f.root + "/./real",
		f.root + "/real/../../Caches-backup/x",
		upper,
		"Library/Caches/real",
		f.root + "/real\x00/x",
	} {
		it := f.item(path)

		results := f.run(it)
		assert.Equal(t, OutcomeRefused, results[0].Outcome, "%q: %v", path, results[0].Err)
	}

	assert.FileExists(t, filepath.Join(sibling, "x"))
	assert.FileExists(t, filepath.Join(f.root, "real", "x"))
}

// A root may narrow what goes below it to the entries its rule is
// about. The engine then refuses the rest, whatever a scan reports.
func TestOnlyDeclaredEntriesGoBelowARoot(t *testing.T) {
	f := newFixture(t)

	profile := f.env.HomePath("Library", "Application Support", "Browser")
	rule := core.Rule{ID: "history", Roots: []core.Root{{
		Path:    profile,
		Entries: []string{"*/History", "*/History-journal", "*/Sessions/*"},
	}}}

	for _, rel := range []string{
		"Default/History", "Default/History-journal", "Default/Sessions/Session_1",
		"Default/Login Data", "Default/Bookmarks", "Default/Sessions", "Default",
		"Default/Sessions/deep/er", "History",
	} {
		envtest.Write(t, filepath.Join(profile, filepath.FromSlash(rel), "x"), 10)
	}

	allowed := []string{"Default/History", "Default/History-journal", "Default/Sessions/Session_1"}
	refused := []string{
		"Default/Login Data", "Default/Bookmarks", "Default/Sessions", "Default",
		"Default/Sessions/deep/er", "History",
	}

	for _, rel := range refused {
		path := filepath.Join(profile, filepath.FromSlash(rel))

		results := f.run(f.itemFor(rule, path, core.DisposalPermanent))
		require.ErrorIs(t, results[0].Err, ErrNotDeclared, rel)
		assert.DirExists(t, path)
	}

	for _, rel := range allowed {
		path := filepath.Join(profile, filepath.FromSlash(rel))

		results := f.run(f.itemFor(rule, path, core.DisposalPermanent))
		require.NoError(t, results[0].Err, rel)
		assert.NoDirExists(t, path)
	}
}

func TestRootOutsideTheEnvironmentIsRefused(t *testing.T) {
	// A sandboxed engine does not act on a root outside its sandbox,
	// even one inside the temporary directory.
	f := newFixture(t)

	elsewhere, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	envtest.Write(t, filepath.Join(elsewhere, "cache", "x"), 10)

	rule := core.Rule{ID: "elsewhere", Roots: []core.Root{{Path: elsewhere}}}
	results := f.run(f.itemFor(rule, filepath.Join(elsewhere, "cache"), core.DisposalPermanent))

	require.ErrorIs(t, results[0].Err, ErrBadRoot)
	assert.DirExists(t, filepath.Join(elsewhere, "cache"))
}
