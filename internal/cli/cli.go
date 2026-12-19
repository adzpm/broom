// Package cli wires the modules, the engine and the terminal
// interface into the command tree.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/urfave/cli/v3"
	"golang.org/x/term"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/macprefs"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/registry"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/shell"
	"github.com/adzpm/broom/internal/ui"
	reason "github.com/adzpm/broom/internal/why"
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
	// ErrConfigNotInForce is returned by a command that would remove
	// something while part of the configuration could not be read: an
	// exclusion or a switched-off rule may be missing from what is in
	// force. The problems are wrapped.
	ErrConfigNotInForce = config.ErrNotInForce
	// ErrOpenFilesUnknown is returned by a clean that could not read
	// which files are open: what goes for good may be open, so none of
	// it was taken, though the run was asked to. What else it could
	// take it took.
	ErrOpenFilesUnknown = errors.New("broom could not read which files are open: " +
		"nothing that goes for good was removed")
	// ErrUnknownLanguage is returned for a --lang broom has no
	// translation for.
	ErrUnknownLanguage = errors.New("no translation for this language")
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
		Name:  pathName,
		Usage: "folder or volume to measure (disk usage only; default: the home folder)",
	}

	includeRunningFlag = &cli.BoolFlag{
		Name:  "include-running",
		Usage: "also clean data of applications that are running (never of macOS services)",
	}

	langFlag = &cli.StringFlag{
		Name:  "lang",
		Usage: "language of the interface and of what is printed: en, ru, ... (also BROOM_LANG)",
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
	// getenv reads the environment variables that choose the language;
	// languages are those of macOS.
	getenv    func(string) string
	languages func(env.Env) []string
	// lang is the value of --lang: it wins over the setting, also when
	// the settings screen changes that.
	lang string
	// volume tells the size and the free space of the volume a path is
	// on, for the masthead; nil asks the system.
	volume func(path string) (size, free int64)
}

// Option customizes an App.
type Option func(*App)

// WithEnv fixes the environment instead of detecting the machine's:
// the variables of the process and the languages of macOS do not
// choose the language either (see WithLocale).
func WithEnv(e env.Env) Option {
	return func(a *App) {
		a.env = func() (env.Env, error) { return e, nil }
		a.getenv = func(string) string { return "" }
		a.languages = func(env.Env) []string { return nil }
	}
}

// WithLocale sets the environment variables (BROOM_LANG, LC_ALL,
// LC_MESSAGES, LANG) and the languages of macOS the language is chosen
// from.
func WithLocale(getenv func(string) string, languages []string) Option {
	return func(a *App) {
		a.getenv = getenv
		a.languages = func(env.Env) []string { return languages }
	}
}

// WithVolume replaces what the masthead of the interface says about the
// volume of the home folder: the size and the free space it reads from
// the system otherwise. For captures of the screens, which must not
// change with the disk of the machine they are made on.
func WithVolume(volume func(path string) (size, free int64)) Option {
	return func(a *App) { a.volume = volume }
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
		getenv:    os.Getenv,
		languages: macprefs.Languages,
	}

	for _, opt := range opts {
		opt(a)
	}

	a.raw, a.out = a.out, core.TextWriter(a.out)

	return a
}

