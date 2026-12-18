package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

var (
	errNoLog      = errors.New("cannot open the removal log")
	errScanFailed = errors.New("disk on fire")
)

// flowFixture is a flow over real files in a sandbox, with a scan
// that reports them, so that a confirmed clean really removes them.
type flowFixture struct {
	t        *testing.T
	env      env.Env
	flow     *Flow
	findings []core.Finding
	scans    int
}

var testRules = []core.Rule{
	{
		ID: "caches", Title: "Application caches", Category: "System junk",
		Description: "Caches that applications rebuild.", Risk: core.RiskSafe, Disposal: core.DisposalPermanent,
		// As the junk module declares it: a folder there is named after
		// the application that owns it.
		OwnerByName: true,
	},
	{
		ID: "trash", Title: "Trash", Category: "System junk",
		Description: "Everything in the Trash.", Risk: core.RiskCaution, Disposal: core.DisposalPermanent,
		Caution: "Items in the Trash can no longer be put back.",
	},
	{
		ID: "browser", Title: "Browser cache", Category: "Browsers",
		Description: "Copies of pages.", Risk: core.RiskSafe, Disposal: core.DisposalPermanent,
	},
}

func newFlowFixture(t *testing.T) *flowFixture {
	t.Helper()

	e := envtest.New(t)
	x := &flowFixture{t: t, env: e}

	rules := make([]core.Rule, len(testRules))
	copy(rules, testRules)

	rules[0].Roots = []core.Root{{Path: e.HomePath("Library", "Caches")}}
	rules[1].Roots = []core.Root{{Path: e.HomePath(".Trash")}}
	rules[2].Roots = []core.Root{{Path: e.HomePath("Library", "Browser")}}

	x.add("caches", "Library/Caches/com.example.one", 300_000, "")
	x.add("caches", "Library/Caches/com.example.two", 200_000, "")
	x.add("trash", ".Trash/old.dmg", 500_000, "")
	x.add("browser", "Library/Browser/Default", 100_000, "Browser")

	x.flow = NewFlow(FlowConfig{
		Title: "Junk cleanup",
		Rules: rules,
		Scan: func(context.Context, func(ScanEvent)) ([]core.Finding, error) {
			x.scans++

			return x.findings, nil
		},
	}, Deps{Env: e, Engine: safedelete.New(e), Dark: true})

	return x
}

func (x *flowFixture) add(rule, rel string, size int, running string) {
	x.t.Helper()

	path := x.env.HomePath(filepath.FromSlash(rel))
	envtest.Write(x.t, filepath.Join(path, "blob"), size)

	stamp, err := safedelete.Stamp(path)
	require.NoError(x.t, err)

	risk := core.RiskSafe
	if rule == "trash" {
		risk = core.RiskCaution
	}

	x.findings = append(x.findings, core.Finding{
		Module: "test", RuleID: rule, Path: path, Size: int64(size), Files: 2,
		Risk: risk, Disposal: core.DisposalPermanent, RunningApp: running, Stamp: stamp,
	})
}

// scanned brings the flow to the review state.
func (x *flowFixture) scanned() *flowFixture {
	x.t.Helper()

	require.NotNil(x.t, x.flow.Init())
	x.flow.Update(scanDoneMsg{run: x.flow.run, findings: x.findings})
	require.Equal(x.t, stateReview, x.flow.state)

	return x
}

func (x *flowFixture) keys(names ...string) tea.Cmd {
	var cmd tea.Cmd

	for _, name := range names {
		_, cmd = x.flow.Update(press(name))
		cmd = checked(x.flow, cmd)
	}

	return cmd
}

// checked waits for a check the flow started, and hands its result over.
func checked(f *Flow, cmd tea.Cmd) tea.Cmd {
	if f.state != stateChecking {
		return cmd
	}

	var next tea.Cmd

	for _, msg := range settle(cmd) {
		if done, ok := msg.(checkDoneMsg); ok {
			_, next = f.Update(done)
		}
	}

	return next
}

