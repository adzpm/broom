package diskusage

// Removing local Time Machine snapshots the user chose. Unlike the
// caches and logs broom removes for good, what goes does not grow
// back: a snapshot is a moment the Mac can be restored to, and once it
// is removed it is gone. So:
//
//   - only a snapshot broom classified as Time Machine's, by the exact
//     form of its name, is ever planned; the sealed system of macOS,
//     the snapshots of updates and those of other applications are
//     refused whichever way they are asked for;
//   - one snapshot per command, by its date: 'tmutil deletelocalsnapshots
//     <date>', and only when no other snapshot of the same date is on
//     any mounted disk (tmutil removes that date on every one);
//   - right before the command, the system is looked at once more (the
//     snapshot is still listed, still Time Machine's, no backup runs,
//     nothing may be restoring, it is not mounted); in doubt, it stays;
//   - the command is written to the removal log before it runs and
//     after; one that cannot be written does not run;
//   - afterwards the list is read again, and what is said to be gone is
//     what is no longer listed.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
	"github.com/adzpm/broom/internal/safedelete"
)

// RuleSnapshots is the rule a local Time Machine snapshot is removed
// under. Switched off in the configuration, no snapshot is removed,
// from the interface or from the command line.
const RuleSnapshots = "diskusage-snapshots"

// snapshotRule describes the removal of snapshots. It declares no
// roots: the engine removes no file under it, and is never handed
// anything of it. It is a rule so that it can be switched off like
// every other removal, and so that it is listed with them.
func snapshotRule() core.Rule {
	return core.Rule{
		ID:          RuleSnapshots,
		Title:       "Local Time Machine snapshots",
		Description: "A local snapshot of Time Machine you chose on the page of a volume, removed with tmutil.",
		Category:    title,
		Risk:        core.RiskCaution,
		Caution: "A snapshot does not go to the Trash, and 'broom undo' cannot bring it back: " +
			"what changed or was deleted since that moment can no longer be restored from it.",
		Disposal: core.DisposalPermanent,
	}
}

// Why a snapshot stays. Compare with errors.Is; the texts are data,
// translated where a person reads them.
var (
	errSnapshotRuleOff = fmt.Errorf("the rule %s is switched off in the broom configuration", RuleSnapshots)
	errSnapshotConfig  = errors.New("the configuration could not be read in full, " +
		"so the switch of this rule may not be in force; fix it (see 'broom config path')")
	errNotTimeMachine = errors.New("it is not a local snapshot of Time Machine; broom removes no other")
	errNotListed      = errors.New("the snapshots could not be listed again")
	errSnapshotGone   = errors.New("it is no longer listed")
	errSnapshotNew    = errors.New("a snapshot of the same name is listed, but not the one that was shown")
	errSameDate       = errors.New("a snapshot of the same moment is on another disk, and tmutil would remove both")
	errBackupUnknown  = errors.New("whether Time Machine is backing up could not be told")
	errBackupRunning  = errors.New("a backup by Time Machine is running right now")
	errProcsUnknown   = errors.New("the running programs could not be listed, so a restore cannot be ruled out")
	errRestoring      = errors.New("a program that restores from Time Machine is running")
	errMounted        = errors.New("it is mounted, so something may be reading from it")
	errNotAsPlanned   = errors.New("it is not as it was when you confirmed")
	errSnapshotLog    = errors.New("the command could not be written to the removal log, so it did not run")
	errStopped        = errors.New("not run: stopped")
	errLogStopped     = errors.New("not run: an earlier command could not be written to the removal log")
	errTmutilFailed   = errors.New("tmutil reported a failure")
	errExcluded       = errors.New("excluded in the broom configuration")
	// errNotRecorded is what the startup module says of the same case.
	errNotRecorded = errors.New("the command ran, but the log could not be written; the rest was not run")
	// Why it is not known whether a snapshot whose command ran is gone.
	errVolumeGone = errors.New("the disk is no longer there")
	errListUnread = errors.New("the snapshots could not be listed again")
)

// SnapPlan is the removal of one snapshot, checked against the system
// as it was when the plan was made.
type SnapPlan struct {
	Snapshot Snapshot
	// Date is the date tmutil is given, read from the name.
	Date string
	// Command is exactly what runs, program first.
	Command []string
	// Refused says why the snapshot stays; nil when it goes.
	Refused error
}

// String is the command as the confirmation shows it.
func (p SnapPlan) String() string { return strings.Join(p.Command, " ") }

