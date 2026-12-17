package artifacts

// Tests that hold the git questions, the reader of open files and the
// guard to what the review of pull request 46 found: each fails when
// one piece of the hardening is taken away.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
)

// withGitEnv runs a test with one variable taken out of git's
// environment, as a git that does not know it would behave.
func withGitEnv(t *testing.T, without string) {
	t.Helper()

	was := gitEnv
	gitEnv = slices.DeleteFunc(slices.Clone(gitEnv), func(kv string) bool { return strings.HasPrefix(kv, without+"=") })

	t.Cleanup(func() { gitEnv = was })
}

// Neither belt is relied on alone: with either variable left out (a
// git too old for GIT_NO_LAZY_FETCH, or one that would ignore
// GIT_ALLOW_PROTOCOL), no program a repository names runs. Removing
// either from gitEnv makes the other case run the program.
func TestNoProgramOfARepositoryRunsWithEitherBeltAlone(t *testing.T) {
	g := realGit(t)

	for _, without := range []string{"GIT_NO_LAZY_FETCH", "GIT_ALLOW_PROTOCOL"} {
		t.Run("without "+without, func(t *testing.T) {
			withGitEnv(t, without)

			for name, remote := range remotes {
				dir, mark := lazyRepository(t, remote)

				_, _ = g.Tracked(context.Background(), dir, []string{"build", "vendor"})
				_, _ = g.Ignored(context.Background(), dir, []string{"build", "vendor"})

				assert.NoFileExists(t, mark, "git ran a program the repository names (%s) without %s", name, without)
			}
		})
	}
}

// What git runs with, piece by piece: each of these keeps git from
// reading or running something of the user's, the system's or the
// repository's.
func TestGitRunsHardened(t *testing.T) {
	for _, kv := range []string{
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL=none", "GIT_NO_LAZY_FETCH=1",
		"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C",
	} {
		assert.Contains(t, gitEnv, kv)
	}

	for _, kv := range gitEnv {
		assert.False(t, strings.HasPrefix(kv, "HOME="), "no home: no configuration and no ignore file of the user")
	}

	for _, args := range [][]string{gitArgs(nil), ignoreArgs()} {
		joined := strings.Join(args, " ")
		assert.Contains(t, joined, "-c core.fsmonitor=false")
		assert.Contains(t, joined, "-c core.hooksPath=/dev/null")
	}
}

// The real git sees what it is asked as a literal name, in any letter
// case: each asked on its own, so that one folder of the question does
// not answer for another.
func TestTheRealGitTakesNamesLiterallyInAnyCase(t *testing.T) {
	g := realGit(t)

	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	for _, rel := range []string{"oddXname/y", "Dist/a.js"} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o644))
	}

	commitAll(t, dir)

	got, err := g.Tracked(context.Background(), dir, []string{"odd*name"})
	require.NoError(t, err)
	assert.False(t, got["odd*name"], "a * in a name is not a pattern")

	got, err = g.Tracked(context.Background(), dir, []string{"dist"})
	require.NoError(t, err)
	assert.True(t, got["dist"], "the volume finds Dist under dist, and so does git")
}

// rename gives a folder another spelling on disk, as a user renaming
// it in the Finder does (git does not follow that on a Mac volume).
func rename(t *testing.T, dir, from, to string) {
	t.Helper()

	require.NoError(t, os.Rename(filepath.Join(dir, from), filepath.Join(dir, "tmp-rename")))
	require.NoError(t, os.Rename(filepath.Join(dir, "tmp-rename"), filepath.Join(dir, to)))
}

