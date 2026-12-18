package bench

import (
	"fmt"
	"io"
	"math/rand/v2"
	"path"
	"slices"
	"strconv"
	"strings"
)

// The shapes: how the files of an item lie below its folder.

// single: the item is one file.
func single(_ *rand.Rand, n int) []string {
	if n == 0 {
		return nil
	}

	return []string{""}
}

// flat: every file in the folder itself, named by the format and its number
// (Chrome's Cache_Data holds tens of thousands of f_xxxxxx files).
func flat(format string) shape {
	return func(_ *rand.Rand, n int) []string {
		names := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf(format, i+1)
		}

		return names
	}
}

// hashed: files named by a hash, below one or two levels of folders named
// by its first hex digits (npm's _cacache, Go's build cache, pnpm's store).
func hashed(levels int, suffix string) shape {
	return func(r *rand.Rand, n int) []string {
		names := make([]string, n)
		for i := range names {
			h := fmt.Sprintf("%016x%016x%08x", r.Uint64(), r.Uint64(), i)
			parts := make([]string, 0, levels+1)

			for l := range levels {
				parts = append(parts, h[2*l:2*l+2])
			}

			names[i] = path.Join(append(parts, h[2*levels:]+suffix)...)
		}

		return names
	}
}

var words = []string{
	"core", "util", "parser", "lexer", "render", "net", "http", "io", "fs", "sync",
	"crypto", "codec", "image", "font", "layout", "style", "event", "store", "cache", "log",
	"auth", "config", "schema", "query", "index", "graph", "tree", "list", "map", "set",
	"stream", "buffer", "worker", "pool", "queue", "timer", "math", "color", "text", "path",
}

// tree: files in nested folders of fanout entries each, perDir files a
// folder, named from a word list, with the extensions given in turn.
func tree(fanout, perDir int, exts ...string) shape {
	return func(r *rand.Rand, n int) []string {
		names := make([]string, n)
		for i := range names {
			k := i/perDir + 1 // files lie in folders, not in the item's own

			var parts []string

			for k > 0 && fanout > 1 {
				parts = append(parts, fmt.Sprintf("%s%d", words[(k%fanout+len(parts)*7)%len(words)], k%fanout))
				k /= fanout
			}

			ext := exts[i%len(exts)]
			parts = append(parts, fmt.Sprintf("%s_%d%s", words[r.IntN(len(words))], i, ext))
			names[i] = path.Join(parts...)
		}

		return names
	}
}

// part is a share of an item's files below a subfolder.
type part struct {
	sub   string
	share float64
	shape shape
}

// split lays the files out over parts by their shares; the last one takes
// what rounding leaves.
func split(parts ...part) shape {
	return func(r *rand.Rand, n int) []string {
		var names []string

		left := n
		for i, p := range parts {
			k := int(float64(n) * p.share)
			if i == len(parts)-1 {
				k = left
			}

			k = min(k, left)
			left -= k

			for _, name := range p.shape(r, k) {
				names = append(names, path.Join(p.sub, name))
			}
		}

		return names
	}
}

// nodeModules: packages of about thirty files each, some scoped, some with
// their own node_modules, each with its package.json.
func nodeModules() shape {
	return func(r *rand.Rand, n int) []string {
		var names []string

		for pkg := 0; len(names) < n; pkg++ {
			name := fmt.Sprintf("%s-%s", words[pkg%len(words)], words[(pkg/len(words)+3)%len(words)])
			if pkg >= len(words) {
				name = fmt.Sprintf("%s%d", name, pkg/len(words))
			}

			switch {
			case pkg%9 == 4:
				name = "@types/" + name
			case pkg%9 == 7:
				name = "@babel/" + name
			case pkg%17 == 5:
				name = fmt.Sprintf("%s-%s/node_modules/%s", words[(pkg+1)%len(words)], words[(pkg+11)%len(words)], name)
			}

			files := 10 + r.IntN(40)

			names = append(names, name+"/package.json", name+"/README.md", name+"/LICENSE")

			for f := 3; f < files && len(names) < n; f++ {
				dir := []string{"lib", "dist", "dist/esm", "dist/cjs", "src"}[f%5]
				ext := []string{".js", ".js", ".d.ts", ".js.map", ".mjs", ".cjs"}[f%6]
				names = append(names, fmt.Sprintf("%s/%s/%s%d%s", name, dir, words[(f*3+pkg)%len(words)], f, ext))
			}
		}

		return names[:n]
	}
}

