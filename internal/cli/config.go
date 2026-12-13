package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
)

// Errors of the config command.
var (
	// ErrUnknownKey is returned for a key 'broom config' does not know.
	ErrUnknownKey = errors.New("unknown setting; see 'broom config get'")
	// ErrBadConfigValue is returned for a value a setting cannot take.
	ErrBadConfigValue = errors.New("bad value")
)

// pathName is the name of --path, and of 'broom config path'.
const pathName = "path"

// Keys of 'broom config' that are not a rule or a module's setting.
const (
	keyLanguage    = "language"
	keyMotion      = "motion"
	keyExclude     = "exclude"
	keyExcludeAdd  = "exclude.add"
	keyExcludeDrop = "exclude.remove"
	keyDupesSize   = "duplicates.min-size"
	keyRulePrefix  = "rule."
)

func (a *App) configCommand() *cli.Command {
	return &cli.Command{
		Name:  "config",
		Usage: "show or change the settings",
		Description: "The settings are saved in ~/Library/Application Support/broom/config.json.\n" +
			"Keys: language (auto, en, ru, ...), motion (auto, on, off), exclude.add and\n" +
			"exclude.remove (a path), rule.<id> (on, off), duplicates.min-size and the\n" +
			"settings of the modules' scans (large.min-size, large.older-than, large.old-min-size).\n" +
			"Settings only ever add protection: an exclusion or a rule switched off keeps\n" +
			"broom away from more, never from less.",
		Commands: []*cli.Command{
			{
				Name:   pathName,
				Usage:  "print where the settings are saved",
				Action: a.configPath,
			},
			{
				Name:      "get",
				Usage:     "print the settings, or one of them",
				ArgsUsage: "[key]",
				Action:    a.configGet,
			},
			{
				Name:      "set",
				Usage:     "change a setting and save it",
				ArgsUsage: "<key> <value>",
				Action:    a.configSet,
			},
		},
	}
}

func (a *App) configPath(_ context.Context, cmd *cli.Command) error {
	if cmd.Args().Present() {
		return noArguments(cmd)
	}

	e, err := a.env()
	if err != nil {
		return err
	}

	fmt.Fprintln(a.out, e.ConfigPath())

	return nil
}

// setting is one line of 'broom config get'.
type setting struct {
	key, value string
}

func (a *App) configGet(_ context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() > 1 {
		return fmt.Errorf("%w %q", ErrUnexpectedArgument, cmd.Args().Get(1))
	}

	s, err := a.session()
	if err != nil {
		return err
	}

	all := a.settings(s)

	if key := cmd.Args().First(); key != "" {
		for _, item := range all {
			if item.key == key {
				fmt.Fprintln(a.out, item.value)

				return nil
			}
		}

		return fmt.Errorf("%w: %q", ErrUnknownKey, key)
	}

	if s.cfg.Path == "" {
		fmt.Fprintln(a.out, i18n.T("cli.config.none", "path", s.shown(s.env.ConfigPath())))
	} else {
		fmt.Fprintln(a.out, i18n.T("cli.config.file", "path", s.shown(s.cfg.Path)))
	}

	for _, w := range s.cfg.Warnings() {
		fmt.Fprintln(a.out, i18n.T("cli.warning", "text", core.OneLine(i18n.Text(w))))
	}

	fmt.Fprintln(a.out)

	width := 0
	for _, item := range all {
		width = max(width, len(item.key))
	}

	for _, item := range all {
		fmt.Fprintf(a.out, "%-*s  %s\n", width, item.key, core.OneLine(item.value))
	}

	return nil
}

// settings lists every setting with its value in force.
func (a *App) settings(s session) []setting {
	cfg := s.cfg

	language := cfg.Language
	if language == "" {
		language = i18n.Auto
	}

	motion := cfg.Motion
	if motion == "" {
		motion = config.MotionAuto
	}

	excluded := make([]string, 0, len(cfg.Exclude))
	for _, ex := range cfg.Exclude {
		excluded = append(excluded, core.Visible(s.env.Tilde(ex)))
	}

	out := []setting{
		{keyLanguage, language},
		{keyMotion, motion},
		{keyExclude, strings.Join(excluded, ", ")},
		{keyDupesSize, sizeOrDefault(cfg.Duplicates.MinSize, defaultDupesMinSize)},
	}

	for _, m := range a.modules {
		t, ok := m.(module.Tunable)
		if !ok {
			continue
		}

		for _, st := range t.Settings() {
			value := cfg.Module(m.Info().ID)[st.Name]
			if value == "" {
				value = st.Default
			}

			out = append(out, setting{m.Info().ID + "." + st.Name, value})
		}
	}

	for _, id := range a.ruleIDs(s.env) {
		state := "on"
		if !cfg.Enabled(id) {
			state = "off"
		}

		out = append(out, setting{keyRulePrefix + id, state})
	}

	return out
}

