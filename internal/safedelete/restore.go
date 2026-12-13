package safedelete

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
)

// maxRestoreNames bounds the search for a free name next to an
// original path that is taken.
const maxRestoreNames = 1000

// newDirMode is the mode asked for a directory that has to be
// recreated. The umask applies, so the result is the user's default.
const newDirMode = 0o777

// RestoreItem asks for one entry to be moved out of the Trash, back to
// where it was. Entry comes from ReadHistory.
type RestoreItem struct {
	Entry Trashed
	// KeepBoth decides what happens when something exists at the
	// original path now: with it the entry is put next to that under a
	// new name ("report 2.pdf"), without it the entry stays in the
	// Trash. Nothing is ever replaced, and two directories are never
	// merged.
	KeepBoth bool
}

// RestoreCheck is the verdict on one item without acting on it.
type RestoreCheck struct {
	Item RestoreItem
	// InTrash reports that the entry is in the Trash at the logged
	// path and is the object the log describes, whatever Err says
	// about putting it back.
	InTrash bool
	// Dest is the path the entry would get. It differs from the
	// original path when that is taken and KeepBoth is set.
	Dest string
	// Occupied reports that something exists at the original path.
	Occupied bool
	// Create lists the directories that are missing and would be made.
	Create []string
	// Err is nil when the engine would put the entry back.
	Err error
}

// RestoreOutcome is what happened to an item of a restore.
type RestoreOutcome string

const (
	// RestoreDone means moved out of the Trash, back to where it was
	// or next to what is there now.
	RestoreDone RestoreOutcome = "restored"
	// RestoreSkipped means nothing was done and nothing is wrong: the
	// entry is no longer in the Trash, or its original path is taken
	// and it was to stay in the Trash then.
	RestoreSkipped RestoreOutcome = "skipped"
	// RestoreRefused means the engine would not move the entry.
	RestoreRefused RestoreOutcome = "refused"
	// RestoreFailed means the system refused, or the move went wrong.
	RestoreFailed RestoreOutcome = "failed"
	// RestoreCanceled means the run was canceled before this item.
	RestoreCanceled RestoreOutcome = "canceled"
)

// RestoreResult is what happened to one item.
type RestoreResult struct {
	Item    RestoreItem
	Outcome RestoreOutcome
	// Dest is where the entry is now, for RestoreDone.
	Dest string
	// Created lists the directories that were made for the entry.
	Created []string
	// Err explains every outcome other than restored.
	Err error
}

// PlanRestore checks every item without changing anything. It runs
// the validation Restore runs, and remembers the names earlier items
// of the same plan take, so a dry run lists what a real run does.
func (e *Engine) PlanRestore(items []RestoreItem) []RestoreCheck {
	return e.planRestore(items, make(map[string]bool))
}

// Survey says where each trashed entry stands now, each on its own:
// whether it is still in the Trash, and whether it could be put back
// at its original path. It changes nothing. Unlike PlanRestore it does
// not treat the entries as one plan: two entries that want the same
// path are both reported as restorable.
func (e *Engine) Survey(entries []Trashed) []RestoreCheck {
	items := make([]RestoreItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, RestoreItem{Entry: entry})
	}

	return e.planRestore(items, nil)
}

// planRestore checks the items; claimed, when not nil, collects the
// paths the items take as it goes.
func (e *Engine) planRestore(items []RestoreItem, claimed map[string]bool) []RestoreCheck {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.deny.refresh()

	history, err := ReadHistory(e.env)
	checks := make([]RestoreCheck, 0, len(items))

	for _, it := range items {
		check := RestoreCheck{Item: it, Err: err}
		if err == nil {
			check = e.checkRestore(it, history, claimed)
		}

		checks = append(checks, check)
	}

	return checks
}