func (x *flowFixture) view() string {
	return stripANSI(x.flow.View(80, 20))
}

// settle runs a command and everything batched inside it, and returns
// the messages produced.
func settle(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}

	msg := cmd()

	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return []tea.Msg{msg}
	}

	var out []tea.Msg
	for _, c := range batch {
		out = append(out, settle(c)...)
	}

	return out
}

func find[T any](msgs []tea.Msg) (T, bool) {
	for _, m := range msgs {
		if v, ok := m.(T); ok {
			return v, true
		}
	}

	var zero T

	return zero, false
}

func TestFlowScansWhenOpened(t *testing.T) {
	x := newFlowFixture(t)

	cmd := x.flow.Init()
	assert.Equal(t, stateScanning, x.flow.state)
	assert.Equal(t, "scanning", x.flow.Status())
	assert.Contains(t, x.view(), "SCANNING")
	assert.Contains(t, x.view(), "nothing is changed on disk")

	done, ok := find[scanDoneMsg](settle(cmd))
	require.True(t, ok)
	assert.Equal(t, 1, x.scans)

	x.flow.Update(done)
	assert.Equal(t, stateReview, x.flow.state)
	assert.Contains(t, x.flow.Status(), "scanned in")
}

func TestFlowShowsScanProgress(t *testing.T) {
	x := newFlowFixture(t)
	x.flow.Init()

	x.flow.progress.record(ScanEvent{Total: 10})
	x.flow.progress.record(ScanEvent{Done: 4, Total: 10, Current: "Application caches", Finding: &x.findings[0]})

	view := x.view()
	assert.Contains(t, view, "4 of 10 entries measured")
	assert.Contains(t, view, "Found 1 item, 300 kB so far")
	assert.Contains(t, view, "Application caches")
}

func TestFlowIgnoresAScanThatWasReplaced(t *testing.T) {
	x := newFlowFixture(t)
	x.flow.Init()

	stale := x.flow.run
	x.flow.Init() // a second scan starts

	x.flow.Update(scanDoneMsg{run: stale, findings: nil})
	assert.Equal(t, stateScanning, x.flow.state)
}

func TestFlowCancelsAScanOnEscape(t *testing.T) {
	x := newFlowFixture(t)

	var canceled bool

	x.flow.cfg.Scan = func(ctx context.Context, _ func(ScanEvent)) ([]core.Finding, error) {
		<-ctx.Done()

		canceled = true

		return nil, ctx.Err()
	}

	scan := x.flow.Init()
	back := x.keys("esc")

	_, isBack := back().(BackMsg)
	assert.True(t, isBack)

	settle(scan)
	assert.True(t, canceled)
}

func TestFlowReviewTree(t *testing.T) {
	x := newFlowFixture(t).scanned()

	view := x.view()
	assert.Contains(t, view, "◧ ▾ System junk")
	assert.Contains(t, view, "◼   ▸ Application caches")
	assert.Regexp(t, `◻   ▸ Trash\s+CAUTION\s+1 item`, view, "a badge stands at the right edge, against the measures")
	assert.Contains(t, view, "◻   ▸ Browser cache")
	assert.Contains(t, view, "≈ 500 kB   SELECTED 2 OF 4",
		"safe findings are preselected, caution and in-use ones are not")

	// Open the caches rule and look at an entry.
	x.keys("down", "enter", "down")

	view = x.view()
	assert.Contains(t, view, "com.example.one")
	assert.Contains(t, view, "Application caches · safe · removed permanently")
	assert.Contains(t, view, "~/Library/Caches/com.example.one")
	assert.Contains(t, view, "Caches that applications rebuild.")

	x.keys("space")
	assert.Contains(t, x.view(), "≈ 200 kB   SELECTED 1 OF 4", "the running total follows the selection")
}

