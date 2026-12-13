package large

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

const kb = 1000

var errNoLsof = errors.New("no lsof here")

// small are settings scaled down for fixtures: large from 64 kB, old
// after a year from 16 kB.
var small = Settings{MinSize: 64 * kb, OlderThan: year, OldMinSize: 16 * kb}

// longAgo is well over a year before the fixed clock of the tests.
var longAgo = envtest.Epoch.AddDate(-3, 0, 0)

// file writes a fixture file below the home directory. A zero time
// leaves the file as new as the clock of the machine.
func file(t *testing.T, e env.Env, rel string, size int, used time.Time) string {
	t.Helper()

	path := e.HomePath(filepath.FromSlash(rel))
	envtest.Write(t, path, size)

	if used.IsZero() {
		used = envtest.Epoch.Add(-time.Hour)
	}

	require.NoError(t, os.Chtimes(path, used, used))

	return path
}

// noneOpen is a list of open files with nothing in it.
func noneOpen(context.Context) (map[fileKey]string, error) { return map[fileKey]string{}, nil }

// openedWhenModified stands for Spotlight in tests: it says every file
// was last opened when it was last changed, so fixtures are dated by
// their modification time, and that a file whose name starts with
// "program" is program code.
func openedWhenModified(_ context.Context, paths []string) map[string]Recorded {
	out := make(map[string]Recorded)

	for _, p := range paths {
		if st, err := os.Lstat(p); err == nil {
			out[p] = Recorded{Opened: st.ModTime(), Program: strings.HasPrefix(filepath.Base(p), "program")}
		}
	}

	return out
}

// probes are the fakes of the tests: nothing open, Spotlight by the
// modification time.
func probes(open OpenFiles) Probes { return Probes{OpenFiles: open, Spotlight: openedWhenModified} }

func run(t *testing.T, e env.Env, cfg config.Config, settings Settings) result {
	t.Helper()

	res, err := scan(context.Background(), e, cfg, settings, probes(noneOpen), func(ui.ScanEvent) {})
	require.NoError(t, err)

	return res
}

// rels maps the findings to their paths below the home directory.
func rels(e env.Env, findings []core.Finding) []string {
	out := make([]string, 0, len(findings))

	for _, f := range findings {
		rel, _ := filepath.Rel(e.Home, f.Path)
		out = append(out, filepath.ToSlash(rel))
	}

	return out
}

func byPath(t *testing.T, res result, path string) File {
	t.Helper()

	for _, f := range res.files {
		if f.Finding.Path == path {
			return f
		}
	}

	t.Fatalf("no finding for %s", path)

	return File{}
}

func testModule() Module {
	return Module{
		openFiles: func(env.Env) OpenFiles { return noneOpen },
		spotlight: openedWhenModified,
		reveal:    func(context.Context, string) error { return nil },
	}
}

func TestInfoAndRules(t *testing.T) {
	m := testModule()
	assert.Equal(t, "large", m.Info().ID)
	assert.Equal(t, 30, m.Info().Order)

	e := envtest.New(t)

	for _, r := range m.Rules(e) {
		assert.True(t, strings.HasPrefix(r.ID, "large-"), r.ID)
		assert.Equal(t, core.RiskCaution, r.Risk, "nothing is preselected")
		assert.NotEmpty(t, r.Caution)
		assert.Equal(t, core.DisposalTrash, r.Disposal, "user files go to the Trash")
		assert.Empty(t, r.Roots, "rules declare no folders; RuleFor narrows them to each finding")
		assert.False(t, r.RequiresAdmin)
	}

	names := make([]string, 0, len(m.Settings()))
	for _, s := range m.Settings() {
		names = append(names, s.Name)
	}

	assert.Equal(t, []string{"min-size", "older-than", "old-min-size"}, names)
}

