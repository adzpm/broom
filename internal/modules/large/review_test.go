package large

// Probes of the independent review of pull request #2, kept as tests:
// each failed on the behaviour the review found, or records what it
// checked and found sound.

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// Program code and files programs keep for themselves are not the
// user's: an application's components in ~/Documents, a library in a
// Python virtual environment, an executable of a build, a vendored
// library. The layouts are those a scan of a real home reported.
func TestProgramFilesAreLeftOut(t *testing.T) {
	e := envtest.New(t)

	notYours := []string{
		"Documents/Image-Line/Downloads/Optional Features/LibTorch/libtorch_cpu.dylib",
		"Documents/Image-Line/Downloads/Optional Features/Edison Declipper Mac/data_v2_0.mod",
		"projects/api/venv/lib/python3.8/site-packages/grpc/_cython/cygrpc.cpython-38-darwin.so",
		"projects/app/dist/win-unpacked/App.exe",
		"projects/tool/vendor/github.com/big/lib/blob.a",
	}

	for _, rel := range notYours {
		file(t, e, rel, 128*kb, longAgo)
	}

	yours := file(t, e, "Movies/holiday.mov", 128*kb, longAgo)

	res := run(t, e, config.Config{}, small)
	found := rels(e, res.findings())
	sort.Strings(found)

	require.Contains(t, found, "Movies/holiday.mov")
	require.FileExists(t, yours)

	for _, rel := range notYours {
		assert.NotContains(t, found, rel, "listed under %q", cautionLarge)
	}
}

// Packages are not entered, also those outside the main list of name
// endings: old photo libraries, Safari's unfinished downloads, iMovie
// theaters, debug symbols, OmniGraffle documents.
func TestPackagesAreNotEntered(t *testing.T) {
	e := envtest.New(t)

	inside := []string{
		"Pictures/iPhoto Library.photolibrary/Masters/2012/IMG_0001.MOV",
		"Pictures/iPhoto Library.migratedphotolibrary/Masters/2012/IMG_0001.MOV",
		"Downloads/ubuntu.iso.download/ubuntu.iso",
		"Movies/iMovie Theater.theater/Trip/trip.mov",
		"projects/app/App.app.dSYM/Contents/Resources/DWARF/App",
		"Documents/Diagram.graffle/image1.tiff",
	}

	for _, rel := range inside {
		file(t, e, rel, 128*kb, longAgo)
	}

	found := rels(e, run(t, e, config.Config{}, small).findings())

	for _, rel := range inside {
		assert.NotContains(t, found, rel)
	}
}

// Folders of sync clients are not entered, under their other names
// too and wherever they are: trashing there removes a file on every
// device.
func TestSyncFoldersAreNotEntered(t *testing.T) {
	e := envtest.New(t)

	synced := []string{
		"Yandex.Disk.localized/video.mov", // how Yandex.Disk names its folder on macOS
		"Tresorit/video.mov",
		"Insync/work@example.com/video.mov",
		"Resilio Sync/video.mov",
		"Seafile/library/video.mov",
		"Documents/Dropbox/video.mov", // a client told to keep its folder elsewhere
	}

	for _, rel := range synced {
		file(t, e, rel, 128*kb, longAgo)
	}

	found := rels(e, run(t, e, config.Config{}, small).findings())

	for _, rel := range synced {
		assert.NotContains(t, found, rel)
	}
}

