package artifacts

// The external commands the module runs. All of them only read: git
// ls-files lists what the index of a repository tracks and git
// check-ignore which folders it ignores, lsof lists
// open files and the folders processes work in, open -R shows a folder
// in Finder. The check that only the engine changes the disk allows
// exactly these programs in this file.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"time"
)

// commandTimeout bounds each external command: one that hangs counts
// as failed.
const commandTimeout = 20 * time.Second

// Where git is looked for, in this order: the Command Line Tools,
// Xcode, Homebrew. Never /usr/bin/git: without the Command Line Tools
// that stub asks macOS to install them, and a dialog comes up.
const (
	gitCLTPath   = "/Library/Developer/CommandLineTools/usr/bin/git"
	gitXcodePath = "/Applications/Xcode.app/Contents/Developer/usr/bin/git"
	gitBrewPath  = "/opt/homebrew/bin/git"
	gitLocalPath = "/usr/local/bin/git"
)

// gitBatch is how many folders one git call is asked about.
const gitBatch = 200

// commandGit is git as installed on the Mac.
type commandGit struct {
	program string
	// make builds the command in place of the git of program: tests
	// put a program of their own there.
	make func(ctx context.Context, args []string) *exec.Cmd
}

// systemGit finds git. Without one, every question fails with
// ErrNoGit.
func systemGit() Git {
	for _, p := range []string{gitCLTPath, gitXcodePath, gitBrewPath, gitLocalPath} {
		st, err := os.Stat(p)
		if err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 && st.Mode().Perm()&0o002 == 0 {
			return commandGit{program: p}
		}
	}

	return commandGit{}
}

// gitTimeout bounds each git command. Asking about 200 folders of an
// index of 600,000 entries takes about a second.
const gitTimeout = 10 * time.Second

// waitDelay is how long a command's output is waited for once the
// command has ended or was stopped: a child it left behind cannot keep
// the scan waiting on the pipe.
const waitDelay = time.Second

// gitEnv is the whole environment git runs with; nothing of broom's own
// environment is passed on (GIT_DIR, GIT_INDEX_FILE, GIT_CONFIG_* of
// the caller would send git elsewhere). No configuration of the system
// or of the user is read. git may not use any transport
// (GIT_ALLOW_PROTOCOL=none, known to every git since 2.6) and may not
// fetch what is missing (GIT_NO_LAZY_FETCH, since 2.45 and the security
// releases of 2.39.4 to 2.44.1): a repository's configuration can make
// a fetch run a program of its choice (an ext:: remote, uploadpack,
// core.sshCommand), and neither is relied on alone. No lock is taken,
// nothing is asked on a terminal.
var gitEnv = []string{
	"PATH=/usr/bin:/bin:/usr/sbin:/sbin",
	"GIT_CONFIG_NOSYSTEM=1",
	"GIT_CONFIG_GLOBAL=/dev/null",
	"GIT_ALLOW_PROTOCOL=none",
	"GIT_NO_LAZY_FETCH=1",
	"GIT_OPTIONAL_LOCKS=0",
	"GIT_TERMINAL_PROMPT=0",
	"GIT_PAGER=cat",
	"LC_ALL=C",
}

// gitSettings come first on every git command line: what the
// repository's own configuration could make git run or read is
// switched off, and the command line wins over the configuration. The
// file system monitor (core.fsmonitor names a program), hooks, an
// ignore file the configuration names outside the repository
// (core.excludesFile); paths as they are.
var gitSettings = []string{
	"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.untrackedCache=false",
	"-c", "core.quotePath=false", "-c", "core.excludesFile=/dev/null",
}

// gitArgs are the arguments of a question about tracked files: the
// settings, then ls-files, which reads the index and prints paths
// ended by NUL, then the pathspecs (none: the whole index).
func gitArgs(specs []string) []string {
	args := make([]string, 0, len(gitSettings)+4+len(specs))
	args = append(args, gitSettings...)
	args = append(args, "ls-files", "-z", "--cached", "--")

	return append(args, specs...)
}

