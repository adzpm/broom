# Architecture

This document is for whoever adds the next module. It says what exists, what
you may rely on, and how to add a module as **one new package plus one
registration file**, without editing a file another module's author is also
editing.

## Map

```
cmd/broom              entry point, version stamping
internal/core          domain types: Rule, Finding, Risk, Disposal, Stamp
internal/env           the world a run lives in: roots, processes, clock
internal/env/envtest   throwaway environments for tests
internal/fsscan        read-only measuring: allocated size, hard links once
internal/safedelete    THE ONLY PLACE THAT REMOVES OR MOVES FILES
internal/config        user settings: language, motion, limits, exclusions, rules on/off
internal/i18n          the language: catalogs, plural forms, numbers, sizes, dates, capitals
internal/why           why the engine left an entry alone, in the language in force
internal/macprefs      what the user chose in macOS: languages, Reduce motion (read only)
internal/module        the Module interface
internal/registry      the list of modules, one file per module
internal/launchd       THE ONLY PLACE THAT CHANGES WHAT launchd DOES (launchctl; codesign, open)
internal/docker        THE ONLY PLACE THAT SPEAKS TO A DOCKER DAEMON (Engine API over a unix socket of this Mac)
internal/simctl        simulators read from disk; THE ONLY PLACE THAT RUNS xcrun simctl (list, delete)
internal/plist         reads property lists from files nobody vouches for
internal/userfiles     what in a home folder is not the user's own file (shared by large and dupes)
internal/modules/junk  the junk cleanup module (the reference module)
internal/history       the removal log as an undo sees it: runs, and where each trashed entry stands
internal/modules/large large and old files: rules narrowed per finding, own screen
internal/modules/undo  the undo screen (listed as a module; it has no rules and removes nothing)
internal/modules/dupes the duplicate finder: one copy of each set stays; own screen
internal/modules/uninstall  the application uninstaller (rules written by its scan)
internal/modules/startup
                       the startup items module: launch agents, login items
internal/modules/diskusage
                       disk usage; THE ONLY PLACE THAT REMOVES A LOCAL SNAPSHOT (tmutil.go)
internal/modules/updates
                       the list of outdated applications; THE ONLY PLACE THAT GOES ONLINE
internal/homebrew      THE ONE READER OF HOMEBREW'S CASKROOM, and of its cask data on disk (runs no brew)
internal/modules/artifacts
                       project artifacts: dependency and build folders, vouched for by git
internal/ui            theme, motion, checkbox tree, Flow (scan/review/confirm/clean/summary)
internal/shell         main screen, masthead, key hints, help overlay
internal/settings      the settings screen
internal/cli           command tree: scan, clean, rules, the interface
scripts/sandbox.sh     builds a fixture home to try broom on
scripts/sandbox-containers.sh  adds a simulated Docker and Xcode to one
scripts/screens.sh     lists the screens of docs/screens; captures them in tmux (slow)
internal/screens       captures docs/screens in the process, in seconds (tests only)
```

Dependencies point one way: `i18n` knows nothing of the rest, and
everything that speaks to a person uses it; `core` and `env` know nothing of the rest;
`safedelete` and `fsscan` build on them; `plist` on nothing; `launchd` on
`safedelete` (for the log) and `plist`; `ui` builds on those; `module` on
`ui`; modules on all of the above; `registry`, `shell` and `cli` tie it
together. `ui` never imports `module`, and nothing imports a module except
its registration file. `history` builds on `safedelete` and is shared by
the `undo` command (`cli`) and the undo screen (`modules/undo`).

## The one rule

**Only `internal/safedelete` removes, moves, overwrites or truncates
files** (and moves them back: restoring from the Trash is an engine
operation too). No `os.Remove`, `os.RemoveAll`, `os.Rename`, no `os.Create`,
`os.WriteFile` or `os.OpenFile`, no `unlink`, no raw system call, no `rm`
through `os/exec`, no dot import of `os`, and no `Remove`, `RemoveAll`,
`Rename` or `Truncate` method on any value, anywhere else in production
code. Two things enforce it:

- `TestOnlyTheEngineRemovesFiles` (`internal/safedelete/only_here_test.go`)
  parses every production source file and fails on a forbidden call. It runs
  with plain `go test`.
- `forbidigo` in `.golangci.yml` reports the same calls at lint time.

A function of the C library is called past `golang.org/x/sys/unix` in
one place: the disk usage module lists folders with `getattrlistbulk`,
which that package does not wrap, through a trampoline of its own
(`internal/modules/diskusage/bulk_darwin.go` and its two assembly
files). The same test holds the directives that reach the C library
(`//go:cgo_import_dynamic`, `//go:linkname`) and every assembly file to
that one function, written out (`libcDirectives`, `libcAssembly`). It
depends on the runtime's `syscall.syscall6`, which Go keeps for
`golang.org/x/sys/unix` (go.dev/issue/67401), and on the linker taking
`//go:cgo_import_dynamic` without cgo: a Go release that removed or
changed either would fail the build, at the link, not the walk.

