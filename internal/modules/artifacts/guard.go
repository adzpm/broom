package artifacts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// Why the guard holds a folder back, right before it would move.
var (
	errNoLongerArtifact = errors.New("it no longer lies next to the file of its project")
	errTracked          = errors.New("git tracks files in it now")
	errGitUnknown       = errors.New("git could not tell whether it tracks files in it")
	errNotInRepo        = errors.New("it is no longer in a git repository that vouches for it")
)

// guard checks a folder again right before the engine moves it: it
// still fits a row of the table, and git, where it is asked, still
// tracks nothing in it. A file of the project removed, or a "git add"
// since the scan, keeps the folder where it is. Whether a process
// holds it is not asked here: the interface and the command line
// asked right before the confirmation, and a folder in use goes only
// when the user insisted on it.
func guard(e env.Env, git Git) func(ctx context.Context, f core.Finding) error {
	return func(ctx context.Context, f core.Finding) error {
		k, _ := qualify(e, f.Path)
		if k == nil {
			return errNoLongerArtifact
		}

		return vouched(ctx, e, git, f.Path, k)
	}
}

// qualify finds the row of the table a folder fits now, by what lies
// next to it, in it, and, for a Python folder, in the folders above it
// up to the home directory; and the project it belongs to.
func qualify(e env.Env, path string) (*Kind, string) {
	var st unix.Stat_t

	if unix.Lstat(path, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return nil, ""
	}

	dir := filepath.Dir(path)

	beside, err := list(dir)
	if err != nil {
		return nil, ""
	}

	python := ""

	for above := dir; ; above = filepath.Dir(above) {
		names, err := list(above)
		if err == nil && names.python() {
			python = above

			break
		}

		if above == e.Home || above == filepath.Dir(above) {
			break
		}
	}

	holds := func(inside string) bool {
		var in unix.Stat_t

		return unix.Lstat(filepath.Join(path, inside), &in) == nil && in.Mode&unix.S_IFMT == unix.S_IFREG
	}

	k := match(filepath.Base(path), beside, python != "", holds)
	if k == nil {
		return nil, ""
	}

	if k.Python && python != "" && !beside.any(k.Next) {
		return k, python
	}

	return k, dir
}

// list is what a folder holds directly, sorted.
func list(dir string) (listing, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	names := make(listing, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	slices.Sort(names)

	return names, nil
}

// vouched applies the git condition to one folder: what the scan
// applies to all of them at once (see scanner.vouch).
func vouched(ctx context.Context, e env.Env, git Git, path string, k *Kind) error {
	strict := Generic(filepath.Base(path)) || k.InRepo
	r := repoAbove(e, filepath.Dir(path))

	switch {
	case r.root == "" && k.InRepo:
		return errNotInRepo
	case r.root == "":
		return nil
	case !r.git && strict:
		return errNotInRepo
	case !r.git:
		return nil
	}

	rel, err := filepath.Rel(r.root, path)
	if err != nil {
		return errGitUnknown
	}

	rel = filepath.ToSlash(rel)

	tracked, err := git.Tracked(ctx, r.root, []string{rel})
	if err != nil && strict {
		return errGitUnknown
	}

	// A name git need not vouch for goes when git cannot tell.
	if tracked[rel] {
		return errTracked
	}

	return nil
}
