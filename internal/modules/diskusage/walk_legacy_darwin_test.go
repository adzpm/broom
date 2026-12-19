package diskusage

// The walk of broom 0.2.0 and of main before the bulk listing, with
// what it built and reported, kept as it was on main (e0ef0483): its
// walker, its records of the tree (legacyDir, legacyFile), the helpers
// that fill them from a Stat_t, and the code that writes them into the
// JSON and text reports. Only the names differ (legacy...), and the
// number of goroutines is a parameter. The equivalence test
// (equivalence_darwin_test.go) compares this, which shares nothing with
// the new walk but constants, the JSON's types and the formatting of
// figures (sizeText, percent, padLeft, unchanged), with the new one.

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/i18n"
)

// legacyResult is a finished scan of the walk as it was.
type legacyResult struct {
	Root     *legacyDir
	Path     string
	Took     time.Duration
	Finished time.Time

	legacyLinks *legacyLinks
	dev         devices
	aliases     map[string]string
	others      int
}

// legacyOthers is the size of the semaphore: -1 as it was,
// runtime.NumCPU()*workersPerCPU; 0 one goroutine.
func legacyOthers(others int) int {
	if others < 0 {
		return runtime.NumCPU() * workersPerCPU
	}

	return others
}

// legacyReport writes the tree of a scan as the report did: the JSON's
// tree and the text, down to depth.
func legacyReport(t *testing.T, res *legacyResult, depth int) (string, string) {
	t.Helper()

	var j, txt strings.Builder

	enc := json.NewEncoder(&j)
	enc.SetIndent("", "  ")
	require.NoError(t, enc.Encode(legacyEntry(res.Path, res.Root, depth)))

	legacyText(&txt, res.Root, res.Root.Size, depth, "")

	return j.String(), txt.String()
}

// links remembers the hard-linked files already counted, and which
// folder counted each, so that a folder scanned again can give its
// share back first. It is safe for concurrent use.
type legacyLinks struct {
	mu   sync.Mutex
	seen map[fileKey]*legacyDir
}

func newLegacyLinks() *legacyLinks { return &legacyLinks{seen: make(map[fileKey]*legacyDir)} }

// claim reports whether the file was not counted before, and records
// d as the folder that counts it.
func (l *legacyLinks) claim(key fileKey, d *legacyDir) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, dup := l.seen[key]; dup {
		return false
	}

	l.seen[key] = d

	return true
}

// walker lists folders concurrently.
type legacyWalker struct {
	ctx         context.Context //nolint:containedctx // one walk, one context
	dev         devices
	legacyLinks *legacyLinks
	aliases     map[string]string
	sem         chan struct{}
	wg          sync.WaitGroup
	progress    *Progress
	counter     atomic.Int64
}

// Scan measures the tree at path. It changes nothing on disk, never
// follows a symbolic link and never enters another filesystem; on
// macOS, when path is the root of the system, the data volume counts
// as the same one, as it is in Finder. Unreadable folders are marked,
// never fatal. progress may be nil.
//
//nolint:unparam // the signature of Scan as it was
func legacyScan(ctx context.Context, path string, progress *Progress, now func() time.Time,
	others int,
) (*legacyResult, error) {
	path = filepath.Clean(path)

	var st unix.Stat_t

	err := unix.Lstat(path, &st)
	if err != nil {
		return nil, err
	}

	if !legacyIsDir(&st) {
		return nil, fmt.Errorf("%s: %w", path, ErrNotAFolder)
	}

	res := &legacyResult{
		others:      others,
		Root:        legacyDirOf(path, nil, &st),
		Path:        path,
		legacyLinks: newLegacyLinks(),
		dev:         devices{legacyDevOf(&st)},
	}

	res.aliases = legacyFirmlinks(path)
	if len(res.aliases) > 0 {
		var data unix.Stat_t
		if unix.Lstat(filepath.Join(path, dataVolume), &data) == nil {
			res.dev = append(res.dev, legacyDevOf(&data))
		}
	}

	start := now()

	err = res.walk(ctx, res.Root, path, progress)
	if err != nil {
		return nil, err
	}

	res.Finished = now()
	res.Took = res.Finished.Sub(start)

	return res, nil
}