func TestFlowDetailsExplainWhatIsNotPreselected(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.keys("G", "enter", "down") // Browser cache > Default
	view := x.view()
	assert.Regexp(t, `Default\s+IN USE\s+\d`, view)
	assert.Contains(t, view, "Browser is running and may be using this.")

	x.keys("g", "down", "down") // the Trash rule
	view = x.view()
	assert.Contains(t, view, "Trash · caution · removed permanently")
	assert.Contains(t, view, "Items in the Trash can no longer be put back.")
	assert.Contains(t, view, "~/.Trash")
}

func TestFlowFilter(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.keys("/")
	assert.True(t, x.flow.Capturing(), "letters now belong to the filter")

	x.keys("t", "w", "o")
	view := x.view()
	assert.Contains(t, view, "com.example.two")
	assert.NotContains(t, view, "com.example.one")
	assert.NotContains(t, view, "Browsers")
	assert.Contains(t, view, "/ two")

	x.keys("enter")
	assert.False(t, x.flow.Capturing())
	assert.Contains(t, x.view(), "filter: two")

	// Escape clears the filter first, and leaves the screen second.
	assert.Nil(t, x.keys("esc"))
	assert.Contains(t, x.view(), "Browsers")

	_, isBack := x.keys("esc")().(BackMsg)
	assert.True(t, isBack)
}

func TestFlowFilterCanBeAbandoned(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.keys("/", "q", "esc")

	assert.False(t, x.flow.Capturing())
	assert.Empty(t, x.flow.tree.Filter())
	assert.Contains(t, x.view(), "Browsers")
}

func TestFlowConfirmation(t *testing.T) {
	x := newFlowFixture(t).scanned()

	// Add the Trash rule (caution) through its row, and the in-use
	// browser entry through its own: a rule row does not take it.
	x.keys("down", "down", "space", "G", "space")
	assert.Contains(t, x.view(), "SELECTED 3 OF 4", "an entry in use is not taken along with its rule")

	x.keys("enter", "down", "space", "c")
	require.Equal(t, stateConfirm, x.flow.state)

	view := x.view()
	assert.Contains(t, view, "CLEAN 4 ITEMS · ≈ 1.1 MB")
	assert.Regexp(t, `Removed permanently\s+4 items\s+≈ 1\.1 MB`, view)
	assert.Contains(t, view, "! Trash: Items in the Trash can no longer be put back.")
	assert.Contains(t, view, "! In use right now: Browser.")
	assert.Contains(t, view, "y  CLEAN NOW")

	// Every entry that goes is named, with its size.
	assert.Regexp(t, `300 kB\s+~/Library/Caches/com\.example\.one`, view)
	assert.Regexp(t, `200 kB\s+~/Library/Caches/com\.example\.two`, view)
	assert.Regexp(t, `500 kB\s+~/\.Trash/old\.dmg`, view)
	assert.Regexp(t, `100 kB\s+in use\s+~/Library/Browser/Default`, view)

	// Declining changes nothing.
	x.keys("n")
	assert.Equal(t, stateReview, x.flow.state)
	assert.DirExists(t, x.findings[0].Path)
	assert.NoFileExists(t, safedelete.LogPath(x.env))

	// Neither does any key that is not "y".
	x.keys("c", "enter", "space", "j")
	assert.Equal(t, stateConfirm, x.flow.state)
	assert.DirExists(t, x.findings[0].Path)
}

func TestFlowDoesNotConfirmAnEmptySelection(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.keys("n", "c")
	assert.Equal(t, stateReview, x.flow.state)
}

func TestFlowCleansWhatWasConfirmed(t *testing.T) {
	x := newFlowFixture(t).scanned()

	cmd := x.keys("c", "y")
	require.Equal(t, stateCleaning, x.flow.state)
	assert.True(t, x.flow.Busy())
	assert.Contains(t, x.view(), "CLEANING")

	done, ok := find[cleanDoneMsg](settle(cmd))
	require.True(t, ok)

	x.flow.Update(done)
	require.Equal(t, stateSummary, x.flow.state)
	assert.False(t, x.flow.Busy())

	view := x.view()
	assert.Contains(t, view, "DONE · ≈")
	assert.Regexp(t, `Removed\s+2 items`, view)
	assert.Contains(t, view, "Log: ~/Library/Logs/broom/removals.jsonl")

	assert.NoDirExists(t, x.findings[0].Path)
	assert.NoDirExists(t, x.findings[1].Path)
	assert.DirExists(t, x.findings[2].Path, "the Trash entry was not selected")
	assert.DirExists(t, x.findings[3].Path, "the in-use entry was not selected")

	// Enter scans again.
	x.findings = x.findings[2:]
	x.keys("enter")
	assert.Equal(t, stateScanning, x.flow.state)
}

