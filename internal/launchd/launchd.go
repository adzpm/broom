// Package launchd is the one place in broom that tells launchd to
// change anything (launchctl disable, enable, bootout, bootstrap). It
// also runs the read-only tools the startup module asks about what it
// found (launchctl print, codesign, dsmemberutil), and open for
// System Settings.
//
// Everything goes through a Runner, the seam between broom and the
// system. On the real machine it is System, which runs a short fixed
// list of tools and nothing else. In a sandbox and in tests it is a
// Sim, a small stand-in for launchd that keeps its state in memory:
// no test and no sandbox run ever reaches the real launchd.
//
// Reading is free. Changing is not: a command that changes what
// launchd does is a Step, and steps only run through Client.Apply,
// which writes each one to the removal log before it runs and again
// after. The same Step carries the exact command line the
// confirmation shows, so what is confirmed is what runs.
package launchd

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/adzpm/broom/internal/safedelete"
)

// Errors of this package. Compare with errors.Is.
var (
	// ErrTestGuard: a test binary tried to run a real system tool.
	ErrTestGuard = errors.New("test binary refused to run a system tool")
	// ErrNotAllowed: the command is not one of the tools broom runs.
	ErrNotAllowed = errors.New("not a command broom runs")
	// ErrNoAnswer: a tool did not answer within the time it is given
	// and was stopped. For a command that changes launchd it also
	// means that nobody knows whether the change was made: look at
	// 'broom startup list' before running it again.
	ErrNoAnswer = errors.New("did not answer and was stopped; whether it made its change is not known")
	// ErrNotRun: an earlier command of the same action failed, so this
	// one was not run.
	ErrNotRun = errors.New("not run: an earlier command failed")
	// ErrBadLabel: the label cannot be put into a launchctl target.
	ErrBadLabel = errors.New("label cannot be used as a launchctl target")
)

// Output is what a command printed and how it ended.
type Output struct {
	Stdout, Stderr string
	// Exit is the exit status. A command that ran and failed is not
	// an error of Run: it is an Output with a non-zero Exit.
	Exit int
}

// Runner runs one command, given as an argument vector whose first
// element names the tool: "launchctl", "codesign". It returns an
// error only when the command could not be run at all.
type Runner interface {
	Run(ctx context.Context, argv []string) (Output, error)
}

// Tools broom runs, by the name used in an argument vector.
const (
	toolLaunchctl    = "launchctl"
	toolCodesign     = "codesign"
	toolDsmemberutil = "dsmemberutil"
	toolOpen         = "open"

	verbPrint         = "print"
	verbPrintDisabled = "print-disabled"
)

// SystemDomain is the launchd domain of the system-wide daemons.
const SystemDomain = "system"

// LoginItemsURL opens the Login Items & Extensions pane of System
// Settings, the same pane SMAppService.openSystemSettingsLoginItems
// opens.
const LoginItemsURL = "x-apple.systempreferences:com.apple.LoginItems-Settings.extension"

// Actions a step can take.
const (
	ActionDisable   = "disable"
	ActionEnable    = "enable"
	ActionBootout   = "bootout"
	ActionBootstrap = "bootstrap"
)

// Client asks launchd questions and applies steps for one user.
type Client struct {
	run Runner
	uid int
}

// New builds a client that works through the runner for the user uid.
func New(run Runner, uid int) *Client {
	return &Client{run: run, uid: uid}
}

// UserDomain is the launchd domain of the user's background session,
// where agents limited to it are loaded. broom reads it and never
// changes it.
func (c *Client) UserDomain() string {
	return "user/" + strconv.Itoa(c.uid)
}

// GUIDomain is the launchd domain of the user's graphical session,
// where the agents in ~/Library/LaunchAgents and /Library/LaunchAgents
// are loaded.
func (c *Client) GUIDomain() string {
	return "gui/" + strconv.Itoa(c.uid)
}

// Target names a service in a domain: "gui/501/com.example.agent".
func Target(domain, label string) string {
	return domain + "/" + label
}

