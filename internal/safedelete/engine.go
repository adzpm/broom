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
}

// Engine validates and executes removals.
type Engine struct {
	env  env.Env
	deny *denylist

	// device reports the filesystem of an open or stat'ed entry. Tests
	// replace it to simulate a mount point.
	device func(*unix.Stat_t) uint64

	mu sync.Mutex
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

	for _, path := range o.exclusions {
		list = append(list, Protected{Path: path, Level: ProtectTree, Reason: reasonExcluded})
	}

	return &Engine{env: e, deny: newDenylist(list), device: devOf}
}

// Plan checks every item without changing anything. It runs the same
// validation Execute runs, so a dry run lists exactly what a real run
// would act on, as long as the disk does not change in between.
func (e *Engine) Plan(items []Item) []Check {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.deny.refresh()

	checks := make([]Check, 0, len(items))

	for _, it := range items {
		t, err := e.examine(it)
		if t != nil {
			t.close()
		}

		checks = append(checks, Check{Item: it, Err: err})
	}

	return checks
}

// Execute removes or trashes every item, one after another, and
// reports each result to progress (which may be nil) as it happens.
// Each item is validated again immediately before it is touched. The
// returned error is non-nil only when nothing could be attempted at
// all, for example when the removal log cannot be written.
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

	e.deny.refresh()

	results := make([]Result, 0, len(items))

	for _, it := range items {
		var res Result

		if ctx.Err() != nil {
			res = Result{Item: it, Outcome: OutcomeCanceled, Err: ctx.Err()}
		} else {
			res = e.dispose(ctx, it)
		}

		log.write(e.env.Now(), res)

		results = append(results, res)

		if progress != nil {
			progress(res)
		}
	}

	return results, nil
}

// dispose validates one item and acts on it.
func (e *Engine) dispose(ctx context.Context, it Item) Result {
	res := Result{Item: it}

	t, err := e.examine(it)
	if err != nil {
		res.Err = err
		res.Outcome = OutcomeRefused

		if errors.Is(err, ErrVanished) {
			res.Outcome = OutcomeSkipped
		} else if errors.Is(err, ErrNoAccess) {
			res.Outcome = OutcomeFailed
		}

		return res
	}

	defer t.close()

	if it.Finding.Disposal == core.DisposalTrash {
		dest, err := e.trash(t)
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

	var tally tally

	err = e.remove(ctx, t.dir, t.name, &t.st, t.rootDev, false, &tally)
	res.Freed = tally.bytes
	res.Entries = tally.entries

	if err != nil {
		res.Err = err
		res.Outcome = failedOrSkipped(err)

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

	err = e.deny.byName(f.Path, f.Disposal)
	if err != nil {
		return nil, err
	}

	// Symbolic links above the root are legitimate (the root may live
	// on another volume); resolve them once and work below the result.
	realRoot, err := filepath.EvalSymlinks(root.Path)
	if err != nil {
		return nil, classify(underlying(err))
	}

	anchor, rel := realRoot, strings.TrimPrefix(strings.TrimPrefix(f.Path, root.Path), "/")
	if f.Path == root.Path {
		anchor, rel = filepath.Dir(realRoot), filepath.Base(realRoot)
	}

	err = e.deny.byName(filepath.Join(anchor, rel), f.Disposal)
	if err != nil {
		return nil, err
	}

	err = e.deny.abovePath(anchor, f.Disposal)
	if err != nil {
		return nil, err
	}

	return e.open(anchor, rel, f)
}

// open walks from the anchor directory down to the parent of the
// entry, one component at a time, never following a symbolic link and
// never leaving the filesystem of the anchor.
func (e *Engine) open(anchor, rel string, f core.Finding) (*target, error) {
	dir, err := unix.Open(anchor, dirFlags, 0)
	if err != nil {
		return nil, classify(err)
	}

	var st unix.Stat_t

	err = unix.Fstat(dir, &st)
	if err != nil {
		_ = unix.Close(dir)

		return nil, classify(err)
	}

	t := &target{dir: dir, rootDev: e.device(&st)}

	comps := strings.Split(rel, "/")
	for _, comp := range comps[:len(comps)-1] {
		next, err := e.descend(t.dir, comp, t.rootDev, f.Disposal)
		if err != nil {
			t.close()

			return nil, err
		}

		_ = unix.Close(t.dir)
		t.dir = next
	}

	t.name = comps[len(comps)-1]

	err = e.checkEntry(t, f)

	// A dry run must not promise a Trash that is not there.
	if err == nil && f.Disposal == core.DisposalTrash {
		_, err = e.trashDir(t, false)
	}

	if err != nil {
		t.close()

		return nil, err
	}

	return t, nil
}

// descend opens the directory name inside dir and verifies it.
func (e *Engine) descend(dir int, name string, rootDev uint64, disposal core.Disposal) (int, error) {
	fd, err := openDir(dir, name)
	if err != nil {
		return -1, err
	}

	var st unix.Stat_t

	err = unix.Fstat(fd, &st)
	if err == nil && e.device(&st) != rootDev {
		err = ErrCrossDevice
	}

	if err == nil {
		err = e.deny.above(idOf(&st), disposal)
	}

	if err != nil {
		_ = unix.Close(fd)

		return -1, classify(err)
	}

	return fd, nil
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
