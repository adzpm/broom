package bench

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// smallPool: a pool of 1 MB for the test, enough for its small files.
func smallPool(t *testing.T) {
	t.Helper()

	saved := poolSize
	poolSize = 1 << 20

	t.Cleanup(func() { poolSize = saved })
}

// Every path of the table is written once: the generator refuses to add
// to what is there, and two items in one place would be one.
func TestTableHasNoPathTwice(t *testing.T) {
	seen := map[string]bool{}

	for _, s := range table() {
		p := expand(s.path, "/h", "/a")
		assert.False(t, seen[p], "twice in the table: %s", p)
		seen[p] = true
	}
}

// The names of the files are the same for the same seed.
func TestShapesAreDeterministic(t *testing.T) {
	for _, s := range table() {
		if s.shape == nil {
			continue
		}

		n := max(s.files-len(s.fixed), 0)
		a := s.shape(rand.New(rand.NewPCG(7, 1)), n)
		b := s.shape(rand.New(rand.NewPCG(7, 1)), n)
		assert.Equal(t, a, b, s.kind)

		unique := map[string]bool{}
		for _, n := range a {
			unique[n] = true
		}

		assert.Len(t, unique, len(a), "%s names a file twice", s.kind)
	}
}

// A small home: what the manifest says is on disk, copies are equal to
// their original, and other files of one size differ.
func TestWriteHomeSmall(t *testing.T) {
	smallPool(t)

	root := t.TempDir()
	home, apps := filepath.Join(root, "home"), filepath.Join(root, "Applications")
	require.NoError(t, os.MkdirAll(home, 0o755))
	require.NoError(t, os.MkdirAll(apps, 0o755))

	m, err := writeHome(home, apps, DefaultSeed, 0.0005, 0.002, time.Date(2027, 1, 12, 9, 0, 0, 0, time.UTC), false)
	require.NoError(t, err)

	var files int

	err = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files++
		}

		return err
	})
	require.NoError(t, err)
	assert.Equal(t, m.Files, files)

	read := func(p string) []byte {
		data, err := os.ReadFile(p)
		require.NoError(t, err)

		return data
	}

	var orig string

	for _, it := range m.Items {
		if it.Group != "duplicate" {
			continue
		}

		if it.Kind == "original" {
			orig = it.Path

			continue
		}

		assert.True(t, bytes.Equal(read(orig), read(it.Path)), "%s is not a copy of %s", it.Path, orig)
	}

	a := filepath.Join(home, "Movies/holiday-2025.mov")
	b := filepath.Join(home, "Downloads/ubuntu-24.04.1-live-server-arm64.iso")
	assert.False(t, bytes.Equal(read(a)[:64], read(b)[:64]))

	info, err := os.Stat(a)
	require.NoError(t, err)

	day := time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)
	assert.WithinDuration(t, day.Add(-500*24*time.Hour), info.ModTime(), 25*time.Hour)

	_, err = writeHome(home, apps, DefaultSeed, 0.0005, 0.002, time.Now(), false)
	require.ErrorIs(t, err, errExists, "the second time, its project folders are there and it stops")
}

