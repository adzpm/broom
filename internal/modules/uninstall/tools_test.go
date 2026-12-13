package uninstall

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/launchd"
)

func TestParseSignature(t *testing.T) {
	developer := parseSignature([]byte(`Executable=/Applications/Example.app/Contents/MacOS/Example
Identifier=com.example.editor
Format=app bundle with Mach-O universal (x86_64 arm64)
Authority=Developer ID Application: Example Inc. (TEAM123456)
Authority=Developer ID Certification Authority
Authority=Apple Root CA
TeamIdentifier=TEAM123456
`))
	assert.Equal(t, signature{team: "TEAM123456"}, developer)

	system := parseSignature([]byte(`Identifier=com.apple.calculator
Platform identifier=27
Authority=macOS Software Signing
Authority=Apple Code Signing Certification Authority
Authority=Apple Root CA
TeamIdentifier=not set
`))
	assert.Equal(t, signature{platform: true}, system, "what Apple signed as part of macOS has a platform identifier")

	store := parseSignature([]byte(`Identifier=com.apple.iWork.Keynote
Authority=Apple Mac OS Application Signing
Authority=Apple Worldwide Developer Relations Certification Authority
Authority=Apple Root CA
TeamIdentifier=74J34U3R6X
`))
	assert.Equal(t, signature{team: "74J34U3R6X"}, store, "Apple's applications from the App Store are not part of macOS")

	assert.Equal(t, signature{}, parseSignature(nil))
}

func TestParseLaunchctl(t *testing.T) {
	loaded := parseLaunchctl([]byte("PID\tStatus\tLabel\n" +
		"-\t0\tcom.example.idle\n" +
		"4711\t0\tcom.example.running\n" +
		"-\t-9\tcom.example.crashed\n" +
		"garbage\n"))

	assert.Equal(t, map[string]int{"com.example.idle": 0, "com.example.running": 4711, "com.example.crashed": 0}, loaded)
}

func TestParseBundles(t *testing.T) {
	const home = "/Users/someone"

	known := parseBundles([]byte(
		"/Applications/Example Editor.app   kMDItemCFBundleIdentifier = com.example.Editor\n"+
			"/Library/Audio/Plug-Ins/VST3/Synth.vst3   kMDItemCFBundleIdentifier = com.vendor.synth.vst3\n"+
			"/Volumes/Other/Example Editor.app   kMDItemCFBundleIdentifier = com.example.editor\n"+
			"/Users/someone/.Trash/Gone.app   kMDItemCFBundleIdentifier = com.gone.app\n"+
			"/Volumes/Stick/.Trashes/501/Gone Too.app   kMDItemCFBundleIdentifier = com.gone.too\n"+
			"/Volumes/Backup/Backups.backupdb/Mac/Latest/Old.app   kMDItemCFBundleIdentifier = com.old.app\n"+
			"/Applications/Nameless.app   kMDItemCFBundleIdentifier = (null)\n"+
			"/Applications/odd = name.app   kMDItemCFBundleIdentifier = com.odd.name\n"+
			"not a line of the listing\n"), home)

	assert.Equal(t, map[string][]string{
		"com.example.editor":    {"/Applications/Example Editor.app", "/Volumes/Other/Example Editor.app"},
		"com.vendor.synth.vst3": {"/Library/Audio/Plug-Ins/VST3/Synth.vst3"},
		"com.odd.name":          {"/Applications/odd = name.app"},
	}, known, "identifiers are lower-cased, every path is kept, and what lies in a Trash or a backup does not count")
}

func TestStemOf(t *testing.T) {
	for name, want := range map[string]string{
		"com.example.editor":                "com.example.editor",
		"com.example.editor.plist":          "com.example.editor",
		"com.example.editor.PLIST":          "com.example.editor",
		"com.example.editor.savedState":     "com.example.editor",
		"com.example.editor.binarycookies":  "com.example.editor",
		"com.example.editor.plist.lockfile": "com.example.editor.plist.lockfile",
		".plist":                            ".plist",
	} {
		assert.Equal(t, want, stemOf(name, false), name)
	}

	assert.Equal(t, "com.example.editor",
		stemOf("com.example.editor.0A1B2C3D-0000-4000-8000-00000000C0DE.plist", true),
		"the identifier of this Mac is not part of the application's")
	assert.Equal(t, "com.example.editor.0A1B2C3D-0000-4000-8000-00000000C0DE",
		stemOf("com.example.editor.0A1B2C3D-0000-4000-8000-00000000C0DE.plist", false))
}

