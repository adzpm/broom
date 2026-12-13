package startup

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

// Errors of the command.
var (
	// ErrNeedYes: the command would have to ask and cannot.
	ErrNeedYes = errors.New("nothing was changed: pass --yes to run without a terminal to confirm in")
	// ErrDeclined: the user answered no.
	ErrDeclined = errors.New("nothing was changed")
	// ErrNoLabel: no label was named.
	ErrNoLabel = errors.New("name the launch agents by label, see 'broom startup list'")
	// ErrNothingDone: every agent named was left alone.
	ErrNothingDone = errors.New("nothing was changed: none of the agents named can be changed that way")
	// ErrUnknownSubcommand: an argument where a subcommand goes.
	ErrUnknownSubcommand = errors.New("unknown subcommand")
	// ErrSomeFailed: something that was asked for was not done.
	ErrSomeFailed = errors.New("not everything could be done")
)

const (
	flagJSON   = "json"
	flagDryRun = "dry-run"
	flagYes    = "yes"
)

// command is one run of 'broom startup'.
type command struct {
	mod Module
	ctx module.CommandContext
}

// CommandLine builds 'broom startup': the list, and disable, enable and
// remove for the user's own launch agents.
func (m Module) CommandLine(c module.CommandContext) *cli.Command {
	run := command{mod: m, ctx: c}

	jsonFlag := &cli.BoolFlag{Name: flagJSON, Usage: "print machine-readable JSON"}

	change := func(name, usage, description string, action Action) *cli.Command {
		return &cli.Command{
			Name:        name,
			Usage:       usage,
			ArgsUsage:   "<label> [<label>...]",
			Description: description,
			Flags: []cli.Flag{
				&cli.BoolFlag{
					Name: flagDryRun, Aliases: []string{"n"},
					Usage: "show the commands that would run and run nothing",
				},
				&cli.BoolFlag{Name: flagYes, Aliases: []string{"y"}, Usage: "run without asking"},
			},
			Action: func(ctx context.Context, cmd *cli.Command) error { return run.change(ctx, cmd, action) },
		}
	}

	return &cli.Command{
		Name:  ModuleID,
		Usage: "list what starts by itself; switch your own launch agents off and on",
		Description: "Without a subcommand, lists launch agents, launch daemons, login items and\n" +
			"background items, who made each and whether it runs now. Changes nothing.\n\n" +
			"Only launch agents of your own (~/Library/LaunchAgents) can be changed here;\n" +
			"login items and system-wide items are switched in System Settings.",
		Flags:  []cli.Flag{jsonFlag},
		Action: run.list,
		Commands: []*cli.Command{
			{
				Name:   "list",
				Usage:  "list what starts by itself; changes nothing",
				Flags:  []cli.Flag{jsonFlag},
				Action: run.list,
			},
			change("disable", "switch launch agents of yours off",
				"Tells launchd not to load the agent again (launchctl disable) and unloads it\n"+
					"from this session (launchctl bootout). Its property list stays where it is;\n"+
					"'broom startup enable' switches it on again.", ActDisable),
			change("enable", "switch disabled launch agents of yours on again",
				"Lets launchd load the agent again (launchctl enable) and loads it now\n"+
					"(launchctl bootstrap).", ActEnable),
			change("remove", "move the property lists of broken or empty launch agents to the Trash",
				"For an agent whose program no longer exists: unloads it, then moves its\n"+
					"property list to the Trash. For an empty property list, which launchd\n"+
					"ignores: moves it to the Trash, unless a job of its name is loaded. Name an\n"+
					"empty one by its file name without .plist. An agent whose program is there\n"+
					"is left alone.", ActRemove),
		},
	}
}

// text is where the command prints what a person reads: nothing that
// could move the cursor or recolour the terminal passes it. JSON goes
// to c.ctx.Out as it is.
func (c command) text() io.Writer {
	return core.TextWriter(c.ctx.Out)
}

// inventory loads the run and takes the inventory.
func (c command) inventory(ctx context.Context) (ui.Deps, Inventory, error) {
	deps, err := c.ctx.Deps()
	if err != nil {
		return ui.Deps{}, Inventory{}, err
	}

	opts := module.ScanOptions{Env: deps.Env, Config: deps.Config}

	inv, err := c.mod.Inventory(ctx, opts, func(ui.ScanEvent) {})

	return deps, inv, err
}

