package ui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// These tests come from the independent review of the deletion path.
// Each one pins a behavior the review asked for.

func checkedLabels(x *flowFixture) []string {
	var labels []string

	for _, n := range x.flow.tree.Checked() {
		if f, ok := n.Data.(*core.Finding); ok {
			labels = append(labels, f.Label())
		}
	}

	return labels
}

// With a filter active, a group stands for the leaves the filter
// shows. What is not on screen is never checked, and the confirmation
// names every entry that goes.
func TestGroupToggleUnderAFilterTakesOnlyWhatIsShown(t *testing.T) {
	x := newFlowFixture(t)

	// Three more Trash items next to the fixture's old.dmg.
	x.add("trash", ".Trash/thesis-final.docx", 100_000, "")
	x.add("trash", ".Trash/family-photos", 100_000, "")
	x.add("trash", ".Trash/node_modules", 900_000, "")
	x.scanned()

	x.keys("n")
	require.Empty(t, x.flow.tree.Checked())

	// The user filters for the one thing they want gone...
	x.keys("/", "n", "o", "d", "e", "enter")

	view := x.view()
	require.Contains(t, view, "node_modules")
	require.NotContains(t, view, "thesis-final.docx")
	require.NotContains(t, view, "family-photos")
	require.NotContains(t, view, "old.dmg")
	assert.Regexp(t, `Trash\s+CAUTION\s+1 item\s+900 kB`, view, "a group row counts what is on screen")

	// ...moves to the "Trash" group row and presses space.
	x.keys("down", "space")
	require.Equal(t, "Trash", x.flow.tree.Current().Label)

	assert.Equal(t, []string{"node_modules"}, checkedLabels(x))

	// A second press unchecks it again, and nothing else.
	x.keys("space")
	assert.Empty(t, checkedLabels(x))

	x.keys("space", "c")
	require.Equal(t, stateConfirm, x.flow.state)

	confirm := x.view()
	assert.Contains(t, confirm, "CLEAN 1 ITEM")
	assert.Regexp(t, `900 kB\s+~/\.Trash/node_modules`, confirm)
	assert.NotContains(t, confirm, "thesis-final.docx")
}

// "a" and "n" under a filter leave alone what the filter hides.
func TestSelectSuggestedAndNoneUnderAFilterLeaveHiddenEntriesAlone(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.keys("n")
	x.keys("/", "t", "w", "o", "enter")
	require.NotContains(t, x.view(), "com.example.one")

	x.keys("a")
	assert.Equal(t, []string{"com.example.two"}, checkedLabels(x))

	// Check everything suggested, then clear only what a filter shows.
	x.keys("esc", "a")
	require.Equal(t, []string{"com.example.one", "com.example.two"}, checkedLabels(x))

	// (The filter also matches paths, and the test's own name is part
	// of the fixture path, so the dot matters.)
	x.keys("/", ".", "o", "n", "e", "enter", "n")
	assert.Equal(t, []string{"com.example.two"}, checkedLabels(x))
}

// A rule row never takes entries in use along: with one application
// running, the first press on a fully suggested group unchecks it.
func TestGroupToggleDoesNotTakeEntriesInUse(t *testing.T) {
	x := newFlowFixture(t)
	x.add("caches", "Library/Caches/com.example.running", 100_000, "Example")
	x.scanned()

	// System junk > Application caches
	x.keys("down")
	require.Equal(t, "Application caches", x.flow.tree.Current().Label)

	x.keys("space")
	assert.Empty(t, checkedLabels(x), "everything a group may decide for was checked: the press unchecks")

	x.keys("space")
	assert.Equal(t, []string{"com.example.one", "com.example.two"}, checkedLabels(x))

	// The entry in use is taken only on its own row.
	x.keys("enter", "down", "down", "down")
	require.Equal(t, "com.example.running", x.flow.tree.Current().Label)

	x.keys("space")
	assert.Contains(t, checkedLabels(x), "com.example.running")
}

