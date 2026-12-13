package startup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"howett.net/plist"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// flat joins what a screen says into one line, so that a sentence
// can be looked for wherever the screen wrapped it.
func flat(view string) string {
	return strings.Join(strings.Fields(view), " ")
}

const emptyDict = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict/>
</plist>
`

// empty writes a property list that defines nothing, as some
// applications leave behind, and returns its path.
func (f *fixture) empty(name, content string) string {
	f.t.Helper()

	path := f.env.HomePath("Library", "LaunchAgents", name+".plist")

	require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(f.t, os.WriteFile(path, []byte(content), 0o644))

	return path
}

func TestEmptyPropertyListsAreToldApartFromBrokenOnes(t *testing.T) {
	f := newFixture(t)

	f.empty("com.vendor.placeholder", emptyDict)
	f.empty("com.vendor.nobytes", "")

	binary, err := plist.Marshal(map[string]any{}, plist.BinaryFormat)
	require.NoError(t, err)
	f.empty("com.vendor.binary", string(binary))

	// Not empty: a dictionary with a key, and something that is no
	// property list at all.
	f.empty("com.vendor.onekey", plistHead+"<key>RunAtLoad</key><true/></dict></plist>")
	f.empty("com.vendor.garbage", "not a property list")

	// For all users: listed as empty, never offered.
	require.NoError(t, os.MkdirAll(f.env.SysPath("Library", "LaunchAgents"), 0o755))
	require.NoError(t, os.WriteFile(f.env.SysPath("Library", "LaunchAgents", "com.vendor.global.plist"),
		[]byte(emptyDict), 0o644))

	for _, name := range []string{"com.vendor.placeholder", "com.vendor.nobytes", "com.vendor.binary"} {
		item := f.item(name)

		assert.True(t, item.Empty, name)
		assert.Empty(t, item.Problem, name)
		assert.Equal(t, wordEmpty, item.Standing().Word, name)
		assert.Equal(t, ui.ToneWarn, item.Standing().Tone, name)
		assert.True(t, item.State.Known, "launchd was asked by the name of the file")
		assert.False(t, item.State.Loaded)
		assert.True(t, changeable(item), name)
		assert.False(t, item.Broken(), "empty is not broken: there is no program to be gone")
	}

	assert.False(t, f.item("com.vendor.onekey").Empty)
	assert.Equal(t, "the property list has no Label", f.item("com.vendor.onekey").Problem)
	assert.False(t, f.item("com.vendor.garbage").Empty)
	assert.Equal(t, wordUnreadable, f.item("com.vendor.garbage").Standing().Word)

	global := f.item("com.vendor.global")
	assert.True(t, global.Empty)
	assert.False(t, changeable(global))
	require.ErrorIs(t, f.plan(ActRemove, "com.vendor.global").Refused, errNotYours)
}

func TestAnEmptyPropertyListGoesToTheTrashAndNothingElseIsDone(t *testing.T) {
	f := newFixture(t)

	path := f.empty("com.vendor.placeholder", emptyDict)
	keep := f.healthy("com.example.keep")

	// It is not a job: there is nothing to switch off or on.
	for _, action := range []Action{ActDisable, ActEnable} {
		p := f.plan(action, "com.vendor.placeholder")
		require.ErrorIs(t, p.Refused, errEmptyOnly)
		assert.Empty(t, p.Steps)
		assert.Nil(t, p.Trash)
	}

	p := f.plan(ActRemove, "com.vendor.placeholder")
	require.NoError(t, p.Refused)
	assert.Empty(t, p.Steps, "nothing is loaded from it, so no command runs")
	require.NotNil(t, p.Trash)
	assert.Equal(t, RuleEmpty, p.Trash.Rule.ID)
	assert.Equal(t, core.DisposalTrash, p.Trash.Finding.Disposal)
	assert.Equal(t, core.RiskCaution, p.Trash.Finding.Risk)
	assert.False(t, p.Trash.Finding.Preselected())
	assert.Contains(t, p.Trash.Finding.Note, "launchd ignores it")

	res := f.do(ActRemove, "com.vendor.placeholder")
	require.NoError(t, res.Err)
	assert.Equal(t, "moved to the Trash", res.Outcome())

	assert.False(t, envtest.Exists(t, path))
	assert.True(t, envtest.Exists(t, f.env.HomePath(".Trash", "com.vendor.placeholder.plist")), "never removed for good")
	assert.True(t, envtest.Exists(t, keep))
	assert.Empty(t, f.sim.Changes(), "launchd was asked, never told")

	assert.Equal(t, []string{
		"start ~/Library/LaunchAgents/com.vendor.placeholder.plist",
		"done ~/Library/LaunchAgents/com.vendor.placeholder.plist -> trashed",
	}, f.logged())
	assert.Equal(t, RuleEmpty, f.log()[1].Rule)
}

func TestAnEmptyPropertyListIsLeftAloneWhileAJobOfItsNameIsLoaded(t *testing.T) {
	f := newFixture(t)

	// The agent was loaded, then its property list was emptied.
	path := f.empty("com.vendor.placeholder", emptyDict)
	f.load("com.vendor.placeholder", launchd.SimService{PID: 9})

	item := f.item("com.vendor.placeholder")
	assert.True(t, item.Empty)
	assert.True(t, item.State.Loaded)

	p := f.plan(ActRemove, "com.vendor.placeholder")
	require.ErrorIs(t, p.Refused, errEmptyLoaded)
	assert.Nil(t, p.Trash)
	assert.Empty(t, p.Steps, "and broom does not unload what it cannot read the definition of")

	// Loaded after the scan: the plan asks again.
	f.sim.Fail("print", 0)
	_, err := f.sim.Run(t.Context(), []string{"launchctl", "bootout", f.target("com.vendor.placeholder")})
	require.NoError(t, err)

	item = f.item("com.vendor.placeholder")
	require.False(t, item.State.Loaded)

	f.load("com.vendor.placeholder", launchd.SimService{PID: 10})

	p = f.worker().planAll(t.Context(), ActRemove, []Item{item})[0]
	require.ErrorIs(t, p.Refused, errEmptyLoaded)

	assert.True(t, envtest.Exists(t, path))
	assert.Empty(t, f.log())
}

func TestAnEmptyPropertyListIsNotOfferedOnAGuess(t *testing.T) {
	f := newFixture(t)

	// launchd cannot be asked.
	path := f.empty("com.vendor.placeholder", emptyDict)
	item := f.item("com.vendor.placeholder")

	f.sim.Fail("print", 1)

	p := f.worker().planAll(t.Context(), ActRemove, []Item{item})[0]
	require.ErrorIs(t, p.Refused, errStateUnknown)

	findings, err := f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)

	f.sim.Fail("print", 0)

	// A file name launchd could not be asked about.
	f.empty("my placeholder", emptyDict)

	odd := f.item("my placeholder")
	assert.True(t, odd.Empty)
	assert.False(t, odd.State.Known)
	require.ErrorIs(t, f.plan(ActRemove, "my placeholder").Refused, errEmptyUnnamed)

	// No longer empty: not what was listed.
	f.job(path, "com.vendor.placeholder", programKey("/bin/sh"))
	p = f.worker().planAll(t.Context(), ActRemove, []Item{item})[0]
	require.ErrorIs(t, p.Refused, errChanged)

	// Excluded in the configuration.
	excluded := f.empty("com.vendor.keep", emptyDict)
	f.cfg = config.Config{Exclude: []string{excluded}}
	require.ErrorIs(t, f.plan(ActRemove, "com.vendor.keep").Refused, errExcluded)

	assert.Empty(t, f.log())
}

func TestGenericScanOffersEmptyPropertyListsAsCaution(t *testing.T) {
	f := newFixture(t)

	free := f.empty("com.vendor.placeholder", emptyDict)
	f.empty("com.vendor.loaded", emptyDict)
	f.load("com.vendor.loaded", launchd.SimService{})
	f.agent("org.gone.helper", "/Applications/Gone.app/Contents/MacOS/helper")

	findings, err := f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	require.Len(t, findings, 2, "the empty one that is not loaded, and the broken one")

	got := findings[0]
	assert.Equal(t, free, got.Path)
	assert.Equal(t, RuleEmpty, got.RuleID)
	assert.Equal(t, core.RiskCaution, got.Risk)
	assert.Equal(t, core.DisposalTrash, got.Disposal)
	assert.False(t, got.Preselected(), "never preselected")
	assert.Equal(t, emptyNote, got.Note)
	assert.Equal(t, RuleBroken, findings[1].RuleID)

	// The engine accepts what each rule finds.
	rules := map[string]core.Rule{RuleBroken: brokenRule(f.env), RuleEmpty: emptyRule(f.env)}
	for _, finding := range findings {
		checks := f.engine.Plan([]safedelete.Item{{Rule: rules[finding.RuleID], Finding: finding}})
		require.NoError(t, checks[0].Err)
	}

	// Each rule is switched off on its own.
	f.cfg = config.Config{Rules: map[string]bool{RuleEmpty: false}}

	findings, err = f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, RuleBroken, findings[0].RuleID)
}

func TestEmptyPropertyListOnScreen(t *testing.T) {
	x := newScreenFixture(t)
	path := x.empty("com.vendor.placeholder", emptyDict)
	x.scanned()

	x.seek("com.vendor.placeholder")
	assert.Equal(t, wordEmpty, x.scr.tree.Current().Badge)

	view := x.view()
	assert.Contains(t, view, "com.vendor.placeholder · launch agent of yours · empty")
	assert.Contains(t, view, "! Empty: the file defines nothing, and launchd ignores it.")
	assert.Contains(t, view, "File    ~/Library/LaunchAgents/com.vendor.placeholder.plist")
	assert.Contains(t, view, "x moves it to the Trash.")
	assert.Contains(t, view, "leave an empty file on purpose")
	assert.NotContains(t, view, "By ", "an empty file names nobody")

	// Never selected for the user: select all takes it only because the
	// user asked for all; nothing is checked when the list opens.
	assert.Empty(t, x.scr.tree.Checked())

	// It cannot be disabled, and the screen says why.
	x.keys("d")
	assert.Contains(t, x.view(), "NOTHING TO DISABLE")
	assert.Contains(t, flat(x.view()), "an empty property list: launchd ignores it; it can only be moved to the Trash")
	x.keys("n")

	x.keys("x")
	require.Equal(t, stateConfirm, x.scr.state)

	view = x.view()
	assert.Contains(t, view, "MOVE 1 PROPERTY LIST TO THE TRASH")
	assert.Contains(t, view, "move to the Trash: ~/Library/LaunchAgents/com.vendor.placeholder.plist")
	assert.NotContains(t, view, "launchctl", "no command: nothing is loaded from an empty file")

	x.confirm()
	assert.Contains(t, x.view(), "DONE · 1 launch agent moved to the Trash")
	assert.False(t, envtest.Exists(t, path))
	assert.Empty(t, x.sim.Changes())
}

func TestEmptyPropertyListWithALoadedJobOnScreen(t *testing.T) {
	x := newScreenFixture(t)
	x.empty("com.vendor.placeholder", emptyDict)
	x.load("com.vendor.placeholder", launchd.SimService{PID: 3})
	x.scanned()

	x.seek("com.vendor.placeholder")

	view := flat(x.view())
	assert.Contains(t, view, "! A job of this name is loaded all the same: the file is left alone.")
	assert.Contains(t, view, "broom leaves this one alone.")

	x.keys("x")
	assert.Contains(t, x.view(), "NOTHING TO REMOVE")
	assert.Contains(t, x.view(), "a job of this name is loaded")
}

func TestEmptyPropertyListOnTheCommandLine(t *testing.T) {
	f := commandFixture(t)
	path := f.empty("com.vendor.placeholder", emptyDict)

	out, err := f.cli("", false)
	require.NoError(t, err)
	assert.Regexp(t, `(?m)^  empty\s+com\.vendor\.placeholder\s*$`, out)
	assert.Contains(t, out, "the file defines nothing; launchd ignores it")
	assert.Contains(t, out, "1 broken, 1 empty.")

	// Named by its file name: it has no label of its own.
	dry, err := f.cli("", false, "remove", "--dry-run", "com.vendor.placeholder")
	require.NoError(t, err)
	assert.Empty(t, ran(dry, "would run"))
	assert.Contains(t, dry, "would trash  ~/Library/LaunchAgents/com.vendor.placeholder.plist")
	assert.Contains(t, dry, "Dry run: 1 step for 1 launch agent would run. Nothing was changed.")
	assert.True(t, envtest.Exists(t, path))

	_, err = f.cli("", false, "disable", "--yes", "com.vendor.placeholder")
	require.ErrorIs(t, err, ErrNothingDone)

	out, err = f.cli("", false, "remove", "--yes", "com.vendor.placeholder")
	require.NoError(t, err)
	assert.Contains(t, out, "trashed      ~/Library/LaunchAgents/com.vendor.placeholder.plist")
	assert.False(t, envtest.Exists(t, path))
	assert.Empty(t, f.sim.Changes())
}

// The login items come from a store Apple does not document. The
// screen says so where the items are, not only in the documentation.
func TestTheSourceOfLoginItemsIsNamedAsUndocumented(t *testing.T) {
	x := newScreenFixture(t).scanned()

	x.seek("Example")

	view := x.view()
	assert.Contains(t, view, "From    the background items store of macOS (undocumented format)")

	x.seek("Login items")

	assert.Contains(t, flat(x.view()),
		"The list is read from the store System Settings uses; Apple does not document its format, "+
			"so it may be incomplete.")

	// A property list is read from the file anyone can open: no such remark.
	x.seek("com.example.updater")
	assert.NotContains(t, x.view(), "undocumented")
}
