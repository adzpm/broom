// Package safedelete is the only place in broom that removes or moves
// files. Everything else describes what should go (a rule with its
// declared roots, a finding with the identity taken at scan time) and
// the engine decides whether it may, then does it.
//
// The engine never follows a symbolic link: it opens each directory
// between a rule root and an entry by file descriptor with O_NOFOLLOW,
// checks the device and the identity of what it opened, and removes
// entries relative to those descriptors. A path that changes between
// the scan and the removal is therefore either the same object the
// user confirmed, or it is refused.
package safedelete

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// dirFlags open a directory without following a symbolic link in the
// last component.
const dirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

// Item is one entry the caller wants gone: a finding together with the
// rule that declares where the finding may live.
type Item struct {
	Rule    core.Rule
	Finding core.Finding
}

// Outcome is what happened to an item.
type Outcome string

const (
	// OutcomeRemoved means removed permanently.
	OutcomeRemoved Outcome = "removed"
	// OutcomeTrashed means moved to the Trash.
	OutcomeTrashed Outcome = "trashed"
	// OutcomeSkipped means the entry was already gone; nothing was done.
	OutcomeSkipped Outcome = "skipped"
	// OutcomeRefused means the engine would not touch the entry.
	OutcomeRefused Outcome = "refused"
	// OutcomeFailed means the system refused, or only part of a directory went.
	OutcomeFailed Outcome = "failed"
	// OutcomeCanceled means the run was canceled before this item.
	OutcomeCanceled Outcome = "canceled"
)

// Check is the verdict on one item without acting on it.
type Check struct {
	Item Item
	// Err is nil when the engine would act on the item. ErrVanished
	// means it would be skipped; anything else means refused.
	Err error
}

// Result is what happened to one item.
type Result struct {
	Item    Item
	Outcome Outcome
	// Freed is the allocated size in bytes that left the disk, or that
	// moved to the Trash. It is an estimate: APFS clones share blocks.
	Freed int64
	// Entries is the number of filesystem entries removed or moved.
	Entries int64
	// TrashPath is where the entry went, for OutcomeTrashed.
	TrashPath string
	// Err explains every outcome other than removed and trashed.
	Err error
	// Removed and Left describe a directory that went only in part:
	// the entries directly inside it that are gone, and the entries
	// anywhere inside that stayed, with the reason. Both lists are
	// capped; RemovedMore and LeftMore count what did not fit.
	Removed     []string
	RemovedMore int
	Left        []Left
	LeftMore    int
	// Then says why the command that follows a move to the Trash
	// (core.Rule.Then) did not run or failed. It is nil when the
	// command ran, and when the item has none. The entry is in the
	// Trash either way.
	Then error
}

// Left is an entry inside a directory that could not be removed.
type Left struct {
	// Path is relative to the directory being removed.
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Engine validates and executes removals.
type Engine struct {
	env  env.Env
	deny *denylist
	// hard is the denylist without the user's exclusions. A restore
	// checks against it: an exclusion says "never remove from here",
	// and does not keep the user's own entry from coming back.
	hard *denylist

	// device reports the filesystem of an open or stat'ed entry. Tests
	// replace it to simulate a mount point.
	device func(*unix.Stat_t) uint64

	// beforeMove, when set, runs right before a restore moves an entry,
	// after every check. Tests use it to change the disk at the worst
	// moment.
	beforeMove func()

	mu sync.Mutex

	// look is set while Plan or Execute runs (under mu): what a look
	// through a directory reports to and stops on.
	look *looking
}

// Option configures an Engine.
type Option func(*options)

type options struct {
	exclusions []string
}

// WithExclusions adds paths the user never wants touched. They are
// protected like the hard denylist: neither they, nor anything below,
// nor any directory above them is removed.
func WithExclusions(paths []string) Option {
	return func(o *options) { o.exclusions = append(o.exclusions, paths...) }
}

// New builds an engine for the environment.
func New(e env.Env, opts ...Option) *Engine {
	var o options
	for _, opt := range opts {
		opt(&o)
	}

	list := HardDenylist(e.Root, e.Home)

	// A sandboxed environment gets the protections of the real machine
	// as well, so a wrong sandbox root cannot expose real data.
	if e.Root != "/" {
		if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
			list = append(list, HardDenylist("/", filepath.Clean(home))...)
		}
	}

	hard := newDenylist(list)

	for _, path := range o.exclusions {
		list = append(list, Protected{Path: path, Level: ProtectTree, Reason: reasonExcluded})
	}

	return &Engine{env: e, deny: newDenylist(list), hard: hard, device: devOf}
}