func (e *Engine) checkRestore(it RestoreItem, history History, claimed map[string]bool) RestoreCheck {
	check := RestoreCheck{Item: it}

	entry, err := logged(history, it.Entry)
	if err != nil {
		check.Err = err

		return check
	}

	src, err := e.openTrashed(entry)
	if err != nil {
		check.Err = err

		return check
	}

	defer src.close()

	check.InTrash = true

	dst, err := e.destination(entry, src, it.KeepBoth, false, claimed)
	if dst != nil {
		dst.close()

		check.Dest, check.Occupied, check.Create = dst.path(), dst.occupied, dst.made()
	}

	if err == nil && claimed != nil {
		claimed[fold(check.Dest)] = true
	}

	check.Err = err

	return check
}

// Restore moves every item out of the Trash, back to its original
// path, one after another, and reports each result to progress (which
// may be nil).
//
// An entry is put back only when the removal log says broom moved it
// to the Trash, it is still at the path the log names, and it is the
// same object. The move is a rename between two open directories that
// refuses to replace anything; no symbolic link is followed on either
// side. Every item is written to the removal log: a line before it is
// moved and another after, and a write that fails stops the run.
//
// The returned error is non-nil only when nothing could be attempted
// at all, for example when the log cannot be read or opened.
func (e *Engine) Restore(
	ctx context.Context, items []RestoreItem, progress func(RestoreResult),
) ([]RestoreResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	err := guard(e.env.Home)
	if err != nil {
		return nil, err
	}

	history, err := ReadHistory(e.env)
	if err != nil {
		return nil, err
	}

	log, err := openLog(e.env)
	if err != nil {
		return nil, err
	}

	defer func() { _ = log.Close() }()

	return e.restore(ctx, items, progress, history, log), nil
}

// restore is Restore with the log read and open.
func (e *Engine) restore(
	ctx context.Context, items []RestoreItem, progress func(RestoreResult), history History, log *removalLog,
) []RestoreResult {
	e.deny.refresh()

	results := make([]RestoreResult, 0, len(items))

	var stopped error // why the run stopped early, if it did

	for seq, it := range items {
		if stopped == nil && ctx.Err() != nil {
			stopped = ctx.Err()
		}

		var res RestoreResult

		if stopped != nil {
			res = RestoreResult{Item: it, Outcome: RestoreCanceled, Err: stopped}
		} else {
			res = e.putBack(it, history, log, seq)
		}

		if !errors.Is(res.Err, ErrLog) && log.restored(e.env.Now(), seq, res) != nil && stopped == nil {
			stopped = ErrLog
		}

		if errors.Is(res.Err, ErrLog) {
			stopped = ErrLog
		}

		results = append(results, res)

		if progress != nil {
			progress(res)
		}
	}

	return results
}

// putBack validates one item and moves it.
func (e *Engine) putBack(it RestoreItem, history History, log *removalLog, seq int) RestoreResult {
	res := RestoreResult{Item: it}

	fail := func(err error, moving bool) RestoreResult {
		res.Err = err
		res.Outcome = restoreOutcome(err, moving)

		return res
	}

	entry, err := logged(history, it.Entry)
	if err != nil {
		return fail(err, false)
	}

	src, err := e.openTrashed(entry)
	if err != nil {
		return fail(err, false)
	}

	defer src.close()

	// A first pass that changes nothing: what is refused is refused
	// before a line is written or a directory is made for it.
	plan, err := e.destination(entry, src, it.KeepBoth, false, nil)
	if err != nil {
		return fail(err, false)
	}

	plan.close()

	res.Dest, res.Created, err = e.moveBack(entry, src, it.KeepBoth, plan.path(), log, seq)
	if err != nil {
		res.Dest = ""

		return fail(err, true)
	}

	res.Outcome = RestoreDone

	return res
}

