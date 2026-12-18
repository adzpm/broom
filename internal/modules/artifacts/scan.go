package artifacts

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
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

// maxWorkers bounds how many folders are read or measured at once.
const maxWorkers = 8

// Probes are what the scan asks besides the filesystem.
type Probes struct {
	// Git tells whether git tracks files in a folder.
	Git Git
	// OpenFiles lists what running processes hold open and where they
	// work.
	OpenFiles OpenFiles
}

// Artifact is a finding together with what the interface shows about
// it.
type Artifact struct {
	Finding core.Finding
	Kind    Kind
	// Project is the folder the project file is in.
	Project string
	// Changed is when anything in the project, outside its artifacts
	// and hidden folders, last changed; zero when nothing tells.
	Changed time.Time
	// Repo is the root of the repository the folder lies in, the
	// nearest one; empty outside any.
	Repo string
	// Git is what git established about the folder.
	Git GitState
	// Evidence is the project file next to the folder, or the file in
	// it, that made it fit its row; empty for a Python folder that a
	// project above vouches for.
	Evidence string
	// Tagged tells that the folder holds a CACHEDIR.TAG: the tool that
	// made it marked it as a cache. Extra evidence, never the only one.
	Tagged bool
	// Holder is what keeps the folder in use, empty when nothing does;
	// InProject tells that it works in the project rather than holding
	// something of the folder open.
	Holder    string
	InProject bool
}

// result is what a scan found.
type result struct {
	artifacts []Artifact
	// denied are folders the scan was not allowed to read, and refused
	// what refused each.
	denied  []string
	refused map[string]core.Refusals
	// warnings are what the scan says besides its findings.
	warnings []string
	// unsearched are the folders to search that were not searched.
	unsearched []unsearched
	env        env.Env
}

// findings returns the findings in display order: by rule, largest
// first, then the places that could not be read.
func (r result) findings() []core.Finding {
	out := make([]core.Finding, 0, len(r.artifacts)+len(r.denied))

	for i := range r.artifacts {
		out = append(out, r.artifacts[i].Finding)
	}

	for _, dir := range r.denied {
		out = append(out, deniedFinding(r.env, dir, r.refused[dir]))
	}

	return out
}

func deniedFinding(e env.Env, dir string, refused core.Refusals) core.Finding {
	return core.Finding{
		Module: ModuleID, RuleID: RuleBuild, Path: dir, Name: e.Tilde(dir),
		Risk: core.RiskCaution, Disposal: core.DisposalTrash,
		Access: core.AccessNone, Note: refused.Hint(), Refused: refused,
	}
}

// candidate is a folder the walk found that fits a row of the table.
type candidate struct {
	path     string
	kind     *Kind
	project  string
	repos    []repo
	stamp    core.Stamp
	evidence string
	tagged   bool
	usage    fsscan.Usage
	git      verdict
}

// frame is what the walk knows about a folder from the folders above.
type frame struct {
	// rel is the folder's path below the home directory.
	rel string
	// repos are the repositories at or above, the outermost first.
	repos []repo
	// top tells the folder that is searched: it is walked whatever it
	// holds (Dropbox keeps its settings in ~/.dropbox, which would make
	// the home folder look like the root of a sync folder).
	top bool
	// python is the nearest Python project at or above, up to the
	// folder searched; empty outside one.
	python string
	// project tells that a folder at or above, up to the folder
	// searched, is a project: only there are files dated (see
	// scanner.changed), so that a folder of documents costs one read.
	project bool
}

// scanner walks the folders to search.
type scanner struct {
	ctx  context.Context //nolint:containedctx // one walk, one context
	env  env.Env
	cfg  config.Config
	emit func(ui.ScanEvent)

	dev uint64

	sem chan struct{}
	wg  sync.WaitGroup

	mu         sync.Mutex
	candidates []candidate
	denied     []string
	refused    map[string]core.Refusals
	// latest holds, for every folder walked, when a file directly in it
	// last changed (zero when none did).
	latest     map[string]time.Time
	dirs, done int
}

