package launchd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/safedelete"
)

// printRunning is what launchctl print says about a running service
// on macOS 27, shortened. The endpoint below has a state and a
// nested path of its own, which are not the service's.
const printRunning = `gui/501/com.example.agent = {
	active count = 1
	path = /Users/someone/Library/LaunchAgents/com.example.agent.plist
	type = LaunchAgent
	state = running

	program = /Applications/Example.app/Contents/MacOS/agent
	arguments = {
		/Applications/Example.app/Contents/MacOS/agent
	}

	domain = gui/501 [100021]
	asid = 100021
	minimum runtime = 10
	exit timeout = 5
	runs = 3
	pid = 38194
	immediate reason = speculative
	forks = 0
	execs = 1
	last exit code = 0

	endpoints = {
		"com.example.agent" = {
			port = 0x1e23b
			active = 1
			managed = 1
			reset = 0
			hide = 0
			watching = 0
			state = active
		}
	}

	spawn type = background (4)
}
`

const printWaiting = `system/com.example.daemon = {
	active count = 0
	path = /Library/LaunchDaemons/com.example.daemon.plist
	type = LaunchDaemon
	state = not running

	program = /Library/PrivilegedHelperTools/com.example.daemon
	last exit code = (never exited)
}
`

// journal records what it is told, and can refuse.
type journal struct {
	events   []string
	failOn   string // "start" or "done"
	failures []error
}

var errJournal = errors.New("the log is full")

func (j *journal) Start(c safedelete.StateChange) (int, error) {
	if j.failOn == "start" {
		return 0, errJournal
	}

	j.events = append(j.events, "start "+Command(c.Command).String())

	return len(j.events), nil
}

func (j *journal) Done(_ int, c safedelete.StateChange, failure error) error {
	if j.failOn == "done" {
		return errJournal
	}

	j.events = append(j.events, "done "+Command(c.Command).String())
	j.failures = append(j.failures, failure)

	return nil
}

func TestStateIsReadFromPrint(t *testing.T) {
	st := parseState(printRunning)
	assert.True(t, st.Running)
	assert.Equal(t, 38194, st.PID)
	assert.Equal(t, "0", st.LastExit)

	st = parseState(printWaiting)
	assert.False(t, st.Running)
	assert.Zero(t, st.PID)
	assert.Equal(t, "(never exited)", st.LastExit)

	// A form this package has never seen says nothing, and breaks nothing.
	assert.Equal(t, State{}, parseState("something else entirely\n"))
}

func TestStateOfAService(t *testing.T) {
	sim := NewSim(501)
	sim.Load("gui/501", "com.example.agent", SimService{PID: 77})
	sim.Load("gui/501", "com.example.idle", SimService{LastExit: "78"})

	client := New(sim, 501)

	st := client.State(t.Context(), "gui/501/com.example.agent")
	assert.Equal(t, State{Known: true, Loaded: true, Running: true, PID: 77, LastExit: "(never exited)"}, st)

	st = client.State(t.Context(), "gui/501/com.example.idle")
	assert.Equal(t, State{Known: true, Loaded: true, LastExit: "78"}, st)

	st = client.State(t.Context(), "gui/501/com.example.absent")
	assert.Equal(t, State{Known: true}, st, "exit status 113 means not loaded")

	// Any other failure means launchd could not be asked: unknown, not "not loaded".
	sim.Fail("print", 1)
	assert.Equal(t, State{}, client.State(t.Context(), "gui/501/com.example.agent"))
}

func TestDisabledServices(t *testing.T) {
	// macOS 27, and the older form with true and false.
	current := "\n\tdisabled services = {\n\t\t\"com.example.off\" => disabled\n\t\t\"com.example.on\" => enabled\n\t}\n"
	older := "\tdisabled services = {\n\t\t\"com.example.off\" => true\n\t\t\"com.example.on\" => false\n\t}\n"

	for _, out := range []string{current, older} {
		assert.Equal(t, map[string]bool{"com.example.off": true}, parseDisabled(out))
	}

	sim := NewSim(501)
	sim.Disable("gui/501", "com.example.off")
	sim.Disable("system", "com.example.daemon")

	client := New(sim, 501)

	off, err := client.Disabled(t.Context(), client.GUIDomain())
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"com.example.off": true}, off)

	sim.Fail("print-disabled", 1)

	_, err = client.Disabled(t.Context(), client.GUIDomain())
	require.Error(t, err)
}

