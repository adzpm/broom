// Package history is what the undo command and the undo screen both
// say about the removal log: which runs moved entries to the Trash,
// and where each of those entries stands now. It reads; putting an
// entry back is the engine's work (safedelete.Engine.Restore).
package history

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/why"
)

// Errors of looking something up in the history.
var (
	// ErrNoRun: no run has the identifier.
	ErrNoRun = errors.New("no run with that identifier moved anything to the Trash")
	// ErrManyRuns: the identifier is the beginning of several runs.
	ErrManyRuns = errors.New("several runs begin with that identifier")
)

// State is where a trashed entry stands now.
type State string

// The states of an entry. Only the first three are offered for
// restoring.
const (
	// StateInTrash: in the Trash, and its original path is free.
	StateInTrash State = "in_trash"
	// StateOccupied: in the Trash, and something else is at its
	// original path. It can be put next to that under a new name.
	StateOccupied State = "occupied"
	// StateWithFolder: in the Trash, and so is the folder it was in.
	// It can be put back, after that folder: a restore brings the
	// folder back first, with everything in it.
	StateWithFolder State = "with_folder"
	// StateBlocked: in the Trash, and it cannot be put back: its folder
	// is gone outside the home directory, the path is protected now.
	StateBlocked State = "blocked"
	// StateGone: no longer in the Trash (emptied, or taken out by hand).
	StateGone State = "gone"
	// StateReplaced: another object has its name in the Trash.
	StateReplaced State = "replaced"
	// StateNotMounted: the volume whose Trash holds it is not mounted.
	StateNotMounted State = "not_mounted"
	// StateRestored: broom put it back already.
	StateRestored State = "restored"
	// StateSuperseded: a later run trashed the same object again.
	StateSuperseded State = "superseded"
	// StateUnknown: the engine could not look.
	StateUnknown State = "unknown"
)

// Entry is a trashed entry of the log with the engine's verdict on it.
type Entry struct {
	safedelete.Trashed

	// Check is what the engine says about putting the entry back at
	// its original path, on its own.
	Check safedelete.RestoreCheck
	// Pulled is set in a plan on a folder nobody chose: it is in the
	// Trash, a chosen entry was inside it, and it goes back first.
	Pulled bool
}

// State classifies the entry.
func (e Entry) State() State {
	err := e.Check.Err

	switch {
	case err == nil:
		return StateInTrash
	case e.Check.InTrash && errors.Is(err, safedelete.ErrOccupied):
		return StateOccupied
	case e.Check.InTrash && errors.Is(err, safedelete.ErrFolderInTrash):
		return StateWithFolder
	case e.Check.InTrash:
		return StateBlocked
	case errors.Is(err, safedelete.ErrRestored):
		return StateRestored
	case errors.Is(err, safedelete.ErrSuperseded):
		return StateSuperseded
	case errors.Is(err, safedelete.ErrNotInTrash):
		return StateGone
	case errors.Is(err, safedelete.ErrReplaced):
		return StateReplaced
	case errors.Is(err, safedelete.ErrNotMounted):
		return StateNotMounted
	default:
		return StateUnknown
	}
}

// Restorable reports whether the entry may be offered for restoring.
func (e Entry) Restorable() bool {
	state := e.State()

	return state == StateInTrash || state == StateOccupied || state == StateWithFolder
}

// InTrash reports whether the entry is still in the Trash.
func (e Entry) InTrash() bool { return e.Check.InTrash }

// Why is Reason in the language in force, for what is shown to a
// person; Reason stays in English, for JSON.
func (e Entry) Why() string {
	switch e.State() {
	case StateInTrash:
		return ""
	case StateRestored:
		return i18n.T("history.restored")
	case StateWithFolder:
		return i18n.T("history.with_folder")
	case StateBlocked:
		return i18n.T("history.blocked", "reason", why.Explain(e.Check.Err))
	case StateOccupied, StateGone, StateReplaced, StateNotMounted, StateSuperseded, StateUnknown:
		return why.Explain(e.Check.Err)
	default:
		return why.Explain(e.Check.Err)
	}
}

