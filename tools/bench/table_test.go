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

// The table of the data. Every row is one thing a person would point at
// ("Chrome's disk cache", "the node_modules of shop-web"), laid out the way
// the tool or application that writes it lays it out: the source of each
// layout is named in the row (docs/BENCHMARKS.md links them), and where none
// was found the plainest layout is used and the row says "plainest". Which
// kinds are in the table, and why, is in docs/BENCHMARKS.md.

// single: the item is one file.
func single(_ *rand.Rand, n int) []string {
	if n == 0 {
		return nil
	}

	return []string{""}
}

// flat: every file in the folder itself, named by the format and its number.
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
// by its first hex digits.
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
// folder, named from a word list, with the extensions given in turn. The
// plainest layout, for what no source describes.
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

// nodeModules is npm's flat node_modules: one folder per package, scoped
// packages in @scope/, a package installed twice in another's own
// node_modules, and .bin (docs.npmjs.com, "folders").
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
			if pkg%25 == 0 {
				names = append(names, ".bin/"+strings.ReplaceAll(name, "/", "-"))
			}

			for f := 3; f < files && len(names) < n; f++ {
				dir := []string{"lib", "dist", "dist/esm", "dist/cjs", "src"}[f%5]
				ext := []string{".js", ".js", ".d.ts", ".js.map", ".mjs", ".cjs"}[f%6]
				names = append(names, fmt.Sprintf("%s/%s/%s%d%s", name, dir, words[(f*3+pkg)%len(words)], f, ext))
			}
		}

		return names[:n]
	}
}

