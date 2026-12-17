package diskusage

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
)

// errStatfs is the system refusing to say anything about a volume.
var errStatfs = errors.New("statfs: permission denied")

// onVolume makes every place of the test lie on vol, or on no volume
// that can be read when err is given.
func onVolume(t *testing.T, vol Volume, err error) {
	t.Helper()

	before := VolumeOf
	VolumeOf = func(string) (Volume, error) { return vol, err }

	t.Cleanup(func() { VolumeOf = before })
}

// withFixture gives the sandbox of e the answers of the tools: one
// local snapshot of Time Machine, and the capacities recorded on a Mac.
func withFixture(t *testing.T, e env.Env, snapshots string) {
	t.Helper()

	data := fmt.Sprintf(`{"capacities": %q, "snapshots": %q}`, recordedCapacities, snapshots)
	require.NoError(t, os.WriteFile(e.SysPath(VolumeFile), []byte(data), 0o600))
}

func TestPurgeableSpaceIsShownWhereMacOSSaysIt(t *testing.T) {
	known := Space{Purgeable: 1_966_149_000, PurgeableKnown: true}

	assert.Equal(t, "Volume: 494 GB, 322 GB used, 172 GB free, 2.0 GB purgeable (apfs)",
		volumeSummary(Volume{Capacity: 494e9, Free: 171e9 + 6e8, Available: 171_600_000_000, Type: "apfs"}, true, known))
	assert.Equal(t, "Finder counts 174 GB available, purgeable included · local snapshots unknown",
		volumeNote(Volume{Capacity: 494e9, Available: 171_600_000_000, Type: "apfs"}, true, known))

	// Zero is a value macOS gave: it is said.
	zero := Space{PurgeableKnown: true, SnapshotsKnown: true}
	assert.Contains(t, volumeSummary(apfs, true, zero), ", 0 B purgeable")
	assert.Contains(t, volumeNote(apfs, true, zero), "no local snapshots")
}

func TestPurgeableSpaceNotKnownIsNeverZero(t *testing.T) {
	unknown := Space{PurgeableWhy: whyNoAnswer, SnapshotsWhy: whyNoAnswer}

	summary := volumeSummary(apfs, true, unknown)
	assert.NotContains(t, summary, "purgeable")
	assert.Equal(t, "Purgeable space unknown · local snapshots unknown", volumeNote(apfs, true, unknown))

	page := pageText(volumePage("~", apfs, true, unknown, nil))
	assert.Contains(t, page, "Purgeable     unknown  macOS did not answer")
	assert.Contains(t, page, "Available     unknown  needs purgeable space, which is unknown")
	assert.Contains(t, page, "Unknown: macOS did not answer.")
	assert.NotContains(t, page, "0 B")
	assert.NotContains(t, page, "tmutil", "no command is offered for snapshots nobody listed")

	hfs := Volume{Capacity: 512e9, Free: 447e9, Available: 447e9, Type: "hfs", Mount: "/Volumes/SD"}
	notAPFS := Space{PurgeableWhy: whyNotAPFS, SnapshotsWhy: whyNotAPFS}
	assert.Equal(t, "Volume: 512 GB, 65 GB used, 447 GB free (hfs)", volumeSummary(hfs, true, notAPFS))
	assert.Equal(t, "Not APFS: purgeable space and snapshots unknown", volumeNote(hfs, true, notAPFS))
	assert.Contains(t, pageText(volumePage("/Volumes/SD", hfs, true, notAPFS, nil)),
		"Not APFS: purgeable space and snapshots unknown.")

	assert.Equal(t, "Volume: unknown, the system did not say.", volumeSummary(Volume{}, false, Space{}))
	assert.Empty(t, volumeNote(Volume{}, false, Space{}))
}

func TestThePageListsSnapshotsAndTheCommandsThatRemoveThem(t *testing.T) {
	sp := Space{
		Purgeable: 1_800_000_000, PurgeableKnown: true, SnapshotsKnown: true,
		Snapshots: []Snapshot{
			{
				Name: "com.apple.TimeMachine.2026-12-17-164129.local", Kind: SnapshotTimeMachine,
				Purgeable: true, PurgeableKnown: true,
			},
			{
				Name: "com.apple.TimeMachine.2026-12-17-174129.local", Kind: SnapshotTimeMachine,
				Purgeable: true, PurgeableKnown: true,
			},
			{Name: "com.apple.os.update-5EAE", Kind: SnapshotUpdate, PurgeableKnown: true},
			{Name: "com.example.backup", Kind: SnapshotOther},
		},
	}
	_, sp.Snapshots[0].Date = classify(sp.Snapshots[0].Name, dubai)
	_, sp.Snapshots[1].Date = classify(sp.Snapshots[1].Name, dubai)

	page := pageText(volumePage("~", apfs, true, sp, nil))

	assert.Contains(t, page, "LOCAL SNAPSHOTS · 4")
	// A snapshot of Time Machine says the date it is named by.
	assert.Contains(t, page, "17 Dec 2026 16:41  Time Machine  2026-12-17-164129 · purgeable")
	assert.Contains(t, page, "date unknown       macOS update  not purgeable")
	assert.Contains(t, page, "date unknown       other         com.example.backup")
	assert.Contains(t, page, "Sizes: not reported by macOS.")
	// The oldest is the one offered, by the date tmutil takes, through
	// broom, which asks first; never tmutil's command that removes a date.
	assert.Contains(t, page, "  broom clean --module diskusage --snapshot 2026-12-17-164129\n")
	assert.NotContains(t, page, "deletelocalsnapshots")
	assert.Contains(t, page, "it does not go to the Trash")
	assert.Contains(t, page, "  tmutil thinlocalsnapshots / 10000000000 4\n")
	assert.Contains(t, page, "without administrator rights")
	assert.Contains(t, page, "tmutil does not remove them")

	// Without Time Machine's, none is offered.
	sp.Snapshots = sp.Snapshots[2:]
	page = pageText(volumePage("~", apfs, true, sp, nil))
	assert.NotContains(t, page, "--snapshot")
	assert.Contains(t, page, "No Time Machine snapshot to remove here.")
}

