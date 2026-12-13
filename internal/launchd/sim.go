package launchd

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/plist"
	"github.com/adzpm/broom/internal/safedelete"
)

// SimFile is the file in a sandbox root that says what launchd "has
// loaded" there, next to processes.json.
const SimFile = "launchd.json"

// For returns the runner of an environment: the real system on the
// real machine, and a simulated launchd everywhere else. A sandbox or
// a test never reaches the real launchd: its agents are fixtures, and
// a command about them would act on whatever real service happens to
// have the same label.
func For(e env.Env) Runner {
	if e.Sandboxed || e.Root != "/" {
		return SandboxSim(e)
	}

	return System{}
}

// SimService is one service a Sim has loaded.
type SimService struct {
	// PID is the process of a running service, zero when it waits.
	PID int `json:"pid,omitempty"`
	// LastExit is the last exit status as launchctl prints it.
	LastExit string `json:"last_exit,omitempty"`
	// Path is the property list the service was loaded from. Without
	// one the simulated launchd, like the real one for a service that
	// comes from no file, prints no path.
	Path string `json:"path,omitempty"`
}

// Sim is a stand-in for launchd and the other tools of this package.
// It answers the same commands in the same words, and keeps what is
// loaded and what is disabled in memory. Sandbox runs and tests work
// through it.
type Sim struct {
	mu sync.Mutex

	uid  int
	root string // what paths are reported relative to; "" for none

	loaded     map[string]SimService // by service target
	disabled   map[string]bool       // by service target
	signatures map[string]Signature  // by path below the root
	userUUID   string
	fail       map[string]int // launchctl verb -> exit status to fail with
	calls      []Command
}

// NewSim returns a simulated launchd for the user uid with nothing
// loaded and nothing disabled.
func NewSim(uid int) *Sim {
	return &Sim{
		uid:        uid,
		loaded:     make(map[string]SimService),
		disabled:   make(map[string]bool),
		signatures: make(map[string]Signature),
		fail:       make(map[string]int),
	}
}

// simFixture is the content of SimFile.
type simFixture struct {
	UserUUID string                `json:"user_uuid"`
	GUI      map[string]SimService `json:"gui"`
	User     map[string]SimService `json:"user"`
	System   map[string]SimService `json:"system"`
	// Disabled lists labels disabled in the user's graphical session.
	Disabled   []string                `json:"disabled"`
	Signatures map[string]simSignature `json:"signatures"`
}

type simSignature struct {
	Identifier string `json:"identifier"`
	TeamID     string `json:"team_id"`
	Authority  string `json:"authority"`
	// Chain is the whole chain of certificates, for a signature whose
	// chain is not one Apple issues: a certificate somebody made alone
	// has a chain of one.
	Chain []string `json:"chain"`
	Adhoc bool     `json:"adhoc"`
}

// SandboxSim builds the simulated launchd of a sandbox. What is
// loaded there at first comes from SimFile in the sandbox root; what
// broom did since comes from the sandbox's own removal log, replayed:
// a sandbox remembers that an agent was disabled the way the real
// launchd would, and nothing but the log had to be written for it.
func SandboxSim(e env.Env) *Sim {
	sim := NewSim(e.UID)
	sim.root = e.Root

	gui := "gui/" + strconv.Itoa(e.UID)

	data, err := os.ReadFile(filepath.Join(e.Root, SimFile))
	if err == nil {
		var fixture simFixture

		if json.Unmarshal(data, &fixture) == nil {
			sim.userUUID = fixture.UserUUID

			// Paths in the file are those of the machine the sandbox
			// stands for; launchd reports where a file really is.
			place := func(svc SimService) SimService {
				if svc.Path != "" {
					svc.Path = filepath.Join(e.Root, svc.Path)
				}

				return svc
			}

			for label, svc := range fixture.GUI {
				sim.loaded[Target(gui, label)] = place(svc)
			}

			for label, svc := range fixture.User {
				sim.loaded[Target("user/"+strconv.Itoa(e.UID), label)] = place(svc)
			}

			for label, svc := range fixture.System {
				sim.loaded[Target(SystemDomain, label)] = place(svc)
			}

			for _, label := range fixture.Disabled {
				sim.disabled[Target(gui, label)] = true
			}

			for path, sig := range fixture.Signatures {
				sim.signatures[path] = Signature{
					Status: SignSigned, Identifier: sig.Identifier, TeamID: sig.TeamID,
					Authority: sig.Authority, Chain: sig.Chain, Adhoc: sig.Adhoc,
				}
			}
		}
	}

	sim.replay(safedelete.LogPath(e))

	return sim
}

