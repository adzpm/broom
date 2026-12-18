package junk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/fsscan"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/simctl"
)

// simctlFor gives the simctl of an environment; tests replace it.
var simctlFor = simctl.For //nolint:gochecknoglobals // the seam tests replace

// The simulator rules.
const (
	ruleSimUnavailable = "simulator-unavailable"
	ruleSimDevices     = "simulator-devices"
	ruleSimRuntimes    = "simulator-runtimes"
)

// devicesDir is the folder of the default device set, below home.
const devicesDir = "Library/Developer/CoreSimulator/Devices"

// udidPattern matches the folder of one device and nothing else of the
// device set: device_set.plist stays where it is.
const udidPattern = "????????-????-????-????-????????????"

// runtimePath names a runtime image for broom.
const runtimePath = "simctl:runtime/"

// Words of the badges.
const (
	staysBooted = "booted"
	staysDevice = "stays"
)

const (
	deviceLoss = "Data of an app you develop may be kept in a device, and nothing makes it again. " +
		"broom undo puts the device back; Xcode lists it again after a restart of the Mac."
	deviceForget = "A device goes to the Trash, and then simctl forgets it, so that Xcode no longer lists it."
)

func (b *builder) simulators() {
	runner := simctlFor(b.env)

	forget := &core.Command{
		Action: "simctl delete",
		Argv:   func(f core.Finding) [][]string { return [][]string{simctl.ForgetArgv(filepath.Base(f.Path))} },
		Check:  func(ctx context.Context, f core.Finding) error { return dataGone(ctx, runner, f) },
		Run:    simctl.New(runner).Forget,
	}
	shutdown := func(ctx context.Context, f core.Finding) error { return stillShutdown(ctx, runner, f) }
	root := []core.Root{{Path: b.env.HomePath(filepath.FromSlash(devicesDir)), Entries: []string{udidPattern}}}

	for _, s := range []spec{
		caution(ruleSimUnavailable, "Unavailable simulators", catDev,
			"Simulator devices whose runtime is gone: they cannot boot. "+deviceForget, deviceLoss),
		caution(ruleSimDevices, "Simulator devices", catDev,
			"Simulator devices, with what apps keep in them. "+deviceForget, deviceLoss),
	} {
		s.Disposal = core.DisposalTrash
		s.Roots = root
		s.Guard = shutdown
		s.Then = forget
		s.SimulatorDevices = true
		s.Separately = true
		b.add(s)
	}

	b.add(listedOnly(caution(ruleSimRuntimes, "Simulator runtimes", catDev,
		"Runtimes of the simulators, several gigabytes each. broom lists them with the devices that use "+
			"them, and does not remove them.",
		"simctl runtime delete shuts down the simulators that use a runtime, and Xcode downloads it again "+
			"when it is needed (Settings, Components). A runtime does not go to the Trash.")))
}

// Why a device stays after all, or simctl is not told to forget it.
var (
	errDeviceBooted   = errors.New("the device is not shut down now")
	errDeviceUnknown  = errors.New("the device is no longer in the device set on disk")
	errDeviceRunning  = errors.New("a simulator runs off this device now")
	errDeviceNotKnown = errors.New("simctl does not list this device, so it was not told to forget it")
	errDataElsewhere  = errors.New("simctl keeps this device's data elsewhere, so it was not told to forget it")
	errDataThere      = errors.New("the device's data is still in place, so simctl was not told to forget it")
)

// stillShutdown looks once more, right before a device's folder moves,
// that the device is shut down, by means that start nothing: its
// device.plist says so, and no simulator runs off its data. When either
// cannot be known, the device stays.
func stillShutdown(ctx context.Context, runner simctl.Runner, f core.Finding) error {
	d, ok := simctl.ReadDevice(f.Path)

	switch {
	case !ok:
		return errDeviceUnknown
	case !d.Shutdown():
		return errDeviceBooted
	}

	running, err := simctl.New(runner).Running(ctx, f.Path)

	switch {
	case err != nil:
		return err
	case running:
		return errDeviceRunning
	}

	return nil
}

