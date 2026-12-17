package safedelete

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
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
// the validation Restore runs, in the order Restore works in, and
// remembers what earlier items of the same plan do (the paths they
// take, the folders they bring back or make), so a dry run lists what
// a real run does. The checks come back in the order of the items.
func (e *Engine) PlanRestore(items []RestoreItem) []RestoreCheck {
	return e.planRestore(items, newClaims())
}

// Survey says where each trashed entry stands now, each on its own:
// whether it is still in the Trash, and whether it could be put back
// at its original path. It changes nothing. Unlike PlanRestore it does
// not treat the entries as one plan: two entries that want the same
// path are both reported as restorable, and an entry whose folder is
// in the Trash too is reported with ErrFolderInTrash.
func (e *Engine) Survey(entries []Trashed) []RestoreCheck {
	items := make([]RestoreItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, RestoreItem{Entry: entry})
	}

	return e.planRestore(items, nil)
}

// InRestoreOrder returns the items in the order a restore works in: a
// folder before the entries that were inside it, and otherwise as
// given. An entry trashed out of a folder that was trashed after it
// goes back into that folder, so the folder has to be back first.
func InRestoreOrder(items []RestoreItem) []RestoreItem {
	ordered := make([]RestoreItem, 0, len(items))
	for _, i := range restoreOrder(items) {
		ordered = append(ordered, items[i])
	}

	return ordered
}

// restoreOrder returns the indexes of the items in the order they are
// worked on: every item after the items whose original path lies
// above its own.
func restoreOrder(items []RestoreItem) []int {
	order := make([]int, 0, len(items))
	placed := make([]bool, len(items))
	at := make(map[string][]int, len(items))

	for i, it := range items {
		at[it.Entry.Path] = append(at[it.Entry.Path], i)
	}

	var place func(i int)

	place = func(i int) {
		if placed[i] {
			return
		}

		placed[i] = true

		// The items at the paths above this one, the highest first.
		for _, above := range pathsAbove(items[i].Entry.Path) {
			for _, j := range at[above] {
				place(j)
			}
		}

		order = append(order, i)
	}

	for i := range items {
		place(i)
	}

	return order
}

// pathsAbove returns the directories above a path, from the top down.
func pathsAbove(path string) []string {
	var above []string

	for dir := filepath.Dir(path); dir != path; path, dir = dir, filepath.Dir(dir) {
		above = append(above, dir)
	}

	slices.Reverse(above)

	return above
}

// restoreRun is what one plan or one run knows beyond the item in
// hand: the log, and in a dry run what its earlier items do.
type restoreRun struct {
	history History
	// live holds the entries the log has in the Trash, by their
	// original path: the folders among them are not made again as
	// empty ones.
	live map[string][]Trashed
	// moved holds every entry the log says was moved to the Trash, by
	// its original path, whatever became of it since: what stood at a
	// path at a given moment is told from these.
	moved map[string][]Trashed
	// claims is set in a dry run that is one plan.
	claims *claims
}

func newRestoreRun(history History, claims *claims) *restoreRun {
	run := &restoreRun{
		history: history, live: make(map[string][]Trashed), moved: make(map[string][]Trashed), claims: claims,
	}

	for _, logged := range history.Runs {
		for _, entry := range logged.Trashed {
			run.moved[entry.Path] = append(run.moved[entry.Path], entry)

			if entry.Restored == nil && !entry.Superseded {
				run.live[entry.Path] = append(run.live[entry.Path], entry)
			}
		}
	}

	return run
}

// stoodAt returns the entry of the log that stood at path when the
// entry inside left it: the first one moved to the Trash from that
// path after inside was. A folder trashed before inside was is an
// earlier folder of the same name, and one trashed after that first
// one is a later folder: inside was never in either. Without such an
// entry the log does not know what became of the folder inside was
// in.
func (r *restoreRun) stoodAt(path string, inside Trashed) (Trashed, bool) {
	var (
		first Trashed
		found bool
	)

	for _, entry := range r.moved[path] {
		if entry.line > inside.line && (!found || entry.line < first.line) {
			first, found = entry, true
		}
	}

	return first, found
}

// claim is what an earlier item of a dry run does at a path.
type claim struct {
	// entry is the trashed entry the item puts there; nil when the
	// item only makes a folder there.
	entry *Trashed
}

// claims are the paths the items of a dry run have taken so far. A
// path is found the way its volume compares names: on a volume that
// ignores letter case, in any case.
type claims struct {
	exact  map[string]claim
	folded map[string]string // lower case, to the path as claimed
}

func newClaims() *claims {
	return &claims{exact: make(map[string]claim), folded: make(map[string]string)}
}