// walk measures the folder d at path, the folder itself included,
// and adds it up.
func (r *legacyResult) walk(ctx context.Context, d *legacyDir, path string, progress *Progress) error {
	if progress == nil {
		progress = &Progress{}
	}

	w := &legacyWalker{
		ctx:         ctx,
		dev:         r.dev,
		legacyLinks: r.legacyLinks,
		aliases:     r.aliases,
		sem:         make(chan struct{}, legacyOthers(r.others)),
		progress:    progress,
	}

	var st unix.Stat_t

	err := unix.Lstat(path, &st)
	if err != nil {
		return err
	}

	d.own, d.ownItems = legacyAllocated(&st), 1

	progress.entries.Add(1)
	progress.bytes.Add(d.own)

	w.dir(d, path, -1)
	w.wg.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}

	d.total()

	return nil
}

// counted is what a file adds to its folder.
func legacyCounted(f *legacyFile) int64 {
	if f.Flags&fileShared != 0 {
		return 0
	}

	return f.Size
}

// fileOf builds the entry name that is not a folder, as st describes it.
func legacyFileOf(name string, st *unix.Stat_t) legacyFile {
	f := legacyFile{
		Name: name, Size: legacyAllocated(st), Ino: st.Ino, Born: legacyBornAt(st), Type: legacyTypeOf(st),
		Kind: legacyKindOf(st),
	}

	if f.Type == 0 {
		f.Modified, f.Length = st.Mtim.Nano(), st.Size
	}

	return f
}

// dirOf builds the folder name in parent, as st describes it.
func legacyDirOf(name string, parent *legacyDir, st *unix.Stat_t) *legacyDir {
	return &legacyDir{
		Name: name, Parent: parent,
		Dev: legacyDevOf(st), Ino: st.Ino, Born: legacyBornAt(st), Modified: st.Mtim.Nano(),
	}
}

// dir lists one folder and hands its subfolders to other workers when
// some are free, or walks them itself. A folder walked by the same
// worker is opened relative to its parent (at, an open descriptor),
// which spares the system resolving the whole path again; one handed
// over is opened by path (at is -1).
func (w *legacyWalker) dir(d *legacyDir, path string, at int) {
	if w.ctx.Err() != nil {
		return
	}

	if w.counter.Add(1)%64 == 1 {
		w.progress.current.Store(&path)
	}

	var (
		fd  int
		err error
	)

	if at >= 0 {
		fd, err = unix.Openat(at, d.Name, dirFlags, 0)
	} else {
		fd, err = unix.Open(path, dirFlags, 0)
	}

	if err != nil {
		w.unreadable(d, err)

		return
	}

	f := os.NewFile(uintptr(fd), path)

	defer func() { _ = f.Close() }()

	names, err := f.Readdirnames(-1)
	if err != nil {
		w.unreadable(d, err)
	}

	w.entries(d, fd, path, names)

	for _, c := range d.Dirs {
		if c.Flags&(flagMount|flagAlias) != 0 {
			continue
		}

		child := path + "/" + c.Name
		if path == "/" {
			child = "/" + c.Name
		}

		select {
		case w.sem <- struct{}{}:
			w.wg.Go(func() {
				defer func() { <-w.sem }()

				w.dir(c, child, -1)
			})
		default:
			w.dir(c, child, fd)
		}
	}
}

// unreadable marks a folder that could not be listed, in full or in
// part: its size is unknown, not zero. A refusal of access (file
// permissions, or macOS privacy protection) is what Full Disk Access
// cures; anything else is noted as it is.
func (w *legacyWalker) unreadable(d *legacyDir, err error) {
	d.Flags |= flagDenied

	if !fsscan.Denied(err) {
		d.Note = err.Error()
	}
}