// maxLabel is the longest label taken for one: far longer than any
// real label, short enough to stand in a command line and on a
// screen.
const maxLabel = 255

// ValidLabel reports whether a label can stand in a launchctl target
// and be shown as it is: not empty, not endless, valid UTF-8, no
// slash (it
// separates domain and label), and nothing that does not draw: no
// space of any kind, no control character of ASCII or of the C1
// range, no character that only formats (turns the writing direction,
// joins, has no width).
func ValidLabel(label string) bool {
	if label == "" || len(label) > maxLabel || !utf8.ValidString(label) {
		return false
	}

	for _, r := range label {
		if r == '/' || r == ' ' || !unicode.IsPrint(r) {
			return false
		}
	}

	return true
}

// State is what launchd says about one service right now.
type State struct {
	// Known is false when launchd could not be asked; the rest is
	// meaningless then.
	Known bool
	// Loaded tells whether the service is in its domain.
	Loaded bool
	// Running tells whether it has a process, and PID which.
	Running bool
	PID     int
	// LastExit is the last exit status as launchd prints it: "0",
	// "78", "(never exited)". Empty when launchd did not say.
	LastExit string
	// Path is the property list the loaded service was defined by, as
	// launchd prints it. Empty when launchd did not say. A label
	// alone does not tell which file a service comes from: any file
	// may claim any label, and launchd keeps one service per label.
	Path string
}

// exitNoService is how launchctl print ends for a service that is not
// in the domain (launchctl error 113: could not find specified service).
const exitNoService = 113

// State asks launchd about a service. It reads only: launchctl print.
// Whether the service is loaded comes from the exit status; the rest
// is read from the output, whose form launchctl does not promise, so
// it is taken when it is there and left out when it is not.
func (c *Client) State(ctx context.Context, target string) State {
	out, err := c.run.Run(ctx, []string{toolLaunchctl, verbPrint, target})
	if err != nil {
		return State{}
	}

	switch out.Exit {
	case 0:
		st := parseState(out.Stdout)
		st.Known, st.Loaded = true, true

		return st
	case exitNoService:
		return State{Known: true}
	default:
		return State{}
	}
}

// Disabled returns the services launchd is told not to load in a
// domain, by label. It reads only: launchctl print-disabled.
func (c *Client) Disabled(ctx context.Context, domain string) (map[string]bool, error) {
	out, err := c.run.Run(ctx, []string{toolLaunchctl, verbPrintDisabled, domain})
	if err != nil {
		return nil, err
	}

	if out.Exit != 0 {
		return nil, &ExitError{Command: Command{toolLaunchctl, verbPrintDisabled, domain}, Output: out}
	}

	return parseDisabled(out.Stdout), nil
}

// Signature asks codesign who signed the code at path. It reads only:
// codesign -dv displays a signature and verifies nothing.
func (c *Client) Signature(ctx context.Context, path string) Signature {
	out, err := c.run.Run(ctx, []string{toolCodesign, "-dv", "--verbose=2", path})
	if err != nil {
		return Signature{Status: SignUnknown}
	}

	return parseSignature(out)
}

// UserUUID returns the generated UUID of the user, which names the
// user's part of the background items store. It reads only.
func (c *Client) UserUUID(ctx context.Context) (string, error) {
	argv := []string{toolDsmemberutil, "getuuid", "-u", strconv.Itoa(c.uid)}

	out, err := c.run.Run(ctx, argv)
	if err != nil {
		return "", err
	}

	uuid := strings.TrimSpace(out.Stdout)
	if out.Exit != 0 || uuid == "" || strings.ContainsAny(uuid, " /\n") {
		return "", &ExitError{Command: argv, Output: out}
	}

	return uuid, nil
}

