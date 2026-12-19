package junk

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/adzpm/broom/internal/core"
	"github.com/adzpm/broom/internal/safedelete"
)

// ruleElectron lists the caches Chromium keeps for Electron
// applications in ~/Library/Application Support.
const ruleElectron = "electron-caches"

// An Electron application keeps what Chromium writes for it in its data
// folder, ~/Library/Application Support/<application>: that folder is
// Chromium's data folder and the profile of the default session at
// once, and Partitions/<name> in it is the profile of every other
// session that keeps its data on disk. Beside the caches, a profile
// holds what does not come back: cookies, Local Storage, IndexedDB,
// Session Storage, service workers and their CacheStorage, the
// application's own files. The rule takes only folders of the exact
// names below, never a profile or anything else in one, and only in a
// folder that Chromium's own files show to be a profile.
//
// Where each name comes from, in Chromium's source (chromium/chromium),
// Electron's (electron/electron) and VS Code's (microsoft/vscode):
//
//   - Cache/Cache_Data: the HTTP cache, kCacheDataDirectoryName below
//     the cache folder (content/browser/network_service_instance_impl.h),
//     which Electron puts at <profile>/Cache
//     (shell/browser/net/network_context_service.cc). Only Cache_Data
//     is taken, not Cache: a bare folder named Cache means nothing.
//   - Code Cache: the code cache of V8 and WebAssembly
//     (content/browser/storage_partition_impl.cc).
//   - GPUCache, DawnWebGPUCache, DawnGraphiteCache, and DawnCache, the
//     name of the WebGPU cache before Chromium 124: the GPU disk caches
//     of a profile (gpu/ipc/common/gpu_disk_cache_type.cc).
//
// All of these are what Chromium clears as "Cached images and files"
// (BrowsingDataRemover::DATA_TYPE_CACHE: the HTTP cache, the code
// caches and the shader cache, in
// content/browser/browsing_data/browsing_data_remover_impl.cc), and
// it makes them again when it finds them missing.
var profileCaches = []string{
	"Cache/Cache_Data", "Code Cache", "GPUCache", "DawnCache", "DawnGraphiteCache", "DawnWebGPUCache",
}

// sessionCaches are the shader caches of the GPU process, which
// Electron keeps in the application's data folder, not in a partition
// (ElectronBrowserClient::GetShaderDiskCacheDirectory and its
// siblings, in shell/browser/electron_browser_client.cc; Chrome names
// them the same, in its user data folder).
var sessionCaches = []string{"ShaderCache", "GrShaderCache", "GraphiteDawnCache", "GPUPersistentCache"}

// codeCaches are VS Code's own, kept by it and by the editors built on
// it (Cursor, VSCodium): CachedData holds the compiled code of the
// editor's scripts, one folder per release (src/mainImpl.ts), and the
// editor removes the old ones itself (CodeCacheCleaner); in
// CachedExtensionVSIXs it keeps the last extensions it downloaded,
// twenty at most (extensionsDownloadLocation, ExtensionsDownloader),
// and downloads one again when it needs it.
var codeCaches = []string{"CachedData", "CachedExtensionVSIXs"}

// Files Chromium writes in every profile: the preferences of the
// profile (kPreferencesFilename) and what the network service learned
// of the servers it spoke to (kNetworkPersistentStateFilename), both in
// chrome/common/chrome_constants.h. Electron writes the preferences in
// the profile folder itself (ElectronBrowserContext::InitPrefs). The
// network service keeps its file in its data folder, which Electron
// and Chrome give as <profile>/Network, with the profile folder itself
// as the place of the data before a migration
// (NetworkContextService::ConfigureNetworkContextParams): the data
// stays in the profile folder until a migration is asked for, and on
// macOS Chromium asks for it by default from Chromium 161
// (kTriggerNetworkDataMigration, content/public/common/content_features.cc).
// The migration copies the network files into Network, writes
// Network/NetworkDataMigrated, and then deletes them from the profile
// folder (MaybeGrantSandboxAccessToNetworkContextData,
// content/browser/network_sandbox.cc); a new profile has them in
// Network only. A folder with the preferences, and the network file in
// either place, each a regular file, is a profile.
const (
	markPreferences = "Preferences"
	markNetwork     = "Network Persistent State"
	// networkData is the network service's data folder in a profile
	// (kNetworkDataDirname).
	networkData = "Network"
)

