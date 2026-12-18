package junk

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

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
// chrome/common/chrome_constants.h; Electron writes them in each of its
// profiles as well. A folder with both, as regular files, is a profile.
const (
	markPreferences = "Preferences"
	markNetwork     = "Network Persistent State"
)

// codeUser is the folder of VS Code's settings in its data folder
// (appSettingsHome, src/vs/platform/environment/common/environmentService.ts):
// it tells VS Code and the editors built on it from other Electron
// applications.
const codeUser = "User"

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
			"~/Library/Application Support: downloaded pages and images, compiled scripts, graphics shaders. "+
			"Applications rebuild them when needed.")
	s.catchAll = true
	// The data folder is named after the application, as Electron names
	// it (app.getPath("userData")): the name tells whether it runs.
	s.OwnerByName = true
	s.OwnerFolder = func(path string) string { return firstName(root, path) }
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

	var out []candidate

	add := func(dir string, names []string) {
		for _, p := range cacheDirs(dir, names) {
			out = append(out, candidate{spec: s, path: p, name: label(root, p)})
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

		if !isDirEntry(listing, partitions) {
			continue
		}

		parts, err := os.ReadDir(filepath.Join(dir, partitions))
		if err != nil {
			continue
		}

		for _, part := range parts {
			if !part.IsDir() {
				continue
			}

			if p := filepath.Join(dir, partitions, part.Name()); isProfile(p) {
				add(p, profileCaches)
			}
		}
	}

	return out
}

// profile reads dir and reports whether it is a Chromium profile: it
// holds both marks, as regular files. Names are compared exactly, as
// they are on disk: on a volume that ignores the letter case, a file
// "preferences" would answer to a look for "Preferences".
func profile(dir string) ([]fs.DirEntry, bool) {
	listing, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}

	return listing, isFileEntry(listing, markPreferences) && isFileEntry(listing, markNetwork)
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
