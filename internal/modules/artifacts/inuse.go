package artifacts

import (
	"bufio"
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
)

// Open is a path a running process holds open, or works in.
type Open struct {
	// Path is the path as lsof prints it.
	Path string
	// Command names the process.
	Command string
	// Cwd tells that the process works in the folder: it is its
	// current directory, not a file it opened.
	Cwd bool
}

// OpenFiles lists the paths running processes hold open and the
// folders they work in. It changes nothing.
type OpenFiles func(ctx context.Context) ([]Open, error)

// maxLsofLine bounds one line of what lsof prints.
const maxLsofLine = 1024 * 1024

// parseLsof reads lsof's field output: a "p" line starts a process, a
// "c" line names it, and each open file has an "f" line (its
// descriptor: a number, or "cwd" for the current directory, "txt" for
// program code) and an "n" line (its name).
func parseLsof(out []byte) []Open {
	var (
		opens   []Open
		command string
		fd      string
	)

	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), maxLsofLine) //nolint:mnd // generous line limits

	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}

		value := line[1:]

		switch line[0] {
		case 'p':
			command, fd = "", ""
		case 'c':
			command = value
		case 'f':
			fd = value
		case 'n':
			if filepath.IsAbs(value) {
				opens = append(opens, Open{Path: filepath.Clean(value), Command: command, Cwd: fd == "cwd"})
			}
		}
	}

	return opens
}

// unknownHolder stands for a process that may hold a folder open,
// when the list of open files could not be read.
const unknownHolder = "a process that may have it open"

// openIndex answers which process holds something below a folder.
type openIndex struct {
	// all are the open paths, and cwd the working folders, sorted.
	all, cwd []Open
}

func newOpenIndex(opens []Open) openIndex {
	byPath := func(a, b Open) int { return strings.Compare(a.Path, b.Path) }

	all := slices.SortedFunc(slices.Values(opens), byPath)
	cwd := slices.DeleteFunc(slices.Clone(all), func(o Open) bool { return !o.Cwd })

	return openIndex{all: all, cwd: cwd}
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
// second.
func (x openIndex) holder(artifact, project string) (string, bool) {
	for _, p := range spellings(artifact) {
		if h := below(x.all, p); h != "" {
			return h, false
		}
	}

	for _, p := range spellings(project) {
		if h := below(x.cwd, p); h != "" {
			return h, true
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