func TestFlowShowsWhatTheEngineWillLeaveAlone(t *testing.T) {
	x := newFlowFixture(t).scanned()

	// Between the scan and the confirmation one entry is replaced and
	// another disappears. The old directory is kept under another name,
	// so the new one cannot be given its inode number.
	require.NoError(t, os.Rename(x.findings[0].Path, x.findings[0].Path+".old"))
	envtest.Write(t, filepath.Join(x.findings[0].Path, "new"), 10)
	require.NoError(t, os.RemoveAll(x.findings[1].Path))

	x.keys("c")
	require.Equal(t, stateConfirm, x.flow.state)

	view := x.view()
	assert.Contains(t, view, "2 items will be left alone")
	assert.Contains(t, view, "changed since the scan")
	assert.Contains(t, view, "already gone")
	assert.Contains(t, view, "Nothing left to clean.")

	assert.Nil(t, x.keys("y"), "there is nothing to say yes to")
	assert.FileExists(t, filepath.Join(x.findings[0].Path, "new"))
}

func TestFlowSummaryListsFailures(t *testing.T) {
	x := newFlowFixture(t).scanned()

	item := safedelete.Item{Rule: x.flow.rules["caches"], Finding: x.findings[0]}

	x.flow.Update(cleanDoneMsg{results: []safedelete.Result{
		{Item: item, Outcome: safedelete.OutcomeRemoved, Freed: 300_000},
		{Item: item, Outcome: safedelete.OutcomeTrashed, Freed: 50_000},
		{Item: item, Outcome: safedelete.OutcomeSkipped, Err: safedelete.ErrVanished},
		{Item: item, Outcome: safedelete.OutcomeFailed, Err: safedelete.ErrNoAccess},
		{Item: item, Outcome: safedelete.OutcomeRefused, Err: safedelete.ErrChanged},
		{Item: item, Outcome: safedelete.OutcomeCanceled, Err: context.Canceled},
	}})

	view := x.view()
	assert.Contains(t, view, "FINISHED WITH PROBLEMS · ≈ 300 kB freed")
	assert.NotContains(t, view, "partly readable")
	assert.Regexp(t, `Removed\s+1 item`, view)
	assert.Regexp(t, `Trashed\s+1 item\s+≈ 50 kB now in the Trash`, view)
	assert.Regexp(t, `Skipped\s+1 item\s+already gone`, view)
	assert.Regexp(t, `Canceled\s+1 item`, view)
	assert.Regexp(t, `Failed\s+2 items`, view)
	assert.Contains(t, view, "~/Library/Caches/com.example.one · no access")
	assert.Contains(t, view, "Grant Full Disk Access to your terminal")
	assert.Contains(t, view, "~/Library/Caches/com.example.one · changed since the scan")
}

// An entry that holds another user's folder is marked so, and is not
// selected for the user; one that could be read only in part and was
// to go to the Trash cannot be ticked at all: the move refuses it.
func TestEntriesThatCannotGoWholeInTheList(t *testing.T) {
	x := newFlowFixture(t)
	x.findings[0].Access = core.AccessHeld
	x.findings[1].Access = core.AccessPartial
	x.findings[1].Disposal = core.DisposalTrash

	roots := GroupByRule(x.findings, x.flow.rules)
	held, trashed := roots[0].Children[0].Children[0], roots[0].Children[0].Children[1]

	assert.Equal(t, "another user's", held.Badge)
	assert.False(t, held.Checked)
	assert.True(t, held.Reserved)
	assert.False(t, held.Disabled, "the user may tick it")

	assert.Equal(t, "partly readable", trashed.Badge)
	assert.True(t, trashed.Disabled)
	assert.False(t, trashed.Checked)

	tree := NewTree(roots, NewTheme(false))
	tree.SelectSuggested()
	assert.False(t, held.Checked)
	assert.False(t, trashed.Checked)
}

