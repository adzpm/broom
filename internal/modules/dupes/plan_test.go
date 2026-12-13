package dupes

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// trio is a home with one file in three copies: the oldest in
// ~/Documents, which stays, and two extra copies.
type trio struct {
	env                 env.Env
	engine              *safedelete.Engine
	content             []byte
	keeper, first, next string
	group               *Group
	removal             removal
}

func newTrio(t *testing.T) *trio {
	t.Helper()

	e := envtest.New(t)
	x := &trio{env: e, engine: safedelete.New(e), content: blob(1, size)}

	x.keeper = put(t, e.HomePath("Documents", "report.pdf"), x.content)
	x.first = put(t, e.HomePath("Downloads", "report (1).pdf"), x.content)
	x.next = put(t, e.HomePath("Desktop", "report copy.pdf"), x.content)

	age(t, x.keeper, 100)
	age(t, x.first, 10)
	age(t, x.next, 5)

	res := find(t, e, config.Config{})
	require.Len(t, res.Groups, 1)

	x.group = res.Groups[0]
	require.Equal(t, x.keeper, x.group.Keeper().Path)

	x.removal = plan(e, suggested(res.Groups))
	require.Len(t, x.removal.items, 2)

	return x
}

// run executes the planned removal and returns the outcome of each
// extra copy by path.
func (x *trio) run(t *testing.T) map[string]safedelete.Result {
	t.Helper()

	results, err := x.engine.Execute(context.Background(), x.removal.items, nil)
	require.NoError(t, err)

	out := make(map[string]safedelete.Result)
	for _, r := range results {
		out[r.Item.Finding.Path] = r
	}

	return out
}

// untouched checks that no copy went anywhere.
func (x *trio) untouched(t *testing.T) {
	t.Helper()

	assert.FileExists(t, x.first)
	assert.FileExists(t, x.next)
	assert.False(t, envtest.Exists(t, x.env.TrashDir()), "nothing was moved to the Trash")
}

func TestExtraCopiesGoToTheTrashAndOneStays(t *testing.T) {
	x := newTrio(t)

	for _, check := range x.engine.Plan(x.removal.items) {
		require.NoError(t, check.Err)
		assert.Equal(t, core.DisposalTrash, check.Item.Finding.Disposal)
	}

	results := x.run(t)

	for _, path := range []string{x.first, x.next} {
		assert.Equal(t, safedelete.OutcomeTrashed, results[path].Outcome)
		assert.NoFileExists(t, path)

		moved, err := os.ReadFile(results[path].TrashPath)
		require.NoError(t, err)
		assert.Equal(t, x.content, moved, "the Trash holds the copy, whole")
	}

	stays, err := os.ReadFile(x.keeper)
	require.NoError(t, err)
	assert.Equal(t, x.content, stays)

	// Everything that went is in the log, for 'broom undo'.
	log, err := os.ReadFile(safedelete.LogPath(x.env))
	require.NoError(t, err)
	assert.Contains(t, string(log), `"result":"trashed"`)
	assert.Contains(t, string(log), `"rule":"dupes-files"`)
	assert.NotContains(t, string(log), `"path":"`+x.keeper+`"`)
}

func TestTheRuleDeclaresOnlyTheExtraCopies(t *testing.T) {
	x := newTrio(t)
	rule := x.removal.rule

	assert.Equal(t, RuleID, rule.ID)
	assert.Equal(t, core.DisposalTrash, rule.Disposal)
	assert.Equal(t, core.RiskCaution, rule.Risk)
	assert.NotEmpty(t, rule.Caution)

	assert.Equal(t, []core.Root{
		{Path: x.env.HomePath("Downloads"), Entries: []string{"report (1).pdf"}},
		{Path: x.env.HomePath("Desktop"), Entries: []string{"report copy.pdf"}},
	}, rule.Roots)

	// Handed the copy that stays, or a bystander next to an extra copy,
	// under this very rule, the engine refuses.
	bystander := put(t, x.env.HomePath("Downloads", "thesis.docx"), blob(9, 1000))

	for path, want := range map[string]error{
		x.keeper:  safedelete.ErrOutsideRoot,
		bystander: safedelete.ErrNotDeclared,
	} {
		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err)

		item := safedelete.Item{Rule: rule, Finding: core.Finding{
			Module: ModuleID, RuleID: RuleID, Path: path, Disposal: core.DisposalTrash, Stamp: stamp,
		}}

		require.ErrorIs(t, x.engine.Plan([]safedelete.Item{item})[0].Err, want)

		results, err := x.engine.Execute(context.Background(), []safedelete.Item{item}, nil)
		require.NoError(t, err)
		assert.Equal(t, safedelete.OutcomeRefused, results[0].Outcome)
		assert.FileExists(t, path)
	}

	// Permanent removal is not on offer under this rule either.
	item := x.removal.items[0]
	item.Finding.Disposal = core.DisposalPermanent

	require.ErrorIs(t, x.engine.Plan([]safedelete.Item{item})[0].Err, safedelete.ErrBadDisposal)
}