func TestSignatures(t *testing.T) {
	developer := Output{Stderr: `Executable=/Applications/Docker.app/Contents/MacOS/Docker
Identifier=com.docker.docker
Format=app bundle with Mach-O thin (arm64)
Signature size=9041
Authority=Developer ID Application: Docker Inc (9BNSXJN65R)
Authority=Developer ID Certification Authority
Authority=Apple Root CA
TeamIdentifier=9BNSXJN65R
`}

	sig := parseSignature(developer)
	assert.Equal(t, SignSigned, sig.Status)
	assert.Equal(t, "com.docker.docker", sig.Identifier)
	assert.Equal(t, "9BNSXJN65R", sig.TeamID)
	assert.Equal(t, "Docker Inc", sig.Developer())
	assert.False(t, sig.Apple())

	apple := parseSignature(Output{Stderr: "Identifier=com.apple.ls\nAuthority=Software Signing\n" +
		"Authority=Apple Code Signing Certification Authority\nAuthority=Apple Root CA\nTeamIdentifier=not set\n"})
	assert.True(t, apple.Apple())
	assert.Empty(t, apple.TeamID)
	assert.Equal(t, "Apple", apple.Developer())

	adhoc := parseSignature(Output{Stderr: "Identifier=tool\nSignature=adhoc\nTeamIdentifier=not set\n"})
	assert.True(t, adhoc.Adhoc)
	assert.Empty(t, adhoc.Developer())

	unsigned := parseSignature(Output{Exit: 1, Stderr: "/etc/hosts: code object is not signed at all\n"})
	assert.Equal(t, SignUnsigned, unsigned.Status)

	missing := parseSignature(Output{Exit: 1, Stderr: "/nonexistent: No such file or directory\n"})
	assert.Equal(t, SignMissing, missing.Status)

	assert.Equal(t, SignUnknown, parseSignature(Output{Exit: 1, Stderr: "something new"}).Status)
}

func TestCommandsReadLikeAShellLine(t *testing.T) {
	assert.Equal(t, "launchctl bootout gui/501/com.example.agent",
		Command{"launchctl", "bootout", "gui/501/com.example.agent"}.String())

	assert.Equal(t, `launchctl bootstrap gui/501 '/Users/x/Library/LaunchAgents/my agent.plist'`,
		Command{"launchctl", "bootstrap", "gui/501", "/Users/x/Library/LaunchAgents/my agent.plist"}.String())

	assert.Equal(t, `echo 'it'\''s' ''`, Command{"echo", "it's", ""}.String())
}

func TestLabelsThatCannotBeTargets(t *testing.T) {
	for _, label := range []string{"com.example.agent", "AmneziaVPN-service", "a_b.c-d"} {
		assert.True(t, ValidLabel(label), label)
	}

	for _, label := range []string{"", "a/b", "../x", "a b", "a\tb", "a\x1b[2Jb", "a\nb"} {
		assert.False(t, ValidLabel(label), "%q", label)
	}

	client := New(NewSim(501), 501)

	_, err := client.DisableSteps("system/com.apple.x", "/p", true)
	require.ErrorIs(t, err, ErrBadLabel)

	_, err = client.EnableSteps("", "/p", false)
	require.ErrorIs(t, err, ErrBadLabel)

	_, err = client.UnloadSteps("a b", "/p")
	require.ErrorIs(t, err, ErrBadLabel)
}

func commands(steps []Step) []string {
	out := make([]string, 0, len(steps))
	for _, s := range steps {
		out = append(out, s.Command.String())
	}

	return out
}

