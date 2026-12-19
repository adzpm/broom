package diskusage

// The walk of broom 0.2.0 and of main before the bulk listing, kept
// verbatim but for its names (legacy...) and for how it stores what it
// found in the records of the tree, which hold the same values in less
// room now: a folder's own size and entries in Size and Items until
// they are added up, a file's name in its folder's names, a note in
// setNote. So the equivalence test (equivalence_darwin_test.go)
// compares the walk with what it replaced, not with itself.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/fsscan"
)

// legacyWalker lists folders concurrently.
type legacyWalker struct {
	ctx      context.Context //nolint:containedctx // one walk, one context
	dev      devices
	links    *links
	aliases  map[string]string
	sem      chan struct{}
	wg       sync.WaitGroup
	progress *Progress
	counter  atomic.Int64
}

// legacyScan is Scan as it was; others is the size of its semaphore
// (-1: as it was, runtime.NumCPU()*workersPerCPU; 0: one goroutine).
func legacyScan(ctx context.Context, path string, others int) (*Result, error) {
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

	err = res.legacyWalk(ctx, res.Root, path, nil, others)
	if err != nil {
		return nil, err
	}

	res.Finished = time.Unix(0, 0)

	return res, nil
}

// legacyWalk measures the folder d at path, the folder itself included,
// and adds it up.
func (r *Result) legacyWalk(ctx context.Context, d *Dir, path string, progress *Progress, others int) error {
	if progress == nil {
		progress = &Progress{}
	}

	w := &legacyWalker{
		ctx:      ctx,
		dev:      r.dev,
		links:    r.links,
		aliases:  r.aliases,
		sem:      make(chan struct{}, legacyOthers(others)),
		progress: progress,
	}

	var st unix.Stat_t

	err := unix.Lstat(path, &st)
	if err != nil {
		return err
	}

	d.Size, d.Items = allocated(&st), 1

	progress.entries.Add(1)
	progress.bytes.Add(d.Size)

	w.dir(d, path, -1)
	w.wg.Wait()

	if ctx.Err() != nil {
		return ctx.Err()
	}

	d.total()

	return nil
}

// dir lists one folder and hands its subfolders to other workers when
// some are free, or walks them itself. A folder walked by the same
// worker is opened relative to its parent (at, an open descriptor),
// which spares the system resolving the whole path again; one handed
// over is opened by path (at is -1).
func (w *legacyWalker) dir(d *Dir, path string, at int) {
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
func (w *legacyWalker) unreadable(d *Dir, err error) {
	d.Flags |= flagDenied

	if !fsscan.Denied(err) {
		d.setNote(err.Error())
	}
}

// entries examines the names of one folder.
func (w *legacyWalker) entries(d *Dir, fd int, path string, names []string) {
	// own is what the files add to this folder; seen also counts the
	// entries of the subfolders, which add to theirs.
	var own, seen, items int64

	d.Files = make([]File, 0, len(names))

	for _, name := range names {
		var st unix.Stat_t

		err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
		if err != nil {
			if !errors.Is(err, unix.ENOENT) {
				d.addFile(name, File{Flags: fileUnread})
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
				child.setNote(note)
			}

			// The folder's own entry counts here; what is inside it,
			// where it is walked.
			if child.Flags&(flagMount|flagAlias) == 0 {
				child.Size, child.Items = allocated(&st), 1
				items--
				seen += child.Size
			}

			d.Dirs = append(d.Dirs, child)

			continue
		}

		file := fileOf(&st)
		if linksOf(&st) > 1 && !w.links.claim(fileKey{devOf(&st), st.Ino}, d) {
			file.Flags |= fileShared
		}

		own += counted(&file)
		d.addFile(name, file)
	}

	d.Size += own
	d.Items += items

	w.progress.entries.Add(int64(len(names)))
	w.progress.bytes.Add(own + seen)
}

func legacyOthers(others int) int {
	if others < 0 {
		return runtime.NumCPU() * workersPerCPU
	}

	return others
}
