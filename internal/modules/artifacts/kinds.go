package artifacts

import (
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// Kind is one row of the table of what counts as an artifact: a folder
// of one of a few names, and the project file that explains it.
//
// The table is the one place that says what this module offers.
// docs/ARTIFACTS.md lists it for the user; a test keeps the two
// together.
type Kind struct {
	// Tool names the ecosystem the folder belongs to, as it is shown:
	// "Node.js", "Rust". A proper name, never translated.
	Tool string
	// Names are the folder names of the kind, exactly as tools make
	// them.
	Names []string
	// Next are the project files, one of which must lie next to the
	// folder: an exact name, or "*.tf" for any name with that ending.
	Next []string
	// Holds are files one of which must lie directly inside the
	// folder, as pyvenv.cfg does in a virtual environment.
	Holds []string
	// Python says that the folder belongs to a Python project: one of
	// pythonMarks lies next to it or in a folder above it, up to the
	// folder that was searched.
	Python bool
	// InRepo says that the folder is offered only inside a git
	// repository, when git says it tracks nothing in it: without that,
	// a folder of this name next to this file may be what a project
	// ships (a dist folder in an npm package that was unpacked).
	InRepo bool
	// Rule is the rule the folder goes under.
	Rule string
	// Again is the command that makes the folder again, shown in the
	// details; empty when the tool makes it by itself.
	Again string
}

// Names that stand in several rows.
const (
	packageJSON = "package.json"
	build       = "build"
	target      = "target"
	vendor      = "vendor"
)

// kinds is the table. A folder name may stand in several rows: the
// first row whose project file is there decides.
var kinds = []Kind{
	{Tool: "Node.js", Names: []string{"node_modules"}, Next: []string{packageJSON}, Rule: RuleDependencies,
		Again: "npm install"},
	{Tool: "Next.js", Names: []string{".next"}, Next: []string{packageJSON}, Rule: RuleBuild, Again: "next build"},
	{Tool: "Nuxt", Names: []string{".nuxt"}, Next: []string{packageJSON}, Rule: RuleBuild, Again: "nuxt build"},
	{Tool: "SvelteKit", Names: []string{".svelte-kit"}, Next: []string{packageJSON}, Rule: RuleBuild,
		Again: "vite build"},
	{Tool: "Turborepo", Names: []string{".turbo"}, Next: []string{packageJSON}, Rule: RuleBuild},
	{Tool: "Parcel", Names: []string{".parcel-cache"}, Next: []string{packageJSON}, Rule: RuleBuild},
	{Tool: "Angular", Names: []string{".angular"}, Next: []string{"angular.json"}, Rule: RuleBuild},
	{Tool: "Docusaurus", Names: []string{".docusaurus"}, Next: []string{packageJSON}, Rule: RuleBuild},
	{Tool: "Node.js", Names: []string{"dist", build}, Next: []string{packageJSON}, InRepo: true,
		Rule: RuleBuild, Again: "npm run build"},
	{Tool: "Rust", Names: []string{target}, Next: []string{"Cargo.toml"}, Rule: RuleBuild, Again: "cargo build"},
	{Tool: "Maven", Names: []string{target}, Next: []string{"pom.xml"}, Rule: RuleBuild, Again: "mvn package"},
	{Tool: "sbt", Names: []string{target}, Next: []string{"build.sbt"}, Rule: RuleBuild, Again: "sbt compile"},
	{Tool: "Swift", Names: []string{".build"}, Next: []string{"Package.swift"}, Rule: RuleBuild,
		Again: "swift build"},
	{Tool: "Gradle", Names: []string{build, ".gradle", ".cxx", ".externalNativeBuild"}, Next: gradleFiles,
		Rule: RuleBuild, Again: "gradle build"},
	{Tool: "CocoaPods", Names: []string{"Pods"}, Next: []string{"Podfile"}, Rule: RuleDependencies,
		Again: "pod install"},
	{Tool: "Python", Names: []string{".venv", "venv"}, Holds: []string{"pyvenv.cfg"}, Rule: RuleDependencies,
		Again: "python3 -m venv"},
	{Tool: "Python", Names: []string{"__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache", ".tox", ".nox"},
		Python: true, Rule: RuleBuild},
	{Tool: "Dart", Names: []string{".dart_tool"}, Next: []string{"pubspec.yaml"}, Rule: RuleBuild,
		Again: "dart pub get"},
	{Tool: "Flutter", Names: []string{build}, Next: []string{"pubspec.yaml"}, Rule: RuleBuild,
		Again: "flutter build"},
	{Tool: "Terraform", Names: []string{".terraform"}, Next: []string{"*.tf"}, Rule: RuleDependencies,
		Again: "terraform init"},
	{Tool: "Xcode", Names: []string{"DerivedData"}, Next: []string{"*.xcodeproj", "*.xcworkspace"}, Rule: RuleBuild},
	{Tool: "Zig", Names: []string{"zig-cache", ".zig-cache", "zig-out"}, Next: []string{"build.zig"},
		Rule: RuleBuild, Again: "zig build"},
	{Tool: "Elixir", Names: []string{"_build"}, Next: []string{"mix.exs"}, Rule: RuleBuild, Again: "mix compile"},
	{Tool: "Elixir", Names: []string{"deps"}, Next: []string{"mix.exs"}, Rule: RuleDependencies,
		Again: "mix deps.get"},
	{Tool: "PHP", Names: []string{vendor}, Next: []string{"composer.json"}, InRepo: true, Rule: RuleDependencies,
		Again: "composer install"},
	{Tool: "Go", Names: []string{vendor}, Next: []string{"go.mod"}, InRepo: true, Rule: RuleDependencies,
		Again: "go mod vendor"},
	{Tool: ".NET", Names: []string{"bin", "obj"}, Next: []string{"*.csproj", "*.fsproj", "*.vbproj"}, InRepo: true,
		Rule: RuleBuild, Again: "dotnet build"},
	{Tool: "Haskell", Names: []string{".stack-work"}, Next: []string{"stack.yaml"}, Rule: RuleBuild,
		Again: "stack build"},
	{Tool: "Haskell", Names: []string{"dist-newstyle"}, Next: []string{"cabal.project", "*.cabal"}, Rule: RuleBuild,
		Again: "cabal build"},
	{Tool: "Elm", Names: []string{"elm-stuff"}, Next: []string{"elm.json"}, Rule: RuleDependencies},
}

// gradleFiles are the build files of a Gradle project.
var gradleFiles = []string{"build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts"}

// pythonMarks are the files that make a folder a Python project.
var pythonMarks = []string{
	"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", "Pipfile", "tox.ini", "noxfile.py",
	"poetry.lock", "uv.lock",
}

// generic are folder names that mean many things besides build output
// or dependencies. Inside a git repository such a folder is offered
// only when git says it tracks nothing in it: when git is missing or
// cannot tell, it is not offered at all.
var generic = []string{build, "dist", vendor, "deps", "out", "bin", "obj"}

// Generic reports whether a folder name is one of the common ones that
// git has to vouch for.
func Generic(name string) bool { return slices.Contains(generic, name) }

// Kinds returns the table, for the documentation test.
func Kinds() []Kind { return slices.Clone(kinds) }

// named reports whether any kind is about a folder of that name.
func named(name string) bool {
	return slices.ContainsFunc(kinds, func(k Kind) bool { return slices.Contains(k.Names, name) })
}

// listing is what a folder holds directly, by name, sorted.
type listing []string

func (l listing) has(name string) bool {
	_, found := slices.BinarySearch(l, name)

	return found
}

// any reports whether one of the names or patterns is in the listing.
func (l listing) any(patterns []string) bool {
	for _, p := range patterns {
		suffix, isPattern := strings.CutPrefix(p, "*")

		switch {
		case !isPattern && l.has(p):
			return true
		case isPattern && slices.ContainsFunc(l, func(name string) bool {
			return len(name) > len(suffix) && strings.HasSuffix(name, suffix)
		}):
			return true
		}
	}

	return false
}

// projectFiles are the project files of every row of the table.
var projectFiles = func() []string {
	var files []string

	for _, k := range kinds {
		for _, f := range k.Next {
			if !slices.Contains(files, f) {
				files = append(files, f)
			}
		}
	}

	return files
}()

// projectHere reports whether a folder is a project: it holds a
// project file of the table, a Python project's file, or a virtual
// environment.
func projectHere(dir string, names listing) bool {
	if names.any(projectFiles) || names.python() {
		return true
	}

	for _, env := range []string{".venv", "venv"} {
		var st unix.Stat_t

		if names.has(env) && unix.Lstat(filepath.Join(dir, env, "pyvenv.cfg"), &st) == nil {
			return true
		}
	}

	return false
}

// python reports whether a folder with this listing is a Python
// project.
func (l listing) python() bool { return l.any(pythonMarks) }

// match finds the kind of a folder of that name in a folder with the
// listing beside, given whether a Python project holds it and what the
// folder itself holds (asked only for kinds that look inside). Nil
// when no row of the table fits.
func match(name string, beside listing, inPython bool, holds func(name string) bool) *Kind {
	for i := range kinds {
		k := &kinds[i]
		if !slices.Contains(k.Names, name) {
			continue
		}

		switch {
		case len(k.Next) > 0 && beside.any(k.Next):
			return k
		case len(k.Holds) > 0 && slices.ContainsFunc(k.Holds, holds):
			return k
		case k.Python && inPython:
			return k
		}
	}

	return nil
}

// evidence names what made a folder fit its row: the project file
// next to it, or the file inside it. Empty for a Python folder that a
// project above vouches for.
func evidence(k *Kind, beside listing, holds func(name string) bool) string {
	for _, p := range k.Next {
		suffix, isPattern := strings.CutPrefix(p, "*")
		if !isPattern && beside.has(p) {
			return p
		}

		if isPattern {
			for _, name := range beside {
				if len(name) > len(suffix) && strings.HasSuffix(name, suffix) {
					return name
				}
			}
		}
	}

	for _, h := range k.Holds {
		if holds(h) {
			return h
		}
	}

	return ""
}
