package dupes

import (
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// size is the length of the fixture files: long enough to be sampled,
// with content between the samples.
const size = 200 << 10

// blob returns n bytes that depend on the seed alone.
func blob(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, seed))
	b := make([]byte, n)

	for i := range b {
		b[i] = byte(r.UintN(256))
	}

	return b
}

// put writes a file with the given content, and its folders.
func put(t *testing.T, path string, content []byte) string {
	t.Helper()

	envtest.Mkdir(t, filepath.Dir(path))
	require.NoError(t, os.WriteFile(path, content, 0o644))

	return path
}

// age sets the creation and modification time of a file to so many
// days before the test clock. On macOS an earlier modification time
// moves the creation time back with it.
func age(t *testing.T, path string, days int) {
	t.Helper()

	at := envtest.Epoch.AddDate(0, 0, -days)
	require.NoError(t, os.Chtimes(path, at, at))
}

// find runs a search of the home directory with every size compared.
func find(t *testing.T, e env.Env, cfg config.Config) *Result {
	t.Helper()

	return findIn(t, e, cfg, Options{Folders: []string{e.Home}, MinSize: 1})
}

func findIn(t *testing.T, e env.Env, cfg config.Config, opts Options) *Result {
	t.Helper()

	res, err := search(context.Background(), e, cfg, opts, func(Progress) {})
	require.NoError(t, err)

	return res
}

// paths lists the copies of a group.
func paths(g *Group) []string {
	out := make([]string, 0, len(g.Copies))
	for _, c := range g.Copies {
		out = append(out, c.Path)
	}

	return out
}

func TestSearchFindsIdenticalFiles(t *testing.T) {
	e := envtest.New(t)
	movie, photo := blob(1, size), blob(2, size/2)

	a := put(t, e.HomePath("Movies", "trip.mov"), movie)
	b := put(t, e.HomePath("Downloads", "trip (1).mov"), movie)
	c := put(t, e.HomePath("Desktop", "old", "trip copy.mov"), movie)
	p := put(t, e.HomePath("Pictures", "cat.jpg"), photo)
	q := put(t, e.HomePath("Documents", "cat.jpg"), photo)

	// Same length, other content; and a file with no twin at all.
	put(t, e.HomePath("Movies", "other.mov"), blob(3, size))
	put(t, e.HomePath("Documents", "thesis.docx"), blob(4, 12345))

	res := find(t, e, config.Config{})

	require.Len(t, res.Groups, 2)

	// The group that frees the most comes first.
	assert.Equal(t, []string{c, b, a}, paths(res.Groups[0]))
	assert.Equal(t, int64(size), res.Groups[0].Size)
	assert.Equal(t, []string{q, p}, paths(res.Groups[1]))

	extras, frees := res.Totals()
	assert.Equal(t, 3, extras)
	assert.Positive(t, frees)

	assert.Equal(t, int64(7), res.Stats.Files)
	assert.Equal(t, int64(7), res.Stats.Compared)
	assert.Equal(t, int64(6), res.Stats.Sampled, "the six files that share a length")
	assert.Equal(t, int64(5), res.Stats.Read, "the file with another sample is not read whole")
	assert.Equal(t, int64(3*size+2*size/2), res.Stats.ReadBytes)

	// The identity of each copy is what the engine would take.
	for _, g := range res.Groups {
		for _, c := range g.Copies {
			stamp, err := safedelete.Stamp(c.Path)
			require.NoError(t, err)
			assert.Equal(t, stamp, c.Stamp)
			assert.Equal(t, uint64(1), c.Links)
		}
	}
}

// The full hash is what a group rests on, so it has to cover every
// byte: files that differ in a single one, wherever it is, are not
// duplicates. The offsets are the edges of the three samples and the
// stretches between them, which only the full read sees.
func TestOneDifferentByteAnywhereIsNotADuplicate(t *testing.T) {
	original := blob(7, size)

	offsets := []int{
		0, 1, sampleBlock - 1, sampleBlock, sampleBlock + 1,
		(size-sampleBlock)/2 - 1, size / 2, (size+sampleBlock)/2 + 1,
		size - sampleBlock - 1, size - sampleBlock, size - 2, size - 1,
	}

	for _, offset := range offsets {
		e := envtest.New(t)

		changed := append([]byte{}, original...)
		changed[offset] ^= 0x01

		put(t, e.HomePath("a.bin"), original)
		put(t, e.HomePath("b.bin"), changed)

		res := find(t, e, config.Config{})
		assert.Empty(t, res.Groups, "one bit at offset %d", offset)
	}

	// And the very same content, to show the fixture can match.
	e := envtest.New(t)
	put(t, e.HomePath("a.bin"), original)
	put(t, e.HomePath("b.bin"), append([]byte{}, original...))

	assert.Len(t, find(t, e, config.Config{}).Groups, 1)
}

