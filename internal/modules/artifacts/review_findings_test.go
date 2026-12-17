package artifacts

// Tests written during the review of pull request 46. Each one states
// what the module promises and fails on the reviewed head (308996d3)
// unless its comment says otherwise. They use the real git and the
// real lsof where the finding is about them, in fixture folders only.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// realGit is the git broom would run, or the test is skipped.
func realGit(t *testing.T) commandGit {
	t.Helper()

	g, ok := systemGit().(commandGit)
	if !ok || g.program == "" {
		t.Skip("no git where broom looks for one")
	}

	return g
}

// gitDo runs a git command that builds a fixture repository, with no
// configuration of the user or the system.
func gitDo(t *testing.T, dir string, args ...string) string {
	t.Helper()

	cmd := exec.CommandContext(context.Background(), realGit(t).program, args...)
	cmd.Dir = dir

	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t",
		"GIT_COMMITTER_EMAIL=t@example.com")

	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))

	return strings.TrimSpace(string(out))
}

// commitAll makes a folder a repository with everything in it committed.
func commitAll(t *testing.T, dir string) {
	t.Helper()

	gitDo(t, dir, "init", "-q")
	gitDo(t, dir, "add", ".")
	gitDo(t, dir, "commit", "-qm", "all")
}

// program writes a script that leaves a mark when it runs.
func program(t *testing.T, dir string) (string, string) {
	t.Helper()

	mark := filepath.Join(dir, "ran")
	script := filepath.Join(dir, "program.sh")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\necho \"$@\" >> '"+mark+"'\nexit 1\n"), 0o755))

	return script, mark
}

// lazyRepository is a repository whose index is sparse and whose trees
// outside the checkout are missing, with a promisor remote: to answer
// about build/ git has to expand the index, finds the tree missing and
// fetches it from the remote, which the repository's configuration
// makes a program in three ways.
func lazyRepository(t *testing.T, remote func(script string) [][2]string) (string, string) {
	t.Helper()

	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	dir := filepath.Join(base, "repo")

	for _, rel := range []string{"src/a.txt", "build/deep/b.txt", "vendor/lib/c.txt"} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(rel), 0o644))
	}

	commitAll(t, dir)
	gitDo(t, dir, "sparse-checkout", "init", "--cone", "--sparse-index")
	gitDo(t, dir, "sparse-checkout", "set", "src")

	ids := gitDo(t, dir, "rev-parse", "HEAD^{tree}", "HEAD:build", "HEAD:build/deep", "HEAD:vendor", "HEAD:vendor/lib")
	for id := range strings.FieldsSeq(ids) {
		require.NoError(t, os.Remove(filepath.Join(dir, ".git", "objects", id[:2], id[2:])))
	}

	script, mark := program(t, base)

	gitDo(t, dir, "config", "extensions.partialClone", "origin")
	gitDo(t, dir, "config", "remote.origin.promisor", "true")
	gitDo(t, dir, "config", "remote.origin.partialclonefilter", "blob:none")

	for _, kv := range remote(script) {
		gitDo(t, dir, "config", kv[0], kv[1])
	}

	// The build ran: the folder is on disk again.
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "build"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "build", "out.js"), []byte("x"), 0o644))

	return dir, mark
}

// remotes are the ways a repository's own configuration turns a fetch
// into a program of its choice.
var remotes = map[string]func(script string) [][2]string{
	"a remote that is a program (ext::)": func(script string) [][2]string {
		return [][2]string{{"remote.origin.url", "ext::" + script + " ext"}, {"protocol.ext.allow", "always"}}
	},
	"a local remote with its own upload-pack": func(script string) [][2]string {
		return [][2]string{{"remote.origin.url", filepath.Dir(script)}, {"remote.origin.uploadpack", script + " uploadpack"}}
	},
	"an ssh remote with core.sshCommand": func(script string) [][2]string {
		return [][2]string{{"remote.origin.url", "ssh://example.invalid/x"}, {"core.sshCommand", script + " ssh"}}
	},
}