// moveBack moves a validated entry to its destination: it announces
// the move in the log, makes the directories that are missing, and
// renames. It returns the path the entry got, and the directories
// that were made and are still there.
func (e *Engine) moveBack(
	entry Trashed, src *trashedEntry, keepBoth bool, announced string, log *removalLog, seq int,
) (string, []string, error) {
	// From here on the disk changes: say so first, with the path the
	// entry is about to get.
	err := log.restoreStart(e.env.Now(), seq, entry, announced)
	if err != nil {
		return "", nil, err
	}

	dst, err := e.destination(entry, src, keepBoth, true, nil)
	if err != nil {
		if dst == nil {
			return "", nil, err
		}

		return "", dst.made(), err // what could not be taken away again
	}

	defer dst.close()

	// A name that turns out taken is given up for the next one, and
	// that one is announced before it is used.
	err = e.move(src, dst, keepBoth, func(dest string) error {
		if dest == announced {
			return nil
		}

		announced = dest

		return log.restoreStart(e.env.Now(), seq, entry, dest)
	})
	if err != nil {
		dst.undo()
	}

	return dst.path(), dst.made(), err
}

// restoreOutcome names the outcome an error stands for. An entry that
// is gone from the Trash, or whose place is taken, is skipped: there
// was nothing to do, or the user chose to leave it. What goes wrong
// once the move is under way is a failure; everything else is a
// refusal.
func restoreOutcome(err error, moving bool) RestoreOutcome {
	switch {
	case errors.Is(err, ErrNotInTrash), errors.Is(err, ErrOccupied):
		return RestoreSkipped
	case moving, errors.Is(err, ErrNoAccess):
		return RestoreFailed
	default:
		return RestoreRefused
	}
}

// logged returns the entry as the log has it. The engine acts on what
// the log says, not on what it is handed: an item that names nothing
// in the log, or names it differently, is refused.
func logged(history History, asked Trashed) (Trashed, error) {
	entry, ok := history.Find(asked.Run, asked.Seq)

	switch {
	case !ok, entry.Path != asked.Path, entry.TrashPath != asked.TrashPath:
		return Trashed{}, ErrNotLogged
	case entry.Restored != nil:
		return Trashed{}, ErrRestored
	case entry.Superseded:
		return Trashed{}, ErrSuperseded
	}

	return entry, nil
}

// trashedEntry is a validated entry in the Trash: an open descriptor
// of the Trash folder, the name of the entry there, and what it is.
type trashedEntry struct {
	dir  int
	name string
	st   unix.Stat_t
}

func (s *trashedEntry) close() {
	_ = unix.Close(s.dir)
}

// openTrashed finds the entry in the Trash and checks that it is the
// object the log describes. It changes nothing.
func (e *Engine) openTrashed(entry Trashed) (*trashedEntry, error) {
	if !cleanAbs(entry.Path) || !cleanAbs(entry.TrashPath) {
		return nil, ErrNotClean
	}

	if guard(entry.TrashPath) != nil || guard(entry.Path) != nil {
		return nil, ErrTestGuard
	}

	dir, err := e.openTrashDir(filepath.Dir(entry.TrashPath))
	if err != nil {
		return nil, err
	}

	src := &trashedEntry{dir: dir, name: filepath.Base(entry.TrashPath)}

	err = e.checkTrashed(src, entry)
	if err != nil {
		src.close()

		return nil, err
	}

	return src, nil
}

// openTrashDir opens a Trash folder the engine itself uses: the
// user's Trash, or <mount point>/.Trashes/<uid> of a volume that is
// mounted right now. Every directory on the way is opened without
// following a symbolic link. The Trash folder itself is opened for
// passing through only: its entries are named by the log, never
// listed, and the listing is what macOS guards.
func (e *Engine) openTrashDir(path string) (int, error) {
	parent, name := filepath.Dir(path), filepath.Base(path)

	if path != e.env.TrashDir() {
		mount := filepath.Dir(parent)

		if name != strconv.Itoa(e.env.UID) || filepath.Base(parent) != ".Trashes" ||
			(mount != e.env.Root && !inside(mount, e.env.Root)) {
			return -1, ErrNotTrash
		}

		return e.openVolumeTrash(mount, name)
	}

	home, err := e.openDirs(parent)
	if err != nil {
		return -1, err
	}

	defer func() { _ = unix.Close(home) }()

	trash, err := e.pass(home, name)
	if errors.Is(err, ErrVanished) {
		return -1, ErrNotInTrash
	}

	return trash, err
}