func TestScanFindsLargeAndOldFiles(t *testing.T) {
	e := envtest.New(t)

	big := file(t, e, "Movies/trip.mov", 128*kb, time.Time{})
	old := file(t, e, "Documents/report.pdf", 32*kb, longAgo)
	both := file(t, e, "Downloads/installer.dmg", 96*kb, longAgo)
	file(t, e, "Documents/tiny-old.txt", 4*kb, longAgo)    // old, but too small
	file(t, e, "Documents/recent.txt", 32*kb, time.Time{}) // neither
	file(t, e, "Documents/notes.txt", 56*kb, time.Time{})  // below large, also on disk

	res := run(t, e, config.Config{}, small)

	assert.Equal(t, []string{"Movies/trip.mov", "Downloads/installer.dmg", "Documents/report.pdf"},
		rels(e, res.findings()), "largest first")

	f := byPath(t, res, big)
	assert.Equal(t, RuleLarge, f.Finding.RuleID)
	assert.True(t, f.Large)
	assert.False(t, f.Old)
	assert.Equal(t, KindVideo, f.Kind)
	assert.Equal(t, core.RiskCaution, f.Finding.Risk)
	assert.Equal(t, core.DisposalTrash, f.Finding.Disposal)
	assert.False(t, f.Finding.Preselected(), "nothing is preselected")
	assert.True(t, f.Finding.Selectable())
	assert.False(t, f.Finding.Stamp.IsZero())
	assert.Equal(t, int64(1), f.Finding.Files)
	assert.GreaterOrEqual(t, f.Finding.Size, int64(128*kb), "allocated size")

	f = byPath(t, res, old)
	assert.Equal(t, RuleOld, f.Finding.RuleID)
	assert.True(t, f.Old)
	assert.False(t, f.Large)
	assert.Equal(t, KindOther, f.Kind)
	assert.Equal(t, longAgo.Unix(), f.LastUsed.Unix())
	assert.Equal(t, BasisOpened, f.Basis)
	assert.Equal(t, longAgo.Unix(), f.Modified.Unix())
	assert.Contains(t, f.Finding.Note, "Age by")

	f = byPath(t, res, both)
	assert.Equal(t, RuleLarge, f.Finding.RuleID, "a file that is both counts as large")
	assert.True(t, f.Large)
	assert.True(t, f.Old)
	assert.Equal(t, KindDiskImage, f.Kind)
}

func TestAgeGoesByTheRecordOfOpeningOrTheLastChange(t *testing.T) {
	now := envtest.Epoch
	window := year
	old := now.AddDate(-3, 0, 0)

	cases := []struct {
		name                      string
		modified, changed, opened time.Time
		basis                     Basis
		used                      time.Time
	}{
		{"opened after the last change", old, old, now.AddDate(0, -1, 0), BasisOpened, now.AddDate(0, -1, 0)},
		{"opened long ago, changed later", old.AddDate(-1, 0, 0), old, old.AddDate(-2, 0, 0), BasisModified,
			old.AddDate(-1, 0, 0)},
		{"no record, changed long ago", old, old, time.Time{}, BasisModified, old},
		{"no record, moved here recently", old, now.AddDate(0, -2, 0), time.Time{}, BasisUnknown,
			now.AddDate(0, -2, 0)},
		{"no record, a date from an archive", time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC), old, time.Time{},
			BasisUnknown, old},
		{"no record, a date from an archive, unpacked today", time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC), now,
			time.Time{}, BasisUnknown, now},
		{"no record, changed in the future", now.AddDate(1, 0, 0), old, time.Time{}, BasisModified, now},
		{"no record, changed recently", now.AddDate(0, -1, 0), now.AddDate(0, -1, 0), time.Time{}, BasisModified,
			now.AddDate(0, -1, 0)},
		{"opened in the future", old, old, now.AddDate(1, 0, 0), BasisOpened, now},
	}

	for _, c := range cases {
		f := File{Modified: c.modified, Changed: c.changed, Opened: c.opened}
		f.judgeAge(now, window)

		assert.Equal(t, c.basis, f.Basis, c.name)
		assert.Equal(t, c.used, f.LastUsed, c.name)
	}
}

// A file without a record of opening that was only just put in place
// or changed is never old, whatever its modification time says; the
// access time is never consulted (APFS does not keep it up to date).
func TestOldGoesByNothingUnreliable(t *testing.T) {
	e := envtest.New(t)
	e.Now = time.Now // the clock of the files' change times

	modified := time.Now().AddDate(-2, 0, 0)

	// Changed two years ago, read a moment ago: the change time is now,
	// so nothing tells how long it went unused.
	path := e.HomePath("Documents", "dataset.bin")
	envtest.Write(t, path, 32*kb) // old-sized, not large
	require.NoError(t, os.Chtimes(path, time.Now().AddDate(-1, -6, 0), modified))

	_, err := os.ReadFile(path)
	require.NoError(t, err)

	res, err := scan(context.Background(), e, config.Config{}, small, Probes{OpenFiles: noneOpen},
		func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, res.files, "a file just put in place is not called old")

	// Seen two years later, with no record of opening: old, by its
	// last change, never by its access time.
	e.Now = func() time.Time { return time.Now().AddDate(2, 0, 0) }
	require.NoError(t, os.Chtimes(path, time.Now(), modified))

	res, err = scan(context.Background(), e, config.Config{}, small, Probes{OpenFiles: noneOpen},
		func(ui.ScanEvent) {})
	require.NoError(t, err)
	require.Len(t, res.files, 1)
	assert.Equal(t, BasisModified, res.files[0].Basis)
	assert.Equal(t, modified.Unix(), res.files[0].LastUsed.Unix())
	assert.Contains(t, res.files[0].Finding.Note, "Age by its last change")

	// With Spotlight's record of an opening a month before, it is not.
	spotlight := func(_ context.Context, paths []string) map[string]Recorded {
		return map[string]Recorded{paths[0]: {Opened: e.Now().AddDate(0, -1, 0)}}
	}

	res, err = scan(context.Background(), e, config.Config{}, small, Probes{OpenFiles: noneOpen, Spotlight: spotlight},
		func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, res.files)
}