func TestTheStepsOfEachAction(t *testing.T) {
	client := New(NewSim(501), 501)
	plist := "/Users/x/Library/LaunchAgents/com.example.agent.plist"

	steps, err := client.DisableSteps("com.example.agent", plist, true)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"launchctl disable gui/501/com.example.agent",
		"launchctl bootout gui/501/com.example.agent",
	}, commands(steps), "disable first: a failed bootout must not let the agent come back")

	steps, err = client.DisableSteps("com.example.agent", plist, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"launchctl disable gui/501/com.example.agent"}, commands(steps),
		"nothing to unload")

	steps, err = client.EnableSteps("com.example.agent", plist, false)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"launchctl enable gui/501/com.example.agent",
		"launchctl bootstrap gui/501 " + plist,
	}, commands(steps))

	steps, err = client.EnableSteps("com.example.agent", plist, true)
	require.NoError(t, err)
	assert.Equal(t, []string{"launchctl enable gui/501/com.example.agent"}, commands(steps))

	steps, err = client.UnloadSteps("com.example.agent", plist)
	require.NoError(t, err)
	assert.Equal(t, []string{"launchctl bootout gui/501/com.example.agent"}, commands(steps))

	for _, s := range steps {
		assert.Equal(t, "gui/501/com.example.agent", s.Target)
		assert.Equal(t, plist, s.Path)
	}
}

func TestApplyLogsEveryStepBeforeAndAfter(t *testing.T) {
	sim := NewSim(501)
	sim.Load("gui/501", "com.example.agent", SimService{PID: 1})

	client := New(sim, 501)
	log := &journal{}

	steps, err := client.DisableSteps("com.example.agent", "/p.plist", true)
	require.NoError(t, err)

	results := client.Apply(t.Context(), "startup", steps, log)
	require.Len(t, results, 2)

	for _, r := range results {
		require.NoError(t, r.Err)
		assert.True(t, r.Ran)
	}

	assert.Equal(t, []string{
		"start launchctl disable gui/501/com.example.agent",
		"done launchctl disable gui/501/com.example.agent",
		"start launchctl bootout gui/501/com.example.agent",
		"done launchctl bootout gui/501/com.example.agent",
	}, log.events)

	assert.True(t, sim.IsDisabled("gui/501/com.example.agent"))
	assert.False(t, sim.IsLoaded("gui/501/com.example.agent"))
	assert.Equal(t, []Command{
		{"launchctl", "disable", "gui/501/com.example.agent"},
		{"launchctl", "bootout", "gui/501/com.example.agent"},
	}, sim.Changes(), "exactly the commands of the steps ran")
}

func TestApplyStopsAtTheFirstFailure(t *testing.T) {
	sim := NewSim(501)
	sim.Load("gui/501", "com.example.agent", SimService{})
	sim.Fail("disable", 5)

	client := New(sim, 501)
	log := &journal{}

	steps, err := client.DisableSteps("com.example.agent", "/p.plist", true)
	require.NoError(t, err)

	results := client.Apply(t.Context(), "startup", steps, log)
	require.Len(t, results, 2)

	exit, ok := errors.AsType[*ExitError](results[0].Err)
	require.True(t, ok)
	assert.Equal(t, 5, exit.Output.Exit)
	assert.Contains(t, results[0].Err.Error(), "launchctl exited with status 5")
	assert.True(t, results[0].Ran)

	require.ErrorIs(t, results[1].Err, ErrNotRun)
	assert.False(t, results[1].Ran)

	assert.True(t, sim.IsLoaded("gui/501/com.example.agent"), "the bootout did not run")
	assert.Len(t, log.events, 2, "only the step that ran is in the log")
	require.Len(t, log.failures, 1)
	require.Error(t, log.failures[0], "and the log says it failed")
}

func TestNothingRunsThatCannotBeLogged(t *testing.T) {
	sim := NewSim(501)
	sim.Load("gui/501", "com.example.agent", SimService{})

	client := New(sim, 501)

	steps, err := client.DisableSteps("com.example.agent", "/p.plist", true)
	require.NoError(t, err)

	results := client.Apply(t.Context(), "startup", steps, &journal{failOn: "start"})
	require.ErrorIs(t, results[0].Err, errJournal)
	assert.False(t, results[0].Ran)
	require.ErrorIs(t, results[1].Err, ErrNotRun)
	assert.Empty(t, sim.Changes(), "launchctl was never run")

	// A log that fails after the command stops what would come next,
	// and does not turn a command that succeeded into a failed one.
	results = client.Apply(t.Context(), "startup", steps, &journal{failOn: "done"})
	require.NoError(t, results[0].Err, "the command ran and succeeded")
	require.ErrorIs(t, results[0].LogErr, errJournal)
	assert.True(t, results[0].Ran)
	require.ErrorIs(t, results[1].Err, ErrNotRun)
	assert.Len(t, sim.Changes(), 1)
}

