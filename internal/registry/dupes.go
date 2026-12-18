package registry

import (
	"slices"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/modules/dupes"
)

func init() {
	Register(func() module.Module { return dupes.New(dupes.Swept(swept), dupes.Taken(taken)) })
}

// swept lists the folders the rules of the other modules sweep. The
// duplicate finder never searches them: a copy in a folder that
// another module empties is not one to keep in place of a live one.
func swept(e env.Env) []string {
	return roots(e, func(core.Rule) bool { return true })
}

// taken lists those of the swept folders from which entries go to the
// Trash one by one, not for good: where the uninstaller finds what an
// application left. They are not places that get emptied, and the
// duplicate finder says so when a folder is chosen there.
func taken(e env.Env) []string {
	emptied := roots(e, func(rule core.Rule) bool { return rule.Disposal != core.DisposalTrash })

	// A folder one rule empties and another takes things from is one
	// that gets emptied.
	return slices.DeleteFunc(
		roots(e, func(rule core.Rule) bool { return rule.Disposal == core.DisposalTrash }),
		func(folder string) bool { return slices.Contains(emptied, folder) },
	)
}

// roots lists the folders of the rules of the other modules that a
// test holds for.
func roots(e env.Env, of func(core.Rule) bool) []string {
	var folders []string

	for _, m := range Modules() {
		// A module that never chooses for the user (disk usage, large
		// files) sweeps nothing on its own: its roots are where the user
		// may name an entry, not folders it empties.
		if m.Info().ID == dupes.ModuleID || m.Info().Explicit {
			continue
		}

		for _, rule := range m.Rules(e) {
			if !of(rule) {
				continue
			}

			for _, root := range rule.Roots {
				folders = append(folders, root.Emptied()...)
			}
		}
	}

	return folders
}