func TestBelongs(t *testing.T) {
	a := &app{id: "com.example.editor"}
	sig := signature{team: "TEAM123456"}

	for group, want := range map[string]bool{
		"TEAM123456.anything":            true,
		"TEAM1234567.other":              false,
		"OTHER99999.com.example.editor":  false,
		"group.com.example.editor":       true,
		"group.com.example.editor.share": true,
		"group.com.example":              true,
		"group.com.example.suite":        true,
		"group.com.examples":             false,
		"group.org.other":                false,
		"com.example.editor":             false,
	} {
		assert.Equal(t, want, belongs(group, a, sig), group)
	}

	assert.False(t, belongs("group.anything", &app{}, signature{}), "nothing belongs to an application without a name")
}

func TestGlobEscape(t *testing.T) {
	assert.Equal(t, `Edit\[or\] \*\?\\.app`, globEscape(`Edit[or] *?\.app`))
	assert.Equal(t, "plain name.app", globEscape("plain name.app"))
}

func TestSandboxReadsItsFactsFromAFile(t *testing.T) {
	e := envtest.New(t)

	bundle := editor(t, e)
	require.NoError(t, os.WriteFile(e.SysPath(FactsFile), []byte(`{
		"signatures": {"Applications/Editor.app": {"team": "TEAM123456", "groups": ["TEAM123456.editor"], "platform": false}},
		"last_used": {"Applications/Editor.app": "2026-11-30T09:15:00Z"},
		"elsewhere": ["Net.Portable.Tool"],
		"commands": ["Codex", "ripgrep"]
	}`), 0o644))

	// What launchd has loaded is in the file every module reads it from.
	require.NoError(t, os.WriteFile(e.SysPath(launchd.SimFile), []byte(`{"gui": {
		"com.example.editor.sync": {"pid": 4711}, "com.example.editor.idle": {}},
		"system": {"com.example.daemon": {"pid": 1}}}`), 0o644))

	f := factsFor(e)
	ctx := context.Background()

	sig, ok := f.signature(ctx, bundle)
	assert.True(t, ok)
	assert.Equal(t, signature{team: "TEAM123456", groups: []string{"TEAM123456.editor"}}, sig)

	_, ok = f.signature(ctx, e.SysPath("Applications", "Other.app"))
	assert.False(t, ok)

	used, ok := f.lastUsed(ctx, bundle)
	assert.True(t, ok)
	assert.Equal(t, time.Date(2026, 11, 30, 9, 15, 0, 0, time.UTC), used)

	known, ok := f.elsewhere(ctx)
	assert.True(t, ok)
	assert.Contains(t, known, "net.portable.tool")

	loaded, ok := f.agents(ctx)
	assert.True(t, ok)
	assert.Equal(t, map[string]int{"com.example.editor.sync": 4711, "com.example.editor.idle": 0}, loaded)

	tools, ok := f.commands(ctx)
	assert.True(t, ok)
	assert.Equal(t, map[string]bool{"codex": true, "ripgrep": true}, tools)
}

func TestSandboxWithoutAFactsFileKnowsNothingAndAsksNobody(t *testing.T) {
	e := envtest.New(t)
	f := factsFor(e)
	ctx := context.Background()

	_, isFixture := f.(*fixture)
	require.True(t, isFixture, "a sandbox never asks the tools of the real machine")

	_, ok := f.signature(ctx, editor(t, e))
	assert.False(t, ok)

	known, ok := f.elsewhere(ctx)
	assert.True(t, ok)
	assert.Empty(t, known)

	loaded, ok := f.agents(ctx)
	assert.True(t, ok, "a sandbox has no launchd: nothing is loaded")
	assert.Empty(t, loaded)

	_, asksTools := factsFor(env.Env{Root: "/", Home: "/Users/someone"}).(systemFacts)
	assert.True(t, asksTools, "the real machine asks its tools")
}

func TestNoFactsAnswersNothing(t *testing.T) {
	var f noFacts

	ctx := context.Background()

	_, ok := f.signature(ctx, "/x")
	assert.False(t, ok)

	_, ok = f.lastUsed(ctx, "/x")
	assert.False(t, ok)

	_, ok = f.elsewhere(ctx)
	assert.False(t, ok)

	_, ok = f.agents(ctx)
	assert.False(t, ok)

	_, ok = f.commands(ctx)
	assert.False(t, ok)
}

// counting counts how often the tools are asked.
type counting struct {
	fake

	sigs, used, searches, lists, listings int
}

func (c *counting) signature(ctx context.Context, bundle string) (signature, bool) {
	c.sigs++

	return c.fake.signature(ctx, bundle)
}