func TestApplyRunsOnlyItsOwnKindOfCommand(t *testing.T) {
	sim := NewSim(501)
	client := New(sim, 501)

	for name, cmd := range map[string]Command{
		"another tool":           {"rm", "-rf", "/"},
		"a verb that is no step": {"launchctl", "remove", "gui/501/com.example.agent"},
		"the system domain":      {"launchctl", "disable", "system/com.apple.something"},
		"another user":           {"launchctl", "bootout", "gui/502/com.example.agent"},
		"a whole domain":         {"launchctl", "bootout", "gui/501"},
		"a lookalike domain":     {"launchctl", "disable", "gui/5010/com.example.agent"},
		"extra arguments":        {"launchctl", "disable", "gui/501/a", "system/b"},
		"bootstrap elsewhere":    {"launchctl", "bootstrap", "system", "/Library/LaunchDaemons/x.plist"},
		"too short":              {"launchctl", "disable"},
	} {
		t.Run(name, func(t *testing.T) {
			log := &journal{}

			results := client.Apply(t.Context(), "startup", []Step{{Action: "x", Command: cmd}}, log)
			require.ErrorIs(t, results[0].Err, ErrNotAllowed)
			assert.False(t, results[0].Ran)
			assert.Empty(t, log.events)
		})
	}

	assert.Empty(t, sim.Calls())
}

func TestApplyHonorsCancellation(t *testing.T) {
	sim := NewSim(501)
	client := New(sim, 501)

	steps, err := client.DisableSteps("com.example.agent", "/p.plist", false)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	results := client.Apply(ctx, "startup", steps, &journal{})
	require.ErrorIs(t, results[0].Err, context.Canceled)
	assert.Empty(t, sim.Changes())
}

func TestUserUUIDAndSettings(t *testing.T) {
	sim := NewSim(501)
	client := New(sim, 501)

	_, err := client.UserUUID(t.Context())
	require.Error(t, err, "dsmemberutil found nothing")

	sim.SetUserUUID("5A5A5A5A-0000-4000-8000-000000000501")

	uuid, err := client.UserUUID(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "5A5A5A5A-0000-4000-8000-000000000501", uuid)

	require.NoError(t, client.OpenLoginItems(t.Context()))
	assert.Equal(t, Command{"open", LoginItemsURL}, sim.Calls()[len(sim.Calls())-1])
	assert.Equal(t, "open x-apple.systempreferences:com.apple.LoginItems-Settings.extension",
		OpenLoginItemsCommand().String())
}

// The real runner never runs inside a test binary: no test of any
// package can reach the real launchd through it.
func TestTheRealRunnerRefusesToRunInATest(t *testing.T) {
	for _, argv := range [][]string{
		{"launchctl", "print", "gui/501"},
		{"launchctl", "bootout", "gui/501/com.example.agent"},
		{"codesign", "-dv", "/bin/ls"},
	} {
		_, err := System{}.Run(t.Context(), argv)
		require.ErrorIs(t, err, ErrTestGuard)
	}

	client := New(System{}, 501)
	assert.Equal(t, State{}, client.State(t.Context(), "gui/501/com.apple.Finder"))

	steps, err := client.DisableSteps("com.example.agent", "/p.plist", true)
	require.NoError(t, err)

	results := client.Apply(t.Context(), "startup", steps, &journal{})
	require.ErrorIs(t, results[0].Err, ErrTestGuard)
}

func TestTheRealRunnerKnowsOnlyItsTools(t *testing.T) {
	assert.Equal(t, "/bin/launchctl", launchctlPath)
	assert.Equal(t, "/usr/bin/codesign", codesignPath)
	assert.Equal(t, "/usr/bin/dsmemberutil", dsmemberutilPath)
	assert.Equal(t, "/usr/bin/open", openPath)
}

