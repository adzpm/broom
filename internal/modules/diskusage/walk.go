package diskusage

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/fsscan"
)

// ErrNotAFolder is returned for a scan root that is not a folder, or
// is a symbolic link (links are never followed).
var ErrNotAFolder = errors.New("not a folder")

// dirFlags open a folder for listing without following a symbolic link.
const dirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

// blockSize is the unit of Stat_t.Blocks on every Unix.
const blockSize = 512

// workersPerCPU is how many folders are listed at once per processor:
// listing waits on the filesystem more than on the processor.
const workersPerCPU = 2

// Progress is what a running scan has seen so far. It is safe to read
// while the scan runs.
type Progress struct {
	entries atomic.Int64
	bytes   atomic.Int64
	current atomic.Pointer[string]
}

// Entries is the number of entries examined so far.
func (p *Progress) Entries() int64 { return p.entries.Load() }

// Bytes is the allocated size counted so far.
func (p *Progress) Bytes() int64 { return p.bytes.Load() }

// Current is a folder the scan is in.
func (p *Progress) Current() string {
	if s := p.current.Load(); s != nil {
		return *s
	}

	return ""
}

// Result is a finished scan.
type Result struct {
	// Root is the measured folder; Root.Name is its absolute path.
	Root *Dir
	// Path is the absolute path of the root.
	Path string
	// Took is how long the scan ran.
	Took time.Duration
	// Finished is when it ended.
	Finished time.Time

	links   *links
	dev     devices
	aliases map[string]string
	opts    walkOptions
	// bulk: the folders of the scan are listed in bulk.
	bulk bool
	// described and examined count the entries a bulk listing gave as
	// they are, and those examined on their own with fstatat.
	described, examined atomic.Int64
}

// walkOptions are how a scan lists folders. Only tests change them:
// to list each folder by name, as on a filesystem that cannot list in
// bulk, and to walk with one worker, in the order of the listings.
type walkOptions struct {
	// byName lists every folder by name and examines each entry on its
	// own, never in bulk.
	byName bool
	// workers is how many folders are listed at once; 0 is the default,
	// 1 walks depth first in one goroutine.
	workers int
	// read lists a folder in bulk; nil is readBulk.
	read bulkReader
}

// bulkReader lists an open folder in bulk, as readBulk does.
type bulkReader func(fd int, buf []byte, each func(name []byte, st *unix.Stat_t, full bool)) error

// links remembers the hard-linked files already counted, and which
// folder counted each, so that a folder scanned again can give its
// share back first. It is safe for concurrent use.
type links struct {
	mu   sync.Mutex
	seen map[fileKey]*Dir
}

type fileKey struct{ dev, ino uint64 }

func newLinks() *links { return &links{seen: make(map[fileKey]*Dir)} }

// claim reports whether the file was not counted before, and records
// d as the folder that counts it.
func (l *links) claim(key fileKey, d *Dir) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, dup := l.seen[key]; dup {
		return false
	}

	l.seen[key] = d

	return true
}

// release forgets the files counted inside d.
func (l *links) release(d *Dir) {
	l.mu.Lock()
	defer l.mu.Unlock()

	for key, owner := range l.seen {
		if d.Contains(owner) {
			delete(l.seen, key)
		}
	}
}

// devices are the filesystems a scan may walk on.
type devices []uint64

func (d devices) allow(dev uint64) bool { return slices.Contains(d, dev) }

// walker lists folders concurrently.
type walker struct {
	ctx      context.Context //nolint:containedctx // one walk, one context
	dev      devices
	links    *links
	aliases  map[string]string
	sem      chan struct{}
	wg       sync.WaitGroup
	progress *Progress
	counter  atomic.Int64
	bulk     bool
	read     bulkReader
	listers  sync.Pool
	counts   *Result
}

// lister is what one goroutine of the walk reuses from folder to
// folder: the buffer of a bulk listing, the entries of the folder it
// reads, and their names.
type lister struct {
	buf   []byte
	recs  []bulkEntry
	names []byte
	files []File
	dirs  []*Dir
}

// bulkEntry is an entry of a listing: its name, at names[start:end]
// of the lister, and, from a bulk listing, its attributes; full is
// false when it is to be examined on its own.
type bulkEntry struct {
	st         entryStat
	start, end int32
	full       bool
}