func TestNamesAreDeclaredLiterally(t *testing.T) {
	e := envtest.New(t)
	content := blob(1, size)

	keeper := put(t, e.HomePath("keep", "a.bin"), content)
	extra := put(t, e.HomePath("x", `[a]*?\.bin`), content)
	lookalike := put(t, e.HomePath("x", "a123.bin"), blob(2, size))

	age(t, keeper, 10)

	res := find(t, e, config.Config{})
	require.Len(t, res.Groups, 1)

	out := plan(e, suggested(res.Groups))
	require.Len(t, out.items, 1)
	assert.Equal(t, extra, out.items[0].Finding.Path)

	engine := safedelete.New(e)
	require.NoError(t, engine.Plan(out.items)[0].Err, "the odd name itself is covered")

	stamp, err := safedelete.Stamp(lookalike)
	require.NoError(t, err)

	other := safedelete.Item{Rule: out.rule, Finding: core.Finding{
		Module: ModuleID, RuleID: RuleID, Path: lookalike, Disposal: core.DisposalTrash, Stamp: stamp,
	}}
	require.ErrorIs(t, engine.Plan([]safedelete.Item{other})[0].Err, safedelete.ErrNotDeclared,
		"a name the pattern characters would match is not")
}

// Every way the copy that stays, or an extra copy, can change between
// the scan and the move: the extra copies stay where they are, and
// the reason is one a person can read.
func TestRightBeforeTheMoveTheCopiesAreComparedAgain(t *testing.T) {
	cases := map[string]struct {
		change func(t *testing.T, x *trio)
		want   error
		// only is set when just the first extra copy is affected.
		only bool
	}{
		"the copy that stays is gone": {
			change: func(t *testing.T, x *trio) { t.Helper(); require.NoError(t, os.Remove(x.keeper)) },
			want:   errKeeperGone,
		},
		"the copy that stays was edited, same length": {
			change: func(t *testing.T, x *trio) {
				t.Helper()

				edited := append([]byte{}, x.content...)
				edited[size/3] ^= 0x01

				f, err := os.OpenFile(x.keeper, os.O_WRONLY, 0)
				require.NoError(t, err)

				_, err = f.WriteAt(edited[size/3:size/3+1], size/3)
				require.NoError(t, err)
				require.NoError(t, f.Close())

				// An edit that restores the modification time is still seen.
				age(t, x.keeper, 100)
			},
			want: errDiffers,
		},
		"the copy that stays was truncated": {
			change: func(t *testing.T, x *trio) { t.Helper(); require.NoError(t, os.Truncate(x.keeper, size/2)) },
			want:   errKeeperChanged,
		},
		"the copy that stays was replaced by a file with the same content": {
			change: func(t *testing.T, x *trio) {
				t.Helper()

				// Written next to the old one first, so that it cannot
				// be given the old one's inode number.
				put(t, x.keeper+".tmp", x.content)
				require.NoError(t, os.Remove(x.keeper))
				require.NoError(t, os.Rename(x.keeper+".tmp", x.keeper))
			},
			want: errKeeperChanged,
		},
		"the copy that stays is now a link to an extra copy": {
			change: func(t *testing.T, x *trio) {
				t.Helper()
				require.NoError(t, os.Remove(x.keeper))
				require.NoError(t, os.Symlink(x.first, x.keeper))
			},
			want: errKeeperChanged,
		},
		"the copy that stays is now another name of an extra copy": {
			change: func(t *testing.T, x *trio) {
				t.Helper()
				require.NoError(t, os.Remove(x.keeper))
				require.NoError(t, os.Link(x.first, x.keeper))
			},
			want: errKeeperChanged,
		},
		"the folder of the copy that stays is now a link that leads to an extra copy": {
			change: func(t *testing.T, x *trio) {
				t.Helper()

				// The path of the copy that stays now leads, through a
				// link in place of its folder, to an extra copy itself.
				alias := x.env.HomePath("alias")
				envtest.Mkdir(t, alias)
				require.NoError(t, os.Link(x.first, filepath.Join(alias, filepath.Base(x.keeper))))
				require.NoError(t, os.RemoveAll(filepath.Dir(x.keeper)))
				require.NoError(t, os.Symlink(alias, filepath.Dir(x.keeper)))
			},
			want: errKeeperChanged,
		},
		"the copy that stays cannot be read": {
			change: func(t *testing.T, x *trio) {
				t.Helper()

				if os.Getuid() == 0 {
					t.Skip("root reads everything")
				}

				require.NoError(t, os.Chmod(x.keeper, 0o000))
			},
			want: errKeeperDenied,
		},
		"an extra copy was edited, same length": {
			change: func(t *testing.T, x *trio) {
				t.Helper()

				f, err := os.OpenFile(x.first, os.O_WRONLY, 0)
				require.NoError(t, err)

				_, err = f.WriteAt([]byte{x.content[size-1] ^ 0x80}, size-1)
				require.NoError(t, err)
				require.NoError(t, f.Close())

				// With its modification time put back, the engine's own
				// check of the entry does not see the edit; the
				// comparison does.
				age(t, x.first, 10)
			},
			want: errDiffers,
			only: true,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			x := newTrio(t)

			tc.change(t, x)

			results := x.run(t)

			first := results[x.first]
			assert.Equal(t, safedelete.OutcomeRefused, first.Outcome)
			require.ErrorIs(t, first.Err, safedelete.ErrGuard)
			require.ErrorIs(t, first.Err, tc.want)
			assert.Equal(t, tc.want.Error(), safedelete.Explain(first.Err))
			assert.True(t, envtest.Exists(t, x.first))

			if tc.only {
				// The rest of the group is still identical to what stays.
				assert.Equal(t, safedelete.OutcomeTrashed, results[x.next].Outcome)
				assert.FileExists(t, x.keeper)

				return
			}

			// What stays is in doubt: the whole group is left alone.
			assert.Equal(t, safedelete.OutcomeRefused, results[x.next].Outcome)
			require.ErrorIs(t, results[x.next].Err, tc.want)
			x.untouched(t)
		})
	}
}