// The confirmation names every entry, and scrolls when they do not fit.
func TestConfirmationListsEveryEntry(t *testing.T) {
	x := newFlowFixture(t)

	for i := range 30 {
		x.add("caches", "Library/Caches/com.example.n"+string(rune('a'+i%26))+string(rune('a'+i/26)), 1000, "")
	}

	x.scanned().keys("c")
	require.Equal(t, stateConfirm, x.flow.state)

	view := x.view()
	assert.Contains(t, view, "CLEAN 32 ITEMS")
	assert.Contains(t, view, "~/Library/Caches/com.example.one")
	assert.Regexp(t, `Showing 1 to \d+ of 32\.`, view)
	assert.NotContains(t, view, "com.example.ndb", "the last entry does not fit yet")

	x.keys("pgdown", "pgdown", "pgdown", "pgdown", "pgdown", "down", "down")

	view = x.view()
	assert.Regexp(t, `Showing \d+ to 32 of 32\.`, view)
	assert.Contains(t, view, "com.example.ndb")
	assert.Contains(t, view, "y  CLEAN NOW", "the keys stay on screen")

	x.keys("pgup", "pgup", "pgup", "pgup", "pgup", "up")
	assert.Contains(t, x.view(), "Showing 1 to")

	// Scrolling is not confirming.
	assert.Equal(t, stateConfirm, x.flow.state)
	assert.DirExists(t, x.findings[0].Path)
}

func TestConfirmationSaysWhereTrashedEntriesGo(t *testing.T) {
	x := newFlowFixture(t)

	// What goes to the Trash must not be in it already (the engine
	// refuses that): the rule is pointed at Downloads.
	rule := x.flow.rules["trash"]
	rule.Disposal = core.DisposalTrash
	rule.Roots = []core.Root{{Path: x.env.HomePath("Downloads")}}
	x.flow.rules["trash"] = rule
	x.add("trash", "Downloads/old.dmg", 500_000, "")
	x.findings[2] = x.findings[len(x.findings)-1]
	x.findings = x.findings[:len(x.findings)-1]
	x.findings[2].Disposal = core.DisposalTrash

	x.scanned().keys("down", "down", "space", "c")

	view := x.view()
	assert.Regexp(t, `Removed permanently\s+2 items`, view)
	assert.Regexp(t, `Moved to Trash\s+1 item`, view)
	assert.Regexp(t, `500 kB\s+to Trash\s+~/Downloads/old\.dmg`, view)
}

// An application started after the scan: its entries were never shown
// as in use, so they are left alone and the confirmation says why.
func TestEntriesOfAnApplicationStartedSinceTheScanAreLeftAlone(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.flow.deps.Env.Procs = env.StaticProcesses{{
		PID: 9, Path: "/Applications/One.app/Contents/MacOS/One", Name: "One", BundleID: "com.example.one",
	}}

	x.keys("c")
	require.Equal(t, stateConfirm, x.flow.state)

	view := x.view()
	assert.Contains(t, view, "CLEAN 1 ITEM")
	assert.Contains(t, view, "1 item will be left alone: its application was started since the scan")
	assert.NotContains(t, view, "~/Library/Caches/com.example.one")
	assert.Contains(t, view, "~/Library/Caches/com.example.two")
}

func TestConfirmationWarnsAboutAnOldScan(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.keys("c")
	assert.NotContains(t, x.view(), "minutes old")

	now := x.flow.deps.Env.Now()
	x.flow.deps.Env.Now = func() time.Time { return now.Add(25 * time.Minute) }

	assert.Contains(t, x.view(), "The scan is 25 minutes old.")
}

func TestEntriesHeldBackByTheScanAreSolo(t *testing.T) {
	x := newFlowFixture(t)
	x.add("caches", "Library/Caches/sometool", 100_000, "")
	x.findings[len(x.findings)-1].Risk = core.RiskCaution // the scan could not attribute it
	x.findings[len(x.findings)-1].Note = "Check what it is before selecting it."
	x.scanned()

	x.keys("down", "enter")
	assert.Regexp(t, `sometool\s+CHECK FIRST\s+\d`, x.view())

	x.keys("space", "space") // the rule row: off, then on
	assert.Equal(t, []string{"com.example.one", "com.example.two"}, checkedLabels(x))

	x.keys("down", "down", "down")
	require.Equal(t, "sometool", x.flow.tree.Current().Label)
	assert.Contains(t, x.view(), "Check what it is before selecting it.")
}