// Reason says in a few words why the entry is not simply restorable;
// empty when it is.
func (e Entry) Reason() string {
	switch e.State() {
	case StateInTrash:
		return ""
	case StateRestored:
		return "restored already"
	case StateWithFolder:
		return "its folder is in the Trash too and is restored first"
	case StateBlocked:
		return "in the Trash, cannot be put back: " + safedelete.Explain(e.Check.Err)
	case StateOccupied, StateGone, StateReplaced, StateNotMounted, StateSuperseded, StateUnknown:
		return safedelete.Explain(e.Check.Err)
	default:
		return safedelete.Explain(e.Check.Err)
	}
}

// RestoredAs is the path the entry was given when it was put back
// under a new name; empty when it went back to its original path, or
// was not restored.
func (e Entry) RestoredAs() string {
	if e.Restored == nil || e.Restored.To == e.Path {
		return ""
	}

	return e.Restored.To
}

// Run is one run of broom that moved entries to the Trash.
type Run struct {
	ID      string
	Time    time.Time
	Modules []string
	// Entries are what the run trashed, in the order it did.
	Entries []Entry
	// Removed are what the same run removed for good. They cannot be
	// restored, and are never offered.
	Removed []safedelete.Removed
}

// Module names the modules of the run in one word.
func (r Run) Module() string {
	return strings.Join(r.Modules, "+")
}

// Size is the total size of what the run trashed.
func (r Run) Size() int64 {
	var size int64
	for _, e := range r.Entries {
		size += e.Size
	}

	return size
}

// InTrash counts the entries of the run that are still in the Trash.
func (r Run) InTrash() (int, int64) {
	var (
		count int
		size  int64
	)

	for _, e := range r.Entries {
		if e.InTrash() {
			count++
			size += e.Size
		}
	}

	return count, size
}

// Restorable returns the entries of the run that may be offered.
func (r Run) Restorable() []Entry {
	var out []Entry

	for _, e := range r.Entries {
		if e.Restorable() {
			out = append(out, e)
		}
	}

	return out
}

// Overview is the removal log as an undo sees it.
type Overview struct {
	// Runs are the runs that moved something to the Trash, most recent
	// first.
	Runs []Run
	// PermanentOnly counts the runs that only removed files for good.
	PermanentOnly int
	// Snapshots are the local snapshots runs removed, for good, most
	// recent first. They cannot be brought back, and are never offered.
	Snapshots []safedelete.RemovedSnapshot
	// Newest is the most recent run that took anything off the disk,
	// whether it moved it to the Trash or removed it for good.
	Newest Newest
	// Unread counts the lines of the log that were not understood.
	Unread int
}

// Newest names the most recent run of the log.
type Newest struct {
	ID   string
	Time time.Time
	// Trashed tells whether that run moved anything to the Trash, and
	// Snapshots whether it removed local snapshots.
	Trashed, Snapshots bool
}

// Load reads the removal log and asks the engine where each trashed
// entry stands. It changes nothing.
func Load(e env.Env, engine *safedelete.Engine) (Overview, error) {
	logged, err := safedelete.ReadHistory(e)
	if err != nil {
		return Overview{}, err
	}

	o := Overview{Unread: logged.Unread}

	if len(logged.Runs) > 0 {
		newest := logged.Runs[0]
		o.Newest = Newest{
			ID: newest.ID, Time: newest.Time, Trashed: len(newest.Trashed) > 0, Snapshots: len(newest.Snapshots) > 0,
		}
	}

	var all []safedelete.Trashed

	for _, run := range logged.Runs {
		all = append(all, run.Trashed...)
	}

	checks := engine.Survey(all)
	next := 0

	for _, run := range logged.Runs {
		for _, snap := range slices.Backward(run.Snapshots) {
			o.Snapshots = append(o.Snapshots, snap)
		}

		if len(run.Trashed) == 0 {
			if len(run.Removed) > 0 {
				o.PermanentOnly++
			}

			continue
		}

		out := Run{ID: run.ID, Time: run.Time, Modules: run.Modules, Removed: run.Removed}

		for _, entry := range run.Trashed {
			out.Entries = append(out.Entries, Entry{Trashed: entry, Check: checks[next]})
			next++
		}

		o.Runs = append(o.Runs, out)
	}

	return o, nil
}