// launchctl print names the file a service was loaded from. A label
// alone does not say whose service it is.
func TestStateNamesTheFileOfTheService(t *testing.T) {
	st := parseState(printRunning)
	assert.Equal(t, "/Users/someone/Library/LaunchAgents/com.example.agent.plist", st.Path)
	assert.Equal(t, "/Library/LaunchDaemons/com.example.daemon.plist", parseState(printWaiting).Path)

	// Not the path of something nested deeper, and not a path that is not one.
	assert.Empty(t, parseState("x = {\n\tendpoints = {\n\t\tpath = /nested\n\t}\n}\n").Path)
	assert.Empty(t, parseState("x = {\n\tpath = (submitted by smd)\n}\n").Path)

	sim := NewSim(501)
	sim.Load("gui/501", "com.example.agent", SimService{PID: 7, Path: "/Users/x/Library/LaunchAgents/a.plist"})
	sim.Load("gui/501", "com.example.nofile", SimService{PID: 8})
	sim.Load("user/501", "com.example.background", SimService{Path: "/Users/x/Library/LaunchAgents/b.plist"})

	client := New(sim, 501)

	assert.Equal(t, "/Users/x/Library/LaunchAgents/a.plist", client.State(t.Context(), "gui/501/com.example.agent").Path)

	st = client.State(t.Context(), "gui/501/com.example.nofile")
	assert.True(t, st.Loaded)
	assert.Empty(t, st.Path, "launchd does not always say")

	// The background session of the user is another domain.
	assert.Equal(t, "user/501", client.UserDomain())
	assert.False(t, client.State(t.Context(), "gui/501/com.example.background").Loaded)
	assert.True(t, client.State(t.Context(), "user/501/com.example.background").Loaded)

	// It is read and never changed: no step reaches it.
	results := client.Apply(t.Context(), "startup", []Step{{
		Action: ActionBootout, Command: Command{"launchctl", "bootout", "user/501/com.example.background"},
	}}, &journal{})
	require.ErrorIs(t, results[0].Err, ErrNotAllowed)
}

// codesign -dv displays a signature and verifies nothing: the
// Authority lines are the names inside the certificates the signer
// attached, and anybody can make a certificate of any name. A name
// counts only when the chain is the one Apple issues.
func TestASignerIsNamedOnlyByAChainAppleIssues(t *testing.T) {
	// A program signed with a self-signed certificate named like
	// Apple's: one Authority, no certificate authority above it.
	selfSigned := parseSignature(Output{Stderr: "Executable=/Users/x/.local/bin/updater\n" +
		"Identifier=updater\n" +
		"Format=Mach-O thin (arm64)\n" +
		"Signature size=1479\n" +
		"Authority=Software Signing\n" +
		"TeamIdentifier=not set\n"})

	assert.Equal(t, SignSigned, selfSigned.Status)
	assert.False(t, selfSigned.Issued())
	assert.False(t, selfSigned.Apple(), "a self-signed certificate named 'Software Signing' is not Apple's")
	assert.Empty(t, selfSigned.Developer())

	// The same for any developer: name and team are text in the certificate.
	forged := parseSignature(Output{Stderr: "Identifier=com.docker.helper\nSignature size=1479\n" +
		"Authority=Developer ID Application: Docker Inc (9BNSXJN65R)\nTeamIdentifier=9BNSXJN65R\n"})

	assert.Empty(t, forged.Developer())
	assert.Empty(t, forged.Team())
	assert.Equal(t, "9BNSXJN65R", forged.TeamID, "what the signature says stays readable")

	// A chain that ends somewhere else than at Apple's root.
	elsewhere := parseSignature(Output{Stderr: "Authority=Software Signing\n" +
		"Authority=Apple Code Signing Certification Authority\nAuthority=My Own Root CA\n"})
	assert.False(t, elsewhere.Apple())
	assert.Empty(t, elsewhere.Developer())

	// "Software Signing" under a developer authority is a developer of that name, not Apple.
	odd := parseSignature(Output{Stderr: "Authority=Software Signing\n" +
		"Authority=Developer ID Certification Authority\nAuthority=Apple Root CA\n"})
	assert.True(t, odd.Issued())
	assert.False(t, odd.Apple())
	assert.Equal(t, "Software Signing", odd.Developer())

	// The chains Apple issues.
	for authority, want := range map[string]string{
		"Software Signing":                                  "Apple",
		"macOS Software Signing":                            "Apple",
		"Developer ID Application: Docker Inc (9BNSXJN65R)": "Docker Inc",
		"Apple Development: Jane Doe (ABCDE12345)":          "Jane Doe",
	} {
		sim := NewSim(501)
		path := writeProgram(t)
		sim.Sign(path, Signature{Authority: authority, TeamID: "TEAM123456"})

		sig := New(sim, 501).Signature(t.Context(), path)
		assert.True(t, sig.Issued(), authority)
		assert.Equal(t, want, sig.Developer(), authority)
		assert.Equal(t, "TEAM123456", sig.Team())
		assert.Equal(t, want == "Apple", sig.Apple())
	}
}

