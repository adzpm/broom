package junk

// The one external command the module runs: lsof, to tell which
// processes hold a file open: the files of the rules over Safari by
// their paths, and every file the user's processes hold open for the
// rest. It only reads. The check that only the engine changes the disk
// allows exactly this program in this file.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/adzpm/broom/internal/env"
)

// lsofPath is lsof on macOS, called by its full path so that nothing
// else of that name on PATH is run.
const lsofPath = "/usr/sbin/lsof"

// lsofTimeout bounds one call: lsof that hangs counts as no answer.
var lsofTimeout = 10 * time.Second

// errNoOpenFiles is the answer when lsof could not be asked.
var errNoOpenFiles = errors.New("the list of open files is unavailable")

// holders says, for each of the paths a process holds open, the name of
// that process. An error means nobody can tell.
type holders func(ctx context.Context, paths []string) (map[string]string, error)

// holdersFor returns how to ask who holds files open in an environment:
// lsof on the real machine, and nobody in a sandbox or a test, which
// never ask the tools of the real machine (tests replace it).
var holdersFor = func(e env.Env) holders {
	if e.Sandboxed {
		return func(context.Context, []string) (map[string]string, error) { return map[string]string{}, nil }
	}

	return systemHolders
}

// systemHolders runs lsof for the paths. Without administrator rights
// lsof sees the processes of the user, which is where Safari and its
// helpers run.
func systemHolders(ctx context.Context, paths []string) (map[string]string, error) {
	// -n -P: no name lookups; -w: no warnings; +c 0: whole command
	// names; -F pcn: process id, command and file name fields.
	return runLsof(ctx, append([]string{"-n", "-P", "-w", "+c", "0", "-F", "pcn", "--"}, paths...))
}

// systemOpenFiles runs lsof for every file the processes of a user
// hold open, mapped files and the folders they work in included, and
// returns them with the name of a process that holds each. Without
// administrator rights lsof sees the processes of the user, which are
// the ones that write in the user's caches and logs.
func systemOpenFiles(ctx context.Context, uid int) (map[string]string, error) {
	return runLsof(ctx, openFilesArgs(uid))
}

// openFilesArgs are lsof's arguments for every file the processes of a
// user hold open: -u the user's processes, the rest as systemHolders;
// -F pcfn the descriptor besides, to tell the program a process runs
// (its first "txt" entry) from the files it opened.
func openFilesArgs(uid int) []string {
	return []string{"-n", "-P", "-w", "+c", "0", "-u", strconv.Itoa(uid), "-F", "pcfn"}
}

// lsofEnv is the whole environment lsof runs with: a fixed UTF-8
// locale, so that a name of letters outside ASCII is printed as it is,
// not as \xNN, and compares with the path of an entry.
var lsofEnv = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8", "LC_ALL=en_US.UTF-8"}

// lsofCommand is lsof with its arguments, by its full path, so that
// nothing else of that name on PATH is run. Tests put a program of
// their own in its place.
var lsofCommand = func(ctx context.Context, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, lsofPath, args...) //nolint:gosec // a fixed program; paths are arguments
}

// runLsof runs lsof, within lsofTimeout, and reads its answer. What
// broom itself, and the lsof it started, hold open is nobody's hold:
// broom started from inside a cache folder works in it, and so does
// its lsof, which would otherwise keep that folder for broom.
func runLsof(ctx context.Context, args []string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, lsofTimeout)
	defer cancel()

	var stdout, stderr bytes.Buffer

	cmd := lsofCommand(ctx, args)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.Env = lsofEnv

	err := cmd.Run()

	code := 0

	var exit *exec.ExitError

	switch {
	case ctx.Err() != nil:
		code = -1
	case errors.As(err, &exit):
		code = exit.ExitCode()
	case err != nil:
		code = -1
	}

	self := []int{os.Getpid()}
	if cmd.Process != nil {
		self = append(self, cmd.Process.Pid)
	}

	return lsofAnswer(code, stdout.Bytes(), stderr.Bytes(), self...)
}