// Git folds the letter case of ASCII only, and composes accented
// letters only when the repository says so: broom folds what git
// prints, against the folder as the disk spells it.
func TestTheRealGitIsAskedAboutNamesOutsideASCII(t *testing.T) {
	g := realGit(t)

	nfc, nfd := norm.NFC.String("Мой"), norm.NFD.String("Мой")

	for name, c := range map[string]struct {
		parent, index, disk string
		precompose          string
	}{
		"Cyrillic in another case":       {"", "Проект", "проект", ""},
		"accented in another case":       {"", "Étude", "étude", ""},
		"composed in the index, not git": {"", nfc, nfd, "false"},
		"decomposed in the index":        {"", nfd, nfc, "false"},
		"deeper, in another case":        {"a", "Проект", "проект", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)

			parent := filepath.Join(dir, c.parent)
			file := filepath.Join(parent, c.index, "build", "gen.js")
			require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
			require.NoError(t, os.WriteFile(file, []byte("x"), 0o644))

			gitDo(t, dir, "init", "-q")

			if c.precompose != "" {
				gitDo(t, dir, "config", "core.precomposeunicode", c.precompose)
			}

			gitDo(t, dir, "add", ".")
			gitDo(t, dir, "commit", "-qm", "all")

			rename(t, parent, c.index, c.disk)

			folder := strings.TrimPrefix(c.parent+"/"+c.disk+"/build", "/")
			got, err := g.Tracked(context.Background(), dir, []string{folder})
			require.NoError(t, err)
			assert.True(t, got[folder], "git tracks %s/build/gen.js", c.index)
		})
	}
}

// Through the scan: a committed node_modules below a folder renamed
// in another case is not offered.
func TestACommittedFolderBelowARenamedOneStays(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/mono/Проект/package.json", "code/mono/Проект/node_modules/x/index.js")
	commitAll(t, e.HomePath("code", "mono"))
	rename(t, e.HomePath("code", "mono"), "Проект", "проект")

	assert.Empty(t, rels(e, scanRealGit(t, e)), "the node_modules is committed")
}

// A folder git ignores is offered; the real git reads the repository's
// .gitignore for it.
func TestTheRealGitSaysWhatItIgnores(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/app/package.json", "code/app/src/index.js", "code/app/dist/app.js", "code/app/build/x.js")
	require.NoError(t, os.WriteFile(e.HomePath("code", "app", ".gitignore"), []byte("/dist/\n"), 0o644))
	commitAll(t, e.HomePath("code", "app"))
	put(t, e, "code/app/dist/app.js", "code/app/build/x.js")

	res := scanRealGit(t, e)

	assert.Equal(t, []string{"code/app/dist"}, rels(e, res), "dist is ignored; build is someone's new work")
	assert.Equal(t, GitIgnored, artifactAt(t, e, res, "code/app/dist").Git)
}

// A file git would read that is not a regular file is not handed to
// git: a named pipe for an index, or for a .gitignore, would hold it
// until its time is up.
func TestNothingGitWouldWaitOnIsHandedToIt(t *testing.T) {
	g := realGit(t)

	for name, fifo := range map[string]string{
		"the index":   ".git/index",
		"a gitignore": "pkg/.gitignore",
		"HEAD":        ".git/HEAD",
	} {
		t.Run(name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)

			require.NoError(t, os.MkdirAll(filepath.Join(dir, "pkg", "dist"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "pkg", "dist", "a.js"), []byte("x"), 0o644))
			commitAll(t, dir)

			path := filepath.Join(dir, filepath.FromSlash(fifo))
			_ = os.Remove(path)
			require.NoError(t, syscall.Mkfifo(path, 0o644))

			_, errT := g.Tracked(context.Background(), dir, []string{"pkg/dist"})
			_, errI := g.Ignored(context.Background(), dir, []string{"pkg/dist"})

			if fifo != "pkg/.gitignore" {
				require.ErrorIs(t, errT, errNotAFile)
			}

			require.ErrorIs(t, errI, errNotAFile)
		})
	}
}

// guardFixture is a repository with a folder of each kind, scanned and
// confirmed, ready for the guard.
func guardFixture(t *testing.T, git *fakeGit, kinds map[string]string) (func(rel string) error, string) {
	t.Helper()

	e := envtest.New(t)
	app := repoAt(t, e, "code/app")

	for rel, file := range kinds {
		put(t, e, "code/app/"+file, "code/app/"+rel+"/x")
	}

	put(t, e, "code/plain/package.json", "code/plain/dist/x", "code/plain/node_modules/x")
	put(t, e, "code/hg/.hg/x", "code/hg/package.json", "code/hg/dist/x")

	findings := map[string]core.Finding{}

	for _, rel := range []string{"code/app/dist", "code/app/node_modules", "code/plain/dist", "code/plain/node_modules",
		"code/hg/dist"} {
		path := e.HomePath(filepath.FromSlash(rel))

		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err)

		rule := RuleBuild
		if strings.HasSuffix(rel, "node_modules") {
			rule = RuleDependencies
		}

		findings[rel] = core.Finding{Module: ModuleID, RuleID: rule, Path: path, Stamp: stamp}
	}

	opens := []Open{}
	m := testModule(git, func(context.Context) ([]Open, error) { return opens, nil })

	return func(rel string) error {
		f := findings[rel]

		return m.RuleFor(e, f).Guard(context.Background(), f)
	}, app
}