func TestAnExtraCopyReplacedSinceTheScanIsRefusedByTheEngine(t *testing.T) {
	x := newTrio(t)

	// The replacement exists before the original goes, so that it
	// cannot be given the original's inode number.
	put(t, x.first+".tmp", x.content)
	require.NoError(t, os.Remove(x.first))
	require.NoError(t, os.Rename(x.first+".tmp", x.first))

	results := x.run(t)

	assert.Equal(t, safedelete.OutcomeRefused, results[x.first].Outcome)
	require.ErrorIs(t, results[x.first].Err, safedelete.ErrChanged)
	assert.FileExists(t, x.first)
	assert.Equal(t, safedelete.OutcomeTrashed, results[x.next].Outcome)
}

// An extra copy written to since the scan is not the file the user
// saw: the engine's own check of the entry refuses it, before the
// comparison is even asked.
func TestAnExtraCopyWrittenToSinceTheScanIsRefusedByTheEngine(t *testing.T) {
	x := newTrio(t)

	f, err := os.OpenFile(x.first, os.O_WRONLY|os.O_APPEND, 0)
	require.NoError(t, err)

	_, err = f.WriteString("more")
	require.NoError(t, err)
	require.NoError(t, f.Close())

	results := x.run(t)

	assert.Equal(t, safedelete.OutcomeRefused, results[x.first].Outcome)
	require.ErrorIs(t, results[x.first].Err, safedelete.ErrChanged)
	assert.FileExists(t, x.first)
	assert.Equal(t, safedelete.OutcomeTrashed, results[x.next].Outcome)
	assert.FileExists(t, x.keeper)
}

