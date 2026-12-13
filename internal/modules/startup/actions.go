package startup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/i18n"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/safedelete"
)

// Action is what broom can do to a launch agent of the user.
type Action int

// The actions.
const (
	// ActDisable takes an agent out of the session and keeps launchd
	// from loading it again.
	ActDisable Action = iota
	// ActEnable undoes ActDisable.
	ActEnable
	// ActRemove moves the property list of a broken agent to the
	// Trash, after unloading it.
	ActRemove
)

// Verb names the action: "Disable".
func (a Action) Verb() string {
	switch a {
	case ActDisable:
		return i18n.T("startup.verb_disable")
	case ActEnable:
		return i18n.T("startup.verb_enable")
	case ActRemove:
		return i18n.T("startup.verb_remove")
	default:
		return i18n.T("startup.verb_change")
	}
}

// done counts the agents the action was done to: "3 launch agents
// disabled".
func (a Action) done(n int) string {
	switch a {
	case ActDisable:
		return i18n.N("startup.done_disable", n)
	case ActEnable:
		return i18n.N("startup.done_enable", n)
	case ActRemove:
		return i18n.N("startup.done_remove", n)
	default:
		return i18n.N("startup.done_change", n)
	}
}

// Past names the action when it is done: "disabled".
func (a Action) Past() string {
	switch a {
	case ActDisable:
		return "disabled"
	case ActEnable:
		return "enabled"
	case ActRemove:
		return "moved to the Trash"
	default:
		return "changed"
	}
}

// Why an action is refused. Compare with errors.Is.
var (
	errNotYours = errors.New(
		"broom changes only your own launch agents; change this one in System Settings")
	errExcluded     = errors.New("excluded in the broom configuration")
	errUnreadable   = errors.New("its property list cannot be understood")
	errChanged      = errors.New("changed since the scan; scan again")
	errStateUnknown = errors.New("launchd could not be asked about it")
	errAlreadyOff   = errors.New("already disabled")
	errNotDisabled  = errors.New("not disabled")
	errSettingsOff  = errors.New("switched off in System Settings already; switch it on or off there")
	errNotBroken    = errors.New("its program is there; disable it instead")
	errEmptyOnly    = errors.New("an empty property list: launchd ignores it; it can only be moved to the Trash")
	errEmptyLoaded  = errors.New("a job of this name is loaded; the empty file is left alone")
	errEmptyUnnamed = errors.New("launchd cannot be asked whether a job of this name is loaded")
	errHardLinked   = errors.New(
		"the file has another name somewhere (a hard link): it may be another service's property list")
	errLinked      = errors.New("a symbolic link: broom shows where it leads and does not act through it")
	errLabelShared = errors.New(
		"another property list defines the same label, and a launchctl command would act on that one")
	errForeign    = errors.New("the service loaded under this label comes from another file")
	errUnsourced  = errors.New("a service is loaded under this label, and launchd does not say from which file")
	errBackground = errors.New(
		"it is loaded in the background session of the user, which broom does not change")
	errNotAsConfirmed  = errors.New("it is no longer what you confirmed; nothing was run")
	errNotLoaded       = errors.New("launchd reported success, but the agent is not loaded")
	errLoadedElsewhere = errors.New("the service that is loaded now does not come from this file")
	errNotRecorded     = errors.New("the command ran, but the log could not be written; the rest was not run")
	errNothingToDo     = errors.New("nothing to do")
	errNotAllRan       = errors.New("stopped after a command failed")
	errNotTrashed      = errors.New("the property list was not moved to the Trash")
	errRuleOff         = errors.New("switched off in the broom configuration")
	errNoSuchAgent     = errors.New("no launch agent of yours has this label")
	errAmbiguousAgent  = errors.New("more than one launch agent of yours has this label")
)

// Plan is one action on one agent, checked against the system as it
// is at the moment of planning. Steps are exactly the commands that
// will run, in order; Trash is what the engine will be handed after
// them.
type Plan struct {
	Action Action
	Item   Item
	Steps  []launchd.Step
	Trash  *safedelete.Item
	// Note is a remark for the confirmation.
	Note string
	// Refused says why nothing will be done. A refused plan has no
	// steps and no Trash.
	Refused error
}