func TestLargeFileOfUnknownAgeIsListedAsLargeOnly(t *testing.T) {
	e := envtest.New(t)
	path := file(t, e, "Movies/new-copy.mov", 128*kb, longAgo)

	res, err := scan(context.Background(), e, config.Config{}, small, Probes{OpenFiles: noneOpen},
		func(ui.ScanEvent) {})
	require.NoError(t, err)

	f := byPath(t, res, path)
	assert.True(t, f.Large)
	assert.False(t, f.Old)
	assert.Equal(t, BasisUnknown, f.Basis)
	assert.Contains(t, f.Finding.Note, "When it was last used is not known")
}

func TestParseMdls(t *testing.T) {
	// A movie opened 12 times; a file never opened; a date mdls made up
	// from the modification time of a file Spotlight has not indexed (no
	// count); an executable opened 3 times, in another time zone.
	movie := "(\n    \"com.apple.quicktime-movie\",\n    \"public.movie\"\n)"
	tool := "(\n    \"public.unix-executable\",\n    \"public.data\",\n    \"public.executable\"\n)"
	raw := movie + "\x002026-11-06 22:21:49 +0000\x0012\x00" +
		"\x00\x00\x00" +
		"(\n    \"public.data\"\n)\x002019-01-01 08:00:00 +0000\x00\x00" +
		tool + "\x002024-01-02 03:04:05 +0100\x003"

	records, ok := parseMdls([]byte(raw), 4)
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 11, 6, 22, 21, 49, 0, time.UTC).Unix(), records[0].Opened.Unix())
	assert.False(t, records[0].Program)
	assert.Equal(t, Recorded{}, records[1])
	assert.Equal(t, Recorded{}, records[2], "a date without a use count is not a record of opening")
	assert.Equal(t, time.Date(2024, 1, 2, 2, 4, 5, 0, time.UTC).Unix(), records[3].Opened.Unix())
	assert.True(t, records[3].Program)

	_, ok = parseMdls([]byte(movie+"\x002026-11-06 22:21:49 +0000\x0012"), 2)
	assert.False(t, ok, "mdls stopped early: the values cannot be matched to the files")
}

func TestScanStaysOutOfWhatOthersOwn(t *testing.T) {
	e := envtest.New(t)

	for _, rel := range []string{
		"Library/Caches/com.example/blob.bin",
		"Library/Application Support/App/model.bin",
		"Library/Mobile Documents/com~apple~CloudDocs/movie.mov",
		"Library/CloudStorage/Dropbox/movie.mov",
		".Trash/old.dmg",
		".cache/huggingface/model.bin",
		".npm/_cacache/blob",
		".hidden-big.bin",
		"Applications/Tool.app/Contents/MacOS/tool",
		"Downloads/Other.app/Contents/Resources/data.bin",
		"Pictures/Photos Library.photoslibrary/originals/IMG.heic",
		"Music/Music/Music Library.musiclibrary/library.db",
		"Documents/Talk.key/Data/movie.mov",
		"Documents/disk.sparsebundle/bands/0",
		"projects/app/.git/objects/pack/pack-1.pack",
		"projects/app/node_modules/electron/dist/Electron",
		"go/pkg/mod/cache/download/x.zip",
		"Dropbox/movie.mov",
		"Dropbox (Work)/movie.mov",
		"OneDrive - Company/movie.mov",
		"Google Drive/movie.mov",
	} {
		file(t, e, rel, 128*kb, longAgo)
	}

	kept := file(t, e, "Documents/kept.mov", 128*kb, longAgo)

	res := run(t, e, config.Config{}, small)
	assert.Equal(t, []string{kept}, paths(res.findings()))
}