// scan walks the folders to search for project artifacts. It reads
// folders and the attributes of entries, never a file's contents:
// nothing is opened but folders, so no access time changes and no
// iCloud placeholder is downloaded. Git reads its own index.
func scan(ctx context.Context, e env.Env, cfg config.Config, probes Probes, emit func(ui.ScanEvent)) (result, error) {
	res := result{env: e}

	if !cfg.Enabled(RuleDependencies) && !cfg.Enabled(RuleBuild) {
		return res, nil
	}

	var home unix.Stat_t

	err := unix.Stat(e.Home, &home)
	if err != nil {
		return res, err
	}

	s := &scanner{
		ctx: ctx, env: e, cfg: cfg, emit: emit, dev: devOf(&home),
		sem:    make(chan struct{}, min(maxWorkers, runtime.NumCPU())),
		latest: make(map[string]time.Time), refused: make(map[string]core.Refusals),
	}

	res.unsearched = s.walkAll()

	for _, u := range res.unsearched {
		res.warnings = append(res.warnings, "the folder "+e.Tilde(u.path)+" was not searched: "+u.why)
	}

	if ctx.Err() != nil {
		return result{}, ctx.Err()
	}

	found, warnings := s.vouch(ctx, probes.Git)
	res.warnings = append(res.warnings, warnings...)

	found = s.measure(found)

	if ctx.Err() != nil {
		return result{}, ctx.Err()
	}

	res.artifacts = s.artifacts(found)
	markInUse(ctx, res.artifacts, probes.OpenFiles)

	slices.SortFunc(res.artifacts, func(a, b Artifact) int {
		return cmp.Or(cmp.Compare(a.Finding.RuleID, b.Finding.RuleID), cmp.Compare(b.Finding.Size, a.Finding.Size),
			cmp.Compare(a.Finding.Path, b.Finding.Path))
	})

	res.denied = slices.Compact(slices.Sorted(slices.Values(s.denied)))
	res.refused = s.refused

	for i := range res.artifacts {
		res.artifacts[i].Finding.Note = res.artifacts[i].note(e)
	}

	return res, nil
}

// walkAll walks every folder to search, and says which of those the
// configuration names were not searched, and why.
func (s *scanner) walkAll() []unsearched {
	folders, unsearched := resolve(s.env, s.cfg, s.dev)

	for _, folder := range folders {
		rel, _ := filepath.Rel(s.env.Home, folder)
		if rel == "." {
			rel = ""
		}

		s.mu.Lock()
		s.dirs++
		s.mu.Unlock()

		s.walk(folder, frame{rel: filepath.ToSlash(rel), repos: reposAbove(s.env, folder), top: true})
	}

	s.wg.Wait()

	return unsearched
}

// walk reads one folder: what in it fits the table is a candidate, and
// what is the user's is walked on, on other goroutines while there are
// free workers.
func (s *scanner) walk(dir string, fr frame) {
	if s.ctx.Err() != nil {
		return
	}

	entries, names := s.read(dir)

	// What the folder holds says what it is: the root of a repository,
	// an environment (not walked: it is a candidate of the folder above
	// or nobody's), the root of a sync folder (not walked: what goes
	// there goes on every device).
	switch userfiles.ByContent(names.has) {
	case userfiles.Repository:
		if !names.has(".git") && !slices.ContainsFunc(otherMarks, names.has) {
			s.finished(dir)

			return // a repository without a working tree holds no project
		}

		if !fr.top {
			fr.repos = append(slices.Clone(fr.repos), repo{root: dir, git: names.has(".git")})
		}
	case userfiles.Project, userfiles.Sync:
		if !fr.top {
			s.finished(dir)

			return
		}
	case userfiles.User, userfiles.Package, userfiles.Application, userfiles.VersionControl, userfiles.ToolCache:
	}

	// The home folder is not a project, whatever lies in it: a stray
	// package.json or requirements.txt there would make every folder
	// below part of "the project ~".
	home := dir == s.env.Home

	if names.python() && !home {
		fr.python = dir
	}

	if !fr.project && !home && projectHere(dir, names) {
		fr.project = true
	}

	child := fr
	child.top = false

	latest := s.entries(dir, entries, names, child)

	s.mu.Lock()
	s.latest[dir] = latest
	s.mu.Unlock()

	s.finished(dir)
}

// read lists a folder. One the scan may not read is noted, and is
// empty.
func (s *scanner) read(dir string) ([]os.DirEntry, listing) {
	entries, err := os.ReadDir(dir)
	if err != nil && fsscan.Denied(err) {
		s.mu.Lock()
		s.denied = append(s.denied, dir)
		s.refused[dir] |= core.RefusalOf(err)
		s.mu.Unlock()
	}

	return entries, listOf(entries)
}

