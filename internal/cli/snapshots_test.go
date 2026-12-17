package cli

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/modules/diskusage"
	"github.com/adzpm/broom/internal/safedelete"
)

// snapshotFixture is a sandbox whose volume has two local Time Machine
// snapshots and the sealed system, and whose Time Machine is not
// backing up.
func snapshotFixture(t *testing.T) env.Env {
	t.Helper()

	e := envtest.New(t)

	item := func(name, uuid string) string {
		return `<dict><key>Purgeable</key><true/><key>SnapshotName</key><string>` + name +
			`</string><key>SnapshotUUID</key><string>` + uuid + `</string></dict>`
	}
	list := func(items ...string) string {
		return `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Snapshots</key><array>` +
			strings.Join(items, "") + `</array></dict></plist>`
	}
	quote := func(s string) string { return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"` }

	fixture := `{"snapshots": ` + quote(list(item("com.apple.TimeMachine.2026-12-14-100512.local", "U1"),
		item("com.apple.TimeMachine.2026-12-14-110508.local", "U2"))) +
		`, "system_snapshots": ` + quote(list(item("com.apple.os.update-5EAE", "U3"))) +
		`, "backup_status": ` + quote(`<plist version="1.0"><dict><key>Running</key><false/></dict></plist>`) + `}`
	require.NoError(t, os.WriteFile(e.SysPath(diskusage.VolumeFile), []byte(fixture), 0o600))

	return e
}

func TestCleanTakesSnapshotsNamedByTheirDateAllOrNone(t *testing.T) {
	e := snapshotFixture(t)

	out, err := run(t, e, "", false, "clean", "--module", "diskusage", "--snapshot", "2026-12-14-100512", "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, out, "would run    tmutil deletelocalsnapshots 2026-12-14-100512")
	assert.Contains(t, out, "Nothing was changed.")

	// Without a terminal, --yes.
	_, err = run(t, e, "", false, "clean", "--module", "diskusage", "--snapshot", "2026-12-14-100512")
	require.ErrorIs(t, err, diskusage.ErrSnapshotNeedYes)

	// A name is not a date: nothing goes, the other date neither.
	out, err = run(t, e, "", false, "clean", "--module", "diskusage", "--yes",
		"--snapshot", "2026-12-14-100512", "--snapshot", "com.apple.os.update-5EAE")
	require.ErrorIs(t, err, diskusage.ErrSnapshotsRefused)
	assert.Contains(t, out, "com.apple.os.update-5EAE: not the date of a Time Machine snapshot")

	_, statErr := os.Stat(safedelete.LogPath(e))
	assert.True(t, os.IsNotExist(statErr), "nothing ran, nothing was logged")

	out, err = run(t, e, "", false, "clean", "--module", "diskusage", "--yes", "--snapshot", "2026-12-14-100512")
	require.NoError(t, err)
	assert.Contains(t, out, "1 local snapshot removed for good. Log:")

	// It is not listed any more (the scan's volume is APFS on a Mac
	// only, so the removal itself is asked), and undo says it is gone.
	out, err = run(t, e, "", false, "clean", "--module", "diskusage", "--dry-run", "--snapshot", "2026-12-14-100512")
	require.ErrorIs(t, err, diskusage.ErrSnapshotsRefused)
	assert.Contains(t, out, "no local Time Machine snapshot of this date is listed")

	_, err = run(t, e, "", false, "clean", "--module", "diskusage", "--dry-run", "--snapshot", "2026-12-14-110508")
	require.NoError(t, err, "the other one is still there")

	out, err = run(t, e, "", false, "undo")
	require.NoError(t, err)
	assert.Contains(t, out,
		"1 local snapshot was removed for good: it did not go to the Trash, and nothing can bring it back.")
	assert.Contains(t, out, "com.apple.TimeMachine.2026-12-14-100512.local")
}

func TestSnapshotIsAFlagOfTheDiskUsageModuleAlone(t *testing.T) {
	e := snapshotFixture(t)

	_, err := run(t, e, "", false, "clean", "--module", "junk", "--snapshot", "2026-12-14-100512")
	require.ErrorIs(t, err, ErrSnapshotNotHere)

	for _, more := range [][]string{
		{"--path", e.HomePath("x")},
		{"--rule", "diskusage-trash"},
		{"--include-running"},
	} {
		args := append([]string{"clean", "--module", "diskusage", "--snapshot", "2026-12-14-100512"}, more...)
		_, err = run(t, e, "", false, args...)
		require.ErrorIs(t, err, ErrSnapshotAlone, "%v", more)
	}
}

func TestSnapshotsStayWhileTheirRuleIsOffOrTheSettingsCannotBeRead(t *testing.T) {
	e := snapshotFixture(t)

	out, err := run(t, e, "", false, "config", "set", "rule.diskusage-snapshots", "off")
	require.NoError(t, err, out)

	out, err = run(t, e, "", false, "clean", "--module", "diskusage", "--yes", "--snapshot", "2026-12-14-100512")
	require.ErrorIs(t, err, diskusage.ErrSnapshotsRefused)
	assert.Contains(t, out, "the rule diskusage-snapshots is switched off in the broom configuration")

	// A configuration that is not JSON: only a dry run goes on.
	require.NoError(t, os.WriteFile(e.ConfigPath(), []byte("{not json"), 0o600))

	_, err = run(t, e, "", false, "clean", "--module", "diskusage", "--yes", "--snapshot", "2026-12-14-100512")
	require.ErrorIs(t, err, ErrConfigNotInForce)

	_, statErr := os.Stat(safedelete.LogPath(e))
	assert.True(t, os.IsNotExist(statErr), "nothing ran")
}

// errStopped is a tmutil stopped by a signal.
var errStopped = errors.New("tmutil reported a failure (exit status -1)")

// A command that ran and did not end well may have removed its
// snapshot (a tmutil stopped half way usually has): undo lists it as
// possibly removed, never as nothing.
func TestUndoListsASnapshotWhoseCommandDidNotEndWell(t *testing.T) {
	e := snapshotFixture(t)

	journal, err := safedelete.OpenStateLog(e)
	require.NoError(t, err)

	change := safedelete.StateChange{
		Module: "diskusage", Action: safedelete.ActionDeleteSnapshot,
		Target: "com.apple.TimeMachine.2026-12-14-100512.local", Path: "/System/Volumes/Data",
		Command: []string{"tmutil", "deletelocalsnapshots", "2026-12-14-100512"},
	}

	seq, err := journal.Start(change)
	require.NoError(t, err)
	require.NoError(t, journal.Done(seq, change, errStopped))
	require.NoError(t, journal.Close())

	out, err := run(t, e, "", false, "undo")
	require.NoError(t, err)
	assert.Contains(t, out, "com.apple.TimeMachine.2026-12-14-100512.local  on /System/Volumes/Data  "+
		"(tmutil did not end well: it may have been removed)")

	out, err = run(t, e, "", false, "undo", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, `"failed": true`)
}
