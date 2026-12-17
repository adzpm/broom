package diskusage

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
	"github.com/adzpm/broom/internal/safedelete"
)

// VolumeFile is the name of the file, in the root of a sandbox, that
// holds what the tools of macOS would print about a volume there. A
// sandbox never asks the real machine: its home is not the real one,
// and the snapshots of the real disk have nothing to do with it.
const VolumeFile = "volume.json"

// volumeFixture is the content of VolumeFile: the output of each tool,
// as it would print it, for every APFS volume of the sandbox.
type volumeFixture struct {
	// Capacities is what capacityScript prints.
	Capacities *string `json:"capacities"`
	// Snapshots is what 'diskutil apfs listSnapshots -plist' prints,
	// and SystemSnapshots what it prints for the system volume, /, when
	// it is given (Snapshots otherwise).
	Snapshots       *string `json:"snapshots"`
	SystemSnapshots *string `json:"system_snapshots"`
	// BackupStatus is what 'tmutil status -X' prints. Without it,
	// whether a backup runs is not known, and nothing is removed.
	BackupStatus *string `json:"backup_status"`
	// Destinations is what 'tmutil destinationinfo -X' prints. Without
	// it, nothing is known of a Time Machine disk.
	Destinations *string `json:"destinations"`
	// Mounts is the table of mounts; the startup disk's two volumes
	// when it is not given.
	Mounts []Mount `json:"mounts"`
}

// errNotInSandbox: the fixture of the sandbox has no answer.
var errNotInSandbox = errors.New("the sandbox has no answer for it")

// fixtureTools answers from the fixture of a sandbox; without one,
// nothing is known. A snapshot the sandbox's removal log says broom
// removed is no longer listed: removing one there changes the fixture
// as tmutil changes the disk, and nothing real.
type fixtureTools struct {
	fx volumeFixture

	mu      sync.Mutex
	removed map[string]bool // by name
}

// toolsFor picks where the answers come from: the tools of macOS on the
// real machine, the fixture file inside a sandbox.
func toolsFor(e env.Env) Tools {
	if !e.Sandboxed {
		return systemTools{}
	}

	return sandboxOf(e)
}

// sandboxOf reads the fixture of a sandbox, and its removal log for the
// snapshots removed there.
func sandboxOf(e env.Env) *fixtureTools {
	f := &fixtureTools{removed: removedIn(safedelete.LogPath(e))}

	// The sandbox's own file, read like any file nobody vouches for:
	// a regular file only, and never more than a tool may print.
	if data, err := plist.ReadRegular(e.SysPath(VolumeFile), toolOutputLimit); err == nil {
		_ = json.Unmarshal(data, &f.fx)
	}

	return f
}

// removedIn reads the names of the snapshots a removal log says were
// removed: the state lines of the module whose command reported
// success.
func removedIn(logPath string) map[string]bool {
	removed := make(map[string]bool)

	data, err := os.ReadFile(logPath)
	if err != nil {
		return removed
	}

	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, len(data)+1)

	for lines.Scan() {
		var rec safedelete.LogRecord

		if json.Unmarshal(lines.Bytes(), &rec) == nil && rec.Event == safedelete.EventStateDone &&
			rec.Result == safedelete.StateApplied && rec.Module == ModuleID && rec.Action == safedelete.ActionDeleteSnapshot {
			removed[rec.Target] = true
		}
	}

	return removed
}

func (f *fixtureTools) Capacities(context.Context, string) ([]byte, error) {
	if f.fx.Capacities == nil {
		return nil, errNotInSandbox
	}

	return []byte(*f.fx.Capacities), nil
}

