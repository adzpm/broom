package diskusage

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
)

// row finds the entry at rel (relative to the measured place) and
// returns it with its folder.
func row(t *testing.T, res *Result, rel string) (*Dir, Row) {
	t.Helper()

	parent := res.find(filepath.Join(res.Path, filepath.Dir(rel)))
	require.NotNil(t, parent, rel)

	for _, r := range rows(parent, bySize) {
		if r.Name == filepath.Base(rel) {
			return parent, r
		}
	}

	t.Fatalf("no entry %s", rel)

	return nil, Row{}
}

func offer(t *testing.T, e env.Env, cfg config.Config, res *Result, rel string) (core.Finding, error) {
	t.Helper()

	parent, r := row(t, res, rel)

	return finding(e, cfg, trashRule(e), res, parent, r)
}

func TestTheRuleOnlyEverTrashes(t *testing.T) {
	e := envtest.New(t)
	rules := Module{}.Rules(e)

	require.Len(t, rules, 2)

	// The other rule removes snapshots, and covers no file: the engine
	// refuses anything handed to it under a rule without roots.
	snap := rules[1]
	assert.Equal(t, RuleSnapshots, snap.ID)
	assert.Empty(t, snap.Roots, "no file goes under the rule of snapshots")
	assert.Equal(t, core.RiskCaution, snap.Risk, "never preselected")
	assert.Contains(t, snap.Caution, "broom undo' cannot bring it back")

	r := rules[0]
	assert.Equal(t, RuleTrash, r.ID)
	assert.True(t, strings.HasPrefix(r.ID, ModuleID+"-"))
	assert.Equal(t, core.DisposalTrash, r.Disposal, "nothing permanent")
	assert.Equal(t, core.RiskCaution, r.Risk, "never preselected")
	assert.NotEmpty(t, r.Caution)
	assert.Contains(t, r.Caution, "broom undo")
	assert.False(t, r.RequiresAdmin)
	assert.Equal(t, []core.Root{{Path: e.Home}}, r.Roots, "the home folder; no other volume in a test")

	assert.Equal(t, 60, Module{}.Info().Order)
	assert.Equal(t, ModuleID, Module{}.Info().ID)
}

func TestScanOffersNothingToCleanOnItsOwn(t *testing.T) {
	e := homeFixture(t)

	findings, err := Module{}.Scan(context.Background(), moduleOptions(e), nil)
	require.NoError(t, err)
	assert.Empty(t, findings, "'broom clean' has nothing to take from the analyzer")
}

func TestFindingCarriesTheIdentityOfTheEntry(t *testing.T) {
	e := homeFixture(t)
	res := scan(t, e.Home)

	f, err := offer(t, e, config.Config{}, res, "Projects/app")
	require.NoError(t, err)

	stamp, err := safedelete.Stamp(e.HomePath("Projects", "app"))
	require.NoError(t, err)

	assert.Equal(t, stamp, f.Stamp)
	assert.Equal(t, e.HomePath("Projects", "app"), f.Path)
	assert.Equal(t, core.DisposalTrash, f.Disposal)
	assert.Equal(t, core.RiskCaution, f.Risk)
	assert.Equal(t, ModuleID, f.Module)
	assert.Equal(t, child(t, child(t, res.Root, "Projects"), "app").Size, f.Size)
	assert.Equal(t, core.AccessFull, f.Access)
}

