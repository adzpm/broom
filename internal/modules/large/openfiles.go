package large

import (
	"bufio"
	"bytes"
	"context"
	"strconv"
	"strings"

	"github.com/adzpm/broom/internal/env"
)

// fileKey identifies a file by device and inode, however it is named.
type fileKey struct {
	dev, ino uint64
}

// OpenFiles lists the files that running processes hold open, with
// the name of one process holding each. It changes nothing.
type OpenFiles func(ctx context.Context) (map[fileKey]string, error)

// parseLsof reads lsof's field output: a "p" line starts a process,
// "c" names it, and each open file has an "f" (its descriptor), a "D"
// (device, hexadecimal), an "i" (inode) and an "n" (name) line. The
// first file of descriptor "txt" is the program the process runs, as
// the kernel names it: a reader of macOS that only reads files to index
// or draw them (env.IsSystemReader) holds none of them open for broom.
func parseLsof(out []byte) map[fileKey]string {
	r := lsofReader{open: make(map[fileKey]string)}

	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024) //nolint:mnd // generous line limits

	for sc.Scan() {
		if line := sc.Text(); line != "" {
			r.field(line[0], line[1:])
		}
	}

	r.process()

	return r.open
}

// lsofReader gathers what lsof printed. The files of a process count
// once all of it is read: the program it runs (its first "txt" file)
// comes after the folder it works in.
type lsofReader struct {
	open map[fileKey]string
	// programs are the program of each process, by its id.
	programs         map[int]string
	pid              int
	command, fd, exe string
	keys             []fileKey
	dev              uint64
	haveDev          bool
}

// field reads one line of lsof's output.
func (r *lsofReader) field(kind byte, value string) {
	switch kind {
	case 'p':
		r.process()

		r.pid, _ = strconv.Atoi(value)
	case 'c':
		r.command = value
	case 'f':
		r.fd, r.haveDev = value, false
	case 'D':
		d, err := strconv.ParseUint(strings.TrimPrefix(value, "0x"), 16, 64)
		r.dev, r.haveDev = d, err == nil
	case 'i':
		if ino, err := strconv.ParseUint(value, 10, 64); err == nil && r.haveDev {
			r.keys = append(r.keys, fileKey{dev: r.dev, ino: ino})
		}
	case 'n':
		if r.fd == "txt" && r.exe == "" {
			r.exe = value
		}
	}
}

// process ends the process read so far, and starts the next.
func (r *lsofReader) process() {
	if r.programs != nil && r.exe != "" {
		r.programs[r.pid] = r.exe
	}

	if !env.IsSystemReader(r.exe) {
		for _, key := range r.keys {
			if _, seen := r.open[key]; !seen {
				r.open[key] = r.command
			}
		}
	}

	r.pid, r.command, r.fd, r.exe, r.keys, r.haveDev = 0, "", "", "", nil, false
}
