package diskusage

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// entryJSON is one entry of the tree in the JSON report.
type entryJSON struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Type  string `json:"type"`
	Size  int64  `json:"size"`
	Items int64  `json:"items"`
	// Access is "full", "partial" (the size is a lower bound) or "none"
	// (the size is unknown, not zero).
	Access string `json:"access"`
	// Note says why an entry was not measured, or how it was counted.
	Note     string      `json:"note,omitempty"`
	Children []entryJSON `json:"children,omitempty"`
}

// volumeJSON is the volume of the measured place. A value macOS did
// not give is null, never zero, and a note says why.
//
// The names are those the JSON report had before the view said more
// than one free figure, and stay for scripts. On the screen: Available
// (statfs f_bavail, what df calls Avail) is "Free";
// AvailableWithPurgeable is "Available", as Finder counts; Free
// (f_bfree, blocks reserved for the system included) is not shown,
// and Used is Capacity less it. docs/DISK-USAGE.md has the table.
type volumeJSON struct {
	Capacity  int64  `json:"capacity"`
	Free      int64  `json:"free"`
	Available int64  `json:"available"`
	Used      int64  `json:"used"`
	Type      string `json:"type,omitempty"`
	Mount     string `json:"mount,omitempty"`
	Note      string `json:"note,omitempty"`
	// Purgeable is what macOS frees by itself when space is needed;
	// AvailableWithPurgeable is Available and Purgeable together, what
	// Finder counts as available.
	Purgeable              *int64 `json:"purgeable"`
	AvailableWithPurgeable *int64 `json:"available_with_purgeable"`
	PurgeableNote          string `json:"purgeable_note,omitempty"`
	// Snapshots is null when not known, and an empty list when there
	// are none.
	Snapshots []snapshotJSON `json:"snapshots"`
	// SnapshotsTotal is how many diskutil listed, null when not known:
	// more than are in Snapshots when they were too many to list.
	SnapshotsTotal *int   `json:"snapshots_total"`
	SnapshotsNote  string `json:"snapshots_note,omitempty"`
}

// snapshotJSON is one local snapshot.
type snapshotJSON struct {
	Name   string `json:"name"`
	UUID   string `json:"uuid,omitempty"`
	Volume string `json:"volume"`
	// Kind is "time-machine", "macos-update", "macos-system" (the
	// sealed system on /) or "other".
	Kind string `json:"kind"`
	// Date is null when the name of the snapshot does not say it.
	Date *string `json:"date"`
	// Purgeable is whether macOS may remove it by itself; null when
	// diskutil did not say.
	Purgeable *bool `json:"purgeable"`
	// Size is always null: macOS does not report it.
	Size     *int64 `json:"size"`
	SizeNote string `json:"size_note"`
}

type reportJSON struct {
	Root      string `json:"root"`
	Depth     int    `json:"depth"`
	ScannedMS int64  `json:"scanned_ms"`
	SizeNote  string `json:"size_note"`
	// Volume is null when the volume could not be read.
	Volume     *volumeJSON `json:"volume"`
	VolumeNote string      `json:"volume_note,omitempty"`
	Tree       entryJSON   `json:"tree"`
}

const sizeNote = "allocated size on disk, hard links counted once; symbolic links not followed; " +
	"other filesystems not entered"

// Report measures a folder or a volume and prints its tree to a depth.
func (Module) Report(ctx context.Context, opts module.ReportOptions, out io.Writer) error {
	e := opts.Env

	path := e.Home
	if opts.Path != "" {
		path = e.Expand(opts.Path)
	}

	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}

	// macOS is asked about the volume while the place is measured, as
	// the view does: its programs take a while to start, most of all
	// from a cold disk, and nothing of the measure depends on them.
	vol, known, answer := askAbout(ctx, e, path)

	res, err := Scan(ctx, path, nil, e.Now)

	sp := answer(err != nil)
	if err != nil {
		return err
	}

	depth := max(opts.Depth, 0)

	if opts.JSON {
		return reportJSONTo(out, res, depth, vol, known, sp)
	}

	// What a person reads: a name with a line feed or an escape sequence
	// in it is printed quoted, and nothing else gets through either.
	out = core.TextWriter(out)

	fmt.Fprintln(out, i18n.T("diskusage.report_head", "path", core.Visible(e.Tilde(res.Path)),
		"size", sizeText(res.Root.Size, res.Root.Unread > 0), "items", items(res.Root.Items), "time", seconds(res.Took)))
	fmt.Fprintln(out, volumeSummary(vol, known, sp))

	if note := volumeNote(vol, known, sp); note != "" {
		fmt.Fprintln(out, note)
	}

	fmt.Fprintln(out)
	text(out, res.Root, res.Root.Size, depth, "")

	if res.Root.Unread > 0 {
		fmt.Fprintln(out, "\n"+i18n.N("diskusage.report_unread", res.Root.Unread, "hint", i18n.Text(core.FullDiskAccessHint)))
	}

	// The volume in full, as the view's page shows it: its title is
	// the head of the report already.
	if known {
		fmt.Fprintln(out)
		printPage(out, volumePage("", vol, known, sp, nil)[2:])
	}

	return nil
}