func TestFindingRefusesWhatTheScanCannotVouchFor(t *testing.T) {
	e := homeFixture(t)
	res := scan(t, e.Home)

	t.Run("the folder being measured", func(t *testing.T) {
		_, err := finding(e, config.Config{}, trashRule(e), res, res.Root, Row{})
		require.ErrorIs(t, err, errTop)
	})

	t.Run("switched off in the configuration", func(t *testing.T) {
		_, err := offer(t, e, config.Config{Rules: map[string]bool{RuleTrash: false}}, res, "notes.txt")
		require.ErrorIs(t, err, errOff)
	})

	t.Run("a folder that gained an entry since the scan", func(t *testing.T) {
		envtest.Write(t, e.HomePath("Projects", "logs", "new.log"), 10)

		_, err := offer(t, e, config.Config{}, res, "Projects/logs")
		require.ErrorIs(t, err, errChanged)
	})

	t.Run("a file replaced since the scan", func(t *testing.T) {
		replacement := e.HomePath("notes.new")
		envtest.Write(t, replacement, 10)
		require.NoError(t, os.Rename(replacement, e.HomePath("notes.txt")))

		_, err := offer(t, e, config.Config{}, res, "notes.txt")
		require.ErrorIs(t, err, errChanged)
	})

	t.Run("an entry that is gone", func(t *testing.T) {
		require.NoError(t, os.Remove(e.HomePath("Movies", "film.mov")))

		_, err := offer(t, e, config.Config{}, res, "Movies/film.mov")
		require.ErrorIs(t, err, errVanished)
	})

	t.Run("marks of the scan", func(t *testing.T) {
		for flag, want := range map[uint8]error{flagDenied: errUnread, flagMount: errMount, flagAlias: errAlias} {
			d := &Dir{Name: "x", Parent: res.Root, Flags: flag}
			_, err := finding(e, config.Config{}, trashRule(e), res, res.Root, Row{Name: "x", Dir: d})
			require.ErrorIs(t, err, want)
		}

		f := &File{Name: "y", Flags: fileUnread}
		_, err := finding(e, config.Config{}, trashRule(e), res, res.Root, Row{Name: "y", File: f})
		require.ErrorIs(t, err, errUnread)
	})
}

func TestFindingRefusesTheSystemVolumeOutsideTheHomeFolder(t *testing.T) {
	e := homeFixture(t)
	tree(t, e.Root, map[string]int{"opt/tool/bin/tool": 100_000})

	res := scan(t, e.Root)

	_, err := offer(t, e, config.Config{}, res, "opt/tool")
	require.ErrorIs(t, err, errOutside, "the whole disk is measured, not acted on")

	f, err := offer(t, e, config.Config{}, res, "Users/test/notes.txt")
	require.NoError(t, err, "inside the home folder the whole-disk view acts like the home view")
	assert.Equal(t, e.HomePath("notes.txt"), f.Path)
}

func TestPartlyReadableFoldersSayTheirSizeIsALowerBound(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not stop root")
	}

	e := homeFixture(t)
	locked := e.HomePath("Projects", "app", "locked")
	envtest.Write(t, filepath.Join(locked, "x"), 10)
	require.NoError(t, os.Chmod(locked, 0))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	res := scan(t, e.Home)

	f, err := offer(t, e, config.Config{}, res, "Projects/app")
	require.NoError(t, err)
	assert.Equal(t, core.AccessPartial, f.Access)
	assert.Contains(t, f.Note, core.FullDiskAccessHint)

	_, err = offer(t, e, config.Config{}, res, "Projects/app/locked")
	require.ErrorIs(t, err, errUnread, "a folder of unknown size is not offered")
}

// TestTheEngineDecidesWhatMayGo hands the engine what the view would
// offer and checks its verdicts: the denylist wins over the rule.
func TestTheEngineDecidesWhatMayGo(t *testing.T) {
	e := homeFixture(t)
	tree(t, e.Home, map[string]int{
		"Pictures/Photos Library.photoslibrary/database/Photos.sqlite": 10_000,
		"Library/Keychains/login.keychain-db":                          1_000,
	})
	envtest.Symlink(t, e.HomePath("Documents"), e.HomePath("Desktop", "docs-link"))
	envtest.Mkdir(t, e.TrashDir())

	res := scan(t, e.Home)
	engine := safedelete.New(e)

	// The engine's own verdict, also on what the view refuses before
	// asking it (the module's refusals are tested on their own).
	verdict := func(rel string) error {
		t.Helper()

		path := e.HomePath(filepath.FromSlash(rel))
		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err, rel)

		f := core.Finding{
			Module: ModuleID, RuleID: RuleTrash, Path: path, Size: 1,
			Risk: core.RiskCaution, Disposal: core.DisposalTrash, Stamp: stamp,
		}

		checks := engine.Plan([]safedelete.Item{{Rule: trashRule(e), Finding: f}})
		require.Len(t, checks, 1)

		return checks[0].Err
	}

	for _, rel := range []string{
		".ssh",                                  // keys
		".ssh/id_ed25519",                       // keys
		"Library",                               // a folder that holds everything else
		"Library/Caches",                        // the same
		"Library/Keychains",                     // credentials
		"Documents",                             // the user's own files: the folder itself stays
		"Pictures/Photos Library.photoslibrary", // a library package
		".Trash",                                // the Trash itself
	} {
		err := verdict(rel)
		require.ErrorIs(t, err, safedelete.ErrProtected, rel)
		assert.True(t, strings.HasPrefix(safedelete.Explain(err), "protected: "), "the reason is shown: %s", rel)
	}

	for _, rel := range []string{
		"Documents/report.pdf", // inside the user's folders: Trash is allowed
		"Movies/film.mov",
		"Projects/app/build",
		"Desktop/docs-link", // the link goes; what it points to stays
		"notes.txt",
	} {
		require.NoError(t, verdict(rel), rel)
	}

	excluded := safedelete.New(e, safedelete.WithExclusions([]string{e.HomePath("Movies")}))
	f, err := offer(t, e, config.Config{}, res, "Movies/film.mov")
	require.NoError(t, err)
	require.ErrorIs(t, excluded.Plan([]safedelete.Item{{Rule: trashRule(e), Finding: f}})[0].Err,
		safedelete.ErrProtected, "an exclusion of the configuration holds")
}