// Result is what happened to one plan.
type Result struct {
	Plan  Plan
	Steps []launchd.StepResult
	// Trash is the engine's answer for an ActRemove whose commands
	// all succeeded.
	Trash *safedelete.Result
	// Err is nil when everything the plan named was done.
	Err error
}

// worker plans and carries out actions.
type worker struct {
	env    env.Env
	cfg    config.Config
	client *launchd.Client
	engine *safedelete.Engine
}

// survey is what the system says at one moment about everything a
// plan depends on besides the agent itself: which labels launchd is
// told not to load, and which file defines which label.
type survey struct {
	off    map[string]bool
	offErr error
	census census
}

// look takes a survey. It only reads.
func (w worker) look(ctx context.Context) survey {
	off, err := w.client.Disabled(ctx, w.client.GUIDomain())

	// Without the store the census lacks the agents applications
	// registered from inside their bundle; whatever is loaded under a
	// label is still checked against its file (see owned).
	store, _ := loadStore(ctx, w.env, w.client)

	return survey{off: off, offErr: err, census: takeCensus(w.env, store)}
}

// planAll checks an action against each item as it is now. The scan
// may be minutes old: every property list is looked at again, and
// launchd is asked again, so the commands fit what is there.
func (w worker) planAll(ctx context.Context, action Action, items []Item) []Plan {
	now := w.look(ctx)

	plans := make([]Plan, 0, len(items))
	for _, item := range items {
		plans = append(plans, w.plan(ctx, action, item, now))
	}

	return plans
}

// plan checks an action against one item.
func (w worker) plan(ctx context.Context, action Action, item Item, now survey) Plan {
	p := Plan{Action: action, Item: item}

	if item.Empty {
		p.Refused = w.planEmpty(ctx, &p)

		return p
	}

	job, err := w.recheck(item)
	if err != nil {
		p.Refused = err

		return p
	}

	state, err := w.owned(ctx, item.Path, job.Label, now)

	switch {
	case err != nil:
		p.Refused = err

		return p
	case now.offErr != nil || !state.Known:
		p.Refused = errStateUnknown

		return p
	}

	switch action {
	case ActDisable:
		w.planDisable(&p, state, now.off[job.Label])
	case ActEnable:
		w.planEnable(&p, state, now.off[job.Label])
	case ActRemove:
		w.planRemove(ctx, &p, job, state)
	}

	if p.Refused != nil {
		p.Steps, p.Trash = nil, nil
	}

	return p
}

// owned makes sure that a launchctl command about the label can only
// ever reach the service this very file defines, and returns the
// state of that service in the graphical session.
//
// launchd knows a service by its label, and any file may claim any
// label. So no other file may define the label (the census), and
// whatever is loaded under it, in either session of the user, must
// have been loaded from this file (the path launchctl print reports).
// Anything else is refused: a command would act on a service that is
// not this file's.
func (w worker) owned(ctx context.Context, path, label string, now survey) (launchd.State, error) {
	if rivals := now.census.rivals(label, path); len(rivals) > 0 {
		also := showPath(w.env, rivals[0])
		if more := len(rivals) - 1; more > 0 {
			also += fmt.Sprintf(" and %d more", more)
		}

		return launchd.State{}, fmt.Errorf("%w: %s", errLabelShared, also)
	}

	state, err := w.fromThisFile(ctx, w.client.GUIDomain(), path, label)
	if err != nil {
		return launchd.State{}, err
	}

	// The background session is read only: an agent loaded there, even
	// from this file, is not broom's to change.
	background, err := w.fromThisFile(ctx, w.client.UserDomain(), path, label)

	switch {
	case err != nil:
		return launchd.State{}, err
	case !background.Known:
		return launchd.State{}, errStateUnknown
	case background.Loaded:
		return launchd.State{}, errBackground
	}

	return state, nil
}