// ignoreArgs are the arguments of a question about ignored folders: the
// folders come on the standard input, ended by NUL.
func ignoreArgs() []string {
	return append(slices.Clone(gitSettings), "check-ignore", "-z", "--stdin")
}

// Tracked asks git ls-files about the folders, in batches.
func (g commandGit) Tracked(ctx context.Context, root string, folders []string) (map[string]bool, error) {
	if g.program == "" {
		return nil, ErrNoGit
	}

	err := safeToAsk(root, folders, false)
	if err != nil {
		return nil, err
	}

	tracked := make(map[string]bool, len(folders))

	for start := 0; start < len(folders); start += gitBatch {
		batch := folders[start:min(start+gitBatch, len(folders))]

		var got map[string]bool

		err := g.run(ctx, root, gitArgs(pathspecs(root, batch)), nil, func(out io.Reader) error {
			var err error

			got, err = trackedIn(out, batch)

			return err
		}, false)
		if err != nil {
			return nil, err
		}

		for f, ok := range got {
			tracked[f] = tracked[f] || ok
		}
	}

	return tracked, nil
}

// Ignored asks git check-ignore about the folders, in batches.
func (g commandGit) Ignored(ctx context.Context, root string, folders []string) (map[string]bool, error) {
	if g.program == "" {
		return nil, ErrNoGit
	}

	err := safeToAsk(root, folders, true)
	if err != nil {
		return nil, err
	}

	ignored := make(map[string]bool, len(folders))

	for start := 0; start < len(folders); start += gitBatch {
		batch := folders[start:min(start+gitBatch, len(folders))]

		var input bytes.Buffer
		for _, f := range batch {
			input.WriteString(f)
			input.WriteByte(0)
		}

		var got map[string]bool

		// check-ignore exits 1 when it ignores none of them.
		err := g.run(ctx, root, ignoreArgs(), &input, func(out io.Reader) error {
			var err error

			got, err = ignoredIn(out, batch)

			return err
		}, true)
		if err != nil {
			return nil, err
		}

		for f, ok := range got {
			ignored[f] = ignored[f] || ok
		}
	}

	return ignored, nil
}

// maxGitErrors bounds what is kept of git's error output.
const maxGitErrors = 64 * 1024

// run runs git in root and hands its output to read. An answer counts
// only when git ended by itself with success (or, for check-ignore, with
// "none of them"), in time, wrote no error, and printed a list read to
// the end.
func (g commandGit) run(
	ctx context.Context, root string, args []string, stdin io.Reader, read func(io.Reader) error, oneIsNone bool,
) error {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()

	cmd := g.command(ctx, args)
	if g.make != nil {
		cmd = g.make(ctx, args)
	}

	if cmd == nil {
		return ErrNoGit
	}

	var stderr bytes.Buffer

	cmd.Dir = root
	cmd.Env = gitEnv
	cmd.Stdin = stdin
	cmd.Stderr = &limited{w: &stderr, n: maxGitErrors}
	cmd.WaitDelay = waitDelay

	// The output goes through a pipe of broom's own, which exec fills
	// from git's: when git has ended, a child it left behind holding
	// git's output open is not waited on longer than waitDelay (with
	// git's pipe read directly, the read would wait for that child).
	pr, pw := io.Pipe()
	cmd.Stdout = pw

	err := cmd.Start()
	if err != nil {
		return err
	}

	readDone := make(chan error, 1)

	go func() {
		readErr := read(pr)
		if readErr != nil {
			cancel() // what git did not get to print is not waited for
		}

		_, _ = io.Copy(io.Discard, pr)

		readDone <- readErr
	}()

	err = cmd.Wait()
	_ = pw.Close()

	return g.verdict(ctx, err, <-readDone, stderr.Bytes(), oneIsNone)
}