// defaultDupesMinSize is what the duplicate finder compares without a
// setting (dupes.DefaultMinSize; the module is not imported here).
const defaultDupesMinSize = 1_000_000

func sizeOrDefault(n, def int64) string {
	if n <= 0 {
		n = def
	}

	return core.FormatBytes(n)
}

// ruleIDs are the rules of every module, sorted.
func (a *App) ruleIDs(e env.Env) []string {
	var ids []string

	for _, m := range a.modules {
		for _, r := range m.Rules(e) {
			ids = append(ids, r.ID)
		}
	}

	slices.Sort(ids)

	return slices.Compact(ids)
}

func (a *App) configSet(_ context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() != 2 { //nolint:mnd // a key and a value
		return fmt.Errorf("%w: broom config set <key> <value>", ErrUnexpectedArgument)
	}

	key, value := cmd.Args().Get(0), cmd.Args().Get(1)

	s, err := a.session()
	if err != nil {
		return err
	}

	cfg := s.cfg.Clone()

	err = a.apply(s.env, &cfg, key, value)
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}

	err = config.Save(s.env, cfg)
	if err != nil {
		return err
	}

	fmt.Fprintln(a.out, i18n.T("cli.config.saved", "path", s.shown(s.env.ConfigPath())))

	return nil
}

// apply changes one setting of cfg.
func (a *App) apply(e env.Env, cfg *config.Config, key, value string) error {
	switch key {
	case keyLanguage:
		if value != i18n.Auto && i18n.Match(value) == "" {
			return fmt.Errorf("%w: %q (%s, %s)", ErrUnknownLanguage, value, i18n.Auto, strings.Join(i18n.Available(), ", "))
		}

		cfg.Language = i18n.Match(value)
	case keyMotion:
		if !slices.Contains([]string{config.MotionAuto, config.MotionOn, config.MotionOff}, value) {
			return fmt.Errorf("%w: %q (auto, on, off)", ErrBadConfigValue, value)
		}

		cfg.Motion = value
	case keyExcludeAdd:
		return cfg.AddExclusion(e, value)
	case keyExcludeDrop:
		return cfg.RemoveExclusion(e, value)
	case keyDupesSize:
		n, err := core.ParseSize(value)
		if err != nil {
			return err
		}

		cfg.Duplicates.MinSize = n
	default:
		return a.applyOther(e, cfg, key, value)
	}

	return nil
}

// applyOther changes a rule switch or a setting of a module.
func (a *App) applyOther(e env.Env, cfg *config.Config, key, value string) error {
	if id, ok := strings.CutPrefix(key, keyRulePrefix); ok {
		if !slices.Contains(a.ruleIDs(e), id) {
			return fmt.Errorf("%w %q, see 'broom rules'", ErrUnknownRule, id)
		}

		on, err := onOff(value)
		if err != nil {
			return err
		}

		return cfg.SetRule(id, on)
	}

	moduleID, name, _ := strings.Cut(key, ".")

	for _, m := range a.modules {
		t, ok := m.(module.Tunable)
		if !ok || m.Info().ID != moduleID {
			continue
		}

		for _, st := range t.Settings() {
			if st.Name != name {
				continue
			}

			if st.Check != nil {
				err := st.Check(value)
				if err != nil {
					return err
				}
			}

			cfg.SetModule(moduleID, name, value)

			return nil
		}
	}

	return fmt.Errorf("%w: %q", ErrUnknownKey, key)
}

func onOff(value string) (bool, error) {
	switch strings.ToLower(value) {
	case "on", "true", "yes":
		return true, nil
	case "off", "false", "no":
		return false, nil
	}

	if b, err := strconv.ParseBool(value); err == nil {
		return b, nil
	}

	return false, fmt.Errorf("%w: %q (on, off)", ErrBadConfigValue, value)
}
