package cli

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
)

// ErrNotASetting is returned for a module setting given to a module
// that does not take it.
var ErrNotASetting = errors.New("not a setting of this module")

// checkModuleSettings checks the settings the configuration saves for
// the modules' scans (config.Config.Modules): one no module takes, or
// whose value the module cannot use, is a warning, and the default
// stands for it.
func checkModuleSettings(cfg *config.Config, modules []module.Module) {
	for _, id := range slices.Sorted(maps.Keys(cfg.Modules)) {
		settings := map[string]module.Setting{}

		for _, m := range modules {
			if t, ok := m.(module.Tunable); ok && m.Info().ID == id {
				for _, s := range t.Settings() {
					settings[s.Name] = s
				}
			}
		}

		for _, name := range slices.Sorted(maps.Keys(cfg.Modules[id])) {
			value := cfg.Modules[id][name]
			setting, ok := settings[name]

			var err error

			switch {
			case !ok:
				err = fmt.Errorf("%s: %w: modules: %s: %q", cfg.Path, config.ErrUnknownSetting, id, name)
			case setting.Check != nil && setting.Check(value) != nil:
				err = fmt.Errorf("%s: %w: modules: %s: %s: %w", cfg.Path, config.ErrBadValue, id, name, setting.Check(value))
			default:
				continue
			}

			cfg.Report(config.Problem{Err: err})
			cfg.SetModule(id, name, "")
		}
	}
}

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
