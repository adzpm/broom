package startup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// launchd knows a service by its label and by nothing else, and any
// file may claim any label. These tests are about the rule that
// follows: an action only ever reaches the service that the very
// file the user pointed at defines.

// userItem scans and returns the user's own agent with the label.
func (f *fixture) userItem(label string) Item {
	f.t.Helper()

	inv := f.scan()
	for i := range inv.Items {
		if inv.Items[i].Kind == KindUserAgent && inv.Items[i].Label == label {
			return inv.Items[i]
		}
	}

	f.t.Fatalf("no agent of the user %q in %v", label, labels(inv))

	return Item{}
}

// leftAlone checks that no action on the item is planned or carried
// out, for the given reason, and that launchd was told nothing.
func (f *fixture) leftAlone(item Item, why error) {
	f.t.Helper()

	for _, action := range []Action{ActDisable, ActEnable, ActRemove} {
		p := f.worker().planAll(f.t.Context(), action, []Item{item})[0]

		require.ErrorIs(f.t, p.Refused, why, "%s: %v", action.Verb(), p.Refused)
		assert.Empty(f.t, p.Steps, action.Verb())
		assert.Nil(f.t, p.Trash, action.Verb())

		results, err := f.worker().execute(f.t.Context(), []Plan{p}, nil)
		require.NoError(f.t, err)
		require.ErrorIs(f.t, results[0].Err, why)
	}

	assert.Empty(f.t, changes(f.sim), "launchd was told nothing")
	assert.Empty(f.t, f.log(), "and nothing was logged, because nothing ran")
	assert.True(f.t, envtest.Exists(f.t, item.Path), "the property list stays")
	assert.False(f.t, changeable(item), "it cannot even be selected")
	assert.Equal(f.t, wordClash, item.Standing().Word)
}

// A property list of the user that carries the label of Apple's Dock
// agent. Disabling "the user's agent" by label would disable and boot
// out the Dock, for every login to come.
func TestAFileWithTheLabelOfAnAppleAgentIsLeftAlone(t *testing.T) {
	f := newFixture(t)

	const dock = "com.apple.Dock.agent"

	// Apple's agent: under /System (counted, never listed), loaded and
	// running. Its file is not named after its label.
	dockPlist := f.job(f.env.SysPath("System", "Library", "LaunchAgents", "com.apple.Dock.plist"), dock,
		programKey("/System/Library/CoreServices/Dock.app/Contents/MacOS/Dock"))
	f.sim.Load(f.gui, dock, launchd.SimService{PID: 612, Path: dockPlist})

	// The user's file with the same label.
	f.program(exampleApp + "helper")
	mine := f.agent(dock, exampleApp+"helper")

	item := f.userItem(dock)
	assert.False(t, item.State.Loaded, "what is loaded comes from Apple's file, not from the user's")
	assert.Zero(t, item.State.PID)
	assert.Equal(t, dockPlist, item.Foreign)
	assert.Equal(t, []string{dockPlist}, item.Rivals)

	f.leftAlone(item, errLabelShared)

	assert.True(t, f.sim.IsLoaded(f.target(dock)), "the Dock is still loaded")
	assert.False(t, f.sim.IsDisabled(f.target(dock)), "and not disabled")
	assert.Contains(t, f.printed(dock), "path = "+dockPlist)
	assert.NotContains(t, f.printed(dock), mine)

	// The reason names the other file.
	p := f.plan(ActDisable, dock)
	assert.Contains(t, p.Refused.Error(), "/System/Library/LaunchAgents/com.apple.Dock.plist")
}

// printed is what the simulated launchd prints about a service.
func (f *fixture) printed(label string) string {
	f.t.Helper()

	out, err := f.sim.Run(f.t.Context(), []string{"launchctl", "print", f.target(label)})
	require.NoError(f.t, err)

	return out.Stdout
}