func TestAnExtraCopyThatIsGoneIsSkipped(t *testing.T) {
	x := newTrio(t)

	require.NoError(t, os.Remove(x.first))

	results := x.run(t)

	assert.Equal(t, safedelete.OutcomeSkipped, results[x.first].Outcome)
	assert.Equal(t, safedelete.OutcomeTrashed, results[x.next].Outcome)
	assert.FileExists(t, x.keeper)
}

func TestTheGuardKnowsOnlyThePickedCopies(t *testing.T) {
	x := newTrio(t)

	err := x.removal.rule.Guard(context.Background(), core.Finding{Path: x.keeper})
	require.ErrorIs(t, err, errNotPicked)

	require.NoError(t, x.removal.rule.Guard(context.Background(), x.removal.items[0].Finding))

	// Canceled while comparing: an error, so the engine moves nothing.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	require.ErrorIs(t, x.removal.rule.Guard(ctx, x.removal.items[0].Finding), context.Canceled)
}

// A plan is only as good as the picks it is given. Picks that would
// take the copy that stays, or every copy of a group, are a bug of
// the caller, and the group is dropped whole.
func TestAPlanNeverTakesEveryCopyOfAGroup(t *testing.T) {
	x := newTrio(t)
	g := x.group
	keeper, first, next := g.Copies[g.Keep], g.Extras()[0], g.Extras()[1]

	for name, picks := range map[string][]pick{
		"the copy that stays is picked": {
			{group: g, extra: keeper, keeper: keeper},
		},
		"every copy is picked, each naming another as staying": {
			{group: g, extra: keeper, keeper: first},
			{group: g, extra: first, keeper: next},
			{group: g, extra: next, keeper: keeper},
		},
		"two picks disagree about what stays": {
			{group: g, extra: first, keeper: keeper},
			{group: g, extra: keeper, keeper: first},
		},
		"the copy that stays is not of the group": {
			{group: g, extra: first, keeper: &Copy{Path: x.env.HomePath("elsewhere")}},
		},
	} {
		out := plan(x.env, picks)

		assert.Empty(t, out.items, name)
		assert.Empty(t, out.rule.Roots, name)
	}

	// The same picks next to a sound group leave the sound one alone.
	content := blob(5, size)
	a := put(t, x.env.HomePath("a", "song.mp3"), content)
	b := put(t, x.env.HomePath("b", "song.mp3"), content)

	age(t, a, 50)

	res := find(t, x.env, config.Config{})
	require.Len(t, res.Groups, 2)

	picks := suggested(res.Groups)
	for _, g := range res.Groups {
		picks = append(picks, pick{group: g, extra: g.Keeper(), keeper: g.Extras()[0]})
	}

	assert.Empty(t, plan(x.env, picks).items)
	assert.Len(t, plan(x.env, suggested(res.Groups)).items, 3)
	assert.FileExists(t, b)
}

// The search never offers a copy inside a library package, synced
// storage or a folder of keys. Should a plan name one all the same,
// the engine's own protections refuse it: the second line.
func TestTheEngineRefusesProtectedPlacesWhateverThePlanSays(t *testing.T) {
	e := envtest.New(t)
	engine := safedelete.New(e)
	content := blob(1, size)

	keeper := put(t, e.HomePath("Documents", "photo.jpg"), content)

	for _, rel := range []string{
		"Pictures/Photos Library.photoslibrary/originals/photo.jpg",
		"Library/Mobile Documents/com~apple~CloudDocs/photo.jpg",
		".ssh/photo.jpg",
	} {
		path := put(t, e.HomePath(filepath.FromSlash(rel)), content)

		g := &Group{Size: size}

		for _, p := range []string{keeper, path} {
			stamp, err := safedelete.Stamp(p)
			require.NoError(t, err)

			g.Copies = append(g.Copies, &Copy{Path: p, Links: 1, Stamp: stamp})
		}

		out := plan(e, []pick{{group: g, extra: g.Copies[1], keeper: g.Copies[0]}})
		require.Len(t, out.items, 1)

		require.ErrorIs(t, engine.Plan(out.items)[0].Err, safedelete.ErrProtected, rel)

		results, err := engine.Execute(context.Background(), out.items, nil)
		require.NoError(t, err)
		assert.Equal(t, safedelete.OutcomeRefused, results[0].Outcome, rel)
		assert.FileExists(t, path)
	}
}

