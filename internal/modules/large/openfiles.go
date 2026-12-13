package large

import (
	"bufio"
	"bytes"
	"context"
	"strconv"
	"strings"
)

// fileKey identifies a file by device and inode, however it is named.
type fileKey struct {
	dev, ino uint64
}

// OpenFiles lists the files that running processes hold open, with
// the name of one process holding each. It changes nothing.
type OpenFiles func(ctx context.Context) (map[fileKey]string, error)

// parseLsof reads lsof's field output: a "p" line starts a process,
// "c" names it, and each open file has a "D" (device, hexadecimal) and
// an "i" (inode) line.
func parseLsof(out []byte) map[fileKey]string {
	open := make(map[fileKey]string)

	var (
		command string
		dev     uint64
		haveDev bool
	)

	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024) //nolint:mnd // generous line limits

	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}

		value := line[1:]

		switch line[0] {
		case 'p':
			command, haveDev = "", false
		case 'c':
			command = value
		case 'f':
			haveDev = false
		case 'D':
			d, err := strconv.ParseUint(strings.TrimPrefix(value, "0x"), 16, 64)
			dev, haveDev = d, err == nil
		case 'i':
			ino, err := strconv.ParseUint(value, 10, 64)
			if err != nil || !haveDev {
				continue
			}

			key := fileKey{dev: dev, ino: ino}
			if _, seen := open[key]; !seen {
				open[key] = command
			}
		}
	}

	return open
}