// What is there already: a project folder stops it; in a folder of the
// table that is there, the files are recorded, a folder it did not make
// keeps its dates, and git would run only in the projects it made.
func TestWriteHomeLeavesWhatIsThere(t *testing.T) {
	smallPool(t)

	root := t.TempDir()
	home, apps := filepath.Join(root, "home"), filepath.Join(root, "Applications")
	require.NoError(t, os.MkdirAll(apps, 0o755))

	readme := filepath.Join(home, "Library/Caches/go-build/README")
	require.NoError(t, os.MkdirAll(filepath.Dir(readme), 0o755))
	require.NoError(t, os.WriteFile(readme, []byte("the machine's"), 0o644))

	keep := filepath.Join(home, "Library/Caches/pip/keep")
	require.NoError(t, os.MkdirAll(keep, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(keep, "old.txt"), []byte("x"), 0o644))

	old := time.Date(2019, 5, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(filepath.Join(keep, "old.txt"), old.Add(time.Hour), old.Add(time.Hour)))
	require.NoError(t, os.Chtimes(keep, old, old))

	mine := filepath.Join(home, "Projects/mine")
	require.NoError(t, os.MkdirAll(mine, 0o755))

	w := newWriter(DefaultSeed)
	m, err := writeHomeWith(w, home, apps, DefaultSeed, 0.0005, 0.002, time.Now(), false)
	require.NoError(t, err)

	info, err := os.Stat(keep)
	require.NoError(t, err)
	assert.True(t, info.ModTime().Equal(old), "a folder it did not make keeps its dates")

	data, err := os.ReadFile(readme)
	require.NoError(t, err)
	assert.Equal(t, "the machine's", string(data), "a file of the machine is left as it is")

	for _, it := range m.Items {
		if it.Kind == "pip cache" {
			assert.Equal(t, []string{"keep/old.txt"}, it.Before)
		}
	}

	dirs := projectDirs(m, w.created)
	assert.NotContains(t, dirs, mine)
	assert.Len(t, dirs, len(projects))

	require.NoError(t, os.MkdirAll(filepath.Join(root, "home2/Projects/shop-web"), 0o755))
	_, err = writeHome(filepath.Join(root, "home2"), apps, DefaultSeed, 0.0005, 0.002, time.Now(), false)
	require.ErrorIs(t, err, errExists, "a project folder that is there stops it")
}

// An Electron application's data folder is a Chromium profile, as a real
// one is: Preferences and Network Persistent State, regular files, beside
// its caches; VS Code and Cursor also have their User folder.
func TestElectronDataFoldersAreProfiles(t *testing.T) {
	smallPool(t)

	root := t.TempDir()
	home, apps := filepath.Join(root, "home"), filepath.Join(root, "Applications")
	require.NoError(t, os.MkdirAll(apps, 0o755))

	_, err := writeHome(home, apps, DefaultSeed, 0.0005, 0.002, time.Now(), false)
	require.NoError(t, err)

	for _, folder := range []string{"Slack", "Code", "discord", "Cursor"} {
		dir := filepath.Join(home, "Library/Application Support", folder)

		for _, f := range []string{"Preferences", "Network Persistent State"} {
			info, err := os.Lstat(filepath.Join(dir, f))
			require.NoError(t, err, "%s/%s", folder, f)
			assert.True(t, info.Mode().IsRegular(), "%s/%s", folder, f)
		}

		for _, cache := range []string{"Cache/Cache_Data", "Code Cache/js", "GPUCache", "GrShaderCache"} {
			assert.DirExists(t, filepath.Join(dir, cache))
		}
	}

	for _, folder := range []string{"Code", "Cursor"} {
		assert.DirExists(t, filepath.Join(home, "Library/Application Support", folder, "User"))
		assert.DirExists(t, filepath.Join(home, "Library/Application Support", folder, "CachedExtensionVSIXs"))
	}
}

func TestMoleLines(t *testing.T) {
	for _, c := range []struct {
		format, line, path string
		size               int64
	}{
		{"mole-list", "/Users/runner/Library/Caches/GeoServices  # 57.9MB",
			"/Users/runner/Library/Caches/GeoServices", 57_900_000},
		{"mole-list", "/Users/runner/Library/Caches/Yarn  # 0B", "/Users/runner/Library/Caches/Yarn", 0},
		{"mole-list", "/Users/runner/Library/Caches/x  # size unknown, 3 items", "/Users/runner/Library/Caches/x", -1},
		{"mole-dry", "✓ [DRY RUN] ~/Projects/shop-web/node_modules, 260.3MB",
			"/Users/runner/Projects/shop-web/node_modules", 260_300_000},
		{"mole-paths", "  ✓ ~/Library/Caches/com.lumensoft.LumenNotes · 40.1MB",
			"/Users/runner/Library/Caches/com.lumensoft.LumenNotes", 40_100_000},
		{"mole-paths", "  ✓ /Applications/Lumen Notes.app, 180.2MB", "/Applications/Lumen Notes.app", 180_200_000},
		{"mole-paths", "  ● Quarry-3.2.dmg   180.0MB | Downloads", "", 0},
	} {
		p, size, ok := moleLine(c.format, c.line, "/Users/runner")
		if c.path == "" {
			assert.False(t, ok && strings.HasPrefix(p, "/"), c.line)

			continue
		}

		assert.True(t, ok, c.line)
		assert.Equal(t, c.path, p, c.line)
		assert.Equal(t, c.size, size, c.line)
	}
}