func TestScanDoesNotFollowLinksOrCountHardLinksTwice(t *testing.T) {
	e := envtest.New(t)

	outside := filepath.Join(e.Root, "elsewhere")
	envtest.Write(t, filepath.Join(outside, "huge.bin"), 128*kb)
	envtest.Symlink(t, outside, e.HomePath("Documents", "link-to-elsewhere"))

	movie := file(t, e, "Movies/a.mov", 128*kb, time.Time{})
	envtest.Symlink(t, movie, e.HomePath("Desktop", "a-link.mov"))
	require.NoError(t, os.Link(movie, e.HomePath("Movies", "b.mov")))

	res := run(t, e, config.Config{}, small)
	require.Len(t, res.files, 1, "one file, one finding, links not followed")
	assert.Equal(t, movie, res.files[0].Finding.Path, "the first name in path order")
	assert.Equal(t, uint64(2), res.files[0].Names)
	assert.Contains(t, res.files[0].Finding.Note, "2 names (hard links)")
}

func TestScanHonorsTheConfiguration(t *testing.T) {
	e := envtest.New(t)

	file(t, e, "Movies/excluded/a.mov", 128*kb, time.Time{})
	file(t, e, "Movies/single.mov", 128*kb, time.Time{})
	kept := file(t, e, "Movies/kept.mov", 128*kb, time.Time{})
	old := file(t, e, "Documents/old.pdf", 32*kb, longAgo)

	cfg := config.Config{Exclude: []string{e.HomePath("Movies", "excluded"), e.HomePath("Movies", "single.mov")}}
	res := run(t, e, cfg, small)
	assert.ElementsMatch(t, []string{kept, old}, paths(res.findings()),
		"exclusions are left out; the folder that holds one is still entered")

	cfg.Rules = map[string]bool{RuleOld: false}
	assert.Equal(t, []string{kept}, paths(run(t, e, cfg, small).findings()))

	cfg.Rules = map[string]bool{RuleLarge: false}
	res = run(t, e, cfg, small)
	assert.Equal(t, []string{old}, paths(res.findings()), "large files that are not old are left out")

	cfg.Rules = map[string]bool{RuleLarge: false, RuleOld: false}
	assert.Empty(t, run(t, e, cfg, small).findings())
}

func TestScanReportsWhatItCouldNotRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}

	e := envtest.New(t)
	file(t, e, "Documents/private/secret.mov", 128*kb, time.Time{})

	locked := e.HomePath("Documents", "private")
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	findings := run(t, e, config.Config{}, small).findings()
	require.Len(t, findings, 1)
	assert.Equal(t, locked, findings[0].Path)
	assert.Equal(t, core.AccessNone, findings[0].Access)
	assert.Equal(t, core.FullDiskAccessHint, findings[0].Note)
	assert.False(t, findings[0].Selectable())
}

func TestScanMarksOpenFiles(t *testing.T) {
	e := envtest.New(t)
	open := file(t, e, "Movies/open.mov", 128*kb, time.Time{})
	closed := file(t, e, "Movies/closed.mov", 128*kb, time.Time{})

	var st unix.Stat_t
	require.NoError(t, unix.Lstat(open, &st))

	lsof := func(context.Context) (map[fileKey]string, error) {
		return map[fileKey]string{{dev: devOf(&st), ino: st.Ino}: "QuickTime Player"}, nil
	}

	res, err := scan(context.Background(), e, config.Config{}, small, probes(lsof), func(ui.ScanEvent) {})
	require.NoError(t, err)

	f := byPath(t, res, open)
	assert.Equal(t, "QuickTime Player", f.Finding.RunningApp)
	assert.Contains(t, f.Finding.Note, "Open in QuickTime Player")
	assert.Empty(t, byPath(t, res, closed).Finding.RunningApp)

	// Without the list of open files, every file may be open.
	failing := func(context.Context) (map[fileKey]string, error) { return nil, errNoLsof }

	res, err = scan(context.Background(), e, config.Config{}, small, probes(failing), func(ui.ScanEvent) {})
	require.NoError(t, err)

	for _, f := range res.files {
		assert.Equal(t, unknownHolder, f.Finding.RunningApp)
		assert.Contains(t, f.Finding.Note, "not selected for you")
	}
}

func TestScanStopsWhenCanceled(t *testing.T) {
	e := envtest.New(t)
	file(t, e, "Movies/a.mov", 128*kb, time.Time{})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := scan(ctx, e, config.Config{}, small, probes(noneOpen), func(ui.ScanEvent) {})
	assert.ErrorIs(t, err, context.Canceled)
}

