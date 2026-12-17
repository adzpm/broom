package safedelete

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// Trashed is one entry the removal log says was moved to the Trash:
// what a restore works from. It says where the entry was, where
// exactly it went, and which object it is.
type Trashed struct {
	// Run and Seq name the item in the log.
	Run string
	Seq int
	// Time is when the entry was moved.
	Time         time.Time
	Module, Rule string
	// Path is the original absolute path of the entry.
	Path string
	// TrashPath is the exact path the entry was given in the Trash.
	TrashPath string
	// Size is the size the scan measured.
	Size int64
	// Dev, Ino and Born identify the object. The device number is kept
	// for the record only: it changes between restarts for an external
	// volume, so a restore compares the inode on the volume of
	// TrashPath, and the creation time.
	Dev, Ino uint64
	Born     int64
	// Unfinished is set when the log has the line that announced the
	// move and no outcome: the run was killed, or the disk was full.
	// The entry may or may not have been moved.
	Unfinished bool
	// Restored is set when the log says broom put the entry back.
	Restored *Restoration
	// Superseded is set when a later run moved the very same object to
	// the same place in the Trash again (it had been taken out by
	// hand in between): that later item is the one to undo.
	Superseded bool
	// Followed are the actions of the commands that ran after the move
	// and reported success ("simctl delete"), as the log has them.
	Followed []string

	// line is the line of the log the entry was read from: the outcome
	// of its move or, without one, its announcement. The log is only
	// ever appended to, so of two entries the one with the smaller
	// line was moved first.
	line int
}

// Restoration is what the log says about an entry that was put back.
type Restoration struct {
	Time time.Time
	// To is the path the entry was given.
	To string
}

// Removed is one entry the log says was removed for good. It cannot
// be restored; it is listed so that nobody looks for it in the Trash.
type Removed struct {
	Path string
	Size int64
	// Partial is set for a directory of which only a part went.
	Partial bool
}

// RemovedSnapshot is one local snapshot the log says a command
// removed: for good, never to the Trash. It cannot be brought back; it
// is listed so that nobody takes it for something undo restores.
type RemovedSnapshot struct {
	// Run and Seq name the command in the log; Time is when it ended.
	Run  string
	Seq  int
	Time time.Time
	// Module asked for it; Name is the snapshot, Volume the mount point
	// of the volume it was a snapshot of.
	Module, Name, Volume string
	// Command is what ran, program first.
	Command []string
	// Unfinished is set when the log has the line written before the
	// command and no outcome, and Failed when the outcome is that the
	// command did not end well (tmutil failed, was stopped, or did not
	// answer): either way it may or may not have been removed. A tmutil
	// stopped half way has usually removed it.
	Unfinished, Failed bool
}

// ActionDeleteSnapshot is the action of the state lines of a command
// that removes a local snapshot: the one kind of state change the
// history reads, since it removes something for good.
const ActionDeleteSnapshot = "delete-snapshot"

// LoggedRun is one run that took something off the disk: of the
// engine, or of commands that removed snapshots.
type LoggedRun struct {
	ID string
	// Time is when the run wrote its first line.
	Time    time.Time
	Modules []string
	// Trashed are the entries the run moved to the Trash, in the order
	// it handled them.
	Trashed []Trashed
	// Removed are the entries the run removed permanently.
	Removed []Removed
	// Snapshots are the local snapshots the run removed, for good.
	Snapshots []RemovedSnapshot
}

// History is the removal log read back.
type History struct {
	// Runs are the runs that trashed or removed something, most recent
	// first.
	Runs []LoggedRun
	// Unread counts the lines that were skipped because they could not
	// be understood: not a record, a removal that does not name its
	// item, or a line of a later version of the format. Events of
	// other operations in the same log are not counted: they are
	// read, and are not removals.
	Unread int
}

// Find returns the trashed entry a run and an item number name.
func (h History) Find(run string, seq int) (Trashed, bool) {
	for _, r := range h.Runs {
		if r.ID != run {
			continue
		}

		for _, entry := range r.Trashed {
			if entry.Seq == seq {
				return entry, true
			}
		}
	}

	return Trashed{}, false
}

// ReadHistory reads the removal log of an environment. It changes
// nothing. A log that does not exist yet is an empty history.
func ReadHistory(e env.Env) (History, error) {
	file, err := os.OpenFile(LogPath(e), os.O_RDONLY|unix.O_NOFOLLOW, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return History{}, nil
	}

	if err != nil {
		return History{}, fmt.Errorf("cannot read the removal log: %w", err)
	}

	defer func() { _ = file.Close() }()

	return parseHistory(file)
}