// Scan measures the tree at path. It changes nothing on disk, never
// follows a symbolic link and never enters another filesystem; on
// macOS, when path is the root of the system, the data volume counts
// as the same one, as it is in Finder. Unreadable folders are marked,
// never fatal. progress may be nil.
func Scan(ctx context.Context, path string, progress *Progress, now func() time.Time) (*Result, error) {
	return scanWith(ctx, path, progress, now, walkOptions{})
}

func scanWith(ctx context.Context, path string, progress *Progress, now func() time.Time,
	opts walkOptions,
) (*Result, error) {
	path = filepath.Clean(path)

	var st unix.Stat_t

	err := unix.Lstat(path, &st)
	if err != nil {
		return nil, err
	}

	if !isDir(&st) {
		return nil, fmt.Errorf("%s: %w", path, ErrNotAFolder)
	}

	res := &Result{
		Root:  dirOf(path, nil, &st),
		Path:  path,
		links: newLinks(),
		dev:   devices{devOf(&st)},
		opts:  opts,
	}

	res.aliases = firmlinks(path)
	if len(res.aliases) > 0 {
		var data unix.Stat_t
		if unix.Lstat(filepath.Join(path, dataVolume), &data) == nil {
			res.dev = append(res.dev, devOf(&data))
		}
	}

	// The walk stays on the filesystem of path (and, at the root of a
	// macOS system, its data volume, of the same kind): one kind for
	// every folder it lists.
	res.bulk = !opts.byName && listsInBulk(path)

	start := now()

	err = res.walk(ctx, res.Root, path, progress)
	if err != nil {
		return nil, err
	}

	res.Finished = now()
	res.Took = res.Finished.Sub(start)

	return res, nil
}

// Measure measures the folder d of the tree again, into a new folder
// that Replace then puts in its place. The tree itself is not changed,
// so it can be read meanwhile.
func (r *Result) Measure(ctx context.Context, d *Dir, progress *Progress, now func() time.Time) (*Dir, error) {
	path := d.Path(r.Path)

	var st unix.Stat_t

	err := unix.Lstat(path, &st)
	if err != nil {
		return nil, err
	}

	if !isDir(&st) {
		return nil, fmt.Errorf("%s: %w", path, ErrNotAFolder)
	}

	fresh := dirOf(d.Name, d.Parent, &st)

	// The hard links this folder counted are free to be counted again.
	r.links.release(d)

	start := now()

	err = r.walk(ctx, fresh, path, progress)
	if err != nil {
		return nil, err
	}

	extra := fresh.more()
	extra.measured = now()
	extra.took = extra.measured.Sub(start)

	return fresh, nil
}

// Replace puts a folder measured again in place of the old one and
// corrects the folders above.
func (r *Result) Replace(old, fresh *Dir) {
	r.replace(old, fresh)
}

// MeasuredAt is when the entries of d were measured: when the scan
// ended, or when d or a folder above it was measured again.
func (r *Result) MeasuredAt(d *Dir) time.Time {
	for n := d; n != nil; n = n.Parent {
		if at, _ := n.measuredAgain(); !at.IsZero() {
			return at
		}
	}

	return r.Finished
}

// Forget takes an entry that left the disk out of the tree.
func (r *Result) Forget(parent *Dir, row Row) {
	if row.Dir != nil {
		r.links.release(row.Dir)
	}

	detach(parent, row)
}

// detach takes an entry out of its folder and corrects the folders above.
func detach(parent *Dir, row Row) {
	switch {
	case row.Dir != nil:
		parent.Dirs = deleteFirst(parent.Dirs, row.Dir)
		parent.adjust(-row.Dir.Size, -row.Dir.Items, -row.Dir.Unread)
	case row.File != nil:
		size, unread := counted(row.File), int64(0)
		if row.File.Flags&fileUnread != 0 {
			unread = 1
		}

		for i := range parent.Files {
			if &parent.Files[i] == row.File {
				parent.Files = append(parent.Files[:i], parent.Files[i+1:]...)

				break
			}
		}

		parent.adjust(-size, -1, -unread)
	}

	parent.mountsChanged()
}