// entries examines the names of one folder.
func (w *legacyWalker) entries(d *legacyDir, fd int, path string, names []string) {
	// own is what the files add to this folder; seen also counts the
	// entries of the subfolders, which add to theirs.
	var own, seen, items int64

	d.Files = make([]legacyFile, 0, len(names))

	for _, name := range names {
		var st unix.Stat_t

		err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
		if err != nil {
			if !errors.Is(err, unix.ENOENT) {
				d.Files = append(d.Files, legacyFile{Name: name, Flags: fileUnread})
				d.Unread++
			}

			continue
		}

		items++

		if legacyIsDir(&st) {
			child := legacyDirOf(name, d, &st)

			switch note, alias := w.aliases[filepath.Join(path, name)]; {
			case !w.dev.allow(legacyDevOf(&st)):
				child.Flags |= flagMount
			case alias:
				child.Flags |= flagAlias
				child.Note = note
			}

			// The folder's own entry counts here; what is inside it,
			// where it is walked.
			if child.Flags&(flagMount|flagAlias) == 0 {
				child.own, child.ownItems = legacyAllocated(&st), 1
				items--
				seen += child.own
			}

			d.Dirs = append(d.Dirs, child)

			continue
		}

		file := legacyFileOf(name, &st)
		if legacyLinksOf(&st) > 1 && !w.legacyLinks.claim(fileKey{legacyDevOf(&st), st.Ino}, d) {
			file.Flags |= fileShared
		}

		own += legacyCounted(&file)
		d.Files = append(d.Files, file)
	}

	d.own += own
	d.ownItems += items

	w.progress.entries.Add(int64(len(names)))
	w.progress.bytes.Add(own + seen)
}

// firmlinks returns, for a scan of the root of a macOS system, the
// folders of the data volume that also appear at the root through a
// firmlink, each with the place it is counted. Elsewhere it returns
// nothing. The list is read from /usr/share/firmlinks.
func legacyFirmlinks(root string) map[string]string {
	f, err := os.Open(filepath.Join(root, "usr", "share", "firmlinks"))
	if err != nil {
		return nil
	}

	defer func() { _ = f.Close() }()

	out := make(map[string]string)
	lines := bufio.NewScanner(f)

	for lines.Scan() {
		shown, target, ok := strings.Cut(lines.Text(), "\t")
		if !ok || !filepath.IsAbs(shown) || target == "" {
			continue
		}

		out[filepath.Join(root, dataVolume, target)] = filepath.Join(root, shown)
	}

	return out
}

// Dir is a folder of the measured tree. Sizes are allocated bytes,
// hard links counted once across the whole scan.
type legacyDir struct {
	Name   string
	Parent *legacyDir
	Dirs   []*legacyDir
	Files  []legacyFile
	// Size is what the folder and everything below it occupy.
	Size int64
	// Items counts the entries below, the folder itself included.
	Items int64
	// Unread counts the folders and entries at or below that could not
	// be read. When it is not zero, Size is a lower bound.
	Unread int64
	// Dev, Ino, Born and Modified identify the folder as the scan saw
	// it: the stamp the engine checks before it acts.
	Dev      uint64
	Ino      uint64
	Born     int64
	Modified int64
	Flags    uint8
	// Note says where an alias is counted.
	Note string

	// own is what the folder itself and its files occupy, before the
	// subfolders are added up.
	own      int64
	ownItems int64
}

// File is an entry that is not a folder: a file, a symbolic link, a
// socket. Symbolic links are never followed: their own size counts.
type legacyFile struct {
	Name string
	Size int64
	Ino  uint64
	// Born and Type complete the identity of the file, with the device
	// of its folder.
	Born int64
	Type fs.FileMode
	// Modified and Length complete the stamp of a regular file: a file
	// written to in place keeps its identity, not these.
	Modified int64
	Length   int64
	Kind     uint8
	Flags    uint8
}

