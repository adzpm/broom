package safedelete

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// LogName is the file inside Env.LogDir that records every removal.
const LogName = "removals.jsonl"

// LogVersion is the format of the records. Version 2 added two
// families of events to the removals of version 1, with their fields:
// "restore_start" and "restore", for an entry put back from the Trash
// (see Engine.Restore), and "state-start" and "state-done", for a
// change of system state that is not a file operation (see StateLog).
// The records of version 1 are unchanged in it, and are still read; a
// reader skips the events that are not its own.
const LogVersion = 2

// Events of a log record.
const (
	// EventStart is written before an entry is touched.
	EventStart = "start"
	// EventDone is written when the engine is finished with an entry,
	// touched or not.
	EventDone = "done"
	// EventRestoreStart is written before an entry is moved out of the
	// Trash, with the path it is about to get.
	EventRestoreStart = "restore_start"
	// EventRestore is written when the engine is finished with an
	// entry it was asked to put back, moved or not.
	EventRestore = "restore"
)

// LogRecord is one line of the removal log. Every item of a run gets a
// "done" record with the outcome; an item the engine went on to act on
// has a "start" record before it, so that a run that was killed in the
// middle still shows what it was doing. (A move to the Trash that found
// its name taken at the last moment has one "start" record per name it
// tried; the last one is where the entry went.)
//
// Path is always the original absolute path of the entry. For an entry
// moved to the Trash, TrashPath is the exact path it has there, and
// Dev, Ino and Born identify it, so it can be put back without
// guessing.
type LogRecord struct {
	Version int       `json:"v"`
	Time    time.Time `json:"time"`
	Event   string    `json:"event"`
	// Run identifies one Execute call; Seq numbers its items from zero.
	Run      string `json:"run"`
	Seq      int    `json:"seq"`
	Module   string `json:"module"`
	Rule     string `json:"rule"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Disposal string `json:"disposal"`
	Dev      uint64 `json:"dev"`
	Ino      uint64 `json:"ino"`
	// Born is the creation time of the entry in nanoseconds, where the
	// filesystem records one. Device numbers of external volumes change
	// between restarts and inode numbers are reused; the creation time
	// tells the entry from another one with the same numbers.
	Born int64 `json:"born,omitempty"`
	// TrashPath is the exact path of the entry in the Trash. A "start"
	// record carries the path the entry is about to be moved to, so it
	// is known even when the outcome line was never written; the "done"
	// record of a trashed entry repeats it.
	TrashPath string `json:"trash_path,omitempty"`

	// The rest is set on "done" records only.

	Result  string `json:"result,omitempty"`
	Freed   int64  `json:"freed,omitempty"`
	Entries int64  `json:"entries,omitempty"`
	Error   string `json:"error,omitempty"`
	// For a directory removed only in part: the entries directly inside
	// that are gone, the entries that stayed with the reason, and how
	// many more of each the lists do not name.
	Removed     []string `json:"removed,omitempty"`
	RemovedMore int      `json:"removed_more,omitempty"`
	Left        []Left   `json:"left,omitempty"`
	LeftMore    int      `json:"left_more,omitempty"`

	// The rest is set on "restore_start" and "restore" records only.
	// There Run and Seq number the restore itself, Path is still the
	// original path and TrashPath is where the entry was taken from.

	// UndoRun and UndoSeq name the item that moved the entry to the
	// Trash: the Run and Seq of its "start" and "done" records.
	UndoRun string `json:"undo_run,omitempty"`
	UndoSeq *int   `json:"undo_seq,omitempty"`
	// RestoredTo is the exact path the entry was given: the original
	// path, or a new name next to it when that was taken.
	RestoredTo string `json:"restored_to,omitempty"`
	// Created lists the directories that were missing and were made
	// for the entry.
	Created []string `json:"created,omitempty"`

	// The rest is set on state-change records only ("state-start" and
	// "state-done", see StateChange); such a record has no size,
	// disposal or identity, and its result is "applied" or "failed".

	Action  string   `json:"action,omitempty"`
	Target  string   `json:"target,omitempty"`
	Command []string `json:"command,omitempty"`
}

// LogPath returns the removal log of an environment.
func LogPath(e env.Env) string {
	return filepath.Join(e.LogDir(), LogName)
}

// logFile is what the log needs of the file it appends to.
type logFile interface {
	io.Writer
	Sync() error
	Close() error
}

type removalLog struct {
	file logFile
	run  string
}

// openLog opens the removal log for appending. The engine refuses to
// remove anything it cannot record.
func openLog(e env.Env) (*removalLog, error) {
	const (
		dirMode  = 0o700
		fileMode = 0o600
	)

	err := os.MkdirAll(e.LogDir(), dirMode)
	if err != nil {
		return nil, fmt.Errorf("cannot create the removal log directory: %w", err)
	}

	flags := os.O_APPEND | os.O_CREATE | os.O_RDWR | unix.O_NOFOLLOW

	file, err := os.OpenFile(LogPath(e), flags, fileMode)
	if err != nil {
		return nil, fmt.Errorf("cannot open the removal log: %w", err)
	}

	err = endLastLine(file)
	if err != nil {
		_ = file.Close()

		return nil, fmt.Errorf("cannot open the removal log: %w", err)
	}

	run := fmt.Sprintf("%s-%d", e.Now().UTC().Format("20060102T150405.000000000Z"), os.Getpid())

	return &removalLog{file: file, run: run}, nil
}

// endLastLine makes sure the log ends with a whole line. A write that
// was cut short (a full disk, a killed run) leaves a line without its
// end; the next record would be glued to it and lost to every reader.
func endLastLine(file *os.File) error {
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return err
	}

	last := make([]byte, 1)

	_, err = file.ReadAt(last, info.Size()-1)
	if err != nil || last[0] == '\n' {
		return err
	}

	_, err = file.WriteString("\n")
	if err == nil {
		err = file.Sync()
	}

	return err
}

func (l *removalLog) Close() error {
	return l.file.Close()
}

func (l *removalLog) record(now time.Time, event string, seq int, it Item) LogRecord {
	return LogRecord{
		Version:  LogVersion,
		Time:     now.UTC(),
		Event:    event,
		Run:      l.run,
		Seq:      seq,
		Module:   it.Finding.Module,
		Rule:     it.Rule.ID,
		Path:     it.Finding.Path,
		Size:     it.Finding.Size,
		Disposal: string(it.Finding.Disposal),
		Dev:      it.Finding.Stamp.Dev,
		Ino:      it.Finding.Stamp.Ino,
		Born:     it.Finding.Stamp.Born,
	}
}

// start records that an item is about to be touched: removed, or
// moved to trashPath when that is not empty.
func (l *removalLog) start(now time.Time, seq int, it Item, trashPath string) error {
	rec := l.record(now, EventStart, seq, it)
	rec.TrashPath = trashPath

	return l.write(rec)
}

// done records what happened to an item.
func (l *removalLog) done(now time.Time, seq int, res Result) error {
	rec := l.record(now, EventDone, seq, res.Item)

	rec.Result = string(res.Outcome)
	rec.Freed = res.Freed
	rec.Entries = res.Entries
	rec.TrashPath = res.TrashPath
	rec.Removed, rec.RemovedMore = res.Removed, res.RemovedMore
	rec.Left, rec.LeftMore = res.Left, res.LeftMore

	if res.Err != nil {
		rec.Error = res.Err.Error()
	}

	return l.write(rec)
}

// write appends one whole line and makes sure it reached the disk. A
// line that cannot be written whole is an error: the caller stops.
func (l *removalLog) write(rec LogRecord) error {
	return l.writeLine(rec)
}

// writeLine appends any record as one whole, synced line.
func (l *removalLog) writeLine(rec any) error {
	line, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrLog, err)
	}

	_, err = l.file.Write(append(line, '\n'))
	if err == nil {
		err = l.file.Sync()
	}

	if err != nil {
		return fmt.Errorf("%w: %w", ErrLog, err)
	}

	return nil
}

// restoreRecord fills in what both records of a restore share.
func (l *removalLog) restoreRecord(now time.Time, event string, seq int, entry Trashed) LogRecord {
	undoSeq := entry.Seq

	return LogRecord{
		Version:   LogVersion,
		Time:      now.UTC(),
		Event:     event,
		Run:       l.run,
		Seq:       seq,
		Module:    entry.Module,
		Rule:      entry.Rule,
		Path:      entry.Path,
		Size:      entry.Size,
		Disposal:  string(core.DisposalTrash),
		Dev:       entry.Dev,
		Ino:       entry.Ino,
		Born:      entry.Born,
		TrashPath: entry.TrashPath,
		UndoRun:   entry.Run,
		UndoSeq:   &undoSeq,
	}
}

// restoreStart records that an entry is about to be moved out of the
// Trash to dest.
func (l *removalLog) restoreStart(now time.Time, seq int, entry Trashed, dest string) error {
	rec := l.restoreRecord(now, EventRestoreStart, seq, entry)
	rec.RestoredTo = dest

	return l.write(rec)
}

// restored records what happened to an entry that was to be put back.
func (l *removalLog) restored(now time.Time, seq int, res RestoreResult) error {
	rec := l.restoreRecord(now, EventRestore, seq, res.Item.Entry)

	rec.Result = string(res.Outcome)
	rec.RestoredTo = res.Dest
	rec.Created = res.Created

	if res.Err != nil {
		rec.Error = res.Err.Error()
	}

	return l.write(rec)
}