// sitePackages: a Python virtual environment's packages.
func sitePackages() shape {
	return func(r *rand.Rand, n int) []string {
		var names []string

		for pkg := 0; len(names) < n; pkg++ {
			name := fmt.Sprintf("%s_%s", words[pkg%len(words)], words[(pkg+5)%len(words)])
			if pkg >= len(words) {
				name += strconv.Itoa(pkg / len(words))
			}

			base := "lib/python3.13/site-packages/"
			names = append(names,
				base+name+"/__init__.py",
				base+name+"-1."+strconv.Itoa(pkg%10)+".0.dist-info/METADATA",
				base+name+"-1."+strconv.Itoa(pkg%10)+".0.dist-info/RECORD")

			files := 8 + r.IntN(50)
			for f := 3; f < files && len(names) < n; f++ {
				if f%3 == 0 {
					names = append(names, fmt.Sprintf("%s%s/__pycache__/%s%d.cpython-313.pyc", base, name, words[f%len(words)], f))
				} else {
					names = append(names, fmt.Sprintf("%s%s/%s%d.py", base, name, words[f%len(words)], f))
				}
			}
		}

		return names[:n]
	}
}

const cachedirTag = "Signature: 8a477f597d28d172789f06886806bc55\n" +
	"# This file is a cache directory tag created by cargo.\n"

// The projects below ~/Projects: kind, name, age in days, and the size of
// their build folders.
type project struct {
	name string
	kind string // node, next, rust, python, gradle, ios, go
	age  int    // days since the last change
	// files and mb of the main dependency or build folder
	files int
	mb    float64
}

var projects = []project{
	{"shop-web", "next", 3, 14000, 260},
	{"admin-panel", "node", 45, 9000, 140},
	{"landing-2025", "node", 380, 7000, 95},
	{"design-system", "node", 120, 12000, 180},
	{"chat-widget", "node", 610, 6000, 80},
	{"api-gateway", "node", 2, 8000, 120},
	{"docs-site", "next", 230, 11000, 170},
	{"mobile-backend", "node", 90, 9000, 130},
	{"cli-tools", "node", 520, 5000, 60},
	{"blog", "next", 700, 9000, 150},
	{"extension", "node", 300, 6000, 85},
	{"monorepo-experiments", "node", 160, 16000, 240},
	{"ray-tracer", "rust", 5, 3500, 900},
	{"log-shipper", "rust", 200, 4000, 1100},
	{"wasm-game", "rust", 450, 3000, 700},
	{"kv-store", "rust", 75, 3500, 800},
	{"ml-notebooks", "python", 40, 4500, 420},
	{"scraper", "python", 330, 3000, 160},
	{"data-pipeline", "python", 140, 4000, 260},
	{"django-site", "python", 560, 3500, 180},
	{"android-app", "gradle", 210, 2500, 300},
	{"kotlin-service", "gradle", 95, 2000, 200},
	{"ios-app", "ios", 60, 3000, 220},
	{"watch-app", "ios", 400, 2000, 120},
	{"go-service", "go", 30, 0, 0},
	{"dotfiles-tool", "go", 250, 0, 0},
}