// NoAccess reports whether the engine was kept from looking into a
// Trash folder (file permissions, or macOS privacy protection), so
// that some entries could not be checked.
func (o Overview) NoAccess() bool {
	for _, run := range o.Runs {
		for _, entry := range run.Entries {
			if !entry.InTrash() && errors.Is(entry.Check.Err, safedelete.ErrNoAccess) {
				return true
			}
		}
	}

	return false
}

// Find returns the run with the given identifier, or the only run
// whose identifier begins with it.
func (o Overview) Find(id string) (Run, error) {
	var found []Run

	for _, run := range o.Runs {
		if run.ID == id {
			return run, nil
		}

		if id != "" && strings.HasPrefix(run.ID, id) {
			found = append(found, run)
		}
	}

	switch len(found) {
	case 0:
		return Run{}, fmt.Errorf("%w: %q", ErrNoRun, id)
	case 1:
		return found[0], nil
	default:
		return Run{}, fmt.Errorf("%w: %q", ErrManyRuns, id)
	}
}

// ByPath returns the entry that was trashed from the original path:
// the most recent one that can be restored or, when none can, the
// most recent one.
func (o Overview) ByPath(path string) (Entry, bool) {
	var (
		fallback Entry
		found    bool
	)

	for _, run := range o.Runs {
		for _, entry := range run.Entries {
			if entry.Path != path {
				continue
			}

			if entry.Restorable() {
				return entry, true
			}

			if !found {
				fallback, found = entry, true
			}
		}
	}

	return fallback, found
}

// RemovedForGood reports whether the log says the path was removed
// permanently, and when.
func RemovedForGood(e env.Env, path string) (time.Time, bool) {
	logged, err := safedelete.ReadHistory(e)
	if err != nil {
		return time.Time{}, false
	}

	for _, run := range logged.Runs {
		for _, gone := range run.Removed {
			if gone.Path == path {
				return run.Time, true
			}
		}
	}

	return time.Time{}, false
}

// ErrPulledForNothing is the verdict of a plan on a folder nobody
// chose, which would go back only because a chosen entry was inside
// it, when that entry cannot be restored after all: the folder is not
// put back for its own sake.
var ErrPulledForNothing = errors.New(
	"nobody asked for this folder, and the entry it would be restored for cannot be restored")

// Plan is what a restore of some entries does, in the order it does
// it.
type Plan struct {
	// Entries are the chosen entries in the order they are restored:
	// a folder before what was inside it. A folder that is in the
	// Trash and held a chosen entry is among them, marked Pulled:
	// the entry goes back into the real folder, never into an empty
	// one made in its place.
	Entries []Entry
	// Checks are the engine's verdicts on Entries, one for one, as
	// parts of one plan. A folder that was pulled in and turned out to
	// be of no use (none of the entries it was pulled in for can be
	// restored) has ErrPulledForNothing here, and stays in the Trash.
	Checks []safedelete.RestoreCheck

	// needs says, for every folder that was pulled in, which entries
	// of the plan could not go back without it.
	needs map[string][]string
}

// entryKey names an entry of the log.
func entryKey(entry safedelete.Trashed) string {
	return entry.Run + "/" + strconv.Itoa(entry.Seq)
}

// Items returns what the engine would act on: the items of the plan
// it accepts, in order.
func (p Plan) Items() []safedelete.RestoreItem {
	var items []safedelete.RestoreItem

	for _, check := range p.Checks {
		if check.Err == nil {
			items = append(items, check.Item)
		}
	}

	return items
}

// Alone returns the folders of the plan that were pulled in and are
// back, while none of the entries they were pulled in for is: a
// folder restored for nothing. back says of an entry of the plan
// whether it is restored, or would be.
//
// A plan has none: it leaves such a folder in the Trash. After a
// restore there can be one all the same, when the folder went back
// and the entry behind it was then refused (it changed in between).
func (p Plan) Alone(back func(Entry) bool) []Entry {
	byKey := make(map[string]Entry, len(p.Entries))
	for _, entry := range p.Entries {
		byKey[entryKey(entry.Trashed)] = entry
	}

	// wanted tells whether an entry that is back was asked for, or is
	// a folder that something asked for and back went into.
	var wanted func(key string, seen map[string]bool) bool

	wanted = func(key string, seen map[string]bool) bool {
		entry, ok := byKey[key]
		if !ok || seen[key] || !back(entry) {
			return false
		}

		if !entry.Pulled {
			return true
		}

		seen[key] = true

		return slices.ContainsFunc(p.needs[key], func(inner string) bool { return wanted(inner, seen) })
	}

	var alone []Entry

	for _, entry := range p.Entries {
		if entry.Pulled && back(entry) && !wanted(entryKey(entry.Trashed), make(map[string]bool)) {
			alone = append(alone, entry)
		}
	}

	return alone
}

