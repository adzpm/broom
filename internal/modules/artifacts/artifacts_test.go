package artifacts

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/fsscan/fsscantest"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// fakeGit stands for git: per repository root, the paths it tracks
// and the folders it ignores.
type fakeGit struct {
	mu        sync.Mutex
	tracked   map[string][]string
	ignored   map[string][]string
	err       error
	ignoreErr error
	asked     int
	questions [][2]string
}

func (g *fakeGit) Tracked(_ context.Context, root string, folders []string) (map[string]bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.asked++

	for _, f := range folders {
		g.questions = append(g.questions, [2]string{root, f})
	}

	if g.err != nil {
		return nil, g.err
	}

	out := make(map[string]bool)

	for _, f := range folders {
		for _, p := range g.tracked[root] {
			if p == f || strings.HasPrefix(p, f+"/") {
				out[f] = true
			}
		}
	}

	return out, nil
}

func (g *fakeGit) Ignored(_ context.Context, root string, folders []string) (map[string]bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.err != nil {
		return nil, g.err
	}

	if g.ignoreErr != nil {
		return nil, g.ignoreErr
	}

	out := make(map[string]bool)

	for _, f := range folders {
		out[f] = slices.Contains(g.ignored[root], f)
	}

	return out, nil
}

// track says that git tracks a path of a repository.
func (g *fakeGit) track(root, rel string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.tracked == nil {
		g.tracked = make(map[string][]string)
	}

	g.tracked[root] = append(g.tracked[root], rel)
}

// ignore says that git ignores a folder of a repository.
func (g *fakeGit) ignore(root string, rels ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.ignored == nil {
		g.ignored = make(map[string][]string)
	}

	g.ignored[root] = append(g.ignored[root], rels...)
}

var (
	errNoLsof         = errors.New("no lsof here")
	errNotARepository = errors.New("fatal: not a git repository")
)

// opened is a list of open files that has these in it.
func opened(opens ...Open) OpenFiles {
	return func(context.Context) ([]Open, error) { return opens, nil }
}

func testModule(git Git, open OpenFiles) Module {
	return Module{
		git:       func(env.Env) Git { return git },
		openFiles: func(env.Env) OpenFiles { return open },
		reveal:    func(context.Context, string) error { return nil },
	}
}

// put writes files below the home directory, each a few kilobytes.
func put(t *testing.T, e env.Env, rels ...string) {
	t.Helper()

	for _, rel := range rels {
		envtest.Write(t, e.HomePath(filepath.FromSlash(rel)), 4096)
	}
}

// repoAt makes a folder the root of a git repository, as far as the
// walk can tell.
func repoAt(t *testing.T, e env.Env, rel string) string {
	t.Helper()

	envtest.Mkdir(t, e.HomePath(filepath.FromSlash(rel), ".git"))

	return e.HomePath(filepath.FromSlash(rel))
}

func scanWith(t *testing.T, e env.Env, cfg config.Config, git Git, open OpenFiles) result {
	t.Helper()

	res, err := scan(context.Background(), e, cfg, Probes{Git: git, OpenFiles: open}, func(ui.ScanEvent) {})
	require.NoError(t, err)

	return res
}

func scanHome(t *testing.T, e env.Env, git Git) result {
	t.Helper()

	return scanWith(t, e, config.Config{}, git, opened())
}

// rels maps what was found to paths below the home directory.
func rels(e env.Env, res result) []string {
	out := make([]string, 0, len(res.artifacts))

	for _, a := range res.artifacts {
		rel, _ := filepath.Rel(e.Home, a.Finding.Path)
		out = append(out, filepath.ToSlash(rel))
	}

	slices.Sort(out)

	return out
}

func artifactAt(t *testing.T, e env.Env, res result, rel string) Artifact {
	t.Helper()

	for _, a := range res.artifacts {
		if a.Finding.Path == e.HomePath(filepath.FromSlash(rel)) {
			return a
		}
	}

	require.FailNow(t, "not found: "+rel)

	return Artifact{}
}

// sample is a project file standing for a pattern of the table.
func sample(pattern string) string {
	if suffix, ok := strings.CutPrefix(pattern, "*"); ok {
		return "app" + suffix
	}

	return pattern
}