// codeUser is the folder of VS Code's settings in its data folder
// (appSettingsHome, src/vs/platform/environment/common/environmentService.ts):
// it tells VS Code and the editors built on it from other Electron
// applications.
const codeUser = "User"

// singletonLock is the lock Chromium's process singleton keeps in the
// data folder while the application runs (kSingletonLockFilename,
// chrome/common/chrome_constants.h; ProcessSingleton::Create in
// chrome/browser/process_singleton_posix.cc): a symbolic link whose
// target is no file but "<host>-<pid>", the host name and the id of the
// process that holds it (process_singleton_lock_posix.cc). It goes when
// the application quits; after a crash it stays, and the next start
// removes it when no process of that id runs. Chrome takes the lock
// always, an Electron application when it asks for a single instance
// (app.requestSingleInstanceLock, shell/browser/api/electron_api_app.cc).
const singletonLock = "SingletonLock"

// errNotCache: right before removal, what the scan found is no longer
// a cache folder of a Chromium profile.
var errNotCache = errors.New("it is no longer a cache folder of a Chromium profile")

// partitions holds the profiles of an Electron application's other
// sessions (ElectronBrowserContext, shell/browser/electron_browser_context.cc).
const partitions = "Partitions"

// electron adds the rule over the caches of Electron applications.
// Every folder of ~/Library/Application Support that is a Chromium
// profile is looked into, whatever its application; the folders of the
// browsers broom knows are their rules' own, and are left out.
func (b *builder) electron() {
	root := b.env.HomePath("Library", "Application Support")

	s := safe(ruleElectron, "Electron application caches", catSystem,
		"Caches of Electron applications (Slack, VS Code, Discord and others) in "+
			"~/Library/Application Support: downloaded pages and images, compiled scripts, graphics shaders, "+
			"and the extension packages VS Code downloaded. Applications rebuild them, or download them again, "+
			"when needed.")
	s.catchAll = true
	// The caches of an application held back out of caution (keptApps)
	// are listed, not selected, as its folder in ~/Library/Caches is:
	// known by its data folder, the first below root.
	s.keep = func(path string) string { return keptAppFolder(firstName(root, path)) }
	// The data folder is named after the application, as Electron names
	// it (app.getPath("userData")): the name tells whether it runs.
	s.OwnerByName = true
	s.OwnerFolder = func(path string) string { return firstName(root, path) }
	// Not every data folder is named like its application (Discord PTB
	// keeps discordptb): Chromium's lock says what the name does not.
	s.HeldBy = func(path string, process func(int) (string, bool)) string {
		if !strings.HasPrefix(path, root+string(filepath.Separator)) {
			return ""
		}

		return lockHolder(filepath.Join(root, firstName(root, path)), process)
	}
	// The engine knows the names; the guard looks again, right before
	// removal, at what the scan looked at.
	s.list = func(s *spec) []candidate {
		if !realDir(b.env.Home, root) {
			return nil
		}

		return electronCaches(s, root)
	}

	targets := make([]target, 0, 2*len(profileCaches)+len(sessionCaches)+len(codeCaches))

	for _, name := range profileCaches {
		targets = append(targets,
			target{root: root, pattern: "*/" + name},
			target{root: root, pattern: "*/" + partitions + "/*/" + name})
	}

	for _, name := range append(append([]string{}, sessionCaches...), codeCaches...) {
		targets = append(targets, target{root: root, pattern: "*/" + name})
	}

	s.Guard = func(_ context.Context, f core.Finding) error {
		if !isCache(root, f.Path) {
			return errNotCache
		}

		return nil
	}

	b.add(s, targets...)

	// Application Support is not a folder that gets emptied: the caches
	// in it are.
	added := &b.specs[len(b.specs)-1]
	for i := range added.Roots {
		added.Roots[i].Scattered = true
	}
}

