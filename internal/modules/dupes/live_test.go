package dupes

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// foldsCase reports whether the volume of dir takes "A" for "a".
func foldsCase(t *testing.T, dir string) bool {
	t.Helper()

	probe := filepath.Join(dir, "Case-Probe")
	envtest.Mkdir(t, probe)

	_, err := os.Lstat(filepath.Join(dir, "case-probe"))

	return err == nil
}

func foldsCaseAtHome(t *testing.T, e env.Env) bool {
	t.Helper()

	return foldsCase(t, e.Home)
}

// The copy that stays has to be a live one. A copy in the Trash, in a
// cache, in a log folder, in a temporary folder or in a folder
// another module empties keeps its dates, so by age it would be the
// one to stay, and the user's own file would be the one to go: both
// copies would then be where things get emptied. Such places are not
// searched, whichever folders the user chooses.
func TestTheCopyThatStaysIsALiveOne(t *testing.T) {
	type place struct {
		// stale is where the old copy lies, below the home directory or
		// the root; chosen are the folders added to the home directory.
		stale  func(e env.Env) string
		chosen func(e env.Env) []string
		// refused is why the first chosen folder is not searched, when
		// it is refused outright.
		refused string
		only    func(t *testing.T, e env.Env) bool
	}

	home := func(elem ...string) func(env.Env) string {
		return func(e env.Env) string { return e.HomePath(elem...) }
	}

	choose := func(elems ...[]string) func(env.Env) []string {
		return func(e env.Env) []string {
			out := make([]string, 0, len(elems))
			for _, elem := range elems {
				out = append(out, e.HomePath(elem...))
			}

			return out
		}
	}

	places := map[string]place{
		"the Trash, chosen": {
			stale: home(".Trash"), chosen: choose([]string{".Trash"}), refused: whyTrash,
		},
		"a folder in the Trash, chosen": {
			stale: home(".Trash", "old"), chosen: choose([]string{".Trash", "old"}), refused: whyTrash,
		},
		"the Trash under another spelling": {
			stale: home(".Trash"), chosen: choose([]string{".TRASH"}), refused: whyTrash,
			only: foldsCaseAtHome,
		},
		"the Trash behind a link": {
			stale: home(".Trash"), chosen: choose([]string{"link"}), refused: whyTrash,
		},
		"the Trash of a volume": {
			stale: home("Volume", ".Trashes", "501"), chosen: choose([]string{"Volume", ".Trashes", "501"}),
			refused: whyTrash,
		},
		"a folder that holds a volume's Trash": {
			stale: home("Volume", ".Trashes", "501"), chosen: choose([]string{"Volume"}),
		},
		"the caches, chosen": {
			stale: home("Library", "Caches"), chosen: choose([]string{"Library", "Caches"}), refused: whyDisposable,
		},
		"a cache folder, chosen": {
			stale:   home("Library", "Caches", "com.example.editor"),
			chosen:  choose([]string{"Library", "Caches", "com.example.editor"}),
			refused: whyDisposable,
		},
		"the caches under another spelling": {
			stale: home("Library", "Caches"), chosen: choose([]string{"library", "caches"}), refused: whyDisposable,
			only: foldsCaseAtHome,
		},
		"the Library, which holds the caches and the logs": {
			stale: home("Library", "Caches", "com.example.editor"), chosen: choose([]string{"Library"}),
		},
		"the logs": {
			stale: home("Library", "Logs", "App"), chosen: choose([]string{"Library"}, []string{"Library", "Logs"}),
		},
		"a hidden cache": {
			stale: home(".cache", "tool"), chosen: choose([]string{".cache"}), refused: whyDisposable,
		},
		"a folder another module empties": {
			stale: home(".npm", "_cacache"), chosen: choose([]string{".npm"}), refused: whyDisposable,
		},
		"a folder below one another module empties": {
			stale: home(".npm", "_cacache", "content"), chosen: choose([]string{".npm", "_cacache", "content"}),
			refused: whyDisposable,
		},
		"a tool's folder": {
			stale:   home("Code", "node_modules", "lib"),
			chosen:  choose([]string{"Code", "node_modules", "lib"}),
			refused: whyProject,
		},
		"the temporary folder": {
			stale:   func(e env.Env) string { return e.SysPath("private", "tmp", "work") },
			chosen:  func(e env.Env) []string { return []string{e.SysPath("private", "tmp")} },
			refused: whyDisposable,
		},
	}

	for name, p := range places {
		t.Run(name, func(t *testing.T) {
			e := envtest.New(t)

			if p.only != nil && !p.only(t, e) {
				t.Skip("this volume tells letter case apart")
			}

			engine := safedelete.New(e)
			content := blob(1, size)

			stale := put(t, filepath.Join(p.stale(e), "thesis.pdf"), content)
			live := put(t, e.HomePath("Documents", "thesis.pdf"), content)
			spare := put(t, e.HomePath("Desktop", "thesis copy.pdf"), content)

			age(t, stale, 300)
			age(t, live, 20)
			age(t, spare, 5)

			envtest.Symlink(t, e.TrashDir(), e.HomePath("link"))

			opts := Options{
				Folders: append([]string{e.Home}, p.chosen(e)...),
				MinSize: 1,
				Swept:   []string{e.HomePath(".npm")},
			}

			if p.refused != "" {
				_, why := resolveFolder(e, newSkipper(e, config.Config{}, opts.Swept, opts.Taken), opts.Folders[1])
				assert.Equal(t, p.refused, why)
			}

			res := findIn(t, e, config.Config{}, opts)

			// The two live copies are found; the stale one is not seen.
			require.Len(t, res.Groups, 1)
			assert.Equal(t, []string{spare, live}, paths(res.Groups[0]))
			assert.Equal(t, live, res.Groups[0].Keeper().Path)

			out := plan(e, suggested(res.Groups))

			results, err := engine.Execute(context.Background(), out.items, nil)
			require.NoError(t, err)
			require.Len(t, results, 1)
			assert.Equal(t, spare, results[0].Item.Finding.Path)

			assert.FileExists(t, live, "the live copy was moved to the Trash")
			assert.FileExists(t, stale)
		})
	}
}