// MUST FIX 1. Passes on the reviewed head with the gits of this Mac
// (2.54, 2.56): GIT_NO_LAZY_FETCH stops the fetch. It is here because
// nothing in the pull request's own tests covers this way in.
func TestReviewGitFetchesNothingForMissingObjects(t *testing.T) {
	g := realGit(t)

	for name, remote := range remotes {
		dir, mark := lazyRepository(t, remote)

		_, _ = g.Tracked(context.Background(), dir, []string{"build", "vendor"})

		assert.NoFileExists(t, mark, "git ran a program the repository's configuration names: %s", name)
	}
}

// MUST FIX 1. Fails on the reviewed head. A git older than 2.39.4 (and
// 2.40.0 to 2.44.0) does not know GIT_NO_LAZY_FETCH: for such a git the
// variable is not there. Run that way, with everything else broom
// passes, the repository's program runs. Shown with a real git 2.39.3
// in the review report; here the old git is stood for by leaving the
// one variable out. Fixed when no program runs without relying on that
// variable (GIT_ALLOW_PROTOCOL=none does it for every git since 2.6),
// or when broom refuses a git too old to know it.
func TestReviewGitFetchesNothingEvenWhenItIsOld(t *testing.T) {
	g := realGit(t)

	for name, remote := range remotes {
		dir, mark := lazyRepository(t, remote)

		cmd := exec.CommandContext(context.Background(), g.program, gitArgs([]string{"build", "vendor"})...)
		cmd.Dir = dir
		cmd.Env = slices.DeleteFunc(slices.Clone(gitEnv), func(kv string) bool {
			return strings.HasPrefix(kv, "GIT_NO_LAZY_FETCH=")
		})
		_ = cmd.Run()

		assert.NoFileExists(t, mark, "a git that does not know GIT_NO_LAZY_FETCH runs the repository's program: %s", name)
	}
}

// SHOULD FIX. Fails on the reviewed head. With the fetch refused, git
// cannot expand the sparse index, prints an error and exits 0 with no
// paths: broom takes that for "tracks nothing" though the index holds
// build/ and vendor/ as tracked folders.
func TestReviewASparseIndexThatCannotBeExpandedIsNotAnAnswer(t *testing.T) {
	g := realGit(t)
	dir, _ := lazyRepository(t, remotes["an ssh remote with core.sshCommand"])

	tracked, err := g.Tracked(context.Background(), dir, []string{"build"})

	assert.True(t, err != nil || tracked["build"],
		"the index says build/ is tracked; git could not read it and broom concluded that it is not")
}

func scanRealGit(t *testing.T, e env.Env) result {
	t.Helper()

	return scanWith(t, e, config.Config{}, realGit(t), opened())
}

// SHOULD FIX (the git condition itself). Fails on the reviewed head. A
// committed build folder below a folder whose name has letters outside
// ASCII, spelled on disk in another letter case than in the index (the
// folder was renamed Проект -> проект; git does not follow that on a
// Mac volume). git's "icase" compares ASCII letters only, so the
// pathspec matches nothing and broom's own comparison in trackedIn
// never sees the path.
func TestReviewTrackedBelowAFolderSpelledInAnotherCase(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/mono/Проект/package.json", "code/mono/Проект/build/generated.js", "code/mono/App/package.json",
		"code/mono/App/build/generated.js")
	commitAll(t, e.HomePath("code", "mono"))

	for _, name := range [][2]string{{"Проект", "проект"}, {"App", "app"}} {
		require.NoError(t, os.Rename(e.HomePath("code", "mono", name[0]), e.HomePath("code", "mono", "tmp")))
		require.NoError(t, os.Rename(e.HomePath("code", "mono", "tmp"), e.HomePath("code", "mono", name[1])))
	}

	assert.Empty(t, rels(e, scanRealGit(t, e)), "both build folders are committed")
}