// total adds up the folder after its subfolders were measured, and
// returns its size, items and unread count.
func (d *legacyDir) total() {
	d.Size, d.Items = d.own, d.ownItems

	if d.Flags&flagDenied != 0 {
		d.Unread = max(d.Unread, 1)
	}

	for _, c := range d.Dirs {
		c.total()

		if c.Flags&(flagMount|flagHoldsMount) != 0 {
			d.Flags |= flagHoldsMount
		}

		d.Size += c.Size
		d.Items += c.Items
		d.Unread += c.Unread
	}
}

// Row is one line of a folder listing: a subfolder or a file.
type legacyRow struct {
	Name       string
	Size       int64
	Items      int64
	legacyDir  *legacyDir  // nil for a file
	legacyFile *legacyFile // nil for a folder
}

// rows lists the content of d in the given order.
func legacyRows(d *legacyDir, o order) []legacyRow {
	out := make([]legacyRow, 0, len(d.Dirs)+len(d.Files))

	for _, c := range d.Dirs {
		out = append(out, legacyRow{Name: c.Name, Size: c.Size, Items: c.Items, legacyDir: c})
	}

	for i := range d.Files {
		f := &d.Files[i]
		out = append(out, legacyRow{Name: f.Name, Size: f.Size, Items: 1, legacyFile: f})
	}

	byNameCmp := func(a, b legacyRow) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name))
	}

	slices.SortStableFunc(out, func(a, b legacyRow) int {
		switch o {
		case byName:
			return byNameCmp(a, b)
		case byCount:
			return cmp.Or(cmp.Compare(b.Items, a.Items), cmp.Compare(b.Size, a.Size), byNameCmp(a, b))
		case bySize, orders:
		}

		return cmp.Or(cmp.Compare(b.Size, a.Size), byNameCmp(a, b))
	})

	return out
}

func legacyDevOf(st *unix.Stat_t) uint64 {
	return uint64(st.Dev) //nolint:unconvert,gosec,nolintlint // int32 on Darwin, uint64 on Linux
}

func legacyModeOf(st *unix.Stat_t) uint32 {
	return uint32(st.Mode) //nolint:unconvert,nolintlint // uint16 on Darwin, uint32 on Linux
}

func legacyLinksOf(st *unix.Stat_t) uint64 {
	return uint64(st.Nlink) //nolint:unconvert,nolintlint // uint16 on Darwin, uint64 or uint32 on Linux
}

func legacyIsDir(st *unix.Stat_t) bool {
	return legacyModeOf(st)&unix.S_IFMT == unix.S_IFDIR
}

func legacyKindOf(st *unix.Stat_t) uint8 {
	switch legacyModeOf(st) & unix.S_IFMT {
	case unix.S_IFREG:
		return kindFile
	case unix.S_IFLNK:
		return kindLink
	default:
		return kindOther
	}
}

func legacyAllocated(st *unix.Stat_t) int64 {
	return st.Blocks * blockSize
}

// typeOf maps the system file type onto the fs.FileMode type bits of
// core.Stamp, as the engine does.
func legacyTypeOf(st *unix.Stat_t) fs.FileMode {
	switch legacyModeOf(st) & unix.S_IFMT {
	case unix.S_IFDIR:
		return fs.ModeDir
	case unix.S_IFLNK:
		return fs.ModeSymlink
	case unix.S_IFREG:
		return 0
	case unix.S_IFIFO:
		return fs.ModeNamedPipe
	case unix.S_IFSOCK:
		return fs.ModeSocket
	case unix.S_IFCHR:
		return fs.ModeDevice | fs.ModeCharDevice
	case unix.S_IFBLK:
		return fs.ModeDevice
	default:
		return fs.ModeIrregular
	}
}

// bornAt is the creation time of an entry in nanoseconds, as the
// engine's stamp has it.
func legacyBornAt(st *unix.Stat_t) int64 {
	return st.Btim.Nano()
}