// Every other place a label can be defined in: one test per kind.
func TestALabelDefinedElsewhereIsLeftAlone(t *testing.T) {
	const label = "com.vendor.helper"

	cases := map[string]func(f *fixture) string{
		"an agent for all users": func(f *fixture) string {
			return f.job(f.env.SysPath("Library", "LaunchAgents", label+".plist"), label, programKey("/bin/sh"))
		},
		"a daemon": func(f *fixture) string {
			return f.job(f.env.SysPath("Library", "LaunchDaemons", "helperd.plist"), label, programKey("/bin/sh"))
		},
		"a daemon of Apple": func(f *fixture) string {
			return f.job(f.env.SysPath("System", "Library", "LaunchDaemons", "x.plist"), label, programKey("/bin/sh"))
		},
		"an agent Apple installs outside /System": func(f *fixture) string {
			return f.job(f.env.SysPath("Library", "Apple", "System", "Library", "LaunchAgents", "x.plist"), label,
				programKey("/bin/sh"))
		},
		"another file of the user": func(f *fixture) string {
			return f.job(f.env.HomePath("Library", "LaunchAgents", "copy of helper.plist"), label, programKey("/bin/sh"))
		},
		"an agent inside an application": func(f *fixture) string {
			return f.job(f.env.SysPath("Applications", "Vendor.app", "Contents", "Library", "LaunchAgents", "helper.plist"),
				label, "")
		},
		"an agent inside an application of the user": func(f *fixture) string {
			return f.job(f.env.HomePath("Applications", "Vendor.app", "Contents", "Library", "LaunchDaemons", "h.plist"),
				label, "")
		},
		"a background item macOS knows, wherever its application is": func(f *fixture) string {
			path := f.job(f.real("/opt/Vendor/Vendor.app/Contents/Library/LaunchAgents/helper.plist"), label, "")

			f.writeStore(18, userUUID,
				storeRecord{
					Type: typeApp, Disposition: registered, Identifier: "2.com.vendor.app", Name: "Vendor",
					URL: "file:///opt/Vendor/Vendor.app/",
				},
				storeRecord{
					Type: typeAgent, Disposition: on, Identifier: "8." + label, Name: "Vendor Helper",
					URL: "Contents/Library/LaunchAgents/helper.plist", Container: "2.com.vendor.app",
				})

			return path
		},
	}

	for name, other := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.program("/bin/sh")

			f.healthy(label)
			rival := other(f)

			item := f.userItem(label)
			assert.Equal(t, []string{rival}, item.Rivals)

			f.leftAlone(item, errLabelShared)

			assert.Contains(t, f.plan(ActDisable, label).Refused.Error(), showPath(f.env, rival),
				"the reason names the other file")
		})
	}
}

// A stale copy in the user's folder, whose program is gone, carries
// the label of a healthy agent installed for all users. Removing the
// "broken" copy by label would boot the healthy agent out.
func TestRemovingABrokenCopyDoesNotUnloadTheAgentOfAllUsers(t *testing.T) {
	f := newFixture(t)

	const label = "com.vendor.helper"

	f.program("/Library/Vendor/helper")
	global := f.job(f.env.SysPath("Library", "LaunchAgents", label+".plist"), label, programKey("/Library/Vendor/helper"))
	f.sim.Load(f.gui, label, launchd.SimService{PID: 77, Path: global})

	copyPath := f.job(f.env.HomePath("Library", "LaunchAgents", "old-helper.plist"), label,
		programKey("/Applications/Gone.app/Contents/MacOS/helper"))

	// By label, as 'broom startup remove com.vendor.helper --yes' does.
	out, err := f.cli("", false, "remove", "--yes", label)
	require.ErrorIs(t, err, ErrNothingDone)
	assert.Contains(t, out, "leave alone  "+label+": another property list defines the same label")
	assert.Contains(t, out, "/Library/LaunchAgents/"+label+".plist")

	assert.Empty(t, changes(f.sim))
	assert.True(t, f.sim.IsLoaded(f.target(label)), "the healthy agent of all users keeps running")
	assert.True(t, envtest.Exists(t, copyPath))

	// The agent for all users is shown as what it is: loaded, from its own file.
	inv := f.scan()
	for i := range inv.Items {
		if inv.Items[i].Kind == KindGlobalAgent {
			assert.Equal(t, wordRunning, inv.Items[i].Standing().Word)
		}
	}

	// Neither does the generic clean take the copy.
	findings, err := f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)
}

