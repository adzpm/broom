package diskusage

import (
	"slices"
	"strings"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/ui"
)

// What the view and the report say about a volume: the volume line,
// the line under it, and the page that shows all of it. Both draw the
// same lines; the view gives them its styles.

// lineKind says how a line of the volume page is drawn.
type lineKind int

const (
	lineText     lineKind = iota // a sentence, wrapped
	lineTitle                    // the volume
	lineHeading                  // a heading, in capitals
	lineFact                     // a label, a value and what it means
	lineSnapshot                 // a date, whose, and a remark
	lineCommand                  // a command to run, and what it does
	lineGap                      // an empty line
)

// pageLine is one line of the volume page, before it is drawn.
type pageLine struct {
	kind lineKind
	// label is the label of a fact, the date of a snapshot, or the
	// command of a command line.
	label string
	// value is the value of a fact, or whose a snapshot is.
	value string
	// text is a sentence, a title, a heading, or what a fact or a
	// command means.
	text string
	// muted draws a sentence quieter than the rest.
	muted bool
	// snapshot is the snapshot of a snapshot line, and offered tells
	// whether the page offers it for removal.
	snapshot Snapshot
	offered  bool
}

// Commands the page offers to the user, who runs them: broom's own,
// which removes one snapshot by its date after asking, and tmutil's
// thinning, which broom never runs. Neither needs administrator rights
// (see docs/DISK-USAGE.md, where the experiment that showed it is
// written down).
const (
	broomRemove = "broom clean --module diskusage --snapshot "
	tmutilThin  = "tmutil thinlocalsnapshots "
	// thinAmount is what the thinning command asks for, in bytes, and
	// its urgency: 10 GB, at level 4 of the levels 1 to 4 tmutil takes.
	thinAmount = " 10000000000 4"
)

// volumeSummary is the line that sums up a volume: under the folder
// list and in the report.
func volumeSummary(v Volume, known bool, sp Space) string {
	if !known {
		return i18n.T("diskusage.volume_unknown")
	}

	var line string

	if sp.PurgeableKnown {
		line = i18n.T("diskusage.volume_purgeable", "capacity", i18n.Bytes(v.Capacity), "used", i18n.Bytes(v.Used()),
			"available", i18n.Bytes(v.Available), "purgeable", i18n.Bytes(sp.Purgeable))
	} else {
		line = i18n.T("diskusage.volume", "capacity", i18n.Bytes(v.Capacity), "used", i18n.Bytes(v.Used()),
			"available", i18n.Bytes(v.Available))
	}

	if v.Type != "" {
		line += " (" + core.OneLine(v.Type) + ")"
	}

	return line
}

// volumeNote is the line under the volume line: what Finder counts,
// and how many snapshots there are.
func volumeNote(v Volume, known bool, sp Space) string {
	switch {
	case !known:
		return ""
	case !v.APFS():
		return i18n.T("diskusage.not_apfs")
	}

	// A question given up for another place: say so, and how to ask
	// again, rather than that macOS knows nothing.
	if sp.PurgeableWhy == whyStopped {
		return i18n.Text(whyStopped)
	}

	parts := make([]string, 0, 2) //nolint:mnd // what Finder counts, the snapshots

	if sp.PurgeableKnown {
		parts = append(parts, i18n.T("diskusage.finder_available", "available", i18n.Bytes(v.Available+sp.Purgeable)))
	} else {
		parts = append(parts, i18n.T("diskusage.purgeable_unknown"))
	}

	switch n := localSnapshots(sp); {
	case sp.Asking:
		return i18n.T("diskusage.asking")
	case !sp.SnapshotsKnown:
		parts = append(parts, i18n.T("diskusage.snapshots_unknown"))
	case n == 0:
		parts = append(parts, i18n.T("diskusage.snapshots_none"))
	default:
		parts = append(parts, i18n.N("diskusage.snapshots_count", n))
	}

	return strings.Join(parts, " · ")
}

// volumePage is everything the module knows about a volume: its
// totals, its snapshots, and how to get the space back. where is the
// measured place, as shown; screen tells the page of the interface,
// where snapshots are selected with keys, from the report.
//
// offer, on the page of the interface, says whether a snapshot is
// offered for removal, and why not when it is Time Machine's; it is nil
// for the report, which offers nothing.
func volumePage(where string, v Volume, known bool, sp Space, offer Offer) []pageLine {
	// The place is a path from the disk: a name in it may hold what
	// moves the cursor.
	title := core.Visible(where)
	if known && v.Mount != "" {
		title += " · " + core.Visible(v.Mount)
	}

	if known && v.Type != "" {
		title += " · " + core.OneLine(v.Type)
	}

	lines := []pageLine{{kind: lineTitle, text: title}, {kind: lineGap}}

	if !known {
		return append(lines, pageLine{kind: lineText, text: i18n.T("diskusage.volume_unknown")})
	}

	lines = append(lines, facts(v, sp)...)

	if !v.APFS() {
		return append(lines, pageLine{kind: lineGap}, pageLine{kind: lineText, text: i18n.T("diskusage.not_apfs") + "."})
	}

	lines = append(lines, snapshotLines(sp, offer)...)

	return append(lines, remedy(v, sp, offer != nil)...)
}

