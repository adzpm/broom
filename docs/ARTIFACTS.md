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
   `pom.xml` or `build.sbt`. The project file is a regular file: a link
   of that name, or a folder, is not one (the packages Xcode keeps as
   folders, `*.xcodeproj` and `*.xcworkspace`, excepted). A
   `CACHEDIR.TAG` in the folder (the mark a tool leaves in a cache it
   made) is shown as extra evidence, never counted as the only one. It
   is recognized by its presence, a regular file at least as long as
   its signature line, and its content is not read: the scan opens no
   file of yours, so that not even an access time changes, and nothing
   offered depends on the tag anyway.
2. **Git vouches for it.** No git repository the folder lies in (its
   own, and every one above it) tracks a file in it: a committed
   `vendor`, `dist` or `build` is source, and stays. What more is asked
   depends on the name, as the column *Git* of the table says:
   - **ignored**: the name is an ordinary word (`build`, `dist`,
     `vendor`, `deps`, `bin`, `obj`, `Pods`). New work that is not
     committed yet is not tracked either, so such a folder is offered
     only when its own repository, a git one, ignores it (its
     `.gitignore` or `.git/info/exclude` names it). Outside a git
     repository, in a Mercurial, Subversion, Jujutsu or Bazaar working
     tree, and when git cannot answer, it is not offered (an unpacked
     npm package in `~/Downloads` has its `dist` next to its
     `package.json`), and the scan says in which repositories git could
     not answer.
   - **not tracked**: the name is unmistakable with its project file
     (`node_modules`, a virtual environment holding `pyvenv.cfg`,
     `target` next to `Cargo.toml`, the folders tools name with a dot).
     It is offered when no repository tracks a file in it, outside any
     repository on the project file alone, and also when git could not
     answer.

   The details of each folder say what was established: "Git ignores
   it", "No file in it is tracked by git", "Git could not answer for its
   repository", or that git was not asked (no repository, or one of
   another kind). Your own global ignore file (`~/.config/git/ignore`)
   is not read, so what only it ignores is not taken for ignored.

   broom asks git itself (`git ls-files` and `git check-ignore`), and
   git reads what it reads for that: the index, the repository's
   configuration and its ignore files. Nothing of the repository's
   configuration that would run a program is let run: its file system
   monitor and hooks are switched off, and git may use no transport and
   fetch nothing, so a repository that names a remote program (an
   `ext::` remote, `uploadpack`, `core.sshCommand`) cannot make a
   missing object run it, whatever the version of git. No configuration
   of yours or of the system is read, and git runs with nothing of
   broom's own environment. A repository git could not be asked about
   without changing it or waiting on it is not asked, and counts as git
   not answering: one with a split index (git sets the date of the
   shared index every time it reads it), and one where a file git would
   read (the index, `HEAD`, the configuration, an ignore file) is not a
   regular file. Git that writes an error as it answers (an index it
   cannot read in full) has not answered. An ignore file that the
   repository's configuration names elsewhere (`core.excludesFile`) is
   not read. What broom does not check before git runs can still keep
   git waiting (a configuration that includes a named pipe through
   `include.path`): each question then waits until git's limit of 10
   seconds and counts as not answered. Such repositories wait side by
   side, not one after another, so together they delay a scan by about
   that limit once, and the scan can be stopped meanwhile. The scan's
   warning says what git could not do in which repository: tell what it
   tracks, tell what it ignores, or be asked at all (a split index).
   Names are compared as a Mac volume compares them: a folder renamed from `Проект` to `проект` is
   still the folder git tracks files in, in any letter case and with
   accented letters written either way.
