package cli

import (
	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/ui"
)

// moduleCommands collects the commands that modules bring themselves
// (module.Commander), in the order of the modules.
func (a *App) moduleCommands() []*cli.Command {
	c := module.CommandContext{
		Deps: func() (ui.Deps, error) {
			s, err := a.session()
			if err != nil {
				return ui.Deps{}, err
			}

			return ui.Deps{Env: s.env, Config: s.cfg, Engine: s.engine}, nil
		},
		// A command of a module prints text or JSON: it gets the output
		// as it is, and wraps what a person reads (core.TextWriter).
		Out:         a.raw,
		In:          a.in,
		Interactive: a.interactive,
	}

	var commands []*cli.Command

	for _, m := range a.modules {
		if commander, ok := m.(module.Commander); ok {
			commands = append(commands, commander.CommandLine(c))
		}
	}

	return commands
}