// SnapResult is what became of one planned removal.
type SnapResult struct {
	Plan SnapPlan
	// Ran tells that the command ran: its outcome is in Err.
	Ran bool
	// Err says why the snapshot was not removed: refused when looked at
	// again, not run, or the command failed.
	Err error
	// LogErr: the command ran, and its outcome could not be written to
	// the log.
	LogErr error
	// Gone tells whether the list read afterwards no longer has it,
	// when GoneKnown: that, and not what tmutil answered, is what
	// became of it. Unchecked says why it is not known.
	Gone, GoneKnown bool
	Unchecked       error
	// Output is what tmutil printed.
	Output Output
}

// SnapOutcome is everything a removal did, and the free space of each
// volume a snapshot was removed from, measured before and after.
type SnapOutcome struct {
	Results []SnapResult
	Free    []VolumeFree
}

// VolumeFree is the free space of one volume, before and after the
// commands, when Measured.
type VolumeFree struct {
	Volume        string
	Before, After int64
	Measured      bool
}

// Journal records state changes: safedelete.StateLog.
type Journal interface {
	Start(change safedelete.StateChange) (int, error)
	Done(seq int, change safedelete.StateChange, failure error) error
}

// snapshotWork plans and runs the removal of snapshots, for the
// interface and the command line alike.
type snapshotWork struct {
	env    env.Env
	cfg    config.Config
	tools  Tools
	watch  Lookout
	remove Remover
	// loc is the time of the Mac, in which the date of a name is read.
	loc *time.Location
	// free measures the free space of a volume: a variable for tests.
	free func(mount string) (int64, error)
	// starting, when set, is told right before a command runs, once it
	// is logged.
	starting func(p SnapPlan)
}

// newSnapshotWork works on the real machine, or inside a sandbox on
// its fixture, never on both.
func newSnapshotWork(e env.Env, cfg config.Config) snapshotWork {
	w := snapshotWork{env: e, cfg: cfg, loc: e.Now().Location(), free: freeSpace}

	if e.Sandboxed {
		fx := sandboxOf(e)
		w.tools, w.watch, w.remove = fx, fx, simRemover{fx: fx}

		return w
	}

	w.tools, w.watch, w.remove = systemTools{}, systemTools{}, systemRemover{}

	return w
}

// freeSpace is what statfs says a user can write on a volume.
func freeSpace(mount string) (int64, error) {
	vol, err := VolumeOf(mount)

	return vol.Available, err
}

// Removable reports whether the page of a volume offers a snapshot for
// removal: Time Machine's, named exactly as Time Machine names it.
func Removable(s Snapshot) bool {
	return s.Kind == SnapshotTimeMachine && TimeMachineDate(s) != ""
}

// survey is one look at the system: every snapshot of every mounted
// APFS volume, what Time Machine is doing, what runs and what is
// mounted. What could not be read is an error, and makes every
// snapshot stay.
type survey struct {
	all      []Snapshot
	listErr  error
	running  bool
	backErr  error
	restorer string
	procErr  error
	mounts   []Mount
	mountErr error
}

// apfsType is the type statfs gives an APFS volume.
const apfsType = "apfs"

// The programs that may be restoring from Time Machine while they run:
// tmutil (tmutil restore), the Time Machine browser, which mounts the
// local snapshots it shows, and Migration Assistant. By the name of
// the program and by bundle identifier.
var (
	restorerNames   = []string{"tmutil", "Time Machine", "Migration Assistant"}
	restorerBundles = []string{"com.apple.backup.launcher", "com.apple.MigrateAssistant"}
)

// restorer returns the path of a running program that may be
// restoring from Time Machine, or "".
func restorer(procs []env.Proc) string {
	for _, p := range procs {
		if slices.Contains(restorerNames, filepath.Base(p.Path)) || slices.Contains(restorerBundles, p.BundleID) {
			return p.Path
		}
	}

	return ""
}

// backupRunning reads what 'tmutil status -X' printed: whether a
// backup runs. An answer without a Running that says so is not one.
func backupRunning(out []byte, err error) (bool, error) {
	if err != nil {
		return false, err
	}

	dict, err := plist.DecodeDict(out, statusLimits)
	if err != nil {
		return false, err
	}

	switch v := dict["Running"].(type) {
	case bool:
		return v, nil
	case int64:
		return v != 0, nil
	case uint64:
		return v != 0, nil
	default:
		return false, errStatus
	}
}

// errStatus: tmutil's status does not say whether a backup runs.
var errStatus = errors.New("the status of Time Machine does not say whether it is backing up")