// Every row of the table, every name in it: the folder next to its
// project file (or holding its file, or in a Python project) is found,
// under the row's rule and tool, and is a folder the engine accepts
// under the rule RuleFor gives it.
func TestEveryRowOfTheTable(t *testing.T) { //nolint:cyclop // a fixture for each kind of row
	e := envtest.New(t)
	git := &fakeGit{}

	type want struct{ tool, rule string }

	expect := map[string]want{}

	for i, k := range kinds {
		for j, name := range k.Names {
			project := fmt.Sprintf("code/kind%d/name%d", i, j)

			switch {
			case len(k.Next) > 0 && slices.Contains(folderPatterns, k.Next[0]):
				envtest.Mkdir(t, e.HomePath(filepath.FromSlash(project), sample(k.Next[0])))
			case len(k.Next) > 0:
				put(t, e, project+"/"+sample(k.Next[0]))
			case len(k.Holds) > 0:
				put(t, e, project+"/"+name+"/"+k.Holds[0])
			case k.Python:
				put(t, e, project+"/pyproject.toml")
			}

			// A folder of an ordinary name is offered only when git
			// ignores it.
			if k.Ordinary {
				git.ignore(repoAt(t, e, project), name)
			}

			put(t, e, project+"/"+name+"/content.bin")

			// A row whose name another row has first is not this row's.
			if first := match(name, files(sample(k.Next0())), k.Python, func(string) bool { return true }); first != nil &&
				first.Tool != k.Tool && len(k.Next) > 0 {
				expect[project+"/"+name] = want{first.Tool, first.Rule}

				continue
			}

			expect[project+"/"+name] = want{k.Tool, k.Rule}
		}
	}

	res := scanHome(t, e, git)
	m := testModule(git, opened())

	var items []safedelete.Item

	for _, a := range res.artifacts {
		rel, _ := filepath.Rel(e.Home, a.Finding.Path)

		w, ok := expect[filepath.ToSlash(rel)]
		if !assert.True(t, ok, "found what is not in the table: %s", rel) {
			continue
		}

		assert.Equal(t, w.tool, a.Kind.Tool, rel)

		if a.Kind.Ordinary {
			assert.Equal(t, GitIgnored, a.Git, rel)
		} else {
			assert.Equal(t, GitNoRepository, a.Git, rel)
		}

		assert.Equal(t, w.rule, a.Finding.RuleID, rel)
		assert.Equal(t, core.DisposalTrash, a.Finding.Disposal, rel)
		assert.Equal(t, core.RiskCaution, a.Finding.Risk, "nothing is preselected: %s", rel)
		assert.Positive(t, a.Finding.Size, rel)

		items = append(items, safedelete.Item{Rule: m.RuleFor(e, a.Finding), Finding: a.Finding})
	}

	assert.Len(t, res.artifacts, len(expect), "%v", rels(e, res))

	for _, c := range safedelete.New(e).Plan(items) {
		assert.NoError(t, c.Err, c.Item.Finding.Path)
	}
}

// files is a listing of regular files.
func files(names ...string) listing {
	l := listing{}

	for _, n := range slices.Sorted(slices.Values(names)) {
		l.names = append(l.names, n)
		l.types = append(l.types, 0)
	}

	return l
}

// Next0 is the first project file of a row, empty when it has none.
func (k Kind) Next0() string {
	if len(k.Next) == 0 {
		return ""
	}

	return k.Next[0]
}

func TestTheProjectFileHasToBeThere(t *testing.T) {
	e := envtest.New(t)

	put(t, e,
		"code/orphan/node_modules/lib/index.js", // no package.json
		"code/only-file/package.json",           // no node_modules
		"code/wrong-file/Cargo.toml", "code/wrong-file/node_modules/x.js",
		"code/venv-without-cfg/venv/bin/python",
		"code/cache-alone/__pycache__/x.pyc",
		"code/tagged-only/target/CACHEDIR.TAG",
		"code/real/package.json", "code/real/node_modules/lib/index.js",
	)

	res := scanHome(t, e, &fakeGit{})

	assert.Equal(t, []string{"code/real/node_modules"}, rels(e, res),
		"a CACHEDIR.TAG alone is not evidence, and neither is a name")
}