// What is loaded under the label must have come from this file, even
// when no other file is known to define the label.
func TestTheLoadedServiceMustComeFromThisFile(t *testing.T) {
	f := newFixture(t)

	// Loaded from a file in a place nothing looks in.
	f.healthy("com.example.elsewhere")
	f.sim.Load(f.gui, "com.example.elsewhere", launchd.SimService{PID: 5, Path: "/opt/tool/com.example.elsewhere.plist"})

	item := f.userItem("com.example.elsewhere")
	assert.False(t, item.State.Loaded)
	assert.Equal(t, "/opt/tool/com.example.elsewhere.plist", item.Foreign)
	assert.Empty(t, item.Rivals)

	f.leftAlone(item, errForeign)
	assert.Contains(t, f.plan(ActDisable, "com.example.elsewhere").Refused.Error(),
		"/opt/tool/com.example.elsewhere.plist")

	// Loaded, and launchd names no file at all.
	f.healthy("com.example.nowhere")
	f.sim.Load(f.gui, "com.example.nowhere", launchd.SimService{PID: 6, Path: "-"})
	f.sim.Load(f.gui, "com.example.nowhere", launchd.SimService{PID: 6})

	item = f.userItem("com.example.nowhere")
	assert.True(t, item.Unsourced)
	assert.False(t, item.State.Known, "nothing is known about this file's service")

	f.leftAlone(item, errUnsourced)

	// Loaded from this very file, reached by another spelling of its path.
	path := f.healthy("com.example.mine")
	f.sim.Load(f.gui, "com.example.mine", launchd.SimService{
		PID: 7, Path: filepath.Dir(path) + "/../LaunchAgents/com.example.mine.plist",
	})

	item = f.userItem("com.example.mine")
	assert.True(t, item.State.Loaded)
	assert.False(t, item.Clash())
	require.NoError(t, f.plan(ActDisable, "com.example.mine").Refused)
}

// A record of the store whose file is gone defines nothing: it does
// not keep an agent from being changed for ever.
func TestAStaleBackgroundItemIsNotARival(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.vendor.helper")
	f.writeStore(18, userUUID,
		storeRecord{
			Type: typeApp, Disposition: registered, Identifier: "2.com.vendor.app", Name: "Vendor",
			URL: "file:///Applications/Removed.app/",
		},
		storeRecord{
			Type: typeAgent, Disposition: on, Identifier: "8.com.vendor.helper", Name: "Vendor Helper",
			URL: "Contents/Library/LaunchAgents/helper.plist", Container: "2.com.vendor.app",
		},
		// What System Settings knows about this very file is not a rival either.
		storeRecord{
			Type: typeLegacyAgent, Disposition: on, Identifier: "8.com.vendor.helper", Name: "Vendor",
			URL: "file:///Users/test/Library/LaunchAgents/com.vendor.helper.plist",
		})

	item := f.userItem("com.vendor.helper")
	assert.Empty(t, item.Rivals)
	require.NoError(t, f.plan(ActDisable, "com.vendor.helper").Refused)
}

// The plan is made from what is there when it is made, and made again
// right before it runs: what appears in between is seen.
func TestARivalThatAppearsLaterIsSeen(t *testing.T) {
	f := newFixture(t)
	f.program("/bin/sh")

	path := f.healthy("com.vendor.helper")
	f.load("com.vendor.helper", launchd.SimService{PID: 3})

	item := f.userItem("com.vendor.helper")
	require.False(t, item.Clash())

	p := f.worker().planAll(t.Context(), ActDisable, []Item{item})[0]
	require.NoError(t, p.Refused)
	require.Len(t, p.Steps, 2)

	// After the scan, before the plan.
	rival := f.job(f.env.SysPath("Library", "LaunchAgents", "com.vendor.helper.plist"), "com.vendor.helper",
		programKey("/bin/sh"))

	require.ErrorIs(t, f.worker().planAll(t.Context(), ActDisable, []Item{item})[0].Refused, errLabelShared)

	// After the confirmation, before the run: the confirmed plan does not run.
	results, err := f.worker().execute(t.Context(), []Plan{p}, nil)
	require.NoError(t, err)
	require.ErrorIs(t, results[0].Err, errNotAsConfirmed)
	require.ErrorIs(t, results[0].Err, errLabelShared)
	assert.Empty(t, results[0].Steps)
	assert.Empty(t, changes(f.sim))
	assert.Empty(t, f.log())

	// The same when the service under the label was swapped meanwhile.
	require.NoError(t, os.Remove(rival))
	f.sim.Load(f.gui, "com.vendor.helper", launchd.SimService{PID: 9, Path: "/opt/other/helper.plist"})

	results, err = f.worker().execute(t.Context(), []Plan{p}, nil)
	require.NoError(t, err)
	require.ErrorIs(t, results[0].Err, errNotAsConfirmed)
	require.ErrorIs(t, results[0].Err, errForeign)
	assert.Empty(t, changes(f.sim))

	// And when the state merely changed, so that other commands would
	// be the right ones: not what was confirmed, so not run.
	f.sim.Load(f.gui, "com.vendor.helper", launchd.SimService{PID: 9, Path: path})
	_, err = f.sim.Run(t.Context(), []string{"launchctl", "bootout", f.target("com.vendor.helper")})
	require.NoError(t, err)

	before := len(changes(f.sim))

	results, err = f.worker().execute(t.Context(), []Plan{p}, nil)
	require.NoError(t, err)
	require.ErrorIs(t, results[0].Err, errNotAsConfirmed)
	assert.Len(t, changes(f.sim), before, "nothing ran")
}

