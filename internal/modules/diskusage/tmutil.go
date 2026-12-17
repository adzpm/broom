package diskusage

// The one command of broom that removes something that is not a file:
// one local Time Machine snapshot, by its date. The check that only
// the engine changes the disk allows /usr/bin/tmutil in this file and
// holds it to exactly 'tmutil deletelocalsnapshots <date>', the date
// being the parameter of DeleteSnapshot, which nothing assigns to and
// which is held to the form of a Time Machine date before anything
// runs. Never thinlocalsnapshots, never a mount point (which takes
// every snapshot of a disk), never diskutil.

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// tmutilPath is tmutil, by full path: nothing is looked up in PATH.
const tmutilPath = "/usr/bin/tmutil"

// verbDelete is what tmutil is asked to do, as the confirmation shows
// it and the removal log records it.
const verbDelete = "deletelocalsnapshots"

// errBadDate: a date that is not exactly the form tmutil writes in the
// name of a Time Machine snapshot (2026-12-17-174129). tmutil takes a
// mount point in the same place, which removes every snapshot of a
// disk: anything but a date is never handed to it.
var errBadDate = errors.New("not the date of a Time Machine snapshot")

// errNoAnswer: tmutil did not answer within removeWait. It is left
// running, never stopped: the snapshot may still disappear, and the
// list read afterwards says what is known.
var errNoAnswer = errors.New("tmutil did not answer in ten minutes and was left running; " +
	"the snapshot may still disappear")

// removeWait is how long broom waits for tmutil. It answers in 5 to
// 10 s; one that does not answer at all is left running rather than
// stopped, since stopping it does not stop the removal.
const removeWait = 10 * time.Minute

// messageLimit is the most of what tmutil prints that is kept: a line
// or two is all it says.
const messageLimit = 4096

// Output is what a command printed and how it ended.
type Output struct {
	Stdout, Stderr string
	// Exit is the exit status: a command that ran and failed is an
	// Output with a non-zero Exit, not an error.
	Exit int
}

// Remover removes one local Time Machine snapshot by its date. It is
// the seam between the module and macOS: on the real machine it is
// systemRemover, in a sandbox a stand-in that changes nothing real,
// in tests a fake.
type Remover interface {
	DeleteSnapshot(ctx context.Context, date string) (Output, error)
}

// deleteCommand is the command line that removes the snapshot of a
// date, program first, exactly as the confirmation shows it, the log
// records it and systemRemover runs it.
func deleteCommand(date string) []string {
	return []string{"tmutil", verbDelete, date}
}

// systemRemover runs tmutil on the real machine. Inside a test binary
// it runs nothing.
type systemRemover struct{}

// DeleteSnapshot runs 'tmutil deletelocalsnapshots <date>'. tmutil
// removes the local Time Machine snapshots of that date on every
// mounted disk: whoever calls this has made sure there is one, and
// that it is the one the user chose.
func (systemRemover) DeleteSnapshot(ctx context.Context, date string) (Output, error) {
	if !tmDate(date) {
		return Output{}, errBadDate
	}

	if testing.Testing() {
		return Output{}, errTestGuard
	}

	stdout, stderr := &capped{limit: messageLimit}, &capped{limit: messageLimit}

	// A context that is never canceled: once started, nothing of broom
	// stops it. The snapshot is gone a second or two after tmutil
	// starts, while tmutil takes 5 to 30 s to return; stopped in
	// between, it has removed the snapshot all the same, and nobody
	// would be told. In a process group of its own, the Ctrl-C of the
	// terminal does not reach it either. The check of the engine holds
	// all three: the context, the process group and the wait.
	//nolint:gosec // a fixed program and verb; the one variable argument is a date checked above
	cmd := exec.CommandContext(context.WithoutCancel(ctx), tmutilPath, "deletelocalsnapshots", date)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	err := cmd.Start()
	if err != nil {
		return Output{}, err
	}

	done := make(chan error, 1)

	go func() { done <- cmd.Wait() }()

	select {
	case err = <-done:
	case <-time.After(removeWait):
		// It is left running: what it did, the list read afterwards
		// says.
		return Output{}, errNoAnswer
	}

	out := Output{Stdout: stdout.buf.String(), Stderr: stderr.buf.String()}

	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		out.Exit = exit.ExitCode()

		return out, nil
	}

	return out, err
}

// tmDate reports whether s is a date exactly as Time Machine writes
// it in the name of a snapshot and tmutil takes it: 2026-12-17-174129,
// a real moment, digits and dashes and nothing else. A fraction after
// the seconds, which parsing alone lets through, is not one.
func tmDate(s string) bool {
	when, err := time.Parse(timeMachineDate, s)

	return err == nil && when.Format(timeMachineDate) == s
}
