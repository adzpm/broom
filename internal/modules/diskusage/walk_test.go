package diskusage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/fsscan"
)

// clock is a fixed time for scans in tests.
func clock() time.Time { return envtest.Epoch }

// tree builds files of the given sizes below dir.
func tree(t *testing.T, dir string, files map[string]int) {
	t.Helper()

	for rel, size := range files {
		envtest.Write(t, filepath.Join(dir, filepath.FromSlash(rel)), size)
	}
}

func scan(t *testing.T, path string) *Result {
	t.Helper()

	res, err := Scan(context.Background(), path, nil, clock)
	require.NoError(t, err)

	return res
}

// child returns the subfolder of d with the given name.
func child(t *testing.T, d *Dir, name string) *Dir {
	t.Helper()

	for _, c := range d.Dirs {
		if c.Name == name {
			return c
		}
	}

	t.Fatalf("no folder %q in %q", name, d.Name)

	return nil
}

// file returns the file of d with the given name.
func file(t *testing.T, d *Dir, name string) *File {
	t.Helper()

	for i := range d.Files {
		if d.FileName(&d.Files[i]) == name {
			return &d.Files[i]
		}
	}

	t.Fatalf("no file %q in %q", name, d.Name)

	return nil
}

func homeFixture(t *testing.T) env.Env {
	t.Helper()

	e := envtest.New(t)
	tree(t, e.Home, map[string]int{
		"Library/Caches/com.example/blob": 300_000,
		"Library/Caches/com.example/more": 20_000,
		"Library/Logs/app.log":            8_000,
		"Documents/report.pdf":            150_000,
		"Movies/film.mov":                 900_000,
		".ssh/id_ed25519":                 100,
		"Projects/app/build/out.bin":      200_000,
		"Projects/logs/run.log":           8_000,
		"notes.txt":                       5_000,
	})

	return e
}

func TestScanAgreesWithFsscan(t *testing.T) {
	e := homeFixture(t)
	require.NoError(t, os.Link(e.HomePath("Movies", "film.mov"), e.HomePath("Documents", "film-link.mov")))
	envtest.Symlink(t, e.HomePath("Movies"), e.HomePath("Desktop", "movies-link"))

	res := scan(t, e.Home)

	usage, err := fsscan.Measure(context.Background(), e.Home, fsscan.NewLinks())
	require.NoError(t, err)

	assert.Equal(t, usage.Bytes, res.Root.Size, "allocated bytes, hard links once")
	assert.Equal(t, usage.Entries, res.Root.Items, "every entry, the root included")
	assert.Zero(t, res.Root.Unread)
	assert.Equal(t, e.Home, res.Path)

	// Each folder is the sum of what is inside it: itself, its files and
	// its folders.
	var check func(d *Dir)

	check = func(d *Dir) {
		var st unix.Stat_t

		require.NoError(t, unix.Lstat(d.Path(res.Path), &st))

		size, items := allocated(&st), 1+int64(len(d.Files))
		for i := range d.Files {
			size += counted(&d.Files[i])
		}

		for _, c := range d.Dirs {
			check(c)

			size += c.Size
			items += c.Items
		}

		assert.Equal(t, size, d.Size, d.Name)
		assert.Equal(t, items, d.Items, d.Name)
	}

	check(res.Root)
}

func TestScanCountsHardLinksOnce(t *testing.T) {
	e := envtest.New(t)
	tree(t, e.Home, map[string]int{"a/big": 1 << 20})
	envtest.Mkdir(t, e.HomePath("b"))
	require.NoError(t, os.Link(e.HomePath("a", "big"), e.HomePath("b", "big")))

	res := scan(t, e.Home)
	a, b := child(t, res.Root, "a"), child(t, res.Root, "b")

	shared := 0

	for _, f := range []*File{file(t, a, "big"), file(t, b, "big")} {
		assert.Positive(t, f.Size, "each name shows the size of the file")

		if f.Flags&fileShared != 0 {
			shared++
		}
	}

	assert.Equal(t, 1, shared, "one of the two names is counted")
	assert.InDelta(t, 1<<20, a.Size+b.Size, 64*1024, "the data is in the totals once")
}

func TestScanNeverFollowsLinks(t *testing.T) {
	e := envtest.New(t)
	tree(t, e.Root, map[string]int{"elsewhere/huge": 4 << 20})
	envtest.Symlink(t, e.SysPath("elsewhere"), e.HomePath("link"))

	res := scan(t, e.Home)

	link := file(t, res.Root, "link")
	assert.Equal(t, kindLink, link.Kind())
	assert.Less(t, res.Root.Size, int64(1<<20), "what the link points to is not counted")
	assert.Equal(t, "link, not followed", rowMark(Row{File: link}))

	_, err := Scan(context.Background(), e.HomePath("link"), nil, clock)
	require.ErrorIs(t, err, ErrNotAFolder, "a link as the place to measure is refused, not followed")
}

