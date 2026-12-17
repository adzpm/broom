package diskusage

// The external commands the module runs to read, all three only
// reading: osascript asks Foundation how much of a volume macOS can
// free on its own, diskutil lists the snapshots of an APFS volume, and
// tmutil says whether Time Machine is backing up and which disks it
// backs up to. The check that only
// the engine changes the disk allows exactly these three programs in
// this file, and holds each to the words it is run with here. The one
// command that removes a snapshot is in tmutil.go, and nowhere else.

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The programs, by full path: nothing is looked up in PATH.
const (
	osascriptPath = "/usr/bin/osascript"
	diskutilPath  = "/usr/sbin/diskutil"
	statusPath    = "/usr/bin/tmutil"
	// destinationsPath is tmutil too, held to another command line.
	destinationsPath = "/usr/bin/tmutil"
)

// toolTimeout bounds each command: one that does not answer in time
// is stopped, and what it was asked counts as unknown. Both answer in
// a tenth of a second on a local disk; a network volume whose server
// went away is what the limit is for.
const toolTimeout = 10 * time.Second

// toolOutputLimit is the most of a command's output that is kept. A
// list of snapshots takes some hundred bytes a snapshot, and APFS
// keeps a few hundred at most; more than this is not an answer.
const toolOutputLimit = 1 << 20

// Why a command gave no answer. Compare with errors.Is.
var (
	// errTestGuard: inside a test binary the tools of the real machine
	// are not run; tests give the module fakes.
	errTestGuard = errors.New("the tools of the real machine are not run inside a test")
	// errTooMuch: the command printed more than toolOutputLimit.
	errTooMuch = errors.New("more output than an answer takes")
	// errNotAPath: a mount point that is not an absolute path. statfs
	// gives none other; anything else could be read as an option (for
	// osascript, "-e<script>" is a second script).
	errNotAPath = errors.New("not an absolute path")
)

// Tools are the questions the module asks macOS about a volume,
// beyond the statistics of its filesystem. Each returns what the tool
// printed, unparsed: the parsers (parseCapacities, parseSnapshots)
// take it from there, and tests hand them recorded output.
type Tools interface {
	// Capacities asks Foundation for the capacity of the volume
	// mounted at mount: its total, what is available, and what is
	// available for important use (purgeable space included).
	Capacities(ctx context.Context, mount string) ([]byte, error)
	// Snapshots asks diskutil for the APFS snapshots of the volume
	// mounted at mount, as a property list.
	Snapshots(ctx context.Context, mount string) ([]byte, error)
}

// Lookout is what is asked right before a snapshot is removed, beyond
// the list of snapshots: whether Time Machine is backing up, and what
// is mounted (a snapshot someone browses is mounted).
type Lookout interface {
	// BackupStatus asks tmutil what Time Machine is doing, as a
	// property list ('tmutil status -X').
	BackupStatus(ctx context.Context) ([]byte, error)
	// Destinations asks tmutil which Time Machine disks are set up, as
	// a property list ('tmutil destinationinfo -X'). It needs no
	// permission, Full Disk Access included.
	Destinations(ctx context.Context) ([]byte, error)
	// Mounts lists every mounted filesystem, with where it was mounted
	// from: a mounted snapshot comes from "<name>@<device>".
	Mounts() ([]Mount, error)
}

// Mount is one entry of the table of mounts.
type Mount struct {
	// On is where it is mounted, From what was mounted, Type its
	// filesystem: "apfs". The names are those of a sandbox's
	// volume.json.
	On   string `json:"on"`
	From string `json:"from"`
	Type string `json:"type"`
}

// systemTools asks the tools of the real machine. Inside a test binary
// it runs nothing.
type systemTools struct{}

// capacityScript is the JavaScript osascript runs: it reads three
// resource values of the volume through Foundation's NSURL (what
// Finder shows as "Available" is the third) and prints them as three
// numbers, "-" for one macOS did not give, or "none" when it gave
// nothing. It sends no Apple event to any application, so it asks for
// no permission, and it changes nothing.
const capacityScript = `ObjC.import("Foundation");
function run(argv) {
  var url = $.NSURL.fileURLWithPathIsDirectory(argv[0], true);
  var keys = ["NSURLVolumeTotalCapacityKey", "NSURLVolumeAvailableCapacityKey",
    "NSURLVolumeAvailableCapacityForImportantUsageKey"];
  var values = url.resourceValuesForKeysError($(keys), null);
  if (values.isNil()) { return "none"; }
  return keys.map(function (k) {
    var v = values.objectForKey(k);
    return v.isNil() ? "-" : v.description.js;
  }).join(" ");
}`

// Capacities runs osascript with capacityScript. The mount point is an
// argument of the script, never part of its text.
func (systemTools) Capacities(ctx context.Context, mount string) ([]byte, error) {
	if !strings.HasPrefix(mount, "/") {
		return nil, errNotAPath
	}

	if testing.Testing() {
		return nil, errTestGuard
	}

	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()

	//nolint:gosec // a fixed program and script; the one variable argument is a mount point
	return output(exec.CommandContext(ctx, osascriptPath, "-l", "JavaScript", "-e", capacityScript, mount))
}

// Snapshots runs 'diskutil apfs listSnapshots -plist' for the volume
// mounted at mount. It lists; it creates, removes and mounts nothing.
func (systemTools) Snapshots(ctx context.Context, mount string) ([]byte, error) {
	if !strings.HasPrefix(mount, "/") {
		return nil, errNotAPath
	}

	if testing.Testing() {
		return nil, errTestGuard
	}

	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()

	//nolint:gosec // a fixed program and verb; the one variable argument is a mount point
	return output(exec.CommandContext(ctx, diskutilPath, "apfs", "listSnapshots", "-plist", mount))
}

// BackupStatus runs 'tmutil status -X'. It reads what Time Machine is
// doing; it starts, stops and mounts nothing.
func (systemTools) BackupStatus(ctx context.Context) ([]byte, error) {
	if testing.Testing() {
		return nil, errTestGuard
	}

	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()

	return output(exec.CommandContext(ctx, statusPath, "status", "-X"))
}

// Destinations runs 'tmutil destinationinfo -X'. It reads which Time
// Machine disks are set up; it mounts, changes and starts nothing.
func (systemTools) Destinations(ctx context.Context) ([]byte, error) {
	if testing.Testing() {
		return nil, errTestGuard
	}

	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()

	return output(exec.CommandContext(ctx, destinationsPath, "destinationinfo", "-X"))
}

// Mounts reads the table of mounts the system keeps, without waiting
// for any volume.
func (systemTools) Mounts() ([]Mount, error) {
	return mountTable()
}

// output runs a prepared command and returns what it printed on its
// standard output, at most toolOutputLimit bytes of it. A command that
// failed has no answer, whatever it printed.
func output(cmd *exec.Cmd) ([]byte, error) {
	out := &capped{limit: toolOutputLimit}
	cmd.Stdout = out

	err := cmd.Run()

	switch {
	case out.over:
		return nil, errTooMuch
	case err != nil:
		return nil, err
	default:
		return out.buf.Bytes(), nil
	}
}

// capped keeps what is written to it up to a limit and notes that
// there was more; it never fails a write, so the command is not
// stopped half way by a broken pipe.
type capped struct {
	buf   bytes.Buffer
	limit int
	over  bool
}

func (c *capped) Write(p []byte) (int, error) {
	room := c.limit - c.buf.Len()
	if len(p) > room {
		c.over = true
		c.buf.Write(p[:max(room, 0)])

		return len(p), nil
	}

	c.buf.Write(p)

	return len(p), nil
}