// dataGone is the last look before "simctl delete", after the device's
// folder went to the Trash and that was logged: simctl may be asked,
// and the data simctl means by this UDID is exactly the folder that
// moved, and is gone. simctl deletes what it finds there: told to
// forget a device whose data is elsewhere, it would delete that data
// for good.
func dataGone(ctx context.Context, runner simctl.Runner, f core.Finding) error {
	client := simctl.New(runner)

	err := client.Ready(ctx)
	if err != nil {
		return err
	}

	listed, err := client.Devices(ctx)
	if err != nil {
		return err
	}

	udid := filepath.Base(f.Path)

	i := slices.IndexFunc(listed, func(d simctl.Listed) bool { return d.UDID == udid })

	switch {
	case i < 0:
		return errDeviceNotKnown
	case listed[i].DataPath != filepath.Join(f.Path, "data"):
		return errDataElsewhere
	}

	if _, err := os.Lstat(listed[i].DataPath); !errors.Is(err, os.ErrNotExist) {
		return errDataThere
	}

	return nil
}

// simRules are the rules of the simulators.
var simRules = []string{ruleSimUnavailable, ruleSimDevices, ruleSimRuntimes} //nolint:gochecknoglobals // fixed

// simulatorFindings lists the simulator devices and runtimes from disk:
// the device set of the account's home, and the runtime images. It runs
// no simctl and starts nothing. Nothing is listed without Xcode; one
// line says why when HOME is not the account's home folder, where
// CoreSimulator keeps the device set.
func simulatorFindings(
	ctx context.Context, e env.Env, enabled func(string) bool, excluded func(string) bool, links *fsscan.Links,
) []core.Finding {
	runner := simctlFor(e)
	if !slices.ContainsFunc(simRules, enabled) || !runner.Installed() {
		return nil
	}

	if f, ok := notThisHome(ctx, e, runner); ok {
		return []core.Finding{f}
	}

	set := e.HomePath(filepath.FromSlash(devicesDir))
	devices, _ := simctl.ReadSet(set)
	paired, pairsKnown := simctl.ReadPairs(set)
	runtimes, known := simctl.ReadRuntimes(e.Root)

	installed := make(map[string]bool, len(runtimes))
	for _, r := range runtimes {
		installed[r.Runtime] = true
	}

	var out []core.Finding

	// What the engine would refuse of a device is known now, and the
	// device is listed as staying, with why and how to remove it by hand.
	judge := deviceJudge(ctx, e)

	for _, d := range devices {
		rule := ruleSimDevices
		if known && !installed[d.Runtime] {
			rule = ruleSimUnavailable
		}

		if f, ok := deviceFinding(ctx, e, d, rule, enabled, excluded, links); ok {
			// What simctl drops with the device, which undo does not
			// bring back, is said in the confirmation.
			switch {
			case !pairsKnown && d.MayPair():
				f.Along = core.AlongMaybePair
			case paired[d.UDID]:
				f.Along = core.AlongPair
			}

			out = append(out, judge(f))
		}
	}

	if enabled(ruleSimRuntimes) {
		out = append(out, runtimeFindings(ctx, devices, runtimes, links)...)
	}

	return out
}

// notThisHome is the line that says why no simulator is listed when
// HOME is not the account's home folder: CoreSimulator keeps the
// device set in the account's, whatever HOME says, and a device of
// another folder is not one simctl means.
func notThisHome(ctx context.Context, e env.Env, runner simctl.Runner) (core.Finding, bool) {
	if e.Sandboxed || e.Root != "/" {
		return core.Finding{}, false // a sandbox keeps its stand-ins
	}

	home, err := simctl.New(runner).AccountHome(ctx)
	if err == nil && home == e.Home {
		return core.Finding{}, false
	}

	f := core.Finding{
		Module: ModuleID, RuleID: ruleSimDevices, Path: "simctl:device-set", Name: "Simulators are not listed",
		Risk: core.RiskCaution, Disposal: core.DisposalTrash, Stays: staysNotAsked,
		Note: "HOME is " + core.OneLine(e.Home) + ", and the home folder of this account is " + core.OneLine(home) +
			". CoreSimulator keeps the simulators of the account there, so broom does not list them.",
	}

	if err != nil {
		f.Note = "broom could not read the home folder of this account, where CoreSimulator keeps the " +
			"simulators, so it does not list them."
	}

	return f, true
}