// A path too long for the confirmation loses its middle, not its end:
// two device backups in the same folder must not look alike.
func TestConfirmationKeepsTheEndOfLongPaths(t *testing.T) {
	x := newFlowFixture(t)

	x.add("trash", ".Trash/Library/Application Support/MobileSync/Backup/00008030-001C29E82E38802E", 100_000, "")
	x.add("trash", ".Trash/Library/Application Support/MobileSync/Backup/00008030-000A51DA3C22802E", 100_000, "")
	x.scanned()

	x.keys("n")
	x.keys("down", "down", "space", "c") // System junk > Application caches > Trash: take the group
	require.Equal(t, stateConfirm, x.flow.state)

	view := x.view() // 80 columns

	assert.Contains(t, view, "00008030-001C29E82E38802E")
	assert.Contains(t, view, "00008030-000A51DA3C22802E")
	assert.Regexp(t, `100 kB\s+~/\.Trash/Library/A\S*…\S*Backup/00008030-001C29E82E38802E`, view,
		"the beginning stays too")

	for line := range strings.SplitSeq(x.flow.View(80, 20), "\n") {
		assert.Equal(t, 80, StringWidth(line))
	}
}

// Entries checked before a filter was typed stay checked while hidden,
// and the confirmation names them.
func TestEntriesHiddenByAFilterAreNamedBeforeRemoval(t *testing.T) {
	x := newFlowFixture(t).scanned()

	x.keys("/", "t", "w", "o", "enter", "c")
	require.Equal(t, stateConfirm, x.flow.state)

	view := x.view()
	assert.Contains(t, view, "com.example.one")
	assert.Contains(t, view, "com.example.two")
}

func TestFitMiddle(t *testing.T) {
	const path = "~/Library/Application Support/MobileSync/Backup/00008030-001C29E82E38802E"

	assert.Equal(t, path, FitMiddle(path, 200), "what fits is left alone")
	assert.Equal(t, path, FitMiddle(path, StringWidth(path)))

	for _, width := range []int{60, 40, 20, 10, 3} {
		got := FitMiddle(path, width)

		assert.Equal(t, width, StringWidth(got), got)
		assert.True(t, strings.HasPrefix(got, "~"), got)
		assert.True(t, strings.HasSuffix(got, "E"), got)
		assert.Contains(t, got, "…")
	}

	assert.Contains(t, FitMiddle(path, 50), "001C29E82E38802E", "the end gets the larger share")
	assert.Equal(t, "~", FitMiddle(path, 1))
	assert.Empty(t, FitMiddle(path, 0))
	//nolint:gosmopolitan // the point of the case is characters two columns wide
	assert.Equal(t, "日本…ファイル", FitMiddle("日本語のとても長いファイル", 13), "wide characters count as two columns")
}