// firstName is the name of the folder of root that path lies in.
func firstName(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return filepath.Base(path)
	}

	first, _, _ := strings.Cut(rel, string(filepath.Separator))

	return first
}

// electronCaches lists the caches in every profile of the folders of
// root: the application's data folder, when it is a profile, and its
// partitions that are. Only real folders are entered and taken: a
// symbolic link is not followed, wherever it is.
func electronCaches(s *spec, root string) []candidate {
	apps, err := os.ReadDir(root)
	if err != nil {
		return nil
	}

	var (
		out []candidate
		top unix.Stat_t
	)

	if lstat(root, &top) != nil {
		return nil
	}

	add := func(dir string, names []string) {
		for _, p := range cacheDirs(dir, names) {
			// The engine refuses what lies on another volume than
			// Application Support: it is not offered.
			if sameVolume(root, p, &top) {
				out = append(out, candidate{spec: s, path: p, name: label(root, p)})
			}
		}
	}

	for _, app := range apps {
		if !app.IsDir() || safedelete.ProtectedName(app.Name()) {
			continue
		}

		dir := filepath.Join(root, app.Name())

		listing, ok := profile(dir)
		if !ok {
			continue
		}

		add(dir, profileCaches)
		add(dir, sessionCaches)

		if isDirEntry(listing, codeUser) {
			add(dir, codeCaches)
		}

		if isDirEntry(listing, partitions) {
			for _, p := range partitionProfiles(filepath.Join(dir, partitions)) {
				add(p, profileCaches)
			}
		}
	}

	return out
}

// partitionProfiles lists the folders in dir, an application's
// Partitions, that are real folders and Chromium profiles.
func partitionProfiles(dir string) []string {
	parts, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var out []string

	for _, part := range parts {
		if !part.IsDir() {
			continue
		}

		if p := filepath.Join(dir, part.Name()); isProfile(p) {
			out = append(out, p)
		}
	}

	return out
}

// profile reads dir and reports whether it is a Chromium profile: it
// holds the preferences as a regular file, and the network file as a
// regular file either beside them or in the real folder Network (not a
// link to one), as before and after the network service's migration;
// in the middle of one, or after one that stopped half way, it is in
// both. Names are compared exactly, as they are on disk: on a volume
// that ignores the letter case, a file "preferences" would answer to a
// look for "Preferences".
func profile(dir string) ([]fs.DirEntry, bool) {
	listing, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}

	return listing, isFileEntry(listing, markPreferences) && hasNetworkState(dir, listing)
}

// hasNetworkState reports whether the profile dir, whose listing is
// given, holds the network service's file in one of its two places.
func hasNetworkState(dir string, listing []fs.DirEntry) bool {
	if isFileEntry(listing, markNetwork) {
		return true
	}

	if !isDirEntry(listing, networkData) {
		return false
	}

	inside, err := os.ReadDir(filepath.Join(dir, networkData))

	return err == nil && isFileEntry(inside, markNetwork)
}

func isProfile(dir string) bool {
	_, ok := profile(dir)

	return ok
}

// cacheDirs returns the folders of the names (one or more levels,
// separated by "/") that are in dir, each level a real folder of
// exactly that name.
func cacheDirs(dir string, names []string) []string {
	listings := map[string][]fs.DirEntry{}

	read := func(d string) []fs.DirEntry {
		if l, ok := listings[d]; ok {
			return l
		}

		l, _ := os.ReadDir(d)
		listings[d] = l

		return l
	}

	var out []string

	for _, name := range names {
		at := dir
		found := true

		for part := range strings.SplitSeq(name, "/") {
			if !isDirEntry(read(at), part) {
				found = false

				break
			}

			at = filepath.Join(at, part)
		}

		if found {
			out = append(out, at)
		}
	}

	return out
}