func TestScanReportsProgress(t *testing.T) {
	e := envtest.New(t)
	file(t, e, "Movies/a.mov", 128*kb, time.Time{})
	file(t, e, "Documents/deep/er/b.txt", kb, time.Time{})

	var (
		mu     sync.Mutex
		events []ui.ScanEvent
	)

	// emit is called from any goroutine of the scan.
	_, err := scan(context.Background(), e, config.Config{}, small, probes(noneOpen), func(ev ui.ScanEvent) {
		mu.Lock()
		defer mu.Unlock()

		events = append(events, ev)
	})
	require.NoError(t, err)

	var found int

	last := events[len(events)-1]

	for _, ev := range events {
		if ev.Finding != nil {
			found++
		}
	}

	assert.Equal(t, 1, found)

	for _, ev := range events {
		assert.LessOrEqual(t, ev.Done, ev.Total, "never more read than known")
	}

	assert.Equal(t, last.Total, last.Done, "every folder found was read")
	assert.Equal(t, 5, last.Total, "home, Movies, Documents, deep and er")
}

func TestModuleScanTakesSettings(t *testing.T) {
	e := envtest.New(t)
	file(t, e, "Movies/a.mov", 128*kb, time.Time{})
	file(t, e, "Documents/old.pdf", 32*kb, longAgo)

	m := testModule()
	opts := module.ScanOptions{Env: e, Values: map[string]string{
		"min-size": "100kB", "older-than": "2y", "old-min-size": "20kB",
	}}

	findings, err := m.Scan(context.Background(), opts, func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Len(t, findings, 2)

	opts.Values = map[string]string{"older-than": "4y", "min-size": "1MB"}
	findings, err = m.Scan(context.Background(), opts, func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)

	opts.Values = map[string]string{"min-size": "big"}
	_, err = m.Scan(context.Background(), opts, func(ui.ScanEvent) {})
	require.ErrorIs(t, err, ErrBadSetting)
	assert.Contains(t, err.Error(), "--min-size")
}

func paths(findings []core.Finding) []string {
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		out = append(out, f.Path)
	}

	return out
}

// item builds what the interface and the command line hand the engine.
func item(e env.Env, f core.Finding) safedelete.Item {
	return safedelete.Item{Rule: testModule().RuleFor(e, f), Finding: f}
}

func TestRuleForNarrowsTheRuleToTheFile(t *testing.T) {
	e := envtest.New(t)
	path := file(t, e, "Downloads/[draft] cut*?.mp4", 128*kb, time.Time{})
	sibling := file(t, e, "Downloads/[draft] cut-other.mp4", 128*kb, time.Time{})

	findings := run(t, e, config.Config{}, small).findings()
	require.Len(t, findings, 2)

	var f core.Finding

	for _, x := range findings {
		if x.Path == path {
			f = x
		}
	}

	rule := testModule().RuleFor(e, f)
	require.Len(t, rule.Roots, 1)
	assert.Equal(t, e.HomePath("Downloads"), rule.Roots[0].Path)
	assert.False(t, rule.Roots[0].AllowSelf)
	assert.Equal(t, []string{`\[draft\] cut\*\?.mp4`}, rule.Roots[0].Entries)
	assert.True(t, rule.Roots[0].Declares("[draft] cut*?.mp4"))
	assert.False(t, rule.Roots[0].Declares("[draft] cut-other.mp4"), "a pattern character matches only itself")
	assert.False(t, rule.Roots[0].Declares("d"))

	engine := safedelete.New(e)
	require.NoError(t, engine.Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0].Err)

	// The same rule does not reach the file next to it, nor the folder.
	other := f
	other.Path = sibling
	require.ErrorIs(t, engine.Plan([]safedelete.Item{{Rule: rule, Finding: other}})[0].Err,
		safedelete.ErrNotDeclared)

	other.Path = e.HomePath("Downloads")
	assert.ErrorIs(t, engine.Plan([]safedelete.Item{{Rule: rule, Finding: other}})[0].Err,
		safedelete.ErrRootItself)
}

func TestRuleForRefusesWhatTheScanWouldNotReport(t *testing.T) {
	e := envtest.New(t)
	engine := safedelete.New(e)

	file(t, e, "Movies/ok.mov", 128*kb, time.Time{})
	findings := run(t, e, config.Config{}, small).findings()
	require.Len(t, findings, 1)

	cases := map[string]func(f *core.Finding){
		"in the library": func(f *core.Finding) {
			f.Path = file(t, e, "Library/Caches/x/blob.bin", kb, time.Time{})
		},
		"hidden": func(f *core.Finding) { f.Path = file(t, e, ".config/x.bin", kb, time.Time{}) },
		"in a bundle": func(f *core.Finding) {
			f.Path = file(t, e, "Applications/A.app/Contents/x.bin", kb, time.Time{})
		},
		"in a library package": func(f *core.Finding) {
			f.Path = file(t, e, "Pictures/P.photoslibrary/x.bin", kb, time.Time{})
		},
		"the home folder itself": func(f *core.Finding) { f.Path = e.Home },
		"outside the home":       func(f *core.Finding) { f.Path = filepath.Join(e.Root, "etc", "hosts") },
		"not clean":              func(f *core.Finding) { f.Path = e.Home + "/Movies/../Movies/ok.mov" },
		"another module":         func(f *core.Finding) { f.Module = "junk" },
		"another rule":           func(f *core.Finding) { f.RuleID = "user-caches" },
	}

	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			f := findings[0]
			change(&f)

			stamp, err := safedelete.Stamp(f.Path)
			if err == nil {
				f.Stamp = stamp
			}

			rule := testModule().RuleFor(e, f)
			assert.Empty(t, rule.Roots)

			check := engine.Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0]
			assert.Error(t, check.Err)
		})
	}
}