func TestScanMarksUnreadableFoldersAsUnknown(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not stop root")
	}

	e := homeFixture(t)
	locked := e.HomePath("Library", "Locked")
	tree(t, locked, map[string]int{"secret": 500_000})
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	res := scan(t, e.Home)
	library := child(t, res.Root, "Library")
	d := child(t, library, "Locked")

	assert.NotZero(t, d.Flags&flagDenied)
	assert.True(t, d.Unknown())
	assert.Equal(t, "unknown", rowSize(Row{Dir: d, Size: d.Size}), "unknown, not zero")
	assert.Equal(t, "no access", rowMark(Row{Dir: d}))
	assert.Equal(t, int64(1), library.Unread, "the folders above know their size is a lower bound")
	assert.Equal(t, int64(1), res.Root.Unread)
	assert.Equal(t, "≥ "+sizeOf(library), rowSize(Row{Dir: library, Size: library.Size}))
	assert.Equal(t, "partly readable", rowMark(Row{Dir: library}))
}

func TestScanStopsWhenCanceled(t *testing.T) {
	e := homeFixture(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := Scan(ctx, e.Home, nil, clock)
	require.ErrorIs(t, err, context.Canceled)
}

func TestScanDoesNotEnterOtherFilesystems(t *testing.T) {
	e := homeFixture(t)

	// Pretend the place is on a filesystem none of its folders is on:
	// every subfolder is then a mount point.
	res := &Result{Root: &Dir{Name: e.Home}, Path: e.Home, links: newLinks(), dev: devices{^uint64(0)}}
	require.NoError(t, res.walk(context.Background(), res.Root, e.Home, nil))

	library := child(t, res.Root, "Library")
	assert.NotZero(t, library.Flags&flagMount)
	assert.Empty(t, library.Dirs, "not entered")
	assert.Zero(t, library.Size, "not counted")
	assert.Equal(t, notCounted, rowSize(Row{Dir: library}))
	assert.Equal(t, "other volume", rowMark(Row{Dir: library}))
}

func TestScanCountsFirmlinkedFoldersOnce(t *testing.T) {
	e := envtest.New(t)
	tree(t, e.Root, map[string]int{
		"usr/share/firmlinks":                         0,
		"System/Volumes/Data/Users/test/copy":         2 << 20,
		"System/Volumes/Data/.Spotlight-V100/store":   100_000,
		"Applications/Tool.app/Contents/MacOS/binary": 50_000,
	})
	require.NoError(t, os.WriteFile(e.SysPath("usr", "share", "firmlinks"),
		[]byte("/Users\tUsers\n/Applications\tApplications\nbroken line\n"), 0o600))

	res := scan(t, e.Root)

	data := child(t, child(t, child(t, res.Root, "System"), "Volumes"), "Data")
	users := child(t, data, "Users")

	assert.NotZero(t, users.Flags&flagAlias, "shown at the top, counted there")
	assert.Equal(t, e.SysPath("Users"), users.Note())
	assert.Zero(t, users.Size)
	assert.Equal(t, "counted at "+e.SysPath("Users"), rowMark(Row{Dir: users}))
	assert.Zero(t, child(t, data, ".Spotlight-V100").Flags, "what has no firmlink is counted on the data volume")
	assert.Less(t, res.Root.Size, int64(2<<20), "the folder behind the firmlink is not counted twice")
}

func TestMeasureAgainReplacesTheFolder(t *testing.T) {
	e := homeFixture(t)
	res := scan(t, e.Home)
	before := res.Root.Size
	caches := child(t, child(t, res.Root, "Library"), "Caches")

	envtest.Write(t, e.HomePath("Library", "Caches", "new.bin"), 1<<20)

	later := envtest.Epoch.Add(time.Hour)
	fresh, err := res.Measure(context.Background(), caches, nil, func() time.Time { return later })
	require.NoError(t, err)

	assert.Equal(t, before, res.Root.Size, "the tree is not touched until Replace")

	res.Replace(caches, fresh)

	assert.Same(t, fresh, child(t, child(t, res.Root, "Library"), "Caches"))
	assert.Greater(t, res.Root.Size, before+int64(1<<20)-1, "the folders above follow")
	assert.Equal(t, later, res.MeasuredAt(fresh))
	assert.Equal(t, later, res.MeasuredAt(fresh.Dirs[0]))
	assert.Equal(t, envtest.Epoch, res.MeasuredAt(res.Root), "the rest keeps the time of the scan")

	again, err := res.Measure(context.Background(), res.Root, nil, func() time.Time { return later })
	require.NoError(t, err)
	res.Replace(res.Root, again)
	assert.Same(t, again, res.Root)
	assert.Equal(t, later, res.Finished)
}

func TestMeasureAgainCountsHardLinksOnce(t *testing.T) {
	e := envtest.New(t)
	tree(t, e.Home, map[string]int{"in/a": 1 << 20, "out/x": 1 << 20})
	require.NoError(t, os.Link(e.HomePath("in", "a"), e.HomePath("in", "b")))
	require.NoError(t, os.Link(e.HomePath("out", "x"), e.HomePath("in", "y")))

	res := scan(t, e.Home)
	before := res.Root.Size

	for _, name := range []string{"in", "out"} {
		d := child(t, res.Root, name)

		fresh, err := res.Measure(context.Background(), d, nil, clock)
		require.NoError(t, err)
		res.Replace(d, fresh)

		assert.Equal(t, before, res.Root.Size, "measuring %s again counts each file once", name)
	}
}

func TestMovedEntriesFollowIntoTheTrash(t *testing.T) {
	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())

	res := scan(t, e.Home)
	before := res.Root.Size
	library := child(t, res.Root, "Library")
	caches := child(t, library, "Caches")
	trash := child(t, res.Root, ".Trash")

	assert.True(t, res.Moved(library, Row{Dir: caches}, filepath.Join(e.TrashDir(), "Caches 1")))
	assert.Equal(t, before, res.Root.Size, "what is in the Trash still takes space")
	assert.Equal(t, caches.Size, trash.Size-sizeOfEmpty(t, e.TrashDir()))
	assert.Equal(t, "Caches 1", child(t, trash, "Caches 1").Name)
	assert.Same(t, trash, caches.Parent)

	notes := file(t, res.Root, "notes.txt")
	size := notes.Size

	assert.False(t, res.Moved(res.Root, Row{File: notes}, "/Volumes/Other/.Trashes/501/notes.txt"))
	assert.Equal(t, before-size, res.Root.Size, "gone from the measured place")

	movies := child(t, res.Root, "Movies")
	res.Forget(res.Root, Row{Dir: movies})
	assert.Equal(t, before-size-movies.Size, res.Root.Size)
}