// verdict says whether git answered: it ended by itself with success
// (or, for check-ignore, with "none of them"), in time, wrote no
// error, and printed a list read to the end.
func (g commandGit) verdict(ctx context.Context, err, readErr error, stderr []byte, oneIsNone bool) error {
	var exit *exec.ExitError

	switch {
	case readErr != nil:
		return readErr
	case ctx.Err() != nil:
		return fmt.Errorf("git: %w", ctx.Err())
	case oneIsNone && errors.As(err, &exit) && exit.ExitCode() == 1:
	case err != nil:
		return fmt.Errorf("git: %w", err)
	}

	if complaint := gitComplaint(stderr); complaint != "" {
		return fmt.Errorf("%w: %s", errGitSaid, complaint)
	}

	return nil
}

// limited keeps the first n bytes written to it, and takes the rest.
type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		_, _ = l.w.Write(p[:k])
		l.n -= k
	}

	return len(p), nil
}

// command is git with the arguments, run by its full path.
func (g commandGit) command(ctx context.Context, args []string) *exec.Cmd {
	// A fixed program each; the arguments are gitArgs or ignoreArgs:
	// settings, ls-files or check-ignore, and the folders, each a
	// literal pathspec after "--" or a line on the standard input.
	switch g.program {
	case gitCLTPath:
		return exec.CommandContext(ctx, gitCLTPath, args...) //nolint:gosec // see above
	case gitXcodePath:
		return exec.CommandContext(ctx, gitXcodePath, args...) //nolint:gosec // see above
	case gitBrewPath:
		return exec.CommandContext(ctx, gitBrewPath, args...) //nolint:gosec // see above
	case gitLocalPath:
		return exec.CommandContext(ctx, gitLocalPath, args...) //nolint:gosec // see above
	default:
		return nil
	}
}

// lsofPath is lsof on macOS, called by its full path so that nothing
// else of that name on PATH is run.
const lsofPath = "/usr/sbin/lsof"

// ErrNoOpenFiles is returned when the list of open files is
// unavailable.
var ErrNoOpenFiles = errors.New("the list of open files is unavailable")

// lsofEnv is the whole environment lsof runs with: a fixed UTF-8
// locale, so that a name of letters outside ASCII is printed as it is.
// In another locale lsof writes every byte it does not call printable
// as \xNN, and broom would compare that with a folder's name.
var lsofEnv = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8", "LC_ALL=en_US.UTF-8"}

// lsofArgs ask for the open files of one user: -n -P no name lookups;
// -w no warnings; +c 0 whole command names; -F pcfn the process,
// command, descriptor and name fields.
func lsofArgs(uid int) []string {
	return []string{"-n", "-P", "-w", "+c", "0", "-u", strconv.Itoa(uid), "-F", "pcfn"}
}

// lsofCommand is lsof with the arguments, run by its full path. Tests
// put a program of their own in its place.
var lsofCommand = func(ctx context.Context, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, lsofPath, args...) //nolint:gosec // a fixed program; lsofArgs
}

// systemOpenFiles asks lsof for the open files and the working folders
// of the user's processes (other users' processes are not visible
// without administrator rights). It reads; it never signals or changes
// a process. A list counts only when lsof ended by itself with success,
// in time, and printed what can be read to the end: what an lsof that
// was stopped, or failed, had printed is not the list of open files.
func systemOpenFiles(uid int) OpenFiles {
	return func(ctx context.Context) ([]Open, error) {
		ctx, cancel := context.WithTimeout(ctx, commandTimeout)
		defer cancel()

		cmd := lsofCommand(ctx, lsofArgs(uid))
		cmd.Env = lsofEnv
		cmd.WaitDelay = waitDelay

		out, err := cmd.Output()

		switch {
		case ctx.Err() != nil:
			return nil, errors.Join(ErrNoOpenFiles, ctx.Err())
		case err != nil:
			return nil, errors.Join(ErrNoOpenFiles, err)
		}

		opens, err := readLsof(out)
		if err != nil {
			return nil, errors.Join(ErrNoOpenFiles, err)
		}

		return opens, nil
	}
}

// openPath is the macOS open command.
const openPath = "/usr/bin/open"

// revealInFinder opens the folder above a path in Finder with the path
// selected. It changes nothing on disk.
func revealInFinder(ctx context.Context, path string) error {
	return exec.CommandContext(ctx, openPath, "-R", path).Run() //nolint:gosec // a fixed program and an absolute path
}