// SHOULD FIX. Fails on the reviewed head. The same for an accented
// letter written the other way: the index has it as one character, the
// disk as two (и + breve), and the repository does not ask git to
// compose names.
func TestReviewTrackedBelowAFolderSpelledInAnotherUnicodeForm(t *testing.T) {
	e := envtest.New(t)

	composed, decomposed := "Мой", "Мой"

	put(t, e, "code/mono/"+composed+"/package.json", "code/mono/"+composed+"/build/generated.js")
	commitAll(t, e.HomePath("code", "mono"))
	gitDo(t, e.HomePath("code", "mono"), "config", "core.precomposeunicode", "false")

	require.NoError(t, os.Rename(e.HomePath("code", "mono", composed), e.HomePath("code", "mono", "tmp")))
	require.NoError(t, os.Rename(e.HomePath("code", "mono", "tmp"), e.HomePath("code", "mono", decomposed)))

	assert.Empty(t, rels(e, scanRealGit(t, e)), "the build folder is committed")
}

// MINOR. Fails on the reviewed head. Only the nearest repository is
// asked: a folder the repository above tracks is offered when a folder
// on the way has a .git of its own.
func TestReviewTrackedByTheRepositoryAbove(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/outer/pkg/package.json", "code/outer/pkg/build/source.js")
	commitAll(t, e.HomePath("code", "outer"))
	gitDo(t, e.HomePath("code", "outer", "pkg"), "init", "-q")

	assert.Empty(t, rels(e, scanRealGit(t, e)), "the outer repository tracks pkg/build/source.js")
}

// FOR A DECISION (the specification says "git tracks no file inside").
// Fails on the reviewed head. Work that is new and not committed yet
// is not tracked either: git status lists both folders as untracked,
// and nothing ignores them.
func TestReviewNewWorkGitDoesNotIgnore(t *testing.T) {
	e := envtest.New(t)

	// A project started today: git init, nothing committed yet.
	put(t, e, "code/fresh/package.json", "code/fresh/build/release.sh", "code/fresh/src/index.js")
	gitDo(t, e.HomePath("code", "fresh"), "init", "-q")

	// A repository of long standing, with a new folder of hand-written tooling.
	put(t, e, "code/old/package.json", "code/old/src/index.js", "code/old/node_modules/x/index.js")
	require.NoError(t, os.WriteFile(e.HomePath("code", "old", ".gitignore"), []byte("node_modules\n"), 0o644))
	commitAll(t, e.HomePath("code", "old"))
	put(t, e, "code/old/build/new-tooling.js")

	assert.Equal(t, []string{"code/old/node_modules"}, rels(e, scanRealGit(t, e)),
		"only what git ignores is build output for sure")
}

// SHOULD FIX. Fails on the reviewed head. The folder of a tool in the
// home directory is offered when its name is in the table and a stray
// project file lies in the home folder: ~/.gradle holds
// gradle.properties (signing passwords, tokens) and init scripts.
func TestReviewAToolsHomeIsNotAnArtifact(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "settings.gradle", ".gradle/gradle.properties", ".gradle/init.d/company.gradle",
		"code/app/package.json", "code/app/node_modules/x/index.js")

	assert.Equal(t, []string{"code/app/node_modules"}, rels(e, scanHome(t, e, &fakeGit{})))
}

// SHOULD FIX. Fails on the reviewed head. Dropbox keeps its settings in
// ~/.dropbox; the walk takes the home folder for the root of a sync
// folder and finds nothing, without a word. The large-files walk does
// not judge the home folder itself by what it holds.
func TestReviewAHomeWithDropboxSettingsIsStillSearched(t *testing.T) {
	e := envtest.New(t)

	put(t, e, ".dropbox/info.json", "code/app/package.json", "code/app/node_modules/x/index.js")

	assert.Equal(t, []string{"code/app/node_modules"}, rels(e, scanHome(t, e, &fakeGit{})))
}