// A dependency folder that cannot be listed itself was not read at
// all: "no access", not "partly readable". Nothing of the module is
// selected for the user either way.
func TestArtifactsThatCannotBeReadInFull(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	e := envtest.New(t)

	put(t, e,
		"code/closed/package.json", "code/closed/node_modules/lib/index.js",
		"code/partly/package.json", "code/partly/node_modules/lib/index.js", "code/partly/node_modules/shut/x.js",
	)

	for _, rel := range []string{"code/closed/node_modules", "code/partly/node_modules/shut"} {
		dir := e.HomePath(filepath.FromSlash(rel))
		require.NoError(t, os.Chmod(dir, 0))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	}

	res := scanHome(t, e, &fakeGit{})

	closed := artifactAt(t, e, res, "code/closed/node_modules").Finding
	assert.Equal(t, core.AccessNone, closed.Access)
	assert.False(t, closed.Selectable())

	a := artifactAt(t, e, res, "code/partly/node_modules")
	partly := a.Finding
	assert.Equal(t, core.AccessPartial, partly.Access)
	assert.False(t, partly.Preselected())

	// It would go to the Trash, which refuses what it cannot look
	// through: the row cannot be ticked.
	row := (&Screen{}).leaf(listed{finding: &partly, artifact: &a}, "node_modules")
	assert.True(t, row.Disabled)
	assert.Equal(t, "partly readable", row.Badge)
}

// A node_modules of root's (sudo npm install) cannot be moved to the
// Trash: a move rewrites its link to its parent, which takes write
// permission on it. Its row says so and cannot be ticked. The scan is
// made to see the test's folders as another user's.
func TestAnotherUsersArtifact(t *testing.T) {
	e := envtest.New(t)
	put(t, e, "code/app/package.json", "code/app/node_modules/lib/index.js")
	fsscantest.AsAnotherUser(t)

	res := scanHome(t, e, &fakeGit{})

	a := artifactAt(t, e, res, "code/app/node_modules")
	assert.Equal(t, core.AccessHeld, a.Finding.Access)

	row := (&Screen{}).leaf(listed{finding: &a.Finding, artifact: &a}, "node_modules")
	assert.True(t, row.Disabled)
	assert.Equal(t, "another user's", row.Badge)
}

// A folder the walk could not read is "no access", with the hint its
// refusal calls for: closed here by its permissions, which Full Disk
// Access would not open.
func TestAFolderTheWalkCannotRead(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}

	e := envtest.New(t)
	put(t, e, "code/shut/app/package.json", "code/shut/app/node_modules/x.js")

	dir := e.HomePath("code", "shut")
	require.NoError(t, os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	res := scanHome(t, e, &fakeGit{})

	var denied []core.Finding

	for _, f := range res.findings() {
		if f.Path == dir {
			denied = append(denied, f)
		}
	}

	require.Len(t, denied, 1)
	assert.Equal(t, core.AccessNone, denied[0].Access)
	assert.Equal(t, core.PermissionsHint, denied[0].Note)
}

func TestACacheTagIsExtraEvidence(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/crate/Cargo.toml")
	require.NoError(t, os.MkdirAll(e.HomePath("code", "crate", "target"), 0o755))
	require.NoError(t, os.WriteFile(e.HomePath("code", "crate", "target", cacheTag),
		[]byte(cacheTagSignature+"\n# This file is a cache directory tag.\n"), 0o644))

	put(t, e, "code/other/Cargo.toml", "code/other/target/debug/app")

	res := scanHome(t, e, &fakeGit{})

	assert.True(t, artifactAt(t, e, res, "code/crate/target").Tagged)
	assert.False(t, artifactAt(t, e, res, "code/other/target").Tagged)
}

// A folder that git tracks files in is source: a committed vendor or
// dist stays. Generic names go only when git said so.
func TestWhatGitTracksStays(t *testing.T) {
	e := envtest.New(t)
	git := &fakeGit{}

	app := repoAt(t, e, "code/app")
	put(t, e,
		"code/app/package.json", "code/app/dist/app.js", "code/app/node_modules/x/index.js",
		"code/app/build/out.js",
		"code/app/svc/go.mod", "code/app/svc/vendor/modules.txt",
		"code/app/php/composer.json", "code/app/php/vendor/autoload.php",
	)
	git.track(app, "dist/app.js")
	git.track(app, "svc/vendor/modules.txt")
	git.ignore(app, "dist", "build", "node_modules", "svc/vendor", "php/vendor")

	res := scanHome(t, e, git)

	assert.Equal(t, []string{"code/app/build", "code/app/node_modules", "code/app/php/vendor"}, rels(e, res),
		"what git tracks a file in stays, ignored or not")
	assert.Equal(t, 1, git.asked, "one question per repository")
}

