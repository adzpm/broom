# Project artifacts

`Project artifacts` on the main screen finds the dependency and build
folders inside your projects (`node_modules`, `target`, `build`, `.venv`
and the like) and moves the ones you pick to the Trash. Nothing is
selected for you: each folder shows its project, its kind, its size and
when the project last changed, so that you can pick the stale ones.

```
 BROOM  · PROJECT ARTIFACTS            BY PROJECT, LARGEST FIRST ·  SANDBOX

◻ ▾    2d  ~/Developer/web-shop                            3 items     51 MB
◻     Node.js    node_modules                                          36 MB
◻     Next.js    .next                                                 11 MB
◻     Node.js    dist                                                 3.7 MB
◻ ▾  1.5y  ~/Developer/cli-tool                             1 item     36 MB
◻     Rust       target                                                36 MB
◻ ▾  2.8y  ~/Developer/ml-notebook                         2 items     22 MB
◻     Python     .venv                                                 22 MB
◻     Python     src/model/__pycache__                                184 kB
```

| Key | Action |
|---|---|
| `space` | select or deselect a folder, or every folder of a project |
| `s` | sort by size or by when the project last changed |
| `v` | group by project or by kind |
| `/` | filter by name or path |
| `o` | show the folder, or the project, in Finder |
| `c` | move the selected folders to the Trash (names each one and asks first) |
| `r` | scan again |

## What counts as an artifact

A folder is offered only when all of this holds:

1. **Its name and the project file next to it fit a row of the table
   below.** A name alone is not enough: `node_modules` is offered only
   with a `package.json` beside it, `target` only with a `Cargo.toml`,
   `pom.xml` or `build.sbt`. A `CACHEDIR.TAG` in the folder (the mark a
   tool leaves in a cache it made) is shown as extra evidence, never
   counted as the only one. It is recognized by its presence, a regular
   file at least as long as its signature line, and its content is not
   read: the scan opens no file of yours, so that not even an access time
   changes, and nothing offered depends on the tag anyway.
2. **Git tracks no file in it.** In a git repository a committed
   `vendor`, `dist` or `build` is source, and stays. broom asks git
   itself, read-only (`git ls-files`), with nothing of the repository's
   configuration that would run a program (its file system monitor, its
   hooks). Folders of common names (`build`, `dist`, `vendor`, `deps`,
   `out`, `bin`, `obj`) are offered in a repository only when git
   answered: when git is not installed or cannot tell, they are left out
   and the scan says so. Rows marked *repository only* (`dist` and `build`
   next to `package.json`, `vendor` next to `composer.json` or `go.mod`,
   .NET `bin` and `obj`) are offered only inside a git repository that
   says it tracks nothing in them: outside one, nothing tells what a
   project built from what it ships (an unpacked npm package in
   `~/Downloads` has its `dist` next to its `package.json`), so they are
   not offered there. In a Mercurial, Subversion, Jujutsu or Bazaar
   working tree without `.git`, folders of common names are not offered
   either: only git is asked.