// statusLimits bound the decoding of tmutil's status: a dictionary of
// a few values.
var statusLimits = plist.Limits{Size: toolOutputLimit, Depth: snapshotDepth, Nodes: toolOutputLimit / minValueBytes}

// Plan checks the snapshots chosen on the page of a volume, or named
// on the command line, against one look at the system. What stays has
// its reason.
func (w snapshotWork) Plan(ctx context.Context, chosen []Snapshot) []SnapPlan {
	sv := w.look(ctx)

	plans := make([]SnapPlan, 0, len(chosen))

	for _, s := range chosen {
		p := SnapPlan{Snapshot: s, Date: TimeMachineDate(s)}
		p.Refused = w.check(s, sv)

		if p.Refused == nil {
			p.Command = deleteCommand(p.Date)
		}

		plans = append(plans, p)
	}

	return plans
}

// checkInUse says why the snapshot of a date must stay for what may be
// using it: a backup, a restore, a mount, or what could not be told.
func checkInUse(date string, sv survey) error {
	switch {
	case sv.backErr != nil:
		return errBackupUnknown
	case sv.running:
		return errBackupRunning
	case sv.procErr != nil:
		return errProcsUnknown
	case sv.restorer != "":
		return fmt.Errorf("%w: %s", errRestoring, core.Visible(sv.restorer))
	}

	// What is mounted could not be read: then nothing could be listed
	// either, and checkWhose has refused already. Mounted (the Time Machine browser mounts the snapshots it shows,
	// as "<name>@<device>", under a folder named after the date): tmutil
	// would pull it from under whoever reads it.
	for _, m := range sv.mounts {
		if strings.Contains(m.From, date) || strings.Contains(m.On, date) {
			return fmt.Errorf("%w: %s", errMounted, core.Visible(m.On))
		}
	}

	return nil
}

// volumeExcluded reports whether the configuration keeps the snapshots
// of the volume mounted at mount: its own mount point is at or below an
// excluded path (for the startup disk, / or /System/Volumes/Data). An
// exclusion of something inside a volume does not keep its snapshots.
func volumeExcluded(cfg config.Config, mount string) bool {
	for _, ex := range cfg.Exclude {
		ex = filepath.Clean(ex)
		if mount == ex || ex == "/" || strings.HasPrefix(mount, ex+"/") {
			return true
		}
	}

	return false
}

// find returns the snapshot of the same name on the same volume.
func find(all []Snapshot, s Snapshot) (Snapshot, bool) {
	for _, other := range all {
		if other.Name == s.Name && other.Volume == s.Volume {
			return other, true
		}
	}

	return Snapshot{}, false
}

// Execute removes the planned snapshots that may go, one command each,
// in order. Before each command it looks once more, and runs it only
// when the plan comes out as it was confirmed. Every command is written
// to the journal before it runs and after; a command whose start
// cannot be written does not run, and nothing runs after it. Once
// started, a command is not interrupted by stopping the run (ctx):
// what comes after it does not run. Afterwards the list is read again.
// step, when given, is told before each plan is taken up.
func (w snapshotWork) Execute(
	ctx context.Context, plans []SnapPlan, journal Journal, step func(done int, p SnapPlan),
) SnapOutcome {
	var out SnapOutcome

	todo := acceptedSnaps(plans)
	if len(todo) == 0 {
		return out
	}

	before := make(map[string]VolumeFree)

	for _, p := range todo {
		v := p.Snapshot.Volume
		if _, ok := before[v]; ok {
			continue
		}

		n, err := w.free(v)
		before[v] = VolumeFree{Volume: v, Before: n, Measured: err == nil}
	}

	stopped := false

	for i, p := range todo {
		if step != nil {
			step(i, p)
		}

		res := SnapResult{Plan: p}

		switch {
		case stopped:
			res.Err = errLogStopped
		case ctx.Err() != nil:
			res.Err = errStopped
		default:
			res = w.removeOne(ctx, p, journal)
			stopped = res.LogErr != nil || errors.Is(res.Err, errSnapshotLog)
		}

		out.Results = append(out.Results, res)
	}

	w.afterwards(context.WithoutCancel(ctx), &out)

	for _, p := range todo {
		v, ok := before[p.Snapshot.Volume]
		if !ok {
			continue
		}

		delete(before, p.Snapshot.Volume)

		n, err := w.free(v.Volume)
		v.After, v.Measured = n, v.Measured && err == nil
		out.Free = append(out.Free, v)
	}

	return out
}