func (f *fixtureTools) Snapshots(_ context.Context, mount string) ([]byte, error) {
	out := f.fx.Snapshots
	if mount == systemMount && f.fx.SystemSnapshots != nil {
		out = f.fx.SystemSnapshots
	}

	if out == nil {
		return nil, errNotInSandbox
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	return withoutRemoved([]byte(*out), f.removed), nil
}

func (f *fixtureTools) BackupStatus(context.Context) ([]byte, error) {
	if f.fx.BackupStatus == nil {
		return nil, errNotInSandbox
	}

	return []byte(*f.fx.BackupStatus), nil
}

func (f *fixtureTools) Destinations(context.Context) ([]byte, error) {
	if f.fx.Destinations == nil {
		return nil, errNotInSandbox
	}

	return []byte(*f.fx.Destinations), nil
}

func (f *fixtureTools) Mounts() ([]Mount, error) {
	if f.fx.Mounts != nil {
		return f.fx.Mounts, nil
	}

	return []Mount{
		{On: systemMount, From: "/dev/disk3s1s1", Type: apfsType},
		{On: dataMount, From: "/dev/disk3s5", Type: apfsType},
	}, nil
}

// remove takes the Time Machine snapshots of a date out of the
// fixture, as tmutil does on every disk, and says how many there were.
func (f *fixtureTools) remove(date string) int {
	f.mu.Lock()
	defer f.mu.Unlock()

	n := 0

	for _, out := range []*string{f.fx.Snapshots, f.fx.SystemSnapshots} {
		if out == nil {
			continue
		}

		for _, name := range snapshotNames([]byte(*out)) {
			if name == timeMachinePrefix+date+timeMachineSuffix && !f.removed[name] {
				f.removed[name] = true
				n++
			}
		}
	}

	return n
}

// simRemover is tmutil in a sandbox: it takes the snapshot out of the
// fixture and changes nothing real. It answers in the words and with
// the exit status tmutil gives on macOS 27.2.1.
type simRemover struct {
	fx *fixtureTools
}

func (s simRemover) DeleteSnapshot(_ context.Context, date string) (Output, error) {
	if !tmDate(date) {
		return Output{}, errBadDate
	}

	if s.fx.remove(date) == 0 {
		return Output{Stderr: "Failed to delete local snapshot '" + date + "'\n", Exit: exitTmutilFailed}, nil
	}

	return Output{Stdout: "Deleted local snapshot '" + date + "'\n"}, nil
}

// exitTmutilFailed is the exit status of tmutil for a date with no
// snapshot.
const exitTmutilFailed = 70

// snapshotNames lists the names in a list of snapshots, as diskutil
// prints it.
func snapshotNames(out []byte) []string {
	dict, err := plist.DecodeDict(out, snapshotLimits)
	if err != nil {
		return nil
	}

	raw, _ := dict["Snapshots"].([]any)
	names := make([]string, 0, len(raw))

	for _, item := range raw {
		if fields, ok := item.(map[string]any); ok {
			name, _ := fields["SnapshotName"].(string)
			names = append(names, name)
		}
	}

	return names
}

// withoutRemoved writes a list of snapshots again without those
// removed, in the form diskutil prints. A list it cannot read is
// handed on as it is, for the parser to refuse.
func withoutRemoved(out []byte, removed map[string]bool) []byte {
	if len(removed) == 0 {
		return out
	}

	dict, err := plist.DecodeDict(out, snapshotLimits)
	if err != nil {
		return out
	}

	raw, ok := dict["Snapshots"].([]any)
	if !ok {
		return out
	}

	var b strings.Builder

	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Snapshots</key><array>`)

	for _, item := range raw {
		fields, isDict := item.(map[string]any)
		if !isDict {
			return out
		}

		if name, _ := fields["SnapshotName"].(string); removed[name] {
			continue
		}

		b.WriteString("<dict>")

		for _, key := range slices.Sorted(maps.Keys(fields)) {
			switch v := fields[key].(type) {
			case string:
				b.WriteString("<key>" + html.EscapeString(key) + "</key><string>" + html.EscapeString(v) + "</string>")
			case bool:
				b.WriteString("<key>" + html.EscapeString(key) + "</key>" + map[bool]string{true: "<true/>", false: "<false/>"}[v])
			}
		}

		b.WriteString("</dict>")
	}

	b.WriteString("</array></dict></plist>")

	return []byte(b.String())
}