// Load makes a service loaded in a domain.
func (s *Sim) Load(domain, label string, svc SimService) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.loaded[Target(domain, label)] = svc
}

// Disable marks a service as disabled in a domain.
func (s *Sim) Disable(domain, label string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.disabled[Target(domain, label)] = true
}

// Sign gives the program at path a signature.
func (s *Sim) Sign(path string, sig Signature) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sig.Status = SignSigned
	s.signatures[path] = sig
}

// SetUserUUID sets what dsmemberutil answers.
func (s *Sim) SetUserUUID(uuid string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.userUUID = uuid
}

// Fail makes every later launchctl command with the given verb
// ("bootout", "disable", "print") fail with the exit status. Zero
// lifts it.
func (s *Sim) Fail(verb string, exit int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if exit == 0 {
		delete(s.fail, verb)

		return
	}

	s.fail[verb] = exit
}

// IsLoaded reports whether a service target is loaded.
func (s *Sim) IsLoaded(target string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, ok := s.loaded[target]

	return ok
}

// IsDisabled reports whether a service target is disabled.
func (s *Sim) IsDisabled(target string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.disabled[target]
}

// Calls returns every command run so far, in order.
func (s *Sim) Calls() []Command {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.calls)
}

// Changes returns the commands run so far that change state: every
// launchctl command that is not a print.
func (s *Sim) Changes() []Command {
	var out []Command

	for _, call := range s.Calls() {
		if len(call) > 1 && call[0] == toolLaunchctl && !strings.HasPrefix(call[1], verbPrint) && call[1] != VerbList {
			out = append(out, call)
		}
	}

	return out
}

// List returns what 'launchctl list' prints here: the table of what is
// loaded in the session of the user.
func (s *Sim) List() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.list().Stdout
}

// Run answers one command the way the real tool would.
func (s *Sim) Run(ctx context.Context, argv []string) (Output, error) {
	if err := ctx.Err(); err != nil {
		return Output{}, err
	}

	if len(argv) == 0 {
		return Output{}, ErrNotAllowed
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.calls = append(s.calls, slices.Clone(argv))

	switch argv[0] {
	case toolLaunchctl:
		return s.launchctl(argv[1:]), nil
	case toolCodesign:
		return s.codesign(argv[1:]), nil
	case toolDsmemberutil:
		if s.userUUID == "" {
			return Output{Exit: 1, Stderr: "no uuid found"}, nil
		}

		return Output{Stdout: s.userUUID + "\n"}, nil
	case toolOpen:
		return Output{}, nil
	default:
		return Output{}, fmt.Errorf("%w: %s", ErrNotAllowed, argv[0])
	}
}

// replay applies the state changes a removal log says were made.
func (s *Sim) replay(logPath string) {
	data, err := os.ReadFile(logPath)
	if err != nil {
		return
	}

	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, len(data)+1)

	for lines.Scan() {
		var rec safedelete.LogRecord

		if json.Unmarshal(lines.Bytes(), &rec) != nil ||
			rec.Event != safedelete.EventStateDone || rec.Result != safedelete.StateApplied {
			continue
		}

		s.change(rec.Action, rec.Target, rec.Path)
	}
}

// change applies one successful state change.
func (s *Sim) change(action, target, path string) {
	switch action {
	case ActionDisable:
		s.disabled[target] = true
	case ActionEnable:
		delete(s.disabled, target)
	case ActionBootout:
		delete(s.loaded, target)
	case ActionBootstrap:
		s.loaded[target] = SimService{Path: path}
	}
}