// A folder of an ordinary name is offered only when git ignores it:
// that git tracks no file in it is not enough, since new work is not
// tracked yet either. One of an unmistakable name needs no more than
// that, and the details say which.
func TestAnOrdinaryNameNeedsGitToIgnoreIt(t *testing.T) {
	e := envtest.New(t)
	git := &fakeGit{}

	app := repoAt(t, e, "code/app")
	put(t, e,
		"code/app/package.json", "code/app/dist/app.js", "code/app/build/release.sh",
		"code/app/node_modules/x/index.js", "code/app/.next/cache/x",
		"code/app/svc/mix.exs", "code/app/svc/deps/x/mix.exs",
		"code/app/ios/Podfile", "code/app/ios/Pods/x/a.swift",
		"code/app/net/App.csproj", "code/app/net/bin/App.dll", "code/app/net/obj/x",
	)
	git.ignore(app, "dist", "node_modules")

	res := scanHome(t, e, git)

	assert.Equal(t, []string{"code/app/.next", "code/app/dist", "code/app/node_modules"}, rels(e, res),
		"build, deps, Pods, bin and obj are not ignored, so they are someone's work")
	assert.Equal(t, GitIgnored, artifactAt(t, e, res, "code/app/dist").Git)
	assert.Equal(t, GitIgnored, artifactAt(t, e, res, "code/app/node_modules").Git)
	assert.Equal(t, GitNotTracked, artifactAt(t, e, res, "code/app/.next").Git)

	// When git cannot say whether it ignores them, ordinary names stay
	// and the scan says so.
	res = scanHome(t, e, &fakeGit{ignoreErr: errNotARepository})
	assert.Equal(t, []string{"code/app/.next", "code/app/node_modules"}, rels(e, res))
	assert.Equal(t, GitNotTracked, artifactAt(t, e, res, "code/app/node_modules").Git)
	require.Len(t, res.warnings, 1)
	assert.Contains(t, res.warnings[0], "~/code/app")
}

func TestGenericNamesNeedGit(t *testing.T) {
	e := envtest.New(t)

	repoAt(t, e, "code/app")
	put(t, e,
		"code/app/package.json", "code/app/dist/app.js", "code/app/node_modules/x/index.js",
		"code/app/android/build.gradle", "code/app/android/build/out.dex", "code/app/android/.gradle/cache.bin",
	)

	res := scanHome(t, e, &fakeGit{err: ErrNoGit})

	assert.Equal(t, []string{"code/app/android/.gradle", "code/app/node_modules"}, rels(e, res),
		"build and dist need git's word; node_modules and .gradle do not")
	require.Len(t, res.warnings, 1)
	assert.Contains(t, res.warnings[0], "git was not found")
	assert.Equal(t, GitUnanswered, artifactAt(t, e, res, "code/app/node_modules").Git,
		"the details say git could not answer")

	res = scanHome(t, e, &fakeGit{err: errNotARepository})
	assert.Equal(t, []string{"code/app/android/.gradle", "code/app/node_modules"}, rels(e, res))
	require.Len(t, res.warnings, 1)
	assert.Contains(t, res.warnings[0], "~/code/app")
}

// Outside a repository nothing tells what a project built from what it
// ships: an unpacked npm package has its dist folder next to its
// package.json.
func TestRowsThatNeedARepository(t *testing.T) {
	e := envtest.New(t)

	put(t, e,
		"Downloads/lib-1.0/package.json", "Downloads/lib-1.0/dist/lib.js",
		"code/site/composer.json", "code/site/vendor/autoload.php",
		"code/tool/go.mod", "code/tool/vendor/modules.txt",
		"code/android/build.gradle", "code/android/build/out.dex",
		"code/hg/.hg/store/data", "code/hg/package.json", "code/hg/build/app.js", "code/hg/node_modules/x/i.js",
		"code/android/.gradle/x",
	)

	res := scanHome(t, e, &fakeGit{})

	assert.Equal(t, []string{"code/android/.gradle", "code/hg/node_modules"}, rels(e, res),
		"no folder of an ordinary name is offered without git ignoring it; only git is asked")
	assert.Equal(t, GitNoRepository, artifactAt(t, e, res, "code/android/.gradle").Git)
	assert.Equal(t, GitOtherRepository, artifactAt(t, e, res, "code/hg/node_modules").Git)
}