// deviceFinding is the finding of one device of the device set,
// measured in its folder.
func deviceFinding(
	ctx context.Context, e env.Env, d simctl.Device, rule string,
	enabled, excluded func(string) bool, links *fsscan.Links,
) (core.Finding, bool) {
	path := e.HomePath(filepath.FromSlash(devicesDir), d.UDID)

	// Only a real folder reached through real folders, as for every
	// other rule; a device kept anywhere else is not listed.
	if !enabled(rule) || excluded(path) || !realDir(e.Home, path) {
		return core.Finding{}, false
	}

	f := core.Finding{
		Module: ModuleID, RuleID: rule, Path: path, Name: d.Name + " · " + simctl.RuntimeName(d.Runtime),
		Risk: core.RiskCaution, Disposal: core.DisposalTrash,
	}

	stamp, err := safedelete.Stamp(path)
	if err != nil {
		return core.Finding{}, false
	}

	usage, err := fsscan.Measure(ctx, path, links)
	if err != nil {
		return core.Finding{}, false
	}

	f.Stamp, f.Size, f.Files, f.Access = stamp, usage.Bytes, usage.Entries, usage.Access()

	// An unknown date says nothing; it is not "never".
	if !d.LastBooted.IsZero() {
		f.Note = "Last booted " + d.LastBooted.UTC().Format("2006-01-02") + "."
	}

	switch d.State {
	case simctl.StateShutdown:
	case simctl.StateUnknown:
		f.Stays = stayListed
		f.Note = strings.TrimSpace("Its device.plist does not say whether it runs, so broom leaves it alone. " +
			f.Note)
	default:
		f.Stays = staysBooted
		f.Note = strings.TrimSpace("It is not shut down: broom leaves it alone. " + f.Note)
	}

	return f, true
}

// deviceJudge returns what asks the engine, without acting, whether it
// would move a device: one that holds something the engine protects,
// past the exceptions it makes for a device's own stores, is listed as
// staying, with the reason and the command that removes it by hand.
func deviceJudge(ctx context.Context, e env.Env) func(core.Finding) core.Finding {
	engine := safedelete.New(e)

	rules := make(map[string]core.Rule)
	for _, s := range specs(e) {
		rules[s.ID] = s.Rule
	}

	return func(f core.Finding) core.Finding {
		if f.Stays != "" || f.Access == core.AccessNone {
			return f
		}

		err := engine.PlanWith(ctx, []safedelete.Item{{Rule: rules[f.RuleID], Finding: f}}, nil)[0].Err

		denied, ok := errors.AsType[*safedelete.DeniedError](err)
		if !ok {
			return f
		}

		f.Stays = staysDevice
		f.Note = "It holds " + strings.TrimPrefix(denied.Path, filepath.Base(f.Path)+"/") +
			", which broom does not move with the device. broom does not remove this. To remove it yourself: " +
			strings.Join(simctl.ForgetArgv(filepath.Base(f.Path)), " ")

		return f
	}
}

// runtimeFindings lists the runtimes, with the devices of the default
// set that use each and the command to remove it yourself. broom does
// not remove a runtime.
func runtimeFindings(
	ctx context.Context, devices []simctl.Device, runtimes []simctl.RuntimeImage, links *fsscan.Links,
) []core.Finding {
	users := make(map[string][]string)
	for _, d := range devices {
		users[d.Runtime] = append(users[d.Runtime], d.Name)
	}

	for _, names := range users {
		slices.Sort(names)
	}

	out := make([]core.Finding, 0, len(runtimes))

	for _, r := range runtimes {
		if r.InXcode {
			continue // part of Xcode: it says only that the runtime is installed
		}

		f := core.Finding{
			Module: ModuleID, RuleID: ruleSimRuntimes, Name: simctl.RuntimeName(r.Runtime), Size: r.Size, Files: 1,
			Risk: core.RiskCaution, Disposal: core.DisposalNone, Stays: stayListed,
		}

		if r.Build != "" {
			f.Name += " (" + r.Build + ")"
		}

		used := ""
		if names := users[r.Runtime]; len(names) > 0 {
			used = "Used by " + strings.Join(names, ", ") + ". "
		}

		if r.Folder {
			usage, err := fsscan.Measure(ctx, r.Path, links)
			if err != nil {
				continue
			}

			f.Path, f.Size, f.Files = r.Path, usage.Bytes, usage.Entries
			f.Note = used + "Installed in /Library, which only an administrator can change. To remove it yourself: " +
				"sudo rm -rf " + core.ShellWord(r.Path)
		} else {
			f.Path = runtimePath + r.ID
			f.Note = used + "To remove it yourself: xcrun simctl runtime delete " + r.ID +
				" (it shuts down the simulators that use it)."

			if used == "" {
				f.Note = "No device of the default set uses it; devices of other sets, such as Xcode Previews, " +
					"are not counted. " + f.Note
			}
		}

		out = append(out, f)
	}

	return out
}