// openVolumeTrash opens .Trashes/<uid> on the volume mounted at
// mount. A volume that is not mounted leaves nothing at its mount
// point, or an empty directory that belongs to the volume above.
func (e *Engine) openVolumeTrash(mount, uid string) (int, error) {
	volume, err := e.openDirs(mount)
	if errors.Is(err, ErrVanished) {
		return -1, ErrNotMounted
	}

	if err != nil {
		return -1, err
	}

	defer func() { _ = unix.Close(volume) }()

	at, err := mountPoint(volume)
	if err != nil || at != mount {
		return -1, ErrNotMounted
	}

	// The shared .Trashes folder lets its users pass through and
	// nothing else.
	shared, err := e.pass(volume, ".Trashes")
	if errors.Is(err, ErrVanished) {
		return -1, ErrNotInTrash
	}

	if err != nil {
		return -1, err
	}

	defer func() { _ = unix.Close(shared) }()

	trash, err := e.pass(shared, uid)
	if errors.Is(err, ErrVanished) {
		return -1, ErrNotInTrash
	}

	return trash, err
}

// pass opens the directory name inside dir for passing through only,
// without following a symbolic link, and checks it against the
// denylist.
func (e *Engine) pass(dir int, name string) (int, error) {
	fd, err := openSearchOnly(dir, name)
	if err != nil {
		var st unix.Stat_t
		if unix.Fstatat(dir, name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil && isSymlink(&st) {
			return -1, ErrSymlinkInPath
		}

		return -1, classify(err)
	}

	var st unix.Stat_t

	err = unix.Fstat(fd, &st)
	if err == nil {
		err = e.deny.above(idOf(&st), core.DisposalTrash)
	}

	if err != nil {
		_ = unix.Close(fd)

		return -1, classify(err)
	}

	return fd, nil
}

// openDirs opens the directory at path, walking down from the home
// directory (or from the filesystem root of the environment for a
// path outside it) one component at a time, never through a symbolic
// link and never into a directory nothing may touch.
func (e *Engine) openDirs(path string) (int, error) {
	base, ok := e.base(path)
	if !ok {
		return -1, ErrBadRoot
	}

	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return -1, classify(underlying(err))
	}

	dir, err := unix.Open(realBase, dirFlags, 0)
	if err != nil {
		return -1, classify(err)
	}

	for _, comp := range splitPath(strings.TrimPrefix(path, base)) {
		next, _, err := e.descend(dir, comp, core.DisposalTrash)

		_ = unix.Close(dir)

		if err != nil {
			return -1, err
		}

		dir = next
	}

	return dir, nil
}

// checkTrashed verifies that the name in the Trash still stands for
// the object the log describes: the same inode on the volume of the
// Trash folder, created at the same moment. Device numbers are not
// compared with the log: they change between restarts.
func (e *Engine) checkTrashed(src *trashedEntry, entry Trashed) error {
	var dir unix.Stat_t

	err := unix.Fstat(src.dir, &dir)
	if err == nil {
		err = unix.Fstatat(src.dir, src.name, &src.st, unix.AT_SYMLINK_NOFOLLOW)
	}

	switch {
	case errors.Is(err, unix.ENOENT):
		return ErrNotInTrash
	case err != nil:
		return classify(err)
	case src.st.Ino != entry.Ino, entry.Born != 0 && bornAt(&src.st) != entry.Born:
		return ErrReplaced
	case e.device(&src.st) != e.device(&dir):
		return ErrCrossDevice
	}

	return e.deny.itself(idOf(&src.st))
}

// access reports whether entries can be added to or taken from the
// open directory dir.
func access(dir int) error {
	if readOnlyVolume(dir) {
		return fmt.Errorf("%w: the volume is read-only", ErrNoAccess)
	}

	return classify(unix.Faccessat(dir, ".", unix.W_OK, 0))
}