// The rule of a finding reaches that file and nothing else: not a
// sibling, not the same name elsewhere, not the folder, not a name the
// pattern characters of the real name would match, not another
// spelling of it.
func TestRuleOfAFindingReachesOnlyThatFile(t *testing.T) {
	e := envtest.New(t)
	m := testModule()
	engine := safedelete.New(e)

	target := file(t, e, "Downloads/a[1]*?.iso", 128*kb, longAgo)

	others := []string{
		"Downloads/a1.iso",         // what the class [1] would match
		"Downloads/a[1]xy.iso",     // what * and ? would match
		"Downloads/b.iso",          // a sibling
		"Movies/a[1]*?.iso",        // the same name elsewhere
		"Downloads/sub/a[1]*?.iso", // and one level down
	}

	for _, rel := range others {
		file(t, e, rel, 128*kb, longAgo)
	}

	res := run(t, e, config.Config{}, small)
	found := byPath(t, res, target).Finding
	rule := m.RuleFor(e, found)

	require.Len(t, rule.Roots, 1)
	t.Logf("root %s entries %q", e.Tilde(rule.Roots[0].Path), rule.Roots[0].Entries)

	// The rule made for the target, handed every other finding.
	var items []safedelete.Item

	for _, f := range res.files {
		if f.Finding.Path != target {
			items = append(items, safedelete.Item{Rule: rule, Finding: f.Finding})
		}
	}

	// And the folder itself, and the target under another spelling.
	dirStamp, err := safedelete.Stamp(filepath.Dir(target))
	require.NoError(t, err)

	folder := found
	folder.Path, folder.Stamp = filepath.Dir(target), dirStamp

	upper := found
	upper.Path = filepath.Join(filepath.Dir(target), "A[1]*?.ISO")

	items = append(items, safedelete.Item{Rule: rule, Finding: folder}, safedelete.Item{Rule: rule, Finding: upper})

	require.Len(t, items, len(others)+2)

	for _, check := range engine.Plan(items) {
		require.Error(t, check.Err, "%s passes under the rule made for %s", check.Item.Finding.Path, target)
	}

	// The target itself goes, alone.
	results, err := engine.Execute(context.Background(), []safedelete.Item{{Rule: rule, Finding: found}}, nil)
	require.NoError(t, err)
	require.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome, "%v", results[0].Err)

	for _, rel := range others {
		assert.FileExists(t, e.HomePath(filepath.FromSlash(rel)))
	}

	assert.NoFileExists(t, target)
	assert.FileExists(t, filepath.Join(e.TrashDir(), "a[1]*?.iso"))
}

// A finding made up for a place the scan stays out of gets no usable
// rule, whatever its fields say.
func TestMadeUpFindingsGetNoRule(t *testing.T) {
	e := envtest.New(t)
	m := testModule()
	engine := safedelete.New(e)

	for _, rel := range []string{
		"Library/Application Support/App/data.db",
		"Library/Mobile Documents/com~apple~CloudDocs/video.mov",
		"Pictures/Photos Library.photoslibrary/originals/0/x.mov",
		"Applications/Foo.app/Contents/MacOS/Foo",
		".ssh/id_ed25519",
		"Documents/.hidden.mov",
		"projects/web/node_modules/big/blob.node",
		"Dropbox/video.mov",
		"Documents/../Library/Keychains/login.keychain-db",
	} {
		path := e.Home + "/" + rel
		clean := filepath.Clean(path)
		envtest.Write(t, clean, 128*kb)

		stamp, err := safedelete.Stamp(clean)
		require.NoError(t, err)

		f := core.Finding{
			Module: ModuleID, RuleID: RuleLarge, Path: path, Size: 128 * kb,
			Risk: core.RiskCaution, Disposal: core.DisposalTrash, Stamp: stamp,
		}

		rule := m.RuleFor(e, f)
		assert.Empty(t, rule.Roots, rel)

		err = engine.Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0].Err
		require.Error(t, err, rel)
		assert.FileExists(t, clean)
	}
}

