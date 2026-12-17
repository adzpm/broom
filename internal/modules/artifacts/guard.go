package artifacts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
)

// Why the guard holds a folder back, right before it would move.
var (
	errNoLongerArtifact = errors.New("it no longer lies next to the file of its project")
	errInUseNow         = errors.New("a running process opened it, or works in its project, since it was confirmed")
	errInUseUnknown     = errors.New("whether a running process holds it could not be checked")
)

// guard checks a folder again right before the engine moves it: it
// still fits a row of the table, git still vouches for it as at the
// scan (no repository tracks a file in it; one of an ordinary name is
// still ignored), and no running process opened it or started working
// in its project since the confirmation. A file of the project removed,
// a "git add", or a program started in the project since keeps the
// folder where it is. A folder that was in use at the confirmation
// goes only because the user insisted on it, so it is not asked about
// again; one whose use cannot be checked now stays.
func guard(e env.Env, git Git, openFiles OpenFiles) func(ctx context.Context, f core.Finding) error {
	return func(ctx context.Context, f core.Finding) error {
		k, project := qualify(e, f.Path)
		if k == nil {
			return errNoLongerArtifact
		}

		v := vouchFor(ctx, git, []question{{path: f.Path, kind: k, repos: reposAbove(e, filepath.Dir(f.Path))}})[0]
		if !v.keep {
			return v.reason
		}

		if f.RunningApp != "" || openFiles == nil {
			return nil
		}

		opens, err := openFiles(ctx)
		if err != nil {
			return errInUseUnknown
		}

		if holder, _ := newOpenIndex(opens).holder(f.Path, project); holder != "" {
			return fmt.Errorf("%w: %s", errInUseNow, holder)
		}

		return nil
	}
}

// qualify finds the row of the table a folder fits now, by what lies
// next to it, in it, and, for a Python folder, in the folders above it
// below the home directory; and the project it belongs to.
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

	for above := dir; above != e.Home && above != filepath.Dir(above); above = filepath.Dir(above) {
		names, err := list(above)
		if err == nil && names.python() {
			python = above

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

// list is what a folder holds directly.
func list(dir string) (listing, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return listing{}, err
	}

	return listOf(entries), nil
}
