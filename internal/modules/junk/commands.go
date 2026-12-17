package junk

// The one external command the module runs: lsof, to tell which
// processes hold a file open. It only reads. The check that only the
// engine changes the disk allows exactly this program in this file.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"github.com/adzpm/broom/internal/env"
)

// lsofPath is lsof on macOS, called by its full path so that nothing
// else of that name on PATH is run.
const lsofPath = "/usr/sbin/lsof"

// lsofTimeout bounds one call: lsof that hangs counts as no answer.
const lsofTimeout = 10 * time.Second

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
	ctx, cancel := context.WithTimeout(ctx, lsofTimeout)
	defer cancel()

	// -n -P: no name lookups; -w: no warnings; +c 0: whole command
	// names; -F pcn: process id, command and file name fields.
	args := append([]string{"-n", "-P", "-w", "+c", "0", "-F", "pcn", "--"}, paths...)

	out, err := exec.CommandContext(ctx, lsofPath, args...).Output() //nolint:gosec // a fixed program; paths are arguments

	var exit *exec.ExitError

	switch {
	case err == nil:
	case errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 && ctx.Err() == nil:
		// lsof says 1 when no process has any of the files open.
		return map[string]string{}, nil
	default:
		return nil, errors.Join(errNoOpenFiles, err)
	}

	return parseHolders(out), nil
}

// maxHolderName bounds the name of a process kept from lsof's output.
const maxHolderName = 64

// parseHolders reads lsof's field output: a process ("p"), its command
// ("c"), then the files it has open ("n"). The command is a name read
// from another program: it is cut, and what does not print is dropped.
func parseHolders(out []byte) map[string]string {
	found := make(map[string]string)
	command := ""

	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}

		switch line[0] {
		case 'p':
			command = ""
		case 'c':
			command = printable(line[1:])
		case 'n':
			if _, seen := found[line[1:]]; !seen && command != "" {
				found[line[1:]] = command
			}
		}
	}

	return found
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