// The confirmation is on screen; the file is rewritten in place.
// bootstrap names a file, and loads whatever the file says by then.
//
// The stamp of the engine tells a file that was written to (its size
// and its modification time are part of it). A rewrite that keeps the
// size and sets the time back passes for the same file by its stamp:
// then the bytes tell.
func TestEnableDoesNotLoadWhatTheFileWasRewrittenTo(t *testing.T) {
	rewrite := func(t *testing.T, path, body string) {
		t.Helper()

		file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0)
		require.NoError(t, err)

		_, err = file.WriteString(body)
		require.NoError(t, err)
		require.NoError(t, file.Close())
	}

	bodies := map[string]string{
		"another label": plistHead + "<key>Label</key><string>com.other.thing</string>\n" +
			programKey(exampleApp+"other") + "\n</dict>\n</plist>\n",
		"the same label, another program": plistHead + "<key>Label</key><string>com.example.sync</string>\n" +
			programKey(exampleApp+"other") + "\n</dict>\n</plist>\n",
	}

	for name, body := range bodies {
		for _, quiet := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, covering its tracks: %v", name, quiet), func(t *testing.T) {
				f := newFixture(t)
				f.program(exampleApp + "other")

				path := f.healthy("com.example.sync")
				f.sim.Disable(f.gui, "com.example.sync")

				p := f.plan(ActEnable, "com.example.sync")
				require.NoError(t, p.Refused)
				require.Equal(t, []string{
					"launchctl enable " + f.target("com.example.sync"),
					"launchctl bootstrap " + f.gui + " " + path,
				}, stepCommands(p), "bootstrap names exactly the file that was listed")

				before, err := os.Stat(path)
				require.NoError(t, err)

				if quiet {
					// The same number of bytes, and the old time put back.
					require.LessOrEqual(t, len(body), int(before.Size()))
					rewrite(t, path, body+strings.Repeat("\n", int(before.Size())-len(body)))
					require.NoError(t, os.Chtimes(path, before.ModTime(), before.ModTime()))

					stamp, err := safedelete.Stamp(path)
					require.NoError(t, err)
					require.Equal(t, p.Item.Stamp, stamp, "the same file as before, as far as its stamp tells")
				} else {
					rewrite(t, path, body)
				}

				results, err := f.worker().execute(t.Context(), []Plan{p}, nil)
				require.NoError(t, err)
				require.ErrorIs(t, results[0].Err, errNotAsConfirmed)
				require.ErrorIs(t, results[0].Err, errChanged)

				assert.Empty(t, changes(f.sim), "nothing ran")
				assert.False(t, f.sim.IsLoaded(f.target("com.other.thing")))
				assert.False(t, f.sim.IsLoaded(f.target("com.example.sync")))
				assert.True(t, f.sim.IsDisabled(f.target("com.example.sync")), "still disabled: not half of the plan")
			})
		}
	}
}

// tamper is a launchd that does something else than it was asked on
// one command, as a launchd that changed its mind, or a file that
// changed in the instant between the last look and the command.
type tamper struct {
	*launchd.Sim

	instead func(argv []string) (launchd.Output, bool)
}

func (r tamper) Run(ctx context.Context, argv []string) (launchd.Output, error) {
	if out, ok := r.instead(argv); ok {
		return out, nil
	}

	return r.Sim.Run(ctx, argv)
}

// After a bootstrap launchd is asked what it has under the label now.
func TestEnableChecksWhatWasLoaded(t *testing.T) {
	enable := func(t *testing.T, instead func(f *fixture, argv []string) (launchd.Output, bool)) (*fixture, Result) {
		t.Helper()

		f := newFixture(t)
		f.healthy("com.example.sync")
		f.sim.Disable(f.gui, "com.example.sync")

		f.mod = Module{runner: func(env.Env) launchd.Runner {
			return tamper{Sim: f.sim, instead: func(argv []string) (launchd.Output, bool) { return instead(f, argv) }}
		}}

		return f, f.do(ActEnable, "com.example.sync")
	}

	// As asked: loaded, from this file.
	f, res := enable(t, func(*fixture, []string) (launchd.Output, bool) { return launchd.Output{}, false })
	require.NoError(t, res.Err)
	assert.Contains(t, f.printed("com.example.sync"),
		"path = "+f.env.HomePath("Library", "LaunchAgents", "com.example.sync.plist"))

	// launchd says yes and loads nothing.
	_, res = enable(t, func(_ *fixture, argv []string) (launchd.Output, bool) {
		return launchd.Output{}, argv[1] == launchd.ActionBootstrap
	})
	require.ErrorIs(t, res.Err, errNotLoaded)
	assert.Contains(t, res.Outcome(), "failed")

	// Something else is under the label afterwards.
	_, res = enable(t, func(f *fixture, argv []string) (launchd.Output, bool) {
		if argv[1] != launchd.ActionBootstrap {
			return launchd.Output{}, false
		}

		f.sim.Load(f.gui, "com.example.sync", launchd.SimService{PID: 4, Path: "/opt/other/sync.plist"})

		return launchd.Output{}, true
	})
	require.ErrorIs(t, res.Err, errLoadedElsewhere)
}

