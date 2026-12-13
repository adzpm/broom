package diskusage

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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
}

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
}

// Scan measures the tree at path. It changes nothing on disk, never
// follows a symbolic link and never enters another filesystem; on
// macOS, when path is the root of the system, the data volume counts
// as the same one, as it is in Finder. Unreadable folders are marked,
// never fatal. progress may be nil.
func Scan(ctx context.Context, path string, progress *Progress, now func() time.Time) (*Result, error) {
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
	}

	res.aliases = firmlinks(path)
	if len(res.aliases) > 0 {
		var data unix.Stat_t
		if unix.Lstat(filepath.Join(path, dataVolume), &data) == nil {
			res.dev = append(res.dev, devOf(&data))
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

	fresh.measured = now()
	fresh.took = fresh.measured.Sub(start)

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
		if !n.measured.IsZero() {
			return n.measured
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
		f.Name = name
		dest.Files = append(dest.Files, f)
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

	w := &walker{
		ctx:      ctx,
		dev:      r.dev,
		links:    r.links,
		aliases:  r.aliases,
		sem:      make(chan struct{}, runtime.NumCPU()*workersPerCPU),
		progress: progress,
	}

	var st unix.Stat_t

	err := unix.Lstat(path, &st)
	if err != nil {
		return err
	}

	d.own, d.ownItems = allocated(&st), 1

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

// replace puts fresh where old was and corrects the folders above.
func (r *Result) replace(old, fresh *Dir) {
	parent := old.Parent
	if parent == nil {
		r.Root = fresh
		r.Finished, r.Took = fresh.measured, fresh.took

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

// fileOf builds the entry name that is not a folder, as st describes it.
func fileOf(name string, st *unix.Stat_t) File {
	f := File{Name: name, Size: allocated(st), Ino: st.Ino, Born: bornAt(st), Type: typeOf(st), Kind: kindOf(st)}

	if f.Type == 0 {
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
// some are free, or walks them itself. A folder walked by the same
// worker is opened relative to its parent (at, an open descriptor),
// which spares the system resolving the whole path again; one handed
// over is opened by path (at is -1).
func (w *walker) dir(d *Dir, path string, at int) {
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
func (w *walker) unreadable(d *Dir, err error) {
	d.Flags |= flagDenied

	if !fsscan.Denied(err) {
		d.Note = err.Error()
	}
}

// entries examines the names of one folder.
func (w *walker) entries(d *Dir, fd int, path string, names []string) {
	// own is what the files add to this folder; seen also counts the
	// entries of the subfolders, which add to theirs.
	var own, seen, items int64

	d.Files = make([]File, 0, len(names))

	for _, name := range names {
		var st unix.Stat_t

		err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
		if err != nil {
			if !errors.Is(err, unix.ENOENT) {
				d.Files = append(d.Files, File{Name: name, Flags: fileUnread})
				d.Unread++
			}

			continue
		}

		items++

		if isDir(&st) {
			child := dirOf(name, d, &st)

			switch note, alias := w.aliases[filepath.Join(path, name)]; {
			case !w.dev.allow(devOf(&st)):
				child.Flags |= flagMount
			case alias:
				child.Flags |= flagAlias
				child.Note = note
			}

			// The folder's own entry counts here; what is inside it,
			// where it is walked.
			if child.Flags&(flagMount|flagAlias) == 0 {
				child.own, child.ownItems = allocated(&st), 1
				items--
				seen += child.own
			}

			d.Dirs = append(d.Dirs, child)

			continue
		}

		file := fileOf(name, &st)
		if linksOf(&st) > 1 && !w.links.claim(fileKey{devOf(&st), st.Ino}, d) {
			file.Flags |= fileShared
		}

		own += counted(&file)
		d.Files = append(d.Files, file)
	}

	d.own += own
	d.ownItems += items

	w.progress.entries.Add(int64(len(names)))
	w.progress.bytes.Add(own + seen)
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