3. **It is a real folder of the home volume, in a place that holds
   projects.** Never a symbolic link, never on another volume, never in
   `~/Library`, the Trash, an application bundle or package, a hidden
   folder, synced storage, or the home of a tool (`~/.nvm`, `~/.cargo`,
   `~/.rustup`, `~/go`, `~/.pyenv`, `~/.gradle`, `~/.m2`, `~/.vscode`,
   Homebrew and conda in the home folder, and the like: those are the
   tools themselves, or caches the junk cleanup's rules cover).

A folder inside an artifact is never looked at: a `node_modules` inside
a `node_modules` is part of the outer one, and a project inside another
project's artifact is not a project.

| Kind | Folder | Next to it, or in it | Rule | Comes back with |
|---|---|---|---|---|
| Node.js | `node_modules` | `package.json` | dependencies | `npm install` |
| Next.js | `.next` | `package.json` | build | `next build` |
| Nuxt | `.nuxt` | `package.json` | build | `nuxt build` |
| SvelteKit | `.svelte-kit` | `package.json` | build | `vite build` |
| Turborepo | `.turbo` | `package.json` | build | |
| Parcel | `.parcel-cache` | `package.json` | build | |
| Angular | `.angular` | `angular.json` | build | |
| Docusaurus | `.docusaurus` | `package.json` | build | |
| Node.js | `dist`, `build` | `package.json`, repository only | build | `npm run build` |
| Rust | `target` | `Cargo.toml` | build | `cargo build` |
| Maven | `target` | `pom.xml` | build | `mvn package` |
| sbt | `target` | `build.sbt` | build | `sbt compile` |
| Swift | `.build` | `Package.swift` | build | `swift build` |
| Gradle | `build`, `.gradle`, `.cxx`, `.externalNativeBuild` | `build.gradle`, `build.gradle.kts`, `settings.gradle`, `settings.gradle.kts` | build | `gradle build` |
| CocoaPods | `Pods` | `Podfile` | dependencies | `pod install` |
| Python | `.venv`, `venv` | `pyvenv.cfg` inside it | dependencies | `python3 -m venv` |
| Python | `__pycache__`, `.pytest_cache`, `.mypy_cache`, `.ruff_cache`, `.tox`, `.nox` | in a Python project: `pyproject.toml`, `setup.py`, `setup.cfg`, `requirements.txt`, `Pipfile`, `tox.ini`, `noxfile.py`, `poetry.lock` or `uv.lock` next to it or in a folder above | build | |
| Dart | `.dart_tool` | `pubspec.yaml` | build | `dart pub get` |
| Flutter | `build` | `pubspec.yaml` | build | `flutter build` |
| Terraform | `.terraform` | a `*.tf` file | dependencies | `terraform init` |
| Xcode | `DerivedData` | a `*.xcodeproj` or `*.xcworkspace` | build | |
| Zig | `zig-cache`, `.zig-cache`, `zig-out` | `build.zig` | build | `zig build` |
| Elixir | `_build` | `mix.exs` | build | `mix compile` |
| Elixir | `deps` | `mix.exs` | dependencies | `mix deps.get` |
| PHP | `vendor` | `composer.json`, repository only | dependencies | `composer install` |
| Go | `vendor` | `go.mod`, repository only | dependencies | `go mod vendor` |
| .NET | `bin`, `obj` | a `*.csproj`, `*.fsproj` or `*.vbproj`, repository only | build | `dotnet build` |
| Haskell | `.stack-work` | `stack.yaml` | build | `stack build` |
| Haskell | `dist-newstyle` | `cabal.project` or a `*.cabal` | build | `cabal build` |
| Elm | `elm-stuff` | `elm.json` | dependencies | |

The table is `kinds` in `internal/modules/artifacts/kinds.go`, and a
test keeps this page and it together. When a folder name stands in
several rows, the first row whose project file is there decides.

## Everything goes to the Trash

- **Nothing is removed for good.** A `node_modules` or a virtual
  environment does not always come back the same from a lock file (a
  package that was removed from its registry, a version that changed
  under the same number), so every folder goes to the Trash, and `broom
  undo` brings it back. The space is freed when the Trash is emptied: the
  screen and the confirmation say so.
- **In use.** A folder a running program has something open in (a
  `node` running from `node_modules`, Python from `.venv`), or of a
  project in which a program works (a shell whose current folder is the
  project), is marked `in use` and is not selected for you; it is taken
  only if you select it on its own row. This is asked with `lsof` again
  right before the confirmation. When the list of open files cannot be
  read, every folder counts as possibly in use.
- **Checked again right before it moves.** The folder must still be the
  one the scan saw (a package installed into it since leaves it where it
  is), its project file must still be next to it, and git must still
  track nothing in it.
- **Age.** A project's age is when a file in it last changed, outside its
  artifacts and its hidden folders: installing `node_modules` again does
  not make an old project new.

## Where it looks

The home folder, unless the configuration names other folders, without
entering what is left out above, and without entering a folder you
excluded (`exclude` in the configuration): a folder that is excluded,
lies in an exclusion or holds one is never offered.

```json
{"artifacts": {"folders": ["~/Projects", "~/work"]}}
```

`artifacts.folders` takes folders inside the home folder. One that
cannot be searched (missing, outside the home folder, on another volume,
in `~/Library` or another place that holds no projects) is named with
the reason, by `scan` and `clean` (`Warning: the folder ~/Projets was not
searched: not found`) and in the details pane of the interface.

The scan reads folders and the attributes of files, never a file's
contents, so it changes nothing on disk, not even access times; git reads
its own index. A folder that is offered is walked once to measure it,
and nothing inside it is judged; a project's other folders are walked
for their dates.

## Command line

```sh
broom scan --module artifacts                     # what is there, by rule
broom scan --module artifacts --json              # with the kind, the project and its date in "note"
broom clean --module artifacts --path ~/code/app/node_modules --dry-run
broom clean --module artifacts --path ~/code/app/node_modules --path ~/code/tool/target
broom undo --last                                 # put back what that run trashed
```

Nothing is chosen for you here either: `clean` takes only the folders
named with `--path` (absolute paths), each of which must be an artifact
this scan found, all of them or none. `--rule` alone and `--yes` alone
take nothing. A folder in use is refused unless `--include-running` is
given. `--dry-run` lists exactly what a run would take.

## Rules

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `artifacts-dependencies` | caution | to Trash | Packages a package manager installed into a project. |
| `artifacts-build` | caution | to Trash | What a build or a tool made inside a project. |

Switching a rule off (in the settings, or `"rules":
{"artifacts-build": false}`) leaves its folders out of the scan and out
of `clean`.
