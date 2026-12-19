package artifacts

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/adzpm/broom/internal/env"
)

// Open is a path a running process holds open, or works in.
type Open struct {
	// Path is the path, decoded from what lsof printed.
	Path string
	// Command names the process.
	Command string
	// Cwd tells that the process works in the folder: it is its
	// current directory, not a file it opened.
	Cwd bool
	// Uncertain tells that the rest of the name could not be decoded:
	// Path is then the folder the open file lies somewhere below.
	Uncertain bool
}

// OpenFiles lists the paths running processes hold open and the
// folders they work in. It changes nothing.
type OpenFiles func(ctx context.Context) ([]Open, error)

// maxLsofLine bounds one line of what lsof prints.
const maxLsofLine = 1024 * 1024

// errLsofOutput: lsof printed something that is not its field output,
// or stopped in the middle of a line.
var errLsofOutput = errors.New("lsof printed something broom cannot read")

// readLsof reads lsof's field output: a "p" line starts a process, a
// "c" line names it, and each open file has an "f" line (its
// descriptor: a number, or "cwd" for the current directory, "txt" for
// program code) and an "n" line (its name). Anything else, or a last
// line that is not ended, is an error: a list read in part is no list.
// A reader of macOS that only reads files to index or draw them
// (env.IsSystemReader, told by the program the process runs, its first
// "txt" file) holds nothing open for broom: its files are left out.
func readLsof(out []byte) ([]Open, error) {
	return new(lsofReader).read(out)
}

// read is readLsof, into r.
func (r *lsofReader) read(out []byte) ([]Open, error) {
	if len(out) == 0 || out[len(out)-1] != '\n' {
		return nil, fmt.Errorf("%w: output cut short", errLsofOutput)
	}

	process := false

	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), maxLsofLine) //nolint:mnd // generous line limits

	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			return nil, fmt.Errorf("%w: an empty line", errLsofOutput)
		}

		value := line[1:]

		switch line[0] {
		case 'p':
			if value == "" || strings.Trim(value, "0123456789") != "" {
				return nil, fmt.Errorf("%w: process %q", errLsofOutput, value)
			}

			r.process()

			r.pid, _ = strconv.Atoi(value)
			process = true
		case 'c':
			r.command = value
		case 'f':
			r.fd = value
		case 'n':
			if !process {
				return nil, fmt.Errorf("%w: a name before any process", errLsofOutput)
			}

			r.name(value)
		default:
			return nil, fmt.Errorf("%w: field %q", errLsofOutput, line[:1])
		}
	}

	err := sc.Err()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errLsofOutput, err)
	}

	r.process()

	return r.opens, nil
}

// lsofReader gathers what lsof printed. The files of a process count
// once all of it is read: the program it runs (its first "txt" file)
// comes after the folder it works in.
type lsofReader struct {
	opens, mine []Open
	// programs are the program of each process, by its id, when asked.
	programs         map[int]string
	pid              int
	command, fd, exe string
}

// process ends the process read so far, and starts the next.
func (r *lsofReader) process() {
	if r.programs != nil && r.exe != "" {
		r.programs[r.pid] = r.exe
	}

	if !env.IsSystemReader(r.exe) {
		r.opens = append(r.opens, r.mine...)
	}

	r.mine, r.pid, r.command, r.fd, r.exe = nil, 0, "", "", ""
}

// name reads a file of the process.
func (r *lsofReader) name(value string) {
	read := decoded(value, r.command, r.fd == "cwd")
	if r.fd == "txt" && r.exe == "" && len(read) > 0 && !read[0].Uncertain {
		r.exe = read[0].Path
	}

	r.mine = append(r.mine, read...)
}

// decoded is what an "n" line stands for. lsof writes a backslash as
// \\, a tab, line feed, carriage return, backspace and form feed as \t,
// \n, \r, \b and \f, another control character as ^ and a letter (^A
// for 1), and a byte it does not call printable as \xNN. A ^ followed
// by such a letter may also be just that, written in a name: both are
// listed. What cannot be decoded makes an uncertain entry for the
// folder above it. A name that is not a path (a pipe, a socket) is
// nothing.
func decoded(value, command string, cwd bool) []Open {
	plain, carets, ok := unescape(value, false)

	var out []Open

	add := func(path string, uncertain bool) {
		if filepath.IsAbs(path) {
			out = append(out, Open{Path: filepath.Clean(path), Command: command, Cwd: cwd, Uncertain: uncertain})
		}
	}

	if !ok {
		add(filepath.Dir(plain), true)

		return out
	}

	add(plain, false)

	if carets > 0 {
		literal, _, _ := unescape(value, true)
		add(literal, false)
	}

	if carets > 1 {
		// Mixed readings are not listed one by one: the open file is
		// somewhere below the folder before the first caret.
		prefix, _, _ := unescape(value[:strings.IndexByte(value, '^')], true)
		add(filepath.Dir(prefix), true)
	}

	return out
}

