package registry

import (
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/modules/dupes"
)

func init() {
	Register(func() module.Module { return dupes.New(dupes.Swept(swept)) })
}

// swept lists the folders the rules of the other modules sweep. The
// duplicate finder never searches them: a copy in a folder that
// another module empties is not one to keep in place of a live one.
func swept(e env.Env) []string {
	var folders []string

	for _, m := range Modules() {
		// A module that never chooses for the user (disk usage, large
		// files) sweeps nothing on its own: its roots are where the user
		// may name an entry, not folders it empties.
		if m.Info().ID == dupes.ModuleID || m.Info().Explicit {
			continue
		}

		for _, rule := range m.Rules(e) {
			for _, root := range rule.Roots {
				folders = append(folders, root.Path)
			}
		}
	}

	return folders
}