func (c *claims) add(path string, what claim) {
	if c == nil {
		return
	}

	if _, taken := c.exact[path]; taken {
		return // the first claim stands: that is the one a real run finds there
	}

	c.exact[path] = what

	if _, taken := c.folded[strings.ToLower(path)]; !taken {
		c.folded[strings.ToLower(path)] = path
	}
}

// find looks a path up. dir is an open directory on the volume of the
// path, to ask how that volume compares names.
func (c *claims) find(path string, dir int) (claim, bool) {
	if c == nil {
		return claim{}, false
	}

	if what, ok := c.exact[path]; ok {
		return what, true
	}

	if caseSensitive(dir) {
		return claim{}, false
	}

	what, ok := c.exact[c.folded[strings.ToLower(path)]]

	return what, ok
}

// planRestore checks the items; claims, when not nil, collects what
// the items do as it goes.
func (e *Engine) planRestore(items []RestoreItem, claims *claims) []RestoreCheck {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.deny.refresh()
	e.hard.refresh()

	history, err := ReadHistory(e.env)
	run := newRestoreRun(history, claims)
	checks := make([]RestoreCheck, len(items))

	for _, i := range restoreOrder(items) {
		checks[i] = RestoreCheck{Item: items[i], Err: err}
		if err == nil {
			checks[i] = e.checkRestore(items[i], run)
		}
	}

	return checks
}