// Plan checks every item without changing anything. It runs the same
// validation Execute runs, so a dry run lists exactly what a real run
// would act on, as long as the disk does not change in between.
func (e *Engine) Plan(items []Item) []Check {
	return e.PlanWith(context.Background(), items, nil)
}

// PlanWith is Plan for a caller that shows progress and may stop
// waiting: before a directory is moved to the Trash the engine looks
// through all of it, which takes a while on a large one. progress (may
// be nil) gets the number of entries looked at so far; when ctx ends,
// the items not yet checked get its error.
func (e *Engine) PlanWith(ctx context.Context, items []Item, progress func(entries int)) []Check {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.look = &looking{ctx: ctx, progress: progress}
	defer func() { e.look = nil }()

	e.deny.refresh()

	checks := make([]Check, 0, len(items))

	for _, it := range items {
		if ctx.Err() != nil {
			checks = append(checks, Check{Item: it, Err: ctx.Err()})

			continue
		}

		if isCommand(it) {
			_, _, err := checkCommand(ctx, it)
			checks = append(checks, Check{Item: it, Err: err})

			continue
		}

		e.look.stores = e.deviceStores(it)
		t, err := e.examine(it)
		e.look.stores = nil

		if t != nil {
			t.close()
		}

		checks = append(checks, Check{Item: it, Err: err})
	}

	return checks
}

// Execute removes or trashes every item, one after another, and
// reports each result to progress (which may be nil) as it happens.
// Each item is validated again immediately before it is touched.
//
// Nothing is touched that the removal log cannot record: a line is
// written before an item is acted on and another after, and a write
// that fails stops the run. The returned error is non-nil only when
// nothing could be attempted at all, for example when the log cannot
// be opened.
func (e *Engine) Execute(ctx context.Context, items []Item, progress func(Result)) ([]Result, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	err := guard(e.env.Home)
	if err != nil {
		return nil, err
	}

	log, err := openLog(e.env)
	if err != nil {
		return nil, err
	}

	defer func() { _ = log.Close() }()

	e.look = &looking{ctx: ctx}
	defer func() { e.look = nil }()

	return e.execute(ctx, items, progress, log), nil
}

// execute is Execute with the log already open.
func (e *Engine) execute(ctx context.Context, items []Item, progress func(Result), log *removalLog) []Result {
	e.deny.refresh()

	results := make([]Result, 0, len(items))

	var stopped error // why the run stopped early, if it did

	for seq, it := range items {
		if stopped == nil && ctx.Err() != nil {
			stopped = ctx.Err()
		}

		var res Result

		switch {
		case stopped != nil:
			res = Result{Item: it, Outcome: OutcomeCanceled, Err: stopped}
		case isCommand(it):
			// Another program removes it: the command has its own lines
			// in the log, and the disk is not the engine's to touch.
			res = e.command(ctx, it, log, seq)
		default:
			res = e.dispose(ctx, it, log, seq)
		}

		res, stopped = e.record(ctx, res, log, seq, stopped)

		results = append(results, res)

		if progress != nil {
			progress(res)
		}
	}

	return results
}

