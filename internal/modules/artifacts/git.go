package artifacts

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Git tells whether git tracks files in folders of a repository. It
// reads and changes nothing but what git reads: the index.
type Git interface {
	// Tracked reports, for each folder (below root, with forward
	// slashes), whether git tracks a file in it. An error means git
	// could not tell, about any of them.
	Tracked(ctx context.Context, root string, folders []string) (map[string]bool, error)
}

// ErrNoGit is returned when no git is installed where broom looks for
// one.
var ErrNoGit = errors.New("git was not found")

// errGitOutput is returned when git said more than a path list.
var errGitOutput = errors.New("git printed something that is not a list of paths")

// maxPathLength bounds one path git prints; a longer one is not a path.
const maxPathLength = 64 * 1024

// pathspec is how a folder is named to git: literally (a name with *
// or ? in it means itself), in any letter case (the volume does not
// tell them apart, and the index may have either).
func pathspec(folder string) string { return ":(literal,icase)" + folder }

// trackedIn reads what 'git ls-files -z' printed for the folders and
// says which of them hold a tracked path. Names are compared the way
// a Mac volume compares them: in any letter case, with accents written
// either way.
func trackedIn(out io.Reader, folders []string) (map[string]bool, error) {
	tracked := make(map[string]bool, len(folders))

	keys := make([]string, len(folders))
	for i, f := range folders {
		keys[i] = fold(f)
	}

	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 0, bufio.MaxScanTokenSize), maxPathLength)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, 0); i >= 0 {
			return i + 1, data[:i], nil
		}

		if atEOF && len(data) > 0 {
			return 0, nil, errGitOutput // not ended as -z ends every path
		}

		return 0, nil, nil
	})

	for sc.Scan() {
		path := fold(sc.Text())

		for i, folder := range folders {
			if path == keys[i] || strings.HasPrefix(path, keys[i]+"/") {
				tracked[folder] = true
			}
		}
	}

	err := sc.Err()
	if err != nil {
		return nil, err
	}

	return tracked, nil
}

// fold is a name as a Mac volume compares it.
func fold(name string) string { return strings.ToLower(norm.NFC.String(name)) }