// askAbout asks macOS about the volume of path, if it can be read, in
// a goroutine of its own. answer waits for what macOS said; called off,
// it ends the question first. Either way no program of it outlives the
// call of answer.
func askAbout(ctx context.Context, e env.Env, path string) (Volume, bool, func(callOff bool) Space) {
	vol, err := VolumeOf(path)
	if err != nil {
		return vol, false, func(bool) Space { return Space{} }
	}

	asking, cancel := context.WithCancel(ctx)
	space := make(chan Space, 1)
	inspect := Inspect

	go func() { space <- inspect(asking, e, vol) }()

	return vol, true, func(callOff bool) Space {
		if callOff {
			cancel()
		}

		sp := <-space

		cancel()

		return sp
	}
}

func reportJSONTo(out io.Writer, res *Result, depth int, vol Volume, known bool, sp Space) error {
	report := reportJSON{
		Root: res.Path, Depth: depth, ScannedMS: res.Took.Milliseconds(), SizeNote: sizeNote,
		Tree: entry(res.Path, res.Root, depth),
	}

	if known {
		report.Volume = volumeReport(vol, sp)
	} else {
		report.VolumeNote = whyNoVolume
	}

	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")

	return enc.Encode(report)
}

// volumeReport is the volume in the JSON report.
func volumeReport(vol Volume, sp Space) *volumeJSON {
	v := &volumeJSON{
		Capacity: vol.Capacity, Free: vol.Free, Available: vol.Available, Used: vol.Used(), Type: vol.Type,
		Mount: vol.Mount, PurgeableNote: sp.PurgeableWhy, SnapshotsNote: sp.SnapshotsWhy,
	}

	if vol.APFS() {
		v.Note = apfsNote
	}

	if sp.PurgeableKnown {
		purgeable, with := sp.Purgeable, vol.Available+sp.Purgeable
		v.Purgeable, v.AvailableWithPurgeable = &purgeable, &with
	}

	if sp.SnapshotsKnown {
		total := sp.SnapshotsTotal
		v.SnapshotsTotal = &total
		v.Snapshots = make([]snapshotJSON, 0, len(sp.Snapshots))

		for _, s := range sp.Snapshots {
			j := snapshotJSON{
				Name: s.Name, UUID: s.UUID, Volume: s.Volume, Kind: s.Kind.String(), SizeNote: whySizeUnknown,
			}

			if !s.Date.IsZero() {
				date := s.Date.Format(time.RFC3339)
				j.Date = &date
			}

			if s.PurgeableKnown {
				purgeable := s.Purgeable
				j.Purgeable = &purgeable
			}

			v.Snapshots = append(v.Snapshots, j)
		}
	}

	return v
}

// printPage prints the volume page as text, for a person: what the
// view shows on its page, without styles.
func printPage(out io.Writer, lines []pageLine) {
	c := columnsOf(lines)

	for _, l := range lines {
		switch l.kind {
		case lineGap:
			fmt.Fprintln(out)
		case lineHeading:
			fmt.Fprintln(out, i18n.Upper(i18n.Lang(), l.text))
		case lineFact:
			line := ui.PadRight(l.label, c.label) + "  " + padLeft(l.value, sizeColumn) + "  " + l.text
			fmt.Fprintln(out, strings.TrimRight(line, " "))
		case lineSnapshot:
			line := "  " + ui.PadRight(l.label, c.date) + "  " + ui.PadRight(l.value, c.kind) + "  " + l.text
			fmt.Fprintln(out, strings.TrimRight(line, " "))
		case lineCommand:
			fmt.Fprintln(out, "  "+l.label)
			fmt.Fprintln(out, "    "+l.text)
		case lineText, lineTitle:
			fmt.Fprintln(out, l.text)
		}
	}
}

// sizeText shows a size, as a lower bound when parts were unreadable.
func sizeText(size int64, partial bool) string {
	if partial {
		return "≥ " + i18n.Bytes(size)
	}

	return i18n.Bytes(size)
}

func text(out io.Writer, d *Dir, total int64, depth int, indent string) {
	if depth <= 0 {
		return
	}

	for _, r := range rows(d, bySize) {
		size, mark := rowSize(r), rowMark(r)
		if mark != "" {
			mark = "  [" + core.OneLine(mark) + "]"
		}

		name := core.Visible(r.Name)
		if r.Dir != nil {
			name += "/"
		}

		fmt.Fprintf(out, "%s%s  %s  %s%s\n", indent, padLeft(size, reportSizeColumn),
			padLeft(percent(r.Size, total), reportPercentColumn), name, mark)

		if r.Dir != nil && r.Dir.Flags&(flagMount|flagAlias|flagDenied) == 0 {
			text(out, r.Dir, total, depth-1, indent+"    ")
		}
	}
}