// parseHistory reads log lines. A line of any length is read whole:
// an outcome that names what a directory lost can be long.
func parseHistory(r io.Reader) (History, error) {
	p := historyParser{
		runs:     make(map[string]*loggedRun),
		restores: make(map[itemKey]Restoration),
		applied:  make(map[itemKey][]string),
	}

	reader := bufio.NewReader(r)

	for {
		line, err := reader.ReadBytes('\n')

		if len(bytes.TrimSpace(line)) > 0 {
			p.line(line)
		}

		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return History{}, fmt.Errorf("cannot read the removal log: %w", err)
		}
	}

	return p.history(), nil
}

// itemKey names one item of one run.
type itemKey struct {
	run string
	seq int
}

// loggedItem is what the log holds about one item of a run.
type loggedItem struct {
	// start is the last line that announced a move to the Trash: a
	// name is announced only when it is free, so the last one is where
	// the entry went.
	start *LogRecord
	done  *LogRecord
	// startLine and doneLine number those two lines in the log.
	startLine, doneLine int
}

type loggedRun struct {
	id      string
	time    time.Time
	modules []string
	seqs    []int // in the order the run handled them
	items   map[int]*loggedItem
	// snaps are the commands that removed snapshots, by number, in the
	// order they were written.
	snapSeqs []int
	snaps    map[int]*RemovedSnapshot
}

type historyParser struct {
	order    []string // run IDs in order of appearance
	runs     map[string]*loggedRun
	restores map[itemKey]Restoration
	applied  map[itemKey][]string
	unread   int
	// lines counts the lines taken so far.
	lines int
}

// line takes one line of the log.
func (p *historyParser) line(line []byte) {
	var rec LogRecord

	p.lines++

	// Every version up to the current one is read. A line of a later
	// version is not guessed at: its fields may mean something else.
	if json.Unmarshal(line, &rec) != nil || rec.Version < 1 || rec.Version > LogVersion {
		p.unread++

		return
	}

	switch rec.Event {
	case EventStart:
		switch {
		case !named(&rec):
			p.unread++
		case rec.Disposal == string(core.DisposalTrash) && rec.TrashPath != "":
			it := p.item(&rec)
			it.start, it.startLine = &rec, p.lines
		}
	case EventDone:
		if !named(&rec) {
			p.unread++

			return
		}

		it := p.item(&rec)
		it.done, it.doneLine = &rec, p.lines
	case EventRestore:
		p.restore(&rec)
	case EventStateStart, EventStateDone:
		p.state(&rec)
	default:
		// The log is shared: other operations write their own events
		// to it (a restore that is under way, a change of system
		// state). Whatever such a line says, it is not a removal and
		// not a move to the Trash, and it is not this reader's to
		// judge. Only the events named above make history.
	}
}

// restore takes a restore that put an item back.
func (p *historyParser) restore(rec *LogRecord) {
	if rec.Result == string(RestoreDone) && rec.UndoRun != "" && rec.UndoSeq != nil {
		p.restores[itemKey{run: rec.UndoRun, seq: *rec.UndoSeq}] = Restoration{Time: rec.Time, To: rec.RestoredTo}
	}
}

// stateDone takes a command that ran after an item: when it succeeded,
// it is not a removal, only what followed one (simctl forgot a device).
func (p *historyParser) stateDone(rec *LogRecord) {
	if rec.Result == StateApplied && rec.Run != "" {
		key := itemKey{run: rec.Run, seq: rec.Seq}
		p.applied[key] = append(p.applied[key], rec.Action)
	}
}

// state takes a line of a command: the removal of a snapshot, which
// takes something away for good, whichever of its two lines it is; and
// of any other, the line after it (stateDone).
func (p *historyParser) state(rec *LogRecord) {
	switch {
	case rec.Action == ActionDeleteSnapshot && rec.Run != "" && rec.Target != "":
		p.snapshot(rec)
	case rec.Event == EventStateDone:
		p.stateDone(rec)
	}
}

// snapshot takes a state line of a command that removes a snapshot: the
// line before it announces it, the line after says how it ended. Every
// command that ran may have removed it: one that reported success, one
// whose outcome was never written, and one that did not end well.
func (p *historyParser) snapshot(rec *LogRecord) {
	run := p.run(rec)

	if rec.Module != "" && !slices.Contains(run.modules, rec.Module) {
		run.modules = append(run.modules, rec.Module)
	}

	snap, ok := run.snaps[rec.Seq]
	if !ok {
		snap = &RemovedSnapshot{Run: rec.Run, Seq: rec.Seq, Unfinished: true}
		run.snaps[rec.Seq] = snap
		run.snapSeqs = append(run.snapSeqs, rec.Seq)
	}

	snap.Time, snap.Module, snap.Name, snap.Volume = rec.Time, rec.Module, rec.Target, rec.Path
	snap.Command = slices.Clone(rec.Command)

	if rec.Event == EventStateDone {
		snap.Unfinished = false
		snap.Failed = rec.Result != StateApplied
	}
}

