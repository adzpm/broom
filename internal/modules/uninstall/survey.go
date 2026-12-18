package uninstall

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// depth is how much a survey asks.
type depth int

const (
	// onDisk asks nothing but the disk: names and Info.plist files. It
	// is what Rules can afford on every start.
	onDisk depth = iota
	// withTools also reads signatures and asks which processes run and
	// which launch agents are loaded.
	withTools
	// withSpotlight also asks Spotlight which applications exist
	// anywhere on the Mac. Orphans need it.
	withSpotlight
	// withPackages also reads the receipts of installer packages: what
	// else the package of an application installed. What is offered
	// for removal shows it.
	withPackages
)

// maxWorkers bounds how many tools run, and how many entries are
// measured, at once.
const maxWorkers = 8

// survey is what is known about the applications of a Mac and what
// they left in the Library, at one moment.
type survey struct {
	env   env.Env
	cfg   config.Config
	depth depth

	apps   []*app
	lib    library
	ix     *index
	claims []claim
	// claimed tells which entries belong to an installed application.
	claimed map[*entry]bool

	// sigs holds the signatures that could be read, by bundle path.
	sigs map[string]signature
	// gaps are the applications with a bundle inside whose signature
	// could not be read.
	gaps map[string]bool
	// loaded are the launch agents launchd has loaded; loadedOK tells
	// whether launchd could be asked.
	loaded   map[string]int
	loadedOK bool
	// known are the applications Spotlight knows; knownOK tells
	// whether Spotlight could be asked.
	known   map[string][]string
	knownOK bool
	// commands are the executables on PATH and the Homebrew formulae.
	commands map[string]bool
	// running is the process snapshot; procsOK tells whether there is one.
	running env.Snapshot
	procsOK bool
	// casks are the records of every Homebrew cask found.
	casks []*cask
	// receipts are those of the packages that installed applications,
	// read at withPackages depth; receiptsOK tells whether pkgutil
	// could be asked.
	receipts   []receipt
	receiptsOK bool
}

// newSurvey looks at the applications and the Library. It changes
// nothing, and at onDisk depth runs no tool.
func newSurvey(ctx context.Context, e env.Env, cfg config.Config, f facts, d depth) (*survey, error) {
	s := &survey{env: e, cfg: cfg, depth: d, apps: discover(e), claimed: make(map[*entry]bool)}

	// What Homebrew installed is in its own files: read at every depth.
	s.casks = readCasks(e)
	attachCasks(s.apps, s.casks)

	if d > onDisk {
		running, err := e.Running(ctx)
		s.running, s.procsOK = running, err == nil
		// The list of applications needs no groups; what is offered
		// for removal does, and reads the bundles inside as well.
		read := signatures(ctx, f, s.apps, d >= withSpotlight)
		s.sigs, s.gaps = read.sigs, read.gaps
		s.loaded, s.loadedOK = f.agents(ctx)
	}

	if d >= withSpotlight {
		s.known, s.knownOK = f.elsewhere(ctx)
		s.commands, _ = f.commands(ctx)
	}

	if d >= withPackages {
		s.receipts, s.receiptsOK = receiptsOf(ctx, f, e)
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	for _, a := range s.apps {
		s.judge(a)
	}

	s.lib = readLibrary(e, append(userLocations(e), systemLocations(e)...))
	s.ix = newIndex(e, s.apps, s.known)

	for _, en := range s.lib.entries {
		if c, ok := s.ix.claim(en); ok {
			s.claim(c)
		}
	}

	s.claimGroups()
	s.doubtNames()
	s.findCopies()

	return s, nil
}

func (s *survey) claim(c claim) {
	s.claims = append(s.claims, c)
	s.claimed[c.entry] = true
}

// signed is what the code signatures of the applications say.
type signed struct {
	// sigs holds the signature of every application whose own
	// signature could be read, by its path, with the groups of the
	// bundles inside it added.
	sigs map[string]signature
	// gaps are the applications with a bundle inside whose signature
	// could not be read: what that bundle is entitled to is unknown.
	gaps map[string]bool
}

// signatures reads the code signature of every application, several
// at a time. A link is read at the bundle it leads to: the
// application is installed, and may use what another one would
// otherwise take along. With nested set the bundles inside each
// application (extensions, helpers, login items) are read as well:
// the application groups an extension is entitled to are not always
// named by the application around it. The groups found there are
// added to the application's.
func signatures(ctx context.Context, f facts, apps []*app, nested bool) signed {
	// A job is one bundle to read, for the application at a path.
	type job struct{ app, path string }

	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		out  = signed{sigs: make(map[string]signature, len(apps)), gaps: make(map[string]bool)}
		more = make(map[string][]string)
		jobs = make(chan job)
	)

	for range min(maxWorkers, runtime.NumCPU()) {
		wg.Go(func() {
			for j := range jobs {
				sig, ok := f.signature(ctx, j.path)

				mu.Lock()

				switch {
				case j.app == "": // the application itself
					if ok {
						out.sigs[j.path] = sig
					}
				case ok:
					more[j.app] = append(more[j.app], sig.groups...)
				default:
					out.gaps[j.app] = true
				}

				mu.Unlock()
			}
		})
	}

	for _, a := range apps {
		if a.aliasOf != nil || (a.link && a.target == "") {
			continue // a shortcut to an application in the list, or a link to nowhere
		}

		jobs <- job{path: cmp.Or(a.target, a.path)}

		for _, inner := range a.bundles {
			if nested {
				jobs <- job{app: a.path, path: inner}
			}
		}
	}

	close(jobs)
	wg.Wait()

	out.settle(apps, more)

	return out
}