3. **It is a real folder of the home volume, in a place that holds
   projects.** Never a symbolic link, never on another volume, never in
   `~/Library`, the Trash, an application bundle or package, a hidden
   folder, synced storage, or the home of a tool (`~/.nvm`, `~/.cargo`,
   `~/.rustup`, `~/go`, `~/.pyenv`, `~/.gradle`, `~/.m2`, `~/.vscode`,
   Homebrew and conda in the home folder, and the like: those are the
   tools themselves, or caches the junk cleanup's rules cover). This is
   asked of the folder itself as well as of the folders on the way:
   `~/.gradle` is Gradle's own, whatever lies next to it. Nothing
   directly in the home folder is offered, and the home folder is no
   project: a stray `package.json` or `requirements.txt` there does not
   make the folders below part of "the project ~".

A folder inside an artifact is never looked at: a `node_modules` inside
a `node_modules` is part of the outer one, and a project inside another
project's artifact is not a project.

| Kind | Folder | Next to it, or in it | Git | Rule | Comes back with |
|---|---|---|---|---|---|
| Node.js | `node_modules` | `package.json` | not tracked | dependencies | `npm install` |
| Next.js | `.next` | `package.json` | not tracked | build | `next build` |
| Nuxt | `.nuxt` | `package.json` | not tracked | build | `nuxt build` |
| SvelteKit | `.svelte-kit` | `package.json` | not tracked | build | `vite build` |
| Turborepo | `.turbo` | `package.json` | not tracked | build | |
| Parcel | `.parcel-cache` | `package.json` | not tracked | build | |
| Angular | `.angular` | `angular.json` | not tracked | build | |
| Docusaurus | `.docusaurus` | `package.json` | not tracked | build | |
| Node.js | `dist`, `build` | `package.json` | ignored | build | `npm run build` |
| Rust | `target` | `Cargo.toml` | not tracked | build | `cargo build` |
| Maven | `target` | `pom.xml` | not tracked | build | `mvn package` |
| sbt | `target` | `build.sbt` | not tracked | build | `sbt compile` |
| Swift | `.build` | `Package.swift` | not tracked | build | `swift build` |
| Gradle | `build` | `build.gradle`, `build.gradle.kts`, `settings.gradle`, `settings.gradle.kts` | ignored | build | `gradle build` |
| Gradle | `.gradle`, `.cxx`, `.externalNativeBuild` | `build.gradle`, `build.gradle.kts`, `settings.gradle`, `settings.gradle.kts` | not tracked | build | `gradle build` |
| CocoaPods | `Pods` | `Podfile` | ignored | dependencies | `pod install` |
| Python | `.venv`, `venv` | `pyvenv.cfg` inside it | not tracked | dependencies | `python3 -m venv` |
| Python | `__pycache__`, `.pytest_cache`, `.mypy_cache`, `.ruff_cache`, `.tox`, `.nox` | in a Python project: `pyproject.toml`, `setup.py`, `setup.cfg`, `requirements.txt`, `Pipfile`, `tox.ini`, `noxfile.py`, `poetry.lock` or `uv.lock` next to it or in a folder above | not tracked | build | |
| Dart | `.dart_tool` | `pubspec.yaml` | not tracked | build | `dart pub get` |
| Flutter | `build` | `pubspec.yaml` | ignored | build | `flutter build` |
| Terraform | `.terraform` | a `*.tf` file | not tracked | dependencies | `terraform init` |
| Xcode | `DerivedData` | a `*.xcodeproj` or `*.xcworkspace` | not tracked | build | |
| Zig | `zig-cache`, `.zig-cache`, `zig-out` | `build.zig` | not tracked | build | `zig build` |
| Elixir | `_build` | `mix.exs` | not tracked | build | `mix compile` |
| Elixir | `deps` | `mix.exs` | ignored | dependencies | `mix deps.get` |
| PHP | `vendor` | `composer.json` | ignored | dependencies | `composer install` |
| Go | `vendor` | `go.mod` | ignored | dependencies | `go mod vendor` |
| .NET | `bin`, `obj` | a `*.csproj`, `*.fsproj` or `*.vbproj` | ignored | build | `dotnet build` |
| Haskell | `.stack-work` | `stack.yaml` | not tracked | build | `stack build` |
| Haskell | `dist-newstyle` | `cabal.project` or a `*.cabal` | not tracked | build | `cabal build` |
| Elm | `elm-stuff` | `elm.json` | not tracked | dependencies | |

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
  right before the confirmation, and once more right before each folder
  moves. lsof runs with a UTF-8 locale whatever broom was started with,
  and the names it prints are decoded (`\xNN`, `\t`, `\\`, `^A`); a name
  it printed that cannot be decoded counts for every folder it may lie
  in. When the list of open files cannot be had in full (lsof failed,
  was stopped at its time limit, or printed what broom cannot read),
  every folder counts as possibly in use, never as free. What macOS
  opens only to read (Spotlight's importer, Quick Look's thumbnail makers)
  does not make a folder in use: see
  [What macOS only reads](RULES.md#what-macos-only-reads).
- **Checked again right before it moves.** The folder must still be the
  one the scan saw (a package installed into it since leaves it where it
  is), its project file must still be next to it, git must still vouch
  for it as at the scan, and no running program may have opened it or
  started working in its project since the confirmation (a folder that
  was in use at the confirmation goes only because you selected it on
  its own row).
- **Age.** A project's age is when a file in it last changed, outside its
  artifacts and its hidden folders: installing `node_modules` again does
  not make an old project new.

## Where it looks

The home folder, unless the configuration names other folders, without
entering what is left out above, and without entering a folder you
excluded (`exclude` in the configuration): a folder that is excluded,
lies in an exclusion or holds one is never offered, whatever the letter
case the exclusion is written in.

```json
{"artifacts": {"folders": ["~/Projects", "~/work"]}}
```

`artifacts.folders` takes folders inside the home folder, spelled as the
volume spells them whatever the letter case they are written in. One
that cannot be searched (missing, outside the home folder, on another
volume, in `~/Library` or another place that holds no projects) is named
with the reason, by `scan` and `clean` (`Warning: the folder ~/Projets
was not searched: not found`) and on the screen, in a group "Not
searched" at the end of the list. A folder that is searched is searched
whatever it holds: a home folder with Dropbox's settings in
`~/.dropbox` is still the home folder.

The scan reads folders and the attributes of files, never the contents
of a file of yours, and changes nothing on disk. Git reads what it needs
to answer: the index and configuration of a repository, and the
repository's ignore files on the way to the folders it is asked about
(which moves their access times, as any read does), and writes nothing. A folder that is offered is walked once to measure it,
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
