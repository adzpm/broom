package env

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/core"
)

const psOutput = `    1 /sbin/launchd
  620 /System/Library/CoreServices/Finder.app/Contents/MacOS/Finder
 4242 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome
 4250 /Applications/Google Chrome.app/Contents/Frameworks/Helpers/Google Chrome Helper
garbage
`

const lsappinfoOutput = ` 1) "Finder" ASN:0x0-0x1b01b: 
    bundleID="com.apple.finder"
    bundle path="/System/Library/CoreServices/Finder.app"
    executable path="/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder"
    pid = 620 type="Foreground" flavor=3 Version="15.0" fileType="FNDR" creator="MACS" Arch=ARM64 
 2) "universalaccessd" ASN:0x0-0xa00a: 
    bundleID=[ NULL ] 
    bundle path="/usr/sbin/universalaccessd"
    executable path="/usr/sbin/universalaccessd"
    pid = 647 type="BackgroundOnly" flavor=3 Version=[ NULL ]
 3) "Google Chrome" ASN:0x0-0x2c02c: 
    bundleID="com.google.Chrome"
    bundle path="/Applications/Google Chrome.app"
    executable path="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
    pid = 4242 type="Foreground" flavor=3
`

func TestParseProcessListings(t *testing.T) {
	procs := parsePS([]byte(psOutput))
	require.Len(t, procs, 4)
	assert.Equal(t, Proc{PID: 1, Path: "/sbin/launchd"}, procs[0])
	assert.Equal(t, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", procs[2].Path,
		"spaces in paths survive")

	apps := parseLSAppInfo([]byte(lsappinfoOutput))
	require.Len(t, apps, 3)
	assert.Equal(t, Proc{
		PID: 620, Name: "Finder", BundleID: "com.apple.finder",
		Path: "/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder",
	}, apps[0])
	assert.Empty(t, apps[1].BundleID, "a process without a bundle has no identifier")

	merged := mergeApps(procs, apps)
	require.Len(t, merged, 5, "an application ps did not list is added")
	assert.Equal(t, "com.google.Chrome", merged[2].BundleID)
	assert.Equal(t, "Google Chrome", merged[2].Name)
	assert.Equal(t, "universalaccessd", merged[4].Name)
}

func TestSnapshot(t *testing.T) {
	s := NewSnapshot(mergeApps(parsePS([]byte(psOutput)), parseLSAppInfo([]byte(lsappinfoOutput))))

	chrome := core.App{Name: "Google Chrome", BundleIDs: []string{"com.google.chrome"}}
	byPath := core.App{Name: "Chrome", Bundles: []string{"Google Chrome.app"}}
	firefox := core.App{Name: "Firefox", BundleIDs: []string{"org.mozilla.firefox"}, Bundles: []string{"Firefox.app"}}

	assert.True(t, s.App(chrome), "bundle identifiers match without regard to case")
	assert.True(t, s.App(byPath))
	assert.False(t, s.App(firefox))
	assert.Equal(t, "Google Chrome", s.AnyApp([]core.App{firefox, chrome}))
	assert.Empty(t, s.AnyApp([]core.App{firefox}))

	assert.Equal(t, "Google Chrome", s.Owner("com.google.Chrome"))
	assert.Equal(t, "Finder", s.Owner("finder"), "by application name")
	assert.Empty(t, s.Owner("com.example.idle"))
	assert.Empty(t, s.Owner(""))

	assert.Empty(t, Snapshot{}.Owner("anything"))
}

