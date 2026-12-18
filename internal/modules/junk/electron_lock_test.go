package junk

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/env"
	"github.com/adzpm/broom/internal/env/envtest"
	"github.com/adzpm/broom/internal/safedelete"
)

// thisHost is the host name the tests give this Mac.
const thisHost = "studio.local"

// onHost makes hostname answer thisHost for the test.
func onHost(t *testing.T) {
	t.Helper()

	before := hostname
	hostname = func() (string, error) { return thisHost, nil }

	t.Cleanup(func() { hostname = before })
}

// lock puts Chromium's lock into a data folder, a link to target.
func lock(t *testing.T, dir, target string) {
	t.Helper()

	envtest.Symlink(t, target, filepath.Join(dir, singletonLock))
}

// A data folder named unlike its application (Discord PTB keeps
// discordptb) is in use while Chromium's lock in it names a process
// that runs, partitions included, whatever the names. A lock whose
// process is gone (a crash) says nothing; a lock that is a regular
// file, or a link to a path, is not Chromium's and says nothing; one
// taken on another host counts as in use, as Chromium treats it.
func TestElectronCachesOfAnApplicationTheNameDoesNotReveal(t *testing.T) {
	onHost(t)

	const ptb = 4242

	e := envtest.New(t, env.Proc{
		PID: ptb, Path: "/Applications/Discord PTB.app/Contents/MacOS/Discord PTB", Name: "Discord PTB",
		BundleID: "com.hnc.DiscordPTB",
	})

	board := electronApp(t, e, "discordptb")
	fill(t, board, "Code Cache/js")
	lock(t, board, thisHost+"-"+strconv.Itoa(ptb))

	part := filepath.Join(board, "Partitions", "p")
	chromiumProfile(t, part)
	fill(t, part, "GPUCache")

	stale := electronApp(t, e, "Crashed")
	fill(t, stale, "Code Cache/js")
	lock(t, stale, thisHost+"-999999")

	file := electronApp(t, e, "FileLock")
	fill(t, file, "Code Cache/js")
	require.NoError(t, os.WriteFile(filepath.Join(file, singletonLock), []byte(thisHost+"-4242"), 0o644))

	elsewhere := electronApp(t, e, "Elsewhere")
	fill(t, elsewhere, "Code Cache/js")
	lock(t, elsewhere, filepath.Join(e.Root, "outside-4242"))

	other := electronApp(t, e, "OtherHost")
	fill(t, other, "Code Cache/js")
	lock(t, other, "laptop.local-999999")

	findings := electronFindings(t, e)

	for _, label := range []string{"discordptb/Code Cache", "discordptb/Partitions/p/GPUCache"} {
		f := find(t, findings, ruleElectron, label)
		assert.Equal(t, "Discord PTB", f.RunningApp, label)
		assert.False(t, f.Preselected(), label)
	}

	for _, label := range []string{"Crashed/Code Cache", "FileLock/Code Cache", "Elsewhere/Code Cache"} {
		f := find(t, findings, ruleElectron, label)
		assert.Empty(t, f.RunningApp, label)
		assert.True(t, f.Preselected(), label)
	}

	f := find(t, findings, ruleElectron, "OtherHost/Code Cache")
	assert.Equal(t, maybeRunning, f.RunningApp)
	assert.False(t, f.Preselected())

	// The flow asks the rule's function again before its confirmation.
	rule := ruleByID(t, e, ruleElectron)
	running, err := e.Running(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "Discord PTB", rule.HeldBy(filepath.Join(part, "GPUCache"), running.Process))
	assert.Empty(t, rule.HeldBy(filepath.Join(stale, "Code Cache"), running.Process))
	assert.Empty(t, rule.HeldBy(e.HomePath("Library", "Caches", "x"), running.Process), "not below the rule's folder")

	// The lock is read, never followed: its target stays as it was.
	assert.False(t, envtest.Exists(t, filepath.Join(e.Root, "outside-4242")))
}

// executeOne runs one finding through the engine for real, under the
// rule, and returns its result.
func executeOne(t *testing.T, e env.Env, f core.Finding) safedelete.Result {
	t.Helper()

	results, err := safedelete.New(e).Execute(context.Background(), itemsOf(e, []core.Finding{f}), nil)
	require.NoError(t, err)
	require.Len(t, results, 1)

	return results[0]
}