// record writes the outcome of an item to the log, runs what follows a
// move to the Trash, and returns why the run stops, if it does.
func (e *Engine) record(ctx context.Context, res Result, log *removalLog, seq int, stopped error) (Result, error) {
	it := res.Item

	// The outcome is recorded even for an item that was not touched;
	// when the log itself is what failed, there is nowhere to say so. A
	// command has its own lines.
	if !isCommand(it) && !errors.Is(res.Err, ErrLog) && log.done(e.env.Now(), seq, res) != nil && stopped == nil {
		stopped = ErrLog
	}

	if errors.Is(res.Err, ErrLog) {
		stopped = ErrLog
	}

	// A program that did more than it was asked gets nothing more.
	if errors.Is(res.Err, core.ErrStopRun) && stopped == nil {
		stopped = res.Err
	}

	// What follows a move to the Trash runs once the move is done and
	// recorded, and never when the run has stopped.
	if res.Outcome == OutcomeTrashed && it.Rule.Then != nil && stopped == nil {
		res.Then = e.then(ctx, it, log, seq)

		if errors.Is(res.Then, ErrLog) {
			stopped = ErrLog
		}
	}

	return res, stopped
}

// dispose validates one item and acts on it.
func (e *Engine) dispose(ctx context.Context, it Item, log *removalLog, seq int) Result {
	res := Result{Item: it}

	if e.look != nil {
		e.look.stores = e.deviceStores(it)
		defer func() { e.look.stores = nil }()
	}

	t, err := e.examine(it)
	if err != nil {
		res.Err = err
		res.Outcome = OutcomeRefused

		switch {
		case errors.Is(err, ErrVanished):
			res.Outcome = OutcomeSkipped
		case errors.Is(err, ErrNoAccess):
			res.Outcome = OutcomeFailed
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			res.Outcome = OutcomeCanceled // stopped while looking through it
		}

		return res
	}

	defer t.close()

	if outcome, err := e.lastChecks(ctx, t, it); err != nil {
		res.Err = err
		res.Outcome = outcome

		return res
	}

	// From here on the disk changes: say so first. A move to the Trash
	// says where to, so it announces itself once the name is chosen.
	if it.Finding.Disposal == core.DisposalTrash {
		dest, err := e.trash(t, func(dest string) error {
			return log.start(e.env.Now(), seq, it, dest)
		})
		if err != nil {
			res.Err = err
			res.Outcome = failedOrSkipped(err)

			return res
		}

		res.Outcome = OutcomeTrashed
		res.TrashPath = dest
		res.Freed = it.Finding.Size
		res.Entries = 1

		return res
	}

	err = log.start(e.env.Now(), seq, it, "")
	if err != nil {
		res.Err = err
		res.Outcome = OutcomeFailed

		return res
	}

	return e.removeTarget(ctx, t, res)
}

// lastChecks asks the guard of the item's rule, if it has one,
// whether the entry may still go, and then makes sure the entry is
// still the one that was validated. It is the last thing before the
// disk changes. An error comes with the outcome it means.
func (e *Engine) lastChecks(ctx context.Context, t *target, it Item) (Outcome, error) {
	if it.Rule.Guard == nil {
		return "", nil
	}

	err := it.Rule.Guard(ctx, it.Finding)
	if err != nil {
		if ctx.Err() != nil {
			return OutcomeCanceled, fmt.Errorf("%w: %w", ErrGuard, err)
		}

		return OutcomeRefused, fmt.Errorf("%w: %w", ErrGuard, err)
	}

	// A guard may read whole files, which takes time: the name may
	// hold another entry by now. What goes is still the entry that was
	// validated and that the guard looked at, or nothing goes.
	err = e.checkEntry(t, it.Finding)

	switch {
	case err == nil:
		return "", nil
	case errors.Is(err, ErrVanished):
		return OutcomeSkipped, err
	default:
		return OutcomeRefused, err
	}
}

