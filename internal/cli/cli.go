// Package cli wires the modules, the engine and the terminal
// interface into the command tree.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/urfave/cli/v3"
	"golang.org/x/term"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/registry"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/shell"
	"github.com/adzpm/broom/internal/ui"
)

// Errors of the command line.
var (
	// ErrNotATerminal is returned when the interface is asked for
	// without a terminal to draw it in.
	ErrNotATerminal = errors.New("not a terminal: use the scan, clean and rules commands, see --help")
	// ErrNeedYes is returned when clean would have to ask and cannot.
	ErrNeedYes = errors.New("nothing was removed: pass --yes to clean without a terminal to confirm in")
	// ErrDeclined is returned when the user answers no.
	ErrDeclined = errors.New("nothing was removed")
	// ErrUnknownModule is returned for a --module that does not exist.
	ErrUnknownModule = errors.New("unknown module")
	// ErrUnknownRule is returned for a --rule that does not exist.
	ErrUnknownRule = errors.New("unknown rule")
	// ErrSomeFailed is returned when clean could not remove everything.
	ErrSomeFailed = errors.New("some items could not be removed")
	// ErrNotAReport is returned for --depth or --path with a module
	// that lists findings rather than a report.
	ErrNotAReport = errors.New("--depth and --path apply to --module diskusage")
	// ErrUnexpectedArgument is returned for an argument that is not a
	// flag. A rule or a path given that way would be ignored, and the
	// command would act on far more than was meant.
	ErrUnexpectedArgument = errors.New("unexpected argument")
)

var (
	jsonFlag = &cli.BoolFlag{
		Name:  "json",
		Usage: "print machine-readable JSON",
	}

	moduleFlag = &cli.StringFlag{
		Name:    "module",
		Aliases: []string{"m"},
		Value:   "junk",
		Usage:   "module to work with",
	}

	dryRunFlag = &cli.BoolFlag{
		Name:    "dry-run",
		Aliases: []string{"n"},
		Usage:   "list what would be removed and remove nothing",
	}

	yesFlag = &cli.BoolFlag{
		Name:    "yes",
		Aliases: []string{"y"},
		Usage:   "remove without asking",
	}

	ruleFlag = &cli.StringSliceFlag{
		Name:    "rule",
		Aliases: []string{"r"},
		Usage:   "clean only this rule; repeat for several (see 'broom rules')",
	}

	depthFlag = &cli.IntFlag{
		Name:  "depth",
		Value: 1,
		Usage: "levels of folders to print (disk usage only)",
	}

	placeFlag = &cli.StringFlag{
		Name:  "path",
		Usage: "folder or volume to measure (disk usage only; default: the home folder)",
	}

	includeRunningFlag = &cli.BoolFlag{
		Name:  "include-running",
		Usage: "also clean data of applications that are running (never of macOS services)",
	}
)

// App holds what the commands work with.
type App struct {
	env     func() (env.Env, error)
	modules []module.Module
	// out is where the commands print what a person reads. Nothing
	// that could move the cursor or recolour the terminal passes it
	// (core.TextWriter). raw is the same destination as it was given:
	// JSON goes there, exact.
	out io.Writer
	raw io.Writer
	in  io.Reader
	// interactive reports whether there is a terminal to ask in.
	interactive func() bool
}

// Option customizes an App.
type Option func(*App)

// WithEnv fixes the environment instead of detecting the machine's.
func WithEnv(e env.Env) Option {
	return func(a *App) { a.env = func() (env.Env, error) { return e, nil } }
}

// WithOutput redirects what the commands print.
func WithOutput(w io.Writer) Option {
	return func(a *App) { a.out = w }
}

// WithInput replaces standard input and tells whether it is a
// terminal someone can answer in.
func WithInput(r io.Reader, interactive bool) Option {
	return func(a *App) {
		a.in = r
		a.interactive = func() bool { return interactive }
	}
}

// WithModules replaces the registered modules.
func WithModules(modules ...module.Module) Option {
	return func(a *App) { a.modules = modules }
}

// New creates the application.
func New(opts ...Option) *App {
	a := &App{
		env:     env.System,
		modules: registry.Modules(),
		out:     os.Stdout,
		in:      os.Stdin,
		interactive: func() bool {
			return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
		},
	}

	for _, opt := range opts {
		opt(a)
	}

	a.raw, a.out = a.out, core.TextWriter(a.out)

	return a
}