// stamped is a finding of the rule for a path, as a scan would report
// it.
func stamped(t *testing.T, path string) core.Finding {
	t.Helper()

	stamp, err := safedelete.Stamp(path)
	require.NoError(t, err)

	return core.Finding{
		Module: ModuleID, RuleID: ruleElectron, Path: path, Stamp: stamp,
		Risk: core.RiskSafe, Disposal: core.DisposalPermanent, Access: core.AccessFull,
	}
}

// The engine knows the rule's names only; the rule's guard looks again,
// right before removal, at what the scan looked at. A cache's name in a
// folder that is no profile, a regular file of a cache's name, and a
// cache whose profile lost its evidence (or VS Code's folder its User
// folder) after the scan are refused, and stay.
func TestElectronCachesTheEngineRefusesWhatIsNoLongerACache(t *testing.T) {
	e := envtest.New(t)
	as := e.HomePath("Library", "Application Support")

	notProfile := filepath.Join(as, "NotAProfile", "Code Cache")
	envtest.Write(t, filepath.Join(notProfile, "x"), 4096)

	notProfilePart := filepath.Join(as, "NotAProfile", "Partitions", "p", "GPUCache")
	envtest.Write(t, filepath.Join(notProfilePart, "x"), 4096)

	app := electronApp(t, e, "App")
	file := filepath.Join(app, "Code Cache")
	envtest.Write(t, file, 4096)

	gone := electronApp(t, e, "Gone")
	fill(t, gone, "GPUCache")

	code := electronApp(t, e, "Code")
	envtest.Mkdir(t, filepath.Join(code, "User"))
	fill(t, code, "CachedData/abc")

	part := filepath.Join(electronApp(t, e, "Parted"), "Partitions", "p")
	chromiumProfile(t, part)
	fill(t, part, "GPUCache")

	findings := electronFindings(t, e)
	scanned := map[string]core.Finding{}

	for _, f := range findings {
		scanned[f.Label()] = f
	}

	require.Contains(t, scanned, "Gone/GPUCache")
	require.Contains(t, scanned, "Code/CachedData")
	require.Contains(t, scanned, "Parted/Partitions/p/GPUCache")
	assert.NotContains(t, scanned, "App/Code Cache", "a file is not listed")

	// The evidence goes after the scan.
	require.NoError(t, os.Remove(filepath.Join(gone, "Network Persistent State")))
	require.NoError(t, os.Remove(filepath.Join(code, "User")))
	require.NoError(t, os.Remove(filepath.Join(part, "Preferences")))

	for _, f := range []core.Finding{
		stamped(t, notProfile), stamped(t, notProfilePart), stamped(t, file),
		scanned["Gone/GPUCache"], scanned["Code/CachedData"], scanned["Parted/Partitions/p/GPUCache"],
	} {
		r := executeOne(t, e, f)
		require.ErrorIs(t, r.Err, safedelete.ErrGuard, f.Path)
		assert.Equal(t, safedelete.OutcomeRefused, r.Outcome, f.Path)
		assert.True(t, envtest.Exists(t, f.Path), "%s stays", f.Path)
	}

	// A cache whose evidence stands goes.
	fill(t, gone, "Code Cache")
	chromiumProfile(t, gone)

	r := executeOne(t, e, find(t, electronFindings(t, e), ruleElectron, "Gone/Code Cache"))
	require.NoError(t, r.Err)
	assert.Equal(t, safedelete.OutcomeRemoved, r.Outcome)
}

// The guard compares names as the folders' listings spell them: on a
// volume that ignores the letter case, a finding spelled "Code Cache"
// would reach a folder named "code cache".
func TestElectronCachesTheGuardComparesTheListedNames(t *testing.T) {
	e := envtest.New(t)
	as := e.HomePath("Library", "Application Support")

	app := electronApp(t, e, "App")
	fill(t, app, "code cache")
	fill(t, app, "GPUCache")

	assert.False(t, isCache(as, filepath.Join(app, "Code Cache")))
	assert.False(t, isCache(as, filepath.Join(as, "app", "GPUCache")), "the data folder's name as listed")
	assert.True(t, isCache(as, filepath.Join(app, "GPUCache")))
	assert.False(t, isCache(as, filepath.Join(app, "GPUCache", "data_0")), "inside a cache")
	assert.False(t, isCache(as, app), "the profile")
	assert.False(t, isCache(as, filepath.Join(app, "Partitions")))
	assert.False(t, isCache(as, e.HomePath("Library", "Caches", "GPUCache")), "outside")
}