// Through the Module interface, which is what the command line uses,
// the copy that stays is chosen by the scan and not by the user. The
// rule as the module declares it covers nothing, before a scan and
// after it: handed the findings under it, the engine moves none. A
// copy goes only under the rule made for it, see RuleFor.
func TestTheModuleRuleCoversNothing(t *testing.T) {
	x := newTrio(t)
	m := New()

	cfg := config.Config{Duplicates: config.Duplicates{MinSize: 1}}

	// Progress is reported from several goroutines at once.
	var events atomic.Int64

	findings, err := m.Scan(context.Background(), module.ScanOptions{Env: x.env, Config: cfg},
		func(ui.ScanEvent) { events.Add(1) })
	require.NoError(t, err)
	assert.Positive(t, events.Load())

	// The findings are the extra copies, never the one that stays.
	require.Len(t, findings, 2)

	for _, f := range findings {
		assert.NotEqual(t, x.keeper, f.Path)
		assert.Equal(t, ModuleID, f.Module)
		assert.Equal(t, RuleID, f.RuleID)
		assert.Equal(t, core.DisposalTrash, f.Disposal)
		assert.Equal(t, core.RiskCaution, f.Risk)
		assert.False(t, f.Preselected())
		assert.Contains(t, f.Note, "~/Documents/report.pdf, which stays")
		assert.Contains(t, f.Note, "estimate")
		assert.Positive(t, f.Size)
	}

	rules := m.Rules(x.env)
	require.Len(t, rules, 1)
	assert.Equal(t, RuleID, rules[0].ID)
	assert.Equal(t, core.DisposalTrash, rules[0].Disposal)
	assert.Empty(t, rules[0].Roots)

	items := make([]safedelete.Item, 0, len(findings))
	for _, f := range findings {
		items = append(items, safedelete.Item{Rule: rules[0], Finding: f})
	}

	// A dry run and a real run agree: nothing goes.
	for _, check := range x.engine.Plan(items) {
		require.ErrorIs(t, check.Err, safedelete.ErrOutsideRoot)
	}

	results, err := x.engine.Execute(context.Background(), items, nil)
	require.NoError(t, err)

	for _, r := range results {
		assert.Equal(t, safedelete.OutcomeRefused, r.Outcome)
		require.ErrorIs(t, r.Err, safedelete.ErrOutsideRoot)
	}

	x.untouched(t)

	// Switched off in the configuration, the module finds nothing.
	cfg.Rules = map[string]bool{RuleID: false}

	findings, err = m.Scan(context.Background(), module.ScanOptions{Env: x.env, Config: cfg}, func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)
}

func TestModuleReportsFoldersWithoutAccess(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}

	x := newTrio(t)

	locked := x.env.HomePath("Pictures")
	put(t, filepath.Join(locked, "a.jpg"), x.content)
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	cfg := config.Config{Duplicates: config.Duplicates{MinSize: 1}}

	findings, err := New().Scan(context.Background(), module.ScanOptions{Env: x.env, Config: cfg},
		func(ui.ScanEvent) {})
	require.NoError(t, err)
	require.Len(t, findings, 3)

	denied := findings[2]
	assert.Equal(t, locked, denied.Path)
	assert.Equal(t, core.AccessNone, denied.Access)
	assert.Equal(t, core.FullDiskAccessHint, denied.Note)
	assert.False(t, denied.Selectable())
}

func TestModuleIdentity(t *testing.T) {
	info := New().Info()

	assert.Equal(t, "dupes", info.ID)
	assert.Equal(t, 40, info.Order)
	assert.NotEmpty(t, info.Title)
	assert.NotEmpty(t, info.Description)
}