// check says why a snapshot must stay, after what a survey saw; nil
// when it may go.
func (w snapshotWork) check(s Snapshot, sv survey) error {
	err := w.checkWhose(s, sv)
	if err != nil {
		return err
	}

	return checkInUse(TimeMachineDate(s), sv)
}

// checkWhose says why a snapshot must stay for what it is: the rule is
// off, it is not Time Machine's, it is not listed as it was, or tmutil
// would take another one with it.
func (w snapshotWork) checkWhose(s Snapshot, sv survey) error {
	date := TimeMachineDate(s)

	switch {
	case !w.cfg.Enabled(RuleSnapshots):
		return errSnapshotRuleOff
	case w.cfg.Degraded():
		return errSnapshotConfig
	case !Removable(s) || !tmDate(date):
		return errNotTimeMachine
	case volumeExcluded(w.cfg, s.Volume):
		return errExcluded
	case sv.listErr != nil:
		return fmt.Errorf("%w: %w", errNotListed, sv.listErr)
	}

	found, ok := find(sv.all, s)

	switch {
	case !ok:
		return errSnapshotGone
	case !Removable(found) || TimeMachineDate(found) != date:
		return errNotTimeMachine
	case s.UUID != "" && found.UUID != s.UUID:
		return errSnapshotNew
	}

	return sameMoment(found, date, sv.all)
}

// sameMoment says why a snapshot must stay when another mounted volume
// lists a snapshot whose name holds its date, whatever its UUID: tmutil
// takes the date, and removes it on every mounted disk, so the other
// would go with the one chosen. A replica (asr) carries the very names
// and UUIDs of its source, and is another disk all the same.
func sameMoment(found Snapshot, date string, all []Snapshot) error {
	if other, ok := collision(found.Volume, date, all); ok {
		return fmt.Errorf("%w: %s", errSameDate, core.Visible(other.Volume))
	}

	return nil
}

// collision returns a snapshot of another volume than volume whose name
// holds date.
func collision(volume, date string, all []Snapshot) (Snapshot, bool) {
	for _, other := range all {
		if other.Volume != volume && strings.Contains(other.Name, date) {
			return other, true
		}
	}

	return Snapshot{}, false
}

// look takes a survey.
func (w snapshotWork) look(ctx context.Context) survey {
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()

	var sv survey

	sv.mounts, sv.mountErr = w.watch.Mounts()
	if sv.mountErr == nil {
		sv.all, sv.listErr = w.listAll(ctx, sv.mounts)
	} else {
		sv.listErr = sv.mountErr
	}

	sv.running, sv.backErr = backupRunning(w.watch.BackupStatus(ctx))

	// Without a list of what runs, a restore cannot be ruled out.
	sv.procErr = errProcsUnknown

	if w.env.Procs != nil {
		procs, err := w.env.Procs.Processes(ctx)
		sv.restorer, sv.procErr = restorer(procs), err
	}

	return sv
}

// listAll lists the snapshots of every mounted APFS volume. A volume
// that does not answer makes the whole list unknown.
func (w snapshotWork) listAll(ctx context.Context, mounts []Mount) ([]Snapshot, error) {
	var (
		all  []Snapshot
		seen = make(map[string]bool)
	)

	for _, m := range mounts {
		// A mounted snapshot is not a volume of its own.
		if m.Type != apfsType || strings.Contains(m.From, "@") || seen[m.On] {
			continue
		}

		seen[m.On] = true

		out, err := w.tools.Snapshots(ctx, m.On)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", core.Visible(m.On), err)
		}

		list, err := parseSnapshots(out, m.On, w.loc)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", core.Visible(m.On), err)
		}

		all = append(all, list...)
	}

	return all, nil
}

// removeOne looks again, then runs the command of one plan.
func (w snapshotWork) removeOne(ctx context.Context, p SnapPlan, journal Journal) SnapResult {
	res := SnapResult{Plan: p}

	err := w.check(p.Snapshot, w.look(ctx))

	switch {
	case err != nil:
		res.Err = err

		return res
	case !slices.Equal(p.Command, deleteCommand(p.Date)) || TimeMachineDate(p.Snapshot) != p.Date:
		res.Err = errNotAsPlanned

		return res
	}

	change := safedelete.StateChange{
		Module: ModuleID, Action: safedelete.ActionDeleteSnapshot, Target: p.Snapshot.Name,
		Path: p.Snapshot.Volume, Command: p.Command,
	}

	seq, err := journal.Start(change)
	if err != nil {
		res.Err = fmt.Errorf("%w: %w", errSnapshotLog, err)

		return res
	}

	res.Ran = true

	if w.starting != nil {
		w.starting(p)
	}

	// Started, the command is let finish, whatever stops the run: a
	// tmutil stopped half way has usually removed the snapshot already.
	// What became of it, the list read afterwards says.
	out, err := w.remove.DeleteSnapshot(context.WithoutCancel(ctx), p.Date)
	if err == nil && out.Exit != 0 {
		err = tmutilError(out)
	}

	res.Output, res.Err = out, err
	res.LogErr = journal.Done(seq, change, err)

	return res
}

