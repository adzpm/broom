package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
)

// ErrNotASetting is returned for a module setting given to a module
// that does not take it.
var ErrNotASetting = errors.New("not a setting of this module")

// settingFlags are the flags of every module setting (see
// module.Tunable). Modules that use the same name share one flag.
func (a *App) settingFlags() []cli.Flag {
	var (
		flags []cli.Flag
		seen  []string
	)

	for _, m := range a.modules {
		t, ok := m.(module.Tunable)
		if !ok {
			continue
		}

		for _, setting := range t.Settings() {
			if slices.Contains(seen, setting.Name) {
				continue
			}

			seen = append(seen, setting.Name)
			flags = append(flags, &cli.StringFlag{
				Name:        setting.Name,
				Usage:       setting.Usage + " (module " + m.Info().ID + ")",
				DefaultText: setting.Default,
			})
		}
	}

	return flags
}

// settingValues collects the settings given for the module. A setting
// the module does not take is an error, not something to ignore.
func (a *App) settingValues(cmd *cli.Command, m module.Module) (map[string]string, error) {
	var own []string

	if t, ok := m.(module.Tunable); ok {
		for _, setting := range t.Settings() {
			own = append(own, setting.Name)
		}
	}

	values := make(map[string]string)

	for _, flag := range a.settingFlags() {
		name := flag.Names()[0]
		if !cmd.IsSet(name) {
			continue
		}

		if !slices.Contains(own, name) {
			return nil, fmt.Errorf("--%s: %w %q", name, ErrNotASetting, m.Info().ID)
		}

		values[name] = cmd.String(name)
	}

	return values, nil
}

// scoped gives each item the rule its module narrowed to the finding,
// for a module that declares its rules at scan time (module.Scoped).
func scoped(s session, items []safedelete.Item) []safedelete.Item {
	sc, ok := s.module.(module.Scoped)
	if !ok {
		return items
	}

	for i := range items {
		items[i].Rule = sc.RuleFor(s.env, items[i].Finding)
	}

	return items
}