// lsofAnswer reads what lsof said. Exit 0 lists the holders, but for
// the processes skipped. Exit 1 with nothing printed at all is how lsof
// says that no process holds any of the files; exit 1 with a message
// (a file it could not look at, a usage error) and any other failure
// leave the question open, which counts as held.
func lsofAnswer(code int, stdout, stderr []byte, skipped ...int) (map[string]string, error) {
	switch {
	case code == 0:
		return parseHolders(stdout, skipped...), nil
	case code == 1 && len(bytes.TrimSpace(stdout)) == 0 && len(bytes.TrimSpace(stderr)) == 0:
		return map[string]string{}, nil
	default:
		return nil, fmt.Errorf("%w: lsof ended with %d: %s", errNoOpenFiles, code,
			printable(string(bytes.TrimSpace(stderr))))
	}
}

// maxHolderName bounds the name of a process kept from lsof's output.
const maxHolderName = 64

// parseHolders reads lsof's field output: a process ("p"), its command
// ("c"), then the files it has open ("n"). The command is a name read
// from another program: it is cut, and what does not print is dropped.
// The files of the processes skipped are not read, nor those of a
// reader of macOS that only reads them to index or draw them
// (env.IsSystemReader, told by the program the process runs). A name is
// read as lsof escapes it (see unescapeName).
func parseHolders(out []byte, skipped ...int) map[string]string {
	found := make(map[string]string)

	for _, proc := range readProcesses(out) {
		if slices.Contains(skipped, proc.pid) || proc.command == "" || env.IsSystemReader(proc.exe) {
			continue
		}

		for _, name := range proc.names {
			if _, seen := found[name]; !seen {
				found[name] = proc.command
			}
		}
	}

	return found
}

// readProcesses reads lsof's field output, process by process.
func readProcesses(out []byte) []lsofProcess {
	var (
		procs []lsofProcess
		proc  *lsofProcess
	)

	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}

		if line[0] == 'p' {
			pid, _ := strconv.Atoi(line[1:])
			procs = append(procs, lsofProcess{pid: pid})
			proc = &procs[len(procs)-1]

			continue
		}

		if proc == nil {
			continue
		}

		switch line[0] {
		case 'c':
			proc.command = printable(line[1:])
		case 'f':
			proc.fd = line[1:]
		case 'n':
			name := unescapeName(line[1:])
			if proc.fd == "txt" && proc.exe == "" {
				proc.exe = name
			}

			proc.names = append(proc.names, name)
		}
	}

	return procs
}

// lsofProcess is what lsof printed of one process: its command, the
// program it runs (its first "txt" file, as the kernel names it), and
// the files it holds open. Its files count once all of it is read: the
// program comes after the folder it works in.
type lsofProcess struct {
	pid              int
	command, fd, exe string
	names            []string
}

// hexEscape is how long lsof's escape of a byte is: \xNN.
const hexEscape = 4

// unescapeName undoes how lsof prints a name: a backslash as \\, a
// tab, line feed, carriage return, backspace and form feed as \t, \n,
// \r, \b and \f, and a byte it does not call printable as \xNN. A
// sequence it does not know stays as it is. (lsof writes another
// control character as ^ and a letter, which a name may also hold
// written out: such a name is left as it is printed.)
func unescapeName(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}

	var b strings.Builder

	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])

			continue
		}

		switch c := s[i+1]; c {
		case '\\':
			b.WriteByte('\\')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'x':
			v, err := strconv.ParseUint(s[i+2:min(i+hexEscape, len(s))], 16, 8)
			if err != nil || i+hexEscape > len(s) {
				b.WriteString(s[i : i+2])
				i++

				continue
			}

			b.WriteByte(byte(v))

			i += 2
		default:
			b.WriteString(s[i : i+2])
		}

		i++
	}

	return b.String()
}

// printable keeps the characters of a name that print, at most
// maxHolderName of them.
func printable(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}

		return -1
	}, s)

	if r := []rune(s); len(r) > maxHolderName {
		s = string(r[:maxHolderName])
	}

	return s
}
