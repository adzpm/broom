package junk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// fakeOpen stands in for lsof listing every open file: open maps files
// below the home folder to the process that holds each; failed makes
// it fail. It counts the looks.
func fakeOpen(t *testing.T, e env.Env, open map[string]string, failed bool) *int {
	t.Helper()

	before := openFilesFor

	t.Cleanup(func() { openFilesFor = before })

	looks := 0

	openFilesFor = func(env.Env) func(context.Context) (map[string]string, error) {
		return func(context.Context) (map[string]string, error) {
			looks++

			if failed {
				return nil, errNoOpenFiles
			}

			out := make(map[string]string)
			for rel, name := range open {
				out[e.HomePath(filepath.FromSlash(rel))] = name
			}

			return out, nil
		}
	}

	return &looks
}

// A log that a running program holds open is in use by that program,
// whatever its name: before this change it was selected, since no
// application of its name ran. So is a cache a background program
// holds open, a file in a folder of logs, and the debug symbols Xcode
// reads. lsof is asked once for the whole scan.
func TestWhatAProcessHoldsOpenIsInUse(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Logs/agent.log":                                  4096,
		"Library/Logs/quiet.log":                                  4096,
		"Library/Logs/Tool/today.log":                             4096,
		"Library/Logs/Toolbox/old.log":                            4096,
		"Library/Caches/com.example.daemon/db.sqlite":             4096,
		"Library/Caches/com.example.app/blob":                     4096,
		"Library/Developer/Xcode/DerivedData/App-abc/Index/store": 4096,
	})

	looks := fakeOpen(t, e, map[string]string{
		"Library/Logs/agent.log":                                  "agent",
		"Library/Logs/Tool/today.log":                             "tool",
		"Library/Caches/com.example.daemon/db.sqlite":             "daemon",
		"Library/Developer/Xcode/DerivedData/App-abc/Index/store": "sourcekit-lsp",
	}, false)

	found := run(t, e, config.Config{})

	for rule, held := range map[string]map[string]string{
		"user-logs":          {"agent.log": "agent", "Tool": "tool"},
		"user-caches":        {"com.example.daemon": "daemon"},
		"xcode-derived-data": {"App-abc": "sourcekit-lsp"},
	} {
		for label, by := range held {
			f := find(t, found, rule, label)
			assert.Equal(t, by, f.RunningApp, label)
			assert.False(t, f.Preselected(), label)
		}
	}

	for _, f := range []core.Finding{
		find(t, found, "user-logs", "quiet.log"), find(t, found, "user-logs", "Toolbox"),
		find(t, found, "user-caches", "com.example.app"),
	} {
		assert.True(t, f.Preselected(), "%s: a name that only starts like an open one is not open", f.Path)
	}

	assert.Equal(t, 1, *looks, "one look a scan")
}

// When lsof cannot be asked, an entry may be open: nothing that goes
// for good is selected, each is labeled as such (not as an
// application), and the scan says it once, as a warning.
func TestWithoutTheOpenFilesNothingIsSelected(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{
		"Library/Logs/agent.log":              4096,
		"Library/Caches/com.example.app/blob": 4096,
	})
	fakeOpen(t, e, nil, true)

	var warnings []string

	found, err := scan(context.Background(), e, config.Config{}, func(ui.ScanEvent) {},
		func(text string) { warnings = append(warnings, text) })
	require.NoError(t, err)
	require.NotEmpty(t, found)

	for _, f := range found {
		assert.False(t, f.Preselected(), f.Path)
		assert.Equal(t, core.OpenFilesUnknown, f.RunningApp, f.Path)
		assert.Equal(t, noteOpenFilesUnknown, f.Note, f.Path)
	}

	assert.Equal(t, []string{core.WarnOpenFilesUnknown}, warnings)

	// With an answer, no warning.
	fakeOpen(t, e, nil, false)

	warnings = nil
	_, err = scan(context.Background(), e, config.Config{}, func(ui.ScanEvent) {},
		func(text string) { warnings = append(warnings, text) })
	require.NoError(t, err)
	assert.Empty(t, warnings)
}