func TestEveryFindingCanBeActedOn(t *testing.T) {
	e := envtest.New(t)

	file(t, e, "Movies/a.mov", 128*kb, time.Time{})
	file(t, e, "Desktop/b.zip", 128*kb, longAgo)
	file(t, e, "Documents/deep/folder/c.pdf", 32*kb, longAgo)
	file(t, e, "projects/x/build/d.bin", 128*kb, time.Time{})
	file(t, e, "e.iso", 128*kb, time.Time{})

	findings := run(t, e, config.Config{}, small).findings()
	require.Len(t, findings, 5)

	items := make([]safedelete.Item, 0, len(findings))
	for _, f := range findings {
		items = append(items, item(e, f))
	}

	for _, check := range safedelete.New(e).Plan(items) {
		assert.NoError(t, check.Err, check.Item.Finding.Path)
	}
}

func TestTrashingFoundFiles(t *testing.T) {
	e := envtest.New(t)

	movie := file(t, e, "Movies/trip.mov", 128*kb, time.Time{})
	report := file(t, e, "Documents/report.pdf", 32*kb, longAgo)
	keep := file(t, e, "Documents/keep.pdf", 32*kb, longAgo)
	notes := file(t, e, "Documents/notes.txt", 4*kb, time.Time{})

	findings := run(t, e, config.Config{}, small).findings()

	var items []safedelete.Item

	for _, f := range findings {
		if f.Path != keep {
			items = append(items, item(e, f))
		}
	}

	require.Len(t, items, 2)

	results, err := safedelete.New(e).Execute(context.Background(), items, nil)
	require.NoError(t, err)

	for _, r := range results {
		assert.Equal(t, safedelete.OutcomeTrashed, r.Outcome, r.Item.Finding.Path)
	}

	assert.NoFileExists(t, movie)
	assert.NoFileExists(t, report)
	assert.FileExists(t, e.HomePath(".Trash", "trip.mov"))
	assert.FileExists(t, e.HomePath(".Trash", "report.pdf"))
	assert.FileExists(t, keep)
	assert.FileExists(t, notes)

	log, err := os.ReadFile(safedelete.LogPath(e))
	require.NoError(t, err)
	assert.Contains(t, string(log), `"module":"large"`)
	assert.Contains(t, string(log), `"result":"trashed"`)
}

func TestFileChangedSinceTheScanIsLeftAlone(t *testing.T) {
	e := envtest.New(t)
	movie := file(t, e, "Movies/trip.mov", 128*kb, time.Time{})

	findings := run(t, e, config.Config{}, small).findings()
	require.Len(t, findings, 1)

	// Replaced by another file of the same name.
	require.NoError(t, os.Rename(movie, movie+".old"))
	file(t, e, "Movies/trip.mov", 128*kb, time.Time{})

	check := safedelete.New(e).Plan([]safedelete.Item{item(e, findings[0])})[0]
	require.ErrorIs(t, check.Err, safedelete.ErrChanged)
}

func TestParseLsof(t *testing.T) {
	out := []byte("p100\ncQuickTime Player\nfcwd\nD0x1000010\ni2\nftxt\nD0x100000f\ni42\n" +
		"p200\ncPreview\nf3\nD0x100000f\ni42\nf4\nD0x100000f\ni43\nf5\ni44\nfbad\nDzz\ni45\n")

	open := parseLsof(out)
	assert.Equal(t, map[fileKey]string{
		{dev: 0x1000010, ino: 2}:  "QuickTime Player",
		{dev: 0x100000f, ino: 42}: "QuickTime Player",
		{dev: 0x100000f, ino: 43}: "Preview",
	}, open, "the first holder wins; a file without a device is not guessed")
}

