package large

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
	"github.com/adzpm/broom/internal/userfiles"
)

// maxWorkers bounds how many directories are read at once.
const maxWorkers = 8

// blockSize is the unit of Stat_t.Blocks.
const blockSize = 512

// Basis says what a file's age goes by.
type Basis int

// Bases.
const (
	// BasisOpened is the date macOS records when a file is opened in
	// Finder or an application (Spotlight's kMDItemLastUsedDate).
	BasisOpened Basis = iota
	// BasisModified is the modification time, where it can be relied
	// on: no record of opening, or one older than the last change.
	BasisModified
	// BasisUnknown means neither can be relied on: no record of
	// opening, and a modification time that is implausible or older
	// than a move, copy or change of the file on this Mac. Such a file
	// is never called old.
	BasisUnknown
)

// Phrase names the basis for the details pane.
func (b Basis) Phrase() string {
	switch b {
	case BasisOpened:
		return "the date macOS recorded it was last opened"
	case BasisModified:
		return "its last change; macOS has no later record of it being opened"
	case BasisUnknown:
		return "nothing reliable"
	default:
		return "nothing reliable"
	}
}

// File is a finding together with what the interface shows about it.
type File struct {
	Finding core.Finding
	Kind    Kind
	// LastUsed is when the file was last used as far as can be told,
	// and Basis what that goes by. For BasisUnknown it is the last
	// time anything happened to the file here, for sorting only.
	LastUsed time.Time
	Basis    Basis
	Modified time.Time
	// Changed is when the file was last moved, copied in, renamed or
	// changed in any way on this Mac (its status change time).
	Changed time.Time
	// Opened is the last opening macOS recorded, zero without one.
	Opened time.Time
	// Large and Old tell which thresholds the file passes.
	Large, Old bool
	// Names is the number of hard links: names of the same file.
	Names uint64

	key fileKey
}

// Age is how long the file has not been used, at now.
func (f *File) Age(now time.Time) time.Duration {
	return max(now.Sub(f.LastUsed), 0)
}

// plausibleSince is the earliest modification time taken at face
// value: archives give their files dates in 1970, 1979 or 1980.
var plausibleSince = time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC)

// judgeAge decides what a file's age goes by. The record of opening
// counts where macOS has one; otherwise the modification time. That
// says a file is old only when it is plausible and the file was not
// moved, copied or changed here within the window since: otherwise
// nothing tells how long it has gone unused.
func (f *File) judgeAge(now time.Time, window time.Duration) {
	switch {
	case !f.Opened.IsZero() && !f.Opened.Before(f.Modified):
		f.LastUsed, f.Basis = f.Opened, BasisOpened
	case !f.Opened.IsZero():
		f.LastUsed, f.Basis = f.Modified, BasisModified
	case f.Modified.Before(plausibleSince):
		f.LastUsed, f.Basis = latest(f.Modified, f.Changed), BasisUnknown
	case now.Sub(f.Modified) < window:
		// Changed recently: not old, whatever else is known.
		f.LastUsed, f.Basis = f.Modified, BasisModified
	case now.Sub(f.Changed) < window:
		f.LastUsed, f.Basis = f.Changed, BasisUnknown
	default:
		f.LastUsed, f.Basis = f.Modified, BasisModified
	}

	if f.LastUsed.After(now) {
		f.LastUsed = now
	}
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}

	return b
}

// Recorded is what Spotlight knows about a file.
type Recorded struct {
	// Opened is the last opening macOS recorded; zero without one.
	Opened time.Time
	// Program tells that the file's content type is program code (an
	// executable, a library, object code).
	Program bool
}

// Spotlight returns, by path, what Spotlight knows about each file.
// It reads metadata only: no file is opened.
type Spotlight func(ctx context.Context, paths []string) map[string]Recorded

// Probes are what the scan asks the system besides the filesystem.
type Probes struct {
	// OpenFiles lists the files running processes hold open.
	OpenFiles OpenFiles
	// Spotlight dates files and tells program code.
	Spotlight Spotlight
}

// result is what a scan found.
type result struct {
	files []File
	// denied are directories the scan was not allowed to read.
	denied []string
	// placeholders counts the iCloud placeholders left out.
	placeholders int
	// openUnknown says that the list of open files could not be read:
	// every file is marked as possibly open.
	openUnknown bool
	env         env.Env
}

// findings returns the findings in display order: files largest
// first, then the places that could not be read.
func (r result) findings() []core.Finding {
	out := make([]core.Finding, 0, len(r.files)+len(r.denied))

	for i := range r.files {
		out = append(out, r.files[i].Finding)
	}

	for _, dir := range r.denied {
		out = append(out, deniedFinding(r.env, dir))
	}

	return out
}

func deniedFinding(e env.Env, dir string) core.Finding {
	return core.Finding{
		Module: ModuleID, RuleID: RuleLarge, Path: dir, Name: e.Tilde(dir),
		Risk: core.RiskCaution, Disposal: core.DisposalTrash,
		Access: core.AccessNone, Note: core.FullDiskAccessHint,
	}
}