// A sandbox says what is open, or that nothing can be told, in its
// OpenFilesFile; without it nothing is open.
func TestASandboxSaysWhatIsOpen(t *testing.T) {
	e := envtest.New(t)
	log := e.HomePath("Library", "Logs", "agent.log")
	envtest.Write(t, log, 4096)

	open, err := openFilesFor(e)(context.Background())
	require.NoError(t, err)
	assert.Empty(t, open)

	rel, err := filepath.Rel(e.Root, log)
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(filepath.Join(e.Root, OpenFilesFile),
		[]byte(`{"open": {"`+filepath.ToSlash(rel)+`": "agent"}}`), 0o600))

	open, err = openFilesFor(e)(context.Background())
	require.NoError(t, err)
	assert.Equal(t, map[string]string{log: "agent"}, open)

	require.NoError(t, os.WriteFile(filepath.Join(e.Root, OpenFilesFile), []byte(`{"error": "lsof is gone"}`), 0o600))

	_, err = openFilesFor(e)(context.Background())
	require.ErrorIs(t, err, errSandboxOpenFiles)
}

// What goes to the Trash, and the files of Safari, which lsof is asked
// about by name, do not ask for every open file.
func TestOnlyWhatGoesForGoodAsksForTheOpenFiles(t *testing.T) {
	e := envtest.New(t)

	for _, s := range specs(e) {
		switch {
		case s.ID == "safari-history" || s.ID == "safari-cookies":
			assert.Nil(t, s.open, s.ID)
		case s.Disposal == core.DisposalPermanent && len(s.targets) > 0:
			assert.NotNil(t, s.open, s.ID)
			assert.NotNil(t, s.Guard, s.ID)
		default:
			assert.Nil(t, s.open, s.ID)
		}
	}
}

// Right before an entry goes, the guard looks again: a file opened
// since the scan keeps it, unless the scan already said it was in use
// and it was taken all the same. Without an answer it stays.
func TestTheGuardLooksAgainRightBeforeRemoval(t *testing.T) {
	e := envtest.New(t)
	log := e.HomePath("Library", "Logs", "agent.log")
	envtest.Write(t, log, 4096)

	rule := ruleByID(t, e, "user-logs")
	f := core.Finding{Path: log, RuleID: "user-logs"}

	fakeOpen(t, e, nil, false)
	require.NoError(t, rule.Guard(context.Background(), f))

	fakeOpen(t, e, map[string]string{"Library/Logs/agent.log": "agent"}, false)

	rule = ruleByID(t, e, "user-logs")
	require.EqualError(t, rule.Guard(context.Background(), f), "agent has it open: quit it first")

	f.RunningApp = "agent"
	require.NoError(t, rule.Guard(context.Background(), f), "taken knowing it was in use")

	fakeOpen(t, e, nil, true)

	rule = ruleByID(t, e, "user-logs")
	f.RunningApp = ""
	require.ErrorIs(t, rule.Guard(context.Background(), f), errMaybeOpen)
}

// The guard of the Electron rule still checks what it checked, before
// the open files.
func TestTheOpenCheckComesAfterARulesOwnGuard(t *testing.T) {
	e := envtest.New(t)
	fakeOpen(t, e, nil, false)

	rule := ruleByID(t, e, ruleElectron)
	err := rule.Guard(context.Background(), core.Finding{
		Path: e.HomePath("Library", "Application Support", "Slack", "Cache", "Cache_Data"),
	})
	require.ErrorIs(t, err, errNotCache)
}