func TestSystemEnvironment(t *testing.T) {
	t.Setenv(SandboxVar, "")
	t.Setenv("XDG_CONFIG_HOME", "")

	e, err := System()
	require.NoError(t, err)

	home, err := os.UserHomeDir()
	require.NoError(t, err)

	assert.Equal(t, "/", e.Root)
	assert.Equal(t, home, e.Home)
	assert.False(t, e.Sandboxed)
	assert.Equal(t, filepath.Join(home, "Library", "Application Support", "broom", "config.json"), e.ConfigPath())
	assert.Equal(t, []string{filepath.Join(home, ".config", "broom")}, e.LegacyConfigDirs)
	assert.Equal(t, filepath.Join(home, "Library", "Logs", "broom"), e.LogDir())
	assert.Equal(t, filepath.Join(home, ".Trash"), e.TrashDir())
	assert.Equal(t, "/Applications", e.SysPath("Applications"))
	assert.False(t, e.Now().IsZero())

	t.Setenv("XDG_CONFIG_HOME", "/somewhere/config")

	e, err = System()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, "Library", "Application Support", "broom", "config.json"), e.ConfigPath(),
		"the settings are saved in one place, whatever XDG_CONFIG_HOME says")
	assert.Equal(t, []string{filepath.Join(home, ".config", "broom"), "/somewhere/config/broom"}, e.LegacyConfigDirs,
		"and the files of earlier versions are read from both")

	t.Setenv("XDG_CONFIG_HOME", "relative/is/ignored")

	e, err = System()
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join(home, ".config", "broom")}, e.LegacyConfigDirs)
}

func TestSandboxEnvironment(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(SandboxVar, dir)
	t.Setenv("XDG_CONFIG_HOME", "/somewhere/else")

	e, err := System()
	require.NoError(t, err)

	resolved, err := filepath.EvalSymlinks(dir)
	require.NoError(t, err)

	assert.True(t, e.Sandboxed)
	assert.Equal(t, resolved, e.Root)
	assert.Equal(t, filepath.Join(resolved, "Users", "sandbox"), e.Home)
	assert.Equal(t, filepath.Join(e.Home, "Library", "Application Support", "broom"), e.ConfigDir,
		"a sandbox ignores the real configuration")
	assert.Equal(t, []string{filepath.Join(e.Home, ".config", "broom")}, e.LegacyConfigDirs)

	snapshot, err := e.Running(context.Background())
	require.NoError(t, err)
	assert.Empty(t, snapshot.Owner("com.example.app"), "without a process file nothing runs")

	const processes = `[{"pid": 7, "path": "/Applications/Example.app/Contents/MacOS/Example",
		"bundle_id": "com.example.app"}]`

	require.NoError(t, os.WriteFile(filepath.Join(resolved, "processes.json"), []byte(processes), 0o600))

	snapshot, err = e.Running(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "com.example.app", snapshot.Owner("com.example.app"))

	require.NoError(t, os.WriteFile(filepath.Join(resolved, "processes.json"), []byte(`not json`), 0o600))

	_, err = e.Running(context.Background())
	require.Error(t, err)

	_, err = Sandbox(filepath.Join(dir, "missing"))
	require.Error(t, err)
}

func TestTildeAndExpand(t *testing.T) {
	e := Env{Home: "/Users/someone"}

	assert.Equal(t, "~", e.Tilde("/Users/someone"))
	assert.Equal(t, "~/Library/Caches", e.Tilde("/Users/someone/Library/Caches"))
	assert.Equal(t, "/Users/someone-else/x", e.Tilde("/Users/someone-else/x"))
	assert.Equal(t, "/opt/x", e.Tilde("/opt/x"))

	assert.Equal(t, "/Users/someone", e.Expand("~"))
	assert.Equal(t, "/Users/someone/Library", e.Expand("~/Library"))
	assert.Equal(t, "/opt/x", e.Expand("/opt/x"))
	assert.Equal(t, "~other/x", e.Expand("~other/x"))
}

func TestRunningWithoutAProcessLister(t *testing.T) {
	snapshot, err := Env{}.Running(context.Background())

	require.NoError(t, err)
	assert.Empty(t, snapshot.Owner("x"))
}

