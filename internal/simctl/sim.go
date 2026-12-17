package simctl

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/safedelete"
)

// SimFile is the file in a sandbox root that says that Xcode is
// installed there, and whether its first launch is done. Without it
// Xcode is not installed in the sandbox.
const SimFile = "simctl.json"

// For returns the runner of an environment: the real tools on the real
// machine, and a simulated simctl everywhere else. A sandbox or a test
// never reaches the real CoreSimulator.
func For(e env.Env) Runner {
	if e.Sandboxed || e.Root != "/" {
		return SandboxSim(e)
	}

	return System{}
}

// SimState is what a Sim knows beyond its device set: the content of
// SimFile.
type SimState struct {
	// FirstLaunch says that Xcode's first launch is not done.
	FirstLaunch bool `json:"first_launch,omitempty"`
}

// Sim is a stand-in for simctl and the tools around it, over a device
// set on disk, as the real one is: it lists the devices of the folder,
// says where each keeps its data, and "simctl delete" deletes a
// device's folder, data and all, as the real one does, by the function
// DeletesWith gives it. Sandbox runs and tests work through it.
type Sim struct {
	mu        sync.Mutex
	set, home string
	state     SimState
	missing   bool
	seen      map[string]Device
	forgotten map[string]bool
	fail      map[string]Output
	calls     [][]string
	beforeRun func(argv []string)
	remove    func(path string) error
}

// NewSim returns a simulated simctl over the device set in the folder
// set, of an account whose home is home.
func NewSim(set, home string, state SimState) *Sim {
	return &Sim{set: set, home: home, state: state, seen: make(map[string]Device),
		forgotten: make(map[string]bool), fail: make(map[string]Output)}
}

// DeletesWith gives the Sim the function its "simctl delete" removes a
// device's folder with, as the real one does. Only the engine removes
// files in broom's own code, so the tests hand it os.RemoveAll; without
// it, a "simctl delete" of a device whose folder is still on disk
// fails, and says so, rather than leave the data and answer that it
// went.
func (s *Sim) DeletesWith(remove func(path string) error) *Sim {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.remove = remove

	return s
}

// Missing returns a Sim of a Mac without Xcode.
func Missing() *Sim { return &Sim{missing: true} }

// devicesPath is the default device set below a home folder.
//
//nolint:gochecknoglobals // a fixed path
var devicesPath = []string{"Library", dirDeveloper, "CoreSimulator", "Devices"}

// DevicesDir is the default device set of an account whose home is
// home.
func DevicesDir(home string) string {
	return filepath.Join(append([]string{home}, devicesPath...)...)
}

// SandboxSim builds the simulated simctl of a sandbox over the device
// set of its home, and replays what the sandbox's removal log says it
// forgot.
func SandboxSim(e env.Env) *Sim {
	data, err := os.ReadFile(filepath.Join(e.Root, SimFile))
	if err != nil {
		return Missing()
	}

	var state SimState

	if json.Unmarshal(data, &state) != nil {
		return Missing()
	}

	sim := NewSim(DevicesDir(e.Home), e.Home, state)
	sim.replay(safedelete.LogPath(e))

	return sim
}

// Installed reports whether the simulated Mac has Xcode.
func (s *Sim) Installed() bool { return !s.missing }

// Calls returns the commands run so far.
func (s *Sim) Calls() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.calls)
}

// Fail makes every later command whose words start with prefix answer
// with out: Fail("xcrun simctl delete", ...).
func (s *Sim) Fail(prefix string, out Output) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.fail[prefix] = out
}

// BeforeRun sets a function called with every command before it runs.
func (s *Sim) BeforeRun(fn func(argv []string)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.beforeRun = fn
}