func TestTheThinningCommandNamesTheVolumeAsTheShellTakesIt(t *testing.T) {
	for mount, want := range map[string]string{
		"/":                       "/",
		"/System/Volumes/Data":    "/",
		"/Volumes/Backup":         "/Volumes/Backup",
		"/Volumes/My Backup":      "'/Volumes/My Backup'",
		"/Volumes/$(rm -rf ~)":    "'/Volumes/$(rm -rf ~)'",
		"/Volumes/it's":           "",
		"/Volumes/a\\b":           "",
		"/Volumes/new\nline":      "",
		"/Volumes/\x1b[2Jcleared": "",
		"":                        "",
	} {
		got, ok := thinTarget(mount)
		assert.Equal(t, want, got, "%q", mount)
		assert.Equal(t, want != "", ok, "%q", mount)
	}
}

// pageText is the page as the report prints it.
func pageText(page []pageLine) string {
	var b strings.Builder

	printPage(&b, page)

	return b.String()
}

func TestTheReportSaysWhatMacOSSaysAboutTheVolume(t *testing.T) {
	e := homeFixture(t)
	onVolume(t, apfs, nil)
	withFixture(t, e, recorded(t, "snapshots-time-machine.plist"))

	out := report(t, e, "", 1, false)
	lines := strings.Split(out, "\n")

	assert.Equal(t, "Volume: 494 GB, 323 GB used, 172 GB free, 2.0 GB purgeable (apfs)", lines[1])
	assert.Equal(t, "Finder counts 173 GB available, purgeable included · 1 local snapshot", lines[2])
	assert.Contains(t, out, "\nPurgeable      2.0 GB  macOS frees it by itself when space is needed\n")
	assert.Contains(t, out, "\nLOCAL SNAPSHOTS · 1\n")
	assert.Contains(t, out, "Time Machine  2026-12-17-174129 · purgeable\n")
	assert.Contains(t, out, "  broom clean --module diskusage --snapshot 2026-12-17-174129\n")

	r := decode(t, report(t, e, "", 1, true))
	require.NotNil(t, r.Volume)
	require.NotNil(t, r.Volume.Purgeable)
	assert.Equal(t, int64(173472316808-171506167808), *r.Volume.Purgeable)
	require.NotNil(t, r.Volume.AvailableWithPurgeable)
	assert.Equal(t, apfs.Available+*r.Volume.Purgeable, *r.Volume.AvailableWithPurgeable)
	assert.Equal(t, dataMount, r.Volume.Mount)
	require.Len(t, r.Volume.Snapshots, 1)

	s := r.Volume.Snapshots[0]
	assert.Equal(t, "com.apple.TimeMachine.2026-12-17-174129.local", s.Name)
	assert.Equal(t, "time-machine", s.Kind)
	require.NotNil(t, s.Date)
	assert.True(t, strings.HasPrefix(*s.Date, "2026-12-17T17:41:29"), *s.Date)
	require.NotNil(t, s.Purgeable)
	assert.True(t, *s.Purgeable)
	assert.Nil(t, s.Size, "never a size macOS did not give")
	assert.Equal(t, whySizeUnknown, s.SizeNote)
}