// The interface asks right before the confirmation which of the
// checked entries are open now, once for all of them.
func TestTheFlowAsksWhatIsOpenBeforeTheConfirmation(t *testing.T) {
	e := envtest.New(t)
	looks := fakeOpen(t, e, map[string]string{"Library/Logs/agent.log": "agent"}, false)

	open, err := inUse(e)(context.Background(), []core.Finding{
		{RuleID: "user-logs", Path: e.HomePath("Library", "Logs", "agent.log")},
		{RuleID: "user-logs", Path: e.HomePath("Library", "Logs", "other.log")},
		{RuleID: "xcode-archives", Path: e.HomePath("Library", "Developer", "Xcode", "Archives", "x")},
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{e.HomePath("Library", "Logs", "agent.log"): "agent"}, open)
	assert.Equal(t, 1, *looks)
}

// The open paths are compared whole, by folder: a folder holds what
// lies below it and nothing else of a name that starts like it.
func TestOpenPathsAreMatchedByFolder(t *testing.T) {
	o := &openFiles{
		list: func(context.Context) (map[string]string, error) {
			return map[string]string{"/a/b/c": "p1", "/a/bc": "p2", "/a/b d/e": "p3"}, nil
		},
		now: time.Now,
	}

	for path, want := range map[string]string{
		"/a/b": "p1", "/a/b/c": "p1", "/a/bc": "p2", "/a/b d": "p3", "/a/b/c/d": "", "/a/x": "", "/a": "p1",
	} {
		got, err := o.holder(context.Background(), path, onceAScan)
		require.NoError(t, err)

		if want == "" {
			assert.Empty(t, got, path)
		} else {
			assert.NotEmpty(t, got, path)
		}
	}

	got, _ := o.holder(context.Background(), "/a/b", onceAScan)
	assert.Equal(t, "p1", got)
}

// The guard asks lsof again once its last answer is older than
// openFresh, and not for each entry before that: a clean of many
// entries asks about once a second, not once an entry.
func TestTheGuardAsksAgainOnlyWhenItsAnswerIsOld(t *testing.T) {
	now := envtest.Epoch
	looks := 0
	o := &openFiles{
		list: func(context.Context) (map[string]string, error) {
			looks++

			return map[string]string{}, nil
		},
		now: func() time.Time { return now },
	}
	guard := o.notHeldOpen(nil)
	f := core.Finding{Path: "/Users/test/Library/Logs/x.log"}

	for range 50 {
		require.NoError(t, guard(context.Background(), f))

		now = now.Add(openFresh / 100)
	}

	assert.Equal(t, 1, looks, "fifty entries within the freshness: one look")

	now = now.Add(openFresh)

	require.NoError(t, guard(context.Background(), f))
	assert.Equal(t, 2, looks, "an answer older than the freshness: asked again")

	require.NoError(t, guard(context.Background(), f))
	assert.Equal(t, 2, looks)
}

// The interface, which scans without a warning callback, shows the same
// reason on each entry, and it is translated, as the label is.
func TestTheInterfaceShowsWhyNothingWasSelected(t *testing.T) {
	e := envtest.New(t)
	tree(t, e, map[string]int{"Library/Logs/agent.log": 4096})
	fakeOpen(t, e, nil, true)

	f := find(t, run(t, e, config.Config{}), "user-logs", "agent.log")
	assert.Equal(t, core.WarnOpenFilesUnknown+".", f.Note)
	assert.Equal(t, core.OpenFilesUnknown, f.RunningApp)

	require.NoError(t, i18n.Set("ru"))
	t.Cleanup(func() { _ = i18n.Set(i18n.Source) })

	for _, english := range []string{f.Note, f.RunningApp, core.WarnOpenFilesUnknown} {
		shown := i18n.Text(english)
		assert.NotEqual(t, english, shown)
		assert.NotRegexp(t, `[A-Za-z]{4,}`, strings.ReplaceAll(shown, "broom", ""), shown)
	}
}

// unescapeName reads back every escape lsof writes in a name, and
// leaves what is not one as it is.
func TestLsofsEscapesAreReadBack(t *testing.T) {
	for printed, name := range map[string]string{
		`/a/plain name`:    "/a/plain name",
		`/a/new\nline`:     "/a/new\nline",
		`/a/tab\tx`:        "/a/tab\tx",
		`/a/back\\slash`:   `/a/back\slash`,
		`/a/\r\b\f`:        "/a/\r\b\f",
		`/a/\xd0\x96urnal`: "/a/Жurnal",
		`/a/\x41\\x41`:     `/a/A\x41`,
		`/a/\q unknown`:    `/a/\q unknown`,
		`/a/short\x4`:      `/a/short\x4`,
		`/a/not hex\xzz`:   `/a/not hex\xzz`,
		`/a/trailing\`:     `/a/trailing\`,
	} {
		assert.Equal(t, name, unescapeName(printed), printed)
	}
}