func TestASymbolicLinkIsNeverAnArtifact(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/real/package.json", "code/real/node_modules/x/index.js")
	put(t, e, "code/linked/package.json")
	envtest.Symlink(t, e.HomePath("code", "real", "node_modules"), e.HomePath("code", "linked", "node_modules"))

	put(t, e, "elsewhere/package.json", "elsewhere/node_modules/y/index.js")
	envtest.Symlink(t, e.HomePath("elsewhere"), e.HomePath("code", "link-to-project"))

	res := scanHome(t, e, &fakeGit{})

	assert.Equal(t, []string{"code/real/node_modules", "elsewhere/node_modules"}, rels(e, res),
		"neither a link named node_modules nor a project reached through a link")
}

// node_modules inside node_modules is one entry; a project inside
// another project's artifact is not a project.
func TestNestedArtifactsAreOneEntry(t *testing.T) {
	e := envtest.New(t)

	put(t, e,
		"code/app/package.json",
		"code/app/node_modules/a/package.json", "code/app/node_modules/a/node_modules/b/index.js",
		"code/app/node_modules/c/Cargo.toml", "code/app/node_modules/c/target/debug/c",
		"code/py/pyproject.toml", "code/py/.venv/pyvenv.cfg",
		"code/py/.venv/lib/python3.13/site-packages/pkg/__pycache__/x.pyc",
		"code/py/src/pkg/__pycache__/m.pyc",
	)

	res := scanHome(t, e, &fakeGit{})

	assert.Equal(t, []string{"code/app/node_modules", "code/py/.venv", "code/py/src/pkg/__pycache__"}, rels(e, res))
	assert.Equal(t, e.HomePath("code", "py"), artifactAt(t, e, res, "code/py/src/pkg/__pycache__").Project,
		"a Python cache belongs to the project above it")
}

// The places that are not the user's projects are not searched: the
// Library, the Trash, the homes of tools, bundles, hidden folders,
// synced storage, exclusions.
func TestPlacesThatHoldNoProjects(t *testing.T) {
	e := envtest.New(t)

	for _, dir := range []string{
		"Library/Application Support/Code/User/ext",
		".Trash/old-app",
		".nvm/versions/node/v22/lib/node_modules/npm",
		".vscode/extensions/ms-python",
		"go/pkg/mod/example.com/m",
		"miniconda3/pkgs/x",
		"Applications/Tool.app/Contents/Resources/app",
		"code/Thing.app/Contents/Resources/app",
		".hidden/app",
		"Dropbox/app",
		"code/excluded/app",
		"Documents/Image-Line/app",
	} {
		put(t, e, dir+"/package.json", dir+"/node_modules/x/index.js")
	}

	put(t, e, "code/mine/package.json", "code/mine/node_modules/x/index.js")

	cfg := config.Config{Exclude: []string{e.HomePath("code", "excluded")}}
	res := scanWith(t, e, cfg, &fakeGit{}, opened())

	assert.Equal(t, []string{"code/mine/node_modules"}, rels(e, res))
}

// An artifact that holds an exclusion is not offered: moving it would
// move what the user said to leave alone.
func TestAnArtifactHoldingAnExclusionStays(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/a/package.json", "code/a/node_modules/keep/index.js")
	put(t, e, "code/b/package.json", "code/b/node_modules/x/index.js")

	cfg := config.Config{Exclude: []string{e.HomePath("code", "a", "node_modules", "keep")}}
	res := scanWith(t, e, cfg, &fakeGit{}, opened())

	assert.Equal(t, []string{"code/b/node_modules"}, rels(e, res))
}

func TestASwitchedOffRuleFindsNothing(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/a/package.json", "code/a/node_modules/x/index.js", "code/a/.next/cache/x")

	cfg := config.Config{Rules: map[string]bool{RuleDependencies: false}}
	res := scanWith(t, e, cfg, &fakeGit{}, opened())
	assert.Equal(t, []string{"code/a/.next"}, rels(e, res))

	cfg.Rules[RuleBuild] = false
	res = scanWith(t, e, cfg, &fakeGit{}, opened())
	assert.Empty(t, res.artifacts)
}