// tmutilError words a failure of tmutil: what it said, on one line.
func tmutilError(out Output) error {
	said := strings.TrimSpace(out.Stderr)
	if said == "" {
		said = strings.TrimSpace(out.Stdout)
	}

	if said == "" {
		return fmt.Errorf("%w (exit status %d)", errTmutilFailed, out.Exit)
	}

	return fmt.Errorf("%w (exit status %d): %s", errTmutilFailed, out.Exit, core.OneLine(cut(said, maxSaid)))
}

// maxSaid is the most of what tmutil said that a failure repeats.
const maxSaid = 300

// afterwards reads the list again and says of every snapshot whose
// command ran whether it is still listed.
func (w snapshotWork) afterwards(ctx context.Context, out *SnapOutcome) {
	ran := false

	for _, r := range out.Results {
		ran = ran || r.Ran
	}

	if !ran {
		return
	}

	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()

	// Whether a snapshot is gone is a question about its own volume:
	// only that volume is asked. Another disk being attached or ejected
	// meanwhile does not hide a known outcome.
	mounts, mountErr := w.watch.Mounts()
	lists := make(map[string][]Snapshot)
	listErr := make(map[string]error)

	for i := range out.Results {
		r := &out.Results[i]
		vol := r.Plan.Snapshot.Volume

		switch {
		case !r.Ran:
			continue
		case mountErr != nil:
			r.Unchecked = errListUnread

			continue
		case !mountedAt(mounts, vol):
			// A disk pulled out lists nothing: that is not "gone".
			r.Unchecked = errVolumeGone

			continue
		}

		if _, asked := lists[vol]; !asked && listErr[vol] == nil {
			lists[vol], listErr[vol] = w.listVolume(ctx, vol)
		}

		if listErr[vol] != nil {
			r.Unchecked = errListUnread

			continue
		}

		_, listed := find(lists[vol], r.Plan.Snapshot)
		r.Gone, r.GoneKnown = !listed, true
	}
}

// listVolume lists the snapshots of one mounted volume.
func (w snapshotWork) listVolume(ctx context.Context, on string) ([]Snapshot, error) {
	out, err := w.tools.Snapshots(ctx, on)
	if err != nil {
		return nil, err
	}

	list, err := parseSnapshots(out, on, w.loc)
	if list == nil && err == nil {
		list = []Snapshot{}
	}

	return list, err
}

// mountedAt reports whether an APFS volume is mounted at on.
func mountedAt(mounts []Mount, on string) bool {
	for _, m := range mounts {
		if m.On == on && m.Type == apfsType && !strings.Contains(m.From, "@") {
			return true
		}
	}

	return false
}

// acceptedSnaps returns the plans that remove something.
func acceptedSnaps(plans []SnapPlan) []SnapPlan {
	var out []SnapPlan

	for _, p := range plans {
		if p.Refused == nil {
			out = append(out, p)
		}
	}

	return out
}

// destinationsLimits bound the decoding of what tmutil says of the
// destinations of Time Machine: a few dictionaries.
var destinationsLimits = plist.Limits{
	Size: toolOutputLimit, Depth: snapshotDepth, Nodes: toolOutputLimit / minValueBytes,
}

// noTimeMachineDisk reports whether macOS says that no Time Machine disk
// is set up: 'tmutil destinationinfo -X', which needs no permission,
// answers an empty dictionary, or one with no destination. Anything
// else, an answer that cannot be read included, is not that.
func (w snapshotWork) noTimeMachineDisk(ctx context.Context) bool {
	out, err := w.watch.Destinations(ctx)
	if err != nil {
		return false
	}

	dict, err := plist.DecodeDict(out, destinationsLimits)
	if err != nil {
		return false
	}

	if len(dict) == 0 {
		return true
	}

	dests, ok := dict["Destinations"].([]any)

	return ok && len(dests) == 0 && len(dict) == 1
}