// An extra copy in a subfolder of another extra copy's folder. Each
// is declared by its own folder, and the engine asks the first root
// that holds a path: the deeper folder has to come first.
func TestExtraCopiesInNestedFoldersAreMoved(t *testing.T) {
	e := envtest.New(t)
	engine := safedelete.New(e)

	extras := []string{
		"Downloads/a.bin",
		"Downloads/old/b.bin",
		"Downloads/old/older/c.bin",
		"Downloads/old stuff/d.bin",
		"Downloads/old/older/deep/down/e.bin",
	}

	want := make([]string, 0, len(extras))

	for i, rel := range extras {
		content := blob(uint64(i+1), size)

		age(t, put(t, e.HomePath("Documents", filepath.Base(rel)), content), 100)

		extra := put(t, e.HomePath(filepath.FromSlash(rel)), content)
		age(t, extra, 5)

		want = append(want, extra)
	}

	out := plan(e, suggested(find(t, e, config.Config{}).Groups))
	require.Len(t, out.items, len(extras))

	// A folder is declared before the folders above it.
	for i, root := range out.rule.Roots {
		for _, later := range out.rule.Roots[i+1:] {
			assert.False(t, within(later.Path, root.Path), "%s is declared after %s", later.Path, root.Path)
		}
	}

	for _, check := range engine.Plan(out.items) {
		require.NoError(t, check.Err, check.Item.Finding.Path)
	}

	results, err := engine.Execute(context.Background(), out.items, nil)
	require.NoError(t, err)

	for _, r := range results {
		assert.Equal(t, safedelete.OutcomeTrashed, r.Outcome, "%s: %v", r.Item.Finding.Path, r.Err)
	}

	for _, extra := range want {
		assert.NoFileExists(t, extra)
		assert.FileExists(t, e.HomePath("Documents", filepath.Base(extra)))
	}

	// A file that only shares a folder with them is still not covered.
	bystander := put(t, e.HomePath("Downloads", "old", "thesis.docx"), blob(99, 1000))

	stamp, err := safedelete.Stamp(bystander)
	require.NoError(t, err)

	item := safedelete.Item{Rule: out.rule, Finding: core.Finding{
		Module: ModuleID, RuleID: RuleID, Path: bystander, Disposal: core.DisposalTrash, Stamp: stamp,
	}}
	require.Error(t, engine.Plan([]safedelete.Item{item})[0].Err)
}

// hookCtx runs hook on a given call of Err. The comparison of the
// guard asks the context once per chunk, so the hook runs in the
// middle of the guard, on the goroutine of the engine.
type hookCtx struct {
	context.Context //nolint:containedctx // a test double

	calls, at int
	hook      func()
}

func (c *hookCtx) Err() error {
	c.calls++
	if c.calls == c.at {
		c.hook()
	}

	return c.Context.Err()
}

// The guard reads two whole files, which takes as long as it takes.
// A file saved over the extra copy meanwhile (write next to it, rename
// over it: what editors and sync clients do) was never compared with
// anything. The engine checks the entry again after the guard, and
// leaves the new file where it is.
func TestAFileSavedOverAnExtraCopyWhileItIsComparedIsNotMoved(t *testing.T) {
	x := newTrio(t)

	target := x.removal.items[0].Finding.Path
	edited := blob(7, size) // other content, same length

	ctx := &hookCtx{Context: context.Background(), at: 2}
	ctx.hook = func() {
		// Call 1 is the engine's own, before the item. Call 2 is the
		// guard's, with both files open and about to be compared.
		put(t, target+".tmp", edited)
		require.NoError(t, os.Rename(target+".tmp", target))
	}

	results, err := x.engine.Execute(ctx, x.removal.items, nil)
	require.NoError(t, err)
	require.GreaterOrEqual(t, ctx.calls, 2, "the save happened during the guard")

	first := results[0]
	require.Equal(t, target, first.Item.Finding.Path)

	assert.Equal(t, safedelete.OutcomeRefused, first.Outcome)
	require.ErrorIs(t, first.Err, safedelete.ErrChanged)
	assert.Empty(t, first.TrashPath)

	now, err := os.ReadFile(target)
	require.NoError(t, err, "the file that was saved over the extra copy is gone from its folder")
	assert.Equal(t, edited, now)

	// The rest of the run is not disturbed.
	assert.Equal(t, safedelete.OutcomeTrashed, results[1].Outcome)
	assert.FileExists(t, x.keeper)
}