// An entry that holds something locked is marked so and is not
// selected for the user; one that would go to the Trash and is another
// user's folder, or locked, itself cannot be ticked: it cannot move.
func TestLockedAndHeldTrashEntriesInTheList(t *testing.T) {
	x := newFlowFixture(t)
	x.findings[0].Access = core.AccessLocked
	x.findings[1].Access, x.findings[1].Disposal = core.AccessHeld, core.DisposalTrash

	roots := GroupByRule(x.findings, x.flow.rules)
	locked, held := roots[0].Children[0].Children[0], roots[0].Children[0].Children[1]

	assert.Equal(t, "locked", locked.Badge)
	assert.False(t, locked.Checked)
	assert.True(t, locked.Reserved)
	assert.False(t, locked.Disabled, "removed for good, the rest of it can go")

	assert.Equal(t, "another user's", held.Badge)
	assert.True(t, held.Disabled)

	x.findings[0].Disposal = core.DisposalTrash
	roots = GroupByRule(x.findings, x.flow.rules)
	assert.True(t, roots[0].Children[0].Children[0].Disabled, "a locked entry does not move")
}

// An entry that holds another user's folder fails as "another user's",
// its mark in the list, and Full Disk Access is not offered for it:
// it would not change who owns the folder.
func TestFlowSummaryCallsAHeldEntrySo(t *testing.T) {
	x := newFlowFixture(t).scanned()

	held := x.findings[0]
	held.Access = core.AccessHeld
	item := safedelete.Item{Rule: x.flow.rules["caches"], Finding: held}
	refused := fmt.Errorf("%w: %w", safedelete.ErrIncomplete, fmt.Errorf("%w: %w", safedelete.ErrNoAccess, unix.EACCES))

	x.flow.Update(cleanDoneMsg{results: []safedelete.Result{
		{Item: item, Outcome: safedelete.OutcomeFailed, Err: refused},
	}})

	view := x.view()
	assert.Contains(t, view, "~/Library/Caches/com.example.one · another user's")
	assert.NotContains(t, view, "Full Disk Access")
}

// An entry the scan could read only in part, which the system then
// refused, fails as "partly readable", as the list called it: not as
// "no access".
func TestFlowSummaryCallsAPartlyReadableEntrySo(t *testing.T) {
	x := newFlowFixture(t).scanned()

	partly := x.findings[0]
	partly.Access = core.AccessPartial
	item := safedelete.Item{Rule: x.flow.rules["caches"], Finding: partly}
	refused := fmt.Errorf("%w: %w", safedelete.ErrIncomplete, fmt.Errorf("%w: %w", safedelete.ErrNoAccess, unix.EPERM))

	x.flow.Update(cleanDoneMsg{results: []safedelete.Result{
		{Item: item, Outcome: safedelete.OutcomeFailed, Err: refused, Freed: 300_000},
	}})

	view := x.view()
	assert.Contains(t, view, "~/Library/Caches/com.example.one · partly readable")
	assert.NotContains(t, view, "no access")
	assert.Contains(t, view, "Grant Full Disk Access", "macOS privacy protection refused it")
}

// What file permissions refused (EACCES), Full Disk Access does not
// open: the summary says so instead of offering it.
func TestFlowSummaryOffersFullDiskAccessOnlyForPrivacyProtection(t *testing.T) {
	x := newFlowFixture(t).scanned()

	partly := x.findings[0]
	partly.Access = core.AccessPartial
	item := safedelete.Item{Rule: x.flow.rules["caches"], Finding: partly}
	refused := fmt.Errorf("%w: %w", safedelete.ErrIncomplete, fmt.Errorf("%w: %w", safedelete.ErrNoAccess, unix.EACCES))

	x.flow.Update(cleanDoneMsg{results: []safedelete.Result{
		{Item: item, Outcome: safedelete.OutcomeFailed, Err: refused},
	}})

	view := x.view()
	assert.NotContains(t, view, "Grant Full Disk Access")
	assert.Contains(t, view, "Closed by file permissions")
}