func (c *counting) lastUsed(ctx context.Context, bundle string) (time.Time, bool) {
	c.used++

	return c.fake.lastUsed(ctx, bundle)
}

func (c *counting) elsewhere(ctx context.Context) (map[string][]string, bool) {
	c.searches++

	return c.fake.elsewhere(ctx)
}

func (c *counting) agents(ctx context.Context) (map[string]int, bool) {
	c.lists++

	return c.fake.agents(ctx)
}

func (c *counting) commands(ctx context.Context) (map[string]bool, bool) {
	c.listings++

	return c.fake.commands(ctx)
}

func TestMemoAsksOnceExceptAboutWhatChanges(t *testing.T) {
	c := &counting{}
	m := newMemo(c)
	ctx := context.Background()

	for range 3 {
		m.signature(ctx, "/Applications/A.app")
		m.lastUsed(ctx, "/Applications/A.app")
		m.elsewhere(ctx)
		m.agents(ctx)
		m.commands(ctx)
	}

	m.signature(ctx, "/Applications/B.app")

	assert.Equal(t, 2, c.sigs, "once per bundle")
	assert.Equal(t, 1, c.used)
	assert.Equal(t, 1, c.searches)
	assert.Equal(t, 1, c.listings)
	assert.Equal(t, 3, c.lists, "which agents are loaded is asked every time")

	// An answer that was cut short is not remembered.
	canceled, cancel := context.WithCancel(ctx)
	cancel()

	m.signature(canceled, "/Applications/C.app")
	m.signature(ctx, "/Applications/C.app")
	assert.Equal(t, 4, c.sigs)
}

// TestToolsOfThisMac asks the real tools about a part of macOS. They
// only read. It runs where they exist.
func TestToolsOfThisMac(t *testing.T) {
	const calculator = "/System/Applications/Calculator.app"

	if runtime.GOOS != "darwin" {
		t.Skip("the tools ship with macOS")
	}

	if _, err := os.Stat(calculator); err != nil {
		t.Skip("no Calculator on this system")
	}

	f := systemFacts{home: filepath.Join(t.TempDir(), "home")}
	ctx := context.Background()

	sig, ok := f.signature(ctx, calculator)
	require.True(t, ok, "codesign reads the signature of an application of macOS")
	assert.True(t, sig.platform)
	assert.Empty(t, sig.team)

	_, ok = f.signature(ctx, t.TempDir())
	assert.False(t, ok, "a folder that is not signed has no signature")

	loaded, ok := f.agents(ctx)
	if ok {
		assert.NotContains(t, loaded, "Label", "the header of the table is not an agent")
	}

	// Spotlight may be switched off, and need not know the date.
	f.lastUsed(ctx, calculator)

	if known, ok := f.elsewhere(ctx); ok {
		assert.NotEmpty(t, known)
	}
}

func TestCommandsAreWhatIsInstalledWithoutABundle(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, "tools")

	envtest.Write(t, filepath.Join(bin, "Codex"), 10)
	envtest.Symlink(t, filepath.Join(bin, "Codex"), filepath.Join(bin, "cx"))
	envtest.Mkdir(t, filepath.Join(bin, "not-a-command"))
	envtest.Write(t, filepath.Join(home, ".cargo", "bin", "ripgrep"), 10)
	envtest.Write(t, filepath.Join(home, "elsewhere", "hidden"), 10)

	t.Setenv("PATH", bin+string(os.PathListSeparator)+"."+string(os.PathListSeparator)+filepath.Join(home, "missing"))

	names, ok := systemFacts{home: home}.commands(context.Background())
	require.True(t, ok)

	assert.True(t, names["codex"], "an executable on PATH, lower-cased")
	assert.True(t, names["cx"], "a link to one")
	assert.True(t, names["ripgrep"], "one in a usual folder that PATH does not name")
	assert.False(t, names["not-a-command"], "a folder is not a command")
	assert.False(t, names["hidden"], "nor is what lies outside PATH")

	// Homebrew keeps one folder per formula; a version in the name
	// does not make it another tool.
	cellar := filepath.Join(home, "Cellar")
	envtest.Mkdir(t, filepath.Join(cellar, "python@3.13", "3.13.1"))
	envtest.Mkdir(t, filepath.Join(cellar, "Ripgrep"))
	envtest.Write(t, filepath.Join(cellar, "README"), 10)

	formulae := make(map[string]bool)
	listNames(cellar, true, formulae)

	assert.Equal(t, map[string]bool{"python@3.13": true, "python": true, "ripgrep": true}, formulae)
}