func TestTheJSONReportTellsUnknownFromZero(t *testing.T) {
	e := homeFixture(t)
	onVolume(t, apfs, nil)

	// A sandbox without a fixture: nothing is known.
	raw := report(t, e, "", 0, true)
	assert.Contains(t, raw, `"purgeable": null`)
	assert.Contains(t, raw, `"available_with_purgeable": null`)
	assert.Contains(t, raw, `"snapshots": null`)
	assert.Contains(t, raw, `"purgeable_note": "macOS did not answer"`)

	// Nothing purgeable and no snapshots: zero, and an empty list.
	data := fmt.Sprintf(`{"capacities": "494384795648 171506167808 171506167808", "snapshots": %q}`,
		recorded(t, "snapshots-none.plist"))
	require.NoError(t, os.WriteFile(e.SysPath(VolumeFile), []byte(data), 0o600))

	raw = report(t, e, "", 0, true)
	assert.Contains(t, raw, `"purgeable": 0,`)
	assert.Contains(t, raw, `"snapshots": []`)
	assert.NotContains(t, raw, `"purgeable_note"`)

	// A volume that cannot be read.
	onVolume(t, Volume{}, errStatfs)

	r := decode(t, report(t, e, "", 0, true))
	assert.Nil(t, r.Volume)
	assert.Equal(t, whyNoVolume, r.VolumeNote)
	assert.Contains(t, report(t, e, "", 0, true), `"volume": null`)

	out := report(t, e, "", 0, false)
	assert.Contains(t, out, "\nVolume: unknown, the system did not say.\n")
	assert.NotContains(t, out, "LOCAL SNAPSHOTS")
}

func TestTheReportNamesNoSnapshotAsItIs(t *testing.T) {
	e := homeFixture(t)
	onVolume(t, apfs, nil)
	withFixture(t, e, listing(snapshotItem("com.evil.\u009b2J&#10;\u202eevil", "E", false)))

	out := report(t, e, "", 0, false)
	assert.NotContains(t, out, "\u009b")
	assert.NotContains(t, out, "\u202e")
	assert.Contains(t, out, `"com.evil.\u009b2J\n\u202eevil"`, "written out, in quotes")
}

func TestTheScreenShowsTheVolumePage(t *testing.T) {
	onVolume(t, apfs, nil)

	x := newScreenFixture(t, config.Config{})
	withFixture(t, x.env, listing(
		snapshotItem("com.apple.TimeMachine.2026-12-17-174129.local", "T1", true),
		snapshotItem("com.apple.os.update-5EAE", "U1", false)))
	x.open()

	view := x.view()
	assert.Contains(t, view, "Volume: 494 GB, 323 GB used, 172 GB free, 2.0 GB purgeable (apfs)")
	assert.Contains(t, view, "Finder counts 173 GB available, purgeable included · 2 local snapshots")

	x.keys("v")
	require.Equal(t, stateVolume, x.s.state)
	assert.True(t, strings.HasPrefix(x.s.Status(), "measured in "))

	page := ansi.Strip(x.s.View(80, 40))
	assert.Contains(t, page, "~ · /System/Volumes/Data · apfs")
	assert.Contains(t, page, "Purgeable      2.0 GB  macOS frees it by itself when space is needed")
	assert.Contains(t, page, "LOCAL SNAPSHOTS · 2")
	assert.Contains(t, page, "◻ 17 Dec 2026 17:41  Time Machine  2026-12-17-174129 · purgeable")
	assert.Contains(t, page, "· date unknown       macOS update  not purgeable", "an update is never offered")
	assert.Contains(t, page, "Select a Time Machine snapshot with space and press x")
	assert.Contains(t, page, "broom clean --module diskusage --snapshot 2026-12-17-174129")
	assert.NotContains(t, page, "Lines ", "the whole page fits in 40 rows")

	// In 20 rows it scrolls, and says so.
	page = x.view()
	assert.Contains(t, page, "Lines 1 to 17 of ")

	x.keys("down", "down", "down")
	assert.Contains(t, x.view(), "Lines 4 to 20 of ")

	for range 100 {
		x.keys("down")
	}

	assert.Contains(t, x.view(), "macOS frees purgeable space by itself", "the end of the page, and no further")

	x.keys("esc")
	assert.Equal(t, stateBrowse, x.s.state)

	x.keys("v", "v")
	assert.Equal(t, stateBrowse, x.s.state, "v closes the page it opens")
}

func TestTheScreenSaysWhenTheVolumeCannotBeRead(t *testing.T) {
	onVolume(t, Volume{}, errStatfs)

	x := newScreenFixture(t, config.Config{}).open()
	assert.Contains(t, x.view(), "Volume: unknown, the system did not say.")

	x.keys("v")
	assert.Contains(t, x.view(), "Volume: unknown, the system did not say.")
}

// From the review of pull request 47.
func TestThePageTitleIsVisible(t *testing.T) {
	page := volumePage("/Volumes/\x1b]0;owned\x07x", apfs, true, Space{SnapshotsKnown: true}, nil)
	assert.False(t, strings.ContainsAny(page[0].text, "\x1b\x07"), "title %q", page[0].text)
	assert.Contains(t, page[0].text, `"/Volumes/\x1b]0;owned\ax"`)
}

func TestWhileMacOSIsAskedTheViewSaysSo(t *testing.T) {
	asking := Space{Asking: true}

	assert.NotContains(t, volumeSummary(apfs, true, asking), "purgeable")
	assert.Equal(t, "asking macOS…", volumeNote(apfs, true, asking))

	page := pageText(volumePage("~", apfs, true, asking, nil))
	assert.Contains(t, page, "Purgeable           …  asking macOS…")
	assert.Contains(t, page, "LOCAL SNAPSHOTS\nasking macOS…\n")
	assert.NotContains(t, page, "unknown")
}