// facts are the totals of a volume, a line each.
func facts(v Volume, sp Space) []pageLine {
	unknown := i18n.T("diskusage.unknown_size")

	purgeable := pageLine{kind: lineFact, label: i18n.T("diskusage.fact_purgeable"), value: unknown}
	available := pageLine{
		kind: lineFact, label: i18n.T("diskusage.fact_available"), value: unknown,
		text: i18n.T("diskusage.available_unknown"),
	}

	switch {
	case sp.Asking:
		purgeable.value, purgeable.text = "…", i18n.T("diskusage.asking")
		available.value, available.text = "…", ""
	case sp.PurgeableKnown:
		purgeable.value, purgeable.text = i18n.Bytes(sp.Purgeable), i18n.T("diskusage.purgeable_note")
		available.value, available.text = i18n.Bytes(v.Available+sp.Purgeable), i18n.T("diskusage.available_note")
	case sp.PurgeableWhy != "":
		purgeable.text = i18n.Text(sp.PurgeableWhy)
	}

	used := pageLine{kind: lineFact, label: i18n.T("diskusage.fact_used"), value: i18n.Bytes(v.Used())}
	if v.APFS() {
		used.text = i18n.T("diskusage.used_note")
	}

	return []pageLine{
		{kind: lineFact, label: i18n.T("diskusage.fact_capacity"), value: i18n.Bytes(v.Capacity)},
		used,
		{
			kind: lineFact, label: i18n.T("diskusage.fact_free"), value: i18n.Bytes(v.Available),
			text: i18n.T("diskusage.free_note"),
		},
		purgeable,
		available,
	}
}

// Offer says whether the page offers a snapshot for removal, and, for
// a Time Machine snapshot it does not offer, why, in a sentence.
type Offer func(s Snapshot) (bool, string)

// offerOf asks offer about a snapshot; nothing is offered without one.
func offerOf(offer Offer, s Snapshot) (bool, string) {
	if offer == nil {
		return false, ""
	}

	return offer(s)
}

// snapshotLines list the snapshots of a volume, a line each: when,
// whose, whether macOS may remove it by itself, and the name of one
// that is neither Time Machine's nor macOS's.
//
// A Time Machine snapshot the page does not offer is listed with the
// mark of one that cannot be selected, and why is said once.
func snapshotLines(sp Space, offer Offer) []pageLine {
	heading := i18n.T("diskusage.snapshots_heading")
	if sp.SnapshotsKnown {
		heading += " · " + i18n.Itoa(localSnapshots(sp))
	}

	rows, system, listed := snapshotRows(sp, offer)
	lines := append([]pageLine{{kind: lineGap}, {kind: lineHeading, text: heading}}, rows...)

	switch {
	case sp.Asking:
		return append(lines, pageLine{kind: lineText, text: i18n.T("diskusage.asking")})
	case !sp.SnapshotsKnown:
		return append(lines, pageLine{
			kind: lineText, text: i18n.T("diskusage.snapshots_unknown_text", "why", i18n.Text(sp.SnapshotsWhy)),
		})
	case listed == 0:
		lines = append(lines, pageLine{kind: lineText, text: i18n.T("diskusage.snapshots_none_text")})
	}

	// More than are shown: counted, so that the list is not taken for
	// all of them.
	if more := sp.SnapshotsTotal - len(sp.Snapshots); more > 0 {
		lines = append(lines, pageLine{kind: lineText, text: i18n.N("diskusage.snapshots_more", more)})
	}

	if listed > 0 {
		lines = append(lines, pageLine{
			kind: lineText, muted: true, text: i18n.T("diskusage.snapshot_sizes", "why", i18n.Text(whySizeUnknown)),
		})
	}

	// Every Mac has the snapshot of its sealed system: said once, for
	// what it is, and not counted with those that hold space.
	if system > 0 {
		lines = append(lines, pageLine{kind: lineText, muted: true, text: i18n.T("diskusage.snapshot_system")})
	}

	return lines
}

// snapshotRows are a line per snapshot but the sealed system, then why
// the Time Machine snapshots the page does not offer stay, each reason
// once; and how many of the sealed system there are and how many were
// listed.
func snapshotRows(sp Space, offer Offer) ([]pageLine, int, int) {
	var (
		lines          []pageLine
		system, listed int
		whyNot         []string
	)

	for _, s := range sp.Snapshots {
		if s.Kind == SnapshotSystem {
			system++

			continue
		}

		listed++

		offered, why := offerOf(offer, s)
		if why != "" && !slices.Contains(whyNot, why) {
			whyNot = append(whyNot, why)
		}

		lines = append(lines, pageLine{
			kind: lineSnapshot, label: snapshotDate(s), value: snapshotKind(s), text: snapshotRemark(s),
			snapshot: s, offered: offered,
		})
	}

	for _, why := range whyNot {
		lines = append(lines, pageLine{kind: lineText, muted: true, text: why})
	}

	return lines, system, listed
}