func TestFlowSummaryWhenNothingCouldRun(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.flow.Update(cleanDoneMsg{err: errNoLog})

	view := x.view()
	assert.Contains(t, view, "NOTHING WAS REMOVED")
	assert.Contains(t, view, "cannot open the removal log")
}

func TestFlowStopsACleanOnRequest(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.keys("c", "y")

	var canceled bool

	ctx, cancel := context.WithCancel(context.Background())
	x.flow.cancel = func() { canceled = true; cancel() }

	x.keys("q")
	assert.True(t, canceled)
	assert.Equal(t, stateCleaning, x.flow.state, "the screen waits for the engine to stop")
	require.Error(t, ctx.Err())
}

func TestFlowWithNothingFound(t *testing.T) {
	x := newFlowFixture(t)
	x.findings = nil
	x.scanned()

	assert.Contains(t, x.view(), "NOTHING TO CLEAN")
	assert.Nil(t, x.keys("c", "space", "/"))
	assert.False(t, x.flow.Capturing())

	x.keys("r")
	assert.Equal(t, stateScanning, x.flow.state)
}

func TestFlowShowsAScanError(t *testing.T) {
	x := newFlowFixture(t)
	x.flow.Init()
	x.flow.Update(scanDoneMsg{run: x.flow.run, err: errScanFailed})

	assert.Contains(t, x.view(), "THE SCAN FAILED")
}

func TestFlowViewsFitTheirAreaExactly(t *testing.T) {
	sizes := []struct{ width, height int }{{80, 20}, {50, 8}, {140, 40}, {200, 60}}

	states := map[string]func(x *flowFixture){
		"scanning": func(x *flowFixture) { x.flow.Init() },
		"review":   func(x *flowFixture) { x.scanned().keys("down", "enter", "down") },
		"filter":   func(x *flowFixture) { x.scanned().keys("/", "o") },
		"confirm":  func(x *flowFixture) { x.scanned().keys("c") },
		"cleaning": func(x *flowFixture) { x.scanned().keys("c", "y") },
		"summary": func(x *flowFixture) {
			x.scanned()
			x.flow.Update(cleanDoneMsg{})
		},
	}

	for name, prepare := range states {
		for _, size := range sizes {
			x := newFlowFixture(t)
			prepare(x)

			lines := strings.Split(x.flow.View(size.width, size.height), "\n")
			require.Len(t, lines, size.height, "%s at %dx%d", name, size.width, size.height)

			for _, line := range lines {
				require.Equal(t, size.width, StringWidth(line), "%s at %dx%d: %q", name, size.width, size.height, line)
			}
		}
	}
}

func TestFlowWideLayoutPutsDetailsBesideTheTree(t *testing.T) {
	x := newFlowFixture(t).scanned()
	x.keys("down")

	view := stripANSI(x.flow.View(140, 30))
	first, _, _ := strings.Cut(view, "\n")

	assert.Contains(t, first, "Application caches · safe", "details share the first row with the tree")
	assert.Regexp(t, `^  ◧ ▾ System junk\s+3 items    1\.0 MB    Application caches · safe`, first,
		"each stands inside its own margins of two cells, and nothing else sets them apart")
	assert.NotRegexp(t, `[▌│]`, view, "no line is drawn between the tree and the details")

	for line := range strings.SplitSeq(view, "\n") {
		if strings.Trim(line, "▔") != "" {
			assert.True(t, strings.HasSuffix(line, "  "), "the right margin stays free: %q", line)
		}
	}
}