// Moved takes an entry that moved within the disk (into the Trash) out
// of its folder and, when its new place lies inside the measured tree,
// puts it there under its new name: what is in the Trash still takes
// space. It reports whether the new place was found.
func (r *Result) Moved(parent *Dir, row Row, to string) bool {
	dest := r.find(filepath.Dir(to))
	if dest == nil || dest.Flags&(flagMount|flagAlias|flagDenied) != 0 {
		r.Forget(parent, row)

		return false
	}

	// The data stays on the disk, under another name: the hard links
	// it counted stay counted.
	detach(parent, row)

	name := filepath.Base(to)

	switch {
	case row.Dir != nil:
		row.Dir.Name, row.Dir.Parent = name, dest
		dest.Dirs = append(dest.Dirs, row.Dir)
		dest.adjust(row.Dir.Size, row.Dir.Items, row.Dir.Unread)
	case row.File != nil:
		f := *row.File
		dest.addFile(name, f)
		dest.adjust(counted(&f), 1, 0)
	}

	return true
}

// walk measures the folder d at path, the folder itself included,
// and adds it up.
func (r *Result) walk(ctx context.Context, d *Dir, path string, progress *Progress) error {
	if progress == nil {
		progress = &Progress{}
	}

	// The semaphore holds the workers besides the one that starts.
	others := runtime.NumCPU() * workersPerCPU
	if r.opts.workers > 0 {
		others = r.opts.workers - 1
	}

	w := &walker{
		ctx:      ctx,
		dev:      r.dev,
		links:    r.links,
		aliases:  r.aliases,
		sem:      make(chan struct{}, others),
		progress: progress,
		bulk:     r.bulk,
		read:     r.opts.read,
		counts:   r,
	}

	if w.read == nil {
		w.read = readBulk
	}

	w.listers.New = func() any { return &lister{} }

	var st unix.Stat_t

	err := unix.Lstat(path, &st)
	if err != nil {
		return err
	}

	// Until it is added up, a folder holds what it occupies itself.
	d.Size, d.Items = allocated(&st), 1

	progress.entries.Add(1)
	progress.bytes.Add(d.Size)

	defer lessHeadroom()()

	l := w.lister()
	w.dir(d, path, -1, l)
	w.listers.Put(l)
	w.wg.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}

	d.total()

	return nil
}

// walkGCPercent is the garbage collector's target while a walk runs,
// GOGC: how much the heap may grow past what was live after the last
// collection before the next. A walk makes little garbage and much that
// stays, so at the default of 100 the heap is near twice the tree at its
// peak; at this, a fifth more, for some more work of the collector,
// which does not look into the files of the tree (File holds no
// pointer).
const walkGCPercent = 20

var (
	gcMu     sync.Mutex
	gcWalks  int
	gcBefore int
)

// lessHeadroom sets the collector's target to walkGCPercent while one
// walk or more run, and returns what puts it back. A lower target set
// by the user (GOGC) is kept, and so is GOGC=off.
func lessHeadroom() func() {
	gcMu.Lock()
	defer gcMu.Unlock()

	if gcWalks == 0 {
		gcBefore = debug.SetGCPercent(walkGCPercent)
		if gcBefore < walkGCPercent { // lower already, or off
			debug.SetGCPercent(gcBefore)
		}
	}

	gcWalks++

	return func() {
		gcMu.Lock()
		defer gcMu.Unlock()

		gcWalks--
		if gcWalks == 0 {
			debug.SetGCPercent(gcBefore)
		}
	}
}

// replace puts fresh where old was and corrects the folders above.
func (r *Result) replace(old, fresh *Dir) {
	parent := old.Parent
	if parent == nil {
		r.Root = fresh
		r.Finished, r.Took = fresh.measuredAgain()

		return
	}

	for i, c := range parent.Dirs {
		if c == old {
			parent.Dirs[i] = fresh
		}
	}

	parent.adjust(fresh.Size-old.Size, fresh.Items-old.Items, fresh.Unread-old.Unread)
	parent.mountsChanged()
}

// find returns the folder of the tree at path, or nil.
func (r *Result) find(path string) *Dir {
	rel, err := filepath.Rel(r.Path, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return nil
	}

	d := r.Root
	if rel == "." {
		return d
	}

	for name := range strings.SplitSeq(rel, "/") {
		var next *Dir

		for _, c := range d.Dirs {
			if c.Name == name {
				next = c

				break
			}
		}

		if next == nil {
			return nil
		}

		d = next
	}

	return d
}

func deleteFirst(dirs []*Dir, d *Dir) []*Dir {
	for i, c := range dirs {
		if c == d {
			return append(dirs[:i], dirs[i+1:]...)
		}
	}

	return dirs
}