// settle files what was read under the applications it is about: the
// signature read at the target of a link is the link's, and a group
// only a bundle inside names is the application's around it, when
// that has a signature of its own to tell whose it is.
func (r signed) settle(apps []*app, more map[string][]string) {
	for _, a := range apps {
		if sig, ok := r.sigs[a.target]; ok && a.target != "" {
			delete(r.sigs, a.target)
			r.sigs[a.path] = sig
		}
	}

	for path, sig := range r.sigs {
		for _, group := range more[path] {
			if !slices.Contains(sig.groups, group) {
				sig.groups = append(sig.groups, group)
			}
		}

		r.sigs[path] = sig
	}
}

// unreadReason is why an application whose Info.plist could not be
// read is left alone, and what else is held back because of it.
const unreadReason = "broom could not read its Info.plist (it is broken, too large, or in the old text format, " +
	"which broom does not read), so it cannot tell which files are the application's. It is left alone, " +
	"and no leftovers of removed applications are offered while it is installed: one of them may be its own."

// applePrefix starts the bundle identifiers of Apple's own software.
const applePrefix = "com.apple."

// judge decides whether an application is offered, and says why not:
// what it is comes first, then what the configuration says, then the
// state it is in right now.
func (s *survey) judge(a *app) {
	if s.notOurs(a) {
		return
	}

	switch {
	case a.unread:
		a.block, a.reason = blockUnread, unreadReason
	case !s.cfg.Enabled(a.ruleID):
		a.block, a.reason = blockConfig, "Its rule "+a.ruleID+" is switched off in the configuration."
	case !s.cfg.Enabled(a.baseID):
		// A second copy took the number: the switch was written for the
		// application, and holds for every copy of it.
		a.block, a.reason = blockConfig, "The rule "+a.baseID+" of this application is switched off in the configuration."
	case s.cfg.Excludes(a.path):
		a.block, a.reason = blockConfig, "Excluded in the configuration."
	case s.depth > onDisk && !s.procsOK:
		a.running = "an application that may be running"
		a.block, a.reason = blockRunning,
			"The list of running processes is unavailable, so broom cannot tell whether it is running."
	case s.runs(a):
		a.block, a.reason = blockRunning, a.running+" is running. Quit it first, then scan again."
	case a.flagged:
		a.block, a.reason = blockFlagged, "It is locked in Finder (Get Info, Locked). Untick that first, then scan again."
	case a.locked:
		a.block, a.reason = blockLocked, "You have no right to move it: it belongs to another user, usually root. "+
			"Finder can move it to the Trash, and asks for the password."
	}
}

// notOurs reports whether an application is not broom's to offer at
// all, and notes why: it ships with macOS, or it is a link to a
// bundle that lies somewhere else.
func (s *survey) notOurs(a *app) bool {
	sig, signed := s.sigs[a.path]

	switch {
	case a.link && a.system:
		a.block, a.reason = blockSystem, "Part of macOS: it lives on the system volume."
	case a.aliasOf != nil:
		a.block, a.reason = blockLink, "A link to "+s.env.Tilde(a.aliasOf.path)+", which is in this list."
	case a.link:
		a.block, a.reason = blockLink, "A link to an application that lies somewhere else. "+
			"broom leaves the link, and what the application keeps, alone."
	case sig.platform:
		a.system = true
		a.block, a.reason = blockSystem, "Part of macOS: Apple signed it as a piece of the system."
	case s.depth > onDisk && !signed && !a.store && hasPrefixFold(a.id, applePrefix):
		// Apple's, not from the App Store, and nothing to tell it from
		// a piece of the system: left alone.
		a.system = true
		a.block, a.reason = blockSystem, "Apple's own, and its signature could not be read: treated as part of macOS."
	default:
		return false
	}

	return true
}

// owner describes the application to the process snapshot.
func (a *app) owner() core.App {
	return core.App{Name: a.name, BundleIDs: a.ids(), Bundles: []string{a.file()}}
}