// The guard asks, right before the move, what the scan asked: git
// vouches for the folder as at the scan, whatever git says now.
func TestTheGuardAsksGitAgain(t *testing.T) {
	git := &fakeGit{}
	check, app := guardFixture(t, git, map[string]string{"dist": "package.json", "node_modules": "package.json"})

	git.ignore(app, "dist", "node_modules")
	require.NoError(t, check("code/app/dist"))
	require.NoError(t, check("code/app/node_modules"))

	// Not ignored any more: an ordinary name stays, the other goes.
	git.ignored = nil

	require.ErrorIs(t, check("code/app/dist"), errNotIgnored)
	require.NoError(t, check("code/app/node_modules"))

	// Git cannot answer: the same.
	git.err = errNotARepository

	require.ErrorIs(t, check("code/app/dist"), errGitUnknown)
	require.NoError(t, check("code/app/node_modules"))

	// Tracked now: neither goes.
	git.err = nil
	git.ignore(app, "dist", "node_modules")
	git.track(app, "dist/x")
	git.track(app, "node_modules/x")
	require.ErrorIs(t, check("code/app/dist"), errTracked)
	require.ErrorIs(t, check("code/app/node_modules"), errTracked)

	// Outside a repository, and in one that is not git's: an ordinary
	// name has nobody to vouch for it.
	require.ErrorIs(t, check("code/plain/dist"), errNoGitWord)
	require.NoError(t, check("code/plain/node_modules"))
	require.ErrorIs(t, check("code/hg/dist"), errNoGitWord)
}

// In use is asked again right before the move. A folder that was in
// use at the confirmation goes only because the user insisted on it.
func TestTheGuardAsksWhatIsInUseAgain(t *testing.T) {
	e := envtest.New(t)
	put(t, e, "code/app/package.json", "code/app/node_modules/x/index.js")

	path := e.HomePath("code", "app", "node_modules")
	stamp, err := safedelete.Stamp(path)
	require.NoError(t, err)

	f := core.Finding{Module: ModuleID, RuleID: RuleDependencies, Path: path, Stamp: stamp}

	var (
		opens   []Open
		openErr error
	)

	m := testModule(&fakeGit{}, func(context.Context) ([]Open, error) { return opens, openErr })
	check := func(f core.Finding) error { return m.RuleFor(e, f).Guard(context.Background(), f) }

	require.NoError(t, check(f))

	opens = []Open{{Path: e.HomePath("code", "app"), Command: "zsh", Cwd: true}}

	require.ErrorIs(t, check(f), errInUseNow, "a shell started in the project since the confirmation")

	insisted := f
	insisted.RunningApp = "zsh"
	require.NoError(t, check(insisted), "the user insisted on it")

	opens, openErr = nil, ErrNoOpenFiles

	require.ErrorIs(t, check(f), errInUseUnknown, "could not be checked is not free")
}

// The candidate itself is asked where it lies: never the home of a
// tool, a bundle, or anything directly in the home folder.
func TestTheCandidateItselfIsAsked(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "package.json", ".next/x", "build/x", "requirements.txt", "code/pkg/__pycache__/x.pyc",
		"code/app/package.json", "code/app/node_modules/Contents/Info.plist",
		"code/app2/package.json", "code/app2/node_modules/x/index.js",
		"code/venv-dir/.venv/pyvenv.cfg/x",
		"code/rust/Cargo.toml", "code/rust/target/inner/package.json", "code/rust/target/inner/node_modules/x/i.js",
		"code/Thing.app/Contents/Info.plist", "code/Thing.app/proj/package.json",
		"code/Thing.app/proj/node_modules/x/i.js",
	)

	res := scanHome(t, e, &fakeGit{})

	assert.Equal(t, []string{"code/app2/node_modules", "code/rust/target"}, rels(e, res),
		"nothing in the home folder; not a bundle; not a pyvenv.cfg that is a folder; nothing inside an artifact")
}