// The real lsof, which the other tests replace with a fake, sees a
// file this process holds open and one it only has mapped into memory,
// under the device and inode the scan compares with; a closed file is
// not reported.
func TestRealLsofSeesOpenAndMappedFiles(t *testing.T) {
	if _, err := os.Stat(lsofPath); err != nil {
		t.Skip("no lsof here")
	}

	dir := t.TempDir()

	key := func(path string) fileKey {
		var st unix.Stat_t
		require.NoError(t, unix.Lstat(path, &st))

		return fileKey{dev: devOf(&st), ino: st.Ino}
	}

	held := filepath.Join(dir, "held.bin")
	mapped := filepath.Join(dir, "mapped.bin")
	closed := filepath.Join(dir, "closed.bin")

	for _, p := range []string{held, mapped, closed} {
		require.NoError(t, os.WriteFile(p, make([]byte, 64*kb), 0o600))
	}

	f, err := os.Open(held)
	require.NoError(t, err)

	defer f.Close()

	g, err := os.Open(mapped)
	require.NoError(t, err)

	mem, err := syscall.Mmap(int(g.Fd()), 0, 64*kb, syscall.PROT_READ, syscall.MAP_SHARED)
	require.NoError(t, err)
	require.NoError(t, g.Close()) // only the mapping is left

	defer func() { _ = syscall.Munmap(mem) }()

	start := time.Now()
	open, err := systemOpenFiles(os.Getuid())(context.Background())
	require.NoError(t, err)
	t.Logf("lsof listed %d open files in %s", len(open), time.Since(start).Round(time.Millisecond))

	assert.NotEmpty(t, open[key(held)], "a file held open is not reported")
	assert.Empty(t, open[key(closed)], "a closed file is reported as open")

	if open[key(mapped)] == "" {
		t.Errorf("a file that is only mapped into memory (no descriptor) is not reported as open")
	}
}

// Through the screen, what is checked, what the confirmation lists and
// what goes to the Trash are the same file; sorting and regrouping in
// between do not move the check to another file.
func TestScreenHandsTheEngineWhatItShows(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.scanned()

	trip := x.env.HomePath("Movies", "trip.mov")
	old := x.env.HomePath("Movies", "old.mov")

	// Video > trip.mov, old.mov: check old.mov, then sort by age and
	// group by folder, and back again.
	x.keys("down", "down", "space", "s", "v", "s", "v", "s")
	require.Contains(t, x.view(), "SELECTED 1 OF 4")

	x.keys("c")

	view := x.view()
	assert.Contains(t, view, "CLEAN 1 ITEM")
	assert.Contains(t, view, "~/Movies/old.mov")
	assert.NotContains(t, view, "trip.mov")

	x.run(x.keys("y"))

	assert.NoFileExists(t, old)
	assert.FileExists(t, x.env.HomePath(".Trash", "old.mov"))
	assert.FileExists(t, trip)
	assert.FileExists(t, x.env.HomePath("Downloads", "tool.dmg"))
	assert.FileExists(t, x.env.HomePath("Documents", "report.pdf"))
}

// A checked file that the cap pushes off the list after a change of
// order is unchecked, not carried along unseen.
func TestCheckedFileDroppedByTheCapIsNotTaken(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.screen.limit = 2
	x.scanned()

	// By size the two largest are listed: trip.mov (256 kB) and tool.dmg.
	x.keys("down", "space")
	require.Contains(t, x.view(), "SELECTED 1 OF 2")

	// By age the two oldest are listed: trip.mov is new and drops out.
	x.keys("s")
	require.NotContains(t, x.view(), "trip.mov")

	x.keys("c")
	assert.NotContains(t, x.view(), "trip.mov", "a file no longer on the list is in the confirmation")
	assert.FileExists(t, x.env.HomePath("Movies", "trip.mov"))
}

// A file changed in place after the scan (appended to, saved over
// without a rename) is not what the screen showed: it stays.
func TestFileChangedInPlaceAfterTheScanStays(t *testing.T) {
	x := newScreenFixture(t, small)
	x.fixtures()
	x.scanned()

	old := x.env.HomePath("Movies", "old.mov")

	// After the scan the file is worked on: it grows and is as new as now.
	f, err := os.OpenFile(old, os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)

	_, err = f.Write(make([]byte, 512*kb))
	require.NoError(t, err)
	require.NoError(t, f.Close())

	x.keys("down", "down", "space", "c")
	t.Log("\n" + x.view())
	x.run(x.keys("y"))

	assert.FileExists(t, old, "listed as 96 kB and four years old, trashed as 608 kB changed a moment ago")
}