func TestInScope(t *testing.T) {
	cases := map[string]bool{
		"Movies/a.mov":                        true,
		"a.iso":                               true,
		"Documents/Library/a.zip":             true, // only the home folder's library is skipped
		"Documents/My App.app.zip":            true,
		"Library/a.zip":                       false,
		"Applications/a.dmg":                  false,
		".a.zip":                              false,
		"Documents/.hidden/a.zip":             false,
		"Documents/a.APP/Contents/x":          false,
		"Documents/x.photoslibrary/a":         false,
		"Documents/node_modules/a":            false,
		"go/pkg/mod/x":                        false,
		"go/src/x":                            true,
		"Dropbox (Personal)/a.mov":            false,
		"":                                    false,
		".":                                   false,
		"../a.mov":                            false,
		"Movies//a.mov":                       false,
		"/Users/test/a.mov":                   false,
		"Documents/Backups.backupdb/x/a.mov":  false,
		"Documents/Thesis.pages/Data/big.mov": false,
	}

	for rel, want := range cases {
		assert.Equal(t, want, inScope(rel), rel)
	}
}

func TestKinds(t *testing.T) {
	cases := map[string]Kind{
		"a.MOV": KindVideo, "a.mkv": KindVideo, "b.tar.gz": KindArchive, "c.zip": KindArchive,
		"d.dmg": KindDiskImage, "e.iso": KindDiskImage, "f.pkg": KindInstaller, "g.xip": KindInstaller,
		"h.pdf": KindOther, "noext": KindOther,
	}

	for name, want := range cases {
		assert.Equal(t, want, kindOf(name), name)
	}

	for _, k := range Kinds {
		assert.NotEmpty(t, k.String())
		assert.LessOrEqual(t, len(k.Short()), 7)
	}
}

func TestSettings(t *testing.T) {
	sizes := map[string]int64{
		"100MB": 100_000_000, "1.5 GB": 1_500_000_000, "500m": 500_000_000, "2000": 2000, "10kB": 10_000,
		"1TB": 1_000_000_000_000, "3g": 3_000_000_000, "7b": 7,
	}
	for text, want := range sizes {
		got, err := ParseSize(text)
		require.NoError(t, err, text)
		assert.Equal(t, want, got, text)
	}

	for _, bad := range []string{"", "big", "-1MB", "MB", "1e30"} {
		_, err := ParseSize(bad)
		require.ErrorIs(t, err, ErrBadSetting, bad)
	}

	ages := map[string]time.Duration{
		"1y": year, "18m": 18 * month, "2 years": 2 * year, "6w": 42 * day, "90d": 90 * day, "1.5y": year * 3 / 2,
		"3mo": 3 * month,
	}
	for text, want := range ages {
		got, err := ParseAge(text)
		require.NoError(t, err, text)
		assert.Equal(t, want, got, text)
	}

	for _, bad := range []string{"", "1", "5minutes", "0d", "-1y", "y", "2000y"} {
		_, err := ParseAge(bad)
		require.ErrorIs(t, err, ErrBadSetting, bad)
	}

	s, err := Defaults().Apply(map[string]string{"min-size": "1GB"})
	require.NoError(t, err)
	assert.Equal(t, int64(1_000_000_000), s.MinSize)
	assert.Equal(t, year, s.OlderThan)

	_, err = Defaults().Apply(map[string]string{"colour": "red"})
	require.ErrorIs(t, err, ErrBadSetting)

	assert.Equal(t, "at least 100 MB, or not opened or changed for 1 year and at least 10 MB", Defaults().Describe())

	formats := map[time.Duration]string{
		year: "1 year", 2 * year: "2 years", year * 5 / 2: "2.5 years", 12 * year: "12 years",
		8 * month: "8 months", 21 * day: "3 weeks", 5 * day: "5 days", time.Hour: "0 days",
	}
	for d, want := range formats {
		assert.Equal(t, want, FormatAge(d))
	}

	shorts := map[time.Duration]string{
		year * 5 / 2: "2.5y", 12 * year: "12y", 8 * month: "8mo", 21 * day: "3w", 5 * day: "5d", time.Hour: "today",
	}
	for d, want := range shorts {
		assert.Equal(t, want, ShortAge(d))
	}

	assert.Equal(t, "1y", shortSetting(year))
	assert.Equal(t, "18m", shortSetting(18*month))
	assert.Equal(t, "45d", shortSetting(45*day))
}

func TestEscapePattern(t *testing.T) {
	for _, name := range []string{"plain.mov", "[a]*?.mov", `back\slash.mov`, "ü ñ.mov"} {
		root := core.Root{Path: "/x", Entries: []string{escapePattern(name)}}
		assert.True(t, root.Declares(name), name)
		assert.False(t, slices.ContainsFunc([]string{"other.mov", "a.mov"}, root.Declares), name)
	}
}