// Exit statuses and words of the real launchctl.
const (
	exitUsage      = 64
	exitNoProcess  = 3
	exitIO         = 5
	msgBootout     = "Boot-out failed: 3: No such process"
	msgBootstrap   = "Bootstrap failed: 5: Input/output error"
	msgUsage       = "Unrecognized subcommand or wrong number of arguments"
	msgNotSigned   = "code object is not signed at all"
	msgNoSuchFile  = "No such file or directory"
	msgFailedTempl = "%s failed: %d"
)

func (s *Sim) launchctl(args []string) Output {
	const (
		oneArg  = 2 // verb and target
		twoArgs = 3 // verb, domain and path
	)

	usage := Output{Exit: exitUsage, Stderr: msgUsage}

	// 'launchctl list', without a target: what is loaded in the session
	// of the user, as a table. It only reads.
	if len(args) == 1 && args[0] == VerbList {
		return s.list()
	}

	if len(args) < oneArg {
		return usage
	}

	verb, target := args[0], args[1]

	if exit, failing := s.fail[verb]; failing {
		return Output{Exit: exit, Stderr: fmt.Sprintf(msgFailedTempl, verb, exit)}
	}

	if verb == ActionBootstrap {
		if len(args) != twoArgs {
			return usage
		}

		return s.bootstrap(target, args[2])
	}

	if len(args) != oneArg {
		return usage
	}

	switch verb {
	case verbPrint:
		return s.print(target)
	case verbPrintDisabled:
		return s.printDisabled(target)
	case ActionDisable, ActionEnable:
		s.change(verb, target, "")
	case ActionBootout:
		if _, ok := s.loaded[target]; !ok {
			return Output{Exit: exitNoProcess, Stderr: msgBootout}
		}

		s.change(verb, target, "")
	default:
		return usage
	}

	return Output{}
}

// VerbList is the launchctl command that lists what is loaded in the
// session of the user. broom itself does not run it through this
// package: the uninstaller asks the real launchctl on the real machine
// (internal/modules/uninstall/tools.go). In a sandbox it asks this
// simulation, so that it hears about an agent what the startup items
// hear, from the same file and the same replayed log.
const VerbList = "list"

// list answers 'launchctl list' the way the tool does: a table of
// process, last exit status and label, with a dash for a service that
// is loaded and does not run.
func (s *Sim) list() Output {
	var b strings.Builder

	b.WriteString("PID\tStatus\tLabel\n")

	domain := "gui/" + strconv.Itoa(s.uid) + "/"

	for _, target := range slices.Sorted(maps.Keys(s.loaded)) {
		label, mine := strings.CutPrefix(target, domain)
		if !mine {
			continue
		}

		svc := s.loaded[target]

		pid := "-"
		if svc.PID > 0 {
			pid = strconv.Itoa(svc.PID)
		}

		fmt.Fprintf(&b, "%s\t%s\t%s\n", pid, cmp.Or(svc.LastExit, "0"), label)
	}

	return Output{Stdout: b.String()}
}

// bootstrap loads the service a property list defines, unless it is
// disabled or loaded already.
func (s *Sim) bootstrap(domain, path string) Output {
	label, err := plistLabel(path)
	if err != nil {
		return Output{Exit: exitIO, Stderr: msgBootstrap}
	}

	target := Target(domain, label)

	if _, ok := s.loaded[target]; ok || s.disabled[target] {
		return Output{Exit: exitIO, Stderr: msgBootstrap}
	}

	s.change(ActionBootstrap, target, path)

	return Output{}
}

// jobLimits bound what reading the property list of a job may cost.
var jobLimits = plist.Limits{Size: 1 << 20, Depth: 32, Nodes: 10_000} //nolint:mnd // a megabyte, shallow, small

// plistLabel reads the Label of a launchd property list.
func plistLabel(path string) (string, error) {
	data, err := plist.ReadFollowing(path, jobLimits.Size)
	if err != nil {
		return "", err
	}

	doc, err := plist.DecodeDict(data, jobLimits)
	if err != nil {
		return "", err
	}

	label, _ := doc["Label"].(string)
	if label == "" {
		return "", ErrBadLabel
	}

	return label, nil
}