func projectSpecs() []spec {
	var specs []spec

	for _, p := range projects {
		dir := "~/Projects/" + p.name

		ageMin, ageMax := p.age, p.age+30
		if p.age < 7 {
			ageMax = p.age // a project worked on this week is all recent
		}

		src := spec{group: "project", kind: "project source", path: dir, files: 120, mb: 3,
			ageMin: ageMin, ageMax: ageMax, fixed: map[string]string{"README.md": "# " + p.name + "\n"}}

		add := func(kind, sub string, files int, mb float64, sh shape, fixed map[string]string) {
			specs = append(specs, spec{group: "artifact", kind: kind, path: dir + "/" + sub, files: files, mb: mb,
				shape: sh, ageMin: ageMin, ageMax: ageMax, fixed: fixed})
		}

		switch p.kind {
		case "node", "next":
			src.fixed["package.json"] = fmt.Sprintf("{\n  \"name\": %q,\n  \"private\": true,\n  \"version\": \"1.0.0\"\n}\n",
				p.name)
			src.fixed[".gitignore"] = "node_modules/\ndist/\n.next/\ncoverage/\n"
			// npm's lockfile, and the record npm keeps in node_modules of
			// what it installed (Mole keeps a node_modules without both).
			src.fixed["package-lock.json"] = fmt.Sprintf("{\n  \"name\": %q,\n  \"lockfileVersion\": 3\n}\n", p.name)
			src.shape = tree(6, 12, ".ts", ".tsx", ".css", ".json")
			specs = append(specs, src)

			add("node_modules", "node_modules", p.files, p.mb, nodeModules(),
				map[string]string{".package-lock.json": fmt.Sprintf("{\n  \"name\": %q,\n  \"lockfileVersion\": 3\n}\n", p.name)})

			if p.kind == "next" {
				add(".next", ".next", p.files/8, p.mb/4, split(
					part{"cache/webpack/client-production", 0.6, hashed(0, ".pack")},
					part{"server/app", 0.2, tree(4, 10, ".js", ".js.nft.json")},
					part{"static/chunks", 0.2, hashed(0, ".js")}), nil)
			} else {
				add("dist", "dist", 60, p.mb/20, tree(3, 20, ".js", ".js.map", ".css"), nil)
			}
		case "rust":
			src.fixed["Cargo.toml"] = fmt.Sprintf("[package]\nname = %q\nversion = \"0.1.0\"\nedition = \"2024\"\n", p.name)
			src.fixed[".gitignore"] = "/target\n"
			src.shape = tree(4, 15, ".rs")
			specs = append(specs, src)

			add("target", "target", p.files, p.mb, split(
				part{"debug/deps", 0.45, flat("lib%05d.rlib")},
				part{"debug/build", 0.15, tree(8, 6, ".o", ".rs", "")},
				part{"debug/.fingerprint", 0.2, tree(10, 4, ".json", "")},
				part{"debug/incremental", 0.2, tree(10, 12, ".o", ".bin")},
			), map[string]string{"CACHEDIR.TAG": cachedirTag, ".rustc_info.json": "{}\n"})
		case "python":
			src.fixed["pyproject.toml"] = fmt.Sprintf("[project]\nname = %q\nversion = \"0.1.0\"\n", p.name)
			src.fixed[".gitignore"] = ".venv/\n__pycache__/\n.pytest_cache/\n"
			src.shape = tree(4, 10, ".py")
			specs = append(specs, src)

			add(".venv", ".venv", p.files, p.mb, sitePackages(),
				map[string]string{"pyvenv.cfg": "home = /opt/homebrew/bin\n" +
					"include-system-site-packages = false\nversion = 3.13.1\n"})
			add("__pycache__", "src/__pycache__", 40, 1, flat("module%d.cpython-313.pyc"), nil)
		case "gradle":
			src.fixed["build.gradle.kts"] = "plugins { kotlin(\"jvm\") version \"2.3.0\" }\n"
			src.fixed["settings.gradle.kts"] = fmt.Sprintf("rootProject.name = %q\n", p.name)
			src.fixed[".gitignore"] = "build/\n.gradle/\n"
			src.shape = tree(4, 12, ".kt")
			specs = append(specs, src)

			add("build (Gradle)", "build", p.files, p.mb, tree(6, 20, ".class", ".jar", ".bin"), nil)
			add(".gradle", ".gradle", p.files/5, p.mb/8, tree(4, 15, ".bin", ".lock"), nil)
		case "ios":
			src.fixed["Podfile"] = "platform :ios, '18.0'\ntarget 'App' do\n  use_frameworks!\nend\n"
			src.fixed["Podfile.lock"] = "PODFILE CHECKSUM: 0\n"
			src.fixed[".gitignore"] = "Pods/\n"
			src.fixed["App.xcodeproj/project.pbxproj"] = "// !$*UTF8*$!\n{}\n"
			src.shape = tree(4, 12, ".swift")
			specs = append(specs, src)

			add("Pods", "Pods", p.files, p.mb, tree(5, 25, ".m", ".h", ".swift", ".modulemap"), nil)
		case "go":
			src.fixed["go.mod"] = "module example.com/" + p.name + "\n\ngo 1.25\n"
			src.fixed[".gitignore"] = "/bin\n"
			src.shape = tree(4, 10, ".go")
			specs = append(specs, src)
		}
	}

	return specs
}

