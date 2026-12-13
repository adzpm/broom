package diskusage

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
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

type volumeJSON struct {
	Capacity  int64  `json:"capacity"`
	Free      int64  `json:"free"`
	Available int64  `json:"available"`
	Used      int64  `json:"used"`
	Type      string `json:"type,omitempty"`
	Note      string `json:"note,omitempty"`
}

type reportJSON struct {
	Root      string      `json:"root"`
	Depth     int         `json:"depth"`
	ScannedMS int64       `json:"scanned_ms"`
	SizeNote  string      `json:"size_note"`
	Volume    *volumeJSON `json:"volume,omitempty"`
	Tree      entryJSON   `json:"tree"`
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

	res, err := Scan(ctx, path, nil, e.Now)
	if err != nil {
		return err
	}

	depth := max(opts.Depth, 0)
	vol, volErr := VolumeOf(path)

	if opts.JSON {
		return reportJSONTo(out, res, depth, vol, volErr)
	}

	// What a person reads: a name with a line feed or an escape sequence
	// in it is printed quoted, and nothing else gets through either.
	out = core.TextWriter(out)

	fmt.Fprintln(out, i18n.T("diskusage.report_head", "path", core.Visible(e.Tilde(res.Path)),
		"size", sizeText(res.Root.Size, res.Root.Unread > 0), "items", items(res.Root.Items), "time", seconds(res.Took)))

	if volErr == nil {
		fmt.Fprintln(out, volumeLine(vol))

		if vol.APFS() {
			fmt.Fprintln(out, i18n.Text(apfsNote))
		}
	}

	fmt.Fprintln(out)
	text(out, res.Root, res.Root.Size, depth, "")

	if res.Root.Unread > 0 {
		fmt.Fprintln(out, "\n"+i18n.N("diskusage.report_unread", res.Root.Unread, "hint", i18n.Text(core.FullDiskAccessHint)))
	}

	return nil
}

func reportJSONTo(out io.Writer, res *Result, depth int, vol Volume, volErr error) error {
	report := reportJSON{
		Root: res.Path, Depth: depth, ScannedMS: res.Took.Milliseconds(), SizeNote: sizeNote,
		Tree: entry(res.Path, res.Root, depth),
	}

	if volErr == nil {
		report.Volume = &volumeJSON{
			Capacity: vol.Capacity, Free: vol.Free, Available: vol.Available, Used: vol.Used(), Type: vol.Type,
		}

		if vol.APFS() {
			report.Volume.Note = apfsNote
		}
	}

	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")

	return enc.Encode(report)
}

// volumeLine sums up a volume in one line.
func volumeLine(v Volume) string {
	line := i18n.T("diskusage.volume", "capacity", i18n.Bytes(v.Capacity), "used", i18n.Bytes(v.Used()),
		"available", i18n.Bytes(v.Available))
	if v.Type != "" {
		line += " (" + v.Type + ")"
	}

	return line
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
	case r.File.Kind == kindLink:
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
		return i18n.T("diskusage.mark_counted_at", "path", d.Note)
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
		return "the same folder as " + d.Note + ", counted there"
	case d.Flags&flagHoldsMount != 0:
		return "another volume is mounted inside; it is not counted"
	case d.Flags&flagDenied != 0 && d.Note != "":
		return "could not be read: " + d.Note
	case d.Flags&flagDenied != 0:
		return strings.TrimSpace("could not be read. " + core.FullDiskAccessHint)
	default:
		return ""
	}
}

func fileType(f *File) string {
	switch f.Kind {
	case kindLink:
		return "symlink"
	case kindOther:
		return "other"
	default:
		return "file"
	}
}