// MINOR. Fails on the reviewed head. What stands for the project file
// is not looked at: a dangling link or a folder of that name does.
func TestReviewTheProjectFileIsAFile(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/b/node_modules/x/index.js", "code/c/target/debug/c")
	envtest.Symlink(t, "/nonexistent", e.HomePath("code", "b", "package.json"))
	envtest.Mkdir(t, e.HomePath("code", "c", "Cargo.toml"))

	assert.Empty(t, rels(e, scanHome(t, e, &fakeGit{})))
}

// MINOR. Fails on the reviewed head. A scan changes nothing on disk:
// in a repository with a split index git sets the date of the shared
// index file every time it reads it.
func TestReviewGitChangesNothingInTheRepository(t *testing.T) {
	g := realGit(t)

	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	require.NoError(t, os.MkdirAll(filepath.Join(dir, "dist"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "a.js"), []byte("x"), 0o644))
	commitAll(t, dir)
	gitDo(t, dir, "update-index", "--split-index")

	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	before := map[string]time.Time{}

	require.NoError(t, filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		require.NoError(t, err)
		require.NoError(t, os.Chtimes(path, old, old))
		before[path] = old

		return nil
	}))

	// Git has no switch that keeps it from setting that date, so a
	// repository with a split index is not asked: "git could not
	// answer".
	_, err = g.Tracked(context.Background(), dir, []string{"dist"})
	require.ErrorIs(t, err, errSplitIndex)

	_, err = g.Ignored(context.Background(), dir, []string{"dist"})
	require.ErrorIs(t, err, errSplitIndex)

	require.NoError(t, filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		require.NoError(t, err)

		info, err := os.Lstat(path)
		require.NoError(t, err)

		rel, _ := filepath.Rel(dir, path)
		assert.True(t, info.ModTime().Equal(before[path]), "git changed the date of %s", rel)

		return nil
	}))
}

// held opens files and keeps them open until the test ends.
func held(t *testing.T, paths ...string) {
	t.Helper()

	for _, p := range paths {
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))

		f, err := os.Open(p)
		require.NoError(t, err)
		t.Cleanup(func() { _ = f.Close() })
	}
}

// realOpenFiles is the list lsof gives, or the test is skipped.
func realOpenFiles(t *testing.T) openIndex {
	t.Helper()

	if _, err := os.Stat(lsofPath); err != nil {
		t.Skip("no lsof here")
	}

	opens, err := systemOpenFiles(os.Getuid())(context.Background())
	require.NoError(t, err)

	return newOpenIndex(opens)
}

// MUST FIX 2. Fails on the reviewed head. lsof writes every byte its
// locale does not call printable as \xNN, and broom passes its own
// environment on: started without a UTF-8 locale (launchd, cron, ssh,
// LANG=C) it reads "/…/\xd0\x9f\xd1\x80…/node_modules/…", which is
// below no folder, and concludes that nothing holds the folder.
func TestReviewAnOpenFileBelowALocalizedFolderIsSeen(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	artifact := filepath.Join(dir, "Проект", "node_modules")
	held(t, filepath.Join(artifact, "lib", "index.js"))

	for _, locale := range [][2]string{{"en_US.UTF-8", ""}, {"", "C"}, {"", ""}} {
		t.Setenv("LANG", locale[0])
		t.Setenv("LC_ALL", locale[1])
		t.Setenv("LC_CTYPE", "")

		holder, _ := realOpenFiles(t).holder(artifact, filepath.Dir(artifact))
		assert.NotEmpty(t, holder, "this very process holds a file in it open (LANG=%q LC_ALL=%q)", locale[0], locale[1])
	}
}

// MUST FIX 2. Fails on the reviewed head. In any locale lsof writes a
// tab, a line feed and a backslash as \t, \n and \\: a folder with one
// of them above it never counts as in use.
func TestReviewAnOpenFileBelowAnEscapedNameIsSeen(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("LC_ALL", "")

	for _, name := range []string{"with\ttab", "line\nfeed", `back\slash`} {
		artifact := filepath.Join(dir, name, "node_modules")
		held(t, filepath.Join(artifact, "lib", "index.js"))

		holder, _ := realOpenFiles(t).holder(artifact, filepath.Dir(artifact))
		assert.NotEmpty(t, holder, "this very process holds a file open below %q", name)
	}
}