// restoreDest is where an entry is about to be put: an open
// descriptor of the directory, and the name to give the entry there.
type restoreDest struct {
	// dir is the open directory the entry goes into. In a dry run
	// with directories missing it is the nearest one that exists.
	dir int
	// parent is the path of the directory the entry goes into.
	parent string
	// original is the name the entry had; name is the one it gets,
	// which differs when the original is taken; attempt numbers the
	// names tried, from one.
	original, name string
	attempt        int
	occupied       bool
	// absent is set in a dry run when the directory is missing.
	absent bool
	// dirs are the directories that are missing (dry run) or were
	// made, top first. Each holds the open descriptor of its parent
	// while the item is in hand, so it can be taken away again by
	// descriptor.
	dirs []newDir
}

type newDir struct {
	parent int // -1 in a dry run
	name   string
	path   string
}

func (d *restoreDest) path() string {
	return filepath.Join(d.parent, d.name)
}

// made lists the directories that are missing or were made.
func (d *restoreDest) made() []string {
	if len(d.dirs) == 0 {
		return nil
	}

	paths := make([]string, 0, len(d.dirs))
	for _, dir := range d.dirs {
		paths = append(paths, dir.path)
	}

	return paths
}

func (d *restoreDest) close() {
	if d.dir >= 0 {
		_ = unix.Close(d.dir)
		d.dir = -1
	}

	for i := range d.dirs {
		if d.dirs[i].parent >= 0 {
			_ = unix.Close(d.dirs[i].parent)
			d.dirs[i].parent = -1
		}
	}
}

// undo takes away the directories that were made for an entry that
// did not arrive after all, deepest first. A directory that is not
// empty stays, and stays reported.
func (d *restoreDest) undo() {
	for len(d.dirs) > 0 {
		last := d.dirs[len(d.dirs)-1]

		if last.parent < 0 || unix.Unlinkat(last.parent, last.name, unix.AT_REMOVEDIR) != nil {
			return
		}

		_ = unix.Close(last.parent)
		d.dirs = d.dirs[:len(d.dirs)-1]
	}
}

// destination validates the original path of an entry as a place to
// put it and opens the directory it goes into. With create unset it
// changes nothing and reports the directories that are missing; with
// create set it makes them. claimed holds the paths earlier items of
// a dry run take.
//
// On an error the destination is returned closed, for what it says
// about the path: whether it is taken, and what is missing.
func (e *Engine) destination(
	entry Trashed, src *trashedEntry, keepBoth, create bool, claimed map[string]bool,
) (*restoreDest, error) {
	// The original path was allowed when the entry was trashed. It is
	// checked again as a destination: nothing is put into a directory
	// that nothing may touch.
	err := e.deny.byName(entry.Path, core.DisposalTrash)
	if err != nil {
		return nil, err
	}

	base, ok := e.base(entry.Path)
	if !ok {
		return nil, ErrBadRoot
	}

	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return nil, classify(underlying(err))
	}

	rel := strings.Trim(strings.TrimPrefix(entry.Path, base), "/")
	if rel == "" {
		return nil, ErrRootItself
	}

	err = e.denyResolved(core.Finding{Path: entry.Path, Disposal: core.DisposalTrash}, filepath.Join(realBase, rel))
	if err == nil {
		err = e.deny.abovePath(realBase, core.DisposalTrash)
	}

	if err != nil {
		return nil, err
	}

	// Missing directories are made inside the home directory only.
	d, err := e.openParent(base, realBase, rel, create && base == e.env.Home, !create && base == e.env.Home)
	if err == nil {
		err = e.checkSides(d, src)
	}

	if err == nil {
		err = e.pickName(d, keepBoth, claimed)
	}

	if err != nil {
		if d != nil {
			d.undo()
			d.close()
		}

		return d, err
	}

	return d, nil
}

