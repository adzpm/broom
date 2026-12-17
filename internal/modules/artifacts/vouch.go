package artifacts

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/env"
)

// GitState is what git established about a folder, as the details say
// it.
type GitState int

// What git established.
const (
	// GitNoRepository: the folder is in no repository; git was not
	// asked.
	GitNoRepository GitState = iota
	// GitOtherRepository: the repository the folder is in is not a git
	// repository (Mercurial, Subversion, Jujutsu, Bazaar).
	GitOtherRepository
	// GitUnanswered: git was asked and could not answer.
	GitUnanswered
	// GitNotTracked: no repository the folder lies in tracks a file in
	// it, and its own does not ignore it (or could not say).
	GitNotTracked
	// GitIgnored: no repository tracks a file in it, and its own
	// ignores it.
	GitIgnored
)

// repo is a repository a folder lies in.
type repo struct {
	// root is the folder the repository's mark is in.
	root string
	// git tells a git repository from one of another kind (Mercurial,
	// Subversion), which git cannot answer for.
	git bool
}

// otherMarks are what the working tree of a repository of another
// kind than git holds.
var otherMarks = []string{".hg", ".svn", ".jj", ".bzr"}

// reposAbove finds the repositories a folder lies in, from the marks in
// it and in the folders above it up to the root of the environment,
// the outermost first.
func reposAbove(e env.Env, folder string) []repo {
	var found []repo

	for dir := folder; ; dir = filepath.Dir(dir) {
		var st unix.Stat_t

		switch {
		case unix.Lstat(filepath.Join(dir, ".git"), &st) == nil:
			found = append(found, repo{root: dir, git: true})
		case slices.ContainsFunc(otherMarks, func(mark string) bool {
			return unix.Lstat(filepath.Join(dir, mark), &st) == nil
		}):
			found = append(found, repo{root: dir})
		}

		if dir == e.Root || dir == filepath.Dir(dir) {
			break
		}
	}

	slices.Reverse(found)

	return found
}

// question is what git is asked about one folder.
type question struct {
	path  string
	kind  *Kind
	repos []repo
}

// verdict is git's word on one folder.
type verdict struct {
	state GitState
	// keep tells that the folder may be offered.
	keep bool
	// why says, for a folder that is not offered because git could not
	// answer, which repository and what went wrong.
	why    error
	whyIn  string
	reason error
	// ignoring tells that why is the answer of the ignore question.
	ignoring bool
}

// Why a folder is not offered, by git's word.
var (
	errTracked    = errors.New("git tracks files in it")
	errNotIgnored = errors.New("its name is an ordinary word, and git does not ignore it")
	errNoGitWord  = errors.New("its name is an ordinary word, and only git ignoring it would vouch for it")
	errGitUnknown = errors.New("git could not tell whether it tracks files in it")
)

// gitWorkers bounds how many repositories git is asked about at once.
const gitWorkers = 4

// vouchFor asks git about the folders: every git repository a folder
// lies in, whether it tracks a file in it; the nearest, whether it
// ignores it. A folder a repository tracks a file in is never offered.
// One of an ordinary name is offered only when its own repository, a
// git one, ignores it; any other when no repository tracks a file in
// it, when git could not answer, and outside any git repository.
func vouchFor(ctx context.Context, git Git, qs []question) []verdict {
	tracked := make([]map[string]bool, len(qs))
	trackErr := make([]error, len(qs))
	trackRoot := make([]string, len(qs))

	asked := make(map[string][]string)

	for i, q := range qs {
		for _, r := range q.repos {
			if r.git {
				asked[r.root] = append(asked[r.root], rel(r.root, q.path))
			}
		}

		tracked[i] = map[string]bool{}
	}

	trackAnswers := askEach(ctx, asked, git.Tracked)

	for i, q := range qs {
		for _, r := range q.repos {
			if !r.git {
				continue
			}

			a := trackAnswers[r.root]

			switch {
			case a.err != nil && trackErr[i] == nil:
				trackErr[i], trackRoot[i] = a.err, r.root
			case a.answer[rel(r.root, q.path)]:
				tracked[i][r.root] = true
			}
		}
	}

	// Whether the nearest repository ignores the folder.
	ignoreAsked := make(map[string][]string)

	for i, q := range qs {
		if n := nearest(q.repos); n.git && len(tracked[i]) == 0 && trackErr[i] == nil {
			ignoreAsked[n.root] = append(ignoreAsked[n.root], rel(n.root, q.path))
		}
	}

	ignoreAnswers := askEach(ctx, ignoreAsked, git.Ignored)

	out := make([]verdict, len(qs))

	for i, q := range qs {
		out[i] = judge(q, len(tracked[i]) > 0, trackErr[i], trackRoot[i], ignoreAnswers)
	}

	return out
}