// OpenLoginItems opens the Login Items & Extensions pane of System
// Settings. It changes no setting.
func (c *Client) OpenLoginItems(ctx context.Context) error {
	argv := OpenLoginItemsCommand()

	out, err := c.run.Run(ctx, argv)
	if err != nil {
		return err
	}

	if out.Exit != 0 {
		return &ExitError{Command: argv, Output: out}
	}

	return nil
}

// OpenLoginItemsCommand is the command OpenLoginItems runs.
func OpenLoginItemsCommand() Command {
	return Command{toolOpen, LoginItemsURL}
}

// Command is an argument vector, tool first.
type Command []string

// String is the command as one would type it in a shell.
func (c Command) String() string {
	parts := make([]string, 0, len(c))

	for _, arg := range c {
		parts = append(parts, quote(arg))
	}

	return strings.Join(parts, " ")
}

// quote puts an argument in single quotes when a shell would not take
// it as one word otherwise.
func quote(arg string) string {
	plain := arg != "" && !strings.ContainsFunc(arg, func(r rune) bool {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return false
		case strings.ContainsRune("-_./:=@%+,", r):
			return false
		default:
			return true
		}
	})
	if plain {
		return arg
	}

	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

// Step is one command that changes what launchd does.
type Step struct {
	// Action is one of the Action constants.
	Action string
	// Target is the service the step is about:
	// "gui/501/com.example.agent".
	Target string
	// Path is the property list that defines the service.
	Path string
	// Command is exactly what runs, and what the confirmation shows.
	Command Command
}

// DisableSteps are the commands that switch a user agent off: tell
// launchd not to load it again, then, when it is loaded now, take it
// out of the session. Disabling comes first: if the second command
// fails, the agent at least stays off after the next login, and the
// failure is in plain sight; the other way round a failure would let
// it come back silently.
func (c *Client) DisableSteps(label, plist string, loaded bool) ([]Step, error) {
	if !ValidLabel(label) {
		return nil, fmt.Errorf("%w: %q", ErrBadLabel, label)
	}

	target := Target(c.GUIDomain(), label)

	steps := []Step{{
		Action: ActionDisable, Target: target, Path: plist,
		Command: Command{toolLaunchctl, ActionDisable, target},
	}}

	if loaded {
		steps = append(steps, c.bootout(target, plist))
	}

	return steps, nil
}

// EnableSteps are the commands that switch a user agent back on:
// allow launchd to load it, then, when it is not loaded now, load it
// into the session the way the next login would.
func (c *Client) EnableSteps(label, plist string, loaded bool) ([]Step, error) {
	if !ValidLabel(label) {
		return nil, fmt.Errorf("%w: %q", ErrBadLabel, label)
	}

	target := Target(c.GUIDomain(), label)

	steps := []Step{{
		Action: ActionEnable, Target: target, Path: plist,
		Command: Command{toolLaunchctl, ActionEnable, target},
	}}

	if !loaded {
		steps = append(steps, Step{
			Action: ActionBootstrap, Target: target, Path: plist,
			Command: Command{toolLaunchctl, ActionBootstrap, c.GUIDomain(), plist},
		})
	}

	return steps, nil
}

// UnloadSteps is the command that takes a loaded user agent out of
// the session without disabling it, before its property list goes.
func (c *Client) UnloadSteps(label, plist string) ([]Step, error) {
	if !ValidLabel(label) {
		return nil, fmt.Errorf("%w: %q", ErrBadLabel, label)
	}

	return []Step{c.bootout(Target(c.GUIDomain(), label), plist)}, nil
}

// Journal records state changes. *safedelete.StateLog is the one
// production code uses.
type Journal interface {
	Start(change safedelete.StateChange) (int, error)
	Done(seq int, change safedelete.StateChange, failure error) error
}

// StepResult is what happened to one step.
type StepResult struct {
	Step Step
	// Ran tells whether the command was started. A step that did not
	// run changed nothing.
	Ran bool
	// Err is nil when the command ran and reported success.
	Err error
	// LogErr is set when the command ran and its outcome could not be
	// written to the journal. It says nothing about the command, which
	// Err does; it stops the steps that would follow.
	LogErr error
}