func writeProgram(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "program")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o755))

	return path
}

// stubborn runs commands that take their time, and cancels the run
// they are part of while the first one is under way.
type stubborn struct {
	*Sim

	cancel   context.CancelFunc
	canceled []error // what each command saw of the cancellation
}

func (r *stubborn) Run(ctx context.Context, argv []string) (Output, error) {
	r.cancel()

	// The command is under way: it must be allowed to finish.
	r.canceled = append(r.canceled, ctx.Err())

	return r.Sim.Run(ctx, argv)
}

// A launchctl that is killed half way may or may not have made its
// change. Stopping a run lets the command in hand finish, records
// what it did, and runs nothing after it.
func TestStoppingDoesNotInterruptACommandThatHasStarted(t *testing.T) {
	sim := NewSim(501)
	sim.Load("gui/501", "com.example.agent", SimService{PID: 1})

	ctx, cancel := context.WithCancel(t.Context())
	runner := &stubborn{Sim: sim, cancel: cancel}
	client := New(runner, 501)
	log := &journal{}

	steps, err := client.DisableSteps("com.example.agent", "/p.plist", true)
	require.NoError(t, err)

	results := client.Apply(ctx, "startup", steps, log)
	require.Len(t, results, 2)

	require.Equal(t, []error{nil}, runner.canceled, "one command ran, and it was not told to stop")
	require.NoError(t, results[0].Err, "it finished, and is reported as what it did")
	assert.True(t, sim.IsDisabled("gui/501/com.example.agent"))

	require.ErrorIs(t, results[1].Err, context.Canceled, "the next one never started")
	assert.False(t, results[1].Ran)
	assert.True(t, sim.IsLoaded("gui/501/com.example.agent"))

	assert.Equal(t, []string{
		"start launchctl disable gui/501/com.example.agent",
		"done launchctl disable gui/501/com.example.agent",
	}, log.events)
	require.Len(t, log.failures, 1)
	require.NoError(t, log.failures[0], "the log says it succeeded")
}

func TestLabelsMustDraw(t *testing.T) {
	for _, label := range []string{
		"com.example.\u202etnega",  // right-to-left override
		"com.apple\u200b.helper",   // zero width space
		"com.example\u009b2Jagent", // C1 control sequence introducer
		"com.example\u00a0agent",   // no-break space
		"com.example\u2028agent",   // line separator
		"\ufeffcom.example.agent",  // byte order mark
		"com.exam\u00adple.agent",  // soft hyphen
		"com.example\xff.agent",    // not UTF-8
		"com.example\u0085agent",   // next line
		"com.example\u3000agent",   // ideographic space
	} {
		assert.False(t, ValidLabel(label), "%q", label)
	}

	for _, label := range []string{"com.example.агент", "com.\u4f8b.agent", "com.example.café", "a", "A-b_c.1"} {
		assert.True(t, ValidLabel(label), label)
	}
}

// errKilled is what a tool that was stopped leaves behind.
var errKilled = errors.New("signal: killed")

// From the integration review of main. A command that changes launchd
// is not interrupted when a run is stopped, and it still has a limit
// of time: one that does not answer at all is stopped, and then
// nobody knows whether it made its change. The failure says so, and
// is told apart from a run that was canceled and from a tool that
// could not be started.
func TestACommandThatGaveNoAnswerSaysSo(t *testing.T) {
	broken := errKilled

	err := failure(toolLaunchctl, broken, context.DeadlineExceeded)
	require.ErrorIs(t, err, ErrNoAnswer)
	assert.Contains(t, err.Error(), "launchctl: did not answer and was stopped; whether it made its change is not known")
	assert.Contains(t, err.Error(), commandTimeout.String())

	err = failure(toolLaunchctl, broken, context.Canceled)
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, ErrNoAnswer)

	err = failure(toolCodesign, broken, nil)
	require.ErrorIs(t, err, broken)
	require.NotErrorIs(t, err, ErrNoAnswer)

	// What a changing command is handed cannot be canceled by the run,
	// and the limit is one a person would wait.
	assert.LessOrEqual(t, commandTimeout, time.Minute)
}