// entries looks at what a folder holds: a folder that fits the table
// is a candidate, another one is walked, a file dates the folder. It
// returns when a file in it last changed.
func (s *scanner) entries(dir string, entries []os.DirEntry, names listing, fr frame) time.Time {
	var latest time.Time

	for _, entry := range entries {
		if s.ctx.Err() != nil {
			return latest
		}

		name := entry.Name()
		full := filepath.Join(dir, name)

		if s.excluded(full) {
			continue
		}

		switch t := entry.Type(); {
		case t&fs.ModeSymlink != 0:
			// Never followed, never offered.
		case t.IsRegular():
			// A folder's own date moves when anything is made in it, a
			// node_modules by an install or a .DS_Store by the Finder;
			// a file's moves when it is written. Hidden files are the
			// tools' (.DS_Store, .eslintcache), not the user's work.
			if !fr.project || strings.HasPrefix(name, ".") {
				continue
			}

			if info, err := entry.Info(); err == nil && info.ModTime().After(latest) {
				latest = info.ModTime()
			}
		case t.IsDir():
			// Nothing directly in the home folder is an artifact: what
			// stands there under such a name (~/.gradle, ~/build) is a
			// tool's home or the user's own.
			if dir == s.env.Home || !s.fits(full, name, dir, names, fr) {
				s.enter(full, name, fr)
			}
		}
	}

	return latest
}