// runs reports whether the application, or a helper from inside its
// bundle, is running, and remembers under which name.
func (s *survey) runs(a *app) bool {
	a.running = s.running.AnyApp([]core.App{a.owner()})

	return a.running != ""
}

// belongs reports whether an application group is the developer's of
// the application: it starts with the team identifier of the
// signature, or it is "group." followed by an identifier of the same
// developer.
func belongs(group string, a *app, sig signature) bool {
	if sig.team != "" && strings.HasPrefix(group, sig.team+".") {
		return true
	}

	rest, ok := strings.CutPrefix(group, "group.")
	if !ok || a.id == "" {
		return false
	}

	return strings.EqualFold(rest, a.id) || hasPrefixFold(rest, a.id+".") ||
		(vendor(a.id) != "" && (strings.EqualFold(rest, vendor(a.id)) || hasPrefixFold(rest, vendor(a.id)+".")))
}

// claimGroups attributes application group folders. A group is an
// application's when its signature entitles it to the group and the
// group is its developer's; every other installed application whose
// signature names the group shares it, an application that is a link
// included. When in doubt the group is someone else's as well: an
// application of the same developer of which a signature could not be
// read (its own, or that of a bundle inside it) may use the group,
// for all that is known.
func (s *survey) claimGroups() {
	users := make(map[string][]*app)

	for _, a := range s.apps {
		for _, group := range s.sigs[a.path].groups {
			users[group] = append(users[group], a)
		}
	}

	for _, en := range s.lib.entries {
		if !en.loc.groups || s.claimed[en] {
			continue
		}

		owners := users[en.name]
		if !slices.ContainsFunc(owners, func(a *app) bool { return belongs(en.name, a, s.sigs[a.path]) }) {
			continue
		}

		s.claim(claim{entry: en, kind: kindGroup, via: en.name, owners: owners, unsure: s.unread(owners)})
	}
}

// unread names the installed applications of the same developer as
// one of the owners of which not every signature could be read: their
// own, or that of a bundle inside them.
func (s *survey) unread(owners []*app) []*app {
	var out []*app

	for _, a := range s.apps {
		sig, read := s.sigs[a.path]
		if (read && !s.gaps[a.path]) || a.aliasOf != nil || slices.Contains(owners, a) {
			continue
		}

		if slices.ContainsFunc(owners, func(o *app) bool {
			return (vendor(a.id) != "" && vendor(o.id) == vendor(a.id)) ||
				(sig.team != "" && s.sigs[o.path].team == sig.team)
		}) {
			out = append(out, a)
		}
	}

	return out
}

// keeps reports whether a path lies inside something the application
// itself keeps: a bundle there (a helper in its data folder, the copy
// an updater staged in its cache) is part of the application, not
// another one.
func (s *survey) keeps(a *app, path string) bool {
	return slices.ContainsFunc(s.claims, func(c claim) bool {
		return slices.Contains(c.owners, a) && inside(path, c.entry.path)
	})
}

// doubtNames looks at the entries matched by name once more, now that
// it is known what each application keeps: an edition or a product of
// the same developer that Spotlight knows outside the Applications
// folders could have made a folder of that name as well.
func (s *survey) doubtNames() {
	for i, c := range s.claims {
		if c.kind != kindName || c.doubt != "" {
			continue
		}

		owner := c.owners[0]
		skip := func(path string) bool { return s.keeps(owner, path) }

		if other := s.ix.variantElsewhere(strings.ToLower(c.entry.name), owner, skip); other != "" {
			s.claims[i].doubt = sharedName(other)
		}
	}
}

// findCopies notes, for every application, the bundles with its
// identifier that Spotlight knows somewhere else: not the application
// itself, nothing inside it or inside what it keeps, and not another
// one in the list (two applications in the list share what they left
// already).
func (s *survey) findCopies() {
	for _, a := range s.apps {
		if a.id == "" {
			continue
		}

		for _, path := range s.known[strings.ToLower(a.id)] {
			if gone(path) {
				continue
			}

			if !s.ix.listed(path) && !sameFile(path, a.path) && !s.keeps(a, path) {
				a.copies = append(a.copies, path)
			}
		}
	}
}

// gone reports whether a path Spotlight lists is no longer on disk: its
// index can lag behind a deletion (rm -rf, another uninstaller), and a
// copy that is gone keeps nothing. A path that is there but cannot be
// read is not gone: it is still evidence of a copy.
func gone(path string) bool {
	_, err := os.Lstat(path)

	return errors.Is(err, fs.ErrNotExist)
}

// sameFile reports whether two paths lead to the same bundle.
func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}

	y, err := os.Stat(b)

	return err == nil && os.SameFile(x, y)
}
