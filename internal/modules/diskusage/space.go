package diskusage

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
)

// Space is what macOS says about a volume beyond the statistics of its
// filesystem: how much of it macOS frees by itself when space is
// needed, and the local snapshots it keeps. Either may be unknown, and
// unknown is never shown as zero.
type Space struct {
	// Purgeable is what macOS frees by itself when space is needed
	// (caches it may drop, local snapshots it may remove), when
	// PurgeableKnown. Finder counts it as available; statfs, df and
	// Volume.Available do not.
	Purgeable      int64
	PurgeableKnown bool
	// PurgeableWhy says, in English, why Purgeable is not known.
	PurgeableWhy string

	// Snapshots are the local snapshots of the volume, oldest first,
	// those of unknown date last, when SnapshotsKnown: at most
	// maxSnapshots of them. SnapshotsTotal is how many diskutil listed.
	Snapshots      []Snapshot
	SnapshotsTotal int
	SnapshotsKnown bool
	// SnapshotsWhy says, in English, why Snapshots is not known.
	SnapshotsWhy string

	// Others are the snapshots of the other mounted APFS volumes, when
	// OthersKnown: tmutil removes a date on every mounted disk, so a
	// Time Machine snapshot whose moment another volume has is not
	// offered for removal.
	Others      []Snapshot
	OthersKnown bool

	// Asking is true while macOS has not answered yet: nothing is known,
	// and the view says it is asking rather than that it is unknown.
	Asking bool
}

// Snapshot is one local APFS snapshot of a volume.
type Snapshot struct {
	// Name is the name APFS knows it by, as diskutil printed it (cut to
	// maxSnapshotName bytes); untrusted text.
	Name string
	// UUID identifies it, as diskutil printed it.
	UUID string
	// Volume is the mount point of the volume it is a snapshot of.
	Volume string
	// Kind says whose it is, by its name.
	Kind SnapshotKind
	// Date is when it was taken, where its name says (Time Machine's
	// do); zero when not known.
	Date time.Time
	// Purgeable tells whether macOS may remove it by itself when space
	// is needed, when PurgeableKnown.
	Purgeable, PurgeableKnown bool
}

// SnapshotKind says whose a snapshot is.
type SnapshotKind int

// The kinds of snapshots, told apart by name.
const (
	// SnapshotOther is a snapshot of another application (a backup
	// tool) or one broom cannot attribute.
	SnapshotOther SnapshotKind = iota
	// SnapshotTimeMachine is a local snapshot of Time Machine:
	// com.apple.TimeMachine.2026-12-17-174129.local.
	SnapshotTimeMachine
	// SnapshotUpdate is a snapshot macOS took for a system update,
	// com.apple.os.update-..., on a volume other than the system's. It
	// is not Time Machine's.
	SnapshotUpdate
	// SnapshotSystem is a snapshot of an update on the system volume,
	// /: the sealed system of macOS, which the Mac runs from. Every Mac
	// has one; it is macOS itself, not space to get back.
	SnapshotSystem
)

// String is the kind as the JSON report writes it.
func (k SnapshotKind) String() string {
	switch k {
	case SnapshotTimeMachine:
		return "time-machine"
	case SnapshotUpdate:
		return "macos-update"
	case SnapshotSystem:
		return "macos-system"
	case SnapshotOther:
	}

	return otherKind
}

// otherKind is how the JSON report writes the kind of a snapshot that
// is neither Time Machine's nor macOS's.
const otherKind = "other"

// Why a value is not known, in English: data texts, translated where a
// person reads them, kept as they are in the JSON report.
const (
	whyNotAPFS     = "the volume is not APFS; broom asks only APFS volumes"
	whyNoAnswer    = "macOS did not answer"
	whyNotUnderst  = "macOS answered in a way broom does not understand"
	whyNotReported = "macOS does not report it for this volume"
	whyNoVolume    = "the volume could not be read"
	whySizeUnknown = "not reported by macOS"
)

// The names macOS gives its own snapshots.
const (
	timeMachinePrefix = "com.apple.TimeMachine."
	timeMachineSuffix = ".local"
	updatePrefix      = "com.apple.os.update-"
	// timeMachineDate is the date in the name of a Time Machine
	// snapshot, in the time of the Mac, as tmutil prints it.
	timeMachineDate = "2006-01-02-150405"
)

// Bounds on what is kept of an answer.
const (
	// maxSnapshots is the most snapshots shown of one volume; APFS
	// itself keeps a few hundred at most. More are counted, not shown.
	maxSnapshots = 1000
	// maxSnapshotName is the most bytes of a name kept: APFS names are
	// at most 255 bytes.
	maxSnapshotName = 255
	// maxUUID is the length of a UUID written out.
	maxUUID = 36
)

// snapshotLimits bound the decoding of diskutil's property list.
var snapshotLimits = plist.Limits{Size: toolOutputLimit, Depth: snapshotDepth, Nodes: toolOutputLimit / minValueBytes}

