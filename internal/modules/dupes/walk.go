package dupes

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/userfiles"
)

// maxWorkers bounds how many folders are listed and how many files
// are read at once. The work is disk-bound; more only adds contention.
const maxWorkers = 8

func workers() int { return min(maxWorkers, runtime.NumCPU()) }

// file is a regular file the walk found large enough to compare.
type file struct {
	path  string
	size  int64 // length in bytes
	alloc int64 // allocated on disk
	dev   uint64
	ino   uint64
	links uint64
	born  int64 // nanoseconds, zero where unknown
	mtime int64
	// others are further names of the same file.
	others []string

	sample [sampleSum]byte
	sum    [sumSize]byte
	// fork and marks hash the resource fork and what the user marked
	// the file with; zero when there is none.
	fork, marks [sumSize]byte
}

// walker lists the chosen folders: every regular file large enough,
// and every folder it was not let into. It follows no symbolic link
// and enters no other volume.
type walker struct {
	skip    *skipper
	minSize int64
	// roots are the chosen folders. One that lies inside another is
	// listed on its own account, not as a subfolder.
	roots  map[string]bool
	report func(seen int64, current string)

	// slots bounds the goroutines listing folders.
	slots chan struct{}
	wg    sync.WaitGroup
	seen  atomic.Int64

	mu     sync.Mutex
	files  []*file
	denied []string
	stats  Stats
}

// reportEvery is how many files pass between two progress reports.
const reportEvery = 2048

func newWalker(skip *skipper, minSize int64, report func(seen int64, current string)) *walker {
	return &walker{
		skip:    skip,
		minSize: max(minSize, 1),
		report:  report,
		slots:   make(chan struct{}, workers()),
		stats:   Stats{Skipped: make(map[string]int64)},
	}
}

// walk lists the folders and waits until it is done or the context
// ends.
func (w *walker) walk(ctx context.Context, folders []string) error {
	w.roots = make(map[string]bool, len(folders))
	for _, folder := range folders {
		w.roots[folder] = true
	}

	for _, folder := range folders {
		var st unix.Stat_t

		err := unix.Lstat(folder, &st)
		if err != nil || !isDir(&st) || dataless(&st) {
			continue // gone, or evicted, since it was resolved
		}

		w.wg.Add(1)
		w.dir(ctx, folder, &st)
	}

	w.wg.Wait()

	return ctx.Err()
}

// dir lists one folder, which st describes. Subfolders go to a free
// worker when there is one, and are listed here when there is none.
func (w *walker) dir(ctx context.Context, path string, st *unix.Stat_t) {
	defer w.wg.Done()

	if ctx.Err() != nil {
		return
	}

	entries, err := list(path, st)
	if err != nil {
		if fsscan.Denied(err) {
			w.mu.Lock()
			w.denied = append(w.denied, path)
			w.mu.Unlock()
		}

		return
	}

	// What the folder holds says whose it is. A repository is left out
	// whole, with its working tree, and so is an environment: every
	// file there is needed where it is. The root of a sync folder is
	// left out of a folder that holds it; one that was added is
	// searched.
	owner := userfiles.ByContent(func(name string) bool {
		return slices.ContainsFunc(entries, func(entry fs.DirEntry) bool { return entry.Name() == name })
	})

	reason := byContent(owner).skip
	if owner == userfiles.Sync && !w.roots[path] {
		reason = SkipCloud
	}

	if reason != "" {
		w.count(func(s *Stats) { s.Skipped[reason]++ })

		return
	}

	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}

		full := filepath.Join(path, entry.Name())

		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			w.count(func(s *Stats) { s.Symlinks++ })
		case entry.IsDir():
			w.enter(ctx, full, entry.Name(), devOf(st))
		case entry.Type().IsRegular():
			w.file(full, entry.Name())
		}
	}
}

// dirFlags open a directory for listing, never through a symbolic
// link in the last component.
const dirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

// errSwapped: the folder at a path is not the one that was looked at
// a moment ago.
var errSwapped = errors.New("folder changed while it was being searched")

// list reads the names in a folder, unsorted. The folder it opens is
// the one st describes, or nothing is read: a link or another folder
// put in its place since is not followed, and a folder whose content
// is not on this Mac is not listed.
func list(path string, st *unix.Stat_t) ([]fs.DirEntry, error) {
	fd, err := unix.Open(path, dirFlags, 0)
	if err != nil {
		return nil, err
	}

	dir := os.NewFile(uintptr(fd), path)

	defer func() { _ = dir.Close() }()

	var now unix.Stat_t

	err = unix.Fstat(fd, &now)
	if err != nil {
		return nil, err
	}

	if devOf(&now) != devOf(st) || now.Ino != st.Ino || !isDir(&now) || dataless(&now) {
		return nil, errSwapped
	}

	return dir.ReadDir(-1)
}

// enter decides about a subfolder and has it listed.
func (w *walker) enter(ctx context.Context, path, name string, dev uint64) {
	if w.roots[path] {
		return // a chosen folder: listed from the top
	}

	var st unix.Stat_t

	if unix.Lstat(path, &st) != nil || !isDir(&st) {
		return // gone, or replaced, since the folder was listed
	}

	reason := w.skip.place(&st)
	if reason == "" {
		reason = w.skip.dir(path, name)
	}

	switch {
	case reason != "":
	case devOf(&st) != dev:
		reason = SkipVolume
	case dataless(&st):
		reason = SkipOffline // listing it would make macOS download it
	case userfiles.Packaged(path):
		reason = SkipPackage
	}

	if reason != "" {
		w.count(func(s *Stats) { s.Skipped[reason]++ })

		return
	}

	w.wg.Add(1)

	select {
	case w.slots <- struct{}{}:
		go func() {
			defer func() { <-w.slots }()

			w.dir(ctx, path, &st)
		}()
	default:
		w.dir(ctx, path, &st)
	}
}

// file looks at one regular file.
func (w *walker) file(path, name string) {
	if sidecar(name) {
		return
	}

	// Program code is not a copy to remove, however many there are: a
	// program needs each where it is.
	if userfiles.Code(name) {
		w.count(func(s *Stats) { s.Code++ })

		return
	}

	var st unix.Stat_t

	err := unix.Lstat(path, &st)
	if err != nil || !regular(&st) {
		return
	}

	if seen := w.seen.Add(1); seen%reportEvery == 0 {
		w.report(seen, filepath.Dir(path))
	}

	switch {
	case st.Size < w.minSize:
		return
	case dataless(&st):
		w.count(func(s *Stats) { s.Placeholders++ })

		return
	case w.skip.excludes(path):
		return
	}

	f := &file{
		path:  path,
		size:  st.Size,
		alloc: st.Blocks * blockSize,
		dev:   devOf(&st),
		ino:   st.Ino,
		links: linksOf(&st),
		born:  bornAt(&st),
		mtime: st.Mtim.Nano(),
	}

	w.mu.Lock()
	w.files = append(w.files, f)
	w.mu.Unlock()
}

func (w *walker) count(add func(*Stats)) {
	w.mu.Lock()
	add(&w.stats)
	w.mu.Unlock()
}