// Program code is recognized without reading a file: by its name, by
// the permission to run it where its name says nothing else, and by
// the content type Spotlight records.
func TestProgramCodeIsRecognizedWithoutReading(t *testing.T) {
	e := envtest.New(t)

	executable := func(rel string) string {
		path := file(t, e, rel, 128*kb, longAgo)
		require.NoError(t, os.Chmod(path, 0o755))

		return path
	}

	executable("projects/build/tool")
	executable("projects/build/tool.bin")
	file(t, e, "projects/build/libfoo.so.1", 128*kb, longAgo)
	file(t, e, "projects/build/libbar.dylib", 128*kb, longAgo)
	file(t, e, "projects/build/program-without-a-name", 128*kb, longAgo) // Spotlight's content type

	movie := executable("Movies/from a camera card.mov") // every file executable on that card
	doc := file(t, e, "Documents/notes.bin", 128*kb, longAgo)

	assert.ElementsMatch(t, []string{movie, doc}, paths(run(t, e, config.Config{}, small).findings()))
}

func TestEnvironmentsAndSyncRootsAreRecognizedByTheirMarkers(t *testing.T) {
	e := envtest.New(t)

	for _, rel := range []string{
		"projects/api/.env-3.12/lib/data.bin", // hidden anyway
		"projects/api/py312/lib/data.bin",
		"projects/ml/envs/torch/lib/data.bin",
		"Work Files/data.bin",
	} {
		file(t, e, rel, 128*kb, longAgo)
	}

	envtest.Write(t, e.HomePath("projects", "api", "py312", "pyvenv.cfg"), 10)
	envtest.Mkdir(t, e.HomePath("projects", "ml", "envs", "torch", "conda-meta"))
	envtest.Write(t, e.HomePath("Work Files", ".dropbox"), 10)

	kept := file(t, e, "projects/api/data.bin", 128*kb, longAgo)

	res := run(t, e, config.Config{}, small)
	assert.Equal(t, []string{kept}, paths(res.findings()))

	// RuleFor agrees with the scan.
	f := res.files[0].Finding
	f.Path = e.HomePath("projects", "api", "py312", "lib", "data.bin")
	f.Stamp, _ = safedelete.Stamp(f.Path)
	assert.Empty(t, testModule().RuleFor(e, f).Roots)
}

func TestRuleForRefusesProgramCode(t *testing.T) {
	e := envtest.New(t)
	path := file(t, e, "Documents/tool", 128*kb, longAgo)

	findings := run(t, e, config.Config{}, small).findings()
	require.Len(t, findings, 1)

	// Made executable after the scan.
	require.NoError(t, os.Chmod(path, 0o755))

	assert.Empty(t, testModule().RuleFor(e, findings[0]).Roots)
}

// The scan reads no file's contents, with the real lsof and mdls too:
// every file's access time is left older than its modification time,
// which a read would move to now (APFS, and Linux with relatime).
func TestScanReadsNoFile(t *testing.T) {
	e := envtest.New(t)

	accessed := func(path string) time.Time {
		var st unix.Stat_t
		require.NoError(t, unix.Lstat(path, &st))

		return time.Unix(st.Atim.Unix())
	}

	stale := func(path string) {
		require.NoError(t, os.Chtimes(path, longAgo.AddDate(-1, 0, 0), longAgo))
	}

	// A read on this filesystem must show, or the test proves nothing.
	control := file(t, e, "control.bin", kb, longAgo)
	stale(control)

	_, err := os.ReadFile(control)
	require.NoError(t, err)

	if accessed(control).Before(longAgo) {
		t.Skip("reads do not update access times here")
	}

	rels := []string{
		"Movies/trip.mov", "Documents/report.pdf", "Downloads/tool", "Downloads/setup.dmg",
		"projects/app/node_modules/x/blob.bin", "Documents/tiny.txt",
	}
	all := make([]string, 0, len(rels))

	for _, rel := range rels {
		path := file(t, e, rel, 128*kb, longAgo)
		stale(path)
		all = append(all, path)
	}

	require.NoError(t, os.Chmod(e.HomePath("Downloads", "tool"), 0o755))

	m := New().(Module) //nolint:forcetypeassert // the module's own constructor
	m.reveal = nil

	res, err := scan(context.Background(), e, config.Config{}, small, m.probes(e), func(ui.ScanEvent) {})
	require.NoError(t, err)
	require.NotEmpty(t, res.files)

	for _, path := range all {
		assert.True(t, accessed(path).Before(longAgo), "%s was read by the scan", path)
	}
}
