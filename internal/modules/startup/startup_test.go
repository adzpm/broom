package startup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"howett.net/plist"

	"github.com/adzpm/broom/internal/config"
	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/launchd"
	"github.com/adzpm/broom/internal/module"
	"github.com/adzpm/broom/internal/safedelete"
	"github.com/adzpm/broom/internal/ui"
)

const (
	userUUID   = "5A5A5A5A-0000-4000-8000-000000000501"
	exampleApp = "/Applications/Example.app/Contents/MacOS/"
)

// fixture is a home with a simulated launchd next to it. Nothing in
// it reaches the real system: the home is a temporary directory and
// the module's runner is the simulation.
type fixture struct {
	t      *testing.T
	env    env.Env
	sim    *launchd.Sim
	mod    Module
	cfg    config.Config
	engine *safedelete.Engine
	gui    string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	e := envtest.New(t)
	sim := launchd.NewSim(e.UID)
	sim.SetUserUUID(userUUID)

	return &fixture{
		t: t, env: e, sim: sim,
		mod:    Module{runner: func(env.Env) launchd.Runner { return sim }},
		engine: safedelete.New(e),
		gui:    launchd.New(sim, e.UID).GUIDomain(),
	}
}

// real is where a path of the simulated machine lies on disk.
func (f *fixture) real(path string) string {
	return filepath.Join(f.env.Root, path)
}

// program creates something a job can run.
func (f *fixture) program(path string) {
	f.t.Helper()
	envtest.Write(f.t, f.real(path), 16)
}

