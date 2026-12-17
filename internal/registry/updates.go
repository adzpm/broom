package registry

import (
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/modules/uninstall"
	"github.com/adzpm/broom/internal/modules/updates"
)

func init() {
	Register(func() module.Module { return updates.New(installed) })
}

// installed hands the list of outdated applications the uninstaller's
// inventory: the same applications, found in the same places and read
// the same way, and no second list to keep in step with the first.
func installed(e env.Env) []updates.App {
	apps := uninstall.Inventory(e)
	out := make([]updates.App, 0, len(apps))

	for _, a := range apps {
		out = append(out, updates.App{
			Path: a.Path, Name: a.Name, ID: a.ID, Short: a.Short, Build: a.Build, Feed: a.Feed,
			Keystone: a.Keystone, Store: a.Store,
			Link: a.Link, Alias: a.Alias, System: a.System, Unread: a.Unread,
		})
	}

	return out
}
