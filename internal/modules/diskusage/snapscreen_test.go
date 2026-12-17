package diskusage

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/history"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// withRemovableFixture gives the sandbox two Time Machine snapshots,
// an update, the sealed system, and a Time Machine that is not backing
// up.
func withRemovableFixture(t *testing.T, e env.Env, running bool) {
	t.Helper()

	data := fmt.Sprintf(`{"capacities": %q, "snapshots": %q, "system_snapshots": %q, "backup_status": %q}`,
		recordedCapacities,
		listing(snapshotItem(tmOld, "U1", true), snapshotItem(tmNew, "U2", true), snapshotItem(update, "U3", false)),
		listing(snapshotItem(sealed, "U4", false)), statusPlist(running))
	require.NoError(t, os.WriteFile(e.SysPath(VolumeFile), []byte(data), 0o600))
}

func (x *screenFixture) page() string {
	return ansi.Strip(x.s.View(80, 40))
}

// flat is what a page says, whatever the width it was wrapped to.
func flat(page string) string {
	return strings.Join(strings.Fields(page), " ")
}

func TestTheVolumePageRemovesTheSnapshotsSelectedAndNothingElse(t *testing.T) {
	onVolume(t, apfs, nil)

	x := newScreenFixture(t, config.Config{})
	withRemovableFixture(t, x.env, false)
	x.open()
	x.keys("v")

	page := x.page()
	assert.Contains(t, page, "◻ 14 Dec 2026 10:05  Time Machine  2026-12-14-100512 · purgeable")
	assert.Contains(t, page, "◻ 14 Dec 2026 11:05  Time Machine  2026-12-14-110508 · purgeable")
	assert.Contains(t, page, "· date unknown       macOS update  not purgeable", "never offered")
	assert.NotContains(t, page, "◼", "nothing is selected for the user")
	assert.Len(t, x.s.removable(), 2, "the sealed system and the update are not offered")

	// x with nothing selected removes nothing, and says how to select.
	x.run(x.keys("x"))
	assert.Nil(t, x.s.snaps)
	assert.Contains(t, flat(x.page()), "Select a Time Machine snapshot with space first")

	// The cursor starts on the oldest; down, space selects the newer.
	x.keys("down", "space")
	page = x.page()
	assert.Contains(t, page, "◻ 14 Dec 2026 10:05")
	assert.Contains(t, page, "◼ 14 Dec 2026 11:05")

	// x looks again and shows the confirmation.
	x.run(x.keys("x"))
	require.NotNil(t, x.s.snaps)
	require.Equal(t, snapConfirm, x.s.snaps.state)

	confirm := x.page()
	assert.Contains(t, confirm, "REMOVE 1 LOCAL SNAPSHOT FOR GOOD")
	assert.Contains(t, flat(confirm), "It does not go to the Trash, and broom undo cannot bring it back")
	assert.Contains(t, flat(confirm), "no longer be restored from it")
	assert.Contains(t, flat(confirm), "broom has not checked whether a backup elsewhere holds these moments.")
	assert.NotContains(t, flat(confirm), "latest backup")
	assert.Contains(t, flat(confirm), "Sandbox: tmutil is simulated")
	assert.Contains(t, confirm, "tmutil deletelocalsnapshots 2026-12-14-110508")
	assert.NotContains(t, confirm, "2026-12-14-100512", "only what was selected")
	assert.Contains(t, flat(confirm), "Every command is written to the log before it runs.")

	// The answer taken without a word is no: enter goes back.
	x.run(x.keys("enter"))
	assert.Nil(t, x.s.snaps)
	assert.Equal(t, stateVolume, x.s.state)
	assert.Contains(t, x.page(), "◼ 14 Dec 2026 11:05", "still selected")

	// y removes it.
	x.run(x.keys("x"))
	x.run(x.keys("y"))
	require.NotNil(t, x.s.snaps)
	require.Equal(t, snapSummary, x.s.snaps.state)

	summary := x.page()
	assert.Contains(t, summary, "1 local snapshot removed for good")
	assert.Contains(t, summary, "no longer listed: it is gone")
	assert.Contains(t, summary, "ran: tmutil deletelocalsnapshots 2026-12-14-110508")
	assert.Contains(t, summary, "Free space on /System/Volumes/Data:")
	assert.Contains(t, summary, "Log: ~/Library/Logs/broom/removals.jsonl")

	// Back on the page, macOS was asked again: it is gone from there.
	x.run(x.keys("enter"))
	assert.Nil(t, x.s.snaps)

	page = x.page()
	assert.NotContains(t, page, "11:05")
	assert.Contains(t, page, "◻ 14 Dec 2026 10:05")
	assert.NotContains(t, page, "◼")

	// The log has the command before and after, and undo lists it as
	// gone for good.
	log, err := os.ReadFile(safedelete.LogPath(x.env))
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(string(log), `"action":"delete-snapshot"`))
	assert.Contains(t, string(log), `"command":["tmutil","deletelocalsnapshots","2026-12-14-110508"]`)

	o, err := history.Load(x.env, safedelete.New(x.env))
	require.NoError(t, err)
	require.Len(t, o.Snapshots, 1)
	assert.Equal(t, tmNew, o.Snapshots[0].Name)
	assert.Empty(t, o.Runs, "nothing to restore")
}

