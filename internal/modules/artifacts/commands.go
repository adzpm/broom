package artifacts

// The external commands the module runs. All of them only read: git
// ls-files lists what the index of a repository tracks, lsof lists
// open files and the folders processes work in, open -R shows a folder
// in Finder. The check that only the engine changes the disk allows
// exactly these programs in this file.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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

// gitEnv is the whole environment git runs with. No configuration of
// the system or of the user is read, and what the repository's own
// configuration could run is switched off on the command line, which
// wins over it: the file system monitor (core.fsmonitor names a
// program), hooks. No lock is taken, nothing is asked on a terminal,
// nothing is fetched.
var gitEnv = []string{
	"PATH=/usr/bin:/bin:/usr/sbin:/sbin",
	"GIT_CONFIG_NOSYSTEM=1",
	"GIT_CONFIG_GLOBAL=/dev/null",
	"GIT_OPTIONAL_LOCKS=0",
	"GIT_TERMINAL_PROMPT=0",
	"GIT_NO_LAZY_FETCH=1",
	"GIT_PAGER=cat",
	"LC_ALL=C",
}

// gitSettings come first on every git command line: the settings
// that run nothing, then ls-files, which reads the index and nothing
// else, with paths ended by NUL.
var gitSettings = []string{
	"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.untrackedCache=false",
	"-c", "core.quotePath=false", "ls-files", "-z", "--cached", "--",
}

// gitArgs are the arguments of one question: the settings that run
// nothing, then ls-files, which reads the index and nothing else.
func gitArgs(folders []string) []string {
	args := make([]string, 0, len(gitSettings)+len(folders))
	args = append(args, gitSettings...)

	for _, f := range folders {
		args = append(args, pathspec(f))
	}

	return args
}

// Tracked asks git ls-files about the folders, in batches.
func (g commandGit) Tracked(ctx context.Context, root string, folders []string) (map[string]bool, error) {
	if g.program == "" {
		return nil, ErrNoGit
	}

	tracked := make(map[string]bool, len(folders))

	for start := 0; start < len(folders); start += gitBatch {
		batch := folders[start:min(start+gitBatch, len(folders))]

		got, err := g.lsFiles(ctx, root, batch)
		if err != nil {
			return nil, err
		}

		for f, ok := range got {
			tracked[f] = tracked[f] || ok
		}
	}

	return tracked, nil
}

func (g commandGit) lsFiles(ctx context.Context, root string, folders []string) (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	cmd := g.command(ctx, gitArgs(folders))
	if cmd == nil {
		return nil, ErrNoGit
	}

	cmd.Dir = root
	cmd.Env = gitEnv

	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}

	err = cmd.Start()
	if err != nil {
		return nil, err
	}

	tracked, readErr := trackedIn(out, folders)

	// What git did not get to print is not waited for.
	if readErr != nil {
		cancel()
	}

	err = cmd.Wait()

	switch {
	case readErr != nil:
		return nil, readErr
	case err != nil:
		return nil, fmt.Errorf("git ls-files: %w", err)
	}

	return tracked, nil
}

// command is git with the arguments, run by its full path.
func (g commandGit) command(ctx context.Context, args []string) *exec.Cmd {
	// A fixed program each; the arguments are gitArgs: settings, ls-files
	// and the folders, each a literal pathspec after "--".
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

// systemOpenFiles asks lsof for the open files and the working folders
// of the user's processes (other users' processes are not visible
// without administrator rights). It reads; it never signals or changes
// a process.
func systemOpenFiles(uid int) OpenFiles {
	return func(ctx context.Context) ([]Open, error) {
		ctx, cancel := context.WithTimeout(ctx, commandTimeout)
		defer cancel()

		// -n -P: no name lookups; -w: no warnings; +c 0: whole command
		// names; -F pcfn: process, command, descriptor and name fields.
		//nolint:gosec // a fixed program; the only variable argument is a number
		cmd := exec.CommandContext(ctx, lsofPath, "-n", "-P", "-w", "+c", "0", "-u", strconv.Itoa(uid), "-F", "pcfn")

		out, err := cmd.Output()
		if err != nil && len(out) == 0 {
			return nil, errors.Join(ErrNoOpenFiles, err)
		}

		return parseLsof(out), nil
	}
}

// openPath is the macOS open command.
const openPath = "/usr/bin/open"

// revealInFinder opens the folder above a path in Finder with the path
// selected. It changes nothing on disk.
func revealInFinder(ctx context.Context, path string) error {
	return exec.CommandContext(ctx, openPath, "-R", path).Run() //nolint:gosec // a fixed program and an absolute path
}
