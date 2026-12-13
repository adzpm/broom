package safedelete

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/env"
)

// LogName is the file inside Env.LogDir that records every removal.
const LogName = "removals.jsonl"

// LogVersion is the format of the records, for whatever reads the log
// later (an undo command, for one).
const LogVersion = 1

// Events of a log record.
const (
	// EventStart is written before an entry is touched.
	EventStart = "start"
	// EventDone is written when the engine is finished with an entry,
	// touched or not.
	EventDone = "done"
)

// LogRecord is one line of the removal log. Every item of a run gets a
// "done" record with the outcome; an item the engine went on to act on
// has a "start" record before it, so that a run that was killed in the
// middle still shows what it was doing.
//
// Path is always the original absolute path of the entry. For an entry
// moved to the Trash, TrashPath is the exact path it has there, and
// Dev and Ino identify it, so it can be put back without guessing.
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

	// The rest is set on "done" records only.

	Result    string `json:"result,omitempty"`
	Freed     int64  `json:"freed,omitempty"`
	Entries   int64  `json:"entries,omitempty"`
	TrashPath string `json:"trash_path,omitempty"`
	Error     string `json:"error,omitempty"`
	// For a directory removed only in part: the entries directly inside
	// that are gone, the entries that stayed with the reason, and how
	// many more of each the lists do not name.
	Removed     []string `json:"removed,omitempty"`
	RemovedMore int      `json:"removed_more,omitempty"`
	Left        []Left   `json:"left,omitempty"`
	LeftMore    int      `json:"left_more,omitempty"`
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

	flags := os.O_APPEND | os.O_CREATE | os.O_WRONLY | unix.O_NOFOLLOW

	file, err := os.OpenFile(LogPath(e), flags, fileMode)
	if err != nil {
		return nil, fmt.Errorf("cannot open the removal log: %w", err)
	}

	run := fmt.Sprintf("%s-%d", e.Now().UTC().Format("20060102T150405.000000000Z"), os.Getpid())

	return &removalLog{file: file, run: run}, nil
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
	}
}

// start records that an item is about to be touched.
func (l *removalLog) start(now time.Time, seq int, it Item) error {
	return l.write(l.record(now, EventStart, seq, it))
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