// What a list of snapshots holds: a dictionary of a list of
// dictionaries, a few values each. The depth has room to spare; the
// number of values is what the largest output a tool may print can
// hold, every value taking at least minValueBytes (<true/> is seven),
// so a list is never refused for its length, only cut where it is
// shown.
const (
	snapshotDepth = 8
	minValueBytes = 7
)

// The data volume and the system volume of the startup disk are one
// group: Time Machine's snapshots are on the first, the snapshot of the
// sealed system on the second, and both take space from the same
// container. Measuring either lists the snapshots of both.
const (
	systemMount = "/"
	dataMount   = "/System/Volumes/Data"
)

// Inspect asks macOS about the volume vol, which the place measured is
// on. It is a variable for the captures of the screens.
var Inspect = inspect

// inspect asks the tools of e about vol.
func inspect(ctx context.Context, e env.Env, vol Volume) Space {
	return ask(ctx, toolsFor(e), vol, e.Now().Location())
}

// ask puts the questions to tools and reads the answers. A date in a
// snapshot's name is read in loc, the time of the Mac.
func ask(ctx context.Context, tools Tools, vol Volume, loc *time.Location) Space {
	if !vol.APFS() {
		return Space{PurgeableWhy: whyNotAPFS, SnapshotsWhy: whyNotAPFS}
	}

	// One limit for all the questions together, not one each: three
	// tools that hang take ten seconds, not thirty.
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()

	var sp Space

	out, err := tools.Capacities(ctx, vol.Mount)

	switch purgeable, perr := parseCapacities(out); {
	case err != nil:
		sp.PurgeableWhy = whyNoAnswer
	case errors.Is(perr, errNotReported):
		sp.PurgeableWhy = whyNotReported
	case perr != nil:
		sp.PurgeableWhy = whyNotUnderst
	default:
		sp.Purgeable, sp.PurgeableKnown = purgeable, true
	}

	all, known, why := snapshotsOf(ctx, tools, vol.Mount, loc)
	sp.SnapshotsKnown, sp.SnapshotsWhy, sp.SnapshotsTotal = known, why, len(all)
	sp.Snapshots = all[:min(len(all), maxSnapshots)]

	if look, ok := tools.(Lookout); ok && known {
		sp.Others, sp.OthersKnown = othersOf(ctx, tools, look, groupOf(vol.Mount), loc)
	}

	return sp
}

// othersOf lists the snapshots of every mounted APFS volume that is not
// one of the group listed already. Unknown when one does not answer.
func othersOf(ctx context.Context, tools Tools, look Lookout, group []string, loc *time.Location) ([]Snapshot, bool) {
	mounts, err := look.Mounts()
	if err != nil {
		return nil, false
	}

	seen := make(map[string]bool)
	for _, g := range group {
		seen[g] = true
	}

	var others []Snapshot

	for _, m := range mounts {
		if m.Type != apfsType || strings.Contains(m.From, "@") || seen[m.On] {
			continue
		}

		seen[m.On] = true

		out, err := tools.Snapshots(ctx, m.On)
		if err != nil {
			return nil, false
		}

		list, err := parseSnapshots(out, m.On, loc)
		if err != nil {
			return nil, false
		}

		others = append(others, list...)
	}

	return others, true
}

// snapshotsOf lists the snapshots of the volume mounted at mount, and
// of the other volume of the startup disk's group when it is one of
// them. Unknown when one of the answers is missing.
func snapshotsOf(ctx context.Context, tools Tools, mount string, loc *time.Location) ([]Snapshot, bool, string) {
	mounts := groupOf(mount)

	var (
		all  []Snapshot
		seen = make(map[string]bool)
	)

	for _, m := range mounts {
		out, err := tools.Snapshots(ctx, m)
		if err != nil {
			return nil, false, whyNoAnswer
		}

		list, err := parseSnapshots(out, m, loc)
		if err != nil {
			return nil, false, whyNotUnderst
		}

		for _, s := range list {
			// One snapshot is listed once, whichever volume named it.
			if s.UUID != "" && seen[s.UUID] {
				continue
			}

			seen[s.UUID] = true

			all = append(all, s)
		}
	}

	sortSnapshots(all)

	return all, true, ""
}

// groupOf is the volumes listed together with the one mounted at
// mount: the data and system volumes of the startup disk, or it alone.
func groupOf(mount string) []string {
	if mount == dataMount || mount == systemMount {
		return []string{dataMount, systemMount}
	}

	return []string{mount}
}

// sortSnapshots puts the oldest first and those of unknown date last,
// each group by name.
func sortSnapshots(list []Snapshot) {
	slices.SortStableFunc(list, func(a, b Snapshot) int {
		switch {
		case a.Date.IsZero() != b.Date.IsZero():
			if a.Date.IsZero() {
				return 1
			}

			return -1
		case !a.Date.Equal(b.Date):
			return a.Date.Compare(b.Date)
		default:
			return strings.Compare(a.Name, b.Name)
		}
	})
}