// unescape decodes a name lsof printed. With literal, ^ stands for
// itself. It returns the name, the number of carets read as control
// characters, and false with what was decoded so far when a sequence
// cannot be decoded.
func unescape(s string, literal bool) (string, int, bool) {
	var (
		b      strings.Builder
		carets int
	)

	for i := 0; i < len(s); i++ {
		c := s[i]

		switch {
		case c == '\\':
			value, n, ok := escaped(s[i+1:])
			if !ok {
				return b.String(), carets, false
			}

			b.WriteByte(value)

			i += n
		case c == '^' && !literal && i+1 < len(s) && (s[i+1] >= '@' && s[i+1] <= '_' || s[i+1] == '?'):
			i++
			carets++

			if s[i] == '?' {
				b.WriteByte(0x7f) //nolint:mnd // delete
			} else {
				b.WriteByte(s[i] - '@')
			}
		default:
			b.WriteByte(c)
		}
	}

	return b.String(), carets, true
}

// escaped decodes what follows a backslash: the byte, and how many
// bytes of s it took.
func escaped(s string) (byte, int, bool) {
	if s == "" {
		return 0, 0, false
	}

	switch s[0] {
	case '\\':
		return '\\', 1, true
	case 't':
		return '\t', 1, true
	case 'n':
		return '\n', 1, true
	case 'r':
		return '\r', 1, true
	case 'b':
		return '\b', 1, true
	case 'f':
		return '\f', 1, true
	case 'x':
		if len(s) < 3 || !isHex(s[1]) || !isHex(s[2]) {
			return 0, 0, false
		}

		return hexValue(s[1])<<4 | hexValue(s[2]), 3, true //nolint:mnd // a nibble; x and two digits
	default:
		return 0, 0, false
	}
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

func hexValue(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10 //nolint:mnd // hexadecimal
	case c >= 'A':
		return c - 'A' + 10 //nolint:mnd // hexadecimal
	default:
		return c - '0'
	}
}

// unknownHolder stands for a process that may hold a folder open,
// when the list of open files could not be read, or a name in it could
// not be decoded.
const unknownHolder = "a process that may have it open"

// openIndex answers which process holds something below a folder.
type openIndex struct {
	// all are the open paths, and cwd the working folders, sorted;
	// uncertain the folders below which an open file of a name that
	// could not be decoded lies.
	all, cwd, uncertain []Open
}

func newOpenIndex(opens []Open) openIndex {
	byPath := func(a, b Open) int { return strings.Compare(a.Path, b.Path) }

	sorted := slices.SortedFunc(slices.Values(opens), byPath)

	var x openIndex

	for _, o := range sorted {
		switch {
		case o.Uncertain:
			x.uncertain = append(x.uncertain, o)
		case o.Cwd:
			x.all = append(x.all, o)
			x.cwd = append(x.cwd, o)
		default:
			x.all = append(x.all, o)
		}
	}

	return x
}

// below returns a process of the list that has the folder, or
// something below it, open; empty when none has.
func below(list []Open, folder string) string {
	i, _ := slices.BinarySearchFunc(list, folder, func(o Open, p string) int { return strings.Compare(o.Path, p) })

	for ; i < len(list); i++ {
		p := list[i].Path

		switch {
		case p == folder || strings.HasPrefix(p, folder+"/"):
			return cmpOr(list[i].Command, "?")
		case !strings.HasPrefix(p, folder):
			return ""
		}
	}

	return ""
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

// within reports whether path is folder or lies below it.
func within(path, folder string) bool {
	return path == folder || strings.HasPrefix(path, folder+"/") || folder == "/"
}

// spellings are the paths a folder can be reported under: as the scan
// named it, and with the links above it resolved (lsof names /var as
// /private/var).
func spellings(path string) []string {
	out := []string{path}

	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		if resolved := filepath.Join(dir, filepath.Base(path)); resolved != path {
			out = append(out, resolved)
		}
	}

	return out
}

// holder says what keeps an artifact in use: a process with a file
// inside it open, or one working in its project. inProject tells the
// second. A name that could not be decoded counts when the artifact
// may lie on its way: the holder is then unknownHolder, unless all of
// the name that could be read already lies inside.
func (x openIndex) holder(artifact, project string) (string, bool) {
	for _, p := range spellings(artifact) {
		if h := below(x.all, p); h != "" {
			return h, false
		}

		for _, o := range x.uncertain {
			switch {
			case within(o.Path, p):
				return cmpOr(o.Command, "?"), false
			case within(p, o.Path):
				return unknownHolder, false
			}
		}
	}

	for _, p := range spellings(project) {
		if h := below(x.cwd, p); h != "" {
			return h, true
		}

		for _, o := range x.uncertain {
			if o.Cwd && (within(o.Path, p) || within(p, o.Path)) {
				return unknownHolder, true
			}
		}
	}

	return "", false
}

// markInUse marks the artifacts a running process has open or works
// in. When the list is unavailable, every artifact counts as possibly
// in use: none is then taken without the user pointing at it.
func markInUse(ctx context.Context, artifacts []Artifact, openFiles OpenFiles) {
	if len(artifacts) == 0 || openFiles == nil {
		return
	}

	opens, err := openFiles(ctx)
	index := newOpenIndex(opens)

	for i := range artifacts {
		a := &artifacts[i]

		if err != nil {
			a.Holder, a.InProject = unknownHolder, false
		} else {
			a.Holder, a.InProject = index.holder(a.Finding.Path, a.Project)
		}

		a.Finding.RunningApp = a.Holder
	}
}