func TestMoleUninstallKeptIsNotFound(t *testing.T) {
	file := filepath.Join(t.TempDir(), "out.txt")
	out := "Files to be removed:\n\n✓ Quarry, 240MB\n  ✓ /Applications/Quarry.app\n" +
		"  ✓ ~/Library/Caches/io.quarrydb.Quarry\n\nPersonal data to remove:\n" +
		"  ✓ ~/Library/Preferences/io.quarrydb.Quarry.plist\n\nPersonal data kept:\n" +
		"  ◎ ~/Library/Application Support/Quarry\n"
	require.NoError(t, os.WriteFile(file, []byte(out), 0o644))

	l, err := readListing("m", "mole-paths", file, "/Users/runner")
	require.NoError(t, err)

	paths := make([]string, 0, len(l.Paths))
	for p := range l.Paths {
		paths = append(paths, p)
	}

	assert.ElementsMatch(t, []string{
		"/Applications/Quarry.app",
		"/Users/runner/Library/Caches/io.quarrydb.Quarry",
		"/Users/runner/Library/Preferences/io.quarrydb.Quarry.plist",
	}, paths)
}

func TestMoleInstaller(t *testing.T) {
	file := filepath.Join(t.TempDir(), "out.txt")
	out := "○ DRY RUN MODE, No installer files will be removed\n\n" +
		"  Kiln-1.9-arm64.dmg                        150.0MB | Downloads \n" +
		"  ubuntu-24.04.1-live-server-arm64.iso      600.0MB | Downloads \n"
	require.NoError(t, os.WriteFile(file, []byte(out), 0o644))

	l, err := readListing("m", "mole-installer", file, "/Users/runner")
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{
		"/Users/runner/Downloads/Kiln-1.9-arm64.dmg":                   150_000_000,
		"/Users/runner/Downloads/ubuntu-24.04.1-live-server-arm64.iso": 600_000_000,
	}, l.Paths)
}

// A project's build folder is measured as itself, not as part of the
// project around it.
func TestCoverInnerItems(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "p/node_modules"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "p/node_modules/a.js"), make([]byte, 8192), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "p/index.js"), make([]byte, 8192), 0o644))

	m := &Manifest{Items: []Item{
		{Kind: "src", Path: filepath.Join(root, "p")},
		{Kind: "nm", Path: filepath.Join(root, "p/node_modules")},
	}}
	l := &Listing{Label: "t", Paths: map[string]int64{filepath.Join(root, "p/node_modules"): 1}}

	c, err := cover(m, []*Listing{l})
	require.NoError(t, err)
	assert.Zero(t, c.Items[0].Covered["t"])
	assert.Zero(t, c.Items[0].Entries["t"])
	assert.Equal(t, c.Items[1].Allocated, c.Items[1].Covered["t"])
	assert.Positive(t, c.Items[1].Allocated)
}

// blocks: the allocated size of the paths below root (a folder has blocks
// of its own on some file systems).
func blocks(t *testing.T, root string, rels ...string) int64 {
	t.Helper()

	var n int64

	for _, rel := range rels {
		info, err := os.Lstat(filepath.Join(root, rel))
		require.NoError(t, err)

		st, ok := info.Sys().(*syscall.Stat_t)
		require.True(t, ok)

		n += st.Blocks * 512
	}

	return n
}