func TestTheConfirmationNamesWhatStaysAndWhy(t *testing.T) {
	onVolume(t, apfs, nil)

	x := newScreenFixture(t, config.Config{})
	withRemovableFixture(t, x.env, true)
	x.open()
	x.keys("v", "space")
	x.run(x.keys("x"))

	require.Equal(t, snapConfirm, x.s.snaps.state)

	confirm := x.page()
	assert.Contains(t, confirm, "NOTHING TO REMOVE")
	assert.Contains(t, flat(confirm), "14 Dec 2026 10:05 stays: a backup by Time Machine is running right now")
	assert.NotContains(t, confirm, "REMOVE NOW")

	// y does nothing here.
	x.run(x.keys("y"))
	assert.Equal(t, snapConfirm, x.s.snaps.state)
}

func TestTheRuleSwitchedOffRefusesOnThePage(t *testing.T) {
	onVolume(t, apfs, nil)

	x := newScreenFixture(t, config.Config{Rules: map[string]bool{RuleSnapshots: false}})
	withRemovableFixture(t, x.env, false)
	x.open()
	x.keys("v", "space")
	x.run(x.keys("x"))

	assert.Contains(t, flat(x.page()), "the rule diskusage-snapshots is switched off in the broom configuration")

	_, err := os.Stat(safedelete.LogPath(x.env))
	assert.True(t, os.IsNotExist(err), "nothing ran, nothing was logged")
}

// A snapshot the second look would refuse is not offered: a volume the
// configuration excludes keeps its snapshots, and so does one whose
// moments another mounted volume has (tmutil removes a date on every
// disk). They are listed without a box, and why is said once.
func TestThePageOffersNoBoxItWouldThenRefuse(t *testing.T) {
	for name, tt := range map[string]struct {
		cfg    config.Config
		mounts string
		why    string
	}{
		"an excluded volume": {
			cfg: config.Config{Exclude: []string{dataMount}},
			why: "Not offered: /System/Volumes/Data is excluded in the broom configuration.",
		},
		"the same moments on another disk": {
			mounts: `, "mounts": [{"on": "/", "from": "/dev/disk3s1s1", "type": "apfs"},
				{"on": "/System/Volumes/Data", "from": "/dev/disk3s5", "type": "apfs"},
				{"on": "/Volumes/Backup", "from": "/dev/disk5s1", "type": "apfs"}]`,
			why: "Not offered: tmutil removes a date on every mounted disk, and /Volumes/Backup has snapshots of " +
				"the same moments.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			onVolume(t, apfs, nil)

			x := newScreenFixture(t, tt.cfg)
			data := fmt.Sprintf(`{"capacities": %q, "snapshots": %q, "system_snapshots": %q, "backup_status": %q%s}`,
				recordedCapacities, listing(snapshotItem(tmOld, "U1", true), snapshotItem(tmNew, "U2", true)),
				listing(snapshotItem(sealed, "U4", false)), statusPlist(false), tt.mounts)
			require.NoError(t, os.WriteFile(x.env.SysPath(VolumeFile), []byte(data), 0o600))
			x.open()
			x.keys("v")

			page := x.page()
			assert.Contains(t, page, "· 14 Dec 2026 10:05  Time Machine")
			assert.Contains(t, page, "· 14 Dec 2026 11:05  Time Machine")
			assert.NotContains(t, page, "◻")
			assert.Equal(t, 1, strings.Count(flat(page), tt.why), "said once:\n%s", page)
			assert.Empty(t, x.s.removable())

			x.keys("space")
			x.run(x.keys("x"))
			assert.Nil(t, x.s.snaps, "nothing to remove")
		})
	}
}