func TestShortFilesAreComparedWhole(t *testing.T) {
	e := envtest.New(t)

	for _, n := range []int{1, 100, sampleBlock, sampleBlocks * sampleBlock} {
		content := blob(uint64(n), n)
		other := append([]byte{}, content...)
		other[n-1] ^= 0xff

		dir := e.HomePath("short", time.Duration(n).String())
		put(t, filepath.Join(dir, "a"), content)
		put(t, filepath.Join(dir, "b"), content)
		put(t, filepath.Join(dir, "c"), other)
	}

	res := find(t, e, config.Config{})

	require.Len(t, res.Groups, 4)

	for _, g := range res.Groups {
		assert.Len(t, g.Copies, 2)
	}

	assert.Zero(t, res.Stats.Sampled)
}

func TestEmptyFilesAreNeverDuplicates(t *testing.T) {
	e := envtest.New(t)

	put(t, e.HomePath("a"), nil)
	put(t, e.HomePath("b"), nil)

	res := findIn(t, e, config.Config{}, Options{Folders: []string{e.Home}, MinSize: 0})
	assert.Empty(t, res.Groups)
}

func TestMinimumSize(t *testing.T) {
	e := envtest.New(t)
	small, large := blob(1, 4096), blob(2, size)

	put(t, e.HomePath("a", "small"), small)
	put(t, e.HomePath("b", "small"), small)
	put(t, e.HomePath("a", "large"), large)
	put(t, e.HomePath("b", "large"), large)

	res := findIn(t, e, config.Config{}, Options{Folders: []string{e.Home}, MinSize: 100_000})
	require.Len(t, res.Groups, 1)
	assert.Equal(t, int64(size), res.Groups[0].Size)
	assert.Equal(t, int64(4), res.Stats.Files)
	assert.Equal(t, int64(2), res.Stats.Compared)

	res = findIn(t, e, config.Config{}, Options{Folders: []string{e.Home}, MinSize: 4096})
	assert.Len(t, res.Groups, 2)

	// The default is 1 MB, and the configuration changes it.
	assert.Equal(t, DefaultMinSize, DefaultOptions(e, config.Config{}).MinSize)
	assert.Equal(t, []string{e.Home}, DefaultOptions(e, config.Config{}).Folders)

	cfg := config.Config{Duplicates: config.Duplicates{Folders: []string{e.HomePath("a")}, MinSize: 10}}
	assert.Equal(t, Options{Folders: []string{e.HomePath("a")}, MinSize: 10}, DefaultOptions(e, cfg))
}

func TestHardLinksAreNotDuplicates(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	a := put(t, e.HomePath("a", "file"), content)
	link := e.HomePath("b", "link")

	envtest.Mkdir(t, filepath.Dir(link))
	require.NoError(t, os.Link(a, link))

	// Two names of one file: removing one frees nothing.
	res := find(t, e, config.Config{})
	assert.Empty(t, res.Groups)
	assert.Equal(t, int64(1), res.Stats.HardLinks)

	// A real copy makes a group of two files, not of three names.
	c := put(t, e.HomePath("c", "copy"), content)

	res = find(t, e, config.Config{})
	require.Len(t, res.Groups, 1)

	g := res.Groups[0]
	require.Equal(t, []string{a, c}, paths(g))
	assert.Equal(t, []string{link}, g.Copies[0].Others)
	assert.Equal(t, uint64(2), g.Copies[0].Links)
	assert.Zero(t, g.Copies[0].Frees(), "its other name keeps the blocks")
	assert.Positive(t, g.Copies[1].Frees())

	// The name of a file with other names is never suggested.
	g.Keep = 1

	assert.Empty(t, suggested(res.Groups))

	g.Keep = 0

	require.Len(t, suggested(res.Groups), 1)
	assert.Equal(t, c, suggested(res.Groups)[0].extra.Path)
}