// An exclusion written in another letter case excludes too, and a
// configured folder written so is spelled as the disk spells it.
func TestNamesAreComparedAsTheVolumeDoes(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "Code/a/package.json", "Code/a/node_modules/x/index.js",
		"Code/b/package.json", "Code/b/node_modules/x/index.js")

	cfg := config.Config{
		Exclude:   []string{e.HomePath("code", "A")},
		Artifacts: config.Artifacts{Folders: []string{e.HomePath("CODE")}},
	}

	if _, err := os.Stat(e.HomePath("CODE")); err != nil {
		t.Skip("the volume tells letter cases apart")
	}

	held := e.HomePath("Code", "b", "node_modules", "x", "index.js")
	res := scanWith(t, e, cfg, &fakeGit{}, opened(Open{Path: held, Command: "node"}))

	assert.Equal(t, []string{"Code/b/node_modules"}, rels(e, res), "spelled as on disk, and ~/code/A excludes ~/Code/a")
	assert.Equal(t, "node", artifactAt(t, e, res, "Code/b/node_modules").Finding.RunningApp,
		"lsof prints the disk's spelling")
}

// The resolved spelling of a folder is tried too: lsof names a folder
// reached through a link by where it really is.
func TestAnOpenFileIsFoundThroughALinkAbove(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "real/app/package.json", "real/app/node_modules/x/index.js")
	envtest.Symlink(t, e.HomePath("real"), e.HomePath("code"))

	x := newOpenIndex([]Open{{Path: e.HomePath("real", "app", "node_modules", "x", "index.js"), Command: "node"}})

	holder, _ := x.holder(e.HomePath("code", "app", "node_modules"), e.HomePath("code", "app"))
	assert.Equal(t, "node", holder)
}

// A name with brackets is a name: git is asked about it literally, and
// the answer is not left to broom's own comparison.
func TestTheRealGitTakesBracketsLiterally(t *testing.T) {
	g := realGit(t)

	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	path := filepath.Join(dir, "x[y]", "z")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o644))
	commitAll(t, dir)

	got, err := g.Tracked(context.Background(), dir, []string{"x[y]"})
	require.NoError(t, err)
	assert.True(t, got["x[y]"])
}

// Every repository above a folder is asked, not only the nearest: one
// with a .git of its own inside a repository that tracks its files.
func TestEveryRepositoryAboveIsAsked(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/outer/pkg/package.json", "code/outer/pkg/node_modules/x/index.js")
	commitAll(t, e.HomePath("code", "outer"))
	gitDo(t, e.HomePath("code", "outer", "pkg"), "init", "-q")

	assert.Empty(t, rels(e, scanRealGit(t, e)), "the outer repository tracks pkg/node_modules/x/index.js")

	// And above a folder of the configuration.
	cfg := config.Config{Artifacts: config.Artifacts{Folders: []string{e.HomePath("code", "outer", "pkg")}}}
	assert.Empty(t, rels(e, scanWith(t, e, cfg, realGit(t), opened())))
}

// A child a command leaves behind on its output does not hold the scan:
// once git or lsof has ended, its output is waited for no longer than
// waitDelay, and what was read is then no answer.
func TestAChildLeftOnTheOutputDoesNotHoldTheScan(t *testing.T) {
	bounded := func(t *testing.T, call func() error) error {
		t.Helper()

		done := make(chan error, 1)

		go func() { done <- call() }()

		select {
		case err := <-done:
			return err
		case <-time.After(30 * time.Second):
			require.FailNow(t, "the call waited for the child that held its output")

			return nil
		}
	}

	script := filepath.Join(t.TempDir(), "leaves-a-child")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\nprintf 'p1\\ncsh\\n'\n(sleep 60) &\nexit 0\n"), 0o755))

	t.Run("git", func(t *testing.T) {
		gitScript := filepath.Join(t.TempDir(), "git-leaves-a-child")
		require.NoError(t, os.WriteFile(gitScript, []byte("#!/bin/sh\nprintf 'dist/a.js\\000'\n(sleep 60) &\nexit 0\n"),
			0o755))

		dir := t.TempDir()
		envtest.Mkdir(t, filepath.Join(dir, ".git", "objects"))
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644))

		g := commandGit{program: "fake", make: func(ctx context.Context, args []string) *exec.Cmd {
			return exec.CommandContext(ctx, gitScript, args...)
		}}

		err := bounded(t, func() error {
			_, err := g.Tracked(context.Background(), dir, []string{"dist"})

			return err
		})
		require.ErrorIs(t, err, exec.ErrWaitDelay)
	})

	t.Run("lsof", func(t *testing.T) {
		fakeLsof(t, "exec '"+script+"'\n")

		err := bounded(t, func() error {
			_, err := systemOpenFiles(501)(context.Background())

			return err
		})
		require.ErrorIs(t, err, ErrNoOpenFiles)
		require.ErrorIs(t, err, exec.ErrWaitDelay)
	})
}