// A name with a line feed and an escape sequence is found like any
// other, and kept exactly; what prints it escapes it.
func TestAHostileName(t *testing.T) {
	e := envtest.New(t)

	hostile := "code/a\x1b[2J\nb\u202e"
	put(t, e, hostile+"/package.json", hostile+"/node_modules/x/index.js")

	res := scanHome(t, e, &fakeGit{})

	require.Equal(t, []string{hostile + "/node_modules"}, rels(e, res))

	a := res.artifacts[0]
	assert.NotContains(t, core.Visible(a.Finding.Path), "\x1b")
	assert.NotContains(t, core.Visible(a.Finding.Path), "\n")

	rule := testModule(&fakeGit{}, opened()).RuleFor(e, a.Finding)
	require.Len(t, rule.Roots, 1)
	assert.NoError(t, safedelete.New(e).Plan([]safedelete.Item{{Rule: rule, Finding: a.Finding}})[0].Err)
}

func TestInUse(t *testing.T) {
	e := envtest.New(t)

	put(t, e,
		"code/a/package.json", "code/a/node_modules/x/index.js",
		"code/b/package.json", "code/b/node_modules/y/index.js",
		"code/c/package.json", "code/c/node_modules/z/index.js",
		"code/c-other/package.json", "code/c-other/node_modules/z/index.js",
	)

	open := opened(
		Open{Path: e.HomePath("code", "a", "node_modules", "x", "index.js"), Command: "node"},
		Open{Path: e.HomePath("code", "b", "src"), Command: "zsh", Cwd: true},
		Open{Path: e.HomePath("code", "c"), Command: "vim"}, // a folder open, not worked in
	)

	res := scanWith(t, e, config.Config{}, &fakeGit{}, open)

	a := artifactAt(t, e, res, "code/a/node_modules")
	assert.Equal(t, "node", a.Finding.RunningApp)
	assert.False(t, a.InProject)

	b := artifactAt(t, e, res, "code/b/node_modules")
	assert.Equal(t, "zsh", b.Finding.RunningApp, "a process works in its project")
	assert.True(t, b.InProject)

	assert.Empty(t, artifactAt(t, e, res, "code/c/node_modules").Finding.RunningApp)
	assert.Empty(t, artifactAt(t, e, res, "code/c-other/node_modules").Finding.RunningApp,
		"a name that only starts like an open one")

	blind := scanWith(t, e, config.Config{}, &fakeGit{},
		func(context.Context) ([]Open, error) { return nil, errNoLsof })
	for _, a := range blind.artifacts {
		assert.Equal(t, unknownHolder, a.Finding.RunningApp, "without the list, everything may be in use")
	}
}

// The project's age is when anything in it last changed, outside its
// artifacts: a fresh install does not make an old project new.
func TestTheAgeOfAProject(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/old/package.json", "code/old/src/index.js", "code/old/node_modules/x/index.js")

	long := envtest.Epoch.AddDate(-2, 0, 0)
	recent := envtest.Epoch.AddDate(0, -1, 0)

	for _, rel := range []string{"code/old/package.json", "code/old/src/index.js", "code/old/src", "code/old"} {
		require.NoError(t, os.Chtimes(e.HomePath(filepath.FromSlash(rel)), long, long))
	}

	require.NoError(t, os.Chtimes(e.HomePath("code", "old", "src", "index.js"), recent, recent))

	// What does not count: the folders' own dates, a hidden file the
	// Finder left, the artifact itself.
	put(t, e, "code/old/.DS_Store")

	res := scanHome(t, e, &fakeGit{})
	a := artifactAt(t, e, res, "code/old/node_modules")

	assert.WithinDuration(t, recent, a.Changed, time.Second)

	put(t, e, "code/empty/.venv/pyvenv.cfg", "code/empty/.hidden")

	res = scanHome(t, e, &fakeGit{})
	assert.True(t, artifactAt(t, e, res, "code/empty/.venv").Changed.IsZero(), "no file tells")
}