// openParent walks from the base directory down to the directory the
// entry goes into, one component at a time, never following a
// symbolic link. A directory that is missing is made when create is
// set, noted when note is set, and is the end of it otherwise.
func (e *Engine) openParent(base, realBase, rel string, create, note bool) (*restoreDest, error) {
	dir, err := unix.Open(realBase, dirFlags, 0)
	if err != nil {
		return nil, classify(err)
	}

	comps := strings.Split(rel, "/")
	name := comps[len(comps)-1]
	d := &restoreDest{dir: dir, parent: filepath.Dir(filepath.Join(base, rel)), original: name, name: name}
	at := base

	for i, comp := range comps[:len(comps)-1] {
		at = filepath.Join(at, comp)

		next, _, err := e.descend(d.dir, comp, core.DisposalTrash)
		made := false

		switch {
		case errors.Is(err, ErrVanished) && note:
			// Nothing below a missing directory exists either.
			d.note(at, comps[i+1:len(comps)-1])

			return d, nil
		case errors.Is(err, ErrVanished) && create:
			next, made, err = e.makeDir(d.dir, comp)
		case errors.Is(err, ErrVanished):
			err = ErrNoParent
		case errors.Is(err, unix.ENOTDIR):
			err = fmt.Errorf("%w: %w", ErrNoParent, err)
		}

		if err != nil {
			return d, err
		}

		// The descriptor of a directory that holds a new one is kept,
		// to take the new one away again if the entry does not arrive.
		if made {
			d.dirs = append(d.dirs, newDir{parent: d.dir, name: comp, path: at})
		} else {
			_ = unix.Close(d.dir)
		}

		d.dir = next
	}

	return d, nil
}

// note records, for a dry run, that the directory at path is missing,
// and with it the ones named below it, each inside the one before.
func (d *restoreDest) note(path string, below []string) {
	d.absent = true
	d.dirs = append(d.dirs, newDir{parent: -1, name: filepath.Base(path), path: path})

	for _, name := range below {
		path = filepath.Join(path, name)
		d.dirs = append(d.dirs, newDir{parent: -1, name: name, path: path})
	}
}

// makeDir makes the directory name inside dir and opens it. It
// reports whether the directory is new: one that appeared meanwhile is
// used as it is, and is not the engine's to take away.
func (e *Engine) makeDir(dir int, name string) (int, bool, error) {
	err := unix.Mkdirat(dir, name, newDirMode)
	made := err == nil

	if err != nil && !errors.Is(err, unix.EEXIST) {
		return -1, false, classify(err)
	}

	fd, _, err := e.descend(dir, name, core.DisposalTrash)
	if err != nil {
		if made {
			_ = unix.Unlinkat(dir, name, unix.AT_REMOVEDIR)
		}

		return -1, false, err
	}

	return fd, made, nil
}

// checkSides makes sure the directory the entry goes into is on the
// volume the entry is on (an entry never changes volumes: it was
// trashed on its own, and is restored there), and that the entry can
// be taken from the Trash folder and added to that directory.
func (e *Engine) checkSides(d *restoreDest, src *trashedEntry) error {
	var st unix.Stat_t

	err := unix.Fstat(d.dir, &st)
	if err != nil {
		return classify(err)
	}

	if e.device(&st) != e.device(&src.st) {
		return ErrCrossDevice
	}

	err = access(src.dir)
	if err != nil {
		return err
	}

	return access(d.dir)
}

// pickName settles the name the entry gets: its own when that is
// free, the next free numbered one when it is taken and keepBoth is
// set. A taken name without keepBoth is ErrOccupied.
func (e *Engine) pickName(d *restoreDest, keepBoth bool, claimed map[string]bool) error {
	d.name, d.attempt = d.original, 1

	taken, err := e.taken(d, claimed)
	if err != nil || !taken {
		return err
	}

	d.occupied = true

	if !keepBoth {
		return ErrOccupied
	}

	return e.nextName(d, claimed)
}