// ExitError is a command that ran and reported failure.
type ExitError struct {
	Command Command
	Output  Output
}

func (e *ExitError) Error() string {
	said := firstLine(e.Output.Stderr)
	if said == "" {
		said = firstLine(e.Output.Stdout)
	}

	if said == "" {
		return fmt.Sprintf("%s exited with status %d", e.Command[0], e.Output.Exit)
	}

	return fmt.Sprintf("%s exited with status %d: %s", e.Command[0], e.Output.Exit, said)
}

// firstLine returns the first line of text that says something.
func firstLine(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}

	return ""
}

// Apply runs the steps of one action in order, for the module that
// asks, and stops at the first that fails: the rest is reported as
// not run. Every step is written to the journal before it runs and
// again after; a step that cannot be recorded does not run.
func (c *Client) Apply(ctx context.Context, module string, steps []Step, journal Journal) []StepResult {
	results := make([]StepResult, 0, len(steps))
	stopped := false

	for _, step := range steps {
		res := StepResult{Step: step}

		switch {
		case stopped:
			res.Err = ErrNotRun
		case ctx.Err() != nil:
			res.Err = ctx.Err()
		default:
			res = c.apply(ctx, module, step, journal)
		}

		stopped = stopped || res.Err != nil || res.LogErr != nil
		results = append(results, res)
	}

	return results
}

func (c *Client) apply(ctx context.Context, module string, step Step, journal Journal) StepResult {
	res := StepResult{Step: step}

	// Only the commands this package builds steps of ever run here,
	// whatever a caller puts into a Step.
	if !c.allowed(step.Command) {
		res.Err = fmt.Errorf("%w: %s", ErrNotAllowed, step.Command)

		return res
	}

	change := safedelete.StateChange{
		Module: module, Action: step.Action, Target: step.Target, Path: step.Path, Command: step.Command,
	}

	seq, err := journal.Start(change)
	if err != nil {
		res.Err = err

		return res
	}

	res.Ran = true

	// Once started, the command is not interrupted by stopping the run:
	// a launchctl killed half way may or may not have made its change,
	// and nobody could say which. Canceling stops what comes after it
	// (see Apply). The runner's own time limit still holds: a command
	// that does not answer at all is stopped after it, and fails with
	// ErrNoAnswer.
	out, err := c.run.Run(context.WithoutCancel(ctx), step.Command)
	if err == nil && out.Exit != 0 {
		err = &ExitError{Command: step.Command, Output: out}
	}

	res.Err = err

	// The command ran; a journal that fails now cannot undo that, and
	// does not make a command that succeeded a failed one. It is said
	// apart, and it stops whatever would come next.
	res.LogErr = journal.Done(seq, change, err)

	return res
}

// allowed reports whether a command is one a step may run: one of
// four launchctl verbs, about one service in the graphical session
// of the client's user. Never the system domain, never another user,
// and never a whole domain: booting out gui/<uid> would end the
// session.
func (c *Client) allowed(cmd Command) bool {
	const (
		serviceForm = 3 // launchctl <verb> <service target>
		pathForm    = 4 // launchctl bootstrap <domain> <path>
	)

	if len(cmd) < serviceForm || cmd[0] != toolLaunchctl {
		return false
	}

	switch cmd[1] {
	case ActionDisable, ActionEnable, ActionBootout:
		label, ok := strings.CutPrefix(cmd[2], c.GUIDomain()+"/")

		return len(cmd) == serviceForm && ok && ValidLabel(label)
	case ActionBootstrap:
		return len(cmd) == pathForm && cmd[2] == c.GUIDomain() && strings.HasPrefix(cmd[3], "/")
	default:
		return false
	}
}

func (c *Client) bootout(target, plist string) Step {
	return Step{
		Action: ActionBootout, Target: target, Path: plist,
		Command: Command{toolLaunchctl, ActionBootout, target},
	}
}