// fromThisFile asks launchd about the label in a domain, and refuses
// a service that was loaded from another file, or from no file
// launchd names.
func (w worker) fromThisFile(ctx context.Context, domain, path, label string) (launchd.State, error) {
	state, foreign, unsourced := origin(w.client.State(ctx, launchd.Target(domain, label)), path)

	switch {
	case unsourced:
		return launchd.State{}, errUnsourced
	case foreign != "":
		return launchd.State{}, fmt.Errorf("%w: %s", errForeign, showPath(w.env, foreign))
	default:
		return state, nil
	}
}

// mine tells whether broom may act on the item at all, and whether
// it still is the file the scan listed.
func (w worker) mine(item Item) error {
	switch {
	case item.Kind != KindUserAgent:
		return errNotYours
	case item.Excluded || w.cfg.Excludes(item.Path):
		return errExcluded
	case item.Problem != "" || (item.actionable == "" && !item.Empty):
		return errUnreadable
	case item.Link != "":
		return errLinked
	}

	stamp, err := safedelete.Stamp(item.Path)
	if err != nil || stamp != item.Stamp {
		return errChanged
	}

	// A second name may have appeared since the scan.
	if info, err := os.Lstat(item.Path); err != nil || names(info) > 1 || item.HardLinked() {
		return errHardLinked
	}

	return nil
}

// planEmpty plans the one thing that can be done about an empty
// property list: moving it to the Trash, and only while launchd has
// nothing loaded under its name. It returns why not.
func (w worker) planEmpty(ctx context.Context, p *Plan) error {
	item := p.Item

	err := w.mine(item)

	switch {
	case err != nil:
		return err
	case p.Action != ActRemove:
		return errEmptyOnly
	}

	err = w.switchedOff(RuleEmpty)
	if err != nil {
		return err
	}

	// Still the same bytes, and still none that define anything.
	job, err := readJob(item.Path)

	switch {
	case err != nil || !job.Empty || job.Digest != item.Job.Digest:
		return errChanged
	case item.named == "":
		return errEmptyUnnamed
	}

	// A job of this name in either session of the user: the file is
	// left alone, whatever that job was loaded from.
	for _, domain := range []string{w.client.GUIDomain(), w.client.UserDomain()} {
		state := w.client.State(ctx, launchd.Target(domain, item.named))

		switch {
		case !state.Known:
			return errStateUnknown
		case state.Loaded:
			return errEmptyLoaded
		}
	}

	return w.trash(ctx, p)
}

// recheck tells whether broom may act on the item, and whether it
// still is what the scan listed: the same file, with the same bytes
// in it. A file rewritten in place keeps its identity; its digest
// tells. It returns the job as the property list has it.
func (w worker) recheck(item Item) (Job, error) {
	err := w.mine(item)
	if err != nil {
		return Job{}, err
	}

	job, err := readJob(item.Path)
	if err != nil || job.Digest != item.Job.Digest || job.Label != item.actionable {
		return Job{}, errChanged
	}

	return job, nil
}

func (w worker) planDisable(p *Plan, state launchd.State, off bool) {
	label, path := p.Item.actionable, p.Item.Path

	switch {
	case off && !state.Loaded:
		p.Refused = errAlreadyOff
	case off:
		// Disabled by someone, yet still in the session: finish the job.
		p.Steps, p.Refused = w.client.UnloadSteps(label, path)
		p.Note = "It is disabled already, but still loaded."
	case p.Item.SettingsOff:
		p.Refused = errSettingsOff
	default:
		p.Steps, p.Refused = w.client.DisableSteps(label, path, state.Loaded)
	}
}

func (w worker) planEnable(p *Plan, state launchd.State, off bool) {
	if !off {
		p.Refused = errNotDisabled

		return
	}

	// With its switch in System Settings off, macOS would refuse to
	// load it: lift broom's part and say what is left.
	loaded := state.Loaded
	if p.Item.SettingsOff {
		loaded = true
		p.Note = "It stays off until you also switch it on in System Settings > General > Login Items & Extensions."
	}

	p.Steps, p.Refused = w.client.EnableSteps(p.Item.actionable, p.Item.Path, loaded)
}