// counted is what a file adds to its folder.
func counted(f *File) int64 {
	if f.Flags&fileShared != 0 {
		return 0
	}

	return f.Size
}

// fileOf builds an entry that is not a folder, as st describes it;
// its name is its folder's to keep.
func fileOf(st *unix.Stat_t) File {
	t := typeOf(st)
	f := File{Size: allocated(st), Ino: st.Ino, Born: bornAt(st), typ: typeNumber(t)}

	if t == 0 {
		f.Modified, f.Length = st.Mtim.Nano(), st.Size
	}

	return f
}

// dirOf builds the folder name in parent, as st describes it.
func dirOf(name string, parent *Dir, st *unix.Stat_t) *Dir {
	return &Dir{
		Name: name, Parent: parent,
		Dev: devOf(st), Ino: st.Ino, Born: bornAt(st), Modified: st.Mtim.Nano(),
	}
}

// dir lists one folder and hands its subfolders to other workers when
// some are free, or walks them itself. A folder is opened relative to
// its parent (at, an open descriptor), which spares the system
// resolving the whole path again, and reaches folders whose path is
// longer than the system resolves; only the root, or a folder whose
// parent's descriptor could not be duplicated, is opened by path (at
// is -1). l is the worker's own.
func (w *walker) dir(d *Dir, path string, at int, l *lister) {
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

	defer func() { _ = unix.Close(fd) }()

	w.list(d, fd, path, l)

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
			w.handOver(c, child, fd)
		default:
			w.dir(c, child, fd, l)
		}
	}
}

// handOver walks the folder d, below the folder open as fd, in a
// goroutine of its own, which holds a place of the semaphore. It opens
// d relative to a descriptor of that folder of its own, as this worker
// would.
func (w *walker) handOver(d *Dir, path string, fd int) {
	at, err := unix.Dup(fd)
	if err != nil {
		at = -1
	}

	w.wg.Go(func() {
		defer func() { <-w.sem }()

		if at >= 0 {
			defer func() { _ = unix.Close(at) }()
		}

		l := w.lister()
		w.dir(d, path, at, l)
		w.listers.Put(l)
	})
}

// lister returns a lister for a goroutine of the walk.
func (w *walker) lister() *lister {
	l, _ := w.listers.Get().(*lister)
	if w.bulk && l.buf == nil {
		l.buf = make([]byte, bulkBufSize)
	}

	return l
}

// list examines the entries of the folder d, open as fd: in bulk where
// the filesystem lists that way, otherwise by name. Either way each
// entry is described as Lstat describes it, and counted alike.
func (w *walker) list(d *Dir, fd int, path string, l *lister) {
	l.recs, l.names = l.recs[:0], l.names[:0]

	if w.bulk {
		err := w.read(fd, l.buf, func(name []byte, st *unix.Stat_t, full bool) {
			start := len(l.names)
			l.names = append(l.names, name...)

			rec := bulkEntry{start: int32(start), end: int32(len(l.names)), full: full} //nolint:gosec // a folder's names
			rec.st.set(st)
			l.recs = append(l.recs, rec)
		})
		if err == nil {
			w.count(d, fd, path, l)

			return
		}

		// The filesystem does not list in bulk, the folder cannot be
		// read so, or the listing failed part-way: what was read is
		// dropped, and the folder listed by name from its first entry,
		// as if the bulk listing had never been tried. A refusal meets
		// it there as well.
		l.recs, l.names = l.recs[:0], l.names[:0]

		_, err = unix.Seek(fd, 0, io.SeekStart)
		if err != nil {
			w.unreadable(d, err)

			return
		}
	}

	w.byName(d, fd, path, l)
	w.count(d, fd, path, l)
}

// byName lists the names of the folder, each entry to be examined on
// its own: where a bulk listing is not supported, or failed.
func (w *walker) byName(d *Dir, fd int, path string, l *lister) {
	// Reading the names takes a descriptor of its own: the folder's
	// stays open for what is opened relative to it.
	dup, err := unix.Dup(fd)
	if err != nil {
		w.unreadable(d, err)

		return
	}

	f := os.NewFile(uintptr(dup), path)

	names, err := f.Readdirnames(-1)

	_ = f.Close()

	if err != nil {
		w.unreadable(d, err)
	}

	for _, name := range names {
		start := len(l.names)
		l.names = append(l.names, name...)
		l.recs = append(l.recs, bulkEntry{start: int32(start), end: int32(len(l.names))}) //nolint:gosec // a folder's names
	}
}