// removeTarget removes a validated entry for good and fills in what
// went and, for a directory that went only in part, what stayed.
func (e *Engine) removeTarget(ctx context.Context, t *target, res Result) Result {
	tally := newTally()

	err := e.remove(ctx, t.dir, t.name, &t.st, t.rootDev, "", tally)
	res.Freed = tally.bytes
	res.Entries = tally.entries

	if err != nil {
		res.Err = err
		res.Outcome = failedOrSkipped(err)
		res.Removed, res.RemovedMore = tally.removed, tally.removedMore
		res.Left, res.LeftMore = tally.left, tally.leftMore

		return res
	}

	res.Outcome = OutcomeRemoved

	return res
}

func failedOrSkipped(err error) Outcome {
	if errors.Is(err, ErrVanished) {
		return OutcomeSkipped
	}

	return OutcomeFailed
}

// target is a validated entry: an open descriptor of its parent
// directory, its name there, and what it was when it was checked.
type target struct {
	dir     int
	name    string
	st      unix.Stat_t
	rootDev uint64
	// path is where the entry really is: the resolved base directory
	// and the components below it, none of which is a link.
	path string
	// above are the directories opened on the way, from the base down
	// to the entry's parent, by identity.
	above []fileID
}

func (t *target) close() {
	_ = unix.Close(t.dir)
}

// examine validates an item and returns it opened and ready to act on.
// It changes nothing on disk.
func (e *Engine) examine(it Item) (*target, error) {
	f := it.Finding

	root, err := checkItem(it)
	if err != nil {
		return nil, err
	}

	err = guard(root.Path)
	if err != nil {
		return nil, err
	}

	// The record of a cask in a Caskroom is judged by a denylist of its
	// own (see caskroom.go), and only when the rule names exactly it.
	deny := e.deny

	if room, ok := e.caskroomOf(f.Path); ok {
		err = caskRecord(room, root, f)
		if err != nil {
			return nil, err
		}

		deny = e.recordDenylist(e.deny, f.Path, f.Disposal)
	}

	err = deny.byName(f.Path, f.Disposal)
	if err != nil {
		return nil, err
	}

	// Below the base directory (the home directory, or the filesystem
	// root for rules outside it) nothing is followed: neither a link
	// on the way to the rule root, nor the root itself, nor anything
	// between the root and the entry. Only the base is resolved, once.
	base, ok := e.base(root.Path)
	if !ok {
		return nil, ErrBadRoot
	}

	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return nil, classify(underlying(err))
	}

	rel := strings.Trim(strings.TrimPrefix(f.Path, base), "/")
	if rel == "" {
		return nil, ErrRootItself
	}

	err = denyResolvedIn(deny, f, filepath.Join(realBase, rel))
	if err != nil {
		return nil, err
	}

	err = deny.abovePath(realBase, f.Disposal)
	if err != nil {
		return nil, err
	}

	rootDepth := len(splitPath(root.Path)) - len(splitPath(base))

	return e.open(deny, realBase, rel, rootDepth, f)
}

// base returns the directory a rule root is reached from without
// following links: the home directory for roots inside it, the
// filesystem root of the environment for the others.
func (e *Engine) base(root string) (string, bool) {
	for _, b := range []string{e.env.Home, e.env.Root} {
		if root == b || inside(root, b) {
			return b, true
		}
	}

	return "", false
}

// denyResolvedIn checks a denylist against where the path really
// leads, links resolved. The walk below refuses links anyway; this is
// a second, independent answer, and it names the protection.
func denyResolvedIn(deny *denylist, f core.Finding, plain string) error {
	err := deny.byName(plain, f.Disposal)
	if err != nil {
		return err
	}

	parent, err := filepath.EvalSymlinks(filepath.Dir(f.Path))
	if err != nil {
		return nil //nolint:nilerr // a missing parent is reported by the walk as vanished
	}

	err = deny.byName(filepath.Join(parent, filepath.Base(f.Path)), f.Disposal)
	if err != nil {
		return err
	}

	return deny.abovePath(parent, f.Disposal)
}