func sizeOfEmpty(t *testing.T, dir string) int64 {
	t.Helper()

	usage, err := fsscan.Measure(context.Background(), dir, nil)
	require.NoError(t, err)

	return usage.Bytes
}

func TestProgressFollowsTheScan(t *testing.T) {
	e := homeFixture(t)
	p := &Progress{}

	res, err := Scan(context.Background(), e.Home, p, clock)
	require.NoError(t, err)

	assert.Equal(t, res.Root.Items, p.Entries())
	assert.Equal(t, res.Root.Size, p.Bytes())
	assert.NotEmpty(t, p.Current())
}

func TestRowsAreSorted(t *testing.T) {
	d := &Dir{Dirs: []*Dir{{Name: "b", Size: 10, Items: 50}, {Name: "A", Size: 30, Items: 2}}}
	d.addFile("c", File{Size: 20})
	d.addFile("a", File{Size: 10})

	names := func(o order) []string {
		list := rows(d, o)
		out := make([]string, 0, len(list))

		for _, r := range list {
			out = append(out, r.Name)
		}

		return out
	}

	assert.Equal(t, []string{"A", "c", "a", "b"}, names(bySize), "largest first, then by name")
	assert.Equal(t, []string{"A", "a", "b", "c"}, names(byName), "case does not matter, then it does")
	assert.Equal(t, []string{"b", "A", "c", "a"}, names(byCount))
	assert.Equal(t, "size", bySize.String())
	assert.Equal(t, "name", byName.String())
	assert.Equal(t, "items", byCount.String())
}

func TestFolderPaths(t *testing.T) {
	root := &Dir{Name: "/x"}
	a := &Dir{Name: "a", Parent: root}
	b := &Dir{Name: "b", Parent: a}

	assert.Equal(t, "/x/a/b", b.Path("/x"))
	assert.Equal(t, "/x", root.Path("/x"))
	assert.True(t, a.Contains(b))
	assert.True(t, b.Contains(b))
	assert.False(t, b.Contains(a))
}

func sizeOf(d *Dir) string { return core.FormatBytes(d.Size) }