func TestSymbolicLinksAreNotFollowed(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	a := put(t, e.HomePath("real", "file"), content)

	// A link to the file, a link to its folder, and a copy that is
	// reached only through a link out of the home directory.
	envtest.Symlink(t, a, e.HomePath("links", "to-file"))
	envtest.Symlink(t, e.HomePath("real"), e.HomePath("links", "to-folder"))

	outside := filepath.Join(e.Root, "outside")
	put(t, filepath.Join(outside, "file"), content)
	envtest.Symlink(t, outside, e.HomePath("links", "to-outside"))

	res := find(t, e, config.Config{})
	assert.Empty(t, res.Groups)
	assert.Equal(t, int64(3), res.Stats.Symlinks)
	assert.Equal(t, int64(1), res.Stats.Files)
}

func TestWhatASearchLeavesOut(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	kept := put(t, e.HomePath("Documents", "report.pdf"), content)
	twin := put(t, e.HomePath("Documents", "archive", "report.pdf"), content)

	skipped := map[string]string{
		"Library/Application Support/App/report.pdf":      SkipLibrary,
		".Trash/report.pdf":                               SkipTrash,
		"Applications/Tool.app/Contents/Resources/r.pdf":  SkipPackage,
		"Pictures/Photos Library.photoslibrary/originals": SkipPackage,
		"Code/App/App.xcodeproj/project.pbxproj":          SkipPackage,
		"Documents/Notes.rtfd/TXT.rtf":                    SkipPackage,
		"Code/App/.git/objects/pack/pack-1.pack":          SkipRepo,
		"Code/old/CVS/Root":                               SkipVCS,
		"Code/App/node_modules/lib/index.js":              SkipProject,
		"Code/py/venv/lib/libpython.dylib":                SkipProject,
		"go/pkg/mod/example.com/lib@v1/lib.a":             SkipTools,
		".cache/tool/blob":                                SkipHidden,
		"Documents/.hidden/report.pdf":                    SkipHidden,
		"Dropbox/report.pdf":                              SkipCloud,
		"OneDrive - Example/report.pdf":                   SkipCloud,
		"Library/Mobile Documents/com~apple~CloudDocs/r":  SkipLibrary,
		"excluded/report.pdf":                             SkipExcluded,
		".ssh/id_backup":                                  SkipProtected,
	}

	for rel := range skipped {
		put(t, e.HomePath(filepath.FromSlash(rel)), content)
	}

	// A single file may be excluded as well as a folder.
	single := put(t, e.HomePath("Documents", "leave-me.pdf"), content)

	cfg := config.Config{Exclude: []string{e.HomePath("excluded"), single}}
	res := find(t, e, cfg)

	require.Len(t, res.Groups, 1)
	assert.ElementsMatch(t, []string{kept, twin}, paths(res.Groups[0]))

	for rel, reason := range skipped {
		assert.Positive(t, res.Stats.Skipped[reason], "%s is left out as %s", rel, reason)
	}

	// A folder named like a package is one; a file is just a file.
	put(t, e.HomePath("Documents", "slides.key"), content)

	res = find(t, e, cfg)
	require.Len(t, res.Groups, 1)
	assert.Len(t, res.Groups[0].Copies, 3)
}