// itemJSON is one item in the JSON output of the list.
type itemJSON struct {
	Kind      string   `json:"kind"`
	Label     string   `json:"label"`
	Path      string   `json:"path"`
	Program   string   `json:"program,omitempty"`
	Arguments []string `json:"arguments,omitempty"`
	Developer string   `json:"developer,omitempty"`
	TeamID    string   `json:"team_id,omitempty"`
	// DeveloperSource says where developer and team_id come from:
	// "code_signature" (what the signature of the program says) or
	// "macos_record" (what macOS wrote into its store of background
	// items). It is absent when nobody is named. broom verifies
	// neither: there is no field that says a name was verified,
	// because none is.
	DeveloperSource string `json:"developer_source,omitempty"`
	Owner           string `json:"owner,omitempty"`
	Status          string `json:"status"`
	Loaded          bool   `json:"loaded"`
	Running         bool   `json:"running"`
	PID             int    `json:"pid,omitempty"`
	Disabled        bool   `json:"disabled"`
	SettingsOff     bool   `json:"settings_off"`
	Broken          bool   `json:"broken"`
	Empty           bool   `json:"empty"`
	// Clash tells that the label names, or may name, a service this
	// file does not define; Rivals are the other files that define it,
	// LoadedFrom the file the loaded service comes from.
	Clash         bool     `json:"clash"`
	Rivals        []string `json:"rivals,omitempty"`
	LoadedFrom    string   `json:"loaded_from,omitempty"`
	Session       string   `json:"session,omitempty"`
	Gone          string   `json:"gone,omitempty"`
	RunAtLoad     bool     `json:"run_at_load"`
	KeepAlive     string   `json:"keep_alive,omitempty"`
	StartInterval int      `json:"start_interval,omitempty"`
	Problem       string   `json:"problem,omitempty"`
	// Changeable tells whether disable, enable or remove can apply.
	Changeable bool `json:"changeable"`
}

// listJSON is the JSON output of the list.
type listJSON struct {
	Items         []itemJSON `json:"items"`
	SystemAgents  int        `json:"system_agents"`
	SystemDaemons int        `json:"system_daemons"`
	Notes         []string   `json:"notes,omitempty"`
}

// list handles 'broom startup' and 'broom startup list'.
func (c command) list(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Present() {
		return fmt.Errorf("%w %q, see 'broom startup --help'", ErrUnknownSubcommand, cmd.Args().First())
	}

	deps, inv, err := c.inventory(ctx)
	if err != nil {
		return err
	}

	if cmd.Bool(flagJSON) {
		return c.listJSON(inv)
	}

	c.listText(deps, inv)

	return nil
}

func (c command) listJSON(inv Inventory) error {
	out := listJSON{
		Items:        make([]itemJSON, 0, len(inv.Items)),
		SystemAgents: inv.SystemAgents, SystemDaemons: inv.SystemDaemons, Notes: inv.Notes,
	}

	for i := range inv.Items {
		item := inv.Items[i]

		out.Items = append(out.Items, itemJSON{
			Kind: item.Kind.Slug(), Label: item.Label, Path: item.Path,
			Program: item.Program, Arguments: item.Job.Arguments,
			Developer: item.Developer, TeamID: item.TeamID, Owner: item.Owner,
			DeveloperSource: item.MakerSource(),
			Status:          item.Standing().Word, Loaded: item.State.Loaded, Running: item.State.Running,
			PID: item.State.PID, Disabled: item.Disabled, SettingsOff: item.SettingsOff,
			Broken: item.Broken(), Empty: item.Empty, Gone: item.Gone,
			Clash: item.Clash(), Rivals: item.Rivals, LoadedFrom: item.Foreign, Session: item.Session,
			RunAtLoad: item.Job.RunAtLoad, KeepAlive: item.Job.KeepAlive, StartInterval: item.Job.StartInterval,
			Problem: item.Problem, Changeable: changeable(item),
		})
	}

	enc := json.NewEncoder(c.ctx.Out)
	enc.SetIndent("", "  ")

	return enc.Encode(out)
}

func (c command) listText(deps ui.Deps, inv Inventory) {
	out := c.text()

	for _, kind := range kinds {
		if inv.Count(kind) == 0 {
			continue
		}

		fmt.Fprintf(out, "%s (%s)\n", kind.Title(), kind.Where())

		for i := range inv.Items {
			item := inv.Items[i]
			if item.Kind != kind {
				continue
			}

			for _, line := range row(deps, item) {
				fmt.Fprintln(out, line)
			}
		}

		fmt.Fprintln(out)
	}

	for _, note := range inv.Notes {
		fmt.Fprintln(out, i18n.T("startup.cli_not_read", "note", core.OneLine(i18n.Text(note))))
	}

	if inv.SystemAgents+inv.SystemDaemons > 0 {
		fmt.Fprintln(out, i18n.T("startup.cli_macos_itself", "agents", i18n.N("startup.agents", inv.SystemAgents),
			"daemons", i18n.N("startup.daemons", inv.SystemDaemons)))
	}

	fmt.Fprintln(out, totals(inv))

	if inv.Count(KindUserAgent) > 0 {
		fmt.Fprintln(out, i18n.T("startup.cli_change_yours"))
	}
}