// run returns the run a record belongs to.
func (p *historyParser) run(rec *LogRecord) *loggedRun {
	run, ok := p.runs[rec.Run]
	if !ok {
		run = &loggedRun{
			id: rec.Run, time: rec.Time, items: make(map[int]*loggedItem), snaps: make(map[int]*RemovedSnapshot),
		}
		p.runs[rec.Run] = run
		p.order = append(p.order, rec.Run)
	}

	return run
}

// named reports whether a removal record says which item of which run
// it is about, and where that item was.
func named(rec *LogRecord) bool {
	return rec.Run != "" && rec.Path != ""
}

// item returns the slot of the item a record belongs to.
func (p *historyParser) item(rec *LogRecord) *loggedItem {
	run := p.run(rec)

	if rec.Module != "" && !slices.Contains(run.modules, rec.Module) {
		run.modules = append(run.modules, rec.Module)
	}

	it, ok := run.items[rec.Seq]
	if !ok {
		it = &loggedItem{}
		run.items[rec.Seq] = it
		run.seqs = append(run.seqs, rec.Seq)
	}

	return it
}

// history turns what was read into runs, most recent first.
func (p *historyParser) history() History {
	h := History{Unread: p.unread}

	// The object at a place in the Trash belongs to the last item that
	// put it there.
	type object struct {
		path string
		ino  uint64
		born int64
	}

	latest := make(map[object]*Trashed)

	for _, id := range p.order {
		run := p.runs[id]
		out := LoggedRun{ID: run.id, Time: run.time, Modules: run.modules}

		for _, seq := range run.seqs {
			it := run.items[seq]

			if entry, ok := it.trashed(); ok {
				if r, restored := p.restores[itemKey{run: id, seq: seq}]; restored {
					entry.Restored = &r
				}

				entry.Followed = p.applied[itemKey{run: id, seq: seq}]

				out.Trashed = append(out.Trashed, entry)
			} else if gone, ok := it.removed(); ok {
				out.Removed = append(out.Removed, gone)
			}
		}

		for _, seq := range run.snapSeqs {
			if snap := run.snaps[seq]; snap.Name != "" {
				out.Snapshots = append(out.Snapshots, *snap)
			}
		}

		if len(out.Trashed) == 0 && len(out.Removed) == 0 && len(out.Snapshots) == 0 {
			continue
		}

		h.Runs = append(h.Runs, out)
	}

	for r := range h.Runs {
		for i := range h.Runs[r].Trashed {
			entry := &h.Runs[r].Trashed[i]
			key := object{path: entry.TrashPath, ino: entry.Ino, born: entry.Born}

			if earlier, ok := latest[key]; ok && earlier.Restored == nil {
				earlier.Superseded = true
			}

			latest[key] = entry
		}
	}

	slices.Reverse(h.Runs)

	return h
}

// trashed reports the entry an item moved to the Trash, if it did:
// its outcome says so, or it announced the move and has no outcome.
func (it *loggedItem) trashed() (Trashed, bool) {
	rec, line := it.done, it.doneLine

	switch {
	case rec != nil && rec.Result != string(OutcomeTrashed):
		return Trashed{}, false
	case rec == nil && it.start == nil:
		return Trashed{}, false
	case rec == nil:
		rec, line = it.start, it.startLine
	}

	path := rec.TrashPath
	if path == "" && it.start != nil {
		path = it.start.TrashPath
	}

	if path == "" {
		return Trashed{}, false
	}

	return Trashed{
		Run: rec.Run, Seq: rec.Seq, Time: rec.Time, Module: rec.Module, Rule: rec.Rule,
		Path: rec.Path, TrashPath: path, Size: rec.Size,
		Dev: rec.Dev, Ino: rec.Ino, Born: rec.Born,
		Unfinished: it.done == nil,
		line:       line,
	}, true
}

// removed reports the entry an item removed for good, whole or in part.
func (it *loggedItem) removed() (Removed, bool) {
	rec := it.done
	if rec == nil || rec.Disposal != string(core.DisposalPermanent) {
		return Removed{}, false
	}

	switch {
	case rec.Result == string(OutcomeRemoved):
		size := rec.Freed
		if size == 0 {
			size = rec.Size
		}

		return Removed{Path: rec.Path, Size: size}, true
	case rec.Entries > 0 || len(rec.Removed) > 0:
		return Removed{Path: rec.Path, Size: rec.Freed, Partial: true}, true
	default:
		return Removed{}, false
	}
}