func legacyText(out io.Writer, d *legacyDir, total int64, depth int, indent string) {
	if depth <= 0 {
		return
	}

	for _, r := range legacyRows(d, bySize) {
		size, mark := legacyRowSize(r), legacyRowMark(r)
		if mark != "" {
			mark = "  [" + core.OneLine(mark) + "]"
		}

		name := core.Visible(r.Name)
		if r.legacyDir != nil {
			name += "/"
		}

		fmt.Fprintf(out, "%s%s  %s  %s%s\n", indent, padLeft(size, reportSizeColumn),
			padLeft(percent(r.Size, total), reportPercentColumn), name, mark)

		if r.legacyDir != nil && r.legacyDir.Flags&(flagMount|flagAlias|flagDenied) == 0 {
			legacyText(out, r.legacyDir, total, depth-1, indent+"    ")
		}
	}
}

// rowSize is the size column of a row.
func legacyRowSize(r legacyRow) string {
	switch {
	case r.legacyDir != nil && r.legacyDir.Flags&flagDenied != 0 && len(r.legacyDir.Dirs)+len(r.legacyDir.Files) == 0:
		return i18n.T("diskusage.unknown_size")
	case r.legacyDir != nil && r.legacyDir.Flags&(flagMount|flagAlias) != 0:
		return notCounted
	case r.legacyFile != nil && r.legacyFile.Flags&fileUnread != 0:
		return i18n.T("diskusage.unknown_size")
	case r.legacyDir != nil:
		return sizeText(r.Size, r.legacyDir.Unread > 0)
	default:
		return i18n.Bytes(r.Size)
	}
}

// rowMark is the bracketed remark of a row, if any.
func legacyRowMark(r legacyRow) string {
	if r.legacyDir != nil {
		return legacyDirMark(r.legacyDir)
	}

	switch {
	case r.legacyFile.Flags&fileUnread != 0:
		return i18n.T("diskusage.mark_no_access")
	case r.legacyFile.Flags&fileShared != 0:
		return i18n.T("diskusage.mark_hard_link")
	case r.legacyFile.Kind == kindLink:
		return i18n.T("diskusage.mark_link")
	default:
		return ""
	}
}

func legacyDirMark(d *legacyDir) string {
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

// entry builds the JSON of a folder down to depth levels below it.
//
//nolint:dupl // the report as it was, kept to compare the new one with
func legacyEntry(path string, d *legacyDir, depth int) entryJSON {
	out := entryJSON{
		Name: filepath.Base(path), Path: path, Type: "dir", Size: d.Size, Items: d.Items,
		Access: legacyAccess(d), Note: legacyDirNote(d),
	}

	if depth <= 0 || d.Flags&(flagMount|flagAlias) != 0 {
		return out
	}

	for _, r := range legacyRows(d, bySize) {
		child := filepath.Join(path, r.Name)

		if r.legacyDir != nil {
			out.Children = append(out.Children, legacyEntry(child, r.legacyDir, depth-1))

			continue
		}

		f := entryJSON{Name: r.Name, Path: child, Type: legacyFileType(r.legacyFile), Size: r.Size, Items: 1, Access: "full"}

		switch {
		case r.legacyFile.Flags&fileUnread != 0:
			f.Access, f.Size, f.Note = "none", 0, "could not be examined"
		case r.legacyFile.Flags&fileShared != 0:
			f.Note = "hard link: its data is counted at another name"
		}

		out.Children = append(out.Children, f)
	}

	return out
}

func legacyAccess(d *legacyDir) string {
	switch {
	case d.Flags&flagDenied != 0 && len(d.Dirs)+len(d.Files) == 0:
		return "none"
	case d.Unread > 0:
		return "partial"
	default:
		return "full"
	}
}

func legacyDirNote(d *legacyDir) string {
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

func legacyFileType(f *legacyFile) string {
	switch f.Kind {
	case kindLink:
		return "symlink"
	case kindOther:
		return "other"
	default:
		return "file"
	}
}
