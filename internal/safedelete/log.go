package safedelete

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/env"
)

// LogName is the file inside Env.LogDir that records every removal.
const LogName = "removals.jsonl"

// LogRecord is one line of the removal log.
type LogRecord struct {
	Time      time.Time `json:"time"`
	Module    string    `json:"module"`
	Rule      string    `json:"rule"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Disposal  string    `json:"disposal"`
	Result    string    `json:"result"`
	Freed     int64     `json:"freed"`
	TrashPath string    `json:"trash_path,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// LogPath returns the removal log of an environment.
func LogPath(e env.Env) string {
	return filepath.Join(e.LogDir(), LogName)
}

type removalLog struct {
	file *os.File
	enc  *json.Encoder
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

	return &removalLog{file: file, enc: json.NewEncoder(file)}, nil
}

func (l *removalLog) Close() error {
	return l.file.Close()
}

func (l *removalLog) write(now time.Time, res Result) {
	rec := LogRecord{
		Time:      now.UTC(),
		Module:    res.Item.Finding.Module,
		Rule:      res.Item.Rule.ID,
		Path:      res.Item.Finding.Path,
		Size:      res.Item.Finding.Size,
		Disposal:  string(res.Item.Finding.Disposal),
		Result:    string(res.Outcome),
		Freed:     res.Freed,
		TrashPath: res.TrashPath,
	}

	if res.Err != nil {
		rec.Error = res.Err.Error()
	}

	// The removal already happened; a failed write cannot undo it.
	_ = l.enc.Encode(rec) //nolint:errchkjson // see above
}