func (w worker) planRemove(ctx context.Context, p *Plan, job Job, state launchd.State) {
	if what, _ := missing(w.env, job); what == "" {
		p.Refused = errNotBroken

		return
	}

	// Before anything is planned, the unloading included: a rule that
	// is off takes nothing, and nothing is done on its behalf.
	p.Refused = w.switchedOff(RuleBroken)
	if p.Refused != nil {
		return
	}

	if state.Loaded {
		p.Steps, p.Refused = w.client.UnloadSteps(p.Item.actionable, p.Item.Path)
		if p.Refused != nil {
			return
		}
	}

	p.Refused = w.trash(ctx, p)
}

// switchedOff refuses, with the reason, what a rule would take while
// that rule is switched off in the configuration. The scan honours
// the switch by not listing what the rule finds; removing is the same
// rule at work, whichever way it was asked for: 'broom clean', 'broom
// startup remove', or the key on the screen.
func (w worker) switchedOff(ruleID string) error {
	if w.cfg.Enabled(ruleID) {
		return nil
	}

	return fmt.Errorf("the rule %s is %w", ruleID, errRuleOff)
}

// trash adds the move of the property list to the plan, after asking
// the engine, so that a refusal shows before anything runs. It
// returns why the engine would not.
func (w worker) trash(ctx context.Context, p *Plan) error {
	f := finding(p.Item)

	rule := brokenRule(w.env)
	if f.RuleID == RuleEmpty {
		rule = emptyRule(w.env)
	}

	// Asked once more where the rule is handed to the engine: nothing
	// reaches it under a rule that is off, whatever path led here.
	err := w.switchedOff(rule.ID)
	if err != nil {
		return err
	}

	trash := safedelete.Item{Rule: rule, Finding: f}

	for _, check := range w.engine.PlanWith(ctx, []safedelete.Item{trash}, nil) {
		if check.Err != nil {
			return fmt.Errorf("%w: %s", errNotTrashed, safedelete.Explain(check.Err))
		}
	}

	p.Trash = &trash

	return nil
}

// emptyNote is what a finding says about an empty property list.
const emptyNote = "An empty property list: launchd ignores it, so nothing starts or stops when it goes."

// finding describes the property list of a user agent to the engine:
// a broken agent, or an empty file.
func finding(item Item) core.Finding {
	f := core.Finding{
		Module: ModuleID, RuleID: RuleBroken, Path: item.Path, Name: item.Label,
		Size: item.Size, Files: 1, Risk: core.RiskCaution, Disposal: core.DisposalTrash,
		Note:  "Nothing would run: the " + item.GoneWhat + " is gone (" + printable(item.Gone) + ").",
		Stamp: item.Stamp,
	}

	if item.Empty {
		f.RuleID, f.Note = RuleEmpty, emptyNote
	}

	return f
}

// execute carries out the plans one after another and reports each
// result to progress (which may be nil). A plan stops at its first
// command that fails: a property list is never moved to the Trash
// while its agent could not be unloaded. The returned error is not
// nil only when nothing could be attempted: the log cannot be opened.
func (w worker) execute(ctx context.Context, plans []Plan, progress func(Result)) ([]Result, error) {
	var journal *safedelete.StateLog

	if slices.ContainsFunc(plans, func(p Plan) bool { return len(p.Steps) > 0 }) {
		var err error

		// What cannot be recorded is not done.
		journal, err = safedelete.OpenStateLog(w.env)
		if err != nil {
			return nil, err
		}

		defer func() { _ = journal.Close() }()
	}

	now := w.look(ctx)
	results := make([]Result, 0, len(plans))

	for _, p := range plans {
		res := w.carryOut(ctx, p, journal, now)
		results = append(results, res)

		if progress != nil {
			progress(res)
		}
	}

	return results, nil
}