// Should a copy in such a place reach a plan all the same, the plan
// does not take it for the copy that stays: the group is dropped.
func TestAPlanDoesNotKeepACopyInAPlaceThatGetsEmptied(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	live := put(t, e.HomePath("Documents", "thesis.pdf"), content)

	for _, rel := range []string{
		".Trash/thesis.pdf",
		".trash/old/thesis.pdf",
		"Volume/.Trashes/501/thesis.pdf",
		"Library/Caches/app/thesis.pdf",
		"Library/Logs/app/thesis.pdf",
		".cache/thesis.pdf",
	} {
		stale := e.HomePath(filepath.FromSlash(rel))

		g := &Group{Size: size, Copies: []*Copy{{Path: stale, Links: 1}, {Path: live, Links: 1}}}

		out := plan(e, []pick{{group: g, extra: g.Copies[1], keeper: g.Copies[0]}})
		assert.Empty(t, out.items, rel)
		assert.Empty(t, out.rule.Roots, rel)

		// The other way round is an ordinary plan.
		out = plan(e, []pick{{group: g, extra: g.Copies[0], keeper: g.Copies[1]}})
		assert.Len(t, out.items, 1, rel)
	}
}

func TestTheFolderScreenRefusesPlacesThatGetEmptied(t *testing.T) {
	x := newScreenFixture(t)

	put(t, x.env.HomePath(".Trash", "report.pdf"), blob(1, 300_000))
	put(t, x.env.HomePath("Library", "Caches", "app", "report.pdf"), blob(1, 300_000))

	for folder, why := range map[string]string{
		".Trash":             "the Trash: a copy there is not one to keep",
		"Library/Caches/app": "a place that gets emptied",
	} {
		x.keys("a")
		x.typeText(folder)
		x.keys("enter")

		view := ansi.Strip(x.screen.View(200, 20))
		assert.Contains(t, view, "~/"+folder+": "+why)
		assert.Equal(t, []string{x.env.Home}, x.screen.opts.Folders)
	}

	// The whole Library may be added; what gets emptied inside it is
	// still not searched, and the report in ~/Documents stays the one
	// that stays.
	x.keys("a")
	x.typeText("Library")
	x.keys("enter")
	require.Len(t, x.screen.opts.Folders, 2)

	x.screen.Update(message[searchDoneMsg](t, x.keys("enter")))

	for _, g := range x.screen.result.Groups {
		for _, c := range g.Copies {
			assert.False(t, strings.Contains(c.Path, "/.Trash/") || strings.Contains(c.Path, "/Caches/"), c.Path)
		}
	}

	assert.Contains(t, x.keepers(), x.report[0])
	assert.Positive(t, x.screen.result.Stats.Skipped[SkipDisposable])
	assert.Positive(t, x.screen.result.Stats.Skipped[SkipTrash])
}