func TestMovingToTheTrashEndToEnd(t *testing.T) {
	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())
	envtest.Symlink(t, e.HomePath("Documents"), e.HomePath("Desktop", "docs-link"))

	res := scan(t, e.Home)
	before := res.Root.Size

	picked := []string{"Projects/app/build", "Desktop/docs-link", "Documents/report.pdf"}
	items := make([]safedelete.Item, 0, len(picked))

	for _, rel := range picked {
		f, err := offer(t, e, config.Config{}, res, rel)
		require.NoError(t, err)

		items = append(items, safedelete.Item{Rule: trashRule(e), Finding: f})
	}

	results, err := safedelete.New(e).Execute(context.Background(), items, nil)
	require.NoError(t, err)

	for _, r := range results {
		require.Equal(t, safedelete.OutcomeTrashed, r.Outcome, "%s: %v", r.Item.Finding.Path, r.Err)
		assert.False(t, envtest.Exists(t, r.Item.Finding.Path))
		assert.True(t, envtest.Exists(t, r.TrashPath))
		assert.Equal(t, e.TrashDir(), filepath.Dir(r.TrashPath))

		parent, entry := row(t, res, strings.TrimPrefix(r.Item.Finding.Path, e.Home+"/"))
		assert.True(t, res.Moved(parent, entry, r.TrashPath))
	}

	assert.True(t, envtest.Exists(t, e.HomePath("Documents")), "the target of the link stays")
	assert.False(t, envtest.Exists(t, e.HomePath("Projects", "app", "build")))
	assert.Equal(t, before, res.Root.Size, "in the Trash, the space is still taken")

	log, err := os.ReadFile(safedelete.LogPath(e))
	require.NoError(t, err)
	assert.Contains(t, string(log), `"module":"diskusage"`)
	assert.Contains(t, string(log), `"rule":"diskusage-trash"`)
	assert.Contains(t, string(log), `"result":"trashed"`)
}

func moduleOptions(e env.Env) module.ScanOptions { return module.ScanOptions{Env: e} }

func TestTheViewLeavesConfigurationToTheOtherModules(t *testing.T) {
	e := homeFixture(t)
	envtest.Mkdir(t, e.TrashDir())
	tree(t, e.Home, map[string]int{
		".zshrc":                      100,
		".android/avd/pixel.img":      100_000,
		"Library/Containers/x/data":   100,
		"Library/Application Support": 0,
	})

	res := scan(t, e.Home)

	for rel, want := range map[string]error{
		"Library":                    errLibrary,
		"Library/Caches":             errLibrary,
		"Library/Caches/com.example": errLibrary,
		"Library/Containers/x":       errLibrary,
		".ssh":                       errHidden,
		".zshrc":                     errHidden,
		".android":                   errHidden,
		".Trash":                     errHidden,
	} {
		_, err := offer(t, e, config.Config{}, res, rel)
		require.ErrorIs(t, err, want, rel)

		_, _, err = Module{}.Resolve(context.Background(), moduleOptions(e), e.HomePath(filepath.FromSlash(rel)))
		require.ErrorIs(t, err, want, "the command line says the same: %s", rel)
	}

	// Inside a hidden folder, what is not configuration may go.
	_, err := offer(t, e, config.Config{}, res, ".android/avd")
	require.NoError(t, err)

	// The reason is on screen.
	assert.Contains(t, errLibrary.Error(), "~/Library")
	assert.Contains(t, errHidden.Error(), "hidden entries at the top of your home folder")
}