// row is one item of the list: its standing, its label and who made
// it, and under that whatever stops it or stops broom.
func row(deps ui.Deps, item Item) []string {
	maker := item.Maker()
	if item.Empty || item.Problem != "" {
		maker = "" // a file that defines nothing, or was not read, names nobody
	}

	lines := []string{strings.TrimRight("  "+ui.PadRight(i18n.Text(item.Standing().Word), standingColumn)+" "+
		ui.PadRight(item.Label, labelColumn)+" "+i18n.Text(maker), " ")}

	under := func(text string) {
		lines = append(lines, "  "+strings.Repeat(" ", standingColumn)+" "+text)
	}

	switch {
	case item.Empty:
		under(i18n.T("startup.cli_empty"))
	case item.Clash():
		for _, alert := range clashAlerts(item, func(path string) string { return showPath(deps.Env, path) }) {
			under(alert)
		}
	case item.HardLinked():
		under(i18n.N("startup.cli_hard_links", item.Names))
	case item.Broken():
		under(i18n.T("startup.cli_gone", "what", i18n.Text(item.GoneWhat), "path", printable(item.Gone)))
	case item.Problem != "":
		under(i18n.Text(item.Problem) + ": " + showPath(deps.Env, item.Path))
	}

	return lines
}

// totals sums the inventory up in one line.
func totals(inv Inventory) string {
	if len(inv.Items) == 0 {
		return i18n.T("startup.nothing") + "."
	}

	var parts []string

	for _, kind := range kinds {
		if n := inv.Count(kind); n > 0 {
			parts = append(parts, kind.short(n))
		}
	}

	counts := make(map[string]int)
	for i := range inv.Items {
		counts[inv.Items[i].Standing().Word]++
	}

	var standings []string

	for _, word := range []string{
		wordRunning, wordLoaded, wordNotLoaded, wordOn, wordDisabled, wordSettingsOff, wordBroken,
		wordEmpty, wordClash, wordUnreadable, wordUnknown,
	} {
		if n := counts[word]; n > 0 {
			standings = append(standings, i18n.Itoa(n)+" "+i18n.Text(word))
		}
	}

	return i18n.T("startup.cli_totals", "items", i18n.N("flow.items", len(inv.Items)),
		"kinds", strings.Join(parts, ", "), "standings", strings.Join(standings, ", "))
}

// pick finds the user's agents named on the command line.
func pick(inv Inventory, labels []string) ([]Item, error) {
	items := make([]Item, 0, len(labels))

	for _, label := range labels {
		var found []Item

		other := false

		for i := range inv.Items {
			switch {
			case inv.Items[i].Label != label:
			case inv.Items[i].Kind == KindUserAgent:
				found = append(found, inv.Items[i])
			default:
				other = true
			}
		}

		switch {
		case len(found) == 1:
			items = append(items, found[0])
		case len(found) > 1:
			return nil, fmt.Errorf("%w: %q", errAmbiguousAgent, label)
		case other:
			return nil, fmt.Errorf("%q: %w", label, errNotYours)
		default:
			return nil, fmt.Errorf("%w: %q, see 'broom startup list'", errNoSuchAgent, label)
		}
	}

	return items, nil
}

// change handles disable, enable and remove.
func (c command) change(ctx context.Context, cmd *cli.Command, action Action) error {
	labels := cmd.Args().Slice()
	if len(labels) == 0 {
		return ErrNoLabel
	}

	deps, inv, err := c.inventory(ctx)
	if err != nil {
		return err
	}

	// Settings only add protection: while some of them could not be
	// read, nothing is changed (a dry run changes nothing anyway).
	if deps.Config.Degraded() && !cmd.Bool(flagDryRun) {
		return fmt.Errorf("%w\n%w", config.ErrNotInForce, deps.Config.Protective())
	}

	items, err := pick(inv, labels)
	if err != nil {
		return err
	}

	work := worker{env: deps.Env, cfg: deps.Config, client: c.mod.client(deps.Env), engine: deps.Engine}
	out := c.text()

	// One plan serves the listing, the question and the run: what is
	// printed here is what runs below.
	plans := work.planAll(ctx, action, items)

	if deps.Env.Sandboxed {
		fmt.Fprintln(out, i18n.T("startup.sandbox_notice"))
	}

	commands := c.show(deps, plans)
	todo := accepted(plans)

	summary := i18n.T("startup.cli_summary", "steps", i18n.N("startup.steps", commands),
		"agents", i18n.N("startup.launch_agents", len(todo)))

	switch {
	case len(todo) == 0:
		return ErrNothingDone
	case cmd.Bool(flagDryRun):
		fmt.Fprintln(out, "\n"+i18n.T("startup.cli_dry_run", "summary", summary))

		return nil
	case !cmd.Bool(flagYes):
		err := c.ask(ctx, action, summary)
		if err != nil {
			return err
		}
	}

	return c.run(ctx, deps, work, action, todo)
}