func TestFlowFollowsTheTerminalBackground(t *testing.T) {
	x := newFlowFixture(t).scanned()
	require.True(t, x.flow.theme.Dark)

	x.flow.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	assert.False(t, x.flow.theme.Dark)
	assert.False(t, x.flow.tree.theme.Dark)
}

func TestFlowKeysDescribeEachState(t *testing.T) {
	x := newFlowFixture(t)

	helps := func() string {
		var out []string

		for _, group := range x.flow.Keys() {
			for _, b := range group {
				out = append(out, b.Help().Key+" "+b.Help().Desc)
			}
		}

		return strings.Join(out, ", ")
	}

	x.flow.Init()
	assert.Equal(t, "esc back", helps())

	x.scanned()

	for _, want := range []string{
		"space select", "enter expand", "/ filter", "c clean selected",
		"↑/k up", "↓/j down", "r scan again", "esc back",
	} {
		assert.Contains(t, helps(), want)
	}

	x.keys("/")
	assert.Equal(t, "enter keep filter, esc clear filter", helps())

	x.keys("esc", "c")
	assert.Equal(t, "y yes, clean, n/esc go back, ↑/k scroll the list up, ↓/j scroll the list down, "+
		"pgup page up, pgdn page down", helps())

	x.keys("y")
	assert.Equal(t, "esc stop", helps())

	x.flow.Update(cleanDoneMsg{})
	assert.Equal(t, "enter scan again, esc back", helps())
}

func TestGroupByRule(t *testing.T) {
	x := newFlowFixture(t)
	x.findings[1].Access = core.AccessNone
	x.findings[0].Access = core.AccessPartial

	roots := GroupByRule(x.findings, x.flow.rules)

	require.Len(t, roots, 2)
	assert.Equal(t, "System junk", roots[0].Label)
	assert.True(t, roots[0].Expanded)
	assert.Equal(t, "Browsers", roots[1].Label)

	caches := roots[0].Children[0]
	assert.Equal(t, "Application caches", caches.Label)
	assert.False(t, caches.Expanded)
	require.Len(t, caches.Children, 2)

	partly, blocked := caches.Children[0], caches.Children[1]
	assert.Equal(t, "com.example.one", partly.Label)
	assert.Equal(t, "partly readable", partly.Badge)
	assert.False(t, partly.Checked, "what cannot go whole is not ticked for the user")
	assert.True(t, partly.Reserved, "nor by selecting what is suggested")
	assert.False(t, partly.Disabled, "the user may tick it")

	tree := NewTree(roots, NewTheme(false))
	tree.SelectSuggested()
	assert.False(t, partly.Checked, "selecting what is suggested leaves it")
	assert.True(t, caches.Children[1].Disabled)

	assert.Equal(t, "no access", blocked.Badge)
	assert.True(t, blocked.Disabled)
	assert.False(t, blocked.Checked)

	trash := roots[0].Children[1]
	assert.Equal(t, "caution", trash.Badge)
	assert.True(t, trash.Children[0].Reserved)
	assert.False(t, trash.Children[0].Checked)

	inUse := roots[1].Children[0].Children[0]
	assert.Equal(t, "in use", inUse.Badge)
	assert.True(t, inUse.Reserved)
	assert.False(t, inUse.Checked)
}

// A finding a scan lists and that stays (it needs administrator rights,
// a place was not scanned, a folder is only listed) is a row without a
// box, which no key and no "select all" checks, even in a safe rule
// and with nothing else against it.
func TestARowThatStaysHasNoBox(t *testing.T) {
	x := newFlowFixture(t)
	x.findings[0].Stays = "needs admin rights"

	roots := GroupByRule(x.findings, x.flow.rules)
	stays := roots[0].Children[0].Children[0]

	assert.Equal(t, "needs admin rights", stays.Badge)
	assert.True(t, stays.Disabled)
	assert.False(t, stays.Checked)
	assert.True(t, stays.Reserved)

	tree := NewTree(roots, NewTheme(false))
	tree.SelectSuggested()
	assert.False(t, stays.Checked, "selecting what is suggested leaves it")

	tree.toggle(stays)
	assert.False(t, stays.Checked, "pointing at it checks nothing")

	tree.toggle(stays.parent)
	assert.False(t, stays.Checked, "nor does its rule")
}