// open walks from the base directory down to the parent of the entry,
// one component at a time, never following a symbolic link, and
// checks every directory on the way against the denylist given. From the
// rule root on (rootDepth components down) it also never leaves the
// filesystem of the root.
func (e *Engine) open(deny *denylist, base, rel string, rootDepth int, f core.Finding) (*target, error) {
	dir, err := unix.Open(base, dirFlags, 0)
	if err != nil {
		return nil, classify(err)
	}

	var st unix.Stat_t

	err = unix.Fstat(dir, &st)
	if err != nil {
		_ = unix.Close(dir)

		return nil, classify(err)
	}

	t := &target{dir: dir, rootDev: e.device(&st), path: filepath.Join(base, rel), above: []fileID{idOf(&st)}}

	comps := strings.Split(rel, "/")

	// The filesystem to stay on is the rule root's; for an entry that
	// is the root itself, its parent's.
	anchor := min(rootDepth, len(comps)-1)

	for depth, comp := range comps[:len(comps)-1] {
		next, dev, id, err := e.descendIn(deny, t.dir, comp, f.Disposal)
		if err == nil && depth+1 > anchor && dev != t.rootDev {
			_ = unix.Close(next)
			err = ErrCrossDevice
		}

		if err != nil {
			t.close()

			return nil, err
		}

		if depth+1 == anchor {
			t.rootDev = dev
		}

		_ = unix.Close(t.dir)
		t.dir = next
		t.above = append(t.above, id)
	}

	t.name = comps[len(comps)-1]

	err = e.checkTarget(t, filepath.Join(base, filepath.Dir(rel)), f)
	if err != nil {
		t.close()

		return nil, err
	}

	return t, nil
}

// checkTarget judges the entry itself, once the way down to it is
// open: that it is the one the scan saw, that it is not another
// installation of broom, that it is not a link into a tree nothing
// may enter, and what its volume allows. parent is the resolved path
// of the directory that holds it.
func (e *Engine) checkTarget(t *target, parent string, f core.Finding) error {
	err := e.checkEntry(t, f)
	if err == nil {
		err = e.otherInstallation(t.path)
	}

	if err == nil {
		err = e.checkLink(t, parent)
	}

	if err == nil {
		err = e.checkVolume(t, f.Disposal)
	}

	return err
}

// checkVolume makes a dry run agree with a real one about what the
// volume allows: nothing leaves a read-only volume, and nothing is
// promised a Trash that is not there.
func (e *Engine) checkVolume(t *target, disposal core.Disposal) error {
	if readOnlyVolume(t.dir) {
		return fmt.Errorf("%w: the volume is read-only", ErrNoAccess)
	}

	if disposal == core.DisposalTrash {
		dir, err := e.trashDir(t, false)
		if err != nil {
			return err
		}

		err = e.inTrash(t, dir)
		if err != nil {
			return err
		}

		// What the user may not move is refused before the whole
		// directory is looked through: that answer is cheap.
		err = e.checkMove(t)
		if err != nil {
			return err
		}

		return e.checkInside(t)
	}

	return nil
}

// descend opens the directory name inside dir, checks it against the
// denylist and reports its filesystem and its identity.
func (e *Engine) descend(dir int, name string, disposal core.Disposal) (int, uint64, fileID, error) {
	return e.descendIn(e.deny, dir, name, disposal)
}

// descendIn is descend against a given denylist.
func (e *Engine) descendIn(
	deny *denylist, dir int, name string, disposal core.Disposal,
) (int, uint64, fileID, error) {
	fd, err := openDir(dir, name)
	if err != nil {
		return -1, 0, fileID{}, err
	}

	var st unix.Stat_t

	err = unix.Fstat(fd, &st)
	if err == nil {
		err = deny.above(idOf(&st), disposal)
	}

	if err != nil {
		_ = unix.Close(fd)

		return -1, 0, fileID{}, classify(err)
	}

	return fd, e.device(&st), idOf(&st), nil
}

