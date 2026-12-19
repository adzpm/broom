package junk

import (
	"cmp"
	"context"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// ModuleID is the identifier of the junk module.
const ModuleID = "junk"

// maxWorkers bounds how many entries are measured at once. Measuring
// is disk-bound; more workers than this only add contention.
const maxWorkers = 8

// candidate is an entry found by a rule, before it is measured.
type candidate struct {
	spec  *spec
	order int
	path  string
	name  string
	// denied is the refusal when the entry stands for a directory the
	// scan was not allowed to list.
	denied error
	// unscanned is set for a place the rule does not look at: it is
	// listed with the reason, and never measured.
	unscanned *unscanned
}

// scan runs every enabled rule and returns the findings in display
// order: rules as declared, entries by size, largest first.
//
// A place a rule does not look at (a folder an environment variable
// names that may not be looked at) is said through warn, which the
// command line prints with the other warnings of a scan; without warn
// (the interface) it is a row of its own, listed and never taken.
// gather lists what the rules in force find on disk, and the places they
// do not look at: said through warn, or rows of their own.
func gather(e env.Env, cfg config.Config, all []spec, warn func(string)) []candidate {
	var cands []candidate

	for i := range all {
		s := &all[i]
		if !cfg.Enabled(s.ID) || s.RequiresAdmin {
			continue
		}

		for j := range s.unscanned {
			u := &s.unscanned[j]
			if warn != nil {
				warn(u.reason)

				continue
			}

			cands = append(cands, candidate{spec: s, order: i, path: u.row(e), name: u.name, unscanned: u})
		}

		for _, c := range s.candidates(e, all) {
			if cfg.Excludes(c.path) {
				continue
			}

			c.order = i
			cands = append(cands, c)
		}
	}

	return cands
}

func scan(
	ctx context.Context, e env.Env, cfg config.Config, emit func(ui.ScanEvent), warn func(string),
) ([]core.Finding, error) {
	all := specs(e)

	// A failure to list processes must not stop a scan; without the
	// list nothing is marked as running, and nothing is preselected
	// that belongs to an application (see finding).
	running, runErr := e.Running(ctx)
	blind := runErr != nil || running.Blind()

	cands := gather(e, cfg, all, warn)

	emit(ui.ScanEvent{Total: len(cands)})

	// Docker and the simulators are asked while the disk is measured:
	// each answers in a second or two.
	machines := askMachines(ctx, e, cfg)

	findings, err := measure(ctx, cands, running, blind, emit)
	if err == nil && warn != nil && openFailed(all) {
		warn(core.WarnOpenFilesUnknown)
	}

	if err == nil {
		findings, err = withMachines(ctx, findings, machines(), len(cands), emit)
	}

	if err != nil {
		machines()

		return nil, err
	}

	order := make(map[string]int, len(all))
	for i := range all {
		order[all[i].ID] = i
	}

	slices.SortStableFunc(findings, func(a, b core.Finding) int {
		return cmp.Or(
			cmp.Compare(order[a.RuleID], order[b.RuleID]),
			cmp.Compare(b.Size, a.Size),
			cmp.Compare(a.Path, b.Path),
		)
	})

	return findings, nil
}

// withMachines adds what Docker and simctl keep to the findings, and
// reports each as found.
func withMachines(
	ctx context.Context, findings, more []core.Finding, measured int, emit func(ui.ScanEvent),
) ([]core.Finding, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	for i := range more {
		emit(ui.ScanEvent{Done: measured, Total: measured, Finding: &more[i]})
	}

	return append(findings, more...), nil
}

// askMachines asks Docker and simctl what they keep, off the caller's
// goroutine, and returns the function that waits for the answer.
func askMachines(ctx context.Context, e env.Env, cfg config.Config) func() []core.Finding {
	var (
		wg               sync.WaitGroup
		docker, simulate []core.Finding
	)

	wg.Go(func() { docker = dockerFindings(ctx, e, cfg.Enabled) })
	wg.Go(func() { simulate = simulatorFindings(ctx, e, cfg.Enabled, cfg.Excludes, fsscan.NewLinks()) })

	var once sync.Once

	return func() []core.Finding {
		once.Do(wg.Wait)

		return append(simulate, docker...)
	}
}

// measure sizes the candidates concurrently.
func measure(
	ctx context.Context, cands []candidate, running env.Snapshot, blind bool, emit func(ui.ScanEvent),
) ([]core.Finding, error) {
	var (
		mu       sync.Mutex
		findings []core.Finding
		done     int
		wg       sync.WaitGroup
	)

	links := fsscan.NewLinks()
	jobs := make(chan candidate)

	for range min(maxWorkers, runtime.NumCPU()) {
		wg.Go(func() {
			for c := range jobs {
				f, ok := c.finding(ctx, links, running, blind)

				mu.Lock()

				done++
				ev := ui.ScanEvent{Done: done, Total: len(cands), Current: c.spec.Title}

				if ok {
					findings = append(findings, f)
					ev.Finding = &f
				}

				emit(ev)
				mu.Unlock()
			}
		})
	}

feed:
	for _, c := range cands {
		select {
		case jobs <- c:
		case <-ctx.Done():
			break feed
		}
	}

	close(jobs)
	wg.Wait()

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	return findings, nil
}

// finding measures a candidate. It reports false for entries that
// vanished or occupy nothing.
func (c candidate) finding(
	ctx context.Context, links *fsscan.Links, running env.Snapshot, blind bool,
) (core.Finding, bool) {
	f := core.Finding{
		Module:   ModuleID,
		RuleID:   c.spec.ID,
		Path:     c.path,
		Name:     c.name,
		Risk:     c.spec.Risk,
		Disposal: c.spec.Disposal,
	}

	if c.denied != nil {
		f.Access, f.Note, f.Refused = core.AccessNone, core.AccessHint(c.denied), core.RefusalOf(c.denied)

		return f, true
	}

	if c.unscanned != nil {
		f.Stays, f.Note = notScanned, c.unscanned.reason

		return f, true
	}

	if c.spec.fill != nil {
		if !c.spec.fill(ctx, c, &f, links) {
			return f, false
		}

		c.judge(ctx, &f, running, blind)

		return f, true
	}

	stamp, err := safedelete.Stamp(c.path)
	if err != nil {
		return c.closed(f, err, running, blind)
	}

	usage, err := measureEntry(ctx, c.path, links)
	if err != nil {
		return c.closed(f, err, running, blind)
	}

	if usage.Bytes == 0 && usage.Denied == 0 {
		return f, false
	}

	f.Stamp = stamp
	f.Size = usage.Bytes
	f.Files = usage.Entries
	f.Access, f.Note = access(usage, f.Disposal)
	f.Refused = usage.Refused()

	c.judge(ctx, &f, running, blind)

	return f, true
}

// judge decides what keeps a finding from being selected for the
// user: an application that is running, macOS itself, or not knowing
// whose folder it is.
func (c candidate) judge(ctx context.Context, f *core.Finding, running env.Snapshot, blind bool) {
	f.RunningApp = c.owner(running)
	base := filepath.Base(c.path)

	kept := ""
	if c.spec.keep != nil {
		kept = c.spec.keep(c.path)
	}

	switch {
	case f.RunningApp == systemOwner:
		// Not an application the user can quit: never taken along with
		// "running applications", only when pointed at.
		f.Risk = core.RiskCaution
		f.Note = noteMacOSService
	case f.RunningApp != "":
	case blind && (len(c.spec.Apps) > 0 || c.spec.OwnerByName):
		f.RunningApp = maybeRunning
		f.Note = "The list of running applications is unavailable, so this entry is not selected for you."
	case kept != "":
		f.Note = kept
	case c.spec.knownOwnersOnly && !bundleID.MatchString(base):
		f.Risk = core.RiskCaution
		f.Note = "This folder is not named after an application, so broom cannot tell whether it holds " +
			"only a cache. Check what it is before selecting it."
		c.tag(f)
	case c.spec.checkFirst:
		f.Risk = core.RiskCaution
		f.Note = noteDotCache
		c.tag(f)
	}

	// Held back whatever else is said of it: an entry of an application
	// that runs now is not taken by --include-running either.
	if kept != "" {
		f.Risk = core.RiskCaution
	}

	if c.spec.open != nil {
		c.spec.open.heldOpen(ctx, c.path, f)
	}

	if c.spec.inspect != nil {
		c.spec.inspect(ctx, c, f, running)
	}
}

// tag adds to the note of a folder held back for the user that it
// carries a cache directory tag, when the rule looks for one.
func (c candidate) tag(f *core.Finding) {
	if c.spec.tagged && isDir(c.path) && tagged(c.path) {
		f.Note = joinNote(f.Note, noteTagged)
	}
}

// bundleID is the shape of an application's bundle identifier, which
// is how applications name their folder in ~/Library/Caches.
var bundleID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*(\.[A-Za-z0-9_-]+){2,}$`)

// measureEntry is fsscan.Measure for which a folder that cannot be listed
// itself was not read at all: it is refused, as a folder the scan
// cannot examine is.
func measureEntry(ctx context.Context, path string, links *fsscan.Links) (fsscan.Usage, error) {
	usage, err := fsscan.Measure(ctx, path, links)
	if err == nil && usage.Access() == core.AccessNone {
		return usage, usage.Refusal(path)
	}

	return usage, err
}

// maybeRunning names the owner of an entry that may be in use by an
// application broom cannot name.
const maybeRunning = "an application that may be running"

// Notes of what keeps an entry from being selected for the user.
const (
	noteMacOSService = "A macOS service keeps this cache and is always running. It is not selected for you."
	noteHeld         = "Another user owns a folder here (root, if a command run with sudo made it), " +
		"so broom cannot remove what that folder holds. It is not selected for you."
	noteLocked = "It, or something in it, is locked (Finder: Get Info, Locked), so broom cannot remove it " +
		"whole: it does not unlock what you locked. It is not selected for you."
)

// access is how much of an entry the scan could read and broom may
// remove, with the note that says so when it is not everything.
// Removed for good, what another user's folder in the entry holds
// stays, and so does anything locked in it. In a move to the Trash
// such a folder, or a locked entry, inside goes along, but the entry
// cannot move when it is such a folder, or locked, itself.
func access(usage fsscan.Usage, disposal core.Disposal) (core.Access, string) {
	permanent, trash := disposal == core.DisposalPermanent, disposal == core.DisposalTrash
	held := permanent && usage.Held > 0 || trash && usage.TopHeld
	locked := permanent && usage.Locked > 0 || trash && usage.TopLocked

	switch a := usage.Access(); {
	case a == core.AccessPartial:
		return a, "Part of this entry could not be read; its size is a lower bound. " + usage.Hint()
	case a == core.AccessFull && held:
		return core.AccessHeld, noteHeld
	case a == core.AccessFull && locked:
		return core.AccessLocked, noteLocked
	default:
		return a, ""
	}
}

// closed is unreadable for an entry the scan could not look into:
// whose it is still counts. The cache of a macOS service is never taken
// for the user, and is listed as in use by macOS, whether or not it
// can be read; that it cannot is no reason to ask for Full Disk
// Access.
func (c candidate) closed(f core.Finding, err error, running env.Snapshot, blind bool) (core.Finding, bool) {
	f, ok := c.unreadable(f, err)
	if ok && !blind && c.owner(running) == systemOwner {
		f.RunningApp, f.Risk, f.Note = systemOwner, core.RiskCaution, noteMacOSService
	}

	return f, ok
}

func (c candidate) unreadable(f core.Finding, err error) (core.Finding, bool) {
	if !fsscan.Denied(err) {
		return f, false // vanished, or the scan was canceled
	}

	f.Access = core.AccessNone
	f.Note = core.AccessHint(err)
	f.Refused = core.RefusalOf(err)

	return f, true
}

// systemPrefix marks caches that belong to macOS services, which are
// always running.
const systemPrefix = "com.apple."

// systemOwner is the name shown for caches of macOS services.
const systemOwner = "macOS"

// systemCaches are caches of macOS services that do not carry the
// prefix.
var systemCaches = []string{"CloudKit", "FamilyCircle", "GeoServices", "SiriTTS", "familycircled"}

// owner returns the running application the entry belongs to.
func (c candidate) owner(running env.Snapshot) string {
	if name := running.AnyApp(c.spec.Apps); name != "" {
		return name
	}

	if c.spec.HeldBy != nil {
		if name := c.spec.HeldBy(c.path, running.Process); name != "" {
			return name
		}
	}

	if !c.spec.OwnerByName {
		return ""
	}

	name := c.spec.OwnerName(c.path)
	if c.spec.ID == "user-caches" && (strings.HasPrefix(name, systemPrefix) || slices.Contains(systemCaches, name)) {
		return systemOwner
	}

	return running.Owner(name)
}

// candidates lists the entries a rule finds right now.
func (s *spec) candidates(e env.Env, all []spec) []candidate {
	var out []candidate

	if s.list != nil {
		out = s.list(s)
		if s.catchAll {
			out = slices.DeleteFunc(out, func(c candidate) bool { return claimed(c.path, s, all) })
		}

		return out
	}

	for _, t := range s.targets {
		// Only a real directory, reached through real directories: a
		// symbolic link in the place of a rule's folder, or on the way
		// to it, leads somewhere the rule knows nothing about.
		if !realDir(base(e, t.root), t.root) {
			continue
		}

		if t.pattern == wholeDir {
			out = append(out, candidate{spec: s, path: t.root, name: filepath.Base(t.root)})

			continue
		}

		paths, denied := expand(t.root, strings.Split(t.pattern, "/"))

		for _, r := range denied {
			// Several patterns below one root meet the same closed door:
			// it is listed once.
			if slices.ContainsFunc(out, func(c candidate) bool { return c.denied != nil && c.path == r.dir }) {
				continue
			}

			out = append(out, candidate{spec: s, path: r.dir, name: label(t.root, r.dir), denied: r.err})
		}

		for _, p := range paths {
			if slices.Contains(s.skip, filepath.Base(p)) {
				continue
			}

			if s.catchAll && claimed(p, s, all) {
				continue
			}

			if s.accept != nil && !s.accept(p) {
				continue
			}

			out = append(out, candidate{spec: s, path: p, name: label(t.root, p)})
		}
	}

	return out
}

// base is where the way to a rule's folder is checked from: the home
// folder for a folder inside it, the filesystem root for the others.
func base(e env.Env, dir string) string {
	if below(dir, e.Home) {
		return e.Home
	}

	return e.Root
}

// realDir reports whether dir, below home, is a directory and no
// component between home and dir is a symbolic link.
func realDir(home, dir string) bool {
	rel, err := filepath.Rel(home, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return false
	}

	path := home

	for comp := range strings.SplitSeq(rel, string(filepath.Separator)) {
		path = filepath.Join(path, comp)

		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() {
			return false
		}
	}

	return true
}

// label names an entry by its path below the rule root.
func label(root, p string) string {
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == "." {
		return filepath.Base(p)
	}

	return rel
}

// claimed reports whether another rule declares the path, or anything
// around it, as its own, or lists such a folder without declaring it.
func claimed(p string, self *spec, all []spec) bool {
	for i := range all {
		other := &all[i]
		if other.ID == self.ID {
			continue
		}

		for _, root := range other.Roots {
			if p == root.Path || below(p, root.Path) || below(root.Path, p) {
				return true
			}
		}

		for _, dir := range other.listed {
			if p == dir || below(p, dir) || below(dir, p) {
				return true
			}
		}
	}

	return false
}

func below(p, dir string) bool {
	return strings.HasPrefix(p, dir+string(filepath.Separator))
}

// refusal is a directory the scan was not allowed to list, and why.
type refusal struct {
	dir string
	err error
}

// expand matches a pattern below dir, one segment per directory level.
// Only real directories are entered: a symbolic link in the way is not
// followed. It returns the matches, and the directories it was not
// allowed to list, with the refusal.
func expand(dir string, segments []string) ([]string, []refusal) {
	var (
		matches []string
		denied  []refusal
	)

	entries, err := os.ReadDir(dir)
	if err != nil {
		if fsscan.Denied(err) {
			return nil, []refusal{{dir: dir, err: err}}
		}

		return nil, nil // the directory does not exist: nothing to find
	}

	for _, entry := range entries {
		ok, err := path.Match(segments[0], entry.Name())
		if err != nil || !ok {
			continue
		}

		full := filepath.Join(dir, entry.Name())

		if len(segments) == 1 {
			matches = append(matches, full)

			continue
		}

		if !entry.IsDir() {
			continue
		}

		m, d := expand(full, segments[1:])
		matches = append(matches, m...)
		denied = append(denied, d...)
	}

	return matches, denied
}