// The applications: a bundle each in /Applications, and what each left in
// the Library; then what applications removed long ago left behind.
type app struct {
	name, id  string
	sandboxed bool
	mb        float64
}

var installedApps = []app{
	{"Lumen Notes", "com.lumensoft.LumenNotes", false, 180},
	{"Quarry", "io.quarrydb.Quarry", false, 240},
	{"Fernweh Maps", "de.fernweh.Maps", true, 150},
	{"Kiln", "app.kiln.Kiln", false, 320},
	{"Ledgerly", "com.ledgerly.mac", true, 90},
	{"Sparrowhawk Mail", "com.sparrowhawk.mail", false, 200},
	{"Tessellate", "net.tessellate.Tessellate", false, 130},
	{"Morrow Player", "com.morrow.player", false, 110},
}

var removedApps = []app{
	{"Gone Painter", "com.gonesoft.Painter", false, 0},
	{"Brightline VPN", "io.brightline.vpn", false, 0},
	{"Postbox Legacy", "com.postboxlegacy.mail", true, 0},
	{"Tinker IDE", "dev.tinker.ide", false, 0},
	{"Snapgrid", "com.snapgrid.mac", false, 0},
	{"Voxel Studio", "com.voxelstudio.app", true, 0},
}

func infoPlist(a app) string {
	exe := strings.ReplaceAll(a.name, " ", "")

	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleExecutable</key><string>` + exe + `</string>
	<key>CFBundleIdentifier</key><string>` + a.id + `</string>
	<key>CFBundleName</key><string>` + a.name + `</string>
	<key>CFBundleDisplayName</key><string>` + a.name + `</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>2.4.1</string>
	<key>CFBundleVersion</key><string>241</string>
	<key>LSMinimumSystemVersion</key><string>13.0</string>
</dict>
</plist>
`
}

const plistStub = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>NSWindow Frame</key><string>0 0 800 600</string></dict></plist>
`

func leftovers(a app, group string, ageMin, ageMax int) []spec {
	lib := "~/Library/"
	s := []spec{
		{group: group, kind: "Application Support", path: lib + "Application Support/" + a.name, files: 220, mb: 60,
			shape: tree(5, 20, ".db", ".json", ".sqlite", ".bin"), ageMin: ageMin, ageMax: ageMax},
		{group: group, kind: "Caches", path: lib + "Caches/" + a.id, files: 150, mb: 40,
			shape: hashed(1, ""), ageMin: ageMin, ageMax: ageMax},
		{group: group, kind: "Preferences", path: lib + "Preferences/" + a.id + ".plist", files: 1,
			ageMin: ageMin, ageMax: ageMax, fixed: map[string]string{"": plistStub}},
		{group: group, kind: "Saved Application State", path: lib + "Saved Application State/" + a.id + ".savedState",
			files: 3, mb: 0.2,
			shape: flat("data%d.data"), ageMin: ageMin, ageMax: ageMax},
		{group: group, kind: "HTTPStorages", path: lib + "HTTPStorages/" + a.id, files: 2, mb: 0.1,
			shape: flat("httpstorages%d.sqlite"), ageMin: ageMin, ageMax: ageMax},
		{group: group, kind: "WebKit", path: lib + "WebKit/" + a.id, files: 40, mb: 8,
			shape: tree(3, 10, ".db", ""), ageMin: ageMin, ageMax: ageMax},
		{group: group, kind: "Logs", path: lib + "Logs/" + a.name, files: 30, mb: 6,
			shape: flat("app-%d.log"), ageMin: ageMin, ageMax: ageMax},
	}

	if a.sandboxed {
		s = append(s, spec{group: group, kind: "Containers", path: lib + "Containers/" + a.id, files: 260, mb: 70,
			shape: split(part{"Data/Library/Caches", 0.5, hashed(1, "")},
				part{"Data/Library/Application Support", 0.5, tree(4, 20, ".db", ".json")}),
			ageMin: ageMin, ageMax: ageMax,
			fixed: map[string]string{".com.apple.containermanagerd.metadata.plist": plistStub}})
	}

	return s
}

func appSpecs() []spec {
	specs := make([]spec, 0, 8*len(installedApps)+8*len(removedApps))

	for i, a := range installedApps {
		exe := strings.ReplaceAll(a.name, " ", "")
		specs = append(specs, spec{group: "app", kind: "application", path: "/Applications/" + a.name + ".app",
			files: 300, mb: a.mb, ageMin: 20 + i*10, ageMax: 20 + i*10,
			shape: split(part{"Contents/Resources", 0.7, tree(6, 25, ".png", ".nib", ".strings", ".car")},
				part{"Contents/Frameworks", 0.3, tree(4, 20, ".dylib", "")}),
			fixed: map[string]string{
				"Contents/Info.plist":   infoPlist(a),
				"Contents/PkgInfo":      "APPL????",
				"Contents/MacOS/" + exe: "#!/bin/sh\nexit 0\n",
			}})
		specs = append(specs, leftovers(a, "leftover", 1, 60+i*20)...)
	}

	for i, a := range removedApps {
		specs = append(specs, leftovers(a, "orphan", 90+i*40, 120+i*40)...)
	}

	return specs
}

// table is the home, in the order it is written.
func table() []spec {
	lib := "~/Library/"
	caches := lib + "Caches/"
	chrome := caches + "Google/Chrome/"
	cache := func(kind, path string, files int, mb float64, sh shape) spec {
		return spec{group: "cache", kind: kind, path: path, files: files, mb: mb, shape: sh, ageMin: 0, ageMax: 365}
	}

	specs := []spec{
		// Browsers.
		cache("Chrome disk cache", chrome+"Default/Cache/Cache_Data", 24000, 600, flat("f_%06x")),
		cache("Chrome code cache", chrome+"Default/Code Cache/js", 6000, 120, hashed(0, "_0")),
		cache("Chrome disk cache (second profile)", chrome+"Profile 1/Cache/Cache_Data", 6000, 150, flat("f_%06x")),
		cache("Chrome service worker cache", lib+"Application Support/Google/Chrome/Default/Service Worker/CacheStorage",
			4000, 150, hashed(1, "_0")),
		cache("Firefox cache", caches+"Firefox/Profiles/k3x9q2va.default-release/cache2", 10000, 300,
			split(part{"entries", 0.98, hashed(0, "")}, part{"doomed", 0.02, flat("%d")})),
		cache("Safari cache", caches+"com.apple.Safari/WebKitCache/Version 17/Blobs", 3000, 100, hashed(0, "")),
		// Applications.
		cache("Spotify cache", caches+"com.spotify.client/Data", 1500, 500, hashed(1, ".file")),
		cache("Slack cache", lib+"Application Support/Slack/Cache/Cache_Data", 6000, 200, flat("f_%06x")),
		cache("Slack service worker cache", lib+"Application Support/Slack/Service Worker/CacheStorage",
			2000, 100, hashed(1, "_0")),
		cache("Slack updates", caches+"com.tinyspeck.slackmacgap.ShipIt", 3, 150, flat("update.%d.zip")),
		cache("VS Code cache", lib+"Application Support/Code/Cache/Cache_Data", 2000, 80, flat("f_%06x")),
		cache("VS Code cached data", lib+"Application Support/Code/CachedData", 1500, 120, hashed(1, ".code")),
		cache("VS Code updates", caches+"com.microsoft.VSCode.ShipIt", 3, 120, flat("update.%d.zip")),
		cache("Discord cache", lib+"Application Support/discord/Cache/Cache_Data", 3000, 120, flat("f_%06x")),
		// Developer tools.
		cache("Homebrew downloads", caches+"Homebrew/downloads", 20, 800,
			flat("%02d--bench-formula.arm64_tahoe.bottle.tar.gz")),
		cache("npm cache", "~/.npm/_cacache", 48000, 720, split(
			part{"content-v2/sha512", 0.83, hashed(2, "")}, part{"index-v5", 0.17, hashed(2, "")})),
		cache("pip cache", caches+"pip", 4200, 250,
			split(part{"http-v2", 0.95, hashed(2, "")}, part{"wheels", 0.05, hashed(2, ".whl")})),
		cache("Yarn cache", caches+"Yarn/v6", 12000, 300, tree(40, 30, ".js", ".json", ".md")),
		cache("pnpm store", lib+"pnpm/store/v10/files", 15000, 250, hashed(1, "")),
		cache("Go build cache", caches+"go-build", 25000, 500, hashed(1, "-d")),
		cache("Go module cache", "~/go/pkg/mod", 53000, 550, split(
			part{"github.com", 0.94, tree(12, 40, ".go", ".go", ".md", "")},
			part{"cache/download", 0.06, tree(10, 6, ".zip", ".mod", ".info")})),
		cache("Gradle caches", "~/.gradle/caches", 17000, 600, split(
			part{"modules-2/files-2.1", 0.7, tree(16, 8, ".jar", ".pom", ".module")},
			part{"transforms-4", 0.3, hashed(1, ".jar")})),
		cache("Maven repository", "~/.m2/repository", 6000, 350, split(
			part{"org/apache", 0.35, tree(10, 6, ".jar", ".pom", ".sha1")},
			part{"com/google", 0.25, tree(10, 6, ".jar", ".pom", ".sha1")},
			part{"io/netty", 0.15, tree(8, 6, ".jar", ".pom", ".sha1")},
			part{"org/jetbrains/kotlin", 0.25, tree(10, 6, ".jar", ".pom", ".sha1")})),
		cache("Cargo registry", "~/.cargo/registry", 21500, 400, split(
			part{"cache/index.crates.io-1949cf8c6b5b557f", 0.07, flat("crate-%d.crate")},
			part{"src/index.crates.io-1949cf8c6b5b557f", 0.93, tree(20, 25, ".rs", ".rs", ".toml", ".md")})),
		cache("CocoaPods cache", caches+"CocoaPods/Pods", 3000, 150, tree(10, 25, ".m", ".h", ".swift")),
		cache("JetBrains caches", caches+"JetBrains/IntelliJIdea2026.2", 6000, 300, split(
			part{"caches", 0.5, hashed(0, "")}, part{"index", 0.5, tree(8, 20, ".storage", ".len", ".keystream")})),
		cache("Xcode DerivedData", lib+"Developer/Xcode/DerivedData", 20000, 1200, split(
			part{"IosApp-bhxkzqlrgfkyafgzeuzkmuxfdkyy", 0.5, split(
				part{"Build/Intermediates.noindex", 0.6, tree(10, 25, ".o", ".d", ".dia", ".swiftmodule")},
				part{"Index.noindex/DataStore/v5", 0.4, hashed(1, "")})},
			part{"WatchApp-cxgmvnjdvvhpqzfmhyjmqttvnshz", 0.3, tree(10, 25, ".o", ".d", ".swiftdeps")},
			part{"Playground-aqyqhgdbefevncgvfqoxnybjbcfl", 0.2, tree(10, 25, ".o", ".d")})),
		// Symbols of four versions of iOS, one for each device and update
		// that was plugged in over the year.
		cache("iOS DeviceSupport", lib+"Developer/Xcode/iOS DeviceSupport", 2000, 1200, split(
			part{"iPhone16,2 18.5 (22F76)/Symbols/System/Library", 0.25, tree(10, 20, ".dylib", "")},
			part{"iPhone17,1 18.6 (22G86)/Symbols/System/Library", 0.25, tree(10, 20, ".dylib", "")},
			part{"iPhone17,1 26.0 (23A341)/Symbols/System/Library", 0.25, tree(10, 20, ".dylib", "")},
			part{"iPhone17,1 26.1 (23B85)/Symbols/System/Library", 0.25, tree(10, 20, ".dylib", "")})),
		// Logs and crash reports.
		{group: "log", kind: "application logs", path: lib + "Logs/Bench Apps", files: 900, mb: 90,
			shape: tree(15, 60, ".log"), ageMin: 0, ageMax: 365},
		{group: "log", kind: "crash reports", path: lib + "Logs/DiagnosticReports", files: 250, mb: 25,
			shape: flat("BenchApp-2026-%04d.ips"), ageMin: 0, ageMax: 365},
		// The Trash.
		{group: "trash", kind: "Trash", path: "~/.Trash/bench", files: 120, mb: 200,
			shape: tree(4, 30, ".pdf", ".zip", ".png", ".mov"), ageMin: 1, ageMax: 60},
	}

	return slices.Concat(specs, otherCaches(), projectSpecs(), appSpecs(), userSpecs())
}

// otherCaches: caches of more applications, one folder each, as
// ~/Library/Caches holds dozens.
func otherCaches() []spec {
	ids := []string{
		"com.figma.Desktop", "com.postmanlabs.mac", "us.zoom.xos", "com.microsoft.teams2", "notion.id",
		"md.obsidian", "com.raycast.macos", "com.1password.1password", "com.docker.docker", "com.jetbrains.toolbox",
		"org.whispersystems.signal-desktop", "ru.keepcoder.Telegram", "net.whatsapp.WhatsApp", "com.brave.Browser",
		"company.thebrowser.Browser", "com.microsoft.edgemac", "com.operasoftware.Opera", "com.apple.Music",
		"com.apple.Maps", "com.apple.news", "com.apple.appstore", "com.apple.helpd", "com.apple.akd", "org.videolan.vlc",
	}
	specs := make([]spec, 0, len(ids))

	for i, id := range ids {
		specs = append(specs, spec{group: "cache", kind: "other application caches", path: "~/Library/Caches/" + id,
			files: 250, mb: 10 + float64(i%5)*5, shape: hashed(1, ""), ageMin: 0, ageMax: 365})
	}

	return specs
}

// userSpecs are the person's own files: documents, pictures, films,
// downloads, installers, and copies of files.
func userSpecs() []spec {
	one := func(group, kind, p string, mb float64, age int) spec {
		return spec{group: group, kind: kind, path: p, files: 1, mb: mb, shape: single,
			ageMin: age, ageMax: age, opened: true}
	}

	return slices.Concat([]spec{
		{group: "user", kind: "documents", path: "~/Documents/Work", files: 3000, mb: 300, opened: true,
			shape: tree(8, 25, ".pdf", ".docx", ".xlsx", ".md", ".key", ".pages"), ageMin: 1, ageMax: 1500},
		{group: "user", kind: "pictures", path: "~/Pictures/Exports", files: 400, mb: 800, opened: true,
			shape: tree(5, 80, ".jpg", ".jpg", ".png", ".heic"), ageMin: 10, ageMax: 900},
		{group: "user", kind: "downloads", path: "~/Downloads/misc", files: 300, mb: 200, opened: true,
			shape: tree(1, 300, ".pdf", ".png", ".csv", ".txt"), ageMin: 1, ageMax: 700},
		{group: "user", kind: "desktop", path: "~/Desktop/notes", files: 80, mb: 50, opened: true,
			shape: tree(1, 80, ".png", ".txt", ".pdf"), ageMin: 1, ageMax: 200},
		// Large and old files (broom: 100 MB and up, or a year unused and 10 MB and up).
		one("large", "film, 1.2 GB, opened 500 days ago", "~/Movies/holiday-2025.mov", 1200, 500),
		one("large", "film, 700 MB, opened 30 days ago", "~/Movies/conference-talk.mp4", 700, 30),
		one("large", "screen recording, 400 MB, opened 800 days ago", "~/Movies/Screen Recording 2024-10-02.mov", 400, 800),
		one("large", "disk image, 600 MB, opened 450 days ago", "~/Downloads/ubuntu-24.04.1-live-server-arm64.iso", 600, 450),
		one("large", "archive, 40 MB, opened 420 days ago", "~/Documents/old-backup-2025.zip", 40, 420),
		// Installers in Downloads.
		one("installer", "disk image", "~/Downloads/Quarry-3.2.dmg", 180, 200),
		one("installer", "installer package", "~/Downloads/LumenNotes-2.1.pkg", 90, 400),
		one("installer", "installer package", "~/Downloads/node-v22.12.0.pkg", 80, 300),
		one("installer", "disk image", "~/Downloads/Kiln-1.9-arm64.dmg", 150, 35),
		one("installer", "zip archive", "~/Downloads/Tessellate-mac.zip", 60, 120),
	}, duplicateSpecs())
}

// duplicateSpecs: files with copies elsewhere, as downloads saved twice and
// exports copied to the Desktop leave them. A copy has the original's
// content: the key of its content is the original's path.
func duplicateSpecs() []spec {
	var specs []spec

	for i := range 120 {
		ext := []string{".jpg", ".pdf", ".mov", ".zip", ".png", ".mp3"}[i%6]
		name := fmt.Sprintf("%s-%s-%03d", words[i%len(words)], words[(i*7+3)%len(words)], i)
		mb := 1 + float64((i*37)%20)
		orig := "~/Documents/Archive/" + name + ext

		specs = append(specs, spec{group: "duplicate", kind: "original", path: orig, files: 1, mb: mb,
			shape: single, same: orig, ageMin: 100 + i, ageMax: 100 + i, opened: true})

		copies := []string{"~/Downloads/" + name + " (1)" + ext}
		if i%3 == 0 {
			copies = append(copies, "~/Desktop/"+name+" copy"+ext)
		}

		for _, c := range copies {
			specs = append(specs, spec{group: "duplicate", kind: "copy", path: c, files: 1, mb: mb,
				shape: single, same: orig, ageMin: 20 + i%50, ageMax: 20 + i%50, opened: true})
		}
	}

	return specs
}

// tableMain prints the table as docs/BENCHMARKS.md shows it: one row per
// kind of item, with how many there are, their files, their size, their
// ages, and where the first of them is.
func tableMain(w io.Writer) error {
	type row struct {
		group, kind, where string
		n, files           int
		mb                 float64
		ageMin, ageMax     int
	}

	var rows []*row

	byKey := map[string]*row{}

	for _, s := range table() {
		key := s.group + "\x00" + s.kind
		r := byKey[key]

		if r == nil {
			r = &row{group: s.group, kind: s.kind, where: s.path, ageMin: s.ageMin, ageMax: s.ageMax}
			byKey[key] = r
			rows = append(rows, r)
		}

		r.n++
		r.files += max(s.files, len(s.fixed))
		r.mb += s.mb
		r.ageMin = min(r.ageMin, s.ageMin)
		r.ageMax = max(r.ageMax, s.ageMax)
	}

	var files int

	var mb float64

	_, err := fmt.Fprintln(w, "| Group | What | Where (the first) | Items | Files | Size | Age (days) |\n"+
		"|---|---|---|---|---|---|---|")
	for _, r := range rows {
		if err != nil {
			return err
		}

		files += r.files
		mb += r.mb
		_, err = fmt.Fprintf(w, "| %s | %s | `%s` | %d | %d | %.0f MB | %d–%d |\n",
			r.group, r.kind, r.where, r.n, r.files, r.mb, r.ageMin, r.ageMax)
	}

	if err == nil {
		_, err = fmt.Fprintf(w, "| | **all** | | | **%d** | **%.1f GB** | |\n", files, mb/1000)
	}

	return err
}