// checkEntry verifies that the entry is the one the scan saw.
func (e *Engine) checkEntry(t *target, f core.Finding) error {
	err := unix.Fstatat(t.dir, t.name, &t.st, unix.AT_SYMLINK_NOFOLLOW)
	if err != nil {
		return classify(err)
	}

	if stampOf(&t.st) != f.Stamp {
		return ErrChanged
	}

	if e.device(&t.st) != t.rootDev {
		return ErrCrossDevice
	}

	return e.deny.itself(idOf(&t.st))
}

// openDir opens a subdirectory without following a symbolic link.
func openDir(dir int, name string) (int, error) {
	fd, err := unix.Openat(dir, name, dirFlags, 0)
	if err == nil {
		return fd, nil
	}

	// O_NOFOLLOW reports a symbolic link as ELOOP on Darwin and as
	// ENOTDIR on Linux; ask what the name is to tell the user.
	var st unix.Stat_t
	if unix.Fstatat(dir, name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil && isSymlink(&st) {
		return -1, ErrSymlinkInPath
	}

	return -1, classify(err)
}

// checkItem validates everything that can be judged from the item
// alone and returns the root that covers the path.
func checkItem(it Item) (core.Root, error) {
	f := it.Finding

	// A rule that only lists what it finds lets nothing go, whatever
	// its roots and its findings say: this comes before anything else.
	if it.Rule.Disposal == core.DisposalNone {
		return core.Root{}, ErrBadDisposal
	}

	if !cleanAbs(f.Path) {
		return core.Root{}, ErrNotClean
	}

	if it.Rule.RequiresAdmin {
		return core.Root{}, ErrRequiresAdmin
	}

	if f.Disposal != core.DisposalPermanent && f.Disposal != core.DisposalTrash {
		return core.Root{}, ErrBadDisposal
	}

	// A finding is never treated more harshly than its rule allows.
	if it.Rule.Disposal == core.DisposalTrash && f.Disposal != core.DisposalTrash {
		return core.Root{}, ErrBadDisposal
	}

	if f.Stamp.IsZero() {
		return core.Root{}, ErrNoStamp
	}

	for _, root := range it.Rule.Roots {
		if !cleanAbs(root.Path) {
			return core.Root{}, ErrBadRoot
		}

		if f.Path == root.Path {
			if !root.AllowSelf {
				return core.Root{}, ErrRootItself
			}

			return root, nil
		}

		if inside(f.Path, root.Path) {
			if !root.Declares(strings.TrimPrefix(strings.TrimPrefix(f.Path, root.Path), "/")) {
				return core.Root{}, ErrNotDeclared
			}

			return root, nil
		}
	}

	return core.Root{}, ErrOutsideRoot
}

// cleanAbs reports whether path is absolute, clean and free of NUL bytes.
func cleanAbs(path string) bool {
	return path != "" && filepath.IsAbs(path) && filepath.Clean(path) == path &&
		!strings.ContainsRune(path, 0)
}

// inside reports whether path lies strictly below dir. Both are clean.
func inside(path, dir string) bool {
	if dir == "/" {
		return path != "/"
	}

	return strings.HasPrefix(path, dir+"/")
}

// underlying unwraps the *fs.PathError that filepath functions return.
func underlying(err error) error {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err
	}

	return err
}

// guard stops a test binary from ever acting outside the temporary
// directory, whatever a test passes in by mistake.
func guard(path string) error {
	if !testing.Testing() {
		return nil
	}

	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return ErrTestGuard
	}

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		// A path that does not exist cannot be acted on; judge it by name.
		resolved = path
	}

	if !inside(resolved, tmp) {
		return ErrTestGuard
	}

	return nil
}