// The columns of the text report: the size and the share.
const (
	reportSizeColumn    = 10
	reportPercentColumn = 5
)

// Words of the size column and of remarks.
const (
	notCounted = "-"
)

// rowSize is the size column of a row.
func rowSize(r Row) string {
	switch {
	case r.Dir != nil && r.Dir.Flags&flagDenied != 0 && len(r.Dir.Dirs)+len(r.Dir.Files) == 0:
		return i18n.T("diskusage.unknown_size")
	case r.Dir != nil && r.Dir.Flags&(flagMount|flagAlias) != 0:
		return notCounted
	case r.File != nil && r.File.Flags&fileUnread != 0:
		return i18n.T("diskusage.unknown_size")
	case r.Dir != nil:
		return sizeText(r.Size, r.Dir.Unread > 0)
	default:
		return i18n.Bytes(r.Size)
	}
}

// rowMark is the bracketed remark of a row, if any.
func rowMark(r Row) string {
	if r.Dir != nil {
		return dirMark(r.Dir)
	}

	switch {
	case r.File.Flags&fileUnread != 0:
		return i18n.T("diskusage.mark_no_access")
	case r.File.Flags&fileShared != 0:
		return i18n.T("diskusage.mark_hard_link")
	case r.File.Kind() == kindLink:
		return i18n.T("diskusage.mark_link")
	default:
		return ""
	}
}

func dirMark(d *Dir) string {
	switch {
	case d.Flags&flagDenied != 0:
		return i18n.T("diskusage.mark_no_access")
	case d.Flags&flagMount != 0:
		return i18n.T("diskusage.mark_other_volume")
	case d.Flags&flagAlias != 0:
		return i18n.T("diskusage.mark_counted_at", "path", d.Note())
	case d.Flags&flagHoldsMount != 0:
		return i18n.T("diskusage.mark_volume_inside")
	case d.Unread > 0:
		return i18n.T("diskusage.mark_partly")
	default:
		return ""
	}
}

// percent is the share of a size in a total.
func percent(size, total int64) string {
	if total <= 0 {
		return ""
	}

	return fmt.Sprintf("%.1f%%", float64(size)*100/float64(total))
}

// entry builds the JSON of a folder down to depth levels below it.
//
//nolint:dupl,nolintlint // walk_legacy_darwin_test.go keeps it as it was (macOS only), to compare
func entry(path string, d *Dir, depth int) entryJSON {
	out := entryJSON{
		Name: filepath.Base(path), Path: path, Type: "dir", Size: d.Size, Items: d.Items,
		Access: access(d), Note: dirNote(d),
	}

	if depth <= 0 || d.Flags&(flagMount|flagAlias) != 0 {
		return out
	}

	for _, r := range rows(d, bySize) {
		child := filepath.Join(path, r.Name)

		if r.Dir != nil {
			out.Children = append(out.Children, entry(child, r.Dir, depth-1))

			continue
		}

		f := entryJSON{Name: r.Name, Path: child, Type: fileType(r.File), Size: r.Size, Items: 1, Access: "full"}

		switch {
		case r.File.Flags&fileUnread != 0:
			f.Access, f.Size, f.Note = "none", 0, "could not be examined"
		case r.File.Flags&fileShared != 0:
			f.Note = "hard link: its data is counted at another name"
		}

		out.Children = append(out.Children, f)
	}

	return out
}

func access(d *Dir) string {
	switch {
	case d.Flags&flagDenied != 0 && len(d.Dirs)+len(d.Files) == 0:
		return "none"
	case d.Unread > 0:
		return "partial"
	default:
		return "full"
	}
}

func dirNote(d *Dir) string {
	switch {
	case d.Flags&flagMount != 0:
		return "another filesystem is mounted here; not entered"
	case d.Flags&flagAlias != 0:
		return "the same folder as " + d.Note() + ", counted there"
	case d.Flags&flagHoldsMount != 0:
		return "another volume is mounted inside; it is not counted"
	case d.Flags&flagDenied != 0 && d.Note() != "":
		return "could not be read: " + d.Note()
	case d.Flags&flagDenied != 0:
		return strings.TrimSpace("could not be read. " + core.FullDiskAccessHint)
	default:
		return ""
	}
}

func fileType(f *File) string {
	switch f.Kind() {
	case kindLink:
		return "symlink"
	case kindOther:
		return "other"
	default:
		return "file"
	}
}