// A repository's working tree is a whole: every file in it is needed
// where it is. A folder that holds .git, as a folder or, in a linked
// working tree or a submodule, as a file, is left out with all that
// is below it, and cannot be added.
func TestRepositoriesAreLeftOut(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	first := put(t, e.HomePath("projects", "app", "testdata", "golden.bin"), content)
	second := put(t, e.HomePath("projects", "app-feature", "testdata", "golden.bin"), content)
	other := put(t, e.HomePath("projects", "hg", "build", "golden.bin"), content)

	put(t, e.HomePath("projects", "app", ".git", "HEAD"), []byte("ref: refs/heads/main\n"))
	put(t, e.HomePath("projects", "app-feature", ".git"), []byte("gitdir: ../app/.git/worktrees/app-feature\n"))
	put(t, e.HomePath("projects", "hg", ".hg", "requires"), []byte("store\n"))

	// Outside any repository: these two are the only group.
	a := put(t, e.HomePath("Documents", "golden.bin"), content)
	b := put(t, e.HomePath("Downloads", "golden.bin"), content)

	res := find(t, e, config.Config{})

	require.Len(t, res.Groups, 1)
	assert.Equal(t, []string{a, b}, paths(res.Groups[0]))
	assert.Equal(t, int64(3), res.Stats.Skipped[SkipRepo])
	assert.Equal(t, int64(2), res.Stats.Files, "nothing inside a working tree is even looked at")

	// Choosing a working tree, or a folder inside one, does not help.
	skip := newSkipper(e, config.Config{}, nil, nil)

	for _, folder := range []string{
		filepath.Dir(filepath.Dir(first)), filepath.Dir(first), filepath.Dir(second), filepath.Dir(other),
		e.HomePath("projects", "app", ".git"),
	} {
		_, why := resolveFolder(e, skip, folder)
		assert.Equal(t, whyRepo, why, folder)
	}

	// The folder above the working trees is an ordinary folder.
	path, why := resolveFolder(e, skip, e.HomePath("projects"))
	assert.Empty(t, why)
	assert.Equal(t, e.HomePath("projects"), path)

	res = findIn(t, e, config.Config{}, Options{MinSize: 1, Folders: []string{
		e.HomePath("projects"), filepath.Dir(first),
	}})
	assert.Empty(t, res.Groups)
	require.Len(t, res.Unsearched, 1)
	assert.Equal(t, whyRepo, res.Unsearched[0].Why)
}

// A sandbox may itself lie inside a working tree (a checkout of broom
// keeps its fixture homes in .dev): what is above the root of the
// environment says nothing about the folders in it.
func TestARepositoryAboveTheEnvironmentDoesNotCount(t *testing.T) {
	outer := t.TempDir()
	put(t, filepath.Join(outer, ".git", "HEAD"), []byte("ref: refs/heads/main\n"))

	root, err := filepath.EvalSymlinks(outer)
	require.NoError(t, err)

	e := envtest.New(t)
	e.Root = filepath.Join(root, "sandbox")
	e.Home = filepath.Join(e.Root, "Users", "test")

	a := put(t, e.HomePath("a", "file"), blob(1, size))
	b := put(t, e.HomePath("b", "file"), blob(1, size))

	res := find(t, e, config.Config{})
	require.Len(t, res.Groups, 1)
	assert.Equal(t, []string{a, b}, paths(res.Groups[0]))
}

