package artifacts

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/unix"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/adzpm/broom/internal/plist"
)

// Git answers two questions about folders of a repository: whether it
// tracks a file in them, and whether it ignores them. It reads what
// git reads for that (the index, the repository's own ignore files and
// configuration) and changes nothing.
type Git interface {
	// Tracked reports, for each folder (below root, with forward
	// slashes, spelled as on disk), whether git tracks a file in it.
	// An error means git could not tell, about any of them.
	Tracked(ctx context.Context, root string, folders []string) (map[string]bool, error)
	// Ignored reports, for each folder, whether git ignores it. An
	// error means git could not tell.
	Ignored(ctx context.Context, root string, folders []string) (map[string]bool, error)
}

// Why git could not be asked, or did not answer.
var (
	// ErrNoGit: no git is installed where broom looks for one.
	ErrNoGit = errors.New("git was not found")
	// errGitOutput: git printed something that is not a list of paths.
	errGitOutput = errors.New("git printed something that is not a list of paths")
	// errGitSaid: git wrote an error, or a warning, as it answered:
	// an index it could not read in full is not an answer.
	errGitSaid = errors.New("git reported a problem")
	// errSplitIndex: the repository keeps a split index, and git sets
	// the date of the shared part each time it reads it. A scan
	// changes nothing, so such a repository is not asked.
	errSplitIndex = errors.New("the repository has a split index, which git changes when it reads it")
	// errNotAFile: a file git would read is not a regular file (a
	// named pipe would keep git waiting).
	errNotAFile = errors.New("a file git would read is not a regular file")
)

// maxPathLength bounds one path git prints; a longer one is not a path.
const maxPathLength = 64 * 1024

// maxGitFile bounds what is read of the small files that say where a
// repository keeps its data (.git as a file, commondir).
const maxGitFile = 4096

// literalSpec is how a folder, or a folder above it, is named to git:
// literally (a name with * or ? in it means itself), in any letter
// case. Git folds the case of ASCII letters only, so a pathspec never
// holds anything else: see pathspecs.
func literalSpec(path string) string { return ":(literal,icase)" + path }

// pathspecs are the pathspecs that ask git about the folders. A folder
// of plain ASCII is named whole. For one with a letter outside ASCII,
// the pathspec stops at the folder above that letter (none at all when
// it is in the first component), and broom compares what git prints:
// git compares letters outside ASCII exactly, and whether it composes
// accented letters depends on the repository, while a Mac volume finds
// "Проект" under "проект" and "й" written as one character or two.
// A pathspec also stops at a repository inside root (a submodule), so
// that git is not asked about paths it hands to another repository.
func pathspecs(root string, folders []string) []string {
	var specs []string

	for _, f := range folders {
		comps := strings.Split(f, "/")
		prefix := make([]string, 0, len(comps))

		for i, c := range comps {
			if !ascii(c) {
				break
			}

			prefix = append(prefix, c)

			var st unix.Stat_t

			if i < len(comps)-1 && unix.Lstat(filepath.Join(root, filepath.FromSlash(strings.Join(prefix, "/")), ".git"),
				&st) == nil {
				break
			}
		}

		if len(prefix) == 0 {
			return nil // the whole index
		}

		spec := literalSpec(strings.Join(prefix, "/"))
		if !slices.Contains(specs, spec) {
			specs = append(specs, spec)
		}
	}

	return specs
}

func ascii(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}

	return true
}

// folded is a set of folders, by the name a Mac volume compares them
// by.
type folded map[string][]string

func foldAll(folders []string) folded {
	m := make(folded, len(folders))
	for _, f := range folders {
		k := fold(f)
		m[k] = append(m[k], f)
	}

	return m
}

// nulPaths splits what git prints with -z.
func nulPaths(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexByte(data, 0); i >= 0 {
		return i + 1, data[:i], nil
	}

	if atEOF && len(data) > 0 {
		return 0, nil, errGitOutput // not ended as -z ends every path
	}

	return 0, nil, nil
}

// trackedIn reads what 'git ls-files -z' printed and says which of the
// folders hold a tracked path: the path itself, or a folder above it,
// is one of them, compared the way a Mac volume compares names.
func trackedIn(out io.Reader, folders []string) (map[string]bool, error) {
	want := foldAll(folders)
	tracked := make(map[string]bool, len(folders))

	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, bufio.MaxScanTokenSize), maxPathLength)
	sc.Split(nulPaths)

	for sc.Scan() {
		path := fold(sc.Text())

		for i := 0; i <= len(path); i++ {
			if i < len(path) && path[i] != '/' {
				continue
			}

			for _, f := range want[path[:i]] {
				tracked[f] = true
			}
		}
	}

	err := sc.Err()
	if err != nil {
		return nil, err
	}

	return tracked, nil
}