// MUST FIX 2. The review's TestReviewAListCutShortIsNotAList stopped
// the real lsof at deadlines and depended on where lsof was when they
// came (it failed now and then when lsof finished right at one). It is
// replaced by TestAnLsofThatDidNotFinishGivesNoList (inuse_test.go),
// which puts a program of its own in lsof's place, as the review
// suggested.

// MINOR. Fails on the reviewed head. When git could not be asked, a
// folder of a name that needs no word from git (node_modules, Pods,
// target) is still offered, as the specification says; but its details
// then say "Git tracks no file in it", which nobody checked. A
// committed Pods folder is common.
func TestReviewTheDetailsDoNotSayWhatGitDidNotSay(t *testing.T) {
	e := envtest.New(t)

	repoAt(t, e, "code/app")
	put(t, e, "code/app/package.json", "code/app/node_modules/lib/a.js")

	m := testModule(&fakeGit{err: errNotARepository}, opened())

	s, ok := m.Screen(ui.Deps{Env: e, Config: config.Config{}, Engine: safedelete.New(e), Dark: true}).(*Screen)
	require.True(t, ok)

	_, err := s.scan(context.Background(), func(ui.ScanEvent) {})
	require.NoError(t, err)

	a := s.meta[e.HomePath("code", "app", "node_modules")]
	require.NotNil(t, a, "node_modules needs no word from git, so it is offered")

	var lines []string

	s.artifactDetails(func(line string) { lines = append(lines, line) }, a)

	assert.NotContains(t, strings.Join(lines, "\n"), i18n.T("artifacts.why_not_tracked"),
		"git failed for this repository; the details must not say what it tracks")
	assert.Contains(t, strings.Join(lines, "\n"), i18n.T("artifacts.why_git_unanswered"))
}

// Passes on the reviewed head; no test of the pull request covers it
// (handing git the caller's environment goes unnoticed by its tests).
func TestReviewGitIgnoresTheCallersEnvironment(t *testing.T) {
	g := realGit(t)

	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	other, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	require.NoError(t, os.MkdirAll(filepath.Join(dir, "dist"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "dist", "a.js"), []byte("x"), 0o644))
	commitAll(t, dir)
	gitDo(t, other, "init", "-q")

	// After the fixtures are built: these would send git elsewhere.
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, "no-such-index"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.bare")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")

	tracked, err := g.Tracked(context.Background(), dir, []string{"dist", "build"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"dist": true}, tracked)
}

// Passes on the reviewed head; no test of the pull request covers it
// (asking only about the first 200 folders goes unnoticed by its tests).
func TestReviewMoreFoldersThanOneQuestionHolds(t *testing.T) {
	g := realGit(t)

	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)

	const tracked = "p449/dist"

	folders := make([]string, 0, 450)
	for i := range 450 {
		folders = append(folders, "p"+strconv.Itoa(i)+"/dist")
	}

	require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.FromSlash(tracked)), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, filepath.FromSlash(tracked), "a.js"), []byte("x"), 0o644))
	commitAll(t, dir)

	got, err := g.Tracked(context.Background(), dir, folders)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{tracked: true}, got)
}

// Passes on the reviewed head; no test of the pull request covers it
// (not looking for the repository above a configured folder goes
// unnoticed by its tests).
func TestReviewAConfiguredFolderInsideARepository(t *testing.T) {
	e := envtest.New(t)
	git := &fakeGit{}

	app := repoAt(t, e, "code/app")
	put(t, e, "code/app/packages/x/package.json", "code/app/packages/x/dist/committed.js",
		"code/app/packages/x/node_modules/y/index.js")
	git.track(app, "packages/x/dist/committed.js")

	cfg := config.Config{Artifacts: config.Artifacts{Folders: []string{e.HomePath("code", "app", "packages")}}}

	assert.Equal(t, []string{"code/app/packages/x/node_modules"}, rels(e, scanWith(t, e, cfg, git, opened())))
}
