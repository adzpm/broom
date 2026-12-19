package bench

import (
	"fmt"
	"math/rand/v2"
	"path"
	"strconv"
	"strings"
)

// The layouts of the data: how each tool or application lays out what it
// writes, after its source or documentation (the table names the source of
// each item; docs/BENCHMARKS.md lists them). Each returns n file names
// below the item's folder.

func hexOf(r *rand.Rand, n int) string {
	var b strings.Builder

	for b.Len() < n {
		fmt.Fprintf(&b, "%016x", r.Uint64())
	}

	return b.String()[:n]
}

func uuidOf(r *rand.Rand) string {
	h := strings.ToUpper(hexOf(r, 32))

	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// chromiumSimple is Chromium's simple disk cache backend, which Chrome,
// Chromium browsers and Electron applications use for their HTTP and code
// caches: an index file, index-dir/the-real-index, and per entry a file
// named by its 64-bit hash, "<16 hex>_0", with a stream file "_1" for about
// one entry in ten (net/disk_cache/simple/simple_util.cc).
func chromiumSimple() shape {
	return func(r *rand.Rand, n int) []string {
		names := make([]string, 0, n)
		for _, f := range []string{"index", "index-dir/the-real-index"} {
			if len(names) < n {
				names = append(names, f)
			}
		}

		for len(names) < n {
			h := hexOf(r, 16)

			names = append(names, h+"_0")
			if r.IntN(10) == 0 && len(names) < n {
				names = append(names, h+"_1")
			}
		}

		return names
	}
}

// chromiumBlock is Chromium's blockfile backend, still used for the GPU
// shader cache and the Dawn caches: index, data_0 to data_3, and the
// entries too large for a block file as f_xxxxxx
// (net/disk_cache/blockfile/file_format.h).
func chromiumBlock() shape {
	return func(_ *rand.Rand, n int) []string {
		names := make([]string, 0, n)
		for _, f := range []string{"index", "data_0", "data_1", "data_2", "data_3"} {
			if len(names) < n {
				names = append(names, f)
			}
		}

		for i := 1; len(names) < n; i++ {
			names = append(names, fmt.Sprintf("f_%06x", i))
		}

		return names
	}
}

// cacheStorage is the Service Worker cache of Chromium: a folder per origin
// (named by a hash) holding index.txt and one simple cache per cache name,
// in a folder named by a UUID; an origin has one to three caches.
func cacheStorage(origins int) shape {
	return func(r *rand.Rand, n int) []string {
		per := max(n/origins, 1)

		var names []string

		for len(names) < n {
			origin := hexOf(r, 40)
			names = append(names, origin+"/index.txt")

			caches := make([]string, 1+r.IntN(3))
			for i := range caches {
				caches[i] = strings.ToLower(uuidOf(r))
			}

			k := max(min(per-1, n-len(names)), 0)
			share := max(k/len(caches), 1)

			for c, id := range caches {
				m := share
				if c == len(caches)-1 {
					m = k - share*(len(caches)-1)
				}

				for _, f := range chromiumSimple()(r, max(m, 0)) {
					names = append(names, path.Join(origin, id, f))
				}
			}
		}

		return names[:n]
	}
}

// nsurlCache is what Foundation's URL cache writes in
// ~/Library/Caches/<bundle identifier>: Cache.db with its -shm and -wal,
// and the bodies too large for the database in fsCachedData, each a file
// named by a UUID.
func nsurlCache() shape {
	return func(r *rand.Rand, n int) []string {
		names := make([]string, 0, n)
		for _, f := range []string{"Cache.db", "Cache.db-shm", "Cache.db-wal"} {
			if len(names) < n {
				names = append(names, f)
			}
		}

		for len(names) < n {
			names = append(names, "fsCachedData/"+uuidOf(r))
		}

		return names
	}
}

// shipIt is the update cache of Squirrel.Mac, the updater of Electron
// applications: ShipItState.plist and an "update.<random>" folder holding
// the downloaded application bundle (Squirrel/SQRLUpdater.m).
func shipIt(app string) shape {
	return func(r *rand.Rand, n int) []string {
		if n == 0 {
			return nil
		}

		names := []string{"ShipItState.plist"}
		dir := "update." + hexOf(r, 7) + "/" + app + ".app/Contents/"
		names = append(names, dir+"Info.plist", dir+"MacOS/"+app)

		for i := 0; len(names) < n; i++ {
			sub := []string{"Resources/app.asar.unpacked/%s", "Resources/%s.lproj/locale.pak",
				"Frameworks/Electron Framework.framework/Versions/A/Resources/%s.pak"}[i%3]
			sub = fmt.Sprintf(sub, words[i%len(words)]+strconv.Itoa(i))

			names = append(names, dir+sub)
		}

		return names[:n]
	}
}

// firefoxCache2 is Firefox's cache2: entries/<SHA-1 in upper-case hex>,
// the doomed folder and the index (netwerk/cache2/CacheFileIOManager.h,
// CacheIndex.cpp).
func firefoxCache2() shape {
	return func(r *rand.Rand, n int) []string {
		names := make([]string, 0, n)
		if n > 0 {
			names = append(names, "index")
		}

		for len(names) < n {
			names = append(names, "entries/"+strings.ToUpper(hexOf(r, 40)))
		}

		return names
	}
}

// webkitCache is WebKit's network cache, which Safari writes: "Version
// <n>/Blobs/<hash>" and "Version <n>/Records/<partition hash>/Resource/
// <hash>" (Source/WebKit/NetworkProcess/cache/NetworkCacheStorage.cpp).
func webkitCache(partitions int) shape {
	return func(r *rand.Rand, n int) []string {
		parts := make([]string, partitions)
		for i := range parts {
			parts[i] = strings.ToUpper(hexOf(r, 40))
		}

		names := make([]string, 0, n)
		if n > 0 {
			names = append(names, "Version 17/salt")
		}

		for i := 0; len(names) < n; i++ {
			h := strings.ToUpper(hexOf(r, 40))
			if i%2 == 0 {
				names = append(names, "Version 17/Blobs/"+h)
			} else {
				names = append(names, "Version 17/Records/"+parts[i%partitions]+"/Resource/"+h)
			}
		}

		return names
	}
}

// homebrewDownloads: "<sha256>--<name>--<version>.<tag>.bottle.tar.gz" and
// its manifest, as Homebrew's downloads folder holds them.
func homebrewDownloads() shape {
	return func(r *rand.Rand, n int) []string {
		var names []string

		for i := 0; len(names) < n; i++ {
			base := fmt.Sprintf("%s--%s--%d.%d.%d", hexOf(r, 64), words[i%len(words)], 1+i%3, i%10, i%7)

			names = append(names, base+".arm64_tahoe.bottle.tar.gz")
			if len(names) < n {
				names = append(names, base+".arm64_tahoe.bottle_manifest.json")
			}
		}

		return names[:n]
	}
}

// cacache is npm's cache: content-v2/sha512/<2>/<2>/<rest> and
// index-v5/<2>/<2>/<rest> (cacache: lib/util/hash-to-segments.js,
// lib/content/path.js, lib/entry-index.js).
func cacache(indexShare float64) shape {
	return func(r *rand.Rand, n int) []string {
		names := make([]string, n)
		idx := int(float64(n) * indexShare)

		for i := range names {
			if i < idx {
				h := hexOf(r, 64)
				names[i] = "index-v5/" + h[:2] + "/" + h[2:4] + "/" + h[4:]
			} else {
				h := hexOf(r, 128)
				names[i] = "content-v2/sha512/" + h[:2] + "/" + h[2:4] + "/" + h[4:]
			}
		}

		return names
	}
}

// pipCache: http-v2/<a>/<b>/<c>/<d>/<e>/<hash> with its .body
// (pip/_internal/network/cache.py), and wheels/<2>/<2>/<2>/<rest>/<wheel>
// (pip/_internal/cache.py).
func pipCache(wheelShare float64) shape {
	return func(r *rand.Rand, n int) []string {
		var names []string

		wheels := int(float64(n) * wheelShare)
		for i := range wheels {
			h := hexOf(r, 56)
			names = append(names, fmt.Sprintf("wheels/%s/%s/%s/%s/%s-1.%d.0-py3-none-any.whl",
				h[:2], h[2:4], h[4:6], h[6:], words[i%len(words)], i%9))
		}

		for len(names) < n {
			h := hexOf(r, 56)
			p := strings.Join(strings.Split(h[:5], ""), "/")
			names = append(names, "http-v2/"+p+"/"+h)

			if len(names) < n {
				names = append(names, "http-v2/"+p+"/"+h+".body")
			}
		}

		return names[:n]
	}
}

// yarnCache is Yarn 1's cache v6: one folder per package,
// "npm-<name>-<version>-<hash>-integrity/node_modules/<name>", holding
// .yarn-metadata.json, .yarn-tarball.tgz and the package
// (src/config.js generateModuleCachePath, src/constants.js).
func yarnCache() shape {
	return func(r *rand.Rand, n int) []string {
		var names []string

		for pkg := 0; len(names) < n; pkg++ {
			name := fmt.Sprintf("%s-%s%d", words[pkg%len(words)], words[(pkg/len(words)+5)%len(words)], pkg/len(words))
			dir := fmt.Sprintf("npm-%s-%d.%d.%d-%s-integrity/node_modules/%s/", name, 1+pkg%4, pkg%13, pkg%7, hexOf(r, 40), name)

			names = append(names, dir+".yarn-metadata.json", dir+".yarn-tarball.tgz", dir+"package.json")

			files := 5 + r.IntN(30)
			for f := 3; f < files && len(names) < n; f++ {
				names = append(names, fmt.Sprintf("%s%s/%s%d.js", dir, []string{"lib", "dist", "src"}[f%3],
					words[(f+pkg)%len(words)], f))
			}
		}

		return names[:n]
	}
}

// pnpmStore is pnpm 10's content-addressable store: files/<2>/<rest> and
// the package index in index/<2>/<rest>-<name>@<version>.json (pnpm 10.0.0
// release notes).
func pnpmStore(indexShare float64) shape {
	return func(r *rand.Rand, n int) []string {
		names := make([]string, n)
		idx := int(float64(n) * indexShare)

		for i := range names {
			h := hexOf(r, 128)
			if i < idx {
				names[i] = fmt.Sprintf("index/%s/%s-%s@1.%d.0.json", h[:2], h[2:64], words[i%len(words)], i%9)
			} else {
				names[i] = "files/" + h[:2] + "/" + h[2:]
			}
		}

		return names
	}
}

// goBuildCache is Go's build cache: README, trim.txt, and
// <2 hex>/<64 hex>-a (action) or -d (output) (cmd/go/internal/cache).
func goBuildCache() shape {
	return func(r *rand.Rand, n int) []string {
		names := make([]string, 0, n)
		for _, f := range []string{"README", "trim.txt"} {
			if len(names) < n {
				names = append(names, f)
			}
		}

		for len(names) < n {
			h := hexOf(r, 64)
			names = append(names, h[:2]+"/"+h+"-a")

			if len(names) < n {
				names = append(names, h[:2]+"/"+h+"-d")
			}
		}

		return names
	}
}

// goModuleCache is GOMODCACHE: the source of each module version in
// <module path>@<version>, and its download in
// cache/download/<module path>/@v/ (list, .info, .mod, .zip, .ziphash)
// (go.dev/ref/mod, "Module cache").
func goModuleCache(modules int) shape {
	return func(_ *rand.Rand, n int) []string {
		per := max(n/modules, 8)

		var names []string

		for m := 0; len(names) < n; m++ {
			mod := fmt.Sprintf("github.com/%s%d/%s-%s", words[m%len(words)], m/len(words), words[(m+3)%len(words)],
				words[(m+11)%len(words)])
			ver := fmt.Sprintf("v%d.%d.%d", m%3, m%17, m%5)
			dl := "cache/download/" + mod + "/@v/"

			names = append(names, dl+"list", dl+ver+".info", dl+ver+".mod", dl+ver+".zip", dl+ver+".ziphash")

			for f := 5; f < per && len(names) < n; f++ {
				dir := []string{"", "internal/", "cmd/" + words[m%len(words)] + "/", "testdata/"}[f%4]
				names = append(names, fmt.Sprintf("%s@%s/%s%s_%d.go", mod, ver, dir, words[(f*7+m)%len(words)], f))
			}
		}

		return names[:n]
	}
}

// mavenRepository: <group path>/<artifact>/<version>/ with the artifact,
// its POM, their checksums and _remote.repositories (Maven's repository
// layout, maven.apache.org/repositories/layout.html).
func mavenRepository() shape {
	groups := []string{"org/apache/commons", "com/google/guava", "io/netty", "org/jetbrains/kotlin",
		"com/fasterxml/jackson/core", "org/springframework"}

	return func(_ *rand.Rand, n int) []string {
		var names []string

		for a := 0; len(names) < n; a++ {
			art := fmt.Sprintf("%s-%s%d", words[a%len(words)], words[(a+7)%len(words)], a/len(words))
			ver := fmt.Sprintf("%d.%d.%d", 1+a%5, a%12, a%4)
			dir := groups[a%len(groups)] + "/" + art + "/" + ver + "/"
			base := dir + art + "-" + ver

			for _, f := range []string{base + ".jar", base + ".pom", base + ".jar.sha1", base + ".pom.sha1",
				dir + "_remote.repositories"} {
				if len(names) < n {
					names = append(names, f)
				}
			}
		}

		return names
	}
}

// gradleModules: caches/modules-2/files-2.1/<group>/<module>/<version>/
// <sha1>/<file> (Gradle's dependency cache; docs.gradle.org,
// "Gradle-managed directories").
func gradleModules() shape {
	return func(r *rand.Rand, n int) []string {
		var names []string

		for a := 0; len(names) < n; a++ {
			group := []string{"org.jetbrains.kotlin", "com.google.guava", "androidx.core", "io.ktor", "org.slf4j"}[a%5]
			mod := fmt.Sprintf("%s-%s%d", words[a%len(words)], words[(a+9)%len(words)], a/len(words))
			ver := fmt.Sprintf("%d.%d.%d", 1+a%3, a%10, a%6)
			dir := "files-2.1/" + group + "/" + mod + "/" + ver + "/"

			for _, f := range []string{mod + "-" + ver + ".jar", mod + "-" + ver + ".pom",
				mod + "-" + ver + ".module", mod + "-" + ver + "-sources.jar"} {
				if len(names) < n {
					names = append(names, dir+hexOf(r, 40)+"/"+f)
				}
			}
		}

		return names
	}
}

// gradleBuildCache: caches/build-cache-1, one file per cache entry, named
// by its 32-hex key.
func gradleBuildCache() shape {
	return func(r *rand.Rand, n int) []string {
		names := make([]string, n)
		for i := range names {
			names[i] = hexOf(r, 32)
		}

		return names
	}
}

// gradleTransforms: caches/transforms-4/<32 hex>/ with metadata.bin and the
// transformed artifact.
func gradleTransforms() shape {
	return func(r *rand.Rand, n int) []string {
		var names []string

		for i := 0; len(names) < n; i++ {
			dir := hexOf(r, 32) + "/"
			names = append(names, dir+"metadata.bin")

			if len(names) < n {
				names = append(names, fmt.Sprintf("%stransformed/%s-%d-api.jar", dir, words[i%len(words)], i))
			}
		}

		return names
	}
}

// cargoCrates: registry/cache/<registry>/<crate>-<version>.crate.
func cargoCrates(crates int) shape {
	return func(_ *rand.Rand, n int) []string {
		names := make([]string, n)
		for i := range names {
			names[i] = cargoCrateName(i%crates) + ".crate"
		}

		return names
	}
}

// cargoSources: registry/src/<registry>/<crate>-<version>/, the crates
// unpacked (Cargo book, "Cargo Home").
func cargoSources(crates int) shape {
	return func(_ *rand.Rand, n int) []string {
		per := max((n+crates-1)/crates, 3)

		var names []string

		for c := 0; len(names) < n; c++ {
			dir := cargoCrateName(c) + "/"
			names = append(names, dir+"Cargo.toml", dir+"Cargo.toml.orig", dir+".cargo_vcs_info.json")

			// Most of a crate's sources in src/, the rest in a few modules.
			for f := 3; f < per && len(names) < n; f++ {
				sub := "src/"
				if f%3 == 0 {
					sub = "src/" + words[(c+f/9)%len(words)] + "/"
				}

				names = append(names, fmt.Sprintf("%s%s%s_%d.rs", dir, sub, words[(f*5+c)%len(words)], f))
			}
		}

		return names[:n]
	}
}

func cargoCrateName(i int) string {
	return fmt.Sprintf("%s-%s%d-%d.%d.%d", words[i%len(words)], words[(i+13)%len(words)], i/len(words), i%2, i%20, i%9)
}

// cargoIndexCache: registry/index/<registry>/.cache, one file per crate,
// in folders by the length and first letters of its name, as the sparse
// index lays them out (Cargo book, "Registry Index").
func cargoIndexCache() shape {
	return func(_ *rand.Rand, n int) []string {
		names := make([]string, n)
		for i := range names {
			name := fmt.Sprintf("%s%s%d", words[i%len(words)], words[(i+13)%len(words)], i/len(words))
			names[i] = ".cache/" + name[:2] + "/" + name[2:4] + "/" + name
		}

		return names
	}
}

// cocoaPodsCache: Pods/Release/<pod>/<version>-<hash>/ and the specs in
// Pods/Specs/Release/<pod>/<version>-<hash>.podspec.json, and Pods/VERSION
// (CocoaPods, lib/cocoapods/downloader/cache.rb).
func cocoaPodsCache() shape {
	return func(r *rand.Rand, n int) []string {
		names := []string{"VERSION"}

		for p := 0; len(names) < n; p++ {
			pod := fmt.Sprintf("%s%s%d", strings.ToUpper(words[p%len(words)][:1])+words[p%len(words)][1:], "Kit", p/len(words))
			slug := fmt.Sprintf("%d.%d.%d-%s", 1+p%6, p%10, p%3, hexOf(r, 5))
			names = append(names, "Specs/Release/"+pod+"/"+slug+".podspec.json")

			files := 10 + r.IntN(40)
			for f := 0; f < files && len(names) < n; f++ {
				names = append(names, fmt.Sprintf("Release/%s/%s/Sources/%s%d.%s", pod, slug, words[(f+p)%len(words)],
					f, []string{"swift", "m", "h"}[f%3]))
			}
		}

		return names[:n]
	}
}

// derivedData is one project's folder in Xcode's DerivedData,
// "<project>-<28 letters>": info.plist, the build's intermediates and
// products (OBJROOT Build/Intermediates.noindex, SYMROOT Build/Products),
// the index store in Index.noindex/DataStore, and build logs.
func derivedData(project string) shape {
	return func(r *rand.Rand, n int) []string {
		names := []string{"info.plist"}
		inter := "Build/Intermediates.noindex/" + project + ".build/Debug-iphonesimulator/" +
			project + ".build/Objects-normal/arm64/"
		prod := "Build/Products/Debug-iphonesimulator/" + project + ".app/"

		for i := 0; len(names) < n; i++ {
			w := words[i%len(words)] + strconv.Itoa(i)

			switch i % 10 {
			case 0, 1, 2, 3:
				names = append(names, inter+w+".o")
			case 4, 5:
				names = append(names, inter+w+".d")
			case 6:
				names = append(names, prod+w+".nib")
			case 7, 8:
				h := hexOf(r, 16)
				names = append(names, "Index.noindex/DataStore/v5/records/"+h[:2]+"/"+w+".swift-"+h)
			default:
				names = append(names, "Logs/Build/"+uuidOf(r)+".xcactivitylog")
			}
		}

		return names[:n]
	}
}

// deviceSupport is one version's folder in iOS DeviceSupport, "<model>
// <version> (<build>)": Info.plist and the copied symbols of the system.
func deviceSupport() shape {
	return func(_ *rand.Rand, n int) []string {
		names := []string{"Info.plist", ".finalized"}

		for i := 0; len(names) < n; i++ {
			dir := []string{"Symbols/System/Library/Frameworks/", "Symbols/System/Library/PrivateFrameworks/",
				"Symbols/usr/lib/"}[i%3]
			w := strings.ToUpper(words[i%len(words)][:1]) + words[i%len(words)][1:]

			if i%3 == 2 {
				names = append(names, fmt.Sprintf("%slib%s%d.dylib", dir, words[i%len(words)], i))
			} else {
				names = append(names, fmt.Sprintf("%s%s%d.framework/%s%d", dir, w, i, w, i))
			}
		}

		return names[:n]
	}
}

// uvCache is uv's cache: CACHEDIR.TAG, .gitignore and its versioned
// buckets (crates/uv-cache/src/lib.rs, CacheBucket).
func uvCache() shape {
	return func(r *rand.Rand, n int) []string {
		names := []string{"CACHEDIR.TAG", ".gitignore"}

		archiveIDs := make([]string, max(n/60, 1))
		for i := range archiveIDs {
			archiveIDs[i] = strings.ToLower(hexOf(r, 21))
		}

		for i := 0; len(names) < n; i++ {
			pkg := words[i%len(words)] + strconv.Itoa(i/len(words))

			switch i % 4 {
			case 0, 1:
				// One unpacked wheel per archive folder, named by a random id.
				id := i % len(archiveIDs)
				names = append(names, fmt.Sprintf("archive-v0/%s/%s%d/%s_%d.py",
					archiveIDs[id], words[id%len(words)], id, words[(i+3)%len(words)], i))
			case 2:
				names = append(names, fmt.Sprintf("wheels-v8/pypi/%s/%s-1.%d.0-py3-none-any.http", pkg, pkg, i%9))
			default:
				names = append(names, fmt.Sprintf("simple-v28/pypi/%s.rkyv", pkg))
			}
		}

		return names[:n]
	}
}

// preCommitCache is pre-commit's store: README, db.db, .lock, and a
// "repo<random>" clone per hook repository (pre_commit/store.py).
func preCommitCache(repos int) shape {
	return func(r *rand.Rand, n int) []string {
		names := []string{"README", "db.db", ".lock"}
		dirs := make([]string, repos)

		for i := range dirs {
			dirs[i] = "repo" + strings.ToLower(hexOf(r, 8))
		}

		for i := 0; len(names) < n; i++ {
			d := dirs[i%repos]
			names = append(names, fmt.Sprintf("%s/%s/%s_%d.%s", d, []string{"src", ".git/objects/pack", "lib"}[i%3],
				words[i%len(words)], i, []string{"py", "pack", "js"}[i%3]))
		}

		return names[:n]
	}
}

// trash: what the user threw away, as it lies at the top of ~/.Trash:
// files, and folders with their contents.
func trash() shape {
	return func(_ *rand.Rand, n int) []string {
		var names []string

		for i := 0; len(names) < n; i++ {
			if i%3 == 0 {
				dir := fmt.Sprintf("%s %s", strings.ToUpper(words[i%len(words)][:1])+words[i%len(words)][1:],
					[]string{"old", "copy", "backup", "2025"}[i%4])
				for f := 0; f < 6 && len(names) < n; f++ {
					names = append(names, fmt.Sprintf("%s/%s_%d.%s", dir, words[(f+i)%len(words)], f, []string{"pdf",
						"png", "txt"}[f%3]))
				}
			} else {
				names = append(names, fmt.Sprintf("%s-%d.%s", words[i%len(words)], i, []string{"zip", "dmg", "mov",
					"pdf", "png"}[i%5]))
			}
		}

		return names[:n]
	}
}
