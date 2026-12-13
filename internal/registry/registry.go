// Package registry is the list of modules built into broom.
//
// A module joins by adding one file to this package, named after the
// module, with a single line:
//
//	func init() { Register(mymodule.New) }
//
// One file per module keeps parallel work on different modules from
// touching the same lines.
package registry

import (
	"cmp"
	"slices"

	"github.com/adzpm/broom/internal/module"
)

var factories []func() module.Module

// Register adds a module. It is meant to be called from init.
func Register(factory func() module.Module) {
	factories = append(factories, factory)
}

// Modules returns every registered module, ordered for the main screen.
func Modules() []module.Module {
	modules := make([]module.Module, 0, len(factories))
	for _, factory := range factories {
		modules = append(modules, factory())
	}

	slices.SortStableFunc(modules, func(a, b module.Module) int {
		return cmp.Or(
			cmp.Compare(a.Info().Order, b.Info().Order),
			cmp.Compare(a.Info().ID, b.Info().ID),
		)
	})

	return modules
}

// Find returns the module with the given ID.
func Find(id string) (module.Module, bool) {
	for _, m := range Modules() {
		if m.Info().ID == id {
			return m, true
		}
	}

	return nil, false
}