func TestCover(t *testing.T) {
	root := t.TempDir()
	write := func(rel string, n int) {
		p := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, make([]byte, n), 0o644))
	}

	write("a/x/1", 10000)
	write("a/y/2", 10000)
	write("b/3", 10000)

	m := &Manifest{Items: []Item{{Kind: "a", Path: filepath.Join(root, "a")}, {Kind: "b", Path: filepath.Join(root, "b")}}}
	above := &Listing{Label: "above", Paths: map[string]int64{root: 1}}
	part := &Listing{Label: "part", Paths: map[string]int64{filepath.Join(root, "a/x"): 1, "/elsewhere": 5}}

	c, err := cover(m, []*Listing{above, part})
	require.NoError(t, err)

	a, b := c.Items[0], c.Items[1]
	assert.Equal(t, a.Allocated, a.Covered["above"])
	assert.Equal(t, b.Allocated, b.Covered["above"])
	assert.Equal(t, blocks(t, root, "a/x", "a/x/1"), a.Covered["part"])
	assert.Zero(t, b.Covered["part"])
	assert.Equal(t, 1, c.Outside["part"].Entries)
	assert.Equal(t, int64(5), c.Outside["part"].Bytes)
}

func TestVerdicts(t *testing.T) {
	fast := []float64{1.0, 1.1, 0.9, 1.05, 0.95, 1.0, 1.02, 0.98}
	slow := []float64{2.0, 2.2, 1.9, 2.1, 2.05, 1.95, 2.0, 2.02}
	noisy := []float64{0.5, 1.6, 1.0, 0.7, 1.4, 0.9, 1.2, 0.8}

	comps := compare([]*Sample{
		{Runner: "r", Pair: "p", Mode: "warm", Tool: "broom", Times: fast},
		{Runner: "r", Pair: "p", Mode: "warm", Tool: "mole", Times: slow},
		{Runner: "r", Pair: "q", Mode: "warm", Tool: "broom", Times: slow},
		{Runner: "r", Pair: "q", Mode: "warm", Tool: "mole", Times: fast},
		{Runner: "r", Pair: "s", Mode: "warm", Tool: "broom", Times: fast},
		{Runner: "r", Pair: "s", Mode: "warm", Tool: "mole", Times: noisy},
	})

	verdicts := map[string]string{}
	for _, c := range comps {
		verdicts[c.Pair] = c.Verdict
	}

	assert.Equal(t, map[string]string{"p": "broom faster", "q": "Mole faster", "s": "no measurable difference"}, verdicts)
}

// broom built from the commit gets its own ratio to Mole, beside the
// release's, and leaves the release's verdict alone.
func TestTheBuildOfTheCommitIsComparedWithMoleToo(t *testing.T) {
	fast := []float64{1.0, 1.1, 0.9, 1.05, 0.95, 1.0, 1.02, 0.98}
	slow := []float64{2.0, 2.2, 1.9, 2.1, 2.05, 1.95, 2.0, 2.02}

	comps := compare([]*Sample{
		{Runner: "r", Pair: "diskusage", Mode: "cold", Tool: "broom", Times: slow},
		{Runner: "r", Pair: "diskusage", Mode: "cold", Tool: "broom-main", Times: fast},
		{Runner: "r", Pair: "diskusage", Mode: "cold", Tool: "mole", Times: slow},
	})

	require.Len(t, comps, 1)
	assert.Equal(t, "no measurable difference", comps[0].Verdict)
	require.NotNil(t, comps[0].Main)
	assert.Equal(t, "broom-main faster", comps[0].Main.Verdict)
	assert.InDelta(t, 2.0, comps[0].Main.Ratio, 0.05)
}

func TestReadSamples(t *testing.T) {
	in := t.TempDir()
	dir := filepath.Join(in, "runner-1", "timings", "junk", "warm")
	require.NoError(t, os.MkdirAll(dir, 0o755))

	for name, v := range map[string]float64{"01-broom": 1.5, "02-broom": 2.5, "01-mole": 40} {
		data, err := json.Marshal(map[string]any{"results": []map[string]any{
			{"command": name, "measurements": []map[string]any{{
				"time_wall_clock": map[string]any{"value": v, "unit": "second"},
				"time_cpu":        map[string]any{"value": 0.75, "unit": "second"},
				"exit_code":       0,
			}}},
		}})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".json"), data, 0o644))
	}

	s, err := readSamples(in)
	require.NoError(t, err)
	require.Len(t, s, 2)
	assert.Equal(t, "broom", s[0].Tool)
	assert.ElementsMatch(t, []float64{1.5, 2.5}, s[0].Times)
	assert.Equal(t, []float64{0.75, 0.75}, s[0].CPU)
}
