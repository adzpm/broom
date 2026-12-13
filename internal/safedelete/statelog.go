package safedelete

import (
	"sync"

	"github.com/adzpm/broom/internal/env"
)

// Events of a state change: something broom did to the system that is
// not a file operation, such as switching a launch agent off. They
// share the removal log with the removals, so one file tells
// everything broom changed.
const (
	// EventStateStart is written before the command runs.
	EventStateStart = "state-start"
	// EventStateDone is written when the command has run.
	EventStateDone = "state-done"
)

// Results of a state change.
const (
	// StateApplied means the command ran and reported success.
	StateApplied = "applied"
	// StateFailed means the command could not run or reported failure.
	StateFailed = "failed"
)

// StateChange is one command that changes system state: what is about
// to run, exactly as it runs.
type StateChange struct {
	// Module is the ID of the module that asked.
	Module string
	// Action names what the command does: "disable", "bootout".
	Action string
	// Target is what the command acts on, in the vocabulary of the
	// tool: "gui/501/com.example.agent".
	Target string
	// Path is the file that defines the target, when there is one.
	Path string
	// Command is the exact argument vector, program first.
	Command []string
}

// stateLine is one state record as it is written. Readers get it as a
// LogRecord, whose removal fields stay empty.
type stateLine struct {
	Version int      `json:"v"`
	Time    string   `json:"time"`
	Event   string   `json:"event"`
	Run     string   `json:"run"`
	Seq     int      `json:"seq"`
	Module  string   `json:"module"`
	Action  string   `json:"action"`
	Target  string   `json:"target"`
	Path    string   `json:"path,omitempty"`
	Command []string `json:"command"`
	Result  string   `json:"result,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// StateLog records state changes in the removal log. The rule of the
// removals holds here too: a line is written and synced before the
// command runs and another after, and a change that cannot be
// recorded is not made.
type StateLog struct {
	env env.Env
	log *removalLog

	mu  sync.Mutex
	seq int
}

// OpenStateLog opens the removal log to record state changes. Inside
// a test binary it refuses a home outside the temporary directory.
func OpenStateLog(e env.Env) (*StateLog, error) {
	err := guard(e.Home)
	if err != nil {
		return nil, err
	}

	log, err := openLog(e)
	if err != nil {
		return nil, err
	}

	return &StateLog{env: e, log: log}, nil
}

// Close closes the log.
func (l *StateLog) Close() error {
	return l.log.Close()
}

// Start records that a command is about to run and returns the number
// of the change, to pass to Done. An error means the command must not
// run.
func (l *StateLog) Start(change StateChange) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	seq := l.seq
	l.seq++

	return seq, l.log.writeLine(l.line(EventStateStart, seq, change))
}

// Done records how the command of a started change ended: nil for
// success, or why it failed.
func (l *StateLog) Done(seq int, change StateChange, failure error) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	line := l.line(EventStateDone, seq, change)
	line.Result = StateApplied

	if failure != nil {
		line.Result = StateFailed
		line.Error = failure.Error()
	}

	return l.log.writeLine(line)
}

func (l *StateLog) line(event string, seq int, change StateChange) stateLine {
	return stateLine{
		Version: LogVersion,
		Time:    l.env.Now().UTC().Format(stateTimeLayout),
		Event:   event,
		Run:     l.log.run,
		Seq:     seq,
		Module:  change.Module,
		Action:  change.Action,
		Target:  change.Target,
		Path:    change.Path,
		Command: change.Command,
	}
}

// stateTimeLayout is the layout encoding/json gives a time.Time, so
// state lines and removal lines carry the same form of time.
const stateTimeLayout = "2006-01-02T15:04:05.999999999Z07:00"