// RuleFor narrows a rule to one regular file: a finding that names a
// folder gets no rule, so the folder cannot go whole.
func TestRuleForRefusesAFolder(t *testing.T) {
	e := envtest.New(t)
	m := testModule()

	dir := e.HomePath("Documents", "Projects")
	envtest.Write(t, filepath.Join(dir, "thesis", "chapter1.docx"), 16*kb)

	stamp, err := safedelete.Stamp(dir)
	require.NoError(t, err)

	f := core.Finding{
		Module: ModuleID, RuleID: RuleLarge, Path: dir, Size: 128 * kb, Files: 1,
		Risk: core.RiskCaution, Disposal: core.DisposalTrash, Stamp: stamp,
	}

	rule := m.RuleFor(e, f)
	assert.Empty(t, rule.Roots, "a finding that is a folder got a rule")

	err = safedelete.New(e).Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0].Err
	assert.Error(t, err, "the engine would move the whole folder to the Trash")
}

// The check for open files before the confirmation runs while the
// user waits: lsof that does not return (as on a network volume that
// went away) counts as failed after a few seconds.
func TestConfirmationDoesNotWaitForLsofForever(t *testing.T) {
	x := &screenFixture{t: t, env: envtest.New(t), open: map[fileKey]string{}}

	calls := 0
	m := Module{
		openFiles: func(env.Env) OpenFiles {
			return func(ctx context.Context) (map[fileKey]string, error) {
				calls++
				if calls == 1 {
					return map[fileKey]string{}, nil // the scan
				}

				<-ctx.Done() // lsof that hangs: returns only when told to stop

				return nil, ctx.Err()
			}
		},
		reveal: func(context.Context, string) error { return nil },
	}

	x.screen = newScreen(m, ui.Deps{Env: x.env, Config: config.Config{}, Engine: safedelete.New(x.env), Dark: true}, small)
	x.fixtures()
	x.scanned()

	done := make(chan struct{})

	go func() {
		x.keys("down", "space", "c")
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Error("the interface is still waiting for the list of open files after 3 seconds, with no way to cancel")
	}
}

// From the integration review of main: what is not the user's own
// file is told by internal/userfiles, as in the duplicate finder. The
// working tree of a repository is left out whole (every file in it is
// needed where it is), which the duplicate finder always did and this
// module did not; a sync folder that was renamed is known by its mark.
func TestRepositoriesAndMarkedFoldersAreLeftOut(t *testing.T) {
	e := envtest.New(t)

	kept := file(t, e, "Movies/holiday.mov", 128*kb, time.Time{})

	file(t, e, "Code/site/assets/intro.mov", 128*kb, time.Time{})
	file(t, e, "Code/site/.git/HEAD", 0, time.Time{})
	file(t, e, "Code/linked/video.mov", 128*kb, time.Time{})
	file(t, e, "Code/linked/.git", 0, time.Time{}) // a linked working tree keeps a file there
	file(t, e, "Code/bare.git/objects/pack/pack-1.pack", 128*kb, time.Time{})
	file(t, e, "Code/bare.git/HEAD", 0, time.Time{})
	file(t, e, "Documents/Team share/plan.mov", 128*kb, time.Time{})
	file(t, e, "Documents/Team share/.dropbox", 0, time.Time{})
	file(t, e, "Code/tool/env/lib/data.bin", 128*kb, time.Time{})
	file(t, e, "Code/tool/env/pyvenv.cfg", 0, time.Time{})

	assert.Equal(t, []string{kept}, paths(run(t, e, config.Config{}, small).findings()))

	// Named on the command line, they are not the module's to take
	// either: the rule it hands out for them covers nothing.
	for _, rel := range []string{
		"Code/site/assets/intro.mov", "Code/linked/video.mov", "Documents/Team share/plan.mov",
		"Code/tool/env/lib/data.bin",
	} {
		assert.False(t, inScopeOnDisk(e.Home, rel), rel)
	}

	assert.True(t, inScopeOnDisk(e.Home, "Movies/holiday.mov"))
}

// The home folder itself is the user's, whatever lies at its top:
// some keep their dot files in a repository there.
func TestAHomeFolderThatIsARepositoryIsStillScanned(t *testing.T) {
	e := envtest.New(t)

	kept := file(t, e, "Movies/holiday.mov", 128*kb, time.Time{})
	file(t, e, ".git/HEAD", 0, time.Time{})
	file(t, e, ".dropbox", 0, time.Time{})

	assert.Equal(t, []string{kept}, paths(run(t, e, config.Config{}, small).findings()))
}