// venv is a Python virtual environment: bin/ with its scripts, include/,
// and lib/python3.x/site-packages with each package and its .dist-info
// (docs.python.org, "venv").
func venv() shape {
	return func(r *rand.Rand, n int) []string {
		names := []string{"bin/python", "bin/python3", "bin/pip", "bin/activate", "bin/activate.fish"}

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

// rustTarget is Cargo's target folder: debug/deps with each crate's
// .rlib, .rmeta and .d, debug/build with the build scripts' output,
// debug/.fingerprint and debug/incremental (Cargo book, "Build Cache").
func rustTarget() shape {
	return func(r *rand.Rand, n int) []string {
		var names []string

		for c := 0; len(names) < n; c++ {
			crate := words[c%len(words)] + strconv.Itoa(c/len(words))
			h := hexOf(r, 16)

			names = append(names,
				fmt.Sprintf("debug/deps/lib%s-%s.rlib", crate, h),
				fmt.Sprintf("debug/deps/lib%s-%s.rmeta", crate, h),
				fmt.Sprintf("debug/deps/%s-%s.d", crate, h),
				fmt.Sprintf("debug/.fingerprint/%s-%s/lib-%s", crate, h, crate),
				fmt.Sprintf("debug/.fingerprint/%s-%s/lib-%s.json", crate, h, crate),
				fmt.Sprintf("debug/.fingerprint/%s-%s/dep-lib-%s", crate, h, crate))

			if c%4 == 0 {
				b := hexOf(r, 16)
				names = append(names,
					fmt.Sprintf("debug/build/%s-%s/output", crate, b),
					fmt.Sprintf("debug/build/%s-%s/root-output", crate, b),
					fmt.Sprintf("debug/build/%s-%s/out/generated.rs", crate, b))
			}

			if c%3 == 0 {
				s := fmt.Sprintf("debug/incremental/%s-%s/s-%s", crate, strings.ToLower(hexOf(r, 13)),
					strings.ToLower(hexOf(r, 26)))
				for range 6 {
					names = append(names, fmt.Sprintf("%s/%s.o", s, hexOf(r, 8)))
				}

				names = append(names, s+"/dep-graph.bin", s+"/query-cache.bin", s+"/work-products.bin")
			}
		}

		return names[:n]
	}
}

// nextBuild is Next.js's .next: the build's server and static output, and
// its cache (webpack's packs, optimized images) (nextjs.org, "next build").
func nextBuild() shape {
	return func(r *rand.Rand, n int) []string {
		names := []string{"BUILD_ID", "build-manifest.json", "app-build-manifest.json", "routes-manifest.json"}

		for i := 0; len(names) < n; i++ {
			switch i % 5 {
			case 0, 1:
				names = append(names, fmt.Sprintf("cache/webpack/%s/%d.pack", []string{"client-production",
					"server-production"}[i%2], i))
			case 2:
				names = append(names, fmt.Sprintf("cache/images/%s/%d.webp", hexOf(r, 43), i))
			case 3:
				names = append(names, fmt.Sprintf("server/app/%s/page.js", words[i%len(words)]+strconv.Itoa(i)))
			default:
				names = append(names, fmt.Sprintf("static/chunks/%s-%s.js", words[i%len(words)], hexOf(r, 16)))
			}
		}

		return names[:n]
	}
}

// gradleBuild is a Gradle project's build folder: compiled classes, the
// jars, and the Kotlin compiler's caches (plainest beyond those names).
func gradleBuild() shape {
	return func(_ *rand.Rand, n int) []string {
		var names []string

		for i := 0; len(names) < n; i++ {
			w := words[i%len(words)] + strconv.Itoa(i)

			switch i % 6 {
			case 0, 1, 2:
				names = append(names, fmt.Sprintf("classes/kotlin/main/com/example/%s/%s.class", words[(i/7)%len(words)], w))
			case 3:
				names = append(names, fmt.Sprintf("kotlin/compileKotlin/cacheable/caches-jvm/%s.tab", w))
			case 4:
				names = append(names, fmt.Sprintf("tmp/compileKotlin/%s.bin", w))
			default:
				names = append(names, fmt.Sprintf("libs/%s.jar", w))
			}
		}

		return names[:n]
	}
}

// podsFolder is CocoaPods' Pods folder: Manifest.lock, Pods.xcodeproj,
// Target Support Files, and each pod's sources (guides.cocoapods.org).
func podsFolder() shape {
	return func(_ *rand.Rand, n int) []string {
		names := []string{"Manifest.lock", "Pods.xcodeproj/project.pbxproj"}

		for i := 0; len(names) < n; i++ {
			pod := strings.ToUpper(words[(i/40)%len(words)][:1]) + words[(i/40)%len(words)][1:] + "Kit" + strconv.Itoa(i/1600)

			if i%40 == 0 {
				names = append(names, fmt.Sprintf("Target Support Files/%s/%s.modulemap", pod, pod),
					fmt.Sprintf("Target Support Files/%s/%s-Info.plist", pod, pod))
			}

			names = append(names, fmt.Sprintf("%s/Sources/%s%d.%s", pod, words[i%len(words)], i, []string{"swift",
				"m", "h"}[i%3]))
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

		src := spec{group: "project", kind: "project source", path: dir, files: 120, mb: 3, source: "plainest",
			ageMin: ageMin, ageMax: ageMax, fixed: map[string]string{"README.md": "# " + p.name + "\n"}}

		add := func(kind, sub, source string, files int, mb float64, sh shape, fixed map[string]string) {
			specs = append(specs, spec{group: "artifact", kind: kind, path: dir + "/" + sub, files: files, mb: mb,
				shape: sh, ageMin: ageMin, ageMax: ageMax, fixed: fixed, source: source})
		}

		switch p.kind {
		case "node", "next":
			src.fixed["package.json"] = fmt.Sprintf("{\n  \"name\": %q,\n  \"private\": true,\n  \"version\": \"1.0.0\"\n}\n",
				p.name)
			src.fixed[".gitignore"] = "node_modules/\ndist/\n.next/\ncoverage/\n"
			// npm's lockfile, and the record npm keeps in node_modules of
			// what it installed.
			src.fixed["package-lock.json"] = fmt.Sprintf("{\n  \"name\": %q,\n  \"lockfileVersion\": 3\n}\n", p.name)
			src.shape = tree(6, 12, ".ts", ".tsx", ".css", ".json")
			specs = append(specs, src)

			add("node_modules", "node_modules", "npm-folders", p.files, p.mb, nodeModules(),
				map[string]string{".package-lock.json": fmt.Sprintf("{\n  \"name\": %q,\n  \"lockfileVersion\": 3\n}\n", p.name)})

			if p.kind == "next" {
				add(".next", ".next", "nextjs", p.files/8, p.mb/4, nextBuild(), nil)
			} else {
				add("dist", "dist", "plainest", 60, p.mb/20, tree(3, 20, ".js", ".js.map", ".css"), nil)
			}
		case "rust":
			src.fixed["Cargo.toml"] = fmt.Sprintf("[package]\nname = %q\nversion = \"0.1.0\"\nedition = \"2024\"\n", p.name)
			src.fixed[".gitignore"] = "/target\n"
			src.shape = tree(4, 15, ".rs")
			specs = append(specs, src)

			add("target", "target", "cargo-build-cache", p.files, p.mb, rustTarget(),
				map[string]string{"CACHEDIR.TAG": cachedirTag, ".rustc_info.json": "{}\n"})
		case "python":
			src.fixed["pyproject.toml"] = fmt.Sprintf("[project]\nname = %q\nversion = \"0.1.0\"\n", p.name)
			src.fixed[".gitignore"] = ".venv/\n__pycache__/\n.pytest_cache/\n"
			src.shape = tree(4, 10, ".py")
			specs = append(specs, src)

			add(".venv", ".venv", "python-venv", p.files, p.mb, venv(),
				map[string]string{"pyvenv.cfg": "home = /opt/homebrew/bin\n" +
					"include-system-site-packages = false\nversion = 3.13.1\n"})
			add("__pycache__", "src/__pycache__", "python-pycache", 40, 1, flat("module%d.cpython-313.pyc"), nil)
		case "gradle":
			src.fixed["build.gradle.kts"] = "plugins { kotlin(\"jvm\") version \"2.3.0\" }\n"
			src.fixed["settings.gradle.kts"] = fmt.Sprintf("rootProject.name = %q\n", p.name)
			src.fixed[".gitignore"] = "build/\n.gradle/\n"
			src.shape = tree(4, 12, ".kt")
			specs = append(specs, src)

			add("build (Gradle)", "build", "plainest", p.files, p.mb, gradleBuild(), nil)
			add(".gradle", ".gradle", "plainest", p.files/5, p.mb/8, tree(4, 15, ".bin", ".lock"), nil)
		case "ios":
			src.fixed["Podfile"] = "platform :ios, '18.0'\ntarget 'App' do\n  use_frameworks!\nend\n"
			src.fixed["Podfile.lock"] = "PODFILE CHECKSUM: 0\n"
			src.fixed[".gitignore"] = "Pods/\n"
			src.fixed["App.xcodeproj/project.pbxproj"] = "// !$*UTF8*$!\n{}\n"
			src.shape = tree(4, 12, ".swift")
			specs = append(specs, src)

			add("Pods", "Pods", "cocoapods-pods", p.files, p.mb, podsFolder(), nil)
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

// leftovers is what an application keeps in the Library. One that is not
// sandboxed writes into ~/Library itself; a sandboxed one writes the same
// folders inside its container, ~/Library/Containers/<id>/Data/Library
// (Apple, "App Sandbox": the container directory).
func leftovers(a app, group string, ageMin, ageMax int) []spec {
	lib := "~/Library/"
	src := "app-library"

	if a.sandboxed {
		lib = "~/Library/Containers/" + a.id + "/Data/Library/"
		src = "app-sandbox"
	}

	s := []spec{
		{group: group, kind: "Application Support", path: lib + "Application Support/" + a.name, files: 220, mb: 60,
			shape: tree(5, 20, ".db", ".json", ".sqlite", ".bin"), source: "plainest"},
		{group: group, kind: "Caches", path: lib + "Caches/" + a.id, files: 150, mb: 40, shape: nsurlCache(),
			source: "nsurlcache"},
		{group: group, kind: "Preferences", path: lib + "Preferences/" + a.id + ".plist", files: 1,
			fixed: map[string]string{"": plistStub}, source: src},
		{group: group, kind: "Saved Application State", path: lib + "Saved Application State/" + a.id + ".savedState",
			files: 3, mb: 0.2, shape: names("windows.plist", "data.data", "restorecount.plist"), source: src},
		{group: group, kind: "HTTPStorages", path: lib + "HTTPStorages/" + a.id, files: 3, mb: 0.1,
			shape: names("httpstorages.sqlite", "httpstorages.sqlite-shm", "httpstorages.sqlite-wal"), source: src},
		{group: group, kind: "WebKit", path: lib + "WebKit/" + a.id, files: 40, mb: 8,
			shape: split(part{"WebsiteData/LocalStorage", 0.3, flat("https_%d.localstorage")},
				part{"WebsiteData/IndexedDB", 0.4, tree(4, 6, ".sqlite3", "")},
				part{"WebsiteDataStore/Default", 0.3, tree(3, 6, "")}),
			source: "plainest"},
		{group: group, kind: "Logs", path: lib + "Logs/" + a.name, files: 30, mb: 6, shape: flat("app-%d.log"),
			source: "plainest"},
	}

	if a.sandboxed {
		s = append(s, spec{group: group, kind: "container metadata",
			path: "~/Library/Containers/" + a.id + "/.com.apple.containermanagerd.metadata.plist", files: 1,
			fixed: map[string]string{"": plistStub}, source: "app-sandbox"})
	}

	for i := range s {
		s[i].ageMin, s[i].ageMax = ageMin, ageMax
	}

	return s
}

// names: exactly these files, as many as asked for.
func names(files ...string) shape {
	return func(_ *rand.Rand, n int) []string {
		return files[:min(n, len(files))]
	}
}

func appSpecs() []spec {
	specs := make([]spec, 0, 9*len(installedApps)+9*len(removedApps))

	for i, a := range installedApps {
		exe := strings.ReplaceAll(a.name, " ", "")
		specs = append(specs, spec{group: "app", kind: "application", path: "/Applications/" + a.name + ".app",
			files: 300, mb: a.mb, ageMin: 20 + i*10, ageMax: 20 + i*10, source: "plainest",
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

// electronApp is what an Electron application keeps in
// ~/Library/Application Support/<folder>, its data folder, which is also
// the profile of its default session: the two files Chromium writes in
// every profile (Preferences, Network Persistent State, at the root, where
// every released Electron keeps the second on macOS; from Chromium 161 it
// moves to Network/, see docs/BENCHMARKS.md) and its Local Storage, which
// are not caches; Chromium's HTTP cache (Cache/Cache_Data),
// V8's code cache (Code Cache/js, Code Cache/wasm), the GPU and Dawn
// caches of every profile and the shader cache of the data folder; and
// for some the service workers' cache. VS Code and the editors built on it
// also keep their settings in User, and CachedExtensionVSIXs. No
// application of the table uses Partitions.
func electronApp(label, folder string, cacheFiles int, cacheMB float64, serviceWorker, vscode bool) []spec {
	base := "~/Library/Application Support/" + folder + "/"
	c := func(kind, sub string, files int, mb float64, sh shape, source string) spec {
		return spec{group: "cache", kind: kind, path: base + sub, files: files, mb: mb, shape: sh,
			ageMin: 0, ageMax: 120, source: source}
	}

	profile := spec{group: "appdata", kind: label + " profile data (not caches)", path: strings.TrimSuffix(base, "/"),
		files: 7, mb: 1, ageMin: 0, ageMax: 30, source: "chromium-profile", byPath: true,
		shape: names("Local Storage/leveldb/CURRENT", "Local Storage/leveldb/LOCK", "Local Storage/leveldb/LOG",
			"Local Storage/leveldb/MANIFEST-000001", "Local Storage/leveldb/000003.log"),
		fixed: map[string]string{
			"Preferences":              "{\"electron\":{}}\n",
			"Network Persistent State": "{\"net\":{\"http_server_properties\":{\"servers\":[],\"version\":5}}}\n",
		}}

	if vscode {
		profile.files += 2
		profile.fixed["User/settings.json"] = "{}\n"
		profile.fixed["User/globalStorage/storage.json"] = "{}\n"
	}

	// The data folder first: the caches below are items of their own.
	s := []spec{
		profile,
		c(label+" HTTP cache", "Cache/Cache_Data", cacheFiles, cacheMB, chromiumSimple(), "chromium-simple"),
		c(label+" code cache", "Code Cache/js", cacheFiles/3, cacheMB/3, chromiumSimple(), "chromium-simple"),
		c(label+" code cache", "Code Cache/wasm", 12, 2, chromiumSimple(), "chromium-simple"),
		c(label+" GPU and Dawn caches", "GPUCache", 7, 4, chromiumBlock(), "chromium-block"),
		c(label+" GPU and Dawn caches", "DawnGraphiteCache", 6, 3, chromiumBlock(), "chromium-block"),
		c(label+" GPU and Dawn caches", "DawnWebGPUCache", 6, 2, chromiumBlock(), "chromium-block"),
	}

	// The rows added after the data of the published run (the profile
	// above, the shader cache, the extension downloads) are drawn by their
	// paths, so that the rows of the table keep their draws.
	shader := c(label+" GPU and Dawn caches", "GrShaderCache", 6, 2, chromiumBlock(), "electron-shader-cache")
	shader.byPath = true
	s = append(s, shader)

	if serviceWorker {
		s = append(s, c(label+" service worker cache", "Service Worker/CacheStorage", cacheFiles/2, cacheMB/2,
			cacheStorage(8), "chromium-cachestorage"))
	}

	if vscode {
		vsix := c(label+" extension downloads", "CachedExtensionVSIXs", 8, 30,
			flat("publisher.extension-%d.0.0"), "vscode-vsix-cache")
		vsix.byPath = true
		s = append(s, vsix)
	}

	return s
}

// chromium is a Chromium browser's disk cache and code cache, in
// ~/Library/Caches/<the profile's path relative to Application Support>
// (Chromium, docs/user_data_dir.md).
func chromium(label, dir, profile string, files int, mb float64) []spec {
	base := "~/Library/Caches/" + dir + "/" + profile + "/"

	return []spec{
		{group: "cache", kind: label + " disk cache", path: base + "Cache/Cache_Data", files: files, mb: mb,
			shape: chromiumSimple(), ageMin: 0, ageMax: 365, source: "chromium-simple"},
		{group: "cache", kind: label + " code cache", path: base + "Code Cache/js", files: files / 4, mb: mb / 5,
			shape: chromiumSimple(), ageMin: 0, ageMax: 365, source: "chromium-simple"},
	}
}

// table is the home, in the order it is written.
func table() []spec {
	lib := "~/Library/"
	caches := lib + "Caches/"
	c := func(kind, path string, files int, mb float64, sh shape, source string) spec {
		return spec{group: "cache", kind: kind, path: path, files: files, mb: mb, shape: sh, ageMin: 0, ageMax: 365,
			source: source}
	}

	cargo := "~/.cargo/registry/"
	crates := 900

	specs := slices.Concat(
		chromium("Chrome", "Google/Chrome", "Default", 24000, 600),
		chromium("Chrome (second profile)", "Google/Chrome", "Profile 1", 6000, 150),
		[]spec{
			c("Chrome service worker cache", lib+"Application Support/Google/Chrome/Default/Service Worker/CacheStorage",
				4000, 150, cacheStorage(40), "chromium-cachestorage"),
			c("Firefox cache", caches+"Firefox/Profiles/k3x9q2va.default-release/cache2", 10000, 300, firefoxCache2(),
				"firefox-cache2"),
			c("Safari cache", caches+"com.apple.Safari/WebKitCache", 3000, 100, webkitCache(30), "webkit-cache"),
		},
		chromium("Brave", "BraveSoftware/Brave-Browser", "Default", 3000, 90),
		chromium("Edge", "Microsoft Edge", "Default", 3000, 110),
		chromium("Arc", "Arc/User Data", "Default", 3000, 80),
		chromium("Vivaldi", "Vivaldi", "Default", 2000, 60),
		[]spec{
			// Spotify's path is described by its users; nothing describes
			// what is inside, so the folders are the plainest.
			c("Spotify cache", caches+"com.spotify.client/Data", 1500, 500, hashed(1, ".file"), "spotify-path"),
		},
		electronApp("Slack", "Slack", 6000, 200, true, false),
		electronApp("VS Code", "Code", 2000, 80, false, true),
		electronApp("Discord", "discord", 3000, 120, false, false),
		electronApp("Cursor", "Cursor", 2000, 90, false, true),
		[]spec{
			c("VS Code cached data", lib+"Application Support/Code/CachedData", 1500, 120,
				split(part{hexOf(rand.New(rand.NewPCG(1, 1)), 40), 0.6, flat("%d.code")},
					part{hexOf(rand.New(rand.NewPCG(1, 2)), 40), 0.4, flat("%d.code")}), "vscode-cacheddata"),
			c("Cursor cached data", lib+"Application Support/Cursor/CachedData", 900, 70,
				split(part{hexOf(rand.New(rand.NewPCG(2, 1)), 40), 1, flat("%d.code")}), "vscode-cacheddata"),
			c("Slack updates", caches+"com.tinyspeck.slackmacgap.ShipIt", 300, 150, shipIt("Slack"), "shipit"),
			c("VS Code updates", caches+"com.microsoft.VSCode.ShipIt", 300, 120, shipIt("Visual Studio Code"), "shipit"),
			c("Cursor updates", caches+"com.todesktop.230313mzl4w4u92.ShipIt", 300, 130, shipIt("Cursor"), "shipit"),
			// Developer tools.
			c("Homebrew downloads", caches+"Homebrew/downloads", 40, 800, homebrewDownloads(), "homebrew"),
			c("npm cache", "~/.npm/_cacache", 48000, 720, cacache(0.17), "cacache"),
			c("pip cache", caches+"pip", 4200, 250, pipCache(0.05), "pip-cache"),
			c("Yarn cache", caches+"Yarn/v6", 12000, 300, yarnCache(), "yarn-cache"),
			c("pnpm store", lib+"pnpm/store/v10", 15000, 250, pnpmStore(0.1), "pnpm-store"),
			c("Go build cache", caches+"go-build", 25000, 500, goBuildCache(), "go-build-cache"),
			c("Go module cache", "~/go/pkg/mod", 53000, 550, goModuleCache(1200), "go-module-cache"),
			c("Gradle dependency cache", "~/.gradle/caches/modules-2", 12000, 450, split(part{"", 1, gradleModules()}),
				"gradle-dirs"),
			c("Gradle build cache", "~/.gradle/caches/build-cache-1", 3000, 300, gradleBuildCache(), "gradle-dirs"),
			c("Gradle transforms", "~/.gradle/caches/transforms-3", 4000, 120, gradleTransforms(), "gradle-dirs"),
			c("Gradle version caches", "~/.gradle/caches/9.2", 2000, 60,
				split(part{"kotlin-dsl/scripts", 0.6, tree(12, 10, ".jar", ".bin")}, part{"generated-gradle-jars",
					0.4, flat("gradle-%d.jar")}),
				"gradle-dirs"),
			c("Maven repository", "~/.m2/repository", 6000, 350, mavenRepository(), "maven-layout"),
			c("Cargo registry index cache", cargo+"index/index.crates.io-1949cf8c6b5b557f", crates, 40, cargoIndexCache(),
				"cargo-index"),
			c("Cargo downloaded crates", cargo+"cache/index.crates.io-1949cf8c6b5b557f", crates, 90, cargoCrates(crates),
				"cargo-home"),
			c("Cargo unpacked sources", cargo+"src/index.crates.io-1949cf8c6b5b557f", 20000, 360, cargoSources(crates),
				"cargo-home"),
			c("CocoaPods cache", caches+"CocoaPods", 3000, 150, cocoaPodsCache(), "cocoapods-cache"),
			c("JetBrains caches", caches+"JetBrains/IntelliJIdea2026.2", 6000, 300,
				split(part{"caches", 0.01, flat("content%d.dat")}, part{"index", 0.6, tree(30, 20, ".storage", ".len",
					".keystream")},
					part{"jcef_cache", 0.2, chromiumSimple()}, part{"compile-server", 0.19, tree(8, 20, ".bin")}),
				"jetbrains-dirs"),
			c("Xcode DerivedData", lib+"Developer/Xcode/DerivedData/IosApp-bhxkzqlrgfkyafgzeuzkmuxfdkyy", 10000, 600,
				derivedData("IosApp"), "xcode-deriveddata"),
			c("Xcode DerivedData", lib+"Developer/Xcode/DerivedData/WatchApp-cxgmvnjdvvhpqzfmhyjmqttvnshz", 6000, 360,
				derivedData("WatchApp"), "xcode-deriveddata"),
			c("Xcode DerivedData", lib+"Developer/Xcode/DerivedData/Playground-aqyqhgdbefevncgvfqoxnybjbcfl", 3000, 140,
				derivedData("Playground"), "xcode-deriveddata"),
			c("Xcode module cache", lib+"Developer/Xcode/DerivedData/ModuleCache.noindex", 1000, 100,
				tree(60, 12, ".pcm", ".timestamp"), "xcode-deriveddata"),
		},
		deviceSupports(),
		[]spec{
			// Tool caches in ~/.cache.
			c("uv cache", "~/.cache/uv", 6000, 400, uvCache(), "uv-cache"),
			c("pre-commit cache", "~/.cache/pre-commit", 2500, 80, preCommitCache(6), "pre-commit-store"),
			c("Corepack cache", "~/.cache/node/corepack/v1", 600, 40,
				split(part{"pnpm/10.20.0", 0.5, tree(6, 20, ".js", ".cjs")}, part{"yarn/4.10.3", 0.5, tree(6, 20, ".js", ".cjs")}),
				"corepack-home"),
			// Logs and crash reports.
			{group: "log", kind: "application logs", path: lib + "Logs/JetBrains/IntelliJIdea2026.2", files: 40, mb: 60,
				shape: flat("idea.%d.log"), ageMin: 0, ageMax: 365, source: "jetbrains-dirs"},
			{group: "log", kind: "application logs", path: lib + "Logs/zoom.us", files: 200, mb: 30,
				shape: flat("zoom_%d.log"), ageMin: 0, ageMax: 365, source: "plainest"},
			{group: "log", kind: "crash reports", path: lib + "Logs/DiagnosticReports", files: 250, mb: 25,
				shape: flat("BenchApp-2026-%04d.ips"), ageMin: 0, ageMax: 365, source: "plainest"},
			// The Trash.
			{group: "trash", kind: "Trash", path: "~/.Trash", files: 120, mb: 200,
				shape: trash(), ageMin: 1, ageMax: 60, source: "plainest"},
		},
		otherCaches(),
		projectSpecs(),
		appSpecs(),
		userSpecs(),
	)

	return specs
}

// deviceSupports: four versions of iOS's symbols, one for each device and
// update plugged in over the year, in "<model> <version> (<build>)".
func deviceSupports() []spec {
	versions := []string{"iPhone16,2 18.5 (22F76)", "iPhone17,1 18.6 (22G86)", "iPhone17,1 26.0 (23A341)",
		"iPhone17,1 26.1 (23B85)"}
	specs := make([]spec, 0, len(versions))

	for i, v := range versions {
		specs = append(specs, spec{group: "cache", kind: "iOS DeviceSupport",
			path: "~/Library/Developer/Xcode/iOS DeviceSupport/" + v, files: 500, mb: 300, shape: deviceSupport(),
			ageMin: 300 - i*90, ageMax: 300 - i*90, source: "plainest"})
	}

	return specs
}

// otherCaches: the URL caches of more applications, one folder each, as
// ~/Library/Caches holds dozens.
func otherCaches() []spec {
	ids := []string{
		"com.figma.Desktop", "com.postmanlabs.mac", "us.zoom.xos", "com.microsoft.teams2", "notion.id",
		"md.obsidian", "com.raycast.macos", "com.1password.1password", "com.docker.docker", "com.jetbrains.toolbox",
		"org.whispersystems.signal-desktop", "ru.keepcoder.Telegram", "net.whatsapp.WhatsApp",
		"com.apple.Music", "com.apple.Maps", "com.apple.news", "com.apple.appstore", "com.apple.helpd", "com.apple.akd",
		"org.videolan.vlc",
	}
	specs := make([]spec, 0, len(ids))

	for i, id := range ids {
		specs = append(specs, spec{group: "cache", kind: "other application caches", path: "~/Library/Caches/" + id,
			files: 250, mb: 10 + float64(i%5)*5, shape: nsurlCache(), ageMin: 0, ageMax: 365, source: "nsurlcache"})
	}

	return specs
}

// userSpecs are the person's own files: documents, pictures, films,
// downloads, installers, and copies of files.
func userSpecs() []spec {
	one := func(group, kind, p string, mb float64, age int) spec {
		return spec{group: group, kind: kind, path: p, files: 1, mb: mb, shape: single,
			ageMin: age, ageMax: age, opened: true, source: "plainest"}
	}

	user := func(kind, p string, files int, mb float64, sh shape, ageMin, ageMax int) spec {
		return spec{group: "user", kind: kind, path: p, files: files, mb: mb, opened: true, shape: sh,
			ageMin: ageMin, ageMax: ageMax, source: "plainest"}
	}

	return slices.Concat([]spec{
		user("documents", "~/Documents/Work", 3000, 300, tree(8, 25, ".pdf", ".docx", ".xlsx", ".md", ".key",
			".pages"), 1, 1500),
		user("pictures", "~/Pictures/Exports", 400, 800, tree(5, 80, ".jpg", ".jpg", ".png", ".heic"), 10, 900),
		user("downloads", "~/Downloads/misc", 300, 200, tree(1, 300, ".pdf", ".png", ".csv", ".txt"), 1, 700),
		user("desktop", "~/Desktop/notes", 80, 50, tree(1, 80, ".png", ".txt", ".pdf"), 1, 200),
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
			shape: single, same: orig, ageMin: 100 + i, ageMax: 100 + i, opened: true, source: "plainest"})

		copies := []string{"~/Downloads/" + name + " (1)" + ext}
		if i%3 == 0 {
			copies = append(copies, "~/Desktop/"+name+" copy"+ext)
		}

		for _, c := range copies {
			specs = append(specs, spec{group: "duplicate", kind: "copy", path: c, files: 1, mb: mb,
				shape: single, same: orig, ageMin: 20 + i%50, ageMax: 20 + i%50, opened: true, source: "plainest"})
		}
	}

	return specs
}

// tableMain prints the table as docs/BENCHMARKS.md shows it: one row per
// kind of item, with how many there are, their files, their size, their
// ages, where the first of them is, and the source of its layout.
func tableMain(w io.Writer) error {
	type row struct {
		group, kind, where, source string
		n, files                   int
		mb                         float64
		ageMin, ageMax             int
	}

	var rows []*row

	byKey := map[string]*row{}

	for _, s := range table() {
		key := s.group + "\x00" + s.kind
		r := byKey[key]

		if r == nil {
			r = &row{group: s.group, kind: s.kind, where: s.path, source: s.source, ageMin: s.ageMin, ageMax: s.ageMax}
			byKey[key] = r
			rows = append(rows, r)
		}

		r.n++
		r.files += max(s.files, len(s.fixed))
		r.mb += s.mb
		r.ageMin = min(r.ageMin, s.ageMin)
		r.ageMax = max(r.ageMax, s.ageMax)

		if !strings.Contains(r.source, s.source) {
			r.source += ", " + s.source
		}
	}

	var files int

	var mb float64

	_, err := fmt.Fprintln(w, "| Group | What | Where (the first) | Items | Files | Size | Age (days) | Layout after |\n"+
		"|---|---|---|---|---|---|---|---|")
	for _, r := range rows {
		if err != nil {
			return err
		}

		files += r.files
		mb += r.mb
		_, err = fmt.Fprintf(w, "| %s | %s | `%s` | %d | %d | %.0f MB | %d–%d | %s |\n",
			r.group, r.kind, r.where, r.n, r.files, r.mb, r.ageMin, r.ageMax, r.source)
	}

	if err == nil {
		_, err = fmt.Fprintf(w, "| | **all** | | | **%d** | **%.1f GB** | | |\n", files, mb/1000)
	}

	return err
}