func TestRuleForNarrowsToTheFolder(t *testing.T) {
	e := envtest.New(t)
	m := testModule(&fakeGit{}, opened())

	put(t, e, "code/a/package.json", "code/a/node_modules/x/index.js")

	res := scanHome(t, e, &fakeGit{})
	require.Len(t, res.artifacts, 1)

	f := res.artifacts[0].Finding
	rule := m.RuleFor(e, f)

	require.Len(t, rule.Roots, 1)
	assert.Equal(t, e.HomePath("code", "a"), rule.Roots[0].Path)
	assert.Equal(t, []string{"node_modules"}, rule.Roots[0].Entries)
	assert.NotNil(t, rule.Guard)

	// What the scan would not report gets no folders.
	for _, bad := range []core.Finding{
		{Module: ModuleID, RuleID: RuleDependencies, Path: e.HomePath("Library", "x", "node_modules"), Stamp: f.Stamp},
		{Module: ModuleID, RuleID: RuleDependencies, Path: e.HomePath(".nvm", "x", "node_modules"), Stamp: f.Stamp},
		{Module: ModuleID, RuleID: RuleDependencies, Path: e.HomePath("code", "a", "src"), Stamp: f.Stamp},
		{Module: ModuleID, RuleID: RuleBuild, Path: f.Path, Stamp: f.Stamp},
		{Module: "large", RuleID: RuleDependencies, Path: f.Path, Stamp: f.Stamp},
		{Module: ModuleID, RuleID: RuleDependencies, Path: f.Path},
		{Module: ModuleID, RuleID: RuleDependencies, Path: e.HomePath("code", "a", "node_modules", "x", "node_modules"),
			Stamp: f.Stamp},
		{Module: ModuleID, RuleID: RuleDependencies, Path: filepath.Join(e.Root, "opt", "node_modules"), Stamp: f.Stamp},
	} {
		assert.Empty(t, m.RuleFor(e, bad).Roots, bad.Path)
	}
}

// What changes between the scan and the move keeps the folder where it
// is: a new entry in it (the engine's stamp), its project file gone or
// git tracking it now (the guard).
func TestChangedAfterTheConfirmation(t *testing.T) {
	e := envtest.New(t)
	git := &fakeGit{}
	m := testModule(git, opened())

	app := repoAt(t, e, "code/app")
	put(t, e,
		"code/app/package.json", "code/app/node_modules/x/index.js", "code/app/dist/app.js",
		"code/b/package.json", "code/b/node_modules/y/index.js",
	)
	git.ignore(app, "dist")

	res := scanHome(t, e, git)
	require.Len(t, res.artifacts, 3)

	items := make(map[string]safedelete.Item)
	for _, a := range res.artifacts {
		items[a.Finding.Path] = safedelete.Item{Rule: m.RuleFor(e, a.Finding), Finding: a.Finding}
	}

	// After the confirmation: a package installed, the project file
	// gone, the build committed.
	put(t, e, "code/app/node_modules/new/index.js")
	require.NoError(t, os.Remove(e.HomePath("code", "b", "package.json")))
	git.track(app, "dist/app.js")

	list := make([]safedelete.Item, 0, len(items))
	for _, path := range slices.Sorted(func(yield func(string) bool) {
		for p := range items {
			if !yield(p) {
				return
			}
		}
	}) {
		list = append(list, items[path])
	}

	results, err := safedelete.New(e).Execute(context.Background(), list, nil)
	require.NoError(t, err)

	for _, r := range results {
		assert.NotEqual(t, safedelete.OutcomeTrashed, r.Outcome, r.Item.Finding.Path)
		assert.DirExists(t, r.Item.Finding.Path)
	}

	byPath := make(map[string]safedelete.Result)
	for _, r := range results {
		byPath[r.Item.Finding.Path] = r
	}

	require.ErrorIs(t, byPath[e.HomePath("code", "app", "node_modules")].Err, safedelete.ErrChanged)
	require.ErrorIs(t, byPath[e.HomePath("code", "b", "node_modules")].Err, errNoLongerArtifact)
	require.ErrorIs(t, byPath[e.HomePath("code", "app", "dist")].Err, errTracked)
}

// The whole way, in a fixture home: the folder goes to the Trash, the
// project and its file stay, and the log has what undo needs.
func TestToTheTrashAndBack(t *testing.T) {
	e := envtest.New(t)
	envtest.Mkdir(t, e.TrashDir())

	m := testModule(&fakeGit{}, opened())

	put(t, e, "code/app/package.json", "code/app/src/index.js", "code/app/node_modules/x/index.js")

	res := scanHome(t, e, &fakeGit{})
	require.Len(t, res.artifacts, 1)

	f := res.artifacts[0].Finding
	results, err := safedelete.New(e).Execute(context.Background(),
		[]safedelete.Item{{Rule: m.RuleFor(e, f), Finding: f}}, nil)
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Equal(t, safedelete.OutcomeTrashed, results[0].Outcome, results[0].Err)

	assert.NoDirExists(t, f.Path)
	assert.FileExists(t, e.HomePath("code", "app", "package.json"))
	assert.FileExists(t, e.HomePath("code", "app", "src", "index.js"))
	assert.FileExists(t, filepath.Join(results[0].TrashPath, "x", "index.js"))

	// Undo puts it back where it was, from the removal log.
	logged, err := safedelete.ReadHistory(e)
	require.NoError(t, err)
	require.Len(t, logged.Runs, 1)
	require.Len(t, logged.Runs[0].Trashed, 1)

	back, err := safedelete.New(e).Restore(context.Background(),
		[]safedelete.RestoreItem{{Entry: logged.Runs[0].Trashed[0]}}, nil)
	require.NoError(t, err)
	require.Equal(t, safedelete.RestoreDone, back[0].Outcome, back[0].Err)
	assert.FileExists(t, filepath.Join(f.Path, "x", "index.js"))
}