// waitingGit stands for git in repositories that keep it waiting: each
// question about a "slow" repository waits until every such question
// is under way, or gives up.
type waitingGit struct {
	slow    int
	mu      sync.Mutex
	started int
	all     chan struct{}
}

var errGaveUp = errors.New("the questions of the slow repositories were asked one after another")

func (g *waitingGit) Tracked(_ context.Context, root string, _ []string) (map[string]bool, error) {
	if !strings.Contains(root, "slow") {
		return map[string]bool{}, nil
	}

	g.mu.Lock()
	g.started++

	if g.started == g.slow {
		close(g.all)
	}
	g.mu.Unlock()

	select {
	case <-g.all:
		return nil, errNotAFile
	case <-time.After(20 * time.Second):
		return nil, errGaveUp
	}
}

func (g *waitingGit) Ignored(context.Context, string, []string) (map[string]bool, error) {
	return map[string]bool{}, nil
}

// Repositories that make git wait (a named pipe their configuration
// includes) wait side by side, each up to its own limit: more of them
// than gitWorkers do not make the scan wait for one after another, and
// the other repositories are answered meanwhile.
func TestSlowRepositoriesWaitSideBySide(t *testing.T) {
	was := slowAfter
	slowAfter = 10 * time.Millisecond

	t.Cleanup(func() { slowAfter = was })

	git := &waitingGit{slow: 3 * gitWorkers, all: make(chan struct{})}

	qs := make([]question, 0, 3*gitWorkers+10)

	for i := range 3 * gitWorkers {
		root := fmt.Sprintf("/h/slow%d", i)
		qs = append(qs, question{path: root + "/node_modules", kind: &kinds[0], repos: []repo{{root: root, git: true}}})
	}

	for i := range 10 {
		root := fmt.Sprintf("/h/quick%d", i)
		qs = append(qs, question{path: root + "/node_modules", kind: &kinds[0], repos: []repo{{root: root, git: true}}})
	}

	for i, v := range vouchFor(context.Background(), git, qs) {
		require.NotErrorIs(t, v.why, errGaveUp, qs[i].path)

		if strings.Contains(qs[i].path, "quick") {
			assert.Equal(t, GitNotTracked, v.state, qs[i].path)
		} else {
			assert.Equal(t, GitUnanswered, v.state, qs[i].path)
		}
	}
}

// The warning says which question git could not answer, or that it was
// not asked.
func TestTheWarningSaysWhatGitCouldNotDo(t *testing.T) {
	e := envtest.New(t)

	repoAt(t, e, "code/app")
	put(t, e, "code/app/package.json", "code/app/dist/a.js")

	for git, want := range map[*fakeGit]string{
		{err: errNotARepository}:       "git could not tell what it tracks in ~/code/app",
		{ignoreErr: errNotARepository}: "git could not tell what it ignores in ~/code/app",
		{err: errSplitIndex}:           "the repository ~/code/app has a split index, which git changes when it reads it",
		{err: ErrNoGit}:                "git was not found",
	} {
		res := scanHome(t, e, git)
		require.Len(t, res.warnings, 1, want)
		assert.Contains(t, res.warnings[0], want)
		assert.True(t, i18n.HasText(res.warnings[0]), "translated: %s", res.warnings[0])
	}
}