// planner builds a plan: the chosen entries, the folders that join
// them, and the folders that are sent away again.
type planner struct {
	overview Overview
	keepBoth bool
	entries  map[string]Entry
	items    []safedelete.RestoreItem
	needs    map[string][]string
	// dropped are the folders that were pulled in for nothing, with the
	// verdict that says so. They are not pulled in a second time.
	dropped map[string]safedelete.RestoreCheck
	// held are the verdicts on the entries that waited for a dropped
	// folder, from the plan that still had it: why they cannot go back
	// even with their folder.
	held map[string]safedelete.RestoreCheck
}

// add takes an entry into the plan, once.
func (p *planner) add(entry Entry) bool {
	key := entryKey(entry.Trashed)
	if _, known := p.entries[key]; known {
		return false
	}

	p.entries[key] = entry
	p.items = append(p.items, safedelete.RestoreItem{Entry: entry.Trashed, KeepBoth: p.keepBoth})

	return true
}

// pull takes into the plan the folders its entries wait for, and
// reports whether there were any.
func (p *planner) pull(checks []safedelete.RestoreCheck) bool {
	grown := false

	for _, check := range checks {
		var missing *safedelete.FolderInTrashError

		if !errors.As(check.Err, &missing) {
			continue
		}

		folder, ok := p.overview.entry(missing.Folder)
		if !ok {
			continue
		}

		key := entryKey(folder.Trashed)
		if _, sent := p.dropped[key]; sent {
			continue
		}

		if inner := entryKey(check.Item.Entry); !slices.Contains(p.needs[key], inner) {
			p.needs[key] = append(p.needs[key], inner)
		}

		folder.Pulled = true
		grown = p.add(folder) || grown
	}

	return grown
}

// plan is the plan as it stands: the entries in the order of the
// items, with the engine's verdicts.
func (p *planner) plan(checks []safedelete.RestoreCheck) Plan {
	plan := Plan{Checks: checks, Entries: make([]Entry, 0, len(p.items)), needs: p.needs}
	for _, it := range p.items {
		plan.Entries = append(plan.Entries, p.entries[entryKey(it.Entry)])
	}

	return plan
}

// drop sends away the folders that were pulled in for nothing, and
// reports whether there were any. What the plan said about them, and
// about the entries that waited for them, is kept: it is the reason
// those entries stay in the Trash.
func (p *planner) drop(plan Plan) bool {
	accepted := make(map[string]bool, len(plan.Checks))
	for _, check := range plan.Checks {
		accepted[entryKey(check.Item.Entry)] = check.Err == nil
	}

	alone := plan.Alone(func(entry Entry) bool { return accepted[entryKey(entry.Trashed)] })
	if len(alone) == 0 {
		return false
	}

	for _, folder := range alone {
		key := entryKey(folder.Trashed)

		p.dropped[key] = safedelete.RestoreCheck{
			Item:    safedelete.RestoreItem{Entry: folder.Trashed, KeepBoth: p.keepBoth},
			InTrash: true, Err: ErrPulledForNothing,
		}

		for i, check := range plan.Checks {
			if inner := entryKey(check.Item.Entry); slices.Contains(p.needs[key], inner) && check.Err != nil {
				p.held[inner] = plan.Checks[i]
			}
		}

		p.items = slices.DeleteFunc(p.items, func(it safedelete.RestoreItem) bool { return entryKey(it.Entry) == key })
	}

	return true
}