// A disk or a share that other systems use too carries their bins:
// Windows, network storage, Linux desktops. A copy waiting there to
// be emptied is no more a copy to keep than one in the Trash.
func TestBinsOfOtherSystemsAreNeverSearched(t *testing.T) {
	bins := []string{
		"$RECYCLE.BIN", "$Recycle.Bin", "RECYCLER", "RECYCLED", "#recycle", "@Recycle", ".recycle",
		"Network Trash Folder", ".Trash-1000", ".Trash-501", ".Trashes", ".Trash",
	}

	for _, bin := range bins {
		t.Run(bin, func(t *testing.T) {
			e := envtest.New(t)
			engine := safedelete.New(e)
			content := blob(1, size)
			volume := filepath.Join(e.Root, "Volumes", "Shared")

			stale := put(t, filepath.Join(volume, bin, "S-1-5-21", "thesis.pdf"), content)
			live := put(t, e.HomePath("Documents", "thesis.pdf"), content)
			spare := put(t, filepath.Join(volume, "work", "thesis.pdf"), content)

			age(t, stale, 300)
			age(t, live, 20)
			age(t, spare, 5)

			// Met below a chosen volume, the bin is passed by.
			res := findIn(t, e, config.Config{}, Options{Folders: []string{e.Home, volume}, MinSize: 1})

			require.Len(t, res.Groups, 1)
			assert.Equal(t, []string{live, spare}, paths(res.Groups[0]))
			assert.Equal(t, live, res.Groups[0].Keeper().Path)
			assert.Positive(t, res.Stats.Skipped[SkipTrash])

			// Chosen itself, or a folder in it, it is refused.
			skip := newSkipper(e, config.Config{}, nil, nil)

			for _, folder := range []string{filepath.Join(volume, bin), filepath.Join(volume, bin, "S-1-5-21")} {
				_, why := resolveFolder(e, skip, folder)
				assert.Equal(t, whyTrash, why, folder)
			}

			// And a plan does not take a copy there for the one that stays.
			g := &Group{Size: size, Copies: []*Copy{{Path: stale, Links: 1}, {Path: live, Links: 1}}}
			assert.Empty(t, plan(e, []pick{{group: g, extra: g.Copies[1], keeper: g.Copies[0]}}).items)

			// What the search offers leaves the live copy where it is.
			out := plan(e, suggested(res.Groups))

			_, err := engine.Execute(context.Background(), out.items, nil)
			require.NoError(t, err)
			assert.FileExists(t, live)
			assert.FileExists(t, stale)
		})
	}

	// A folder that only resembles one is a folder.
	e := envtest.New(t)
	content := blob(1, size)

	a := put(t, e.HomePath("Documents", "Recycling", "notes.pdf"), content)
	b := put(t, e.HomePath("Documents", "Trash talk", "notes.pdf"), content)

	res := find(t, e, config.Config{})
	require.Len(t, res.Groups, 1)
	assert.Equal(t, []string{a, b}, paths(res.Groups[0]))
}

// A repository without a working tree (what "git clone --bare" and
// "--mirror" make, and what a server keeps) holds no .git: it is the
// .git. Its pack files are how it stores things.
func TestBareRepositoriesAreLeftOut(t *testing.T) {
	e := envtest.New(t)
	pack := blob(1, size)

	for _, repo := range []string{"repos", "mirror"} {
		put(t, e.HomePath(repo, "app.git", "HEAD"), []byte("ref: refs/heads/main\n"))
		put(t, e.HomePath(repo, "app.git", "config"), []byte("[core]\n\tbare = true\n"))
		put(t, e.HomePath(repo, "app.git", "objects", "pack", "pack-1.pack"), pack)
	}

	// The name does not matter, what the folder holds does.
	put(t, e.HomePath("backup", "project", "HEAD"), []byte("ref: refs/heads/main\n"))
	put(t, e.HomePath("backup", "project", "refs", "tags", "v1"), []byte("0000\n"))
	put(t, e.HomePath("backup", "project", "objects", "pack", "pack-1.pack"), pack)

	res := find(t, e, config.Config{})

	assert.Empty(t, res.Groups)
	assert.Equal(t, int64(3), res.Stats.Skipped[SkipRepo])
	assert.Zero(t, res.Stats.Files, "nothing inside a repository is even looked at")

	skip := newSkipper(e, config.Config{}, nil, nil)

	for _, folder := range []string{
		e.HomePath("repos", "app.git"), e.HomePath("repos", "app.git", "objects", "pack"),
		e.HomePath("backup", "project", "objects"),
	} {
		_, why := resolveFolder(e, skip, folder)
		assert.Equal(t, whyRepo, why, folder)
	}

	// One of those names alone makes no repository: a file called
	// HEAD next to the user's files, a folder called objects.
	a := put(t, e.HomePath("Documents", "notes", "HEAD"), pack)
	b := put(t, e.HomePath("Documents", "objects", "HEAD copy"), pack)

	res = find(t, e, config.Config{})
	require.Len(t, res.Groups, 1)
	assert.Equal(t, []string{a, b}, paths(res.Groups[0]))
}
