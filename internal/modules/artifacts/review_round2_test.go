package artifacts

// Tests written during the second review of pull request 46, at
// 30e092dd. The first failed on that head; the others close gaps that
// fault injection showed in the module's tests. (The review's fourth,
// the real lsof stopped at deadlines, is not kept: it races when lsof
// ends right at a deadline, and TestAnLsofThatDidNotFinishGivesNoList
// holds the same with a program in lsof's place.)

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env/envtest"
)

// MINOR. Fails at 30e092dd. The ignore question reads the ignore file
// the repository's own configuration names (core.excludesFile), which
// may be any file outside the repository: git opens it, and what it
// holds decides what counts as ignored. The page says git reads the
// repository's ignore files, and the files checked before git is asked
// (so that a named pipe does not hold it) do not include this one.
// "-c core.excludesFile=/dev/null" among gitSettings keeps git from it,
// on every git broom may pick.
func TestReviewAnIgnoreFileOutsideTheRepositoryIsNotRead(t *testing.T) {
	g := realGit(t)

	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	dir := filepath.Join(base, "repo")
	outside := filepath.Join(base, "elsewhere.txt")

	require.NoError(t, os.MkdirAll(filepath.Join(dir, "dist"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "a.js"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(outside, []byte("dist\n"), 0o644))
	gitDo(t, dir, "init", "-q")
	gitDo(t, dir, "config", "core.excludesFile", outside)

	ignored, err := g.Ignored(context.Background(), dir, []string{"dist"})
	require.NoError(t, err)
	assert.False(t, ignored["dist"], "nothing of the repository ignores dist; a file outside it was read")
}

// Passes at 30e092dd; no test of the module covers it (asking only
// about the first 200 folders goes unnoticed for the ignore question).
func TestReviewMoreIgnoredFoldersThanOneQuestionHolds(t *testing.T) {
	g := realGit(t)

	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	folders := make([]string, 0, 450)

	for i := range 450 {
		rel := "p" + strconv.Itoa(i) + "/dist"
		folders = append(folders, rel)
		require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.FromSlash(rel)), 0o755))
	}

	require.NoError(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("dist/\n"), 0o644))
	gitDo(t, dir, "init", "-q")

	ignored, err := g.Ignored(context.Background(), dir, folders)
	require.NoError(t, err)

	for _, f := range folders {
		assert.True(t, ignored[f], f)
	}
}

// Passes at 30e092dd; no test of the module covers it (a pathspec that
// does not stop at a repository inside goes unnoticed). The index of
// the outer repository holds the inner one as a gitlink, and git
// refuses a pathspec that reaches into it: without the stop the outer
// repository would not answer for any of its folders.
func TestReviewARepositoryHeldAsAGitlink(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/outer/package.json", "code/outer/dist/a.js", "code/outer/libs/in/package.json",
		"code/outer/libs/in/dist/a.js", "code/outer/libs/in/node_modules/x/i.js")

	for _, rel := range []string{"code/outer", "code/outer/libs/in"} {
		require.NoError(t, os.WriteFile(e.HomePath(filepath.FromSlash(rel), ".gitignore"),
			[]byte("dist/\nnode_modules/\n"), 0o644))
	}

	inner := e.HomePath("code", "outer", "libs", "in")
	gitDo(t, inner, "init", "-q")
	gitDo(t, inner, "add", "package.json", ".gitignore")
	gitDo(t, inner, "commit", "-qm", "inner")

	outer := e.HomePath("code", "outer")
	gitDo(t, outer, "init", "-q")
	gitDo(t, outer, "-c", "advice.addEmbeddedRepo=false", "add", "package.json", ".gitignore", "libs/in")
	gitDo(t, outer, "commit", "-qm", "outer")

	res := scanWith(t, e, config.Config{}, realGit(t), opened())

	assert.Equal(t, []string{"code/outer/dist", "code/outer/libs/in/dist", "code/outer/libs/in/node_modules"},
		rels(e, res))
	assert.Empty(t, res.warnings, "git answered for both repositories")
}