// An agent limited to the background session lives in user/<uid>, not
// in gui/<uid>. It is shown as loaded, and it is not changed: broom
// only ever tells launchd about the graphical session.
func TestAnAgentOfTheBackgroundSessionIsShownAndLeftAlone(t *testing.T) {
	f := newFixture(t)

	const label = "org.oldtool.background"

	path := f.agent(label, "/Applications/OldTool.app/Contents/MacOS/helper",
		"<key>LimitLoadToSessionType</key><string>Background</string>")

	user := "user/" + strings.TrimPrefix(f.gui, "gui/")
	f.sim.Load(user, label, launchd.SimService{PID: 99, Path: path})

	item := f.userItem(label)
	assert.True(t, item.State.Loaded, "it runs, in the other session of the user")
	assert.Equal(t, 99, item.State.PID)
	assert.Equal(t, user, item.Session)
	assert.Equal(t, []string{"Background"}, item.Job.Sessions)
	assert.True(t, item.Broken())
	assert.False(t, changeable(item))

	for _, action := range []Action{ActDisable, ActEnable, ActRemove} {
		p := f.worker().planAll(t.Context(), action, []Item{item})[0]
		require.ErrorIs(t, p.Refused, errBackground, action.Verb())
	}

	// Broken, loaded there: its property list does not go to the Trash
	// behind the back of a loaded agent, by either way.
	findings, err := f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)

	assert.True(t, envtest.Exists(t, path))
	assert.True(t, f.sim.IsLoaded(launchd.Target(user, label)))
	assert.Empty(t, changes(f.sim))

	// Loaded there from another file: a clash like any other.
	f.healthy("com.example.other")
	f.sim.Load(user, "com.example.other", launchd.SimService{Path: "/opt/x.plist"})

	other := f.userItem("com.example.other")
	assert.Equal(t, "/opt/x.plist", other.Foreign)
	require.ErrorIs(t, f.plan(ActDisable, "com.example.other").Refused, errForeign)

	// An empty file with a job of its name in the background session.
	f.empty("com.vendor.placeholder", emptyDict)
	f.sim.Load(user, "com.vendor.placeholder", launchd.SimService{})

	empty := f.item("com.vendor.placeholder")
	assert.True(t, empty.State.Loaded)
	require.ErrorIs(t, f.plan(ActRemove, "com.vendor.placeholder").Refused, errEmptyLoaded)
}

func TestLabelClashOnScreenAndOnTheCommandLine(t *testing.T) {
	x := newScreenFixture(t)

	rival := x.job(x.env.SysPath("Library", "LaunchAgents", "com.example.sync.plist"), "com.example.sync",
		programKey(exampleApp+"com.example.sync"))
	x.sim.Load(x.gui, "com.example.sync", launchd.SimService{PID: 31, Path: rival})
	x.scanned()

	x.seek("com.example.sync")
	assert.Equal(t, wordClash, x.scr.tree.Current().Badge)

	view := flat(x.view())
	assert.Contains(t, view, "com.example.sync · launch agent of yours · label clash")
	assert.Contains(t, view,
		"! The service loaded under its label comes from /Library/LaunchAgents/com.example.sync.plist.")
	assert.NotContains(t, view, "also defined by", "the one file is named once")
	assert.Contains(t, view, "broom leaves it alone: a launchctl command names a label, not a file.")

	// It cannot be selected, and pointing at it and pressing a key says why.
	x.keys("space")
	assert.Empty(t, x.scr.tree.Checked())

	x.keys("d")
	assert.Contains(t, flat(x.view()), "Left alone: com.example.sync: another property list defines the same label")
	x.keys("n")

	out, err := x.cli("", false)
	require.NoError(t, err)
	assert.Regexp(t, `(?m)^  label clash\s+com\.example\.sync\s`, out)
	assert.Contains(t, out, "The service loaded under its label comes from /Library/LaunchAgents/com.example.sync.plist.")

	assert.Empty(t, changes(x.sim))
}