// Root builds the command tree.
func (a *App) Root() *cli.Command {
	root := &cli.Command{
		Name:  shell.Name,
		Usage: "sweep junk off a Mac, after showing what would go",
		Description: "Without a command, broom opens its terminal interface.\n" +
			"Nothing is ever removed before it was listed and confirmed:\n" +
			"interactively, or with --yes on the command line.",
		Writer: a.out,
		Action: a.Interface,
		Commands: []*cli.Command{
			{
				Name:   "scan",
				Usage:  "list what could be cleaned; changes nothing",
				Flags:  append([]cli.Flag{jsonFlag, moduleFlag, depthFlag, placeFlag}, a.settingFlags()...),
				Action: a.Scan,
			},
			{
				Name:  "clean",
				Usage: "remove what a scan finds",
				Description: "Without --rule, cleans what the interface would preselect: safe rules,\n" +
					"nothing that belongs to a running application. With --rule, cleans exactly\n" +
					"those rules, caution ones included.\n\n" +
					"Entries a scan holds back on its own (caches of macOS services, folders it\n" +
					"cannot attribute to an application) are never cleaned from the command line;\n" +
					"select them in the interface.\n\n" +
					"Modules that never choose for you (large, dupes, diskusage) clean only the\n" +
					"entries named with --path, all of them or none: each must be something the\n" +
					"scan found (for diskusage, an entry of the home folder or of another volume\n" +
					"that the engine accepts); --rule and --include-running alone take nothing there.\n\n" +
					"Removes nothing unless --yes is given or the question is answered in a terminal.",
				Flags: append([]cli.Flag{dryRunFlag, yesFlag, ruleFlag, pathFlag, includeRunningFlag, moduleFlag},
					a.settingFlags()...),
				Action: a.Clean,
				// A path may contain a comma: --path values are taken
				// whole, --rule values are split by ruleIDs.
				DisableSliceFlagSeparator: true,
			},
			{
				Name:   "rules",
				Usage:  "list the rules",
				Flags:  []cli.Flag{jsonFlag, moduleFlag},
				Action: a.Rules,
			},
			a.undoCommand(),
		},
	}

	// Modules that bring a command of their own (module.Commander).
	root.Commands = append(root.Commands, a.moduleCommands()...)

	return root
}

// session is everything one command run needs.
type session struct {
	env    env.Env
	cfg    config.Config
	engine *safedelete.Engine
	// module is the module the command works with, and values the
	// settings given for it on the command line.
	module module.Module
	values map[string]string
	// warnings are what the scan of the module said that is not a
	// finding (module.ScanOptions.Warn): printed with the result.
	warnings []string
}

// shown is a path as a line of output names it: in the ~ form, and
// quoted with its odd characters escaped when it has any (a line
// feed, an escape sequence), so that a name cannot pass for output of
// broom or redraw the terminal.
func (s session) shown(path string) string {
	return core.Visible(s.env.Tilde(path))
}

// why is the engine's reason for a refusal as one line of output.
func why(err error) string {
	return core.OneLine(safedelete.Explain(err))
}

// Interface opens the terminal interface.
func (a *App) Interface(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Present() {
		return fmt.Errorf("unknown command %q, see --help", cmd.Args().First()) //nolint:err113 // carries the argument
	}

	if !a.interactive() {
		return ErrNotATerminal
	}

	s, err := a.session()
	if err != nil {
		return err
	}

	deps := ui.Deps{Env: s.env, Config: s.cfg, Engine: s.engine, Dark: true}

	_, err = tea.NewProgram(shell.New(a.modules, deps), tea.WithContext(ctx)).Run()

	return err
}

func (a *App) session() (session, error) {
	e, err := a.env()
	if err != nil {
		return session{}, err
	}

	cfg, err := config.Load(e)
	if err != nil {
		return session{}, err
	}

	var known, comeAndGo []string

	for _, m := range a.modules {
		for _, r := range m.Rules(e) {
			known = append(known, r.ID)
		}

		if rs, ok := m.(module.RuleScanner); ok {
			comeAndGo = append(comeAndGo, rs.RulePrefix())
		}
	}

	// A switch for a rule that comes and goes (an application that is
	// not installed right now) is not a mistake; every other unknown
	// rule is.
	cfg.Absent = cfg.AbsentRules(known, comeAndGo)

	err = cfg.Validate(append(known, cfg.Absent...))
	if err != nil {
		return session{}, err
	}

	return session{env: e, cfg: cfg, engine: safedelete.New(e, safedelete.WithExclusions(cfg.Exclude))}, nil
}

// noArguments refuses anything on the command line that is not a flag.
func noArguments(cmd *cli.Command) error {
	if cmd.Args().Present() {
		return fmt.Errorf("%w %q: name rules with --rule, see 'broom %s --help'",
			ErrUnexpectedArgument, cmd.Args().First(), cmd.Name)
	}

	return nil
}

// about prints which configuration the run uses, so that exclusions
// that were not read are never a surprise.
func (a *App) about(s session) {
	if s.cfg.Path == "" {
		fmt.Fprintf(a.out, "Configuration: none (%s does not exist)\n", s.shown(s.env.ConfigPath()))
	} else {
		fmt.Fprintf(a.out, "Configuration: %s (%s, %s switched off)\n", s.shown(s.cfg.Path),
			core.Plural(len(s.cfg.Exclude), "exclusion"), core.Plural(s.cfg.Off(), "rule"))
	}

	for _, path := range s.cfg.Missing() {
		fmt.Fprintf(a.out, "Warning: the exclusion %s does not exist; check its spelling.\n", s.shown(path))
	}

	for _, id := range s.cfg.Absent {
		fmt.Fprintf(a.out, "Warning: the rule %s in the configuration names nothing that is here now; "+
			"it has no effect.\n", core.Visible(id))
	}

	fmt.Fprintln(a.out)
}

// warn prints what the scan had to say besides its findings.
func (a *App) warn(s session) {
	for _, text := range s.warnings {
		fmt.Fprintf(a.out, "Warning: %s.\n", core.OneLine(text))
	}

	if len(s.warnings) > 0 {
		fmt.Fprintln(a.out)
	}
}

func (a *App) module(cmd *cli.Command) (module.Module, error) {
	id := cmd.String(moduleFlag.Name)

	for _, m := range a.modules {
		if m.Info().ID == id {
			return m, ownCommand(m)
		}
	}

	return nil, fmt.Errorf("%w %q", ErrUnknownModule, id)
}