// Why the output of capacityScript gives no purgeable space.
var (
	// errCapacities: it is not three numbers that hold together.
	errCapacities = errors.New("not the capacities of a volume")
	// errNotReported: Foundation says nothing is available for
	// important use on a volume that has free space, as it does for a
	// disk image: it does not measure that volume, and nothing can be
	// said of what macOS would purge there.
	errNotReported = errors.New("no capacity for important use reported")
)

// parseCapacities reads what capacityScript printed: the total
// capacity, the available capacity and the capacity available for
// important use, in bytes. What macOS frees by itself is the last less
// the second, and only an answer that holds together gives it.
func parseCapacities(out []byte) (int64, error) {
	const fields = 3

	parts := strings.Fields(string(bytes.TrimSpace(out)))
	if len(parts) != fields {
		return 0, errCapacities
	}

	var n [fields]int64

	for i, p := range parts {
		// Digits only: no sign, no exponent, no fraction, at most what
		// an int64 holds.
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return 0, errCapacities
		}

		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return 0, errCapacities
		}

		n[i] = v
	}

	total, available, important := n[0], n[1], n[2]

	switch {
	case total <= 0 || available > total || important > total:
		return 0, errCapacities
	case important == 0 && available > 0:
		return 0, errNotReported
	case important < available:
		return 0, errCapacities
	}

	return important - available, nil
}

// errSnapshots: the output of diskutil is not a list of snapshots.
var errSnapshots = errors.New("not a list of snapshots")

// parseSnapshots reads the property list 'diskutil apfs listSnapshots
// -plist' printed for the volume mounted at mount. A snapshot without
// a name is not one; a value of another type than diskutil writes is
// taken as not given.
func parseSnapshots(out []byte, mount string, loc *time.Location) ([]Snapshot, error) {
	if len(out) > toolOutputLimit {
		return nil, errSnapshots
	}

	dict, err := plist.DecodeDict(out, snapshotLimits)
	if err != nil {
		return nil, errSnapshots
	}

	raw, ok := dict["Snapshots"].([]any)
	if !ok {
		return nil, errSnapshots
	}

	list := make([]Snapshot, 0, len(raw))

	for _, item := range raw {
		fields, isDict := item.(map[string]any)
		if !isDict {
			return nil, errSnapshots
		}

		name, _ := fields["SnapshotName"].(string)
		if name == "" {
			return nil, errSnapshots
		}

		s := Snapshot{Name: cut(name, maxSnapshotName), Volume: mount}

		if id, isText := fields["SnapshotUUID"].(string); isText {
			s.UUID = cut(id, maxUUID)
		}

		s.Purgeable, s.PurgeableKnown = fields["Purgeable"].(bool)
		s.Kind, s.Date = classify(name, loc)

		// The snapshot of an update that the system volume holds is the
		// sealed system itself.
		if s.Kind == SnapshotUpdate && mount == systemMount {
			s.Kind = SnapshotSystem
		}

		list = append(list, s)
	}

	return list, nil
}

// classify tells whose a snapshot is, and when it was taken where its
// name says.
func classify(name string, loc *time.Location) (SnapshotKind, time.Time) {
	switch {
	case strings.HasPrefix(name, timeMachinePrefix) && strings.HasSuffix(name, timeMachineSuffix):
		stamp := strings.TrimSuffix(strings.TrimPrefix(name, timeMachinePrefix), timeMachineSuffix)

		// The date must be exactly what Time Machine writes: parsing
		// alone takes a fraction after the seconds ("174129.5"), so the
		// date is written again and must come out the same. Named like
		// Time Machine's, dated like nothing it writes: not vouched for,
		// and no command is built from it.
		when, err := time.ParseInLocation(timeMachineDate, stamp, loc)
		if err != nil || when.Format(timeMachineDate) != stamp {
			return SnapshotOther, time.Time{}
		}

		return SnapshotTimeMachine, when
	case strings.HasPrefix(name, updatePrefix):
		return SnapshotUpdate, time.Time{}
	default:
		return SnapshotOther, time.Time{}
	}
}

// cut keeps at most n bytes of s, ending on a whole character.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}

	s = s[:n]
	for !utf8.ValidString(s) && s != "" {
		s = s[:len(s)-1]
	}

	return s
}

// TimeMachineDate is the date of a Time Machine snapshot as tmutil
// writes it and takes it, read from its name: 2026-12-17-174129.
func TimeMachineDate(s Snapshot) string {
	if s.Kind != SnapshotTimeMachine || s.Date.IsZero() {
		return ""
	}

	date := s.Date.Format(timeMachineDate)
	if s.Name != timeMachinePrefix+date+timeMachineSuffix {
		return ""
	}

	return date
}
