package diskusage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env/envtest"
)

// errKilled is a tool stopped at its time limit.
var errKilled = errors.New("signal: killed")

// fakeTools answers from memory, by mount point, and counts what it
// was asked.
type fakeTools struct {
	capacities map[string]string
	snapshots  map[string]string
	fail       error
	asked      []string
}

func (f *fakeTools) Capacities(_ context.Context, mount string) ([]byte, error) {
	f.asked = append(f.asked, "capacities "+mount)

	out, ok := f.capacities[mount]
	if !ok || f.fail != nil {
		return nil, errors.Join(errNotInSandbox, f.fail)
	}

	return []byte(out), nil
}

func (f *fakeTools) Snapshots(_ context.Context, mount string) ([]byte, error) {
	f.asked = append(f.asked, "snapshots "+mount)

	out, ok := f.snapshots[mount]
	if !ok || f.fail != nil {
		return nil, errors.Join(errNotInSandbox, f.fail)
	}

	return []byte(out), nil
}

func recorded(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)

	return string(data)
}

// listing writes the property list diskutil prints for snapshots.
func listing(items ...string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Snapshots</key>
	<array>` + strings.Join(items, "") + `</array>
</dict>
</plist>
`
}

func snapshotItem(name, uuid string, purgeable bool) string {
	return fmt.Sprintf(`<dict><key>Purgeable</key><%t/><key>SnapshotName</key><string>%s</string>`+
		`<key>SnapshotUUID</key><string>%s</string><key>SnapshotXID</key><integer>5966392</integer></dict>`,
		purgeable, name, uuid)
}

var (
	dubai = time.FixedZone("+04", 4*60*60)
	apfs  = Volume{Capacity: 494384795648, Free: 171506167808, Available: 171506167808, Type: "apfs", Mount: dataMount}
)

// What osascript printed on the Mac this was written on (macOS 27.2),
// for /System/Volumes/Data.
const recordedCapacities = "494384795648 171506167808 173472316808\n"

func TestCapacitiesAsMacOSPrintsThem(t *testing.T) {
	purgeable, err := parseCapacities([]byte(recordedCapacities))
	require.NoError(t, err)
	assert.Equal(t, int64(173472316808-171506167808), purgeable)

	purgeable, err = parseCapacities([]byte("512678166528 447844708352 447844708352"))
	require.NoError(t, err)
	assert.Zero(t, purgeable, "nothing purgeable is zero, and known")
}

func TestCapacitiesThatDoNotHoldTogetherAreNotAnAnswer(t *testing.T) {
	for name, out := range map[string]string{
		"nothing":                   "",
		"no values":                 "none\n",
		"a value missing":           "494384795648 - 173472316808",
		"two values":                "494384795648 171506167808",
		"four values":               "494384795648 171506167808 173472316808 1",
		"a sign":                    "494384795648 +171506167808 173472316808",
		"below zero":                "494384795648 -1 173472316808",
		"an exponent":               "4.9e11 171506167808 173472316808",
		"a fraction":                "494384795648 171506167808.5 173472316808",
		"hexadecimal":               "494384795648 0x10 173472316808",
		"past an int64":             "494384795648 171506167808 99999999999999999999",
		"more available than total": "100 200 300",
		"less for important use":    "494384795648 171506167808 171506167807",
		"a total of nothing":        "0 0 0",
		"an escape sequence":        "494384795648 \x1b[2J171506167808 173472316808",
		"an error message":          "execution error: Error: ReferenceError (-2700)",
	} {
		_, err := parseCapacities([]byte(out))
		assert.ErrorIs(t, err, errCapacities, name)
	}
}

func TestADiskImageHasNoPurgeableSpaceMacOSWouldSay(t *testing.T) {
	// What Foundation printed for an APFS disk image of 64 MB, attached
	// for the test.
	_, err := parseCapacities([]byte("67067904 66248704 0\n"))
	require.ErrorIs(t, err, errNotReported)

	tools := &fakeTools{
		capacities: map[string]string{"/Volumes/Image": "67067904 66248704 0\n"},
		snapshots:  map[string]string{"/Volumes/Image": recorded(t, "snapshots-none.plist")},
	}

	sp := ask(context.Background(), tools, Volume{Capacity: 67067904, Type: "apfs", Mount: "/Volumes/Image"}, dubai)
	assert.False(t, sp.PurgeableKnown)
	assert.Equal(t, whyNotReported, sp.PurgeableWhy)

	// A full volume of which nothing is purgeable says zero all the same.
	purgeable, err := parseCapacities([]byte("67067904 0 0"))
	require.NoError(t, err)
	assert.Zero(t, purgeable)
}

func TestSnapshotsAsDiskutilPrintsThem(t *testing.T) {
	// Recorded on macOS 27.2: a local snapshot of Time Machine on the
	// data volume, taken for the test that removing one needs no
	// administrator rights (and removed again).
	list, err := parseSnapshots([]byte(recorded(t, "snapshots-time-machine.plist")), dataMount, dubai)
	require.NoError(t, err)
	require.Len(t, list, 1)

	s := list[0]
	assert.Equal(t, "com.apple.TimeMachine.2026-12-17-174129.local", s.Name)
	assert.Equal(t, "0B4416C2-190D-4116-A9D4-0070CE563E79", s.UUID)
	assert.Equal(t, dataMount, s.Volume)
	assert.Equal(t, SnapshotTimeMachine, s.Kind)
	assert.Equal(t, time.Date(2026, 12, 17, 17, 41, 29, 0, dubai), s.Date)
	assert.True(t, s.PurgeableKnown)
	assert.True(t, s.Purgeable)
	assert.Equal(t, "2026-12-17-174129", TimeMachineDate(s))

	// The sealed system the Mac starts from is a snapshot of an
	// update, and not Time Machine's.
	list, err = parseSnapshots([]byte(recorded(t, "snapshots-system.plist")), systemMount, dubai)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, SnapshotSystem, list[0].Kind, "on /: the sealed system itself")
	assert.True(t, list[0].Date.IsZero(), "an update snapshot's name has no date")
	assert.True(t, list[0].PurgeableKnown)
	assert.False(t, list[0].Purgeable)
	assert.Empty(t, TimeMachineDate(list[0]))

	list, err = parseSnapshots([]byte(recorded(t, "snapshots-none.plist")), dataMount, dubai)
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.NotNil(t, list, "none is a list of none, not unknown")
}

func TestOutputThatIsNotAListOfSnapshotsIsNotAnAnswer(t *testing.T) {
	for name, out := range map[string]string{
		"nothing":                "",
		"diskutil's error":       "disk6s1 is not an APFS Volume\n",
		"not a property list":    "<html></html>",
		"an array at the top":    `<plist version="1.0"><array/></plist>`,
		"no list":                `<plist version="1.0"><dict/></plist>`,
		"a list that is not one": `<plist version="1.0"><dict><key>Snapshots</key><string>x</string></dict></plist>`,
		"an item that is not one": `<plist version="1.0"><dict><key>Snapshots</key>` +
			`<array><string>x</string></array></dict></plist>`,
		"a snapshot without name": listing(`<dict><key>Purgeable</key><true/></dict>`),
		"a name that is a number": listing(`<dict><key>SnapshotName</key><integer>1</integer></dict>`),
		"cut short":               listing(snapshotItem("com.apple.TimeMachine.2026-12-17-174129.local", "A", true))[:200],
		"an entity it defines": `<?xml version="1.0"?><!DOCTYPE plist [<!ENTITY a "aaaaaaaaaa">]>` +
			`<plist version="1.0"><dict><key>Snapshots</key><array><dict><key>SnapshotName</key>` +
			`<string>&a;&a;&a;</string></dict></array></dict></plist>`,
		"nested past the limit": `<plist version="1.0"><dict><key>Snapshots</key>` +
			strings.Repeat("<array>", 64) + strings.Repeat("</array>", 64) + `</dict></plist>`,
		"more than a tool may print": listing(strings.Repeat(" ", toolOutputLimit)),
	} {
		_, err := parseSnapshots([]byte(out), dataMount, dubai)
		assert.ErrorIs(t, err, errSnapshots, name)
	}
}

func TestAValueOfAnotherTypeIsTakenAsNotGiven(t *testing.T) {
	list, err := parseSnapshots([]byte(listing(`<dict><key>Purgeable</key><string>yes</string>`+
		`<key>SnapshotName</key><string>com.example.backup</string><key>SnapshotUUID</key><integer>7</integer></dict>`)),
		dataMount, dubai)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.False(t, list[0].PurgeableKnown, "a purgeable flag that is text is not known")
	assert.Empty(t, list[0].UUID)
	assert.Equal(t, SnapshotOther, list[0].Kind)
}

func TestNamesTellWhoseASnapshotIs(t *testing.T) {
	for name, want := range map[string]SnapshotKind{
		"com.apple.TimeMachine.2026-12-17-174129.local":   SnapshotTimeMachine,
		"com.apple.os.update-5EAEB3CC027918533FF72C50AB9": SnapshotUpdate,
		"com.apple.os.update-MSUPrepareUpdate":            SnapshotUpdate,
		"com.bombich.ccc.2026-12-17":                      SnapshotOther,
		// Named like Time Machine's, but not dated as it dates: not
		// vouched for, and no command is offered with its "date".
		"com.apple.TimeMachine.2026-12-17-174129; rm -rf ~.local": SnapshotOther,
		"com.apple.TimeMachine.2026-13-45-999999.local":           SnapshotOther,
		"com.apple.TimeMachine.2026-12-17-174129.backup":          SnapshotOther,
		"com.apple.TimeMachine.local":                             SnapshotOther,
		// From the review of pull request 47: parsing alone takes a
		// fraction after the seconds.
		"com.apple.TimeMachine.2026-12-17-174129.5.local":         SnapshotOther,
		"com.apple.TimeMachine.2026-12-17-174129,999999999.local": SnapshotOther,
		"com.apple.TimeMachine.2026-12-17-174129.000.local":       SnapshotOther,
		"com.apple.TimeMachine.2026-1-7-174129.local":             SnapshotOther,
	} {
		kind, when := classify(name, dubai)
		assert.Equal(t, want, kind, name)
		date := TimeMachineDate(Snapshot{Name: name, Kind: kind, Date: when})
		assert.Equal(t, want == SnapshotTimeMachine, date != "", "%s gives the command date %q", name, date)
	}
}

func TestHostileNamesAreBoundedAndNeverDrawnAsTheyAre(t *testing.T) {
	long := strings.Repeat("é", 400)
	// XML holds no escape character, but it holds a line feed, the
	// control sequence introducer of eight bits (which some terminals
	// take as ESC [) and a mark that turns the text around.
	hostile := "com.evil.\u009b2J\n\u202eevil"
	escaped := strings.ReplaceAll(hostile, "\n", "&#10;")

	list, err := parseSnapshots([]byte(listing(snapshotItem(long, strings.Repeat("U", 100), false),
		snapshotItem(escaped, "B", false))), dataMount, dubai)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.LessOrEqual(t, len(list[0].Name), maxSnapshotName)
	assert.True(t, strings.HasPrefix(long, list[0].Name), "cut on a whole character")
	assert.Len(t, list[0].UUID, maxUUID)
	assert.Equal(t, hostile, list[1].Name, "kept as it is, for the JSON report")

	page := volumePage("~", apfs, true, Space{SnapshotsKnown: true, Snapshots: list}, nil)
	for _, l := range page {
		for _, text := range []string{l.label, l.value, l.text} {
			assert.NotContains(t, text, "\u009b")
			assert.NotContains(t, text, "\n")
			assert.NotContains(t, text, "\u202e")
		}
	}
}

func TestALongListIsShownInPartAndCountedInFull(t *testing.T) {
	// 2500 snapshots: past what is shown, and past the 2000 the first
	// limit of the decoder took (the review of pull request 47).
	const total = 2500

	items := make([]string, 0, total)
	for i := range total {
		items = append(items, snapshotItem("com.example."+strconv.Itoa(i), strconv.Itoa(i), true))
	}

	list, err := parseSnapshots([]byte(listing(items...)), dataMount, dubai)
	require.NoError(t, err)
	assert.Len(t, list, total)

	tools := &fakeTools{
		capacities: map[string]string{"/Volumes/Many": "1000000000 400000000 400000000"},
		snapshots:  map[string]string{"/Volumes/Many": listing(items...)},
	}

	sp := ask(context.Background(), tools, Volume{Capacity: 1e9, Type: "apfs", Mount: "/Volumes/Many"}, dubai)
	require.True(t, sp.SnapshotsKnown)
	assert.Len(t, sp.Snapshots, maxSnapshots)
	assert.Equal(t, total, sp.SnapshotsTotal)

	page := pageText(volumePage("/Volumes/Many", Volume{Capacity: 1e9, Type: "apfs"}, true, sp, nil))
	assert.Contains(t, page, "LOCAL SNAPSHOTS · 2,500\n")
	assert.Contains(t, page, "\n1,500 more are not listed.\n")
	assert.Contains(t, volumeNote(Volume{Capacity: 1e9, Type: "apfs"}, true, sp), "2,500 local snapshots")
}

func TestTheSealedSystemIsNotCountedAsSpaceToGetBack(t *testing.T) {
	tools := &fakeTools{
		capacities: map[string]string{dataMount: recordedCapacities},
		snapshots: map[string]string{
			dataMount:   recorded(t, "snapshots-none.plist"),
			systemMount: recorded(t, "snapshots-system.plist"),
		},
	}

	sp := ask(context.Background(), tools, apfs, dubai)
	require.Len(t, sp.Snapshots, 1)
	assert.Equal(t, SnapshotSystem, sp.Snapshots[0].Kind)

	// What every Mac has: no local snapshot to speak of, said for what
	// it is, and nothing to run.
	assert.Contains(t, volumeNote(apfs, true, sp), "no local snapshots")

	page := pageText(volumePage("~", apfs, true, sp, nil))
	assert.Contains(t, page, "LOCAL SNAPSHOTS · 0\nNone.\n")
	assert.Contains(t, page, "The sealed system of macOS, on /, is a snapshot as well: it is macOS itself")
	assert.NotContains(t, page, "macOS update")
	assert.NotContains(t, page, "tmutil does not remove them", "nothing points at another way to remove it")
	assert.NotContains(t, page, "deleteSnapshot")

	r := volumeReport(apfs, sp)
	require.Len(t, r.Snapshots, 1)
	assert.Equal(t, "macos-system", r.Snapshots[0].Kind)
}

func TestTheStartupDiskIsOneGroup(t *testing.T) {
	tm := snapshotItem("com.apple.TimeMachine.2026-12-17-174129.local", "T1", true)
	older := snapshotItem("com.apple.TimeMachine.2026-12-17-164129.local", "T0", true)
	update := snapshotItem("com.apple.os.update-5EAEB3CC", "U1", false)
	tools := &fakeTools{
		capacities: map[string]string{dataMount: recordedCapacities},
		// Each volume names the snapshot of the other as well, as
		// tmutil does for "/": it is listed once.
		snapshots: map[string]string{dataMount: listing(tm, older), systemMount: listing(update, tm)},
	}

	sp := ask(context.Background(), tools, apfs, dubai)

	assert.True(t, sp.PurgeableKnown)
	assert.Equal(t, int64(173472316808-171506167808), sp.Purgeable)
	require.True(t, sp.SnapshotsKnown)
	require.Len(t, sp.Snapshots, 3)
	assert.Equal(t, "T0", sp.Snapshots[0].UUID, "oldest first")
	assert.Equal(t, "T1", sp.Snapshots[1].UUID)
	assert.Equal(t, "U1", sp.Snapshots[2].UUID, "of unknown date last")
	assert.Equal(t, systemMount, sp.Snapshots[2].Volume)

	// Measuring the whole disk asks the same.
	tools.asked = nil
	root := apfs
	root.Mount = systemMount
	tools.capacities[systemMount] = recordedCapacities
	sp = ask(context.Background(), tools, root, dubai)
	assert.Len(t, sp.Snapshots, 3)
	assert.Equal(t, []string{"capacities /", "snapshots " + dataMount, "snapshots /"}, tools.asked)
}

func TestAnExternalVolumeIsAskedAboutItself(t *testing.T) {
	const mount = "/Volumes/Backup"

	tools := &fakeTools{
		capacities: map[string]string{mount: "1000000000 400000000 400000000"},
		snapshots:  map[string]string{mount: recorded(t, "snapshots-none.plist")},
	}

	vol := Volume{Capacity: 1000000000, Free: 400000000, Available: 400000000, Type: "apfs", Mount: mount}
	sp := ask(context.Background(), tools, vol, dubai)

	assert.Equal(t, []string{"capacities " + mount, "snapshots " + mount}, tools.asked)
	assert.True(t, sp.PurgeableKnown)
	assert.Zero(t, sp.Purgeable)
	assert.True(t, sp.SnapshotsKnown)
	assert.Empty(t, sp.Snapshots)
}

func TestAVolumeThatIsNotAPFSIsUnknownNotZero(t *testing.T) {
	tools := &fakeTools{}

	for _, kind := range []string{"hfs", "exfat", "msdos", "smbfs", ""} {
		vol := Volume{Capacity: 1 << 30, Available: 1 << 29, Type: kind, Mount: "/Volumes/X"}
		sp := ask(context.Background(), tools, vol, dubai)

		assert.False(t, sp.PurgeableKnown, kind)
		assert.False(t, sp.SnapshotsKnown, kind)
		assert.Equal(t, whyNotAPFS, sp.PurgeableWhy, kind)
		assert.Equal(t, whyNotAPFS, sp.SnapshotsWhy, kind)
	}

	assert.Empty(t, tools.asked, "a volume that is not APFS is not asked about")
}

func TestAToolThatDoesNotAnswerLeavesItUnknown(t *testing.T) {
	tools := &fakeTools{fail: errKilled}

	sp := ask(context.Background(), tools, apfs, dubai)

	assert.False(t, sp.PurgeableKnown)
	assert.Equal(t, whyNoAnswer, sp.PurgeableWhy)
	assert.False(t, sp.SnapshotsKnown)
	assert.Nil(t, sp.Snapshots)
	assert.Equal(t, whyNoAnswer, sp.SnapshotsWhy)

	// One volume of the group answering is not enough to say there
	// are no snapshots.
	tools = &fakeTools{
		capacities: map[string]string{dataMount: "garbage"},
		snapshots:  map[string]string{dataMount: recorded(t, "snapshots-none.plist")},
	}

	sp = ask(context.Background(), tools, apfs, dubai)

	assert.False(t, sp.PurgeableKnown)
	assert.Equal(t, whyNotUnderst, sp.PurgeableWhy)
	assert.False(t, sp.SnapshotsKnown)
}

// From the second review of pull request 47: osascript takes
// "-e<script>" in place of the mount point, so the tools take nothing
// but an absolute path there.
func TestTheToolsTakeNothingButAPath(t *testing.T) {
	for _, mount := range []string{"-eApplication('Finder').emptyTrash()", "", "relative", "-l"} {
		_, err := systemTools{}.Capacities(context.Background(), mount)
		require.ErrorIs(t, err, errNotAPath, mount)

		_, err = systemTools{}.Snapshots(context.Background(), mount)
		require.ErrorIs(t, err, errNotAPath, mount)
	}
}

func TestTheToolsOfTheMachineAreNotRunInATest(t *testing.T) {
	_, err := systemTools{}.Capacities(context.Background(), "/")
	require.ErrorIs(t, err, errTestGuard)

	_, err = systemTools{}.Snapshots(context.Background(), "/")
	require.ErrorIs(t, err, errTestGuard)
}

func TestASandboxAnswersFromItsFixture(t *testing.T) {
	e := envtest.New(t)

	sp := ask(context.Background(), toolsFor(e), apfs, dubai)
	assert.False(t, sp.PurgeableKnown, "a sandbox without a fixture knows nothing")
	assert.False(t, sp.SnapshotsKnown)

	fixtureFile := e.SysPath(VolumeFile)
	data := fmt.Sprintf(`{"capacities": %q, "snapshots": %q}`,
		recordedCapacities, recorded(t, "snapshots-time-machine.plist"))
	require.NoError(t, os.WriteFile(fixtureFile, []byte(data), 0o600))

	sp = ask(context.Background(), toolsFor(e), apfs, dubai)
	assert.True(t, sp.PurgeableKnown)
	require.True(t, sp.SnapshotsKnown)
	assert.Len(t, sp.Snapshots, 1, "the same answer for both volumes of the group, listed once")
}

func TestASandboxFixtureThatIsAPipeIsNotRead(t *testing.T) {
	e := envtest.New(t)
	require.NoError(t, syscall.Mkfifo(e.SysPath(VolumeFile), 0o600))

	done := make(chan Space, 1)

	go func() { done <- ask(context.Background(), toolsFor(e), apfs, dubai) }()

	select {
	case sp := <-done:
		assert.False(t, sp.PurgeableKnown)
	case <-time.After(10 * time.Second):
		t.Fatal("reading the fixture waited for a writer")
	}
}

func TestTheOutputOfAToolIsCapped(t *testing.T) {
	c := &capped{limit: 8}

	n, err := c.Write([]byte("12345"))
	require.NoError(t, err)
	assert.Equal(t, 5, n)
	assert.False(t, c.over)

	n, err = c.Write([]byte("67890"))
	require.NoError(t, err, "a write past the limit does not fail: the command is let finish")
	assert.Equal(t, 5, n)
	assert.True(t, c.over)
	assert.Equal(t, "12345678", c.buf.String())
}

// deadlineTools answers nothing and keeps the deadline of each question.
type deadlineTools struct{ deadlines []time.Time }

func (d *deadlineTools) Capacities(ctx context.Context, _ string) ([]byte, error) {
	when, _ := ctx.Deadline()
	d.deadlines = append(d.deadlines, when)

	return nil, ctx.Err()
}

func (d *deadlineTools) Snapshots(ctx context.Context, _ string) ([]byte, error) {
	return d.Capacities(ctx, "")
}

// From the review of pull request 47: three tools that hang must not
// take three times the limit. Every question shares one deadline.
func TestTheQuestionsShareOneTimeLimit(t *testing.T) {
	tools := &deadlineTools{}
	before := time.Now()

	// Asked without a deadline of its own: the one every question has
	// is the one ask sets.
	sp := ask(context.Background(), &onlyCapacities{tools}, apfs, dubai)
	assert.False(t, sp.PurgeableKnown)

	require.Len(t, tools.deadlines, 3, "Foundation, then both volumes of the startup disk")

	first := tools.deadlines[0]
	require.False(t, first.IsZero(), "the questions have a deadline")
	assert.True(t, first.After(before), "set when the questions are put")
	assert.False(t, first.After(time.Now().Add(toolTimeout)), "no later than the limit of one tool")

	for _, d := range tools.deadlines {
		assert.Equal(t, first, d, "one deadline for all of them")
	}
}

// onlyCapacities fails Capacities and answers Snapshots with an empty
// list, so that every question is put.
type onlyCapacities struct{ d *deadlineTools }

func (o *onlyCapacities) Capacities(ctx context.Context, mount string) ([]byte, error) {
	_, _ = o.d.Capacities(ctx, mount)

	return nil, errKilled
}

func (o *onlyCapacities) Snapshots(ctx context.Context, mount string) ([]byte, error) {
	_, _ = o.d.Snapshots(ctx, mount)

	return []byte(listing()), nil
}