// localSnapshots counts the snapshots that hold space a user may want
// back: all of them but the sealed system of macOS.
func localSnapshots(sp Space) int {
	n := max(sp.SnapshotsTotal, len(sp.Snapshots))

	for _, s := range sp.Snapshots {
		if s.Kind == SnapshotSystem {
			n--
		}
	}

	return max(n, 0)
}

// snapshotDate is when a snapshot was taken, to the minute, or that
// this is not known.
func snapshotDate(s Snapshot) string {
	if s.Date.IsZero() {
		return i18n.T("diskusage.snapshot_no_date")
	}

	return i18n.Date(s.Date) + " " + s.Date.Format("15:04")
}

// snapshotKind says whose a snapshot is.
func snapshotKind(s Snapshot) string {
	switch s.Kind {
	case SnapshotTimeMachine:
		return i18n.T("diskusage.snapshot_time_machine")
	case SnapshotUpdate, SnapshotSystem:
		return i18n.T("diskusage.snapshot_update")
	case SnapshotOther:
		return i18n.T("diskusage.snapshot_other")
	default:
		return i18n.T("diskusage.snapshot_other")
	}
}

// snapshotRemark is the name of a snapshot of another application,
// which is all that tells it apart, or the date a Time Machine snapshot
// is named by on the command line, and whether macOS removes a
// snapshot by itself.
func snapshotRemark(s Snapshot) string {
	var parts []string

	if s.Kind == SnapshotOther {
		parts = append(parts, core.Visible(s.Name))
	}

	if date := TimeMachineDate(s); date != "" {
		parts = append(parts, date)
	}

	if s.PurgeableKnown {
		if s.Purgeable {
			parts = append(parts, i18n.T("diskusage.snapshot_purgeable"))
		} else {
			parts = append(parts, i18n.T("diskusage.snapshot_kept"))
		}
	}

	return strings.Join(parts, " · ")
}

// remedy says how to get the space back now: how broom removes a Time
// Machine snapshot, and the thinning the user may run in Terminal.
func remedy(v Volume, sp Space, screen bool) []pageLine {
	lines := []pageLine{{kind: lineGap}, {kind: lineHeading, text: i18n.T("diskusage.remedy_heading")}}

	var oldest, others bool

	date := ""

	for _, s := range sp.Snapshots {
		if d := TimeMachineDate(s); d != "" && !oldest {
			date, oldest = d, true
		}

		if s.Kind != SnapshotTimeMachine && s.Kind != SnapshotSystem {
			others = true
		}
	}

	if oldest {
		intro := i18n.T("diskusage.remedy_command")
		if screen {
			intro = i18n.T("diskusage.remedy_select")
		}

		lines = append(lines,
			pageLine{kind: lineText, text: intro},
			pageLine{kind: lineCommand, label: broomRemove + date, text: i18n.T("diskusage.remedy_broom")},
		)

		if mount, ok := thinTarget(v.Mount); ok {
			lines = append(lines,
				pageLine{kind: lineText, text: i18n.T("diskusage.remedy_tmutil")},
				pageLine{
					kind: lineCommand, label: tmutilThin + mount + thinAmount, text: i18n.T("diskusage.remedy_thin"),
				})
		}

		lines = append(lines, pageLine{kind: lineText, text: i18n.T("diskusage.remedy_loss")})
	} else if sp.SnapshotsKnown {
		lines = append(lines, pageLine{kind: lineText, text: i18n.T("diskusage.remedy_no_time_machine")})
	}

	if others {
		lines = append(lines, pageLine{kind: lineText, text: i18n.T("diskusage.remedy_others"), muted: true})
	}

	return append(lines, pageLine{kind: lineText, text: i18n.T("diskusage.remedy_purgeable"), muted: true})
}

// thinTarget is the volume as the thinning command names it: / for the
// startup disk, whose data volume tmutil finds from there, and any
// other mount point quoted for the shell. A mount point with a
// character that does not draw, or a quote, is not offered: what is
// shown must be what can be typed.
func thinTarget(mount string) (string, bool) {
	switch {
	case mount == systemMount || mount == dataMount:
		return systemMount, true
	case mount == "" || core.OneLine(mount) != mount || strings.ContainsAny(mount, `'\`):
		return "", false
	case strings.Trim(mount, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._-") == "":
		return mount, true
	default:
		return "'" + mount + "'", true
	}
}

// columns are the widths of the columns of the page: the labels of
// the facts, and the dates and kinds of the snapshots.
type columns struct {
	label, date, kind int
}

func columnsOf(page []pageLine) columns {
	var c columns

	for _, l := range page {
		switch l.kind {
		case lineFact:
			c.label = max(c.label, ui.StringWidth(l.label))
		case lineSnapshot:
			c.date = max(c.date, ui.StringWidth(l.label))
			c.kind = max(c.kind, ui.StringWidth(l.value))
		case lineText, lineTitle, lineHeading, lineCommand, lineGap:
		}
	}

	return c
}
