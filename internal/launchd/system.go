package launchd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"testing"
	"time"
)

// The programs System runs, by full path: nothing is looked up in
// PATH. Each is a constant that the check of the safe-delete engine
// (TestOnlyTheEngineRemovesFiles) knows by name and by value.
const (
	launchctlPath    = "/bin/launchctl"
	codesignPath     = "/usr/bin/codesign"
	dsmemberutilPath = "/usr/bin/dsmemberutil"
	openPath         = "/usr/bin/open"
)

// commandTimeout bounds one command. launchctl answers in
// milliseconds; codesign reads the signature of one file.
//
// The limit holds for a command that changes launchd as well. Such a
// command is not interrupted when a run is stopped (Client.Apply hands
// it a context that cannot be canceled), but one that does not answer
// at all cannot hold broom for ever: after the limit it is stopped,
// and its step fails with ErrNoAnswer, which says that nobody knows
// whether the change was made.
const commandTimeout = 20 * time.Second

// System runs commands on the real machine. It runs the tools of this
// package and nothing else, and inside a test binary it runs nothing
// at all.
type System struct{}

// Run runs one of the allowed tools.
func (System) Run(ctx context.Context, argv []string) (Output, error) {
	if testing.Testing() {
		return Output{}, ErrTestGuard
	}

	if len(argv) == 0 {
		return Output{}, ErrNotAllowed
	}

	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	var (
		stdout, stderr bytes.Buffer
		cmd            *exec.Cmd
	)

	// One call per program, each naming its constant: a program that
	// is not one of these four cannot be run from here.
	args := argv[1:]

	switch argv[0] {
	case toolLaunchctl:
		cmd = exec.CommandContext(ctx, launchctlPath, args...) //nolint:gosec // a fixed tool, no shell
	case toolCodesign:
		cmd = exec.CommandContext(ctx, codesignPath, args...) //nolint:gosec // a fixed tool, no shell
	case toolDsmemberutil:
		cmd = exec.CommandContext(ctx, dsmemberutilPath, args...) //nolint:gosec // a fixed tool, no shell
	case toolOpen:
		cmd = exec.CommandContext(ctx, openPath, args...) //nolint:gosec // a fixed tool, no shell
	default:
		return Output{}, fmt.Errorf("%w: %s", ErrNotAllowed, argv[0])
	}

	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err := cmd.Run()
	out := Output{Stdout: stdout.String(), Stderr: stderr.String()}

	if exit, ok := errors.AsType[*exec.ExitError](err); ok && ctx.Err() == nil {
		out.Exit = exit.ExitCode()

		return out, nil
	}

	if err != nil {
		return out, failure(argv[0], err, ctx.Err())
	}

	return out, nil
}

// failure words why a tool gave no answer: it was stopped at its time
// limit, the run it belongs to ended, or it could not be run.
func failure(tool string, err, ended error) error {
	switch {
	case errors.Is(ended, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w (after %s)", tool, ErrNoAnswer, commandTimeout)
	case ended != nil:
		return fmt.Errorf("%s: %w", tool, ended)
	default:
		return fmt.Errorf("%s: %w", tool, err)
	}
}