// print describes a loaded service in the form of launchctl print.
func (s *Sim) print(target string) Output {
	svc, ok := s.loaded[target]
	if !ok {
		domain, label, found := strings.CutLast(target, "/")
		if !found {
			domain, label = target, ""
		}

		return Output{
			Exit:   exitNoService,
			Stderr: fmt.Sprintf("Bad request.\nCould not find service %q in domain for %s\n", label, domain),
		}
	}

	var b strings.Builder

	fmt.Fprintf(&b, "%s = {\n\tactive count = 1\n", target)

	if svc.Path != "" {
		fmt.Fprintf(&b, "\tpath = %s\n", svc.Path)
	}

	state := "not running"
	if svc.PID > 0 {
		state = "running"
	}

	fmt.Fprintf(&b, "\ttype = LaunchAgent\n\tstate = %s\n\n", state)

	if svc.PID > 0 {
		fmt.Fprintf(&b, "\tpid = %d\n", svc.PID)
	}

	lastExit := svc.LastExit
	if lastExit == "" {
		lastExit = "(never exited)"
	}

	// An endpoint has a state of its own, one level deeper, as in the
	// real output: it is not the state of the service.
	fmt.Fprintf(&b, "\tlast exit code = %s\n\n\tendpoints = {\n\t\t\"x\" = {\n", lastExit)
	b.WriteString("\t\t\tstate = active\n\t\t}\n\t}\n}\n")

	return Output{Stdout: b.String()}
}

// printDisabled lists the disabled services of a domain in the form
// of launchctl print-disabled.
func (s *Sim) printDisabled(domain string) Output {
	var b strings.Builder

	b.WriteString("\n\tdisabled services = {\n")

	for _, target := range slices.Sorted(maps.Keys(s.disabled)) {
		if label, ok := strings.CutPrefix(target, domain+"/"); ok {
			fmt.Fprintf(&b, "\t\t%q => disabled\n", label)
		}
	}

	b.WriteString("\t}\n")

	return Output{Stdout: b.String()}
}

// codesign answers codesign -dv --verbose=2 <path>.
func (s *Sim) codesign(args []string) Output {
	if len(args) == 0 {
		return Output{Exit: 1, Stderr: msgUsage}
	}

	path := args[len(args)-1]

	logical := path
	if s.root != "" && s.root != "/" {
		if rest, ok := strings.CutPrefix(path, s.root); ok {
			logical = rest
		}
	}

	sig, ok := s.signatures[logical]
	if !ok {
		if _, err := os.Stat(path); err != nil {
			return Output{Exit: 1, Stderr: path + ": " + msgNoSuchFile}
		}

		return Output{Exit: 1, Stderr: path + ": " + msgNotSigned}
	}

	var b strings.Builder

	fmt.Fprintf(&b, "Executable=%s\nIdentifier=%s\nFormat=Mach-O thin (arm64)\n", path, sig.Identifier)

	if sig.Adhoc {
		b.WriteString("Signature=adhoc\n")
	} else {
		b.WriteString("Signature size=9041\n")

		for _, authority := range chainOf(sig) {
			fmt.Fprintf(&b, "Authority=%s\n", authority)
		}
	}

	team := sig.TeamID
	if team == "" {
		team = "not set"
	}

	fmt.Fprintf(&b, "TeamIdentifier=%s\n", team)

	return Output{Stderr: b.String()}
}

// chainOf is the chain of certificates codesign prints for a
// signature: the one given, or the one Apple issues for a signer of
// that kind.
func chainOf(sig Signature) []string {
	if len(sig.Chain) > 0 {
		return sig.Chain
	}

	authority := "Apple Worldwide Developer Relations Certification Authority"

	switch {
	case strings.HasPrefix(sig.Authority, "Developer ID "):
		authority = "Developer ID Certification Authority"
	case sig.Authority == appleSoftware || sig.Authority == appleSoftwareOS:
		authority = appleCodeCA
	}

	return []string{sig.Authority, authority, appleRoot}
}