// Run answers one command.
func (s *Sim) Run(_ context.Context, argv []string) (Output, error) {
	s.mu.Lock()
	before := s.beforeRun
	s.mu.Unlock()

	if before != nil {
		before(argv)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.missing {
		return Output{}, ErrNotInstalled
	}

	if !Allowed(argv) {
		return Output{}, ErrNotAllowed
	}

	s.calls = append(s.calls, slices.Clone(argv))

	line := strings.Join(argv, " ")
	for prefix, out := range s.fail {
		if strings.HasPrefix(line, prefix) {
			return out, nil
		}
	}

	switch {
	case slices.Equal(argv, argvFirstLaunch):
		if s.state.FirstLaunch {
			return Output{Exit: 1}, nil
		}

		return Output{}, nil
	case slices.Equal(argv, argvAccount):
		return Output{Stdout: "user:********:501:20::0:0:User:" + s.home + ":/bin/zsh\n"}, nil
	case slices.Equal(argv, argvProcesses):
		return Output{Stdout: s.processes()}, nil
	case slices.Equal(argv, argvDevices):
		return Output{Stdout: s.list()}, nil
	default:
		return s.delete(argv[3]), nil
	}
}

// devices are the devices of the set CoreSimulator knows: every device
// it found on disk since it started, folder there or not (the real
// service keeps a device whose folder went away, and lists it as
// before), and not forgotten.
func (s *Sim) devices() []Device {
	now, _ := ReadSet(s.set)
	for _, d := range now {
		s.seen[d.UDID] = d
	}

	out := make([]Device, 0, len(s.seen))

	for udid, d := range s.seen {
		if !s.forgotten[udid] {
			out = append(out, d)
		}
	}

	slices.SortFunc(out, func(a, b Device) int { return strings.Compare(a.UDID, b.UDID) })

	return out
}

func (s *Sim) list() string {
	type device struct {
		UDID     string `json:"udid"`
		DataPath string `json:"dataPath"` //nolint:tagliatelle // simctl's name
		State    string `json:"state"`
		Name     string `json:"name"`
	}

	out := map[string]map[string][]device{"devices": {}}

	for _, d := range s.devices() {
		state := "Shutdown"
		if d.State != StateShutdown {
			state = "Booted"
		}

		out["devices"][d.Runtime] = append(out["devices"][d.Runtime], device{
			UDID: d.UDID, DataPath: filepath.Join(s.set, d.UDID, "data"), State: state, Name: d.Name,
		})
	}

	data, err := json.Marshal(out)
	if err != nil {
		return ""
	}

	return string(data)
}

func (s *Sim) processes() string {
	var b strings.Builder

	b.WriteString("/sbin/launchd\n")

	for _, d := range s.devices() {
		if d.State == StateBooted {
			fmt.Fprintf(&b, "launchd_sim %s\n", filepath.Join(s.set, d.UDID, "data", "var", "run",
				"launchd_bootstrap.plist"))
		}
	}

	return b.String()
}

// delete answers "simctl delete" as the real one does: the device's
// folder goes, data and all, and CoreSimulator forgets it.
func (s *Sim) delete(udid string) Output {
	known := slices.ContainsFunc(s.devices(), func(d Device) bool { return d.UDID == udid })
	if !known {
		return Output{Exit: 148, Stderr: "Invalid device: " + udid + "\n"} //nolint:mnd // what simctl exits with
	}

	folder := filepath.Join(s.set, udid)

	_, err := os.Lstat(folder)

	switch {
	case err == nil && s.remove == nil:
		return Output{Exit: 1, Stderr: "the stand-in of simctl removes no files, and " + folder + " is still there\n"}
	case err == nil:
		err = s.remove(folder)
		if err != nil {
			return Output{Exit: 1, Stderr: err.Error()}
		}
	}

	s.forgotten[udid] = true

	return Output{}
}

// replay marks what the removal log says simctl forgot.
func (s *Sim) replay(logPath string) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return
	}

	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, len(data)+1)

	for lines.Scan() {
		var rec safedelete.LogRecord

		if json.Unmarshal(lines.Bytes(), &rec) != nil || rec.Event != safedelete.EventStateDone ||
			rec.Result != safedelete.StateApplied || !Allowed(rec.Command) || len(rec.Command) != 4 ||
			rec.Command[2] != verbDelete {
			continue
		}

		s.forgotten[rec.Command[3]] = true
	}
}