func TestChosenFolders(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	put(t, e.HomePath("Pictures", "a.jpg"), content)
	put(t, e.HomePath("Pictures", "2024", "a.jpg"), content)
	put(t, e.HomePath("Documents", "a.jpg"), content)
	put(t, e.HomePath(".config", "tool", "x"), content)
	put(t, e.HomePath(".config", "tool", "y"), content)
	put(t, e.HomePath(".ssh", "key"), content)
	put(t, e.HomePath("Applications", "Tool.app", "Contents", "a"), content)
	put(t, e.HomePath("file"), content)
	envtest.Symlink(t, e.HomePath("Pictures"), e.HomePath("link-to-pictures"))

	outside := filepath.Join(filepath.Dir(e.Root), "elsewhere")

	res := findIn(t, e, config.Config{}, Options{MinSize: 1, Folders: []string{
		e.HomePath("Pictures"),
		e.HomePath("Pictures", "2024"),                     // inside another chosen folder
		e.HomePath("link-to-pictures"),                     // the same folder by another name
		e.HomePath(".config", "tool"),                      // hidden, but chosen
		e.HomePath("nope"),                                 // not there
		e.HomePath("file"),                                 // not a folder
		e.HomePath(".ssh"),                                 // nothing may touch it
		e.HomePath("Applications", "Tool.app", "Contents"), // inside a bundle
		"relative/path",
		outside,
	}})

	assert.Equal(t, []string{
		e.HomePath(".config", "tool"), e.HomePath("Pictures"), e.HomePath("Pictures", "2024"),
	}, res.Options.Folders)

	require.Len(t, res.Groups, 1, "Documents was not chosen, so its copy is not seen")
	assert.Len(t, res.Groups[0].Copies, 4)

	why := make(map[string]string)
	for _, u := range res.Unsearched {
		why[u.Path] = u.Why
	}

	assert.Equal(t, map[string]string{
		e.HomePath("nope"): whyMissing,
		e.HomePath("file"): whyNotFolder,
		e.HomePath(".ssh"): "protected: holds keys or credentials",
		e.HomePath("Applications", "Tool.app", "Contents"): whyPackage,
		"relative/path": whyRelative,
		outside:         whyMissing,
	}, why)
}

// A folder chosen inside another is searched even where the search
// of the outer one does not go, and nothing is seen twice.
func TestAChosenFolderInsideAnotherIsSearchedOnce(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	a := put(t, e.HomePath("Documents", "manual.pdf"), content)
	b := put(t, e.HomePath("Library", "Application Support", "App", "manual.pdf"), content)
	c := put(t, e.HomePath("Documents", "work", "manual.pdf"), content)

	put(t, e.HomePath("Library", "Caches", "App", "manual.pdf"), content)

	// The home directory alone leaves ~/Library out.
	res := find(t, e, config.Config{})
	require.Len(t, res.Groups, 1)
	assert.Equal(t, []string{a, c}, paths(res.Groups[0]))

	res = findIn(t, e, config.Config{}, Options{MinSize: 1, Folders: []string{
		e.Home, e.HomePath("Library", "Application Support"), e.HomePath("Documents", "work"),
	}})

	require.Len(t, res.Groups, 1)
	assert.Equal(t, []string{a, c, b}, paths(res.Groups[0]))
	assert.Equal(t, int64(3), res.Stats.Files, "each file is seen once, and the caches are not searched")
	assert.Zero(t, res.Stats.HardLinks, "no file was listed under the same name twice")
}

func TestFolderOutsideTheSandboxIsNotSearched(t *testing.T) {
	e := envtest.New(t)

	outside := t.TempDir()
	put(t, filepath.Join(outside, "a"), blob(1, size))
	put(t, filepath.Join(outside, "b"), blob(1, size))

	res := findIn(t, e, config.Config{}, Options{MinSize: 1, Folders: []string{outside}})

	assert.Empty(t, res.Groups)
	require.Len(t, res.Unsearched, 1)
	assert.Equal(t, whyOutside, res.Unsearched[0].Why)
}

func TestFoldersWithoutAccessAreReported(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}

	e := envtest.New(t)
	content := blob(1, size)

	put(t, e.HomePath("a", "file"), content)
	put(t, e.HomePath("b", "file"), content)
	put(t, e.HomePath("Documents", "private", "file"), content)

	locked := e.HomePath("Documents", "private")
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	// A file that cannot be read is counted, and is no one's duplicate.
	unreadable := put(t, e.HomePath("c", "file"), content)
	require.NoError(t, os.Chmod(unreadable, 0o000))

	res := find(t, e, config.Config{})

	require.Len(t, res.Groups, 1)
	assert.Len(t, res.Groups[0].Copies, 2)
	assert.Equal(t, []string{locked}, res.Denied)
	assert.Equal(t, int64(1), res.Stats.Unreadable)
}