// From the integration review of main: a folder of the user's own,
// ~/orca, while an application called Orca runs. The engine accepts
// it for the Trash and the command line moves it; the plan every flow
// makes before its confirmation takes it too. A name is not
// ownership: the folder is not the application's, and nothing was
// started since the scan that owns it.
func TestAFolderNamedLikeARunningApplicationIsNotItsData(t *testing.T) {
	e := envtest.New(t, env.Proc{
		PID: 4242, Path: "/Applications/Orca.app/Contents/MacOS/Orca", Name: "Orca", BundleID: "com.stablyai.orca",
	})

	item := func(rule core.Rule, rel string) safedelete.Item {
		path := e.HomePath(filepath.FromSlash(rel))
		envtest.Write(t, filepath.Join(path, "workspaces", "notes.txt"), 4096)

		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err)

		return safedelete.Item{Rule: rule, Finding: core.Finding{
			Module: "test", RuleID: rule.ID, Path: path, Size: 4096, Files: 3,
			Risk: rule.Risk, Disposal: rule.Disposal, Stamp: stamp,
		}}
	}

	engine := safedelete.New(e)

	plan := func(it safedelete.Item) plan {
		require.NoError(t, engine.Plan([]safedelete.Item{it})[0].Err, "the engine itself accepts the entry")

		return makePlan(context.Background(), e, engine, checkInput{items: []safedelete.Item{it}}, nil)
	}

	// The rule of the disk usage analyzer: the home folder, to the Trash.
	// It names no owner and does not name its entries after one.
	own := core.Rule{
		ID: "diskusage-trash", Risk: core.RiskCaution, Caution: "x", Disposal: core.DisposalTrash,
		Roots: []core.Root{{Path: e.Home}},
	}

	for _, rel := range []string{"orca", "Documents/Orca", "Documents/com.stablyai.orca"} {
		p := plan(item(own, rel))
		require.Empty(t, p.refused, "%s: refused", rel)
		require.Len(t, p.items, 1, rel)
	}

	// A rule whose entries are named after their owner says so, and
	// there the name counts: the cache of an application that runs.
	caches := core.Rule{
		ID: "user-caches", Risk: core.RiskSafe, Disposal: core.DisposalPermanent, OwnerByName: true,
		Roots: []core.Root{{Path: e.HomePath("Library", "Caches")}},
	}

	for _, rel := range []string{"Library/Caches/com.stablyai.orca", "Library/Caches/Orca"} {
		p := plan(item(caches, rel))
		require.Len(t, p.refused, 1, rel)
		require.ErrorIs(t, p.refused[0].Err, errStarted, rel)
		assert.Empty(t, p.items, rel)
	}

	p := plan(item(caches, "Library/Caches/com.example.other"))
	assert.Len(t, p.items, 1, "the cache of an application that does not run goes")

	// And a rule that names its owner is held to that owner, whatever
	// its entries are called.
	owned := core.Rule{
		ID: "orca-data", Risk: core.RiskSafe, Disposal: core.DisposalPermanent,
		Roots: []core.Root{{Path: e.HomePath("Library", "Application Support")}},
		Apps:  []core.App{{Name: "Orca", BundleIDs: []string{"com.stablyai.orca"}}},
	}

	p = plan(item(owned, "Library/Application Support/Workspaces"))
	require.Len(t, p.refused, 1)
	require.ErrorIs(t, p.refused[0].Err, errStarted)

	// A rule whose entries lie in a folder named after their owner (the
	// caches of an Electron application, in its data folder) says which
	// folder: the name of that folder counts, not the entry's own.
	support := e.HomePath("Library", "Application Support")
	inFolder := core.Rule{
		ID: "electron-caches", Risk: core.RiskSafe, Disposal: core.DisposalPermanent, OwnerByName: true,
		Roots: []core.Root{{Path: support}},
		OwnerFolder: func(path string) string {
			rel, _ := filepath.Rel(support, path)

			return strings.Split(rel, string(filepath.Separator))[0]
		},
	}

	p = plan(item(inFolder, "Library/Application Support/orca/Code Cache"))
	require.Len(t, p.refused, 1)
	require.ErrorIs(t, p.refused[0].Err, errStarted)

	p = plan(item(inFolder, "Library/Application Support/Slack/Code Cache"))
	assert.Len(t, p.items, 1, "the cache of an application that does not run goes")

	// A rule that tells from the disk which process holds an entry
	// (Chromium's lock names one) is asked again too, whatever the names.
	held := inFolder
	held.HeldBy = func(path string, process func(int) (string, bool)) string {
		if filepath.Base(filepath.Dir(path)) != "discordptb" {
			return ""
		}

		name, _ := process(4242)

		return name
	}

	p = plan(item(held, "Library/Application Support/discordptb/Code Cache"))
	require.Len(t, p.refused, 1)
	require.ErrorIs(t, p.refused[0].Err, errStarted)

	p = plan(item(held, "Library/Application Support/Other/Code Cache"))
	assert.Len(t, p.items, 1)
}