// During a removal, esc, q and Ctrl-C say that the command that runs is
// let finish, and stop what would come after it.
func TestTheInterfaceSaysTheCommandIsLetFinish(t *testing.T) {
	for _, k := range []string{"esc", "q", "ctrl+c"} {
		ctx, cancel := context.WithCancel(context.Background())
		f := &snapFlow{
			deps: ui.Deps{Env: envtest.New(t)}, theme: ui.NewTheme(true), keys: newSnapKeys(),
			state: snapWorking, progress: &snapProgress{}, cancel: cancel,
		}
		f.progress.set(0, 1, "")

		// The hint says what the key does: it stops what comes after.
		assert.Equal(t, "stop the rest", f.Keys()[0][0].Help().Desc)

		view := flat(ansi.Strip(f.View(80, 24)))
		assert.Contains(t, view, "Once started it is let finish", k)

		f.Update(press(k))

		view = flat(ansi.Strip(f.View(80, 24)))
		assert.Contains(t, view, "Stopping: the command that runs is let finish, and nothing runs after it.", k)
		require.Error(t, ctx.Err(), "what would come after it is stopped: %s", k)
		assert.Equal(t, snapWorking, f.state, "the screen waits for the command: %s", k)
	}
}

// When the other mounted volumes could not be listed, the page offers no
// box the plan would then refuse, and says why.
func TestThePageOffersNothingWhenTheOtherVolumesAreNotKnown(t *testing.T) {
	mac := newFakeMac()
	w := workOn(t, mac, config.Config{})
	listed := snapshotsOfMac(t, w)

	s := &Screen{
		deps: ui.Deps{Env: w.env}, volKnown: true, vol: Volume{Type: apfsType, Mount: dataMount},
		space: Space{SnapshotsKnown: true, Snapshots: listed, OthersKnown: false}, snapChecked: map[string]bool{},
	}

	assert.Empty(t, s.removable())

	ok, why := s.offer(named(t, listed, tmOld))
	assert.False(t, ok)
	assert.Equal(t, "Not offered: the other mounted volumes could not be listed, so whether tmutil would take "+
		"more is not known.", why)

	s.space.OthersKnown = true
	assert.Len(t, s.removable(), 2)
}

// r on the volume page asks macOS again for the snapshots as well: a
// snapshot removed meanwhile by something else is no longer shown.
func TestRAsksMacOSAgainOnTheVolumePage(t *testing.T) {
	onVolume(t, apfs, nil)

	x := newScreenFixture(t, config.Config{})
	withRemovableFixture(t, x.env, false)
	x.open()
	x.keys("v")
	require.Contains(t, x.page(), "14 Dec 2026 11:05")

	// Something else removes it.
	data := fmt.Sprintf(`{"capacities": %q, "snapshots": %q, "system_snapshots": %q, "backup_status": %q}`,
		recordedCapacities, listing(snapshotItem(tmOld, "U1", true)), listing(snapshotItem(sealed, "U4", false)),
		statusPlist(false))
	require.NoError(t, os.WriteFile(x.env.SysPath(VolumeFile), []byte(data), 0o600))

	x.run(x.keys("r"))
	assert.NotContains(t, x.page(), "14 Dec 2026 11:05")
	assert.Contains(t, x.page(), "14 Dec 2026 10:05")
}

// When the interface ends during a removal (the terminal closed, a
// signal), the command that runs is let finish and its outcome written
// to the log before broom exits; nothing runs after it.
func TestTheInterfaceEndingLetsTheCommandFinishAndWritesItsOutcome(t *testing.T) {
	started, proceed := make(chan struct{}), make(chan struct{})

	mac := newFakeMac()
	mac.answer = func(date string) (Output, error) {
		close(started)
		<-proceed

		mac.volumes[dataMount] = slices.DeleteFunc(mac.volumes[dataMount], func(s [2]string) bool {
			return s[0] == timeMachinePrefix+date+timeMachineSuffix
		})

		return Output{Stdout: "Deleted local snapshot '" + date + "'\n"}, nil
	}

	w := workOn(t, mac, config.Config{})
	listed := snapshotsOfMac(t, w)
	plans := w.Plan(context.Background(), []Snapshot{named(t, listed, tmOld), named(t, listed, tmNew)})

	theme := ui.NewTheme(true)
	f := &snapFlow{
		deps: ui.Deps{Env: w.env}, theme: theme, keys: newSnapKeys(), spin: ui.NewSpinner(theme),
		work: w, plans: plans, progress: &snapProgress{},
	}

	batch, ok := f.start()().(tea.BatchMsg)
	require.True(t, ok)

	for _, cmd := range batch {
		go cmd()
	}

	<-started

	ended := make(chan struct{})

	go func() {
		ui.StopAndWait() // what the interface does when it ends, however it ends
		close(ended)
	}()

	select {
	case <-ended:
		t.Fatal("the interface ended before the command that runs")
	case <-time.After(100 * time.Millisecond):
	}

	close(proceed)

	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the interface never ended")
	}

	log, err := os.ReadFile(safedelete.LogPath(w.env))
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(log), `"event":"state-start"`))
	assert.Equal(t, 1, strings.Count(string(log), `"event":"state-done"`), "the outcome is written")
	assert.Contains(t, string(log), `"result":"applied"`)
	assert.Equal(t, []string{dateOld}, mac.asked, "nothing runs after it")
}