// Root builds the command tree, with its help in the language the run
// will speak.
func (a *App) Root() *cli.Command {
	a.speakEarly()

	root := &cli.Command{
		Name:  shell.Name,
		Usage: "sweep junk off a Mac, after showing what would go",
		Description: "Without a command, broom opens its terminal interface.\n" +
			"Nothing is ever removed before it was listed and confirmed:\n" +
			"interactively, or with --yes on the command line.",
		Writer: a.out,
		Flags:  []cli.Flag{langFlag},
		Before: a.speak,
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
					"Rules whose entries are each a judgment of their own (the uninstaller's\n" +
					"leftovers of removed applications, local AI models, macOS installers and the\n" +
					"entries of ~/.cache in the junk cleanup) take nothing by --rule: name each\n" +
					"entry with --path.\n\n" +
					"Entries a scan holds back on its own (caches of macOS services, folders it\n" +
					"cannot attribute to an application) are never cleaned from the command line;\n" +
					"select them in the interface.\n\n" +
					"Modules that never choose for you (large, dupes, diskusage, artifacts) clean only the\n" +
					"entries named with --path, all of them or none: each must be something the\n" +
					"scan found (for diskusage, an entry of the home folder or of another volume\n" +
					"that the engine accepts); --rule and --include-running alone take nothing there.\n\n" +
					"Removes nothing unless --yes is given or the question is answered in a terminal.",
				Flags: append([]cli.Flag{dryRunFlag, yesFlag, ruleFlag, pathFlag, includeRunningFlag, moduleFlag,
					snapshotFlag},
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
			a.configCommand(),
		},
	}

	// Modules that bring a command of their own (module.Commander).
	root.Commands = append(root.Commands, a.moduleCommands()...)

	translateHelp(root)
	translateBuiltins()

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

// whyFor is why for the entry that err stopped: an entry the scan
// could not read in full, or that holds another user's folder, is
// called here what the scan calls it (see why.For).
func whyFor(f core.Finding, err error) string {
	if reason.Mark(f, err) != "" {
		return access(f)
	}

	return why(err)
}

// access is what the scan says of an entry it could not read in full,
// or that holds another user's folder; "" for any other.
func access(f core.Finding) string {
	switch f.Access {
	case core.AccessNone:
		return i18n.T("cli.scan.no_access")
	case core.AccessPartial:
		return i18n.T("cli.scan.partly_readable")
	case core.AccessHeld:
		return i18n.Text(reason.MarkHeld)
	case core.AccessLocked:
		return i18n.Text(reason.MarkLocked)
	case core.AccessFull:
		return ""
	default:
		return ""
	}
}

// Interface opens the terminal interface.
func (a *App) Interface(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Present() {
		return fmt.Errorf("unknown command %q, see --help", cmd.Args().First()) //nolint:err113 // carries the argument
	}

	if !a.interactive() {
		return ErrNotATerminal
	}

	app, err := a.shell()
	if err != nil {
		return err
	}

	_, err = tea.NewProgram(app, tea.WithContext(ctx)).Run()

	// However the interface ended (the terminal closed, a signal), a
	// command that has started is let finish and its outcome written.
	ui.StopAndWait()

	return err
}

// Shell builds the terminal interface without starting it, in the
// language the run speaks (BROOM_LANG, the setting, the locale, ...),
// for whoever drives it without a terminal: the captures of the
// screens (internal/screens) do.
func (a *App) Shell() (*shell.App, error) {
	if err := a.setLanguage(""); err != nil {
		return nil, err
	}

	return a.shell()
}

// shell builds the interface: the session, the motion, the hooks the
// settings screen needs.
func (a *App) shell() (*shell.App, error) {
	s, err := a.session()
	if err != nil {
		return nil, err
	}

	deps := ui.Deps{Env: s.env, Config: s.cfg, Engine: s.engine, Dark: true}

	reduced := macprefs.ReduceMotion(s.env)
	ui.SetMotion(ui.MotionFromSettings(s.cfg.Motion, reduced))

	app := shell.New(a.modules, deps)
	app.SetHooks(shell.Hooks{
		Speak:         func(setting string) string { return a.languageOf(a.lang, setting) },
		Reload:        func(env.Env) config.Config { return a.reload() },
		ReducedMotion: reduced,
		Volume:        a.volume,
	})

	return app, nil
}

// speakEarly chooses the language for the help, before the arguments
// are parsed; speak decides again once they are.
func (a *App) speakEarly() {
	flag := langArgument(osArgs())
	if i18n.Match(flag) == "" {
		flag = ""
	}

	var setting string

	if e, err := a.env(); err == nil {
		setting = config.Load(e).Language
	}

	tag := a.languageOf(flag, setting)
	_ = i18n.Set(tag)
	ui.SetLanguage(tag)
}

// speak chooses the language before any command runs: --lang or
// BROOM_LANG, the setting, the locale, the languages of macOS,
// English.
func (a *App) speak(ctx context.Context, cmd *cli.Command) (context.Context, error) {
	return ctx, a.setLanguage(cmd.String(langFlag.Name))
}

// setLanguage chooses the language for the value of --lang.
func (a *App) setLanguage(flag string) error {
	if flag != "" && i18n.Match(flag) == "" {
		return fmt.Errorf("%w: %q (%s)", ErrUnknownLanguage, flag, strings.Join(i18n.Available(), ", "))
	}

	a.lang = flag

	var setting string

	e, err := a.env()
	if err == nil {
		setting = config.Load(e).Language
	}

	tag := a.languageOf(flag, setting)
	_ = i18n.Set(tag) // Detect only returns languages that have a catalog
	ui.SetLanguage(tag)

	return nil
}

// languageOf decides the language from --lang and the setting, and
// from the rest of the places the language may come from.
func (a *App) languageOf(flag, setting string) string {
	src := i18n.Sources{Flag: flag, Setting: setting, Getenv: a.getenv}

	if e, err := a.env(); err == nil {
		src.AppleLanguages = func() []string { return a.languages(e) }
	}

	tag, _ := i18n.Detect(src)

	return tag
}

func (a *App) session() (session, error) {
	e, err := a.env()
	if err != nil {
		return session{}, err
	}

	a.recordAs(e)

	cfg := config.Load(e)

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
	cfg.CheckRules(append(known, cfg.Absent...))
	checkModuleSettings(&cfg, a.modules)

	return session{env: e, cfg: cfg, engine: safedelete.New(e, safedelete.WithExclusions(cfg.Exclude))}, nil
}

// reload reads the configuration again, as a session does.
func (a *App) reload() config.Config {
	s, err := a.session()
	if err != nil {
		return config.Config{}
	}

	return s.cfg
}

// mayRemove refuses a command that would remove something while part
// of the configuration could not be read.
func (s session) mayRemove() error {
	if !s.cfg.Degraded() {
		return nil
	}

	return fmt.Errorf("%w\n%w", ErrConfigNotInForce, s.cfg.Protective())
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
		fmt.Fprintln(a.out, i18n.T("cli.config_none", "path", s.shown(s.env.ConfigPath())))
	} else {
		fmt.Fprintln(a.out, i18n.T("home.config", "path", s.shown(s.cfg.Path),
			"exclusions", i18n.N("home.config_exclusions", len(s.cfg.Exclude)),
			"rules", i18n.N("home.config_rules_off", s.cfg.Off())))
	}

	for _, path := range s.cfg.Missing() {
		fmt.Fprintln(a.out, i18n.T("cli.warning", "text", i18n.T("cli.exclusion_missing", "path", s.shown(path))))
	}

	for _, id := range s.cfg.Absent {
		fmt.Fprintln(a.out, i18n.T("cli.warning", "text", i18n.T("cli.rule_absent", "rule", core.Visible(id))))
	}

	for _, w := range s.cfg.Warnings() {
		fmt.Fprintln(a.out, i18n.T("cli.warning", "text", core.OneLine(i18n.Text(w))))
	}

	fmt.Fprintln(a.out)
}

// warn prints what the scan had to say besides its findings.
func (a *App) warn(s session) {
	for _, text := range s.warnings {
		fmt.Fprintln(a.out, i18n.T("cli.warning", "text", core.OneLine(i18n.Text(text))+"."))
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