// scanner walks the home directory.
type scanner struct {
	ctx      context.Context //nolint:containedctx // one walk, one context
	env      env.Env
	cfg      config.Config
	settings Settings
	now      time.Time
	emit     func(ui.ScanEvent)

	dev       uint64
	wantLarge bool
	wantOld   bool
	floor     int64

	sem chan struct{}
	wg  sync.WaitGroup

	mu   sync.Mutex
	res  result
	dirs int
	done int
}

// scan walks the home directory for large and old files. It reads
// directories, file attributes and Spotlight metadata, never a file's
// contents: no file is opened, so no access time changes and no iCloud
// placeholder is downloaded.
func scan(
	ctx context.Context, e env.Env, cfg config.Config, settings Settings, probes Probes,
	emit func(ui.ScanEvent),
) (result, error) {
	s := &scanner{
		ctx: ctx, env: e, cfg: cfg, settings: settings, now: e.Now(), emit: emit,
		wantLarge: cfg.Enabled(RuleLarge), wantOld: cfg.Enabled(RuleOld),
		sem: make(chan struct{}, min(maxWorkers, runtime.NumCPU())),
	}
	s.res.env = e

	switch {
	case s.wantLarge && s.wantOld:
		s.floor = min(settings.MinSize, settings.OldMinSize)
	case s.wantLarge:
		s.floor = settings.MinSize
	case s.wantOld:
		s.floor = settings.OldMinSize
	default:
		return s.res, nil
	}

	var st unix.Stat_t

	err := unix.Lstat(e.Home, &st)
	if err != nil {
		return s.res, fmt.Errorf("home folder: %w", err)
	}

	s.dev = devOf(&st)
	s.dirs = 1

	s.walk(e.Home, "")
	s.wg.Wait()

	if ctx.Err() != nil {
		return result{}, ctx.Err()
	}

	s.res.files = s.judge(ctx, dedupe(s.res.files), probes.Spotlight)
	s.res.openUnknown = markOpen(ctx, s.res.files, probes.OpenFiles)

	slices.SortFunc(s.res.files, func(a, b File) int {
		return cmp.Or(cmp.Compare(b.Finding.Size, a.Finding.Size), cmp.Compare(a.Finding.Path, b.Finding.Path))
	})
	slices.Sort(s.res.denied)

	return s.res, nil
}

// walk reads one directory and goes on into the ones below it, on
// other goroutines while there are free workers.
func (s *scanner) walk(dir, rel string) {
	if s.ctx.Err() != nil {
		return
	}

	entries, err := os.ReadDir(dir)
	if err != nil && fsscan.Denied(err) {
		s.mu.Lock()
		s.res.denied = append(s.res.denied, dir)
		s.mu.Unlock()
	}

	// What the folder holds says whose it is: an environment, the root
	// of a sync folder, a repository. Nothing in it is listed then, and
	// nothing below it. The home folder itself is the user's, whatever
	// lies at its top (some keep their dot files in a repository there).
	if rel != "" && owned(entries) {
		entries = nil
	}

	for _, entry := range entries {
		if s.ctx.Err() != nil {
			return
		}

		name := entry.Name()
		full := filepath.Join(dir, name)

		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}

		if s.excluded(full) {
			continue
		}

		switch t := entry.Type(); {
		case t&os.ModeSymlink != 0:
			// Never followed, never listed.
		case t.IsDir():
			s.enter(full, childRel)
		case t.IsRegular():
			if lists(name) {
				s.file(full)
			}
		}
	}

	s.mu.Lock()
	s.done++
	ev := ui.ScanEvent{Done: s.done, Total: s.dirs, Current: s.env.Tilde(dir)}
	s.mu.Unlock()

	s.emit(ev)
}

// owned reports whether the entries of a folder say that it is not
// the user's to sort out file by file (userfiles.ByContent).
func owned(entries []os.DirEntry) bool {
	return userfiles.ByContent(func(name string) bool {
		return slices.ContainsFunc(entries, func(entry os.DirEntry) bool { return entry.Name() == name })
	}) != userfiles.User
}

// excluded reports whether a path is excluded in the configuration,
// or lies below an exclusion. A folder that only holds one is entered:
// the files next to the exclusion are not excluded.
func (s *scanner) excluded(path string) bool {
	for _, ex := range s.cfg.Exclude {
		if path == ex || strings.HasPrefix(path, ex+string(filepath.Separator)) {
			return true
		}
	}

	return false
}