// The walk must not descend into what it offers: a node_modules of
// many folders is measured once and nothing in it is judged.
func TestTheWalkDoesNotEnterAnArtifact(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/app/package.json")

	for i := range 50 {
		put(t, e, filepath.ToSlash(filepath.Join("code/app/node_modules", "p"+string(rune('a'+i%26))+
			string(rune('a'+i/26)), "package.json")))
	}

	var (
		mu      sync.Mutex
		current []string
	)

	_, err := scan(context.Background(), e, config.Config{}, Probes{Git: &fakeGit{}, OpenFiles: opened()},
		func(ev ui.ScanEvent) {
			mu.Lock()
			defer mu.Unlock()

			current = append(current, ev.Current)
		})
	require.NoError(t, err)

	for _, c := range current {
		assert.NotContains(t, c, "node_modules/", "the walk read a folder inside an artifact")
	}
}

func TestFoldersOfTheConfiguration(t *testing.T) {
	e := envtest.New(t)

	put(t, e,
		"work/app/package.json", "work/app/node_modules/x/index.js",
		"play/app/package.json", "play/app/node_modules/x/index.js",
		"Library/Thing/package.json", "Library/Thing/node_modules/x/index.js",
		"notes.txt",
	)

	outside := filepath.Join(e.Root, "opt", "src")
	envtest.Mkdir(t, outside)

	cfg := config.Config{Artifacts: config.Artifacts{Folders: []string{
		e.HomePath("work"), e.HomePath("work", "app"), e.HomePath("missing"), e.HomePath("Library", "Thing"),
		outside, e.HomePath("notes.txt"), e.HomePath(".nvm"),
	}}}

	res := scanWith(t, e, cfg, &fakeGit{}, opened())

	assert.Equal(t, []string{"work/app/node_modules"}, rels(e, res), "the folders named, once each")
	assert.ElementsMatch(t, []string{
		"the folder ~/missing was not searched: " + whyMissing,
		"the folder ~/Library/Thing was not searched: " + whyLeftOut,
		"the folder " + e.Tilde(outside) + " was not searched: " + whyOutside,
		"the folder ~/notes.txt was not searched: " + whyNotFolder,
		"the folder ~/.nvm was not searched: " + whyMissing,
	}, res.warnings)
}

func TestAScanStopsWhenAsked(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/app/package.json", "code/app/node_modules/x/index.js")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := scan(ctx, e, config.Config{}, Probes{Git: &fakeGit{}, OpenFiles: opened()}, func(ui.ScanEvent) {})
	require.ErrorIs(t, err, context.Canceled)
}

func TestFindingsAreInDisplayOrder(t *testing.T) {
	e := envtest.New(t)

	put(t, e, "code/a/package.json", "code/a/node_modules/x/index.js", "code/a/.next/cache/x")
	envtest.Write(t, e.HomePath("code", "a", ".next", "big"), 64*1024)
	put(t, e, "code/b/package.json", "code/b/node_modules/y/index.js")
	envtest.Write(t, e.HomePath("code", "b", "node_modules", "big"), 64*1024)

	res := scanHome(t, e, &fakeGit{})
	got := make([]string, 0, len(res.artifacts))

	for _, f := range res.findings() {
		rel, _ := filepath.Rel(e.Home, f.Path)
		got = append(got, f.RuleID+" "+filepath.ToSlash(rel))
	}

	assert.Equal(t, []string{
		"artifacts-build code/a/.next",
		"artifacts-dependencies code/b/node_modules",
		"artifacts-dependencies code/a/node_modules",
	}, got, "by rule, largest first: the command line prints a rule at a time")
}
