package large

// The external commands the module runs. All of them only read: lsof
// lists open files, mdls reads Spotlight's record of when a file was
// last opened, open -R shows a file in Finder. The check that only the
// engine changes the disk allows exactly these programs in this file.

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// commandTimeout bounds each external command: one that hangs counts
// as failed.
var commandTimeout = 20 * time.Second

// lsofPath is lsof on macOS, called by its full path so that nothing
// else of that name on PATH is run.
const lsofPath = "/usr/sbin/lsof"

// ErrNoOpenFiles is returned when the list of open files is unavailable.
var ErrNoOpenFiles = errors.New("the list of open files is unavailable")

// systemOpenFiles asks lsof for the open files of the user's processes
// (other users' processes are not visible without administrator
// rights). It reads; it never signals or changes a process. A list
// counts only when lsof ended by itself, with success, in time, and
// printed it to the end: what an lsof that was stopped or failed had
// printed is not the list of open files, and the files of every process
// after the cut would count as free.
func systemOpenFiles(uid int) OpenFiles {
	return func(ctx context.Context) (map[fileKey]string, error) {
		ctx, cancel := context.WithTimeout(ctx, commandTimeout)
		defer cancel()

		out, err := lsofCommand(ctx, openFilesArgs(uid)).Output()

		switch {
		case ctx.Err() != nil:
			return nil, errors.Join(ErrNoOpenFiles, ctx.Err())
		case err != nil:
			return nil, errors.Join(ErrNoOpenFiles, err)
		case len(out) == 0 || out[len(out)-1] != '\n':
			return nil, fmt.Errorf("%w: its output was cut short", ErrNoOpenFiles)
		}

		return parseLsof(out), nil
	}
}

// lsofCommand is lsof with its arguments, by its full path. Tests put a
// program of their own in its place.
var lsofCommand = func(ctx context.Context, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, lsofPath, args...) //nolint:gosec // a fixed program; fixed arguments
}

// openFilesArgs are lsof's arguments for the open files of a user's
// processes. -n -P: no name lookups; -w: no warnings; +c 0: whole
// command names; -F pcfDin: process id, command, and of each file its
// descriptor, device, inode and name (the names tell the program a
// process runs, its first "txt" file).
func openFilesArgs(uid int) []string {
	return []string{"-n", "-P", "-w", "+c", "0", "-u", strconv.Itoa(uid), "-F", "pcfDin"}
}

// openPath is the macOS open command.
const openPath = "/usr/bin/open"

// revealInFinder opens the folder of a file in Finder with the file
// selected. It changes nothing on disk.
func revealInFinder(ctx context.Context, path string) error {
	return exec.CommandContext(ctx, openPath, "-R", path).Run() //nolint:gosec // a fixed program and an absolute path
}

// mdlsPath is the macOS command that prints Spotlight metadata.
const mdlsPath = "/usr/bin/mdls"

// mdlsBatch is how many files one mdls call is asked about.
const mdlsBatch = 100

// Spotlight's attributes: the content types of a file, the last time
// it was opened and how often it was. For a file Spotlight has not
// indexed, mdls makes the date up from the modification time; only a
// use count shows that it is a record of opening. mdls prints them in
// this (alphabetical) order.
const (
	contentTypesKey = "kMDItemContentTypeTree"
	lastUsedKey     = "kMDItemLastUsedDate"
	useCountKey     = "kMDItemUseCount"
)

// programTypes are content types of program code.
var programTypes = []string{
	"public.executable", "public.unix-executable", "public.object-code", "com.apple.mach-o-binary",
	"com.apple.mach-o-dylib", "com.apple.mach-o-object", "com.microsoft.windows-executable",
	"com.microsoft.windows-dynamic-link-library",
}

// spotlightRecords asks Spotlight about each file: when it was last
// opened and whether it is program code. mdls reads the metadata store
// and the file's attributes, not its contents. Without Spotlight (or
// mdls) it returns nothing, and the scan goes by the files' own dates.
func spotlightRecords(ctx context.Context, paths []string) map[string]Recorded {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	out := make(map[string]Recorded)

	for start := 0; start < len(paths); start += mdlsBatch {
		batch := paths[start:min(start+mdlsBatch, len(paths))]

		records, ok := mdls(ctx, batch)
		if !ok {
			// One file that vanished stops mdls for the rest of the
			// batch: ask about each on its own.
			records = make([]Recorded, len(batch))

			for i, p := range batch {
				if one, single := mdls(ctx, []string{p}); single {
					records[i] = one[0]
				}
			}
		}

		for i, r := range records {
			if r != (Recorded{}) {
				out[batch[i]] = r
			}
		}
	}

	return out
}

// mdls runs mdls for the paths, all absolute. It reports false when
// mdls failed or did not answer for every path.
func mdls(ctx context.Context, paths []string) ([]Recorded, bool) {
	const name = "-name"

	args := append([]string{
		name, contentTypesKey, name, lastUsedKey, name, useCountKey, "-raw", "-nullMarker", "",
	}, paths...)

	raw, err := exec.CommandContext(ctx, mdlsPath, args...).Output() //nolint:gosec // a fixed program; paths are arguments
	if err != nil {
		return nil, false
	}

	return parseMdls(raw, len(paths))
}

// mdlsLayout is how mdls prints a date.
const mdlsLayout = "2006-01-02 15:04:05 -0700"

// mdlsFields is the number of values mdls prints per file.
const mdlsFields = 3

// parseMdls reads what mdls -raw prints for n files: for each, the
// content types, the last use date and the use count, all separated by
// NUL bytes, empty where a file has no value. A date counts only with
// a use count.
func parseMdls(raw []byte, n int) ([]Recorded, bool) {
	values := strings.Split(string(raw), "\x00")
	if len(values) != mdlsFields*n {
		return nil, false
	}

	records := make([]Recorded, n)

	for i := range n {
		types, date, uses := values[mdlsFields*i], values[mdlsFields*i+1], values[mdlsFields*i+2]

		t, err := time.Parse(mdlsLayout, strings.TrimSpace(date))
		count, countErr := strconv.Atoi(strings.TrimSpace(uses))

		if err == nil && countErr == nil && count > 0 {
			records[i].Opened = t
		}

		for _, p := range programTypes {
			if strings.Contains(types, `"`+p+`"`) {
				records[i].Program = true
			}
		}
	}

	return records, true
}