// isDirEntry reports whether the listing has a real folder (not a
// link to one) of exactly that name.
func isDirEntry(listing []fs.DirEntry, name string) bool {
	for _, e := range listing {
		if e.Name() == name {
			return e.Type() == fs.ModeDir
		}
	}

	return false
}

// isFileEntry reports whether the listing has a regular file (not a
// link to one) of exactly that name.
func isFileEntry(listing []fs.DirEntry, name string) bool {
	for _, e := range listing {
		if e.Name() == name {
			return e.Type().IsRegular()
		}
	}

	return false
}

// sameVolume reports whether every folder from root down to path is on
// the device of top, root's.
func sameVolume(root, path string, top *unix.Stat_t) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}

	at := root

	for comp := range strings.SplitSeq(rel, string(filepath.Separator)) {
		at = filepath.Join(at, comp)

		var st unix.Stat_t
		if lstat(at, &st) != nil || st.Dev != top.Dev {
			return false
		}
	}

	return true
}

// lockHolder names the process that holds Chromium's lock in the data
// folder dir: the link is read, never followed. A lock whose process
// runs names it, whatever the process is now: one whose id went to
// another process after a crash counts as well, which errs toward in
// use. A lock taken on another host (a home folder shared over the
// network) counts as in use, as Chromium itself treats it. A lock
// that is not a link, or whose target is not "<host>-<pid>", says
// nothing, and neither does one of this host whose process is gone.
func lockHolder(dir string, process func(int) (string, bool)) string {
	lock := filepath.Join(dir, singletonLock)

	info, err := os.Lstat(lock)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return ""
	}

	target, err := os.Readlink(lock)
	if err != nil {
		return ""
	}

	i := strings.LastIndexByte(target, '-')
	if i <= 0 || strings.ContainsRune(target[:i], '/') {
		return ""
	}

	host := target[:i]

	pid, err := strconv.Atoi(target[i+1:])
	if err != nil || pid <= 0 {
		return ""
	}

	if name, ok := process(pid); ok {
		return name
	}

	if here, err := hostname(); err != nil || host != here {
		return maybeRunning
	}

	return ""
}

// hostname is the host name Chromium writes in its lock
// (net::GetHostName, gethostname). A test replaces it.
var hostname = os.Hostname

// isCache looks again at what the scan looked at for an entry: every
// folder from root down to it is a real folder of exactly its name, the
// profile it is in holds both of Chromium's files, the data folder
// above a partition is a profile too, and VS Code's folders have its
// User folder beside them.
func isCache(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}

	first, below, ok := strings.Cut(rel, string(filepath.Separator))
	if !ok || below == "" {
		return false
	}

	top, err := os.ReadDir(root)
	if err != nil || !isDirEntry(top, first) {
		return false
	}

	app := filepath.Join(root, first)

	listing, ok := profile(app)
	if !ok {
		return false
	}

	rest := strings.Split(below, string(filepath.Separator))
	if rest[0] == partitions {
		return isPartitionCache(app, listing, rest[1:])
	}

	names := append(slices.Clone(profileCaches), sessionCaches...)

	if isDirEntry(listing, codeUser) {
		names = append(names, codeCaches...)
	}

	return isCacheIn(app, names, rest)
}

// isPartitionCache is isCache for an entry in a partition of the data
// folder app, whose listing is given: rest is the partition's name and
// the cache's.
func isPartitionCache(app string, listing []fs.DirEntry, rest []string) bool {
	if len(rest) < 2 || !isDirEntry(listing, partitions) {
		return false
	}

	parts, err := os.ReadDir(filepath.Join(app, partitions))
	if err != nil || !isDirEntry(parts, rest[0]) {
		return false
	}

	dir := filepath.Join(app, partitions, rest[0])

	return isProfile(dir) && isCacheIn(dir, profileCaches, rest[1:])
}

// isCacheIn reports whether rest names one of the names in dir, each
// level a real folder of exactly its listed name.
func isCacheIn(dir string, names, rest []string) bool {
	name := strings.Join(rest, "/")

	return slices.Contains(names, name) && len(cacheDirs(dir, []string{name})) == 1
}