// show prints the plans and returns the number of steps they take.
func (c command) show(deps ui.Deps, plans []Plan) int {
	out := c.text()
	steps := 0

	for _, p := range plans {
		if p.Refused != nil {
			fmt.Fprintf(out, "%s %s: %s\n", ui.PadRight(i18n.T("cli.clean.leave_alone"), wordColumn), p.Item.Label,
				core.OneLine(i18n.Text(p.Refused.Error())))

			continue
		}

		fmt.Fprintln(out, p.Item.Label)

		if p.Note != "" {
			fmt.Fprintf(out, "  %s\n", core.OneLine(i18n.Text(p.Note)))
		}

		for _, step := range p.Steps {
			fmt.Fprintf(out, "  %s %s\n", ui.PadRight(i18n.T("startup.would_run"), wordColumn),
				core.OneLine(step.Command.String()))

			steps++
		}

		if p.Trash != nil {
			fmt.Fprintf(out, "  %s %s\n", ui.PadRight(i18n.T("cli.clean.would_trash"), wordColumn),
				core.Visible(deps.Env.Tilde(p.Trash.Finding.Path)))

			steps++
		}
	}

	return steps
}

// ask gets a yes from the terminal, or explains why it cannot.
func (c command) ask(ctx context.Context, action Action, summary string) error {
	if !c.ctx.Interactive() {
		fmt.Fprintln(c.text())

		return ErrNeedYes
	}

	fmt.Fprint(c.text(), "\n"+i18n.T("startup.cli_question", "action", action.Verb(), "summary", summary)+" ")

	// An interruption while it waits (Ctrl-C) is a no: the command ends
	// there, and what is typed afterwards is not an answer.
	answer, err := module.Answer(ctx, bufio.NewReader(c.ctx.In))

	switch {
	case ctx.Err() != nil:
		fmt.Fprintln(c.text())

		return fmt.Errorf("%w: interrupted", ErrDeclined)
	case err != nil && !errors.Is(err, io.EOF):
		return err
	}

	if module.Yes(answer) {
		return nil
	}

	return ErrDeclined
}

// run carries the plans out and prints what happened.
func (c command) run(ctx context.Context, deps ui.Deps, work worker, action Action, plans []Plan) error {
	out := c.text()

	fmt.Fprintln(out)

	done, failed := 0, 0

	_, err := work.execute(ctx, plans, func(r Result) {
		fmt.Fprintln(out, r.Plan.Item.Label)

		for _, step := range r.Steps {
			fmt.Fprintf(out, "  %s %s\n", ui.PadRight(i18n.Text(stepWord(step)), wordColumn),
				core.OneLine(step.Step.Command.String()))
		}

		if r.Trash != nil && r.Trash.Outcome == safedelete.OutcomeTrashed {
			fmt.Fprintf(out, "  %s %s\n", ui.PadRight(i18n.T("cli.outcome.trashed"), wordColumn),
				core.Visible(deps.Env.Tilde(r.Plan.Item.Path)))
		}

		if r.Err != nil {
			failed++

			fmt.Fprintf(out, "  %s %s\n", ui.PadRight(i18n.Text(wordFailed), wordColumn), core.OneLine(i18n.Text(r.Err.Error())))

			return
		}

		done++
	})
	if err != nil {
		return err
	}

	fmt.Fprintln(out, "\n"+i18n.T("startup.cli_done", "done", action.done(done),
		"log", core.Visible(deps.Env.Tilde(safedelete.LogPath(deps.Env)))))

	if failed > 0 {
		return fmt.Errorf("%w: %d", ErrSomeFailed, failed)
	}

	return nil
}

// The columns of the text output: the standing and the label of an
// item, and the word before a command.
const (
	standingColumn = 16
	labelColumn    = 44
	wordColumn     = 12
)