The settings file is the one other file broom writes, and writing over a
file destroys what it held: `safedelete.WriteSettings` writes it, to
`~/Library/Application Support/broom/config.json` and nowhere else,
atomically and for the user alone (see [Settings](#settings)). It
changes nothing of the engine.

Running an external program is reserved the same way. Ten files may,
and only the programs named for them, by constants holding an absolute
path: `internal/env/procs.go` (`ps`, `lsappinfo`),
`internal/modules/large/commands.go` (`lsof`, `mdls`, `open -R`),
`internal/modules/junk/commands.go` (`lsof`, for the files of Safari's
history and cookies, and for every file the user's processes hold open,
which every rule that removes for good asks about),
`internal/modules/uninstall/tools.go` (`codesign`, `mdls`, `mdfind`,
`launchctl list`, `pkgutil --pkgs`, `--pkg-info-plist` and `--files`),
`internal/modules/diskusage/tools.go` (`osascript -l JavaScript -e`,
which asks Foundation for the capacities of a volume, `diskutil apfs
listSnapshots -plist`, `tmutil status -X`, which says whether Time
Machine is backing up, and `tmutil destinationinfo -X`, which says
whether a Time Machine disk is set up), `internal/modules/updates/open.go` (`open`, for
an App Store page the user asked for with a key) and
`internal/modules/artifacts/commands.go` (`git ls-files` and `git
check-ignore`, from the Command Line Tools, Xcode or Homebrew and never
through the `/usr/bin/git` stub, which asks macOS to install developer
tools; `lsof`; `open -R`), all read-only,
`internal/launchd/system.go`
(`launchctl`, `codesign`, `dsmemberutil`, `open`), the one place that
changes what launchd does (see
[Changing system state](#changing-system-state)). `internal/simctl/system.go`
runs `xcrun` and `xcodebuild` after a confirmation, and `id -P` and `ps`
(read-only), only the exact commands its package's `Allowed` takes (see
[What another program removes](#what-another-program-removes)).
`internal/docker` runs no program: it sends the Docker Engine API's
requests over a unix socket of this Mac.
`internal/modules/diskusage/tmutil.go` runs `tmutil deletelocalsnapshots
<date>`, the one place that removes a local Time Machine snapshot the
user chose (see [Local snapshots](#local-snapshots)). The same test holds the
uninstaller's `launchctl` to its first argument: `list`, written out at
the call, and nothing else; its `pkgutil` to `--pkgs`,
`--pkg-info-plist` and `--files` (never `--forget`, which needs an
administrator); and the disk usage module's programs to
one whole command line each (`exactly`): `diskutil apfs listSnapshots
-plist <mount point>`, since diskutil can also remove a snapshot,
`tmutil status -X` and `tmutil destinationinfo -X` in `tools.go` and
`tmutil deletelocalsnapshots <date>`
in `tmutil.go`, since tmutil can also thin every snapshot of a disk or
remove them all by its mount point, and
`osascript -l JavaScript -e capacityScript <mount point>`, the script
being that string constant at the top of the file and no other, since
osascript runs any script it is given. The mount point must be the
parameter `mount` of the function, which nothing assigns to (osascript
would take "-e<script>" there as a second script; at run time both tools
also refuse what is not an absolute path). The date of `tmutil
deletelocalsnapshots` must be the parameter `date` of a function that
begins with `if !tmDate(date) { ...; return ... }` (`guarded`): only the
exact form of a Time Machine date reaches tmutil, never a mount point.
One argument more, a spread,
a variable, a shadowing name or another constant in place of a word is
a violation; a program's path constant that a local name shadows is one
too, for every file. Every one of these tools has a limit of time;
one that hangs is stopped, and its answer counts as unknown.

A module describes what should go; the engine decides whether it may, and
does it. If your module seems to need its own deletion, it needs a new
`core.Disposal` or a new engine feature instead: raise it, do not work
around it.

Tests may use the `os` package freely to build and break fixtures. They may
not run the engine against real paths, and cannot: inside a test binary the
engine refuses every rule root outside the temporary directory
(`ErrTestGuard`).

## Adding a module

1. Create `internal/modules/<name>/` with a type that implements
   `module.Module` and a constructor `func New() module.Module`.
2. Create `internal/registry/<name>.go`:

   ```go
   package registry

   import "github.com/adzpm/broom/internal/modules/<name>"

   func init() { Register(<name>.New) }
   ```

That is all. The module appears on the main screen, and `broom scan
--module <name>`, `broom clean --module <name>` and `broom rules --module
<name>` work.

The main screen gives every module three rows (title, description, a gap)
while all of them fit. When they do not, each gets one row, title and
description side by side; when even that does not fit, the list scrolls
with the cursor and says how many modules are above and below. Eight
modules fit an 80x24 terminal without scrolling, so a new module never
pushes another off the screen.

A module whose work is not scanning and cleaning, and is done by a command
of its own, implements `Command() string` (undo returns `"undo"`): `scan`,
`clean` and `rules` then refuse it and point at that command instead of
answering "Nothing to clean".

Whatever a command prints for a person goes through three functions of
`internal/core`, because a file name may hold a line feed, an escape
sequence, a mark that turns the direction of the text:

- `core.Visible(name)` for a name or a path: as it is when every
  character of it draws, otherwise as a double-quoted Go string with the
  rest written out (`"a\x1b[2J\nb"`). The quotes keep a backslash in a
  name apart from an escape.
- `core.OneLine(text)` for a sentence that may hold a name (the reason of
  a refusal, the title of a rule written from an application's name):
  the same escapes, no quotes.
- `core.TextWriter(w)` around the writer itself: the net under both. It
  lets line feeds and tabs pass, which the output is made of, and
  escapes every other character that does not draw, so a text nobody
  thought of cannot move the cursor. It cannot tell a line feed of the
  program from one in a name: that is what `Visible` is for.

`cli.App` prints text through such a writer and hands JSON, and the
`Out` of a module's own command or report, the writer as it was given:
JSON stays exact, and a module wraps what it prints for a person
(`diskusage.Report`, `startup`'s `command.text`). A new command does the
same; `TestNoCommandPrintsAFileNameAsItIs` (`internal/cli`) runs every
command over a home full of hostile names.

A module that brings a command of its own *besides* `scan` and `clean`
implements `module.Commander`:

```go
type Commander interface {
    CommandLine(c CommandContext) *cli.Command   // mounted as 'broom <name> ...'
}
```

`CommandContext` gives it what the other commands have: `Deps()` loads the
environment, the configuration and the engine; `Out`, `In` and
`Interactive` are where to print, where to read an answer, and whether
there is a terminal to ask in. The startup module uses it for `broom
startup disable <label>`, which is not a removal and so does not fit
`clean`.

Conventions that keep parallel work apart:

- `Info().Order` sorts the main screen. Reserved: junk 10, application
  uninstaller 20, large and old files 30, duplicates 40, startup items 50,
  disk usage 60, project artifacts 70, application updates 80, undo 90
  (last: it cleans nothing).
- Rule IDs are unique across all modules (`TestRuleIDsAreUniqueAcrossModules`
  checks). Prefix yours with the module: `uninstall-leftovers`,
  `large-files`.
- If you need something from a shared package (`ui`, `core`, `safedelete`),
  make the change additive and say so in the pull request; do not reshape
  what is there.

### The interface

```go
type Module interface {
    Info() Info                                  // ID, Title, Description, Order
    Rules(e env.Env) []core.Rule                 // nil if the module removes nothing
    Scan(ctx context.Context, opts ScanOptions,  // read-only; opts has Env and Config
        emit func(ui.ScanEvent)) ([]core.Finding, error)
    Screen(deps ui.Deps) ui.Screen               // the terminal view
}
```

`Scan` contract:

- It changes nothing on disk. One exception cannot be had otherwise: the
  duplicate finder reads the files it compares, and the system then
  moves their access times. It is not worked around; the screen where
  the folders are chosen and the README say so. No other scan opens a
  file of the user (`TestOtherScansLeaveAccessTimesAlone`); the
  project-artifacts module has git read what a repository keeps for git
  (its index, its configuration, and the `.gitignore` files on the way
  to a folder it is asked about), and git writes nothing.
  `CACHEDIR.TAG` files are recognized by a look, never opened.
- It honors `ctx`: return `ctx.Err()` promptly when it ends.
- It calls `emit` (never nil, and safe to call from any goroutine) with
  `Done`/`Total` and each finding as it is ready.
- Trouble with one path is not an error. An unreadable location becomes a
  finding with `Access: core.AccessNone`, usually with
  `Note: core.FullDiskAccessHint`; a folder that can be seen and not
  listed is `core.AccessNone` too, and a partly unreadable one
  `core.AccessPartial` (`fsscan.Usage.Access` tells them apart). An
  entry removed for good that holds another user's folder
  (`fsscan.Usage.Held`; the permission bits first, the system,
  `access(2)`, when they say no, and the sticky bit) is
  `core.AccessHeld`, and one that holds something locked
  (`fsscan.Usage.Locked`, the file flags) `core.AccessLocked`. To the
  Trash only the entry itself counts (`Usage.TopHeld`, `Usage.TopLocked`,
  `Usage.TrashAccess`). None of the last three is ever preselected.
  Permission denied, including macOS privacy protection (which reports
  `EPERM`), must never abort a scan: use `fsscan.Denied(err)` to
  recognize it.
- It returns findings in display order.
- It honors `opts.Config`: skip rules with `!cfg.Enabled(id)` and paths with
  `cfg.Excludes(path)`. The engine enforces exclusions anyway; skipping them
  keeps them off the screen. A rule that is off is off on every path that
  removes under it, not only in `Scan`: a command or a key of the module
  that takes an entry asks `cfg.Enabled` again before it plans anything
  (the startup module's `worker.switchedOff`: `broom startup remove` used
  to move what its switched-off rules cover).
- What it has to say that is neither a finding nor a failure goes to
  `opts.Warning(text)`: a folder the configuration names that was not
  searched, and why. `broom scan` and `broom clean` print each as
  `Warning: ...`, and `--json` lists them under `warnings`.
- It does not follow a symbolic link, including one that stands where a
  rule's folder should be (the engine would refuse what is found there).

### Rules written by a scan

A module whose rules depend on what is on disk (the uninstaller writes one
rule per installed application, declaring exactly the entries its scan
matched) implements one more, optional interface:

```go
type RuleScanner interface {
    ScanRules(ctx context.Context, opts ScanOptions,
        emit func(ui.ScanEvent)) ([]core.Finding, []core.Rule, error)
}
```

`broom scan` and `broom clean` then take the rules from the scan, so a rule
and its findings come from the same look at the disk. `Rules` still has to
answer, cheaply and without running a tool, with every rule ID that may
come up: it runs on every start, to validate the configuration. Such rules
come and go with what is on disk, so the interface also has `RulePrefix()`:
a switch in the configuration for a rule with that prefix that does not
exist right now is a warning (`Config.Absent`), where any other unknown
rule is an error. In the
interface the same is done with `FlowConfig.ScanRules`, which the flow asks
after every scan for the rules of that scan.

Declare only what may go right now. What a scan lists for the user's
information (an entry another application shares, data of a running
application, anything that needs administrator rights) is declared by no
rule, so the engine refuses it whatever the interface or the command line
is asked to do. Rules with `RequiresAdmin` are refused as a whole. Set
`Finding.Stays` to a word or two ("shared") on what is listed and stays:
`broom scan` then marks the line and leaves it out of the rule's total.

A module with a say of its own about what the engine accepted implements
`module.Preparer`, and hands the same function to its flow as
`FlowConfig.Prepare`. It gets the accepted items and returns a check for
each: with an error for what must stay after all (the confirmation and the
dry run name it with that reason), or with the item, whose rule it may have
given a `Guard`. The uninstaller's guard looks again, right before each
entry moves, whether the application was started, whether launchd has an
agent loaded, and whether the bundle, which goes first, is gone before what
the application kept follows.

## Rules and findings

```go
type Rule struct {
    ID, Title, Description, Category string
    Risk          Risk      // RiskSafe: preselected. RiskCaution: shown, never preselected
    Caution       string    // what the user loses; required for RiskCaution
    Disposal      Disposal  // DisposalPermanent, DisposalTrash, or DisposalNone: listed only, refused by the engine
    RequiresAdmin bool      // reserved: such rules are refused for now
    Roots         []Root    // the ONLY directories the rule may touch
    Apps          []App     // owners, to detect a running application
    OwnerByName   bool      // entries are named after their owner (caches, logs)
    OwnerFolder   func(path string) string  // optional: the folder on the way that carries the owner's name
    HeldBy        func(path string, process func(pid int) (string, bool)) string  // optional: a process the disk says holds it
    Guard         func(ctx, Finding) error  // optional last check before the engine acts
}

type Root struct {
    Path      string    // absolute and clean
    AllowSelf bool      // the root directory itself may go
    Entries   []string  // what may go below it; empty means anything
    Scattered bool      // only the Entries get emptied, not the root (Application Support)
}

type Finding struct {
    Module, RuleID string
    Path       string   // absolute and clean
    Name       string   // label; base name when empty
    Size       int64    // allocated bytes, hard links once
    Files      int64
    Risk       Risk
    Disposal   Disposal
    Access     Access   // AccessFull, AccessPartial, AccessNone
    RunningApp string   // set => marked "in use", never preselected
    Note       string   // shown in the details pane
    Stamp      Stamp    // identity at scan time: REQUIRED to remove
}
```

Declare `Root.Entries` whenever a root holds more than the rule is about.
A pattern is relative to the root and matched one path segment at a time
(`*` is any direct child, `*/History` a file of that name one level down).
The engine refuses everything else below the root with `ErrNotDeclared`,
whatever a scan reports: a browser profile holds the history and the saved
passwords, and only a pattern tells them apart. A literal name that goes
into `Entries` must be escaped (`*`, `?`, `[`, `\`): it is a pattern. When
one root lies inside another (`Preferences/ByHost` inside `Preferences`),
list the inner one first: the engine judges a path by the first root that
holds it.

A module that works on the user's own files cannot name its roots in
advance: a duplicate may be anywhere. The duplicate finder's `Rules`
returns its rule **without roots**, which covers nothing: the engine
refuses whatever it is handed under it. The rule that lets a copy go is
made for the copies that go and nothing else. In the interface it is
built from what the user chose (`dupes/plan.go`): one root per folder,
with the exact names chosen there as `Entries` (escape `*`, `?`, `[` and
`\`: a name is a pattern), deeper folders first, because the engine asks
the first root that holds a path. On the command line the module is
`Explicit` and `Scoped` (see "Rules narrowed at scan time" below):
`RuleFor` gives an extra copy the last scan reported the rule for that
copy alone, and everything else, the copy that stays included, the rule
without roots.

`Rule.Guard` is for what only the module knows about the moment of
removal. The engine calls it in `Execute`, after all of its own checks
have passed and right before the disk changes; an error leaves the entry
alone (`ErrGuard`, outcome `refused`, the reason in the log). A guard may
read whole files, so after it has agreed the engine checks once more that
the entry is still the one it validated (`ErrChanged` otherwise): what a
guard looked at is what goes. `Plan` does not call a guard, so for a rule
with one a dry run promises less than usual: it lists what the engine
accepts, and the guard may still hold an entry back. A guard never changes
the disk and cannot lift a refusal. The duplicate finder uses it to
compare each extra copy with the copy that stays, byte for byte, at the
last moment.

A module that keeps something in place of what it removes (the duplicate
finder keeps one copy) must make sure that what it keeps is not something
another module removes. The registry hands the duplicate finder the roots
of every other module's rules (`registry/dupes.go`), and it never searches
them, nor the Trash, caches, logs and temporary folders. A root marked
`Scattered` (`~/Library/Application Support`, where the junk module takes
the caches of Electron applications and nothing else) is not handed over
as a whole: `Root.Emptied` lists the folders on disk that match its
`Entries`, and those are what the duplicate finder leaves alone.

How to fill a finding:

- `Stamp`: `safedelete.Stamp(path)`. The engine refuses a finding without
  one, and refuses one whose stamp no longer matches the disk: that is what
  makes "what is removed is what the user saw" true. The stamp is the type,
  device, inode and creation time of the entry; for a directory its
  modification time, so a directory that gained or lost a direct child
  since the scan is refused too; for a regular file its modification time
  and size, so a file written to in place since the scan is refused. Changes deeper inside are not seen; the
  interface warns when a scan is more than ten minutes old.
- `Risk`: the rule's, unless the scan has a reason to hold one entry back.
  The junk module sets `core.RiskCaution` on caches of macOS services and
  on folders in `~/Library/Caches` it cannot attribute to an application.
  Such an entry inside a safe rule is listed, never preselected, never
  taken from the command line, and in the interface checked only on its
  own row.
- `Size`, `Files`, `Access`: `fsscan.Measure(ctx, path, links)` with one
  `fsscan.NewLinks()` shared by the whole scan, so a hard-linked file is
  counted once. It never follows a symbolic link and never enters another
  filesystem.
- `Disposal`: **permanent only for data that regenerates** (caches, logs,
  temporary files). **Trash for anything a user made**: documents, media,
  applications, duplicates. The stage-2 modules that work on user files
  must use `core.DisposalTrash`; inside `~/Documents`, `~/Desktop`,
  `~/Downloads`, `~/Movies`, `~/Music` and `~/Pictures` the engine refuses
  permanent removal outright.
- `RunningApp`: take one `snapshot, err := env.Running(ctx)` per scan, then
  `snapshot.AnyApp(rule.Apps)` or `snapshot.Owner(dirName)`. A finding with
  `RunningApp` set is never selected silently, in the interface or on the
  command line. If the process list is unavailable, treat application data
  as possibly in use (see `junk/scan.go`).
- Who owns an entry is the rule's to say: `Rule.Apps` names the owners,
  and `Rule.OwnerByName` says that the entries of the rule are named
  after theirs (a folder in `~/Library/Caches` is, and so is a leftover
  of a removed application). When the entry lies inside the folder that
  carries the name, `Rule.OwnerFolder` says which folder that is: the
  caches of an Electron application lie in its data folder
  (`~/Library/Application Support/Slack/Code Cache` is Slack's), and
  `Rule.OwnerName` gives the name the scan and the flow both ask about.
  `Rule.HeldBy` tells from the disk, whatever the names, which running
  process holds an entry: the junk module reads Chromium's `SingletonLock`
  in an Electron application's data folder, a link to `<host>-<pid>`,
  and the flow asks the same function again before its confirmation.
  A rule whose entries belong to an
  application declares one of the two; `TestEveryRuleSaysWhoOwnsItsEntries`
  (`internal/registry`) lists the rules that have neither, and a new rule
  has to be put on that list on purpose. The flow asks again
  right before its confirmation whether an owner was started since the
  scan, and goes by these two and nothing else. A name alone is not
  ownership: `~/orca` is not Orca's because Orca runs, and a module that
  works on the user's own files sets neither.

`Finding.Preselected()` and `Finding.Selectable()` are the single source of
truth for selection; the interface and `broom clean` both use them.

### Rules narrowed at scan time

A module that works on files anywhere in the home folder (large files,
duplicates) cannot declare fixed folders. It returns rules without `Roots`
from `Rules`, so the engine refuses anything handed to it under them as
they are, and implements `module.Scoped`:

```go
RuleFor(e env.Env, f core.Finding) core.Rule
```

`RuleFor` checks that the finding is one its scan would report and returns
the rule with a single root, the finding's folder, and a single entry, the
finding's name (escaped, so `*`, `?` and `[` in a name match only
themselves). Anything else gets the rule without roots. `broom clean` and
`FlowConfig.RuleFor` ask it for every item. See `internal/modules/large`.

### What is not the user's own file

A module that offers single files of the user for the Trash has to know
what is not one: a file inside an application, among the dependencies of
a project, in a Python environment, in the working tree of a repository
or in the folder of a sync client is part of something, and a library is
not a document. `internal/userfiles` says so, from names and from what a
folder holds directly, and **both such modules ask it** (large files and
duplicates), so that what one leaves out the other does not offer:

```go
userfiles.ByName(name)      // a folder of that name, anywhere: Package, Project, Sync, VersionControl
userfiles.AtHome(rel)       // by its place in the home folder: Sync (Box, MEGA), Application, ToolCache
userfiles.ByContent(has)    // by what it holds: Repository (.git), Project (pyvenv.cfg, conda-meta), Sync (.dropbox)
userfiles.OnDisk(dir)       // ByContent by lstat, and whether macOS shows the folder as a package
userfiles.Code(name)        // a file of program code: .dylib, .so, .dll, .exe, ...
userfiles.ToolHome(rel)     // where a tool keeps itself: ~/.nvm, ~/.cargo, ~/go, ~/.vscode, ...
```

The project-artifacts module asks the same functions the other way
round: it walks the user's own folders and stops at everything they
call someone else's, except that a repository is where projects are
(it enters one), and that the dependencies and build output of a
project are what it offers, by its own table and only with the project
file next to them. `ToolHome` is its addition: what a tool keeps in
its own home (a `node_modules` in `~/.nvm` or `~/.vscode/extensions`)
belongs to the tool.

A walk that has listed a folder answers `ByContent` from the listing, at
no cost. Add a name or a mark there, never to one module: the test that
holds the two together is `TestLargeFilesAndDuplicatesLeaveOutTheSameThings`
(`internal/cli`).

What stays with each module follows from its own work. The large-files
module scans the home folder, so `~/Library`, `~/Applications` and
everything hidden are its own to leave out, and it also takes the
permission to run a file of no known user type for a sign of a program;
the duplicate finder compares content and goes by the name alone there (a
photo copied from a camera card is marked executable as often as not).
The duplicate finder lets the user add a folder, which answers for a sync
folder, a hidden one and what an application keeps in `~/Documents`, never
for a repository, an environment or a package; and it never searches the
Trash or a place that gets emptied, because the copy it keeps must be a
live one.

### Modules that never choose for you

`Info.Explicit` marks a module none of whose findings is ever chosen for
the user (large files, duplicates, disk usage). `broom clean` then takes
nothing by rule, not even with `--rule` or `--yes`: only the absolute
paths named with `--path`, each of which must be a selectable finding of
the same scan (and not in use, unless `--include-running`). If any named
path is refused, by this check or by the engine's plan, nothing is
cleaned and the reasons are printed; `--dry-run` shows the same. The
check is made before the run: an entry that changes while the run is
under way is left alone, and what was already moved stays in the Trash
and in the removal log. `--path` is an error
for other modules. No module code is needed for this beyond the flag.

A module that chooses by rule may keep some rules for `--path` alone
(`module.ByPath`): the uninstaller's leftovers of removed applications.
Naming such a rule takes nothing of it; naming paths takes exactly those,
all or none as above, and only findings of such a rule can be named. The
uninstaller hands out that rule without roots and narrows it to the named
entry through `module.Scoped`.

### Settings of a scan

A module whose scan takes values implements `module.Tunable`:
`Settings() []module.Setting` (name, label, usage, default, check). Each
becomes a flag of `scan` and `clean` (modules that use the same name share
one flag) and a row of the settings screen (its `Label`, checked with its
`Check` before it is saved), and may be saved in the configuration under
`modules.<id>.<name>`. A flag wins over a saved value, a saved value over
the default; the large-files module reads both with `FromConfig(cfg)
.Apply(values)`. The values given reach `Scan` in `ScanOptions.Values`,
and the module parses them. A setting given to a module that does not
take it is an error, and a saved one is a warning.

### What another program removes

Docker's images and the records of its build cache live inside Docker:
nothing of them is a file broom could move to the Trash.
`core.DisposalCommand` marks such a finding, and its rule's `Command`
(`core.Command`: an `Action` for the log, the exact `Argv` for a finding,
a `Check` that looks once more right before, and `Run`) is how it goes.
The finding's `Path` names it for broom alone (`docker:image/sha256:...`),
and `Finding.OnDisk()` tells such a name from a path. The engine never
touches the disk for it: it checks that the finding and its rule both say
`command`, that the rule has a command and needs no administrator rights,
asks the `Check` (in `Plan` too, so a dry run lists what still stands),
writes a `state-start` line with the exact command, runs it, and writes
`state-done` with how it went. A rule of that disposal without a command
only lists (`ErrNoCommand`): stopped containers and volumes. Only what a
build, a pull or a download makes again may get a command.

An entry may be made of parts (`Finding.Parts`: the records of the build
cache, the references of an image), which its commands name. A command
reports what it removed and what it left of what it named (`core.Ran`:
`Freed`, `Went`, `Kept`); with `Command.Repeat` the engine sends again
each command that left something, while a pass takes something (the
daemon keeps a record while another is built on it). Once the commands
ran, `Command.Verify` looks at what is still there of the entry, and the
engine reports that: an entry still there in part is a failure
(`safedelete.StayedError`, with `Result.Left` naming each part and why it
stayed), not a removal. A command whose error wraps `core.ErrStopRun`
(a Docker daemon that removed records it was not asked to) stops the
run after its entry: nothing more is sent. `Command.Shown` is the form of commands too long
to read on a screen: the confirmation shows it with the first parts, and
a page of its own (`v`) shows everything in full.

`core.Rule.Then` is a command that follows a move to the Trash: the
rule of simulator devices has simctl forget a device whose folder went.
The engine runs it once the move is done and its `done` line written,
only when nothing stands at the entry's place any more, between its own
two state lines; its failure is `Result.Then` and leaves the entry in the
Trash. `safedelete.Commands(item)` gives the commands an item runs, as
they run: the confirmation and `clean` print them from it.

`core.Rule.SimulatorDevices` marks the one rule whose whole entries may
carry the stores a simulated iPhone keeps (`safedelete.DeviceStores`, the
two exceptions to the names protected everywhere; see
[SAFETY.md](SAFETY.md#the-exceptions-for-simulator-devices)). The engine
grants them only to a device folder of the device set, at those places,
and `safedelete.DeviceExceptions` switches them off.

`internal/docker` and `internal/simctl` are fenced in as
`internal/launchd` is: a `Runner` seam, a `System` that refuses every
request or command its package's `Allowed` does not take, and a `Sim` for
every environment that is not the real machine (`For(env)`), which
replays a sandbox's removal log. `docker.System` finds the endpoint
`docker` would use by reading files only (`docker.Resolve`), accepts only
a unix socket of this Mac in folders no other user may change
(`docker.CheckSocket`), sends each request to the socket it names over
Go's HTTP client, and uses a connection only when the kernel says the
process at the other end runs as the user or root (`LOCAL_PEERCRED`,
without cgo). Every request names version 1.44 of the API, which the
daemon is asked once a run that it speaks. The command a finding shows
and logs is the `curl` form of that request, and `docker.ParseArgv` reads
it back. Inside a test binary it reaches no socket outside the temporary
folder. The stand-in daemon (`docker.Sim`) writes its answers from
answers of a real daemon recorded byte for byte (`internal/docker/recorded`),
so that the tests read what Docker writes. `simctl.System` runs programs
by full path, and inside a test
binary runs nothing. The scan reads the simulators from disk
(`simctl.ReadSet`, `simctl.ReadRuntimes`) and runs no simctl. What a
daemon or a program answers is untrusted: bounded, parsed field by
field, identifiers checked against their form before they go into
another request.

### How the disk usage module measures

`diskusage.Scan` walks a tree with its own code (`walk.go`), not with
`internal/fsscan`, which the other modules use to size what they find and
which this module shares nothing with but `fsscan.Denied`. On APFS and
HFS+ a folder is listed with `getattrlistbulk(2)` (`bulk_darwin.go`):
one call gives some hundreds of entries with the attributes the walk
uses, where listing the names and calling `fstatat` for each entry took
a call per entry, and a vnode of the kernel per entry too. The record of
an entry is taken as it is when it holds every attribute the walk uses.
These are examined on their own with `fstatat`, as before:

- an entry whose attributes `lstat` takes elsewhere: a mount point, an
  automount trigger, a firmlink of the system volume;
- a record that lacks something, and an entry with an error of its own.

A folder the bulk call fails on, at once or part-way, is listed again by
name from its first entry, what was read dropped. Other filesystems
(ExFAT, FAT, network volumes) are listed by name throughout: ExFAT
supports the call and gives times of creation to the hundredth of a
second where `lstat` gives them to the second, so the kind of the
scanned volume decides (`listsInBulk`).

Two answers differ from the walk it replaced, both admitted, both where
the old answer was the less complete one:

- **An entry `lstat` is refused by its access control list.** A list
  that denies its owner `readattr` or `readsecurity` (`chmod +a
  "everyone deny readattr"`) makes `lstat` fail with EACCES, while the
  bulk listing describes the entry all the same. The old walk listed it
  as unreadable: no size, counted in `Unread`, a folder a leaf. This one
  measures it, as the kernel describes it, and walks into such a folder
  (relative to its descriptor, following no link). The removal check is
  unaffected: the Trash action takes the entry's stamp with `lstat`,
  which meets the same refusal, so such an entry is refused with its
  reason, as before; what is below such a folder is offered with its own
  stamp, which the engine checks again. Asking the bulk call for the
  lists, which makes it refuse those entries too, gave the same answers
  as before but cost about a quarter of the walk on runners (run
  [50501644235](https://github.com/adzpm/broom/actions/runs/50501644235)),
  for lists macOS itself does not set (its own deny `delete` only).
- **A folder whose path is longer than `PATH_MAX`**: below.

`equivalence_darwin_test.go` holds the walk to the one it replaced,
kept as it was on main in `walk_legacy_darwin_test.go`, with its own
records of the tree, the helpers that fill them and the code of the
reports, so that the two share nothing but the comparison: generated
trees (seeded, with every case a temporary folder can hold, access
control lists of every kind among them; the sweep checks it met each),
disk images of four other filesystems mounted inside one, and the
folders of the system the walk meets at the root of a disk, measured
every way (in bulk, by name, in bulk failing part-way or refused, in one
goroutine or many) must give the same tree and the same reports to the
byte, but for the first admitted difference: the two may differ only at
an entry `lstat` is refused (each excused entry must be one) and below
it, in the totals above it, and in which name of a file with several
counts it; then those entries' lists lose the denials of reading
(attributes, extended attributes, the list itself) and keep the rest,
and the old walk of the same tree must give what the new one gave, field
for field (`admitted_darwin_test.go`
holds the edges: hard links across such a folder, a link and a volume
inside it, the Trash action refused). A change to the walk, or to what
it records, runs it, and a longer sweep too:
`BROOM_EQUIVALENCE_SEEDS=200 go test -run
TestTheBulkWalkGivesTheSameAnswers ./internal/modules/diskusage`.

Every folder is opened relative to its parent's descriptor, also when
another goroutine walks it, so that a path longer than `PATH_MAX` is
measured; the walk it replaced opened such a folder by its path when it
handed it to another goroutine, and then marked it unreadable, by chance.

The tree is the memory of the module: a `File` holds no pointer (its
name is in its folder's `names`, cut by `Dir.FileName`), so that the
collector never looks into the files, and a `Dir` keeps what few folders
have (a note, the time of a measurement again) apart. While a walk runs
the collector's target is lowered (`walkGCPercent`): the walk makes
little garbage, and at the default the heap stands near twice the tree.

## The safe-delete engine

```go
engine := safedelete.New(env, safedelete.WithExclusions(cfg.Exclude))

checks := engine.Plan(items)                 // read-only verdict per item
results, err := engine.Execute(ctx, items,   // acts, one item at a time
    func(r safedelete.Result) { ... })
```

`Item` is `{Rule, Finding}`. `Plan` and `Execute` run the same validation, so
a dry run lists exactly what a real run acts on (a rule's `Guard`, asked by
`Execute` alone, may still hold an entry back). `Execute` validates each
item again immediately before touching it, and returns an error only when
nothing could be attempted (the removal log cannot be opened).

What the engine guarantees, whatever a module hands it:

| Check | Refusal |
|---|---|
| Path is absolute, clean, no `..`, no NUL | `ErrNotClean` |
| Path lies inside a root its rule declares | `ErrOutsideRoot` |
| Path matches the root's `Entries`, when it declares any | `ErrNotDeclared` |
| Root lies inside the environment (home or filesystem root) | `ErrBadRoot` |
| Path is not a root itself, unless `Root.AllowSelf` | `ErrRootItself` |
| No directory from the home directory down to the entry is a symbolic link, the rule root included | `ErrSymlinkInPath` |
| Entry and every directory on the way are on the root's filesystem | `ErrCrossDevice` |
| Entry is the object the scan stamped | `ErrChanged` |
| A finding is not treated harsher than its rule (permanent under a Trash rule), and nothing goes under a rule that only lists (`DisposalNone`), whatever its roots and the finding say | `ErrBadDisposal` |
| The volume is writable, and has a Trash when one is asked for | `ErrNoAccess`, `ErrNoTrash` |
| An entry going to the Trash is not in a Trash already | `ErrAlreadyTrashed` |
| A directory going to the Trash has no volume mounted inside, holds nothing protected by name, and can be looked through in full | `ErrHoldsMount`, `ErrProtected`, `ErrUnchecked` |
| Entry still exists | `ErrVanished` (outcome `skipped`, not a failure) |
| Hard denylist and user exclusions, by name and by file identity | `ErrProtected` (`*DeniedError` says which and why) |
| Inside a Caskroom of Homebrew, only the record of one cask goes: a direct child, to the Trash, under a root that is the Caskroom with literal entries | `ErrProtected` |
| Entry is not a symbolic link into a `ProtectTree` (by spelling, and by where it really leads) | `ErrProtected` |
| For the Trash: the user may write to the folder of the entry and, for a directory, to the directory itself; in a sticky folder owns one of the two; neither the entry nor its folder is locked (`uchg` and its kin) | `ErrNotMovable` (the wrapping error says which) |
| Rule does not need administrator rights | `ErrRequiresAdmin` |
| The rule's `Guard`, if any, agrees (`Execute` only) | `ErrGuard` |
| A finding another program removes (`DisposalCommand`): its rule says so too, has a command and its `Check` agrees; nothing on disk is touched | `ErrBadDisposal`, `ErrNoCommand`, `ErrGuard` |
| The command after a move (`Rule.Then`) runs only once the move is done and logged and nothing stands at the entry's place | `ErrStillThere` (in `Result.Then`) |
| Entry is still the object the scan stamped once the guard has run | `ErrChanged` |
| System allows the operation | `ErrNoAccess` |

How: the engine resolves the *base* once (the home directory for roots
inside it, the filesystem root of the environment for the others; links
above the home, like `/var` on macOS, are ordinary). From the base down it
opens every directory with `openat(O_NOFOLLOW)`, the rule root included,
checks the denylist against the identity of what it actually opened, stays
on the filesystem of the rule root from there on, and removes with
`unlinkat` relative to those descriptors. A symbolic link is removed as a
link; its target is never visited. A rule folder that is a link, or is
reached through one, is refused (and the junk scan does not list it): what
a link leads to is not what the rule was written about. A directory
swapped for a link between scan and removal fails the open or the identity
check. Mount points inside a directory being emptied stay, with everything
on them. A directory whose permissions had to be relaxed to let its entries
go gets them back if it stays after all.

`os.Root` was considered and not used: it follows symbolic links that stay
inside the root, does not stop at filesystem boundaries, and cannot rename
across roots, which the Trash needs.

### The denylist

`safedelete.HardDenylist(root, home)` wins over every rule and every user
setting. Three levels:

- `ProtectSelf`: the directory itself never goes; entries inside may, when a
  rule root covers them. `/`, `/Applications`, `/Library`, `/Users`, the home
  directory, `~/Library` and its main folders, `~/.Trash`, ...
- `ProtectData`: as above, and nothing inside is ever removed permanently;
  Trash is allowed. `~/Desktop`, `~/Documents`, `~/Downloads`, `~/Movies`,
  `~/Music`, `~/Pictures`.
- `ProtectTree`: nothing at or below is touched in any way. `/System`,
  `/usr`, `/bin`, `/sbin`, `~/.ssh`, `~/.gnupg`, `~/Library/Keychains`,
  `~/Library/Mobile Documents`, cloud storage, the mail and messages stores,
  broom's own log, ...

A symbolic link whose target lies in a `ProtectTree` is protected like the
tree: `/Applications/Safari.app` is a link to the system volume, and it is
how macOS puts Safari among the applications. This is about the entry a
finding names; a link inside a directory that goes is removed with it.

A protected path also protects every directory above it. Library packages
(`*.photoslibrary`, `*.musiclibrary`, ...) and backup stores
(`Backups.backupdb`) are protected by name wherever they are.

Credential files of command-line tools are `ProtectTree` too:
`~/.config/gh`, `~/.docker/config.json`, `~/.git-credentials`, `~/.npmrc`,
`~/.pypirc`, `~/.gradle/gradle.properties`, `~/.m2/settings.xml`,
`~/.cargo/credentials(.toml)` and the like (see `trees` in `denylist.go`).

On a volume other than the system's, the engine also refuses the parts of
another macOS installation, by name and in any letter case: the top-level
system folders of the volume (`Users`, `System`, `Library`,
`Applications`, `private`, `usr`, ...), each home folder in its `Users`
with that home's `Library`, and everything in a home's `.ssh` and
`Library/Keychains`.

Do not add entries from a module. If something of yours needs protecting,
propose it for the hard list.

The Caskrooms of Homebrew (`/opt/homebrew/Caskroom`,
`/usr/local/Caskroom`) are `ProtectSelf`, and `safedelete/caskroom.go` is
the one place where a `ProtectTree` of the system is lifted: `/usr`, for
the record of one cask in Intel's Caskroom. (The engine never refused
paths outside the home folder as such: a rule root may lie anywhere in
the environment that the denylist allows, and the disk usage, large
files and duplicate modules act on other volumes.) Homebrew counts a cask as
installed while its record, `<Caskroom>/<token>`, is there; the
uninstaller moves that record to the Trash with the application, so that
Homebrew forgets the cask, and `broom undo` brings it back. Intel's
Caskroom lies in `/usr`, a `ProtectTree`. For an entry that is a direct
child of a Caskroom, going to the Trash, under a rule root that is the
Caskroom itself with literal `Entries` (no pattern), and for the same
path as the destination of a restore, the engine judges by the denylist
without the parts of the system the Caskroom lies in (`/usr`); the
user's exclusions and every other entry stay. Anything deeper in a
Caskroom, anything permanent, a root above the Caskroom or a pattern is
refused, and a record is never restored under another name (Homebrew
would read it as another cask).

### Trash

`core.DisposalTrash` renames the entry, by descriptor and without replacing
anything, into `~/.Trash`, or into `<volume>/.Trashes/<uid>` for entries on
another volume. If there is no usable Trash the item fails with
`ErrNoTrash`; the engine never falls back to permanent removal. That is
also the answer on a volume whose filesystem is not known to rename without
replacing (only APFS and HFS+ get a volume Trash: not ExFAT, FAT, UDF,
network or FUSE volumes), asked before anything is made on the volume,
and, as `ErrNoAccess`, on a read-only volume; a dry run says so up front.

A move is one rename, so whatever is inside a directory goes with it.
The look through it compares identities as well as names: a protected
folder or file reached under another name (`~/.ssh` is a link to
`~/dotfiles/ssh`) is protected there too, and a Trash is recognized by
identity, whatever the letter case of the path. On a large directory the
look takes a while: `engine.PlanWith(ctx, items, progress)` reports the
entries looked at and stops when `ctx` ends, and the flow runs its check
off the interface with that progress (esc stops it).
Before moving a directory the engine therefore refuses it when a volume
is mounted anywhere inside (from the mount table, and by device while it
looks through), when it holds a library package or backup store protected
by name (the reason names it), and when part of it cannot be read, since
then it cannot tell. It also refuses anything that lies in a Trash folder
already. Permanent removal walks the tree and leaves such entries where
they are instead.

Finder's "Put Back" does not work for entries broom trashed, because only
Finder records where an entry came from. The removal log has what is
needed instead, and `broom undo` (and the Undo screen) puts entries back
from it.

### Restore

```go
logged, err := safedelete.ReadHistory(env)        // the log: runs, trashed entries
checks := engine.Survey(entries)                  // where each stands now, each on its own
checks = engine.PlanRestore(items)                // read-only verdict on one plan
results, err := engine.Restore(ctx, items,        // acts, one item at a time
    func(r safedelete.RestoreResult) { ... })
```

`RestoreItem` is `{Entry Trashed, KeepBoth bool}`. `PlanRestore` and
`Restore` run the same validation, in the same order: a folder before the
entries that were inside it (`InRestoreOrder`), otherwise as given; checks
and results come back in the order of the items. A plan also remembers
what its earlier items do (the paths they take, the folders they bring
back or make), so a dry run lists what a real run does. `Restore`
validates each item again right before it moves it.

Package `history` wraps these calls into what the command and the screen
show. `Overview.Plan` also completes a choice: when a chosen entry was
inside a folder that is in the Trash too, that folder joins the plan
(marked `Pulled`) and goes back first, with everything in it. The entry
is never put into an empty folder made in place of the real one.

Two things about a folder that joins:

- **Which folder.** The Trash may hold several folders that were at the
  same path one after the other. The engine names the one the entry was
  in (`FolderInTrashError.Folder`), by the log: the first entry moved to
  the Trash from that path *after* the entry itself was (the log is only
  appended to, so the order of its lines is the order of the moves),
  recognized by inode and creation time wherever the log has that folder
  now (put back and trashed again, it is a later line and the same
  folder). The most recent folder of the name is not taken for it. Only
  when the entry's own folder is not in the Trash does any other folder
  of that path stand in the way, since an empty one is not made in its
  place.
- **Only for its entry.** A pulled folder is in the plan for the entries
  that could not go back without it. When none of them can be restored
  after all (the folder holds something else under the name), the plan
  is made again without the folder: its check is
  `history.ErrPulledForNothing`, it stays in the Trash, and each entry
  that waited for it keeps the reason it has with the folder back
  (`ErrOccupied`, say). `Plan.Alone` answers the same question after a
  run: a folder that went back while the entry behind it was then refused
  makes the command exit non-zero.

On the command line the way the entries were chosen decides what counts
as failure. A path that was named is a request for that entry: when it is
not back at the end (left in the Trash by the plan, no longer restorable,
passed over by the run), `broom undo` restores the rest and exits non-zero
with `ErrNamedNotRestored`, the path and the reason, and a dry run ends
the same way. A run chosen whole (`--run`, `--last`) is not held to that:
what its plan leaves in the Trash is listed and is not a failure.

What the engine guarantees, whatever it is handed:

| Check | Refusal |
|---|---|
| The log has the item as moved to the Trash, with these very paths: the engine acts on what the log says, not on what a caller hands it | `ErrNotLogged` |
| The log does not say the entry was put back already | `ErrRestored` |
| No later run trashed the same object again (it was taken out by hand in between): only the last record is undone | `ErrSuperseded` |
| The logged Trash path is directly inside `~/.Trash`, or inside `<mount point>/.Trashes/<uid>` of a volume | `ErrNotTrash` |
| That volume is mounted, at that mount point | `ErrNotMounted` |
| Something is at the logged Trash path | `ErrNotInTrash` (outcome `skipped`, not a failure) |
| It is the same object: the inode on the volume of the Trash folder and the creation time. Device numbers are not compared with the log: they change between restarts | `ErrReplaced` |
| The log line has the creation time, where the filesystem records one: an inode number alone does not name an object | `ErrNoIdentity` |
| The original path passes the hard denylist as a destination, by name and by the identity of every directory on the way; `ProtectTree` stays untouchable. The user's exclusions are not part of this check: an exclusion keeps broom from removing, and an entry goes back to where it was even if that place is excluded now. The record of a cask goes back into its Caskroom as it left it (see [The denylist](#the-denylist)) | `ErrProtected` |
| A folder on the way that is missing is not in the Trash itself. If the log has it there, the engine does not make an empty one in its place: the real folder goes back first (`*FolderInTrashError` names it), in the same plan or before | `ErrFolderInTrash` |
| No directory from the home directory (or the filesystem root) down to the destination is a symbolic link; the Trash folder is not one either | `ErrSymlinkInPath` |
| The directory the entry goes into is on the volume the entry is on: an entry never changes volumes | `ErrCrossDevice` |
| That directory exists, or lies inside the home directory, where the missing ones are made (and only those, with the user's ownership and the permissions any new folder of the user gets: the umask decides; they are reported and logged, and taken away again if the entry does not arrive). Outside the home directory nothing is made | `ErrNoParent` |
| Nothing is at the destination: nothing is ever replaced, and two directories are never merged. With `KeepBoth` the entry goes next to what is there under the next free numbered name (`report 2.pdf`), the way Finder keeps both | `ErrOccupied` (outcome `skipped`) |
| Both volumes are writable, and the system allows the move | `ErrNoAccess` |

How: the engine opens the Trash folder and the destination directory by
descriptor, one component at a time with `O_NOFOLLOW` (the Trash folder
and the shared `.Trashes` folder for passing through only: entries are
named by the log, never listed), and moves with one
`renameatx_np(RENAME_EXCL)` between the two descriptors. A link swapped in
for a directory after the checks does not redirect the move: it goes into
the directory that was opened. After the move the engine checks that what
arrived is the object it examined; if the name changed hands in the Trash
in between, what was moved is put back and the item fails.

### The log

`~/Library/Logs/broom/removals.jsonl`, one JSON object per line, format
version in `v`. It is one log for everything broom changes, and every
change is two lines, one before and one after:

| Family | Before | After | Written by |
|---|---|---|---|
| a removal or a move to the Trash | `start` | `done` | `Engine.Execute` |
| an entry put back from the Trash | `restore_start` | `restore` | `Engine.Restore` |
| a change of system state that is not a file (a launch agent switched off or on, a local snapshot removed) | `state-start` | `state-done` | `StateLog`, for `launchd.Client.Apply` and the disk usage module's removal of snapshots |
| a request to the Docker daemon that removes (an image, a record of the build cache) or a command that follows a move (simctl forgets a device) | `state-start` | `state-done` | `Engine.Execute`, with the run and number of the item |

Every item of a run gets its "after" line with the outcome; an item the
engine went on to act on has its "before" line first, so a run that was
killed in the middle still shows what it was doing. Lines are written
whole and synced. **If a line cannot be written the run stops**: an entry
whose start cannot be recorded is not touched, and a command whose start
cannot be recorded does not run. A log whose last line was cut short (a
full disk, a killed run) gets that line ended before anything is
appended, so the next record is never glued to it.

Versions: `1` has the `start` and `done` events. `2` adds the other two
families with their fields: `restore_start` and `restore` (`undo_run`,
`undo_seq`, `restored_to`, `created`), and `state-start` and `state-done`
(`action`, `target`, `command`). `start` and `done` lines are the same in
both versions, and a reader reads every version up to its own. A line of
a later version is skipped and counted, not guessed at. The log is
shared: a reader takes the events that are its own and ignores the rest,
and never takes one for a removal or a restore, whatever fields it
carries. The history that undo works from (`safedelete.ReadHistory`)
reads `start`, `done` and `restore`, and of `state-start` and
`state-done` only the lines whose `action` is `delete-snapshot`: a
snapshot removed for good, which undo lists as such and never offers
(`LoggedRun.Snapshots`). Every other state line is skipped.

| Field | On | Meaning |
|---|---|---|
| `v` | every line | format version, `2` |
| `time`, `event` | every line | UTC time; one of the six events above |
| `run`, `seq` | every line | one `Execute` or `Restore` call, or one opened `StateLog`; and the number of the item, or of the command, in it |
| `module` | every line | who asked (on restore lines: who had trashed the entry) |
| `rule` | removals, restores | the rule the entry went under |
| `path` | every line | removals and restores: the **original absolute path** of the entry; state changes: the file that defines the target, such as the property list of the agent, or the mount point of the volume a snapshot was of |
| `size`, `disposal` | removals, restores | size from the scan; `permanent` or `trash` |
| `dev`, `ino`, `born` | removals, restores | identity of the entry, to recognize it later: device, inode and creation time in nanoseconds (device numbers of external volumes change between restarts, so compare the inode on the volume of `trash_path`, and the creation time) |
| `result` | the "after" lines | on `done`: `removed`, `trashed`, `skipped`, `refused`, `failed`, `canceled`; on `restore`: `restored`, `skipped`, `refused`, `failed`, `canceled`; on `state-done`: `applied` or `failed` |
| `error` | the "after" lines | why, for every result but `removed`, `trashed`, `restored` and `applied` |
| `freed`, `entries` | `done` | bytes released, filesystem entries removed |
| `trash_path` | removals, restores | the **exact path in the Trash**: on a `start` line where the entry is about to be moved, on the `done` line of a `trashed` entry where it is, on restore lines where it was taken from |
| `removed`, `left` | `done` | for a directory that went only in part: direct children that are gone, and entries that stayed with the reason (capped at 100 each; `removed_more`, `left_more` count the rest) |
| `undo_run`, `undo_seq` | restores | the `run` and `seq` of the item that moved the entry to the Trash |
| `restored_to` | restores | the exact path the entry was given, or is about to get: the original path, or a new name next to it when that was taken |
| `created` | `restore` | the directories that were missing and were made for the entry |
| `action` | state changes | what the command does: `disable`, `enable`, `bootout`, `bootstrap`; `image rm`, `build prune`, `simctl delete`; `delete-snapshot` |
| `target` | state changes | what it acts on, in the tool's own words: `gui/501/com.example.agent`; the name of a snapshot, `com.apple.TimeMachine.2026-12-14-100512.local` |
| `command` | state changes | the exact argument vector, program first: `["launchctl","disable","gui/501/com.example.agent"]`, `["tmutil","deletelocalsnapshots","2026-12-14-100512"]` |

A state line has no `rule`, `size`, `disposal`, `dev`, `ino` or
`trash_path`: it is about a service, not about an entry on disk.

Reading it back (`safedelete.ReadHistory`): an entry is in the Trash
according to the log when its `done` line says `trashed`, or when it has a
`start` line with a `trash_path` and no `done` line at all (the run was
killed, or the disk was full): a name is announced only when it is free,
so the last `start` line of an item is its destination. Whether the entry
is really there is decided on disk, by `ino` and `born`. An item with a
`restore` line that says `restored` is not offered again. Entries removed
permanently are listed as such, so that nobody looks for them in the
Trash.

A snapshot removed is gone: `broom undo` lists every `delete-snapshot`
command that ran as removed for good, and offers nothing of it. One
whose result is `failed` (tmutil failed, was stopped, or did not
answer) or that has no `state-done` line is listed as one that may have
been removed: a tmutil stopped half way has usually removed it.

State changes are not undone from the log by `broom undo`: to take a
`disable` back, run `launchctl enable <target>` and `launchctl bootstrap
<domain> <path>`, which is what `broom startup enable` does. A broken or
empty launch agent that was removed is an ordinary `trashed` entry
(module `startup`), and undo puts its property list back.

`safedelete.OpenStateLog(env)` gives a `*StateLog` with `Start(change)` and
`Done(seq, change, failure)`. Inside a test binary it refuses a home
outside the temporary directory, like the engine.

## Changing system state

A `launchctl` command can change what the Mac does after the next login,
so it is fenced in the way removal is. **Only `internal/launchd` runs a
launchctl command that changes anything** (the uninstaller runs
`launchctl list`, which only reads, to see whether something of an
application is running), and everything there goes through one seam:

```go
type Runner interface {
    Run(ctx context.Context, argv []string) (Output, error)
}
```

- `launchd.System` is the real machine. It runs four tools by full path
  (`/bin/launchctl`, `/usr/bin/codesign`, `/usr/bin/dsmemberutil`,
  `/usr/bin/open`) and nothing else, and **inside a test binary it runs
  nothing at all** (`ErrTestGuard`).
- `launchd.Sim` is a stand-in that answers the same commands in the same
  words and keeps what is loaded and disabled in memory. `launchd.For(env)`
  returns it for every environment that is not the real machine: a sandbox
  or a test never reaches the real launchd, whose services would be found
  by label and have nothing to do with the fixtures. A sandbox reads what
  is "loaded" from `<sandbox>/launchd.json` and replays its own removal
  log, so what was disabled in one run is still disabled in the next.

Reading is free: `Client.State` (`launchctl print <target>`; loaded or not
comes from the exit status, because launchctl does not promise the form of
that output; the `path =` line, the file the service was loaded from, is
taken when it is there, and its absence is never read as good news),
`Client.Disabled` (`launchctl print-disabled`), `Client.Signature`
(`codesign -dv`, which displays and verifies nothing: a signer is named
only when the chain of certificates is one Apple issues, and even then as
what the signature says).

Changing is not. A command that changes launchd is a `launchd.Step`: an
action, a target and the exact `Command`. Steps come from
`DisableSteps`, `EnableSteps` and `UnloadSteps`, and run only through

```go
results := client.Apply(ctx, moduleID, steps, journal)   // journal: *safedelete.StateLog
```

which writes each step to the log before it runs and after, stops at the
first that fails, and refuses anything that is not one of four verbs
(`disable`, `enable`, `bootout`, `bootstrap`) about one service in the
user's own graphical session (`gui/<uid>/<label>`): never the system
domain, never another user, never the background session (`user/<uid>`),
never a whole domain. The same `Command` is what the confirmation prints,
so what is confirmed is what runs. A command that has started is not
interrupted by stopping the run: it is let finish, and nothing runs after
it (`StepResult.LogErr` says apart when a command ran and its outcome
could not be recorded). The time limit of the runner (20 seconds) holds
all the same: a `launchctl` that does not answer at all is stopped, its
step fails with `launchd.ErrNoAnswer`, and the log has the failure.
Nobody knows then whether the change was made, and the error says so.

### By file, not by label

launchd knows a service by its label and by nothing else, and **any file
may claim any label**: a copy of a property list from `/Library`, two
installers that share a name, a file put there on purpose with the label
of Apple's Dock. A launchctl command names a label. So an action of the
startup module is only ever planned, and only ever run, when it can reach
nothing but the service that the very file the user pointed at defines
(`worker.owned` in `internal/modules/startup/actions.go`):

- **No other file defines the label.** `takeCensus` reads the label of
  every property list that can define a service: `~/Library/LaunchAgents`,
  `/Library/LaunchAgents`, `/Library/LaunchDaemons`, Apple's folders under
  `/System/Library` and `/Library/Apple/System/Library`, the
  `Contents/Library/LaunchAgents` and `LaunchDaemons` of the applications
  in `/Applications` and `~/Applications`, and the agents and daemons the
  background items store knows (when the store is readable). One rival is
  enough to refuse, and the reason names it.
- **What is loaded under the label was loaded from this file.**
  `launchctl print` reports the path; a service from another file, or from
  no file launchd names, is refused. This is asked in `gui/<uid>` and in
  `user/<uid>`; an agent loaded in the background session is shown and
  left alone even when it is this file's.
- **The file is still the one that was listed, byte for byte.** Its stamp
  and the SHA-256 of its content are compared: a file rewritten in place
  keeps its identity, and `bootstrap` loads whatever the file says when it
  runs.
- **A symbolic link is never acted through, and neither is a file with
  more than one name.** "The same file" means the same path once links on
  the way are resolved, not the same inode: a hard link in the user's
  folder to the property list of another service is another name of that
  file, and by the inode alone it would pass for the service's own. A file
  of the user whose link count is above one is shown and left alone.

All of this is checked when the plan is made and **again right before it
runs**: the plan is made anew from what is there at that moment, and runs
only if it comes out as the plan that was confirmed (`errNotAsConfirmed`
otherwise, and nothing runs). After a `bootstrap`, launchd is asked what it
has under the label: it must be this file.

Removing a broken agent is two things in a fixed order: `bootout` through
`Apply`, then the property list to the Trash through the engine; if the
first fails, the second does not happen.

### Local snapshots

A local Time Machine snapshot is a moment the Mac can be restored to,
and once it is removed it is gone: nothing puts it back. It is not a
file, the engine is never handed one, and unlike caches and logs it
does not grow back by itself. So it is fenced like
a launchctl command, in the disk usage module (`snapremove.go`):

- **One command, one form.** Only `tmutil.go` runs it, and only as
  `tmutil deletelocalsnapshots <date>`, the date being exactly the form
  Time Machine writes in a name (`2026-12-14-100512`, checked by
  `tmDate` before anything runs, and held there by the check of the
  engine). Never `thinlocalsnapshots`, never a mount point (which takes
  every snapshot of a disk), never `diskutil apfs deleteSnapshot`. One
  command per snapshot.
- **Only Time Machine's, by the exact name.** `Removable` is
  `com.apple.TimeMachine.<date>.local`, read back from its date and
  compared letter for letter. The sealed system of macOS, the snapshots
  of updates and those of other applications are listed and never
  offered; a plan handed one anyway refuses it.
- **The date takes every disk.** tmutil removes the Time Machine
  snapshots of that date on every mounted disk, so the plan lists the
  snapshots of every mounted APFS volume, and refuses a date when any
  other volume lists a snapshot whose name holds it, whatever its UUID
  (an `asr` copy has the names and UUIDs of its source). The page asks
  the same of every mounted volume (`Space.Others`) and offers no box it
  would then refuse.
- **Exclusions hold.** A volume whose own mount point is at or below an
  excluded path keeps its snapshots, on the page and on the command line
  (`volumeExcluded`); an exclusion inside a volume does not. Where the
  other volumes could not be listed, the page offers nothing either.
- **Looked at twice.** When the confirmation is made and again right
  before each command: still listed (same name, volume and UUID), still
  Time Machine's, the rule on and the configuration read in full, no
  backup running (`tmutil status -X`), nothing that may be restoring
  (`tmutil`, the Time Machine browser or Migration Assistant running,
  from the process list), not mounted (the table of mounts: the browser
  mounts a snapshot as `<name>@<device>`, and tmutil unmounts it from
  under whoever reads it). What cannot be read keeps the snapshot.
- **Logged around it.** `state-start` and `state-done` with the action
  `delete-snapshot`, through `safedelete.StateLog`; a command whose
  start cannot be written does not run, and none runs after it; an
  outcome that cannot be written is said.
- **Let finish.** The snapshot is gone a second or two after tmutil
  starts; tmutil returns 5 to 30 s later. So once started it is never
  stopped: no cancelable context, a process group of its own (the
  terminal's Ctrl-C goes to broom's group only), and broom waits up to
  ten minutes, then leaves it running and reports from the list. The
  check of the engine holds all three in `tmutil.go` (`letFinish`:
  `context.WithoutCancel` at the call, `SysProcAttr{Setpgid: true}`,
  `time.After` of a constant of at least ten minutes, no `Kill` or
  `Signal`). broom handles SIGINT, SIGTERM and SIGHUP alike, so the
  outcome is written: on the command line `Execute` returns before broom
  does; in the interface the work holds the program open (`ui.Hold`),
  and `cli.Interface` calls `ui.StopAndWait` once the program has ended,
  however it ended, which stops what would come after the command in
  hand and waits for it. The wait is said on both routes.
- **What is gone is what is no longer listed.** After the commands the
  snapshots of each one's own volume are listed again (before them,
  every mounted volume must answer), and that, not tmutil's exit status,
  is the outcome: gone, still listed, or not checked (the list could not be
  read, or the disk is no longer mounted), which counts as neither. The
  free space of each volume is measured before and after and reported
  as such, never as what a snapshot held: macOS does not say that.
- **A backup elsewhere.** The confirmation says only what broom
  established: no Time Machine disk is set up (`tmutil destinationinfo
  -X`, which needs no permission), or that broom has not checked whether
  a backup elsewhere holds these moments.

A sandbox never reaches tmutil: its `volume.json` lists the snapshots,
says what Time Machine is doing (`backup_status`), which disks it backs
up to (`destinations`) and, optionally, the mounts, and a removal there
only takes the snapshot out of what the sandbox lists, by its removal
log; its tmutil answers in the real one's words and exit status. On the
command line the module is a `module.SnapshotRemover`: `broom clean
--module diskusage --snapshot <date>` hands it the dates named; if one
of them cannot go, none is removed.

## Reading files nobody vouches for

Whatever a process of the user can put into `~/Library/LaunchAgents`,
broom reads, and the `Info.plist` of every application, which is whatever
its author wrote. `internal/plist` is how, for the startup module and for
the uninstaller alike (`readPlist` there follows a link, as it always did,
and takes text where it expects text and nothing otherwise):

- **Only a regular file is opened.** `ReadRegular` looks (`lstat`), opens
  with `O_NOFOLLOW|O_NONBLOCK`, and looks again at what it opened
  (`fstat`): a named pipe, a device or a socket is never read, so nothing
  waits for a writer that never comes. `ReadFollowing` is for what is only
  shown (installers put links into the system-wide folders, and launchd
  follows them): it resolves the link first and then opens the target the
  same way, so a link to a pipe is refused like the pipe.
- **Never more than the limit.** The size is checked on the open file, and
  reading stops one byte past the limit: a file that grows is not read on.
- **Bounded decoding.** The package has its own small decoders for the two
  forms that matter, XML (over the tokenizer of `encoding/xml`, which does
  not recurse and does not expand entities a document defines) and binary.
  Depth and the number of values are capped (`Limits`), every length of
  the binary form is checked by division before anything is sliced, a
  container that holds itself is refused, and shared containers cannot
  multiply past the cap. No memory is set aside for a count a file only
  claims: a container asks the budget first, and the offset table is read
  where it lies. The old text form (OpenStep) is not read, on purpose:
  the package stays two small decoders. macOS still reads that form, so
  a caller must not take "not read" for "says nothing". The startup
  module lists such a file as not understood. The uninstaller treats an
  application whose `Info.plist` is there and could not be read
  (`app.unread`: this form, a broken file, one over the limits) as one
  whose identifier is unknown, not absent: the application is listed and
  left alone (`blockUnread`), nothing is offered as its own, and no
  leftover is called an orphan while it is installed, because what is
  named after an identifier nobody could read looks exactly like one.
  `Parse` also recovers from a panic, should a decoder have a mistake
  after all: a hostile file costs one item marked as not understood,
  never the program.
- **Read the way Apple reads.** Integers (`010` is ten; `0x` for
  hexadecimal; nothing after the digits), the XML prolog with or without
  quotes (Apple ships a launch agent with `<plist version=1.0>`), and a
  key that stands twice in a dictionary, which Apple also ships: the first
  value counts in the binary form and the last in XML. What launchd makes
  of such a key is not known, so `Document.Repeated` reports the repeated
  keys of the top level with all their values. The startup module refuses
  a job that repeats `Label`, `Program`, `ProgramArguments` or
  `BundleProgram` (it is listed as not understood rather than shown one
  way), and counts every label such a file gives when it looks for rivals.
- **Bounded keeping and showing.** A file within every limit of the reader
  can still say one thing ten thousand times: the binary form stores a
  megabyte of text once and refers to it as often as it likes. So what the
  startup module keeps of a job is cut when it is read (`readJob`: the
  number and length of arguments, names, the label, a program too long to
  be a path), and the text of the whole property list for the details view
  is bounded as a whole (`render`: so many lines, each key and value cut
  to a length, a text that stands again shown as a reference to the line
  it first stood on, and what does not fit counted, not walked).
- The first version used `howett.net/plist`, which panics on lengths that
  wrap around and unfolds shared containers without limit (a file of 129
  bytes became 92 MiB). The uninstaller read its files with it too, by
  plain `os.Open`: a named pipe among the launch agents then stopped every
  command of broom, each of which asks every module for its rules. No file
  is read with it any more. What is left for it is the entitlements that
  `codesign` prints (`uninstall/tools.go`), and the tests, which write
  fixtures with it and compare the two readers; one test does that on real
  folders when `BROOM_PLIST_CORPUS` names them
  (`TestCorpusReadsLikeTheReferenceLibrary`).

## Going online

broom works from what is on the disk, with one exception: the list of
outdated applications (`internal/modules/updates`) asks the Sparkle feeds
the applications name and Apple's App Store lookup, **and only when the
user asks** (`c` on its screen, `broom updates --check`). Nothing else
goes online, and nothing goes online on start, in the background, or in
`broom scan`.

- **One file.** `internal/modules/updates/web.go` is the only production
  file that goes online: the only one that imports `net`, `net/http` or
  `crypto/tls` to reach beyond this Mac
  (`TestOnlyOneFileGoesOnline` reads every source file for it; `net/url`,
  which only parses, is free). The module asks through one seam,
  `updates.Fetcher` (`Fetch(ctx, address, limit)`): the real one there,
  and in a sandbox `<sandbox>/updates.json`, which stands for the servers
  (an answer from a file, or an error by name) and for the Mac (version of
  macOS, processor, App Store country). Inside a test binary the real one
  resolves only `localhost` and connects only to loopback addresses
  (`ErrTestGuard`): its tests (`web_test.go`) run it against a TLS server
  of their own, through a resolver and a network of their own where they
  need other addresses, and fail when the user agent (to the server and
  to a proxy), the limit of an answer, the lack of a cookie jar, the
  verification of certificates, the closing of connections or the rules
  of redirects change. Raw sockets of `unix` and `syscall` (by name, by
  their `SYS_` numbers, or behind a dot import) are refused by the same
  test. One other file imports `net` and `net/http` and goes nowhere:
  `internal/docker/system.go` speaks HTTP to a Docker daemon of this Mac
  over its unix socket, and the same test holds every dial and listener
  in it to the network `"unix"`, written out at the call.
- **What a request carries.** A `GET` of the address and nothing about
  the user: the user agent `broom`, no cookie jar, no referrer (Go's
  client adds one on a redirect; `redirect` takes it off). HTTPS only, for
  the address and for every redirect, at most three of them. Each request
  has a transport of its own, closed when it is done, and every
  connection goes through `web.dial`, which resolves the name once and
  judges the address it is about to connect to: once a request followed a
  redirect, and its first connection went to a public address, it
  connects to no loopback, private, unique-local, link-local, unspecified
  or carrier-grade NAT address (IPv4-mapped forms included). No lookup is
  made apart from the connection, so DNS answers that change between two
  lookups change nothing. A feed whose own address is local is the
  application's choice. Through a proxy every connection is to the
  proxy, and this says nothing about where the request leads.
  Certificates are verified by Go as usual, and nothing turns that off.
  The proxy is the environment's (`http.ProxyFromEnvironment`, Go's
  default), and sees the user agent `broom` on `CONNECT` too. The servers
  a request was sent on to are counted with those asked, their names made
  printable (`reachedHost`).
- **Bounded.** Four requests at a time, 15 seconds each, 60 for the whole
  check, which the user can stop (`ctx`). An answer is read up to its
  limit and refused past it, not cut. A feed is read by `encoding/xml`
  in strict mode without entities of its own (nothing is fetched for a
  DTD), with caps on depth, items and tokens; an answer that cannot be
  read is one application marked `could_not_check`.
- **Untrusted text.** What comes from a feed, the App Store, an
  `Info.plist` or Homebrew's files is made printable where it comes in
  (`untrusted`, `homebrew.Printable`): no control character, line break
  or mark that turns the text is kept, so no note, line or command built
  from it can carry one; `explain` passes every line through `printable`
  once more. Names and paths stay exact for JSON and are printed through
  `printable` and `core.Visible`. `TestNoTextFromOutsideReachesTheTerminal`
  walks every field of every source. Release notes are never rendered. The page `a` opens in the App Store is built from the
  number Apple gave, digits only (`storePage`).

Homebrew is read, never run: `internal/homebrew` reads the records in the
Caskroom and the cask data Homebrew keeps in its cache (the API data of
Homebrew 7 through its index, or in one piece) and in the clones of its
taps. It is the one reader of the Caskroom: the uninstaller
(`uninstall/homebrew.go`, which decides what a record means for
removing its application) and this list both take their records from
`homebrew.Records`. A record says what was read of it and, apart, what
makes it uncertain: variations that change its artifacts, a receipt
whose artifacts are broken, an `app` stanza of a shape broom does not
fully know, or one that goes into an application folder broom does not
take. The uninstaller takes any of these for an unread definition (its
record stays); the list only needs to know which application a cask
belongs to, and ignores them. Where a cask put its application is the
`appdir` of its `config.json`, looked up as Homebrew's `cask/config.rb`
does: `explicit`, then `env` (`HOMEBREW_CASK_OPTS` at installation),
then `default` (`homebrew.appDir`). The record also says how certain
that is (`homebrew.Certainty`): the uninstaller says that an
application is gone, and prints `brew uninstall --cask --force`, only
when it is certain (`survey.orphanCasks`). The engine still opens the Caskroom
on its own, to move a record (`safedelete/caskroom.go`); the
uninstaller's list of installed commands only lists the names in it.

The list takes its applications from the uninstaller: `uninstall.Inventory`
gives what `discover` finds, and the registry (`registry/updates.go`)
hands it to the module, which imports no other module.

## The environment

Nothing reads `$HOME`, calls `time.Now` or lists processes directly. All of
it comes from `env.Env`:

```go
type Env struct {
    Root      string         // "/" on the real machine
    Home      string
    ConfigDir string
    UID       int
    Procs     ProcessLister  // running processes
    Now       func() time.Time
    Sandboxed bool
    Vars      func(string) string  // environment variables of the session; nil reads none
}
```

- `e.HomePath("Library", "Caches")` and `e.SysPath("Applications")` build
  paths. **Always** use them: a hard-coded `/Applications` escapes the test
  sandbox (the engine's test guard will refuse it, and your test will fail).
- The filesystem itself is the real one, below an injectable root. There is
  no virtual filesystem: the engine's guarantees are about real descriptors,
  devices and inodes, so tests exercise those.
- `e.Running(ctx)` returns a `Snapshot` of processes. `Snapshot.Blind()`
  tells when applications run but none could be identified (no graphical
  session): treat application data as possibly in use then.
- `e.Tilde(path)` shortens a path for display.
- `e.Var(name)` reads an environment variable of the session
  (`OLLAMA_MODELS`, `HF_HOME`). Only the real machine has them: a sandbox
  and a test read none, unless a test sets `Vars`. A folder taken from one
  is looked at only inside the home folder, not the home folder itself, on
  its volume, with no link on the way, and neither at nor above a place of
  the hard denylist nor inside one that protects what it holds (the user's
  own folders, synced storage, keys) nor inside a library package
  (`junk/places.go`). Otherwise nothing there is declared, listed or
  opened, and the scan says so: a warning on the command line, a row in
  the interface.

In tests:

```go
e := envtest.New(t, env.Proc{PID: 1, Path: "/Applications/Safari.app/Contents/MacOS/Safari"})
envtest.Write(t, e.HomePath("Library", "Caches", "com.example", "blob"), 4096)
```

`envtest.New` gives a root in `t.TempDir()` with a home at `Users/test`, a
fixed clock (`envtest.Epoch`) and the processes you pass. `envtest.Write`,
`Mkdir`, `Symlink` and `Exists` build and inspect fixtures.

By hand: `scripts/sandbox.sh <dir>` builds a fixture home, and
`BROOM_SANDBOX=<dir> broom` runs against it (the masthead says `SANDBOX`).
`<dir>/processes.json` lists what "runs" there, `<dir>/open-files.json`
what its processes hold open, in place of lsof (`{"open": {"<path below
dir>": "<process>"}}`, or `{"error": "…"}` for an lsof that cannot be
run), `<dir>/uninstall.json`
says what `codesign`, Spotlight and `pkgutil` would say about its
applications (Homebrew's records are files: the sandbox has a Caskroom
in `<dir>/opt/homebrew`), `<dir>/volume.json` what Foundation and
diskutil would print about a volume there (its purgeable space, its
snapshots), and
`<dir>/launchd.json` what launchd "has loaded" there, for every module
that asks: the uninstaller reads the table the simulated launchd prints
for `launchctl list`, the startup items its `launchctl print`, so the two
cannot disagree about an agent. `<dir>/updates.json` says what the
servers the list of outdated applications asks would answer, and which
Mac the sandbox stands for. A sandbox never asks the tools of the real
machine, and never goes online.
Running an external command is reserved like removing is: the same test
that guards removal lists the files that may call `os/exec`, with the
reason (`ps` and `lsappinfo` in `env`; `codesign`, `mdls`, `mdfind`,
`launchctl list` and `pkgutil` in the uninstaller; `osascript` and
`diskutil apfs listSnapshots` in disk usage; `lsof` in the large files and
junk modules; `git ls-files`, `git check-ignore`, `lsof` and `open -R` in
the project-artifacts module, all of them only reading; and
`internal/launchd`, the one place that runs a launchctl command that
changes anything).

## The terminal interface

A module's view is a `ui.Screen`:

```go
type Screen interface {
    Init() tea.Cmd
    Update(msg tea.Msg) (Screen, tea.Cmd)   // return ui.Back to close
    View(width, height int) string          // exactly width x height
    Title() string                          // after the brand in the masthead
    Status() string                         // right side of the masthead
    Keys() [][]key.Binding                  // first group: footer; all: help
    Capturing() bool                        // typing text: letters are yours
    Busy() bool                             // changing the disk: do not quit
}
```

The shell owns the frame: the masthead, separators, key hints, the `?` help
overlay (built from `Keys()`), `q` and `ctrl+c`. A screen draws only the
area it is given and must fill it exactly; `ui.Box(lines, width, height)`
does that. Every other message (`tea.WindowSizeMsg` excepted) is forwarded
to the open screen, including `tea.BackgroundColorMsg`, on which a screen
rebuilds its theme.

### Reuse the flow

Most modules do not write a screen. `ui.Flow` is the whole sequence: scan
with progress (cancellable), a checkbox tree with a details pane and a
running total, a `/` filter, a confirmation with count, size and disposal,
removal through the engine with progress, and a summary with what failed:

```go
func (m Module) Screen(deps ui.Deps) ui.Screen {
    return ui.NewFlow(ui.FlowConfig{
        Title: m.Info().Title,
        Rules: m.Rules(deps.Env),
        Scan: func(ctx context.Context, emit func(ui.ScanEvent)) ([]core.Finding, error) {
            return m.Scan(ctx, module.ScanOptions{Env: deps.Env, Config: deps.Config}, emit)
        },
        // Group: optional. Default is category > rule > finding.
    }, deps)
}
```

`FlowConfig.Group` arranges the findings into your own tree (by folder, by
duplicate set, by application). Put the `*core.Finding` in `Node.Data` of
each leaf: the flow removes exactly the checked leaves whose data is a
finding. `FlowConfig.Summary` adds lines of your own to the summary of a
run (the uninstaller names what went to the Trash and how to bring it
back); it gets the results and the number of free rows.

A screen may also host a flow: the uninstaller shows its list of
applications and opens a flow per application on top of it. Wrap the
commands the flow returns, and turn its `ui.Back` into your own message:
the shell would close the whole module on it (`closing` in
`internal/modules/uninstall/screen.go`).

Optional hooks, for modules that need more than the default:

- `RuleFor`: the rule of each finding, for a `module.Scoped` module.
- `InUse`: asked right before the confirmation which checked findings are
  open in a running process. One not marked in use at the scan is marked
  now, unchecked and left out; the user can select it again on its own.
- `Details`: the details pane of a node, instead of the standard one.

A module's own screen can wrap a flow: `Scanning()`, `Reviewing()` and
`Current()` say where it is, and `Regroup()` builds the tree again with
`Group` (after the module changed how it groups or sorts), keeping the
selection, the filter and the cursor. `internal/modules/large/screen.go`
does that.

What the flow guarantees, so a module does not have to:

- The confirmation names every entry that goes, with its size and where it
  goes; it scrolls. Nothing is removed that was not listed there.
- Under a filter, a group row, "select suggested" and "select none" act
  only on the entries the filter shows.
- Before the confirmation it takes a fresh process snapshot: an entry whose
  application started since the scan is left alone, and the screen says so.
- It warns when the scan is more than ten minutes old.

### A screen of your own

The duplicate finder does not fit the flow: the user chooses which copy of
each set stays, and that choice decides what is handed to the engine. Its
`dupes.Screen` is built from the pieces below and keeps the flow's
promises itself (the confirmation names everything that goes and what
stays; nothing is handed to the engine that was not listed; a stale scan
is called out). If you write a screen, hold on to these:

- one function turns the selection into engine items (`dupes.plan`), and
  it checks its input rather than trusting the screen;
- the rule handed to the engine declares exactly the entries on the
  confirmation, so a bug in the screen meets `ErrOutsideRoot`;
- what must never be selected is a `Node.Disabled` row, not a convention.

### The pieces

For a view the flow does not fit (the disk usage analyzer):

- `ui.Theme` (`ui.NewTheme(dark)`): the styles. Use them; do not invent
  colors. Meaning never rests on color alone: a mark, a word or a bracket
  always says the same thing, so `NO_COLOR` loses nothing.
- `ui.Tree` (`ui.NewTree(roots, theme)`): groups and checkable leaves,
  tri-state boxes, expand and collapse, filter, scrolling, arrow and vim
  keys. `Node.Disabled` cannot be checked; `Node.Reserved` is checked only
  when the user points at it or its direct parent; `Node.Solo` only on its
  own row (entries in use, entries a scan held back). For a list of things
  that are shown rather than measured, `Tree.HideSizes` drops the size
  column, and a group marked `Disabled` shows no box (the startup items
  screen uses both).
- `ui.Fit`, `ui.Box`, `ui.Wrap`, `Theme.Line`, `Theme.Bar`: layout helpers.
- `ui.GroupByRule`: the default tree builder.
- `ui.NewConfirmFlow(cfg, deps, findings, scanned)`: the flow's
  confirmation, removal and summary for findings your own view chose
  (the disk usage analyzer's Trash action). Declining or leaving the
  summary closes it with `ui.Back`; `Results()` says what happened.

A module whose scan is a report rather than findings to clean implements
`module.Reporter` as well: `broom scan` then prints its report (with
`--depth` and `--path`), and its `Scan` returns no findings. If it also
implements `module.Resolver`, `broom clean` takes exactly the entries named
with `--path`, each resolved and measured by the module and checked by the
engine, all or none; without `--path` it takes nothing.

A path named on the command line is one of several spellings the volume
finds the entry under (another letter case, an accented letter as one
character or as two). A resolver returns the spelling the disk has
(`diskusage.listedAs` finds it by the identity of the entry, not by rules
of spelling), and `cli.within`, which refuses a named path that lies
inside another named one, compares the folders above the inner path with
the outer one as objects on disk as well as text.

Design constraints: usable at 80x24 (the body you get is 80x20), correct at
any size, readable on light and dark backgrounds, no reliance on color.

## Testing a module

The junk module's tests are the template (`internal/modules/junk/junk_test.go`):

- rules are well formed, and the engine accepts what each rule finds
  (`TestEveryRuleCanActOnWhatItFinds`);
- scans against fixture trees, including running applications, unreadable
  directories, symbolic links, exclusions and cancellation;
- one end-to-end test: scan, execute the preselected findings, check what is
  left and what must still be there.

CI runs lint, vet and the tests on Linux, and the full suite once on macOS.
Code that only makes sense on macOS belongs in a `_darwin.go` file with a
Linux counterpart, as `internal/safedelete/rename_*.go` does.

### The captures of the screens

`docs/screens` holds what the interface draws: one text file per screen
and language, 207 screens in English. They are tests. `go test
./internal/screens` draws every screen again and fails on any difference
from the committed file, for every language that has a folder in
`docs/screens` (so a change of layout, or of a word, shows in the pull
request that makes it); `-update` writes the files instead.

```sh
task screens                                        # compare, every language
task screens:update                                 # write them
go test ./internal/screens -update -lang de         # one language; a new one gets the layout screens
go test ./internal/screens -update -lang de -full   # ... every screen
go test ./internal/screens -screen settings         # screens with this in the name
go test ./internal/screens -ansi /tmp/ans           # also the colors, for the designer (.ans)
```

(`BROOM_SCREENS_UPDATE=1`, `BROOM_SCREENS_LANG`, `BROOM_SCREENS_SCREEN`,
`BROOM_SCREENS_ANSI` and `BROOM_SCREENS_FULL` do the same, for a command
that runs the tests of every package.) A language is *full* when its folder
has `02-review.txt`, and then has every screen; every other language has
the 50 screens whose layout depends on its words: confirmations, wide
screens, settings (`layout` in `internal/screens/sets_test.go`).

The screen designer (`tools/designer`, [DESIGNER.md](DESIGNER.md)) opens with
some of these screens in colors. Its test runs this one for English (`-ansi`)
and fails when a capture in `tools/designer/captures` is not what the
interface draws, so a change to the interface needs `task designer:update`
after `task screens:update`.

How it works (`internal/screens`, all of it `_test.go` files):

- `scripts/screens.sh --list` is the one list of screens: name, window,
  what is done to the sandbox, the keys. The tests read it, so a new `shot`
  there is a new capture, and the script still captures everything in tmux.
- The real shell model (`cli.App.Shell`, the same wiring as `broom`) is
  driven in the process. Keys are the bytes a terminal sends, decoded as
  bubbletea decodes them. Commands run on goroutines of their own, as under
  a program, and the model is drawn after every message. The window is a
  `uv.ScreenBuffer` of the fixed size, drawn the way bubbletea's renderer
  does it, so lines are cut and wide characters counted as on a terminal.
- Nothing is slept. A key waits until the screen is no longer at work
  (`shell.App.Working`: a scan, a check, a clean is done), and for the
  quick commands it started (leaving a screen). Each screen runs in a
  `testing/synctest` bubble: the clock stands still until every goroutine
  waits, so timers (spinners, the blink of a cursor) neither delay nor
  disturb a capture.
- The sandbox (`scripts/sandbox.sh`) is built once per process and cloned
  (APFS `clonefile`, a few milliseconds) for each screen; a screen that
  changed nothing in it leaves it to the next. Hard links, which a clone
  does not keep, are made again. It lives in `/tmp/bs.NNNN/s`, as when
  `screens.sh` runs, so a path on a screen is as long as it was there, and is
  written as `/sandbox`.
- What would change from run to run is fixed: the clock of the interface
  starts at 14 December 2026, 12:00 UTC and moves one second a key (so
  "6.9y" and the time of a run are the same every year); the disk is 494 GB
  with 163 GB free (`cli.WithVolume`, `diskusage.VolumeOf`); the files the
  sandbox just made are dated just before that moment; a process number in
  the name of a run is 12345. Sizes are what the disk holds for a file, and
  APFS reserves ahead while it is busy (a file of 23.4 MB can hold 24 MB), so
  a file that holds more than it needs is written again in one piece when the
  sandbox is built (`trimAllocation`): the same sandbox is the same size on
  every Mac, and under any load.
- Languages go to a few processes (up to six, one sandbox each), longest
  first; the tests of a language never depend on the others.
- Tests only act inside the temporary directory (the guard of
  `internal/safedelete`); the capture sets `TMPDIR=/tmp` for its process,
  where its sandbox is. The guard stays as it is.

What stays in `scripts/screens.sh --terminal`: the four screens that are
caught half way, by timing (`18-scanning`, `large-02-scanning`,
`diskusage/01-measuring`, `uninstall-30-checking`: their counts and times
are those of the moment), and the six that mount a disk image inside the
sandbox (`diskusage/12` to `17`). The tests neither write nor compare
them. Run the script for them (`scripts/screens.sh --terminal`, with
`--lang` for another language) when something that they show changed.
The command line captures (`*-cli-*`, `uninstall-29-command-line`,
`startup-33`, `startup-34`) are pasted by hand.

## Drawing a screen

Every screen draws with `ui.Theme` (`ui.NewTheme(deps.Dark)`, rebuilt on
`tea.BackgroundColorMsg`). Use its pieces rather than styles of your own:

- Everything stands between two margins of two cells, at the left and at
  the right, as the masthead and the keys do: text, the rows of a list, a
  chip, a field, a pane. Start a row with the margin and give text the
  width less both (`textWidth`); a pane beside another has margins of its
  own, and nothing else is drawn between the two. Only what runs across
  goes from edge to edge: a rule (`Line`) and the band of the cursor
  (`Selected`), whose text still starts and ends at the margins.
  `ui.Box` and `Selected` cut a row that is too long before the right
  margin (`ui.FitRow`). `TestNothingStandsInTheMargins`
  (`internal/screens`) reads every capture for it.
- `Heading` for a heading and `Label` for a badge or a column head: they
  put text in capitals through `Theme.Upper`, the one place that changes
  case. Never call `strings.ToUpper` in a view: Chinese, Japanese,
  Korean, Thai, Hindi and Bengali have no case, and Turkish capitalizes
  `i` as `İ` (`Theme.Lang` decides, `ui.SetLanguage` sets it).
- `Selected(line, width)` for the row under the cursor of a list of your
  own: a band in the brand gradient, and with `NO_COLOR` (`Theme.Mono`) a `▶` in
  its first cell too, since a band is not seen there; `Theme.Point` does
  that for a row you draw yourself. The pointer takes the margin, never a
  column of its own. A `ui.Tree` draws its cursor so itself.
- A badge (`IN USE`, `CAUTION`, a status) stands at the right margin of
  its row, against the sizes and counts when the row has them; the name
  gives way to it. A `ui.Tree` places a `Node.Badge` so itself.
- `Bar` and `Lane` for progress, `Big` for a size that matters, `Chip`,
  `KeyLine` and `Buttons` for keys and answers.
- Measure text as it is seen, never with `len` or `%-10s`: `ui.Fit`,
  `ui.PadRight`, `ui.PadLeft`, `ui.StringWidth`, `ui.Graphemes`. A CJK
  character takes two cells, a Devanagari syllable with its marks one,
  and a label in another language is longer than the English one: let
  columns take the width of their widest label, and let text wrap or cut.

Motion has one switch, `ui.Motion()`; the setting (Automatic, On, Off),
`BROOM_REDUCED_MOTION` (which wins), the terminal and *Reduce motion* of
macOS decide it, at start and when the setting changes
(`ui.MotionFromSettings`, then `ui.SetMotion`). The shell runs one clock for the whole
interface and sends `ui.FrameMsg` to the open screen only while
something moves. A screen that moves implements `ui.Animator`
(`Activity`), hands frames to what it holds (`Tree.Frame`, a `Flow`),
and may implement `ui.Worker` (`Working`, so that the shell knows it
is at work). Screens switch at once, without a transition. Use
`ui.Spring` and `ui.Pulse`: with motion off they jump and never run.
Spinners come from `ui.NewSpinner` and start with `ui.SpinnerTick`, which
does nothing with motion off.

## Languages

broom speaks the language of a catalog, `internal/i18n/catalog/<tag>.toml`;
English is the source, and [TRANSLATING.md](TRANSLATING.md) is for the
translators. For whoever writes code, there are two kinds of text.

**What a screen or a command says** goes through a key of `en.toml`,
never a literal:

```go
i18n.T("flow.nothing_to_clean")                       // a text
i18n.T("settings.not_saved", "reason", why)           // with a placeholder: {reason}
i18n.N("flow.items", n)                               // a count: one, few, many, other
i18n.N("dupes.step_read", total, "done", done, ...)   // a count and other placeholders
```

Write the key out: `TestEveryKeyTheCodeAsksForIsInEnglish` parses the
source and checks that every key exists, that `T` asks for a plain text
and `N` for plural forms, and that the values given are exactly the
placeholders; `TestEveryKeyOfEnglishIsUsed` finds keys nobody asks for
any more. A key added to `en.toml` must be added to every catalog the
tests hold complete (`complete` in `catalog_test.go`, Russian today), in
the same pull request.

**What the code holds in English because it is data as well** (the
`Title`, `Description`, `Caution` and `Category` of a rule, `Info` of a
module, `Finding.Note`, `Finding.Stays`, a `Node.Badge`, the reason of an
error, the help of a command) stays English in the struct: JSON output,
the removal log and the configuration keep it so. It is translated where
it is shown, with `i18n.Text(english)`, which finds the English text among
the keys under `data.` (as it is, as a pattern with placeholders, or
sentence by sentence). Add each such text under `data.` in `en.toml`;
`TestEveryTextOfTheModulesCanBeTranslated` (`internal/registry`) checks
every rule and setting of every module, `TestEveryHelpTextCanBeTranslated`
(`internal/cli`) the help. A badge is translated where the tree draws it;
a `Node.Label` is not (it is often a file name), so translate a label
that is a text when the node is made.

Numbers and the rest:

- `i18n.Bytes(n)` for a size a person reads (`1,5 ГБ`), not
  `core.FormatBytes`, which stays for JSON and flags; `i18n.Itoa(n)` and
  `i18n.Decimal(v, digits)` for numbers; `i18n.Date(t)` for a day.
- `Theme.Upper` for capitals (never `strings.ToUpper`): it follows the
  language (Turkish İ, Greek without accents).
- `why.Explain(err)` (or `ui.Explain`) for the reason the engine gives:
  `safedelete.Explain` is the English one, for the log.
- Pad and cut by cells, never by bytes: a translation is longer, or wider.
  The tests render the flow and the settings in Russian and in the
  pseudo-languages `en-XA` (longer words) and `en-XW` (letters two cells
  wide) and check every line.

The language is chosen once, at start, by `cli.App` (`--lang` or
`BROOM_LANG`, the setting, `LC_ALL`, `LC_MESSAGES`, `LANG`, the languages
of macOS, English), and again when the settings change it; `i18n.Lang()`
is it, and `Theme.Lang` follows. Key bindings are made with their help in
the language when a screen is made; a screen made before the language
changed keeps its own until it is opened again.

## Settings

`config.Load(env)` reads `~/Library/Application Support/broom/config.json`
(`env.ConfigPath()`), and, from earlier versions, `~/.config/broom` and
`$XDG_CONFIG_HOME/broom` (`env.LegacyConfigDirs`), which are never
written. It never fails: what cannot be read is a `config.Problem`, shown
as a warning, and the rest is the default. Settings only add protection,
and the reading follows from that:

- what may protect a path and could not be read (the file is not JSON,
  an unknown key, an exclusion written as a pattern, a misspelled rule)
  makes the configuration `Degraded()`: `clean` and `startup` refuse to
  change anything (`config.ErrNotInForce`) until it is fixed; the
  interface shows the warnings on the main screen;
- a file read in part is `Lossy` and a file of a newer version
  `ReadOnly`: `config.Save` refuses both, so that nothing a user wrote
  is lost by saving over it;
- an old file still adds its exclusions and switched-off rules once the
  new one exists (`Config.Inherited`); they cannot be taken away here.

`config.Save` writes through `safedelete.WriteSettings`. The settings
screen (`internal/settings`) saves every change at once and sends
`settings.ChangedMsg`; the shell then rebuilds the engine with the new
exclusions and the frame in the new language.