// judge decides one folder from git's answers.
func judge(q question, tracked bool, trackErr error, trackRoot string, ignored map[string]answer) verdict {
	n := nearest(q.repos)
	ordinary := q.kind.Ordinary

	switch {
	case tracked:
		return verdict{state: GitNotTracked, reason: errTracked}
	case n.root == "":
		return refuseOrdinary(verdict{state: GitNoRepository, keep: true}, ordinary)
	case !n.git:
		if trackErr != nil {
			return refuseOrdinary(verdict{state: GitOtherRepository, keep: true, why: trackErr, whyIn: trackRoot},
				ordinary)
		}

		return refuseOrdinary(verdict{state: GitOtherRepository, keep: true}, ordinary)
	case trackErr != nil:
		v := verdict{state: GitUnanswered, keep: !ordinary, why: trackErr, whyIn: trackRoot}
		if ordinary {
			v.reason = errGitUnknown
		}

		return v
	}

	a := ignored[n.root]

	switch {
	case a.err != nil:
		v := verdict{state: GitNotTracked, keep: !ordinary, why: a.err, whyIn: n.root, ignoring: true}
		if ordinary {
			v.reason = errGitUnknown
		}

		return v
	case a.answer[rel(n.root, q.path)]:
		return verdict{state: GitIgnored, keep: true}
	case ordinary:
		return verdict{state: GitNotTracked, reason: errNotIgnored}
	default:
		return verdict{state: GitNotTracked, keep: true}
	}
}

// refuseOrdinary holds back a folder of an ordinary name that no git
// repository ignores.
func refuseOrdinary(v verdict, ordinary bool) verdict {
	if ordinary {
		v.keep, v.reason = false, errNoGitWord
	}

	return v
}

// nearest is the repository nearest to a folder, or none.
func nearest(repos []repo) repo {
	if len(repos) == 0 {
		return repo{}
	}

	return repos[len(repos)-1]
}

// rel is a folder below a repository's root, with forward slashes.
func rel(root, path string) string {
	r, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}

	return filepath.ToSlash(r)
}

// answer is git's answer about the folders of one repository.
type answer struct {
	answer map[string]bool
	err    error
}

// slowAfter is how long a question may take before it no longer
// counts against gitWorkers: a repository that keeps git waiting (its
// configuration names a named pipe) waits on its own, up to its own
// limit, while the questions of the other repositories go on.
var slowAfter = time.Second

// maxWaiting bounds the questions that wait at once.
const maxWaiting = 64

// askEach asks each repository about its folders, gitWorkers at a time.
// A question that is slow stops counting as one of them (slowAfter), so
// that a repository that makes git wait delays the scan by no more than
// its own limit, however many such repositories there are.
func askEach(
	ctx context.Context, asked map[string][]string,
	ask func(ctx context.Context, root string, folders []string) (map[string]bool, error),
) map[string]answer {
	out := make(map[string]answer, len(asked))

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)

	busy := make(chan struct{}, gitWorkers)
	running := make(chan struct{}, maxWaiting)

	for _, root := range slices.Sorted(maps.Keys(asked)) {
		busy <- struct{}{}

		running <- struct{}{}

		wg.Go(func() {
			var once sync.Once

			free := func() { once.Do(func() { <-busy }) }
			slow := time.AfterFunc(slowAfter, free)

			got, err := ask(ctx, root, slices.Compact(slices.Sorted(slices.Values(asked[root]))))

			slow.Stop()
			free()
			<-running

			mu.Lock()
			out[root] = answer{answer: got, err: err}
			mu.Unlock()
		})
	}

	wg.Wait()

	return out
}

// gitWarning says what was not offered in a repository git could not
// answer for, and which question it was: what it tracks, what it
// ignores, or none, because its index is split.
func gitWarning(e env.Env, v verdict) string {
	names := strings.Join(ordinaryNames(), ", ")

	switch {
	case errors.Is(v.why, ErrNoGit):
		return "git was not found, so folders named " + names + " were not offered in repositories"
	case errors.Is(v.why, errSplitIndex):
		return "the repository " + e.Tilde(v.whyIn) + " has a split index, which git changes when it reads it, " +
			"so git was not asked there, and folders named " + names + " were not offered there"
	case v.ignoring:
		return "git could not tell what it ignores in " + e.Tilde(v.whyIn) + ", so folders named " + names +
			" were not offered there"
	default:
		return "git could not tell what it tracks in " + e.Tilde(v.whyIn) + ", so folders named " + names +
			" were not offered there"
	}
}

// ordinaryNames are the folder names of the rows of ordinary names.
func ordinaryNames() []string {
	var names []string

	for _, k := range kinds {
		if !k.Ordinary {
			continue
		}

		for _, n := range k.Names {
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}

	return names
}