// A rule that only lists (core.DisposalNone) says so, and its row
// counts toward no total: not its rule's, not its category's, not the
// tree's.
func TestARuleThatOnlyListsCountsTowardNothing(t *testing.T) {
	rule := core.Rule{
		ID: "listed", Title: "Listed", Category: "Models", Risk: core.RiskCaution, Caution: "Nothing.",
		Disposal: core.DisposalNone,
	}
	other := core.Rule{ID: "other", Title: "Other", Category: "Models", Risk: core.RiskSafe, Disposal: core.DisposalTrash}
	rules := map[string]core.Rule{rule.ID: rule, other.ID: other}

	findings := []core.Finding{
		{RuleID: rule.ID, Path: "/x/models", Size: 12_000_000, Risk: core.RiskCaution, Stays: "listed only"},
		{RuleID: other.ID, Path: "/x/other", Size: 1000, Risk: core.RiskSafe},
	}

	roots := GroupByRule(findings, rules)
	require.Len(t, roots, 1)

	listed := roots[0].Children[0]
	assert.Equal(t, "listed only", listed.Badge, "not caution")

	_, total, _, size := roots[0].Totals()
	assert.Equal(t, 1, total)
	assert.Equal(t, int64(1000), size)

	_, total, _, size = listed.Totals()
	assert.Zero(t, total)
	assert.Zero(t, size)

	assert.Equal(t, "nothing is moved", fate(rule, rule.Disposal))
	assert.Equal(t, "moved to Trash", fate(other, other.Disposal))
}

func TestThemeHelpers(t *testing.T) {
	assert.Equal(t, "abc  ", Fit("abc", 5))
	assert.Equal(t, "ab…", Fit("abcdef", 3))
	assert.Empty(t, Fit("abc", 0))
	assert.Equal(t, "a \n  ", Box([]string{"a"}, 2, 2))
	assert.Equal(t, []string{"one two", "three"}, Wrap("one two three", 8))
	assert.Nil(t, Wrap("text", 0))

	th := NewTheme(true)
	assert.Equal(t, "━━━━━─────", stripANSI(th.Bar(10, 0.5)))
	assert.Equal(t, "━━━━", stripANSI(th.Bar(4, 7)))
	assert.Empty(t, th.Bar(0, 1))
	assert.Equal(t, "───", stripANSI(th.Line(3)))
}

// The confirmation says what goes with an entry besides what its line
// names, when it does and only then: the images without a name an
// image of Docker's classic store is built on, and the pair of a
// simulator device.
func TestTheConfirmationSaysWhatGoesAlong(t *testing.T) {
	x := newFlowFixture(t)
	x.findings[0].Along = core.AlongParents
	x.findings[1].Along = core.AlongPair

	x.scanned()
	x.keys("c")

	view := x.view()
	assert.Contains(t, view, "Docker image is built on images without a name")
	assert.Contains(t, view, "simulator device is paired with another")

	plain := newFlowFixture(t)
	plain.scanned()
	plain.keys("c")

	view = plain.view()
	assert.NotContains(t, view, "images without a name")
	assert.NotContains(t, view, "paired")
}

func TestAlongLines(t *testing.T) {
	item := func(a core.Along) safedelete.Item { return safedelete.Item{Finding: core.Finding{Along: a}} }

	assert.Empty(t, AlongLines([]safedelete.Item{item(""), item("")}))
	assert.Equal(t, []string{
		"2 Docker images are built on images without a name: Docker removes those that no other image uses " +
			"along with them, and the list does not name them.",
		"1 simulator device may be paired with another (broom could not read the pairs): simctl would drop " +
			"the pair, and broom undo does not bring it back.",
	}, AlongLines([]safedelete.Item{item(core.AlongParents), item(core.AlongMaybePair), item(core.AlongParents)}))
}