func (e *Engine) checkRestore(it RestoreItem, run *restoreRun) RestoreCheck {
	check := RestoreCheck{Item: it}

	entry, err := logged(run.history, it.Entry)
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

	dst, err := e.destination(entry, src, it.KeepBoth, false, run)
	if dst != nil {
		dst.close()

		check.Dest, check.Occupied, check.Create = dst.path(), dst.occupied, dst.made()
	}

	if err == nil {
		// What a later item of the plan finds: the entry at its path,
		// and the folders made for it.
		run.claims.add(check.Dest, claim{entry: &entry})

		for _, dir := range check.Create {
			run.claims.add(dir, claim{})
		}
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
	e.hard.refresh()

	run := newRestoreRun(history, nil)
	results := make([]RestoreResult, len(items))

	var stopped error // why the run stopped early, if it did

	// A folder goes back before the entries that were inside it. The
	// number an item has in the log is its place among the items.
	for _, seq := range restoreOrder(items) {
		it := items[seq]

		if stopped == nil && ctx.Err() != nil {
			stopped = ctx.Err()
		}

		var res RestoreResult

		if stopped != nil {
			res = RestoreResult{Item: it, Outcome: RestoreCanceled, Err: stopped}
		} else {
			res = e.putBack(it, run, log, seq)
		}

		if !errors.Is(res.Err, ErrLog) && log.restored(e.env.Now(), seq, res) != nil && stopped == nil {
			stopped = ErrLog
		}

		if errors.Is(res.Err, ErrLog) {
			stopped = ErrLog
		}

		results[seq] = res

		if progress != nil {
			progress(res)
		}
	}

	return results
}

// putBack validates one item and moves it.
func (e *Engine) putBack(it RestoreItem, run *restoreRun, log *removalLog, seq int) RestoreResult {
	res := RestoreResult{Item: it}

	fail := func(err error, moving bool) RestoreResult {
		res.Err = err
		res.Outcome = restoreOutcome(err, moving)

		return res
	}

	entry, err := logged(run.history, it.Entry)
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
	plan, err := e.destination(entry, src, it.KeepBoth, false, run)
	if err != nil {
		return fail(err, false)
	}

	plan.close()

	res.Dest, res.Created, err = e.moveBack(entry, src, it.KeepBoth, plan.path(), run, log, seq)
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
	entry Trashed, src *trashedEntry, keepBoth bool, announced string, run *restoreRun, log *removalLog, seq int,
) (string, []string, error) {
	// From here on the disk changes: say so first, with the path the
	// entry is about to get.
	err := log.restoreStart(e.env.Now(), seq, entry, announced)
	if err != nil {
		return "", nil, err
	}

	dst, err := e.destination(entry, src, keepBoth, true, run)
	if err != nil {
		if dst == nil {
			return "", nil, err
		}

		return "", dst.made(), err // what could not be taken away again
	}

	defer dst.close()

	// A name that turns out taken is given up for the next one, and
	// that one is announced before it is used.
	err = e.move(src, dst, keepBoth, run, func(dest string) error {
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
		err = e.hard.above(idOf(&st), core.DisposalTrash)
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
		next, _, _, err := e.descendIn(e.hard, dir, comp, core.DisposalTrash)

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
	case src.st.Ino != entry.Ino:
		return ErrReplaced
	case entry.Born == 0 && bornAt(&src.st) != 0:
		// The filesystem knows when the object was created and the log
		// line does not say: the inode number alone is not enough.
		return ErrNoIdentity
	case bornAt(&src.st) != entry.Born:
		return ErrReplaced
	case e.device(&src.st) != e.device(&dir):
		return ErrCrossDevice
	}

	return e.hard.itself(idOf(&src.st))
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
// create set it makes them. run has the log, and in a dry run what
// earlier items of the plan do.
//
// On an error the destination is returned closed, for what it says
// about the path: whether it is taken, and what is missing.
func (e *Engine) destination(
	entry Trashed, src *trashedEntry, keepBoth, create bool, run *restoreRun,
) (*restoreDest, error) {
	// The original path was allowed when the entry was trashed. It is
	// checked again as a destination: nothing is put into a directory
	// that nothing may touch. The user's exclusions are not part of
	// that check: an exclusion keeps broom from removing, and an entry
	// goes back to where it was even if that place is excluded now.
	//
	// The record of a cask goes back into its Caskroom as it left it
	// (see caskroom.go).
	hard := e.recordDenylist(e.hard, entry.Path, core.DisposalTrash)

	err := hard.byName(entry.Path, core.DisposalTrash)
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

	asked := core.Finding{Path: entry.Path, Disposal: core.DisposalTrash}

	err = denyResolvedIn(hard, asked, filepath.Join(realBase, rel))
	if err == nil {
		err = hard.abovePath(realBase, core.DisposalTrash)
	}

	if err != nil {
		return nil, err
	}

	// Missing directories are made inside the home directory only.
	walk := parentWalk{
		create: create && base == e.env.Home, note: !create && base == e.env.Home, run: run, entry: entry,
		deny: hard,
	}

	d, err := e.openParent(base, realBase, rel, walk)
	if err == nil {
		err = e.checkSides(d, src)
	}

	if err == nil {
		err = e.pickName(d, keepBoth, run)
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

// parentWalk says what a walk to the directory of a destination does
// about a directory that is missing.
type parentWalk struct {
	// create makes it; note records it for a dry run. With neither it
	// is the end of the walk: nothing is made outside the home.
	create, note bool
	run          *restoreRun
	// entry is the entry the walk is made for: a folder that is missing
	// is looked for in the Trash as the folder this entry was in.
	entry Trashed
	// deny is the denylist every directory on the way is checked
	// against: the hard one, or a cask record's (see caskroom.go).
	deny *denylist
}

// openParent walks from the base directory down to the directory the
// entry goes into, one component at a time, never following a
// symbolic link.
//
// A directory that is missing is first looked for in the Trash. If
// the log has it there, it is not made again as an empty one: either
// an earlier item of the same dry run brings it back, and the walk
// goes on inside it where it lies now, or the walk ends with a
// *FolderInTrashError that names it. When the Trash holds more than
// one folder of that path, it is the one the entry was in, by the
// log, not the most recent.
func (e *Engine) openParent(base, realBase, rel string, walk parentWalk) (*restoreDest, error) {
	dir, err := unix.Open(realBase, dirFlags, 0)
	if err != nil {
		return nil, classify(err)
	}

	comps := strings.Split(rel, "/")
	name := comps[len(comps)-1]
	d := &restoreDest{dir: dir, parent: filepath.Dir(filepath.Join(base, rel)), original: name, name: name}
	at := base

	for _, comp := range comps[:len(comps)-1] {
		at = filepath.Join(at, comp)

		next, made, err := e.enter(d, comp, at, walk)
		if err != nil {
			return d, err
		}

		if next < 0 {
			continue // a dry run: the directory is not there yet
		}

		// The descriptor of a directory that holds a new one is kept,
		// to take the new one away again if the entry does not arrive.
		if made {
			d.dirs = append(d.dirs, newDir{parent: d.dir, name: comp, path: at})
		} else {
			_ = unix.Close(d.dir)
		}

		d.dir, d.absent = next, false
	}

	return d, nil
}

// enter opens the directory comp, whose path is at, inside the
// directory the walk has reached. It returns -1 without an error when
// a dry run finds the directory missing and notes that it would be
// made, or that an earlier item makes it.
func (e *Engine) enter(d *restoreDest, comp, at string, walk parentWalk) (int, bool, error) {
	if !d.absent {
		next, _, _, err := e.descendIn(walk.deny, d.dir, comp, core.DisposalTrash)

		switch {
		case errors.Is(err, unix.ENOTDIR):
			return -1, false, fmt.Errorf("%w: %w", ErrNoParent, err)
		case !errors.Is(err, ErrVanished):
			return next, false, err
		}
	}

	// An earlier item of this dry run takes the path.
	if what, ok := walk.run.claims.find(at, d.dir); ok {
		if what.entry == nil {
			d.absent = true // a folder that item makes: nothing is in it yet

			return -1, false, nil
		}

		next, err := e.openClaimed(*what.entry)

		return next, false, err
	}

	// The folder is in the Trash: the real one goes back, not an
	// empty one in its place.
	if folder, ok := e.folderInTrash(walk.run, at, walk.entry); ok {
		return -1, false, &FolderInTrashError{Folder: folder}
	}

	switch {
	case walk.create:
		return e.makeDir(d.dir, comp)
	case walk.note:
		d.absent = true
		d.dirs = append(d.dirs, newDir{parent: -1, name: comp, path: at})

		return -1, false, nil
	default:
		return -1, false, ErrNoParent
	}
}

// openClaimed opens, for a dry run, the folder an earlier item of the
// plan brings back, where it lies now: in the Trash. What the dry run
// then finds inside is what the real run finds once the folder is
// back.
func (e *Engine) openClaimed(entry Trashed) (int, error) {
	src, err := e.openTrashed(entry)
	if err != nil {
		return -1, err
	}

	defer src.close()

	if !isDir(&src.st) {
		return -1, fmt.Errorf("%w: %w", ErrNoParent, unix.ENOTDIR)
	}

	fd, err := openDir(src.dir, src.name)
	if err != nil {
		return -1, err
	}

	var st unix.Stat_t

	if unix.Fstat(fd, &st) != nil || idOf(&st) != idOf(&src.st) {
		_ = unix.Close(fd)

		return -1, ErrReplaced
	}

	return fd, nil
}

// folderInTrash reports whether the log has a folder that was at path
// and is in the Trash now, and which entry of the log it is.
//
// The Trash may hold several folders that were at the same path one
// after another. The one the entry inside came out of is told by the
// log: the first entry moved to the Trash from that path after inside
// was (stoodAt). It is recognized wherever the log has it now by what
// it is, its inode and creation time: put back and trashed again, it
// is a later entry of the log and still the same folder. That folder
// is the answer when it is in the Trash, however many folders of the
// same path were trashed after it.
//
// When it is not there (it was removed by hand, the Trash was emptied
// of it, the log never had it), any folder of that path in the Trash
// still stands in the way: an empty one is not made in its place, and
// the most recent of them is named.
func (e *Engine) folderInTrash(run *restoreRun, path string, inside Trashed) (Trashed, bool) {
	inTrash := func(entry Trashed) bool {
		src, err := e.openTrashed(entry)
		if err != nil {
			return false
		}

		defer src.close()

		return isDir(&src.st)
	}

	if stood, ok := run.stoodAt(path, inside); ok {
		for _, entry := range run.live[path] {
			if entry.Ino == stood.Ino && entry.Born == stood.Born && inTrash(entry) {
				return entry, true
			}
		}
	}

	for _, entry := range run.live[path] {
		if inTrash(entry) {
			return entry, true
		}
	}

	return Trashed{}, false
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

	fd, _, _, err := e.descend(dir, name, core.DisposalTrash)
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
func (e *Engine) pickName(d *restoreDest, keepBoth bool, run *restoreRun) error {
	d.name, d.attempt = d.original, 1

	taken, err := e.taken(d, run)
	if err != nil || !taken {
		return err
	}

	d.occupied = true

	if !keepBoth {
		return ErrOccupied
	}

	return e.nextName(d, run)
}

// nextName moves on to the next numbered name that is free and that
// the denylist allows.
func (e *Engine) nextName(d *restoreDest, run *restoreRun) error {
	// A record of Homebrew under another name would be another cask.
	if _, ok := e.caskroomOf(d.path()); ok {
		return ErrOccupied
	}

	for d.attempt < maxRestoreNames {
		d.attempt++
		d.name = restoreName(d.original, d.attempt)

		err := e.hard.byName(d.path(), core.DisposalTrash)
		if err != nil {
			return err
		}

		taken, err := e.taken(d, run)
		if err != nil || !taken {
			return err
		}
	}

	return fmt.Errorf("%w: no free name next to it", ErrOccupied)
}

// taken reports whether the name the destination has now is in use:
// on disk, or by an earlier item of the same dry run.
func (e *Engine) taken(d *restoreDest, run *restoreRun) (bool, error) {
	if _, claimed := run.claims.find(d.path(), d.dir); claimed {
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
func (e *Engine) move(
	src *trashedEntry, dst *restoreDest, keepBoth bool, run *restoreRun, announce func(dest string) error,
) error {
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

			err = e.nextName(dst, run)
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
