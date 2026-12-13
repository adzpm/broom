package large

import (
	"context"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
)

// NewForTest returns the module with nothing open and no Finder, for
// tests outside the package.
func NewForTest() module.Module {
	return Module{
		openFiles: func(env.Env) OpenFiles { return noneOpen },
		spotlight: openedWhenModified,
		reveal:    func(context.Context, string) error { return nil },
	}
}