const plistHead = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`

// job writes a launchd property list with the given label and keys.
func (f *fixture) job(path, label, keys string) string {
	f.t.Helper()

	body := plistHead
	if label != "" {
		body += "<key>Label</key><string>" + label + "</string>\n"
	}

	body += keys + "\n</dict>\n</plist>\n"

	require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(f.t, os.WriteFile(path, []byte(body), 0o644))

	return path
}

func programKey(path string) string {
	return "<key>Program</key><string>" + path + "</string>"
}

// agent writes a launch agent of the user that runs a program.
func (f *fixture) agent(label, program string, more ...string) string {
	f.t.Helper()

	path := f.env.HomePath("Library", "LaunchAgents", label+".plist")

	return f.job(path, label, programKey(program)+strings.Join(more, ""))
}

// healthy writes an agent whose program exists.
func (f *fixture) healthy(label string) string {
	f.t.Helper()
	f.program(exampleApp + label)

	return f.agent(label, exampleApp+label)
}

// load makes launchd have the user's agent with the label loaded,
// from the property list fixture.agent writes for it unless the
// service names another file.
func (f *fixture) load(label string, svc launchd.SimService) {
	if svc.Path == "" {
		svc.Path = f.env.HomePath("Library", "LaunchAgents", label+".plist")
	}

	f.sim.Load(f.gui, label, svc)
}

func (f *fixture) target(label string) string {
	return launchd.Target(f.gui, label)
}

func (f *fixture) opts() module.ScanOptions {
	return module.ScanOptions{Env: f.env, Config: f.cfg}
}

func (f *fixture) scan() Inventory {
	f.t.Helper()

	inv, err := f.mod.Inventory(f.t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(f.t, err)

	return inv
}

// item scans and returns the item with the label, of any kind.
func (f *fixture) item(label string) Item {
	f.t.Helper()

	inv := f.scan()
	for i := range inv.Items {
		if inv.Items[i].Label == label {
			return inv.Items[i]
		}
	}

	f.t.Fatalf("no item %q in %v", label, labels(inv))

	return Item{}
}

func labels(inv Inventory) []string {
	out := make([]string, 0, len(inv.Items))
	for i := range inv.Items {
		out = append(out, inv.Items[i].Label)
	}

	return out
}

func (f *fixture) worker() worker {
	return worker{env: f.env, cfg: f.cfg, client: f.mod.client(f.env), engine: f.engine}
}

func (f *fixture) plan(action Action, label string) Plan {
	f.t.Helper()

	return f.worker().planAll(f.t.Context(), action, []Item{f.item(label)})[0]
}

// do plans and carries out one action on one agent.
func (f *fixture) do(action Action, label string) Result {
	f.t.Helper()

	p := f.plan(action, label)
	require.NoError(f.t, p.Refused)

	results, err := f.worker().execute(f.t.Context(), []Plan{p}, nil)
	require.NoError(f.t, err)
	require.Len(f.t, results, 1)

	return results[0]
}

// log reads the removal log of the fixture.
func (f *fixture) log() []safedelete.LogRecord {
	f.t.Helper()

	data, err := os.ReadFile(safedelete.LogPath(f.env))
	if os.IsNotExist(err) {
		return nil
	}

	require.NoError(f.t, err)

	var out []safedelete.LogRecord

	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		var rec safedelete.LogRecord

		require.NoError(f.t, json.Unmarshal(lines.Bytes(), &rec))

		out = append(out, rec)
	}

	return out
}

// logged is the log as "event action/result" lines.
func (f *fixture) logged() []string {
	records := f.log()
	out := make([]string, 0, len(records))

	for _, rec := range records {
		line := rec.Event
		if rec.Action != "" {
			line += " " + strings.Join(rec.Command, " ")
		} else {
			line += " " + f.env.Tilde(rec.Path)
		}

		if rec.Result != "" {
			line += " -> " + rec.Result
		}

		out = append(out, line)
	}

	return out
}

func changes(sim *launchd.Sim) []string {
	ran := sim.Changes()
	out := make([]string, 0, len(ran))

	for _, c := range ran {
		out = append(out, c.String())
	}

	return out
}

// storeRecord builds a record of the background items store.
type storeRecord struct {
	Type, Disposition          int
	Identifier, Name           string
	Developer, Team            string
	URL, Executable, Container string
}

// writeStore writes the store of a user the way macOS does: a binary
// keyed archive whose strings are separate objects, referred to by
// index.
func (f *fixture) writeStore(version int, user string, records ...storeRecord) {
	f.t.Helper()

	objects := []any{"$null", map[string]any{"$classname": "ItemRecord"}}

	ref := func(s string) plist.UID {
		if s == "" {
			return 0 // "$null"
		}

		objects = append(objects, s)

		return plist.UID(len(objects) - 1)
	}

	for _, r := range records {
		rec := map[string]any{
			"$class":         plist.UID(1),
			"type":           r.Type,
			"disposition":    r.Disposition,
			"identifier":     ref(r.Identifier),
			"name":           ref(r.Name),
			"developerName":  ref(r.Developer),
			"teamIdentifier": ref(r.Team),
			"url":            ref(r.URL),
			"executablePath": ref(r.Executable),
			"container":      ref(r.Container),
		}

		objects = append(objects, rec)
	}

	doc := map[string]any{
		"$archiver": "NSKeyedArchiver",
		"$version":  100000,
		"$objects":  objects,
		"$top":      map[string]any{"userStore": plist.UID(0)},
	}

	data, err := plist.Marshal(doc, plist.BinaryFormat)
	require.NoError(f.t, err)

	path := filepath.Join(btmDir(f.env), fmt.Sprintf("BackgroundItems-v%d-%s.btm", version, user))
	require.NoError(f.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(f.t, os.WriteFile(path, data, 0o644))
}

func TestModuleIdentity(t *testing.T) {
	m := New()

	info := m.Info()
	assert.Equal(t, "startup", info.ID)
	assert.Equal(t, 50, info.Order, "the order reserved in docs/ARCHITECTURE.md")
	assert.NotEmpty(t, info.Title)
	assert.NotEmpty(t, info.Description)

	_, ok := m.(module.Commander)
	assert.True(t, ok, "the module brings 'broom startup'")
}

func TestRulesAreWellFormed(t *testing.T) {
	e := envtest.New(t)

	rules := New().Rules(e)
	require.Len(t, rules, 2)
	assert.Equal(t, RuleBroken, rules[0].ID)
	assert.Equal(t, RuleEmpty, rules[1].ID)

	for _, r := range rules {
		assert.True(t, strings.HasPrefix(r.ID, "startup-"), "the prefix reserved for the module")
		assert.Equal(t, core.DisposalTrash, r.Disposal, "a property list is not regenerated: Trash only")
		assert.Equal(t, core.RiskCaution, r.Risk, "never preselected")
		assert.NotEmpty(t, r.Title)
		assert.NotEmpty(t, r.Description)
		assert.NotEmpty(t, r.Caution)
		assert.False(t, r.RequiresAdmin)

		require.Len(t, r.Roots, 1)
		assert.Equal(t, e.HomePath("Library", "LaunchAgents"), r.Roots[0].Path)
		assert.False(t, r.Roots[0].AllowSelf)
		assert.Equal(t, []string{"*.plist"}, r.Roots[0].Entries, "only property lists directly inside")
	}
}

func TestInventoryOfAHome(t *testing.T) {
	f := newFixture(t)

	f.program(exampleApp + "updater")
	f.agent("com.example.updater", exampleApp+"updater",
		"<key>RunAtLoad</key><true/><key>StartInterval</key><integer>3600</integer>",
		"<key>AssociatedBundleIdentifiers</key><string>com.example.app</string>")
	f.load("com.example.updater", launchd.SimService{PID: 4711})
	f.sim.Sign(f.real(exampleApp+"updater"), launchd.Signature{
		Identifier: "com.example.updater", TeamID: "EXAMPLE123",
		Authority: "Developer ID Application: Example Inc (EXAMPLE123)",
	})

	f.program(exampleApp + "sync")
	f.job(f.env.HomePath("Library", "LaunchAgents", "com.example.sync.plist"), "com.example.sync",
		"<key>ProgramArguments</key><array><string>"+exampleApp+"sync</string><string>--quiet</string></array>"+
			"<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>")
	f.load("com.example.sync", launchd.SimService{LastExit: "0"})

	f.healthy("com.example.idle")

	f.healthy("com.example.off")
	f.sim.Disable(f.gui, "com.example.off")

	f.program("/Library/PrivilegedHelperTools/helperd")
	f.job(f.env.SysPath("Library", "LaunchAgents", "com.example.menu.plist"), "com.example.menu",
		programKey(exampleApp+"updater")+"<key>RunAtLoad</key><true/>")
	f.job(f.env.SysPath("Library", "LaunchDaemons", "com.example.helperd.plist"), "com.example.helperd",
		programKey("/Library/PrivilegedHelperTools/helperd")+
			"<key>MachServices</key><dict><key>com.example.helperd</key><true/></dict><key>RunAtLoad</key><true/>")
	f.sim.Load(launchd.SystemDomain, "com.example.helperd", launchd.SimService{
		PID: 88, Path: f.env.SysPath("Library", "LaunchDaemons", "com.example.helperd.plist"),
	})

	inv := f.scan()

	assert.Equal(t, []string{
		"com.example.idle", "com.example.off", "com.example.sync", "com.example.updater",
		"com.example.menu", "com.example.helperd",
	}, labels(inv), "by kind, then by label")
	assert.Equal(t, 4, inv.Count(KindUserAgent))
	assert.Equal(t, 1, inv.Count(KindGlobalAgent))
	assert.Equal(t, 1, inv.Count(KindGlobalDaemon))
	assert.Empty(t, inv.SystemAgents)

	updater := f.item("com.example.updater")
	assert.Equal(t, KindUserAgent, updater.Kind)
	assert.Equal(t, f.env.HomePath("Library", "LaunchAgents", "com.example.updater.plist"), updater.Path)
	assert.Equal(t, exampleApp+"updater", updater.Program)
	assert.Equal(t, wordRunning, updater.Standing().Word)
	assert.Equal(t, 4711, updater.State.PID)
	assert.Equal(t, "Example Inc (EXAMPLE123), not verified", updater.Maker(),
		"the name is what the signature says, and is shown as such")
	assert.True(t, updater.Unverified)
	assert.Equal(t, "Example", updater.Owner, "the application its program sits in")
	assert.Equal(t, "at login, every 1h", updater.Job.When("at login"))
	assert.Equal(t, []string{"com.example.app"}, updater.Job.Associated)
	assert.False(t, updater.Broken())
	assert.False(t, updater.Stamp.IsZero())
	assert.Contains(t, updater.Job.Raw, "RunAtLoad: true")
	assert.True(t, changeable(updater))

	sync := f.item("com.example.sync")
	assert.Equal(t, wordLoaded, sync.Standing().Word)
	assert.Equal(t, exampleApp+"sync --quiet", sync.Job.CommandLine())
	assert.Equal(t, "kept alive (on conditions)", sync.Job.When("at login"))
	assert.Equal(t, "unsigned", sync.Maker())

	assert.Equal(t, wordNotLoaded, f.item("com.example.idle").Standing().Word)
	assert.Equal(t, "only when something starts it", f.item("com.example.idle").Job.When("at login"))

	off := f.item("com.example.off")
	assert.True(t, off.Disabled)
	assert.Equal(t, wordDisabled, off.Standing().Word)

	menu := f.item("com.example.menu")
	assert.Equal(t, KindGlobalAgent, menu.Kind)
	assert.False(t, changeable(menu), "system-wide: listed, never changed")
	assert.True(t, menu.Stamp.IsZero(), "and never handed to the engine")

	daemon := f.item("com.example.helperd")
	assert.Equal(t, KindGlobalDaemon, daemon.Kind)
	assert.Equal(t, wordRunning, daemon.Standing().Word, "asked in the system domain")
	assert.Equal(t, "at startup, on demand", daemon.Job.When("at startup"))
	assert.False(t, changeable(daemon))
}

func TestScanChangesNothing(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.example.agent")
	f.load("com.example.agent", launchd.SimService{PID: 1})
	f.agent("org.gone.helper", "/Applications/Gone.app/Contents/MacOS/helper")
	f.load("org.gone.helper", launchd.SimService{})

	before := tree(t, f.env.Root)

	f.scan()

	findings, err := f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)

	assert.Equal(t, before, tree(t, f.env.Root), "no file appeared, vanished or changed")
	assert.Empty(t, f.sim.Changes(), "launchd was asked, never told")
	assert.False(t, envtest.Exists(t, safedelete.LogPath(f.env)), "nothing to log")

	for _, call := range f.sim.Calls() {
		assert.Contains(t, []string{"print", "print-disabled", "-dv", "getuuid"}, call[1], "%v", call)
	}
}

// tree lists every entry below a directory with its size.
func tree(t *testing.T, root string) []string {
	t.Helper()

	var out []string

	require.NoError(t, filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		require.NoError(t, err)

		out = append(out, fmt.Sprintf("%s %d %v", path, info.Size(), info.Mode()))

		return nil
	}))

	return out
}

func TestBrokenAgents(t *testing.T) {
	f := newFixture(t)

	f.agent("org.gone.program", "/Applications/Gone.app/Contents/MacOS/helper")

	// A script handed to an interpreter that is there.
	f.program("/bin/sh")
	f.job(f.env.HomePath("Library", "LaunchAgents", "org.gone.script.plist"), "org.gone.script",
		"<key>ProgramArguments</key><array><string>/bin/sh</string><string>/Users/test/bin/backup.sh</string></array>")

	// The same with the script in place.
	f.program("/Users/test/bin/fine.sh")
	f.job(f.env.HomePath("Library", "LaunchAgents", "org.fine.script.plist"), "org.fine.script",
		"<key>ProgramArguments</key><array><string>/bin/sh</string><string>/Users/test/bin/fine.sh</string></array>")

	// An interpreter given a command, not a script: nothing to look for.
	f.job(f.env.HomePath("Library", "LaunchAgents", "org.inline.plist"), "org.inline",
		"<key>ProgramArguments</key><array><string>/bin/sh</string><string>-c</string><string>/gone/thing</string></array>")

	// A program on a volume that may just not be connected.
	f.agent("org.external", "/Volumes/Backup/tools/sync")

	// A program found through PATH: where it is cannot be told.
	f.agent("org.relative", "sync-tool")

	// A program that is a link to nothing.
	envtest.Symlink(t, "/nonexistent/target", f.real("/usr/local/bin/dangling"))
	f.agent("org.dangling", "/usr/local/bin/dangling")

	gone := f.item("org.gone.program")
	assert.True(t, gone.Broken())
	assert.Equal(t, "/Applications/Gone.app/Contents/MacOS/helper", gone.Gone)
	assert.Equal(t, goneProgram, gone.GoneWhat)
	assert.Equal(t, wordBroken, gone.Standing().Word)

	script := f.item("org.gone.script")
	assert.True(t, script.Broken())
	assert.Equal(t, "/Users/test/bin/backup.sh", script.Gone)
	assert.Equal(t, goneScript, script.GoneWhat)

	fine := f.item("org.fine.script")
	assert.False(t, fine.Broken())
	assert.Equal(t, "a script, run by sh", fine.Maker(), "the signature of the shell says nothing about the script")

	assert.False(t, f.item("org.inline").Broken())
	assert.False(t, f.item("org.external").Broken(), "the volume may not be mounted")
	assert.False(t, f.item("org.relative").Broken())
	assert.True(t, f.item("org.dangling").Broken())
}

func TestAProgramThatCannotBeLookedAtIsNotCalledGone(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}

	f := newFixture(t)

	f.program("/Users/test/Private/tool")
	f.agent("org.private", "/Users/test/Private/tool")

	private := f.real("/Users/test/Private")
	require.NoError(t, os.Chmod(private, 0o000))

	t.Cleanup(func() { _ = os.Chmod(private, 0o755) })

	assert.False(t, f.item("org.private").Broken())
}

func TestWhatCannotBeUnderstood(t *testing.T) {
	f := newFixture(t)
	dir := f.env.HomePath("Library", "LaunchAgents")

	envtest.Mkdir(t, dir)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "garbage.plist"), []byte("not a property list"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "array.plist"),
		[]byte(`<plist version="1.0"><array><string>x</string></array></plist>`), 0o644))

	f.job(filepath.Join(dir, "nolabel.plist"), "", programKey("/bin/sh"))
	f.job(filepath.Join(dir, "slash.plist"), "system/com.apple.launchd", programKey("/bin/sh"))

	// A label that would clear the screen if it were printed as it is.
	escape, err := plist.Marshal(map[string]any{"Label": "evil\x1b[2Jlabel", "Program": "/bin/sh"}, plist.BinaryFormat)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "escape.plist"), escape, 0o644))

	envtest.Write(t, filepath.Join(dir, "huge.plist"), maxPlist+1)
	envtest.Symlink(t, "/nonexistent.plist", filepath.Join(dir, "dangling.plist"))

	// A healthy property list under a name that would move the cursor.
	f.program(exampleApp + "agent")
	f.job(filepath.Join(dir, "odd\x1b[2Jname.plist"), "com.example.oddname", programKey(exampleApp+"agent"))

	inv := f.scan()
	require.Len(t, inv.Items, 8)

	problems := make(map[string]string)

	for i := range inv.Items {
		item := inv.Items[i]

		assert.NotEmpty(t, item.Problem, item.Label)
		assert.Equal(t, wordUnreadable, item.Standing().Word)
		assert.False(t, changeable(item), "%s: nothing is done to what is not understood", item.Label)
		assert.NotContains(t, item.Label, "\x1b", "a label never carries a control character to the screen")

		problems[filepath.Base(item.Path)] = item.Problem
	}

	assert.Equal(t, "the property list cannot be understood", problems["garbage.plist"])
	assert.Equal(t, "the property list cannot be understood", problems["array.plist"])
	assert.Equal(t, "the property list has no Label", problems["nolabel.plist"])
	assert.Equal(t, "its label cannot be used in a launchctl command", problems["slash.plist"])
	assert.Equal(t, "its label cannot be used in a launchctl command", problems["escape.plist"])
	assert.Equal(t, "too large to be a launchd property list", problems["huge.plist"])
	assert.Equal(t, "a symbolic link to nothing", problems["dangling.plist"])
	assert.Equal(t, "its file name has characters that cannot be shown", problems["odd\x1b[2Jname.plist"])

	for _, call := range f.sim.Calls() {
		assert.NotEqual(t, "print", call[1], "launchd is not asked about a label that cannot be a target: %v", call)
	}

	// No action is planned for any of them.
	for _, p := range f.worker().planAll(t.Context(), ActDisable, inv.Items) {
		require.ErrorIs(t, p.Refused, errUnreadable)
		assert.Empty(t, p.Steps)
	}
}

func TestBinaryPropertyListsAreRead(t *testing.T) {
	f := newFixture(t)
	f.program(exampleApp + "agent")

	data, err := plist.Marshal(map[string]any{
		"Label":            "com.example.binary",
		"ProgramArguments": []string{exampleApp + "agent", "--flag"},
		"RunAtLoad":        true,
		"KeepAlive":        true,
		"StartInterval":    90,
	}, plist.BinaryFormat)
	require.NoError(t, err)

	path := f.env.HomePath("Library", "LaunchAgents", "com.example.binary.plist")
	envtest.Mkdir(t, filepath.Dir(path))
	require.NoError(t, os.WriteFile(path, data, 0o644))

	item := f.item("com.example.binary")
	assert.Empty(t, item.Problem)
	assert.Equal(t, exampleApp+"agent --flag", item.Job.CommandLine())
	assert.Equal(t, "at login, kept alive (always), every 90s", item.Job.When("at login"))
}

func TestOnlyPropertyListsDirectlyInsideAreRead(t *testing.T) {
	f := newFixture(t)
	dir := f.env.HomePath("Library", "LaunchAgents")

	f.healthy("com.example.agent")
	f.job(filepath.Join(dir, "nested", "com.example.nested.plist"), "com.example.nested", programKey("/bin/sh"))
	f.job(filepath.Join(dir, ".hidden.plist"), "com.example.hidden", programKey("/bin/sh"))
	f.job(filepath.Join(dir, "notes.txt"), "com.example.text", programKey("/bin/sh"))
	envtest.Mkdir(t, filepath.Join(dir, "folder.plist"))

	assert.Equal(t, []string{"com.example.agent"}, labels(f.scan()))
}

func TestAFolderThatIsALinkIsNotEntered(t *testing.T) {
	f := newFixture(t)

	elsewhere := filepath.Join(f.env.Root, "elsewhere")
	f.job(filepath.Join(elsewhere, "com.example.agent.plist"), "com.example.agent", programKey("/bin/sh"))
	envtest.Symlink(t, elsewhere, f.env.HomePath("Library", "LaunchAgents"))

	inv := f.scan()
	assert.Empty(t, inv.Items)
	assert.Contains(t, inv.Notes, "~/Library/LaunchAgents: is a symbolic link and was not entered")
}

// A property list that is a symbolic link is shown as what it leads
// to, when that is a regular file: installers do put links into
// these folders, and launchd follows them. It is never acted on: the
// file the action would be about is not the one in the folder.
func TestAPropertyListThatIsALinkIsShownAndNotChanged(t *testing.T) {
	f := newFixture(t)
	f.program(exampleApp + "agent")

	target := f.job(filepath.Join(f.env.Root, "opt", "tool", "com.example.linked.plist"), "com.example.linked",
		programKey("/Applications/Gone.app/Contents/MacOS/agent"))
	link := f.env.HomePath("Library", "LaunchAgents", "com.example.linked.plist")
	envtest.Symlink(t, target, link)

	f.sim.Load(f.gui, "com.example.linked", launchd.SimService{PID: 12, Path: link})

	item := f.item("com.example.linked")
	assert.Equal(t, link, item.Path)
	assert.Equal(t, target, item.Link)
	assert.Empty(t, item.Problem)
	assert.Equal(t, "/Applications/Gone.app/Contents/MacOS/agent", item.Program)
	assert.True(t, item.State.Loaded, "launchd loaded it through the link: the same file")
	assert.True(t, item.Broken())
	assert.False(t, changeable(item))

	for _, action := range []Action{ActDisable, ActEnable, ActRemove} {
		p := f.worker().planAll(t.Context(), action, []Item{item})[0]
		require.ErrorIs(t, p.Refused, errLinked, action.Verb())
		assert.Empty(t, p.Steps)
		assert.Nil(t, p.Trash)
	}

	// Broken, and yet not offered to the generic clean either.
	findings, err := f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)

	// An empty file behind a link is shown as empty, and stays.
	empty := filepath.Join(f.env.Root, "opt", "tool", "empty.plist")
	require.NoError(t, os.WriteFile(empty, []byte(`<plist version="1.0"><dict/></plist>`), 0o644))
	envtest.Symlink(t, empty, f.env.HomePath("Library", "LaunchAgents", "com.vendor.empty.plist"))

	linked := f.item("com.vendor.empty")
	assert.True(t, linked.Empty)
	assert.False(t, changeable(linked))
	require.ErrorIs(t, f.plan(ActRemove, "com.vendor.empty").Refused, errLinked)

	// System-wide, where the links of installers are: read and shown.
	f.program("/Applications/Vendor.app/Contents/MacOS/daemon")
	inBundle := f.job(f.real("/Applications/Vendor.app/Contents/Resources/com.vendor.daemon.plist"),
		"com.vendor.daemon", programKey("/Applications/Vendor.app/Contents/MacOS/daemon"))
	envtest.Symlink(t, inBundle, f.env.SysPath("Library", "LaunchDaemons", "com.vendor.daemon.plist"))

	daemon := f.item("com.vendor.daemon")
	assert.Equal(t, KindGlobalDaemon, daemon.Kind)
	assert.Empty(t, daemon.Problem)
	assert.Equal(t, "Vendor", daemon.Owner)
	assert.Equal(t, inBundle, daemon.Link)

	assert.Empty(t, changes(f.sim))
}

func TestWhatLaunchdSays(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.example.agent")
	f.load("com.example.agent", launchd.SimService{LastExit: "78"})

	item := f.item("com.example.agent")
	assert.Equal(t, wordLoaded, item.Standing().Word)
	assert.Equal(t, "loaded, not running now, last exit code 78", standingPhrase(item))

	// When launchd cannot be asked, the state is unknown: not "not loaded".
	f.sim.Fail("print", 1)

	item = f.item("com.example.agent")
	assert.False(t, item.State.Known)
	assert.Equal(t, wordUnknown, item.Standing().Word)

	f.sim.Fail("print", 0)
	f.sim.Fail("print-disabled", 1)

	inv := f.scan()
	require.NotEmpty(t, inv.Notes)
	assert.Contains(t, strings.Join(inv.Notes, "\n"), "launchd could not be asked which jobs are disabled")
}

func TestSystemItemsAreCountedNotListed(t *testing.T) {
	f := newFixture(t)

	for _, name := range []string{"com.apple.a", "com.apple.b", "com.apple.c"} {
		f.job(f.env.SysPath("System", "Library", "LaunchAgents", name+".plist"), name, programKey("/usr/libexec/x"))
	}

	f.job(f.env.SysPath("System", "Library", "LaunchDaemons", "com.apple.d.plist"), "com.apple.d",
		programKey("/usr/libexec/y"))

	inv := f.scan()
	assert.Empty(t, inv.Items, "Apple's own jobs under /System are not listed")
	assert.Equal(t, 3, inv.SystemAgents)
	assert.Equal(t, 1, inv.SystemDaemons)

	for _, call := range f.sim.Calls() {
		assert.NotContains(t, strings.Join(call, " "), "com.apple.", "and launchd is not asked about them")
	}
}

func TestScanStopsWhenCanceled(t *testing.T) {
	f := newFixture(t)

	for i := range 20 {
		f.healthy(fmt.Sprintf("com.example.agent%d", i))
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := f.mod.Inventory(ctx, f.opts(), func(ui.ScanEvent) {})
	require.ErrorIs(t, err, context.Canceled)

	_, err = f.mod.Scan(ctx, f.opts(), func(ui.ScanEvent) {})
	require.ErrorIs(t, err, context.Canceled)
}

func TestScanReportsProgress(t *testing.T) {
	f := newFixture(t)

	for i := range 5 {
		f.healthy(fmt.Sprintf("com.example.agent%d", i))
	}

	var events []ui.ScanEvent

	_, err := f.mod.Inventory(t.Context(), f.opts(), func(ev ui.ScanEvent) { events = append(events, ev) })
	require.NoError(t, err)

	require.Len(t, events, 5)

	for i, ev := range events {
		assert.Equal(t, i+1, ev.Done)
		assert.Equal(t, 5, ev.Total)
		assert.NotEmpty(t, ev.Current)
	}
}

func TestExcludedAgentsAreLeftAlone(t *testing.T) {
	f := newFixture(t)

	path := f.healthy("com.example.keep")
	f.load("com.example.keep", launchd.SimService{PID: 1})
	f.cfg = config.Config{Exclude: []string{path}}

	item := f.item("com.example.keep")
	assert.True(t, item.Excluded)
	assert.False(t, changeable(item))

	p := f.plan(ActDisable, "com.example.keep")
	require.ErrorIs(t, p.Refused, errExcluded)
	assert.Empty(t, p.Steps)

	// Even when the scan did not know about the exclusion.
	f.cfg = config.Config{}
	item = f.item("com.example.keep")
	f.cfg = config.Config{Exclude: []string{filepath.Dir(path)}}

	p = f.worker().planAll(t.Context(), ActDisable, []Item{item})[0]
	require.ErrorIs(t, p.Refused, errExcluded)
}

// The generic scan and clean commands hand findings to the engine
// without unloading anything first, so they are given only what
// needs no unloading.
func TestGenericScanOffersOnlyBrokenAgentsThatAreNotLoaded(t *testing.T) {
	f := newFixture(t)

	f.healthy("com.example.fine")
	notLoaded := f.agent("org.gone.idle", "/Applications/Gone.app/Contents/MacOS/idle")
	f.agent("org.gone.loaded", "/Applications/Gone.app/Contents/MacOS/loaded")
	f.load("org.gone.loaded", launchd.SimService{})
	f.job(f.env.SysPath("Library", "LaunchAgents", "org.gone.global.plist"), "org.gone.global",
		programKey("/Applications/Gone.app/Contents/MacOS/global"))

	var emitted []core.Finding

	findings, err := f.mod.Scan(t.Context(), f.opts(), func(ev ui.ScanEvent) {
		if ev.Finding != nil {
			emitted = append(emitted, *ev.Finding)
		}
	})
	require.NoError(t, err)
	require.Len(t, findings, 1)
	assert.Equal(t, findings, emitted)

	got := findings[0]
	assert.Equal(t, notLoaded, got.Path)
	assert.Equal(t, ModuleID, got.Module)
	assert.Equal(t, RuleBroken, got.RuleID)
	assert.Equal(t, core.DisposalTrash, got.Disposal)
	assert.Equal(t, core.RiskCaution, got.Risk)
	assert.False(t, got.Preselected(), "never taken without being asked for")
	assert.Contains(t, got.Note, "the program is gone")
	assert.False(t, got.Stamp.IsZero())

	// The engine accepts what the rule finds.
	checks := f.engine.Plan([]safedelete.Item{{Rule: brokenRule(f.env), Finding: got}})
	require.NoError(t, checks[0].Err)

	// When launchd cannot say whether an agent is loaded, none is offered.
	f.sim.Fail("print", 1)

	findings, err = f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)

	f.sim.Fail("print", 0)

	// Switched off in the configuration.
	f.cfg = config.Config{Rules: map[string]bool{RuleBroken: false}}

	findings, err = f.mod.Scan(t.Context(), f.opts(), func(ui.ScanEvent) {})
	require.NoError(t, err)
	assert.Empty(t, findings)
}

func TestEngineRefusesWhatTheRuleIsNotAbout(t *testing.T) {
	f := newFixture(t)

	rule := brokenRule(f.env)

	agents := f.env.HomePath("Library", "LaunchAgents")
	envtest.Mkdir(t, agents)

	for _, path := range []string{
		agents,
		filepath.Join(agents, "nested", "x.plist"),
		filepath.Join(agents, "notes.txt"),
		f.env.HomePath("Library", "Preferences", "com.example.plist"),
		f.env.SysPath("Library", "LaunchAgents", "com.example.menu.plist"),
		f.env.SysPath("Library", "LaunchDaemons", "com.example.helperd.plist"),
	} {
		if !envtest.Exists(t, path) {
			envtest.Write(t, path, 8)
		}

		stamp, err := safedelete.Stamp(path)
		require.NoError(t, err)

		checks := f.engine.Plan([]safedelete.Item{{Rule: rule, Finding: core.Finding{
			Module: ModuleID, RuleID: RuleBroken, Path: path, Disposal: core.DisposalTrash, Stamp: stamp,
		}}})
		require.Error(t, checks[0].Err, path)
	}
}

func TestAFolderThatCannotBeReadIsANote(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}

	f := newFixture(t)
	f.healthy("com.example.agent")

	dir := f.env.HomePath("Library", "LaunchAgents")
	require.NoError(t, os.Chmod(dir, 0o000))

	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	inv := f.scan()
	assert.Empty(t, inv.Items, "trouble with one place does not fail the scan")
	assert.Contains(t, inv.Notes, "~/Library/LaunchAgents: could not be read. "+core.FullDiskAccessHint)
}

func TestKindsHaveNames(t *testing.T) {
	seen := make(map[string]bool)

	for _, kind := range append([]Kind{}, kinds...) {
		for _, name := range []string{kind.Title(), kind.Slug(), kind.Where(), kind.short(1), kind.one(), kind.about()} {
			assert.NotEmpty(t, name)
		}

		assert.False(t, seen[kind.Slug()], "slugs are told apart in JSON")
		seen[kind.Slug()] = true
	}

	assert.True(t, KindUserAgent.launchdJob())
	assert.False(t, KindLoginItem.launchdJob())
	assert.Equal(t, "other", Kind(99).Slug())
}

func TestIntervalsReadLikeTime(t *testing.T) {
	for seconds, want := range map[int]string{45: "45s", 300: "5m", 7200: "2h", 86400: "1d", 3601: "3601s"} {
		assert.Equal(t, want, every(seconds))
	}
}

func TestTheModuleOpensItsScreen(t *testing.T) {
	f := newFixture(t)

	scr := f.mod.Screen(ui.Deps{Env: f.env, Engine: f.engine, Dark: true})
	require.NotNil(t, scr)
	assert.Equal(t, "Startup items", scr.Title())
	assert.NotNil(t, scr.Init())

	// A module built without a runner still never reaches the real
	// launchd from a test: the environment decides.
	client := Module{}.client(f.env)
	assert.Equal(t, launchd.State{Known: true}, client.State(t.Context(), "gui/501/com.apple.Finder"))
}