// fits notes a folder as a candidate when it fits a row of the table.
func (s *scanner) fits(full, name, dir string, names listing, fr frame) bool {
	if !named(name) {
		return false
	}

	holds := func(inside string) bool {
		var st unix.Stat_t

		return unix.Lstat(filepath.Join(full, inside), &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFREG
	}

	k := match(name, names, fr.python != "", holds)
	if k == nil {
		return false
	}

	s.candidate(full, k, dir, fr, evidence(k, names, holds))

	return true
}

// finished counts a folder as read.
func (s *scanner) finished(dir string) {
	s.mu.Lock()
	s.done++
	ev := ui.ScanEvent{Done: s.done, Total: s.dirs, Current: s.env.Tilde(dir)}
	s.mu.Unlock()

	s.emit(ev)
}

// excluded reports whether a path is excluded in the configuration, or
// lies below an exclusion. A folder that only holds one is walked: what
// lies next to the exclusion is not excluded. (A candidate that holds
// one is not offered, see candidate.)
func (s *scanner) excluded(path string) bool {
	return slices.ContainsFunc(s.cfg.Exclude, func(ex string) bool { return within(fold(path), fold(ex)) })
}

// holdsExclusion reports whether a path is excluded, lies below an
// exclusion or holds one. Names are compared as the volume compares
// them: an exclusion written in another letter case excludes too.
func (s *scanner) holdsExclusion(path string) bool {
	return slices.ContainsFunc(s.cfg.Exclude, func(ex string) bool {
		p, x := fold(path), fold(ex)

		return within(p, x) || within(x, p)
	})
}

// enter walks a folder when the scan goes there.
func (s *scanner) enter(full, name string, fr frame) {
	rel := name
	if fr.rel != "" {
		rel = fr.rel + "/" + name
	}

	if !enters(rel) {
		return
	}

	var st unix.Stat_t

	// Another volume (a mounted disk, a disk image) is not entered, nor
	// a folder that lives in iCloud only: it would be downloaded.
	if unix.Lstat(full, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || devOf(&st) != s.dev || dataless(&st) {
		return
	}

	// A folder macOS shows as one item is one, whatever its name.
	if userfiles.Packaged(full) {
		return
	}

	s.mu.Lock()
	s.dirs++
	s.mu.Unlock()

	child := fr
	child.rel = rel

	select {
	case s.sem <- struct{}{}:
		s.wg.Go(func() {
			defer func() { <-s.sem }()

			s.walk(full, child)
		})
	default:
		s.walk(full, child)
	}
}

// cacheTag is the file a tool puts in a folder it made as a cache,
// and the line it starts with (https://bford.info/cachedir/).
const (
	cacheTag          = "CACHEDIR.TAG"
	cacheTagSignature = "Signature: 8a477f597d28d172789f06886806bc55"
)

// candidate notes a folder that fits a row of the table, if it is a
// real folder of the home volume that nothing excludes.
func (s *scanner) candidate(full string, k *Kind, dir string, fr frame, evidence string) {
	var st unix.Stat_t

	if unix.Lstat(full, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || devOf(&st) != s.dev || dataless(&st) ||
		userfiles.Packaged(full) || s.holdsExclusion(full) || !ownFolder(rel(s.env.Home, full)) {
		return
	}

	// The stamp and what is judged come from the same folder: one that
	// was swapped since the lstat above is left for the next scan.
	stamp, err := safedelete.Stamp(full)
	if err != nil || stamp.Type != fs.ModeDir || stamp.Ino != st.Ino {
		return
	}

	project := dir
	if k.Python && fr.python != "" {
		project = fr.python
	}

	var tag unix.Stat_t

	tagged := unix.Lstat(filepath.Join(full, cacheTag), &tag) == nil && tag.Mode&unix.S_IFMT == unix.S_IFREG &&
		tag.Size >= int64(len(cacheTagSignature))

	s.mu.Lock()
	s.candidates = append(s.candidates, candidate{
		path: full, kind: k, project: project, repos: fr.repos, stamp: stamp, evidence: evidence, tagged: tagged,
	})
	s.mu.Unlock()
}

// vouch keeps the candidates git vouches for (see vouchFor), and
// says in which repositories git could not answer.
func (s *scanner) vouch(ctx context.Context, git Git) ([]candidate, []string) {
	var asked []candidate

	for _, c := range s.candidates {
		if s.cfg.Enabled(c.kind.Rule) {
			asked = append(asked, c)
		}
	}

	qs := make([]question, len(asked))
	for i, c := range asked {
		qs[i] = question{path: c.path, kind: c.kind, repos: c.repos}
	}

	verdicts := vouchFor(ctx, git, qs)

	var (
		kept     []candidate
		warnings []string
	)

	for i, c := range asked {
		v := verdicts[i]
		c.git = v

		switch {
		case v.keep:
			kept = append(kept, c)
		case errors.Is(v.reason, errGitUnknown):
			if w := gitWarning(s.env, v); !slices.Contains(warnings, w) {
				warnings = append(warnings, w)
			}
		}
	}

	slices.Sort(warnings)

	return kept, warnings
}

// measure sizes the candidates, several at a time. A folder is walked
// once, to the end, and nothing below it is judged.
func (s *scanner) measure(found []candidate) []candidate {
	links := fsscan.NewLinks()

	s.mu.Lock()
	base := s.done
	total := s.done + len(found)
	s.mu.Unlock()

	work := make(chan int)

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		done int
	)

	for range min(maxWorkers, max(len(found), 1)) {
		wg.Go(func() {
			for i := range work {
				u, err := fsscan.Measure(s.ctx, found[i].path, links)
				if err != nil {
					u = fsscan.Usage{Denied: 1}
				}

				found[i].usage = u

				mu.Lock()
				done++
				ev := ui.ScanEvent{Done: base + done, Total: total, Current: s.env.Tilde(found[i].path)}
				mu.Unlock()

				s.emit(ev)
			}
		})
	}

	for i := range found {
		if s.ctx.Err() != nil {
			break
		}

		work <- i
	}

	close(work)
	wg.Wait()

	// A folder that vanished while it was measured is not offered.
	return slices.DeleteFunc(found, func(c candidate) bool { return c.usage.Entries == 0 })
}

// artifacts turns the measured candidates into findings, each dated by
// when its project last changed.
func (s *scanner) artifacts(found []candidate) []Artifact {
	dirs := make([]string, 0, len(s.latest))
	for dir := range s.latest {
		dirs = append(dirs, dir)
	}

	slices.Sort(dirs)

	out := make([]Artifact, 0, len(found))

	for _, c := range found {
		f := core.Finding{
			Module: ModuleID, RuleID: c.kind.Rule, Path: c.path, Size: c.usage.Bytes, Files: c.usage.Entries,
			Risk: core.RiskCaution, Disposal: core.DisposalTrash, Access: c.usage.TrashAccess(), Stamp: c.stamp,
			Refused: c.usage.Refused(),
		}

		out = append(out, Artifact{
			Finding: f, Kind: *c.kind, Project: c.project, Changed: s.changed(dirs, c.project),
			Repo: nearest(c.repos).root, Git: c.git.state, Evidence: c.evidence, Tagged: c.tagged,
		})
	}

	return out
}

// changed is when a file of a project last changed: a file in the
// project folder or in a folder below it that the walk entered. Its
// artifacts and hidden folders are not entered, so a fresh install of
// node_modules does not make an old project new. Zero when the project
// holds no such file.
func (s *scanner) changed(dirs []string, project string) time.Time {
	latest := s.latest[project]

	start, _ := slices.BinarySearch(dirs, project+string(filepath.Separator))
	for _, dir := range dirs[start:] {
		if !strings.HasPrefix(dir, project+string(filepath.Separator)) {
			break
		}

		if s.latest[dir].After(latest) {
			latest = s.latest[dir]
		}
	}

	return latest
}

// note is the remark of a finding, for the command line: in English,
// as data.
func (a *Artifact) note(e env.Env) string {
	text := a.Kind.Tool + " " + filepath.Base(a.Finding.Path) + " of the project " + e.Tilde(a.Project) + "."

	if !a.Changed.IsZero() {
		text += " The project last changed on " + a.Changed.UTC().Format(time.DateOnly) + "."
	}

	switch {
	case a.Holder == unknownHolder:
		text += " The list of open files is unavailable, so it may be in use."
	case a.Holder != "" && a.InProject:
		text += " " + a.Holder + " works in the project."
	case a.Holder != "":
		text += " Open in " + a.Holder + "."
	}

	return text
}
