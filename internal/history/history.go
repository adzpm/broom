// Package history is what the undo command and the undo screen both
// say about the removal log: which runs moved entries to the Trash,
// and where each of those entries stands now. It reads; putting an
// entry back is the engine's work (safedelete.Engine.Restore).
package history

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/safedelete"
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
	// PermanentOnly counts the runs that only removed for good.
	PermanentOnly int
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
	// Trashed tells whether that run moved anything to the Trash.
	Trashed bool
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
		o.Newest = Newest{ID: newest.ID, Time: newest.Time, Trashed: len(newest.Trashed) > 0}
	}

	var all []safedelete.Trashed

	for _, run := range logged.Runs {
		all = append(all, run.Trashed...)
	}

	checks := engine.Survey(all)
	next := 0

	for _, run := range logged.Runs {
		if len(run.Trashed) == 0 {
			o.PermanentOnly++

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
	// parts of one plan.
	Checks []safedelete.RestoreCheck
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

// Plan asks the engine what a restore of the chosen entries would do.
// It changes nothing.
func (o Overview) Plan(engine *safedelete.Engine, chosen []Entry, keepBoth bool) Plan {
	key := func(entry safedelete.Trashed) string { return entry.Run + "/" + strconv.Itoa(entry.Seq) }

	entries := make(map[string]Entry, len(chosen))
	items := make([]safedelete.RestoreItem, 0, len(chosen))

	add := func(entry Entry) bool {
		if _, known := entries[key(entry.Trashed)]; known {
			return false
		}

		entries[key(entry.Trashed)] = entry
		items = append(items, safedelete.RestoreItem{Entry: entry.Trashed, KeepBoth: keepBoth})

		return true
	}

	for _, entry := range chosen {
		add(entry)
	}

	for {
		items = safedelete.InRestoreOrder(items)
		checks := engine.PlanRestore(items)

		// A folder the plan lacks: it joins, and the plan is made again.
		grown := false

		for _, check := range checks {
			var missing *safedelete.FolderInTrashError

			if !errors.As(check.Err, &missing) {
				continue
			}

			if folder, ok := o.entry(missing.Folder); ok {
				folder.Pulled = true
				grown = add(folder) || grown
			}
		}

		if grown {
			continue
		}

		plan := Plan{Checks: checks, Entries: make([]Entry, 0, len(items))}
		for _, it := range items {
			plan.Entries = append(plan.Entries, entries[key(it.Entry)])
		}

		return plan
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