// What the scan does not take, besides the profile's own data: a
// regular file of a cache's name, a link inside Partitions, and the
// caches of the data folder alone (the GPU process's, VS Code's) when
// they are found in a partition.
func TestElectronCachesWhatIsNotAFolderOfTheProfile(t *testing.T) {
	e := envtest.New(t)

	app := electronApp(t, e, "App")
	envtest.Mkdir(t, filepath.Join(app, "User"))
	envtest.Write(t, filepath.Join(app, "Code Cache"), 4096)
	envtest.Write(t, filepath.Join(app, "GPUCache"), 4096)
	envtest.Write(t, filepath.Join(app, "Cache", "Cache_Data"), 4096)

	outside := filepath.Join(e.Root, "outside")
	chromiumProfile(t, outside)
	fill(t, outside, "Code Cache", "GPUCache")
	envtest.Symlink(t, outside, filepath.Join(app, "Partitions", "linked"))

	part := filepath.Join(app, "Partitions", "p")
	chromiumProfile(t, part)
	envtest.Mkdir(t, filepath.Join(part, "User"))
	fill(t, part, append(append([]string{"Code Cache"}, sessionCaches...), codeCaches...)...)

	assert.Equal(t, []string{"App/Partitions/p/Code Cache"}, labels(electronFindings(t, e)))
}

// A folder the scan cannot read: a data folder or its Partitions is
// passed over without a word (nothing says what it holds, so there is
// nothing to list); a Cache folder that cannot be read hides its
// Cache_Data the same way; a cache folder that cannot be read is
// listed as such, and cannot be selected.
func TestElectronCachesInFoldersTheScanCannotRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}

	e := envtest.New(t)

	closed := electronApp(t, e, "Closed")
	fill(t, closed, "Code Cache")

	app := electronApp(t, e, "App")
	fill(t, app, "Code Cache", "Cache/Cache_Data", "GPUCache/x")

	part := filepath.Join(app, "Partitions", "p")
	chromiumProfile(t, part)
	fill(t, part, "Code Cache")

	shut := []string{closed, filepath.Join(app, "Partitions"), filepath.Join(app, "Cache"), filepath.Join(app, "GPUCache")}
	for _, dir := range shut {
		require.NoError(t, os.Chmod(dir, 0))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	}

	findings := electronFindings(t, e)
	assert.ElementsMatch(t, []string{"App/Code Cache", "App/GPUCache"}, labels(findings))

	gpu := find(t, findings, ruleElectron, "App/GPUCache")
	assert.Equal(t, core.AccessNone, gpu.Access)
	assert.False(t, gpu.Selectable())
	assert.False(t, gpu.Preselected())
}

// A cache on another volume than Application Support, or below a
// folder that is, would be refused by the engine: it is not offered.
func TestElectronCachesOnAnotherVolumeAreNotListed(t *testing.T) {
	e := envtest.New(t)

	app := electronApp(t, e, "App")
	fill(t, app, "Code Cache", "GPUCache", "Cache/Cache_Data")

	mounted := electronApp(t, e, "Mounted")
	fill(t, mounted, "Code Cache")

	other := map[string]bool{
		filepath.Join(app, "GPUCache"): true, // a volume mounted on the cache
		filepath.Join(app, "Cache"):    true, // one above it
		mounted:                        true, // the whole data folder
	}

	before := lstat

	t.Cleanup(func() { lstat = before })

	lstat = func(path string, st *unix.Stat_t) error {
		err := unix.Lstat(path, st)
		if other[path] {
			st.Dev++
		}

		return err
	}

	assert.Equal(t, []string{"App/Code Cache"}, labels(electronFindings(t, e)))
}