func (w worker) carryOut(ctx context.Context, p Plan, journal *safedelete.StateLog, now survey) Result {
	res := Result{Plan: p}

	switch {
	case p.Refused != nil:
		res.Err = p.Refused

		return res
	case len(p.Steps) == 0 && p.Trash == nil:
		res.Err = errNothingToDo

		return res
	case ctx.Err() != nil:
		res.Err = ctx.Err()

		return res
	}

	// The confirmation may have stood open for any length of time.
	// The plan is made again from what is there this moment, and runs
	// only if it comes out as the one that was confirmed.
	fresh := w.plan(ctx, p.Action, p.Item, now)

	switch {
	case fresh.Refused != nil:
		res.Err = fmt.Errorf("%w: %w", errNotAsConfirmed, fresh.Refused)

		return res
	case !samePlan(fresh, p):
		res.Err = errNotAsConfirmed

		return res
	}

	if len(p.Steps) > 0 {
		res.Steps = w.client.Apply(ctx, ModuleID, p.Steps, journal)

		res.Err = w.judge(ctx, p, res.Steps)
		if res.Err != nil {
			return res
		}
	}

	if p.Trash == nil {
		return res
	}

	trashed, err := w.engine.Execute(ctx, []safedelete.Item{*p.Trash}, nil)

	switch {
	case err != nil:
		res.Err = err
	case len(trashed) != 1:
		res.Err = errNotTrashed
	default:
		res.Trash = &trashed[0]

		if trashed[0].Outcome != safedelete.OutcomeTrashed {
			res.Err = fmt.Errorf("%w: %s", errNotTrashed, safedelete.Explain(trashed[0].Err))
		}
	}

	return res
}

// samePlan reports whether two plans run the same commands and move
// the same file.
func samePlan(a, b Plan) bool {
	same := slices.EqualFunc(a.Steps, b.Steps, func(x, y launchd.Step) bool {
		return slices.Equal(x.Command, y.Command)
	})

	switch {
	case !same, (a.Trash == nil) != (b.Trash == nil):
		return false
	case a.Trash == nil:
		return true
	default:
		return a.Trash.Finding.Path == b.Trash.Finding.Path && a.Trash.Finding.Stamp == b.Trash.Finding.Stamp
	}
}

// judge says whether the commands of a plan did what the plan was
// for. A command that failed, or that could not be recorded, stops
// the plan; and after a bootstrap launchd is asked what it has under
// the label now: it must be this file.
func (w worker) judge(ctx context.Context, p Plan, steps []launchd.StepResult) error {
	loaded := false

	for _, step := range steps {
		switch {
		case step.Err != nil && !errors.Is(step.Err, launchd.ErrNotRun):
			return fmt.Errorf("%w: %w", errNotAllRan, step.Err)
		case step.LogErr != nil:
			return fmt.Errorf("%w: %w", errNotRecorded, step.LogErr)
		case step.Err != nil:
			return fmt.Errorf("%w: %w", errNotAllRan, step.Err)
		}

		loaded = loaded || step.Step.Action == launchd.ActionBootstrap
	}

	if !loaded {
		return nil
	}

	state := w.client.State(ctx, launchd.Target(w.client.GUIDomain(), p.Item.actionable))

	switch {
	case !state.Loaded:
		return errNotLoaded
	case state.Path == "" || !sameFile(state.Path, p.Item.Path):
		return errLoadedElsewhere
	default:
		return nil
	}
}

// Outcome says in a few words what was done.
func (r Result) Outcome() string {
	if r.Err != nil {
		return wordFailed + ": " + r.Err.Error()
	}

	done := r.Plan.Action.Past()

	for _, step := range r.Steps {
		switch step.Step.Action {
		case launchd.ActionBootout:
			if r.Plan.Action == ActRemove {
				done = "unloaded and " + done
			} else {
				done += " and unloaded"
			}
		case launchd.ActionBootstrap:
			done += " and loaded"
		}
	}

	return done
}

// Words for what became of a command.
const (
	wordRan    = "ran"
	wordFailed = "failed"
	wordNotRun = "not run"
)

// stepWord says what became of one command.
func stepWord(step launchd.StepResult) string {
	switch {
	case !step.Ran:
		return wordNotRun
	case step.Err != nil:
		return wordFailed
	case step.LogErr != nil:
		return wordRan + ", not logged"
	default:
		return wordRan
	}
}