// settled is the plan once nothing joins it and nothing leaves it,
// with the folders that were sent away listed where they would have
// gone, and each entry that waited for one given the reason it has
// even with its folder.
func (p *planner) settled(checks []safedelete.RestoreCheck) Plan {
	if len(p.dropped) == 0 {
		return p.plan(checks)
	}

	verdicts := make(map[string]safedelete.RestoreCheck, len(checks)+len(p.dropped))

	for _, check := range checks {
		key := entryKey(check.Item.Entry)
		verdicts[key] = check

		var missing *safedelete.FolderInTrashError

		if !errors.As(check.Err, &missing) {
			continue
		}

		_, sent := p.dropped[entryKey(missing.Folder)]
		if held, ok := p.held[key]; sent && ok {
			verdicts[key] = held
		}
	}

	items := slices.Clone(p.items)

	for key, check := range p.dropped {
		verdicts[key] = check
		items = append(items, check.Item)
	}

	// The order of the map is not an order: by the log, then as a
	// restore works.
	slices.SortStableFunc(items[len(p.items):], func(a, b safedelete.RestoreItem) int {
		return cmp.Or(cmp.Compare(a.Entry.Path, b.Entry.Path), cmp.Compare(entryKey(a.Entry), entryKey(b.Entry)))
	})

	items = safedelete.InRestoreOrder(items)
	plan := Plan{
		needs: p.needs, Entries: make([]Entry, 0, len(items)), Checks: make([]safedelete.RestoreCheck, 0, len(items)),
	}

	for _, it := range items {
		plan.Entries = append(plan.Entries, p.entries[entryKey(it.Entry)])
		plan.Checks = append(plan.Checks, verdicts[entryKey(it.Entry)])
	}

	return plan
}

// Plan asks the engine what a restore of the chosen entries would do.
// It changes nothing.
//
// A chosen entry whose folder is in the Trash too brings that folder
// into the plan (Pulled), and the folder goes back first. That is all
// the folder is in the plan for: when none of the entries it was
// pulled in for can be restored after all (the folder holds something
// else under the name now), the folder stays in the Trash with
// ErrPulledForNothing, and each of those entries keeps the reason it
// has.
func (o Overview) Plan(engine *safedelete.Engine, chosen []Entry, keepBoth bool) Plan {
	p := planner{
		overview: o, keepBoth: keepBoth,
		entries: make(map[string]Entry, len(chosen)), items: make([]safedelete.RestoreItem, 0, len(chosen)),
		needs:   make(map[string][]string),
		dropped: make(map[string]safedelete.RestoreCheck), held: make(map[string]safedelete.RestoreCheck),
	}

	for _, entry := range chosen {
		p.add(entry)
	}

	for {
		p.items = safedelete.InRestoreOrder(p.items)
		checks := engine.PlanRestore(p.items)

		// A folder the plan lacks joins, a folder that is of no use
		// leaves, and the plan is made again: what the engine says about
		// one item depends on the others.
		if p.pull(checks) || p.drop(p.plan(checks)) {
			continue
		}

		return p.settled(checks)
	}
}

// entry finds the entry of the overview that a logged entry is.
func (o Overview) entry(logged safedelete.Trashed) (Entry, bool) {
	for _, run := range o.Runs {
		if run.ID != logged.Run {
			continue
		}

		for _, entry := range run.Entries {
			if entry.Seq == logged.Seq {
				return entry, true
			}
		}
	}

	return Entry{}, false
}

// Items turns entries into what the engine restores.
func Items(entries []Entry, keepBoth bool) []safedelete.RestoreItem {
	items := make([]safedelete.RestoreItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, safedelete.RestoreItem{Entry: entry.Trashed, KeepBoth: keepBoth})
	}

	return items
}

// When formats a time of the log for display, in the time zone of the
// environment's clock.
func When(e env.Env, t time.Time) string {
	return t.In(e.Now().Location()).Format("2006-01-02 15:04:05")
}

// Forgotten counts the entries that were put back and that another
// program was made to forget when they went: a simulator device is back
// in its folder, and CoreSimulator, which simctl told to forget it,
// knows it again only once its service starts anew. An entry whose
// forgetting did not run or failed is not counted: nothing was
// forgotten.
func Forgotten(results []safedelete.RestoreResult) int {
	n := 0

	for _, r := range results {
		if r.Outcome == safedelete.RestoreDone && slices.Contains(r.Item.Entry.Followed, "simctl delete") {
			n++
		}
	}

	return n
}
