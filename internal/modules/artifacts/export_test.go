package artifacts

import (
	"context"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
)

// NewForTest returns the module with the git and the open files given,
// and no Finder, for tests outside the package.
func NewForTest(git Git, open OpenFiles) module.Module {
	return Module{
		git:       func(env.Env) Git { return git },
		openFiles: func(env.Env) OpenFiles { return open },
		reveal:    func(context.Context, string) error { return nil },
	}
}

// FakeGit is a git that tracks the paths given, per repository root.
type FakeGit = fakeGit

// Track says that git tracks a path of a repository.
func (g *fakeGit) Track(root, rel string) { g.track(root, rel) }

// Ignore says that git ignores folders of a repository.
func (g *fakeGit) Ignore(root string, rels ...string) { g.ignore(root, rels...) }

// Opened is a list of open files with these in it.
var Opened = opened