// enter walks a subdirectory when the scan goes there.
func (s *scanner) enter(full, rel string) {
	if !enters(rel) {
		return
	}

	var st unix.Stat_t

	// Another filesystem (a mounted volume, a disk image) is not entered.
	if unix.Lstat(full, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || devOf(&st) != s.dev {
		return
	}

	// A folder that lives in iCloud only would be downloaded to be read.
	if dataless(&st) {
		s.mu.Lock()
		s.res.placeholders++
		s.mu.Unlock()

		return
	}

	// A folder macOS shows as one item is one, whatever its name. What
	// a folder holds is asked when it is listed (see walk).
	if userfiles.Packaged(full) {
		return
	}

	// Counted before it is read, so that what is read never exceeds
	// what is known.
	s.mu.Lock()
	s.dirs++
	s.mu.Unlock()

	select {
	case s.sem <- struct{}{}:
		s.wg.Go(func() {
			defer func() { <-s.sem }()

			s.walk(full, rel)
		})
	default:
		s.walk(full, rel)
	}
}

// file looks at one regular file.
func (s *scanner) file(path string) {
	var st unix.Stat_t

	if unix.Lstat(path, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return
	}

	if dataless(&st) {
		s.mu.Lock()
		s.res.placeholders++
		s.mu.Unlock()

		return
	}

	size := st.Blocks * blockSize
	if size < s.floor || programFile(filepath.Base(path), &st) {
		return
	}

	// The stamp and what is judged come from the same entry: one that
	// was swapped since the lstat above is left for the next scan.
	stamp, err := safedelete.Stamp(path)
	if err != nil || stamp.Type != 0 || stamp.Ino != st.Ino {
		return
	}

	f := File{
		Kind: kindOf(filepath.Base(path)), Modified: modTime(&st), Changed: changeTime(&st),
		Names: linksOf(&st), key: fileKey{dev: devOf(&st), ino: st.Ino},
		Large: s.wantLarge && size >= s.settings.MinSize,
		Finding: core.Finding{
			Module: ModuleID, RuleID: RuleLarge, Path: path, Size: size, Files: 1,
			Risk: core.RiskCaution, Disposal: core.DisposalTrash, Stamp: stamp,
		},
	}
	f.Opened, _ = lastOpened(path)

	s.mu.Lock()
	s.res.files = append(s.res.files, f)

	var ev ui.ScanEvent
	if f.Large {
		ev = ui.ScanEvent{Done: s.done, Total: s.dirs, Finding: &f.Finding}
	}
	s.mu.Unlock()

	if ev.Finding != nil {
		s.emit(ev)
	}
}

// judge dates the candidates and keeps the large and the old ones.
func (s *scanner) judge(ctx context.Context, files []File, spotlight Spotlight) []File {
	var recorded map[string]Recorded

	if spotlight != nil && len(files) > 0 {
		paths := make([]string, 0, len(files))
		for i := range files {
			paths = append(paths, files[i].Finding.Path)
		}

		recorded = spotlight(ctx, paths)
	}

	out := files[:0]

	for _, f := range files {
		r := recorded[f.Finding.Path]
		if r.Program {
			continue
		}

		if r.Opened.After(f.Opened) {
			f.Opened = r.Opened
		}

		f.judgeAge(s.now, s.settings.OlderThan)
		f.Old = s.wantOld && f.Finding.Size >= s.settings.OldMinSize && f.Basis != BasisUnknown &&
			f.Age(s.now) >= s.settings.OlderThan

		if !f.Large && !f.Old {
			continue
		}

		if !f.Large {
			f.Finding.RuleID = RuleOld
		}

		f.Finding.Note = f.note()
		out = append(out, f)
	}

	return out
}

// dedupe keeps one name of a file that has several (hard links): the
// first in path order.
func dedupe(files []File) []File {
	slices.SortFunc(files, func(a, b File) int { return cmp.Compare(a.Finding.Path, b.Finding.Path) })

	seen := make(map[fileKey]bool, len(files))
	out := files[:0]

	for _, f := range files {
		if seen[f.key] {
			continue
		}

		seen[f.key] = true
		out = append(out, f)
	}

	return out
}

// markOpen marks the files that a running process holds open. When the
// list of open files is unavailable, every file counts as possibly
// open: none is then taken without the user pointing at it, and it
// reports so.
func markOpen(ctx context.Context, files []File, openFiles OpenFiles) bool {
	if len(files) == 0 || openFiles == nil {
		return false
	}

	open, err := openFiles(ctx)

	for i := range files {
		f := &files[i]

		switch {
		case err != nil:
			f.Finding.RunningApp = unknownHolder
		case open[f.key] != "":
			f.Finding.RunningApp = open[f.key]
		}

		f.Finding.Note = f.note()
	}

	return err != nil
}

// unknownHolder stands for a process that may hold a file open, when
// the list of open files could not be read.
const unknownHolder = "a process that may have it open"

// note is the remark of a finding, for the command line.
func (f *File) note() string {
	text := ""

	switch f.Finding.RunningApp {
	case "":
	case unknownHolder:
		text = "The list of open files is unavailable, so this file is not selected for you. "
	default:
		text = "Open in " + f.Finding.RunningApp + ". "
	}

	if f.Names > 1 {
		text += fmt.Sprintf("This file has %d names (hard links); trashing one frees no space while another "+
			"remains. ", f.Names)
	}

	if f.Basis == BasisUnknown {
		return text + "When it was last used is not known: macOS has no record of it being opened, and its " +
			"dates do not tell."
	}

	return text + "Age by " + f.Basis.Phrase() + "."
}