// ignoredIn reads what 'git check-ignore -z' printed: the folders git
// ignores.
func ignoredIn(out io.Reader, folders []string) (map[string]bool, error) {
	want := foldAll(folders)
	ignored := make(map[string]bool, len(folders))

	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, bufio.MaxScanTokenSize), maxPathLength)
	sc.Split(nulPaths)

	for sc.Scan() {
		for _, f := range want[fold(strings.TrimSuffix(sc.Text(), "/"))] {
			ignored[f] = true
		}
	}

	err := sc.Err()
	if err != nil {
		return nil, err
	}

	return ignored, nil
}

var folder = cases.Fold()

// fold is a name as a Mac volume compares it: in any letter case, with
// accented letters written either way.
func fold(name string) string { return norm.NFC.String(folder.String(norm.NFC.String(name))) }

// gitComplaint returns the first line git wrote on its error output
// that is not advice, or nothing.
func gitComplaint(stderr []byte) string {
	for line := range strings.SplitSeq(string(stderr), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "hint:") {
			return line
		}
	}

	return ""
}

// safeToAsk checks, without reading anything but two small files that
// name other folders, that asking git about a repository neither
// changes it nor keeps git waiting: the files git reads are regular
// files (a named pipe for an index would hold git until the time is
// up), and the index is not split (git sets the date of the shared
// index each time it reads it). ignore adds what the question of
// ignored folders reads: the repository's own exclude file and the
// .gitignore files on the way to each folder.
func safeToAsk(root string, folders []string, ignore bool) error {
	gitDir, err := gitDirOf(root)
	if err != nil {
		return err
	}

	common := gitDir

	if text, err := readSmall(filepath.Join(gitDir, "commondir")); err == nil {
		common = filepath.Clean(filepath.Join(gitDir, strings.TrimSpace(text)))
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	checks := []string{
		filepath.Join(gitDir, "index"), filepath.Join(gitDir, "HEAD"), filepath.Join(common, "config"),
		filepath.Join(common, "objects", "info", "alternates"),
	}

	if ignore {
		checks = append(checks, filepath.Join(common, "info", "exclude"))

		for _, f := range folders {
			comps := strings.Split(f, "/")
			for i := range comps {
				checks = append(checks, filepath.Join(root, filepath.FromSlash(strings.Join(comps[:i], "/")), ".gitignore"))
			}
		}
	}

	for _, path := range checks {
		if err := fileOrNothing(path); err != nil {
			return err
		}
	}

	return splitIndex(gitDir)
}

// gitDirOf is the folder a repository keeps its data in: .git, or what
// a .git file names (a linked working tree, a submodule).
func gitDirOf(root string) (string, error) {
	dotGit := filepath.Join(root, ".git")

	var st unix.Stat_t

	if err := unix.Lstat(dotGit, &st); err != nil {
		return "", err
	}

	switch st.Mode & unix.S_IFMT {
	case unix.S_IFDIR:
		return dotGit, nil
	case unix.S_IFLNK:
		if err := unix.Stat(dotGit, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR {
			return "", fmt.Errorf("%w: %s", errNotAFile, dotGit)
		}

		return dotGit, nil
	}

	text, err := readSmall(dotGit)
	if err != nil {
		return "", err
	}

	dir, ok := strings.CutPrefix(strings.TrimSpace(text), "gitdir:")
	if !ok {
		return "", fmt.Errorf("%w: %s", errGitOutput, dotGit)
	}

	dir = strings.TrimSpace(dir)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}

	return filepath.Clean(dir), nil
}

// readSmall reads a small regular file, without following a link and
// without waiting on anything that is not a file.
func readSmall(path string) (string, error) {
	data, err := plist.ReadRegular(path, maxGitFile)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w: %s: %w", errNotAFile, path, err)
	}

	return string(data), err
}

// fileOrNothing reports a path that is there and is not a regular file
// (a link to one is fine: git follows it).
func fileOrNothing(path string) error {
	var st unix.Stat_t

	err := unix.Lstat(path, &st)

	switch {
	case errors.Is(err, unix.ENOENT), errors.Is(err, unix.ENOTDIR):
		return nil
	case err != nil:
		return err
	case st.Mode&unix.S_IFMT == unix.S_IFLNK:
		// A link is followed by git; a dangling one reads as nothing.
		if unix.Stat(path, &st) != nil {
			st.Mode = unix.S_IFREG
		}
	}

	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return fmt.Errorf("%w: %s", errNotAFile, path)
	}

	return nil
}

// splitIndex reports a repository whose index is split: its data
// folder holds a shared index.
func splitIndex(gitDir string) error {
	entries, err := os.ReadDir(gitDir)
	if err != nil {
		return err
	}

	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "sharedindex.") {
			return errSplitIndex
		}
	}

	return nil
}
