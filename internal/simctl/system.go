package simctl

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// The programs System runs, by full path: nothing is looked up in
// PATH. Each is a constant that the check of the safe-delete engine
// (TestOnlyTheEngineRemovesFiles) knows by name and by value.
const (
	xcrunPath      = "/usr/bin/xcrun"
	xcodebuildPath = "/usr/bin/xcodebuild"
	idPath         = "/usr/bin/id"
	psPath         = "/bin/ps"
)

// Where xcode-select keeps the developer folder in use, and where it
// is when nobody chose one.
const (
	selectLink   = "/var/db/xcode_select_link"
	defaultXcode = "/Applications/Xcode.app/Contents/Developer"
)

// Time limits. The first question after the simulator service started
// takes a while; deleting a runtime image takes a minute or so.
const (
	readTimeout   = 2 * time.Minute
	changeTimeout = 5 * time.Minute
)

// maxOutput bounds what broom reads of a command's output.
const maxOutput = 32 << 20

// System runs the tools on the real machine, and inside a test binary
// nothing at all.
type System struct{}

// Installed reports whether the developer folder in use holds simctl:
// only Xcode has it, the command line tools alone do not. It runs
// nothing, so that no question to install the tools pops up on a Mac
// without them.
func (System) Installed() bool {
	dir := os.Getenv("DEVELOPER_DIR")

	if dir == "" {
		if target, err := filepath.EvalSymlinks(selectLink); err == nil {
			dir = target
		} else {
			dir = defaultXcode
		}
	}

	info, err := os.Stat(filepath.Join(dir, "usr", "bin", "simctl"))

	return err == nil && info.Mode().IsRegular()
}

// Run runs one allowed command.
func (s System) Run(ctx context.Context, argv []string) (Output, error) {
	if testing.Testing() {
		return Output{}, ErrTestGuard
	}

	if !Allowed(argv) {
		return Output{}, ErrNotAllowed
	}

	if !s.Installed() {
		return Output{}, ErrNotInstalled
	}

	limit := readTimeout
	if len(argv) > 2 && argv[2] == verbDelete {
		limit = changeTimeout
	}

	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	var cmd *exec.Cmd

	switch argv[0] {
	case xcrun:
		cmd = exec.CommandContext(ctx, xcrunPath, argv[1:]...) //nolint:gosec // a fixed tool, no shell
	case xcodebuild:
		cmd = exec.CommandContext(ctx, xcodebuildPath, argv[1:]...) //nolint:gosec // a fixed tool, no shell
	case toolID:
		cmd = exec.CommandContext(ctx, idPath, argv[1:]...) //nolint:gosec // a fixed tool, no shell
	case toolPS:
		cmd = exec.CommandContext(ctx, psPath, argv[1:]...) //nolint:gosec // a fixed tool, no shell
	default:
		return Output{}, ErrNotAllowed
	}

	stdout, stderr := &capped{limit: maxOutput}, &capped{limit: maxOutput}
	cmd.Stdout, cmd.Stderr = stdout, stderr

	return finish(ctx, argv[0], limit, cmd.Run(), stdout, stderr)
}

// finish turns how a command ended into an Output, or into why there
// is none.
func finish(ctx context.Context, tool string, limit time.Duration, err error, stdout, stderr *capped) (Output, error) {
	switch {
	case stdout.over || stderr.over:
		return Output{}, ErrTooLong
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return Output{}, fmt.Errorf("%s: %w (after %s)", tool, ErrNoAnswer, limit)
	case ctx.Err() != nil:
		return Output{}, ctx.Err()
	}

	out := Output{Stdout: stdout.buf.String(), Stderr: stderr.buf.String()}

	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		out.Exit = exit.ExitCode()

		return out, nil
	}

	if err != nil {
		return Output{}, fmt.Errorf("%s: %w", tool, err)
	}

	return out, nil
}

// capped keeps what is written to it up to a limit, and remembers
// that more came.
type capped struct {
	buf   bytes.Buffer
	limit int
	over  bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.limit - c.buf.Len(); len(p) > room {
		c.buf.Write(p[:max(room, 0)])
		c.over = true

		return len(p), nil
	}

	return c.buf.Write(p)
}