// count counts the entries listed: those a bulk listing described as
// they are, the others examined one by one. The names go into one
// string, kept by the folder for its files; its folders' names are cut
// from it too.
func (w *walker) count(d *Dir, fd int, path string, l *lister) {
	names := string(l.names)

	var (
		t                   tally
		described, examined int64
	)

	l.files, l.dirs = l.files[:0], l.dirs[:0]

	for i := range l.recs {
		rec := &l.recs[i]
		start, end := int(rec.start), int(rec.end)

		if rec.full {
			var st unix.Stat_t

			rec.st.stat(&st)
			w.entry(d, path, names, start, end, &st, &t, l)

			described++

			continue
		}

		w.examine(d, fd, path, names, start, end, &t, l)

		examined++
	}

	w.counts.described.Add(described)
	w.counts.examined.Add(examined)

	// Each list as long as it is.
	d.names = names
	d.Files = slices.Clone(l.files)
	d.Dirs = slices.Clone(l.dirs)

	clear(l.dirs)

	d.Size += t.own
	d.Items += t.items

	w.progress.entries.Add(int64(len(l.recs)))
	w.progress.bytes.Add(t.own + t.seen)
}

// unreadable marks a folder that could not be listed, in full or in
// part: its size is unknown, not zero. A refusal of access (file
// permissions, or macOS privacy protection) is what Full Disk Access
// cures; anything else is noted as it is.
func (w *walker) unreadable(d *Dir, err error) {
	d.Flags |= flagDenied

	if !fsscan.Denied(err) {
		d.setNote(err.Error())
	}
}

// tally is what the entries of one folder add up to: own, what the
// files add to the folder; seen, that and the folders' own entries,
// which add to theirs; items, the entries counted in the folder.
type tally struct {
	own, seen, items int64
}

// examine looks at the entry of the folder d named names[start:end],
// the folder open as fd, on its own, and counts it. An entry that is
// gone is passed over; one that cannot be examined is listed as such.
func (w *walker) examine(d *Dir, fd int, path, names string, start, end int, t *tally, l *lister) {
	var st unix.Stat_t

	err := unix.Fstatat(fd, names[start:end], &st, unix.AT_SYMLINK_NOFOLLOW)
	if err != nil {
		if !errors.Is(err, unix.ENOENT) {
			l.files = append(l.files, fileNamed(start, end, File{Flags: fileUnread}))
			d.Unread++
		}

		return
	}

	w.entry(d, path, names, start, end, &st, t, l)
}

// entry counts the entry of the folder d named names[start:end], as st
// describes it.
func (w *walker) entry(d *Dir, path, names string, start, end int, st *unix.Stat_t, t *tally, l *lister) {
	t.items++

	if isDir(st) {
		name := names[start:end]
		child := dirOf(name, d, st)

		switch note, alias := w.aliases[filepath.Join(path, name)]; {
		case !w.dev.allow(devOf(st)):
			child.Flags |= flagMount
		case alias:
			child.Flags |= flagAlias
			child.setNote(note)
		}

		// The folder's own entry counts here; what is inside it,
		// where it is walked.
		if child.Flags&(flagMount|flagAlias) == 0 {
			child.Size, child.Items = allocated(st), 1
			t.items--
			t.seen += child.Size
		}

		l.dirs = append(l.dirs, child)

		return
	}

	file := fileNamed(start, end, fileOf(st))
	if linksOf(st) > 1 && !w.links.claim(fileKey{devOf(st), st.Ino}, d) {
		file.Flags |= fileShared
	}

	t.own += counted(&file)
	l.files = append(l.files, file)
}

// fileNamed is f with its name at names[start:end] of its folder.
func fileNamed(start, end int, f File) File {
	f.name, f.nameLen = uint32(start), uint16(end-start) //nolint:gosec // a folder's names, and a name, are short

	return f
}

// dataVolume is where macOS mounts the volume that holds the user's
// data; firmlinks show its folders at the root of the system.
const dataVolume = "System/Volumes/Data"

// firmlinks returns, for a scan of the root of a macOS system, the
// folders of the data volume that also appear at the root through a
// firmlink, each with the place it is counted. Elsewhere it returns
// nothing. The list is read from /usr/share/firmlinks.
func firmlinks(root string) map[string]string {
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