func TestRealProcessListing(t *testing.T) {
	if _, err := os.Stat(psPath); err != nil {
		t.Skip("no ps here")
	}

	procs, err := SystemProcesses{}.Processes(context.Background())
	require.NoError(t, err)
	assert.NotEmpty(t, procs)
}

func TestSnapshotMatchesAVendorPrefix(t *testing.T) {
	s := NewSnapshot([]Proc{
		{PID: 1, Path: "/x/GoLand.app/Contents/MacOS/goland", Name: "GoLand", BundleID: "com.jetbrains.goland"},
	})
	launcher := NewSnapshot([]Proc{
		{PID: 2, Path: "/x/JetBrains Toolbox.app/Contents/MacOS/jetbrains-toolbox", BundleID: "com.jetbrains.toolbox"},
	})

	ide := core.App{Name: "A JetBrains IDE", BundlePrefix: "com.jetbrains.", Except: []string{"com.jetbrains.Toolbox"}}

	assert.True(t, s.App(ide))
	assert.False(t, launcher.App(ide), "an exception to the prefix")
	assert.False(t, s.App(core.App{Name: "Other", BundlePrefix: "com.example."}))
	assert.False(t, s.App(core.App{Name: "Nothing declared"}))
}

func TestSnapshotKnowsWhenItIsBlind(t *testing.T) {
	// Applications run, and none carries a name or an identifier: the
	// tool that knows them did not answer.
	blind := NewSnapshot([]Proc{
		{PID: 1, Path: "/sbin/launchd"},
		{PID: 7, Path: "/Applications/Spotify.app/Contents/MacOS/Spotify"},
	})
	assert.True(t, blind.Blind())

	// One identified application is enough to trust the rest: helper
	// processes inside bundles never carry an identifier.
	sighted := NewSnapshot([]Proc{
		{PID: 7, Path: "/Applications/Spotify.app/Contents/MacOS/Spotify", BundleID: "com.spotify.client"},
		{PID: 8, Path: "/Applications/Spotify.app/Contents/Frameworks/Helper.app/Contents/MacOS/Helper"},
	})
	assert.False(t, sighted.Blind())

	assert.False(t, NewSnapshot([]Proc{{PID: 1, Path: "/sbin/launchd"}}).Blind(), "no applications at all")
	assert.False(t, Snapshot{}.Blind())
}

// From the integration review of main: ps and lsappinfo had no limit
// of time, alone among the tools broom runs. A tool that hangs is
// stopped, and the process list is then unavailable, which callers
// treat as "may be running".
func TestAToolThatHangsIsNotWaitedFor(t *testing.T) {
	if _, err := os.Stat("/bin/sleep"); err != nil {
		t.Skip("no /bin/sleep to stand in for a tool that hangs")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()

	_, err := answer(ctx, func(ctx context.Context) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sleep", "30")
	})
	require.ErrorIs(t, err, errNoAnswer)
	assert.Less(t, time.Since(start), 10*time.Second, "it was stopped, not waited for")

	// A tool that answers is heard.
	out, err := answer(t.Context(), func(ctx context.Context) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sleep", "0")
	})
	require.NoError(t, err)
	assert.Empty(t, out)

	assert.LessOrEqual(t, processTimeout, 30*time.Second, "the limit is one a person would wait")
}

func TestVarsAndExecutables(t *testing.T) {
	assert.Empty(t, Env{}.Var("OLLAMA_MODELS"), "no variables unless the environment reads them")
	assert.Equal(t, "/x", Env{Vars: func(string) string { return "/x" }}.Var("OLLAMA_MODELS"))

	s := NewSnapshot([]Proc{{PID: 1, Path: "/opt/homebrew/Cellar/ollama/0.5.7/bin/ollama"}})
	assert.True(t, s.App(core.App{Name: "Ollama", Executables: []string{"ollama"}}))
	assert.False(t, s.App(core.App{Name: "Llama", Executables: []string{"llama"}}))
}