// nextName moves on to the next numbered name that is free and that
// the denylist allows.
func (e *Engine) nextName(d *restoreDest, claimed map[string]bool) error {
	for d.attempt < maxRestoreNames {
		d.attempt++
		d.name = restoreName(d.original, d.attempt)

		err := e.deny.byName(d.path(), core.DisposalTrash)
		if err != nil {
			return err
		}

		taken, err := e.taken(d, claimed)
		if err != nil || !taken {
			return err
		}
	}

	return fmt.Errorf("%w: no free name next to it", ErrOccupied)
}

// taken reports whether the name the destination has now is in use:
// on disk, or by an earlier item of the same dry run.
func (e *Engine) taken(d *restoreDest, claimed map[string]bool) (bool, error) {
	if claimed[fold(d.path())] {
		return true, nil
	}

	if d.absent {
		return false, nil // nothing is inside a directory that is not there
	}

	var st unix.Stat_t

	err := unix.Fstatat(d.dir, d.name, &st, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return false, nil
	}

	return err == nil, classify(err)
}

// fold makes the paths of one plan comparable the way the default
// macOS volume compares names: without regard to letter case.
func fold(path string) string {
	return strings.ToLower(path)
}

// restoreName returns the name to try next to a taken one, the way
// Finder keeps both: "report 2.pdf", "report 3.pdf".
func restoreName(name string, attempt int) string {
	if attempt <= 1 {
		return name
	}

	ext := filepath.Ext(name)
	if ext == name {
		ext = "" // a dot file has no extension
	}

	return fmt.Sprintf("%s %d%s", strings.TrimSuffix(name, ext), attempt, ext)
}

// move renames the entry from the Trash to its destination, by
// descriptor on both sides and without replacing anything. Before
// each attempt it calls announce with the exact path the entry is
// about to get, and does not move when that fails.
func (e *Engine) move(src *trashedEntry, dst *restoreDest, keepBoth bool, announce func(dest string) error) error {
	for {
		err := announce(dst.path())
		if err != nil {
			return err
		}

		if e.beforeMove != nil {
			e.beforeMove()
		}

		err = renameExclAt(src.dir, src.name, dst.dir, dst.name)

		switch {
		case err == nil:
			return verifyMoved(src, dst)
		case errors.Is(err, unix.EEXIST), errors.Is(err, unix.ENOTEMPTY):
			// The name was taken at the last moment.
			dst.occupied = true

			if !keepBoth {
				return ErrOccupied
			}

			err = e.nextName(dst, nil)
			if err != nil {
				return err
			}
		case errors.Is(err, unix.ENOENT):
			return whatVanished(src)
		case errors.Is(err, unix.EXDEV):
			return ErrCrossDevice
		default:
			return classify(err)
		}
	}
}

// whatVanished tells which side of a move was gone: the entry in the
// Trash, or the directory it was heading for.
func whatVanished(src *trashedEntry) error {
	var st unix.Stat_t

	if errors.Is(unix.Fstatat(src.dir, src.name, &st, unix.AT_SYMLINK_NOFOLLOW), unix.ENOENT) {
		return ErrNotInTrash
	}

	return ErrNoParent
}

// verifyMoved makes sure that what arrived is what was checked. A
// name can change hands in the Trash between the check and the move;
// what was moved then is not the entry the user confirmed, and it is
// put back where it was.
func verifyMoved(src *trashedEntry, dst *restoreDest) error {
	var st unix.Stat_t

	// An entry that was moved and is gone again was taken by someone
	// else: there is nothing left to verify.
	arrived := unix.Fstatat(dst.dir, dst.name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil
	if !arrived || idOf(&st) == idOf(&src.st) {
		return nil
	}

	if renameExclAt(dst.dir, dst.name, src.dir, src.name) != nil {
		return fmt.Errorf("%w while it was being restored; what was moved instead is at %s",
			ErrReplaced, dst.path())
	}

	return fmt.Errorf("%w while it was being restored; nothing was moved", ErrReplaced)
}