func TestSearchStopsWhenCanceled(t *testing.T) {
	e := envtest.New(t)

	for i := range 20 {
		put(t, e.HomePath("a", time.Duration(i).String()), blob(1, size))
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := search(ctx, e, config.Config{}, Options{Folders: []string{e.Home}, MinSize: 1}, func(Progress) {})
	require.ErrorIs(t, err, context.Canceled)

	// Canceled in the middle of reading: the search ends, with no result.
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()

	_, err = search(ctx, e, config.Config{}, Options{Folders: []string{e.Home}, MinSize: 1}, func(p Progress) {
		if p.Phase == PhaseRead {
			cancel()
		}
	})
	require.ErrorIs(t, err, context.Canceled)
}

func TestSearchReportsProgress(t *testing.T) {
	e := envtest.New(t)

	for i := range 6 {
		put(t, e.HomePath("a", time.Duration(i).String()), blob(1, size))
	}

	var last [3]Progress

	// Reports come from several goroutines, one at a time per phase is
	// not promised; the counters only ever describe work that was done.
	done := make(chan Progress, 4096)

	_, err := search(context.Background(), e, config.Config{}, Options{Folders: []string{e.Home}, MinSize: 1},
		func(p Progress) { done <- p })
	require.NoError(t, err)

	close(done)

	for p := range done {
		if p.Done >= last[p.Phase].Done {
			last[p.Phase] = p
		}
	}

	assert.Equal(t, int64(6), last[PhaseSample].Total)
	assert.Equal(t, int64(6), last[PhaseSample].Done)
	assert.Equal(t, int64(6), last[PhaseRead].Done)
	assert.Equal(t, int64(6*size), last[PhaseRead].BytesTotal)
	assert.Equal(t, int64(6*size), last[PhaseRead].Bytes)
}

func TestWhichCopyStays(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	old := put(t, e.HomePath("Archive", "deep", "down", "photo.jpg"), content)
	mid := put(t, e.HomePath("Pictures", "photo.jpg"), content)
	young := put(t, e.HomePath("Downloads", "photo (1).jpg"), content)

	age(t, old, 300)
	age(t, mid, 200)
	age(t, young, 1)

	res := find(t, e, config.Config{})
	require.Len(t, res.Groups, 1)

	g := res.Groups[0]

	assert.Equal(t, old, g.Keeper().Path, "the oldest copy stays by default")
	assert.Equal(t, old, g.Copies[g.Oldest()].Path)
	assert.Equal(t, young, g.Copies[g.Newest()].Path)
	assert.Equal(t, "photo.jpg", g.Label())

	i, ok := g.In(e.HomePath("Pictures"))
	require.True(t, ok)
	assert.Equal(t, mid, g.Copies[i].Path)

	_, ok = g.In(e.HomePath("Pict"))
	assert.False(t, ok, "a folder is matched whole, not as a prefix of a name")

	_, ok = g.In(e.HomePath("Music"))
	assert.False(t, ok)
}

func TestOfTheSameAgeTheCopyNearestToTheTopStays(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	deep := put(t, e.HomePath("Archive", "deep", "down", "photo.jpg"), content)
	top := put(t, e.HomePath("Pictures", "photo.jpg"), content)
	side := put(t, e.HomePath("Zebra", "photo.jpg"), content)

	for _, path := range []string{deep, top, side} {
		age(t, path, 200)
	}

	res := find(t, e, config.Config{})
	require.Len(t, res.Groups, 1)
	assert.Equal(t, top, res.Groups[0].Keeper().Path, "and of two as near, the first by path")
}

func TestAGroupIsNamedAfterWhatMostCopiesAreCalled(t *testing.T) {
	g := &Group{Copies: []*Copy{{Path: "/a/x copy.mov"}, {Path: "/b/x (1).mov"}, {Path: "/c/x.mov"}}, Keep: 2}

	// Every copy has a name of its own: the one that stays names the group.
	assert.Equal(t, "x.mov", g.Label())

	g.Keep = 0
	assert.Equal(t, "x copy.mov", g.Label())

	g.Copies = append(g.Copies, &Copy{Path: "/d/x (1).mov"})
	assert.Equal(t, "x (1).mov", g.Label())
}

// From the integration review of main: what is not the user's own
// file is told by internal/userfiles, as in the large-files module.
// A sync folder is left out wherever it is, by its name, by the name
// a client gives it per account, and by its mark when it was renamed;
// so is what an application keeps in ~/Documents. Adding such a folder
// answers for it. An environment and the dependencies of a project
// are never searched, and program code is never compared.
func TestWhatIsNotTheUsersIsLeftOut(t *testing.T) {
	e := envtest.New(t)

	next := uint64(0)

	// pair puts the same content at two places; every pair has its own.
	pair := func(a, b []string) {
		next++

		content := blob(next, size)

		put(t, e.HomePath(a...), content)
		put(t, e.HomePath(b...), content)
	}

	mark := func(rel ...string) { put(t, e.HomePath(rel...), nil) }

	pair([]string{"Movies", "holiday.mov"}, []string{"Documents", "Dropbox", "holiday.mov"})
	pair([]string{"Pictures", "scan.tiff"}, []string{"Dropbox (Work)", "scan.tiff"})
	pair([]string{"Movies", "plan.mov"}, []string{"Documents", "Team share", "plan.mov"})
	mark("Documents", "Team share", ".dropbox")
	pair([]string{"Music", "loop.wav"}, []string{"Documents", "Image-Line", "Samples", "loop.wav"})

	pair([]string{"miniconda3", "envs", "a", "lib", "blob.bin"}, []string{"miniconda3", "envs", "b", "lib", "blob.bin"})
	mark("miniconda3", "envs", "a", "conda-meta", "history")
	mark("miniconda3", "envs", "b", "conda-meta", "history")
	pair([]string{"Code", "one", "env", "lib", "x.bin"}, []string{"Code", "two", "env", "lib", "x.bin"})
	mark("Code", "one", "env", "pyvenv.cfg")
	mark("Code", "two", "env", "pyvenv.cfg")
	pair([]string{"Code", "api", "vendor", "lib.bin"}, []string{"Code", "web", "vendor", "lib.bin"})

	pair([]string{"Downloads", "libtorch_cpu.dylib"}, []string{"Desktop", "libtorch_cpu.dylib"})
	pair([]string{"Downloads", "engine.dll"}, []string{"Desktop", "engine.dll"})
	pair([]string{"Downloads", "libz.so.1"}, []string{"Desktop", "libz.so.1"})

	res := find(t, e, config.Config{})
	assert.Empty(t, res.Groups, "nothing of it is a duplicate to remove")

	assert.Equal(t, int64(3), res.Stats.Skipped[SkipCloud], "two by name, one by its mark")
	assert.Equal(t, int64(1), res.Stats.Skipped[SkipAppFolder])
	assert.Equal(t, int64(6), res.Stats.Skipped[SkipProject], "two conda environments, two of Python, two vendor folders")
	assert.Equal(t, int64(6), res.Stats.Code, "program code is seen and not compared")

	// A sync folder, and what an application keeps in Documents, are
	// searched when they are added: the user answers for them.
	res = findIn(t, e, config.Config{}, Options{MinSize: 1, Folders: []string{
		e.HomePath("Movies"), e.HomePath("Music"),
		e.HomePath("Documents", "Dropbox"), e.HomePath("Documents", "Team share"),
		e.HomePath("Documents", "Image-Line"),
	}})
	assert.Empty(t, res.Unsearched)
	assert.Len(t, res.Groups, 3, "the film, the plan and the loop")

	// An environment and dependencies are not, added or not; neither is
	// a folder inside one.
	res = findIn(t, e, config.Config{}, Options{MinSize: 1, Folders: []string{
		e.HomePath("miniconda3", "envs", "a"), e.HomePath("miniconda3", "envs", "b", "lib"),
		e.HomePath("Code", "one", "env"), e.HomePath("Code", "api", "vendor"),
	}})
	assert.Empty(t, res.Groups)

	why := make(map[string]string)
	for _, u := range res.Unsearched {
		why[u.Path] = u.Why
	}

	assert.Equal(t, map[string]string{
		e.HomePath("miniconda3", "envs", "a"):        whyProject,
		e.HomePath("miniconda3", "envs", "b", "lib"): whyProject,
		e.HomePath("Code", "one", "env"):             whyProject,
		e.HomePath("Code", "api", "vendor"):          whyProject,
	}, why)
}