// On the command line a copy goes under the rule RuleFor makes for
// it: for an extra copy the last scan reported, that copy alone, with
// the comparison against the copy that stays; for anything else, the
// rule that covers nothing.
func TestRuleForCoversOneReportedCopyAndNothingElse(t *testing.T) {
	x := newTrio(t)

	m, ok := New().(*Module)
	require.True(t, ok)

	assert.True(t, m.Info().Explicit, "the command line takes only what is named")

	cfg := config.Config{Duplicates: config.Duplicates{MinSize: 1}}
	scan := func() []core.Finding {
		findings, err := m.Scan(context.Background(), module.ScanOptions{Env: x.env, Config: cfg}, func(ui.ScanEvent) {})
		require.NoError(t, err)
		require.Len(t, findings, 2)

		return findings
	}

	// Before any scan nothing is covered.
	assert.Empty(t, m.RuleFor(x.env, x.removal.items[0].Finding).Roots)

	findings := scan()
	items := make([]safedelete.Item, 0, len(findings))

	for _, f := range findings {
		rule := m.RuleFor(x.env, f)

		assert.Equal(t, []core.Root{{Path: filepath.Dir(f.Path), Entries: []string{literal(filepath.Base(f.Path))}}},
			rule.Roots)
		assert.Equal(t, core.DisposalTrash, rule.Disposal)
		require.NotNil(t, rule.Guard)

		items = append(items, safedelete.Item{Rule: rule, Finding: f})
	}

	// The copy that stays, described as a finding by whoever: nothing.
	stamp, err := safedelete.Stamp(x.keeper)
	require.NoError(t, err)

	keeper := findings[0]
	keeper.Path, keeper.Stamp = x.keeper, stamp

	forged := map[string]core.Finding{"the copy that stays": keeper}

	stale := findings[0]
	stale.Stamp.Modified++
	forged["a finding that is out of date"] = stale

	other := findings[0]
	other.RuleID = "user-caches"
	forged["a finding of another rule"] = other

	bystander := findings[0]
	bystander.Path = x.env.HomePath("Documents", "thesis.docx")
	forged["a path the scan did not report"] = bystander

	for name, f := range forged {
		rule := m.RuleFor(x.env, f)
		assert.Empty(t, rule.Roots, name)
		assert.Nil(t, rule.Guard, name)

		check := x.engine.Plan([]safedelete.Item{{Rule: rule, Finding: f}})[0]
		require.Error(t, check.Err, name)
	}

	// A scan of another home says nothing about this one.
	assert.Empty(t, m.RuleFor(envtest.New(t), findings[0]).Roots)

	// The rule of one copy does not cover the other.
	crossed := safedelete.Item{Rule: m.RuleFor(x.env, findings[0]), Finding: findings[1]}
	require.Error(t, x.engine.Plan([]safedelete.Item{crossed})[0].Err)

	// With the copy that stays gone, the comparison holds both back.
	held := newTrio(t)

	hm, ok := New().(*Module)
	require.True(t, ok)

	hf, err := hm.Scan(context.Background(), module.ScanOptions{Env: held.env, Config: cfg}, func(ui.ScanEvent) {})
	require.NoError(t, err)

	heldItems := make([]safedelete.Item, 0, len(hf))
	for _, f := range hf {
		heldItems = append(heldItems, safedelete.Item{Rule: hm.RuleFor(held.env, f), Finding: f})
	}

	require.NoError(t, os.Remove(held.keeper))

	results, err := held.engine.Execute(context.Background(), heldItems, nil)
	require.NoError(t, err)

	for _, r := range results {
		assert.Equal(t, safedelete.OutcomeRefused, r.Outcome)
		require.ErrorIs(t, r.Err, errKeeperGone)
	}

	held.untouched(t)

	// Untouched, the named copies go and the oldest stays.
	results, err = x.engine.Execute(context.Background(), items, nil)
	require.NoError(t, err)

	for _, r := range results {
		assert.Equal(t, safedelete.OutcomeTrashed, r.Outcome, "%v", r.Err)
	}

	assert.FileExists(t, x.keeper)
}
