# broom next to Mole: benchmarks

How long broom and [Mole](https://github.com/tw93/Mole) take for the same
work, what each finds on the same data, and what each costs to run. The
method comes first; the script, the data generator and the workflow that
produce the numbers are in this repository, and anyone can run them on a
fork.

Every number here was measured on GitHub-hosted CI virtual machines with 3
cores, on a synthetic developer's home written for the purpose. **No real
Mac was measured.** A number is never without the command line that
produced it, and each headline carries its limit.

In short, from three runners on 2026-12-19, of the released **broom
0.2.1** and Mole 1.77.0: broom's junk scan took 5.94 to 9.01 times less
time than Mole's dry run, and its search for project folders 7.64 to 12.53
times less, on every runner. Of the data's caches, logs and Trash, broom's
defaults take 8.95 GB and Mole's dry run 9.54 GB, not the same things, and
broom lists 4.07 GB more that it does not select; counting the
applications' own caches too, which broom selects and Mole keeps when it
cannot confirm without administrator rights that a cache database is idle,
9.42 against 9.70. On a repeat look at the disk Mole took 0.37 to 0.46 of
broom's time, answering from its cache, which did not see a file added
below unchanged folders. On a first look and from a cold cache broom's
median was the lower on every runner (Mole's over broom's 1.08 to 1.24),
but measurably so on two runners of three on a first look and on one cold:
no conclusion. broom's disk-usage view used 5.2 to 5.7 times Mole's memory
(largest process), its junk scan 55 to 56% of Mole's. Start-up showed no
measurable difference, though Mole's median was the lower on every runner
(Mole's over broom's 0.73 to 0.81). Mole installs smaller: 14.8 MB against
42.9 MB. All of it on a synthetic home on a 3-core CI virtual machine.

## What is compared

Only commands that do the same work, on the same tree, in the same job.

| Work | broom | Mole | Same work? |
|---|---|---|---|
| Junk: what can be cleaned from caches, logs and the Trash | `broom scan --json` | `mo clean --dry-run` | Both list what their junk cleanup would take and change nothing. The scopes differ: Mole's dry run also looks for what removed applications left (broom does that in its uninstall module), checks for large files and project folders to hint at, and asks developer tools such as `go`, `npm` and `brew` about their caches; broom's scan also lists browser history, cookies and sessions (never selected for you). Mole's `--debug` prints the time of each of its steps, so the share of the steps broom has no counterpart for is shown next to the total. |
| Project build folders (`node_modules`, `target`, `.venv`...) | `broom scan --module artifacts --json` | `mo purge --dry-run` | Both find and size the dependency and build folders of projects, in `~/Projects`. Mole reads the folders to search from `~/.config/mole/purge_paths` (`mo purge --paths` edits it); without that file its first run discovers them (a default list, plus every folder of the home folder that holds a project within two levels) and saves them ([project.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/project.sh#L102-L151)). The script writes that file with `~/Projects` alone, Mole's best case, and keeps it in the results; broom is told `~/Projects` in its configuration file. broom at its default, the whole home folder, is timed as well (`broom-home`). |
| Disk usage of the home folder | `broom scan --module diskusage --json --path ~` | `mo analyze --json ~` | Both measure every file below the home folder and give the size of each folder in it. broom also asks macOS for the volume's free and purgeable space and its snapshots. Mole keeps the measurement of each folder in a cache (`~/.cache/mole`) for 7 days and reuses it while the folder's own modification time is unchanged; broom keeps none and walks again every time. Both are timed on a **first look** (Mole's cache emptied before every run) and on a **repeat look** (the cache Mole's previous run left). |

The modes:

- **cold**: before every run the file system cache is emptied (`sync; sudo
  purge`) and, for Mole, its own cache folder `~/.cache/mole` is removed:
  the first look at the tree.
- **warm**: each command runs once untimed, then every run follows the one
  before it with nothing emptied: the tree is in memory, and Mole's cache
  holds what its previous run left. For disk usage this is the **repeat
  look**.
- **walk** (disk usage only), the **first look**: the file system cache
  stays warm, Mole's cache is removed before each of its runs.

Mole has administrator rights for part of its junk cleanup (system caches,
logs and more, in the steps of its *System* section), run only when `sudo`
already works without a password. On a user's Mac that is only after
`sudo -v`; on the runner `sudo` never asks. So Mole is run **without**
administrator rights for the comparison (a `sudo` that refuses stands first
on its `PATH`; Mole calls `sudo -n -v` by name,
[sudo.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/sudo.sh#L313)),
and once more **with** them, as `mole-sudo`, reported beside it and not
compared with broom: broom never asks for administrator rights, and what
Mole does with them is work broom leaves alone.

### What each finds

Timings say nothing about what was found. After the data is written, each
command is run once more and what it lists is kept:

- broom: its `--json`, every entry it lists, and apart from that what it
  selects for you (`selected`).
- Mole's junk dry run: `~/.config/mole/clean-list.txt`, the file its dry
  run writes, one path and size a line; and the rows of its output that
  say a tool's own command would clean a cache (`Go module cache · would
  clean`: `go clean -modcache`, `npm cache clean --force`, `pip3 cache
  purge`, `uv cache prune`, `corepack cache clean`, `pnpm store prune`).
  Those write no line to the list; each is counted as found at the root
  Mole hands the tool, resolved on the runner the way Mole resolves it
  (`go env GOMODCACHE`, `npm config get cache`, `pip3 cache dir`, `uv
  cache dir` and so on; [dev.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/dev.sh#L82-L186)).
  `uv cache prune` and `pnpm store prune` remove only what nothing uses,
  so for those two this would count more than they remove. A row with no
  known root is kept in `mole-would-clean-unmapped.txt`. Whether Mole runs
  a tool at all depends on the tool being installed: where it is not, Mole
  falls back to rules of its own (see the results for uv and pnpm on the
  runner).
- `mo purge --dry-run`, `mo uninstall --dry-run <name>` for each
  application of the data, the large files of `mo analyze --json`, and
  `mo installer --dry-run`.

Then one walk of our own (`bench cover`) measures, for every item of the
data, the space of its files that lie in or below a path a tool listed:
allocated blocks, a file with several names once, the same rule for both
tools. A tool that lists a folder above an item covers all of it, one that
lists part of it covers that part. What a tool lists outside the data (the
runner's own caches) is counted apart.

The comparison is like with like: **what each would remove by default**,
broom's preselection against Mole's dry run, with what broom lists and does
not select as a column of its own. Where they differ, the results name the
reason item by item, and where it is a deliberate choice of either tool, it
is named as such with its source.

### The cost of the tool itself

- **Size on disk**: what `brew install` put down and what it downloaded
  (`du -sk`, KiB, given here in MB).
- **Start-up**: from starting the program in a terminal of 100x40
  (`tools/e2etty`, the repository's pseudo-terminal driver) to its first
  full screen: broom's home screen down to its last row (`09  Undo`),
  Mole's menu down to its last entry (`Status  Monitor system health`).
  Polled every 20 ms; the resolution is a few tens of milliseconds.
- **Memory**: the peak of the largest single process (`/usr/bin/time -l`),
  and the peak of the sum of the resident memory of every process of the
  command (sampled every 50 ms from its process group). Mole is a shell
  script that runs many programs; their shared pages are counted once per
  process in that sum, which overstates it, so the largest process is the
  figure to compare.
- **CPU time and memory of every timed run**, as hyperfine 2 records them,
  next to every timing.

### Freshness, the other half of a repeat look

Mole keeps what `mo analyze` measured of each folder in `~/.cache/mole`
and uses it again for 7 days, as long as that folder's own modification
time and identity are unchanged. That is by design: the comment in
[cache.go](https://github.com/tw93/Mole/blob/V1.77.0/cmd/analyze/cache.go#L775-L787)
says a changed folder is refused and an unchanged one reused, and the
entry expires after
[7 days](https://github.com/tw93/Mole/blob/V1.77.0/cmd/analyze/constants.go#L18).
A folder's modification time changes when an entry is added, removed or
renamed in it, not below it. Mole's screen offers `r`, which measures the
folder shown again: since [#812](https://github.com/tw93/Mole/issues/812)
(April 2026) it drops the cache of the folder and its direct children, and
since [#1278](https://github.com/tw93/Mole/issues/1278) (July 2026) it
bypasses the cache through every level
([update.go](https://github.com/tw93/Mole/blob/V1.77.0/cmd/analyze/update.go#L912-L947));
both were reported by users and fixed by Mole's author. `mo analyze --json`
has no option to bypass the cache (its only flag is `--json`); removing
`~/.cache/mole` does. broom keeps nothing between runs.

So next to the timing of a repeat look stands what it returns: after the
warm disk-usage rounds, the script writes a file of 1 GiB into an existing
folder two levels below `~/Documents/Work` and records what each tool says
`~/Documents` holds, before and after. On a runner (the data lives only
there):

```sh
mo analyze --json ~ >/dev/null              # a first look fills Mole's cache
d=$(find ~/Documents/Work -mindepth 2 -maxdepth 2 -type d | sort | head -1)
mo analyze --json ~ | jq '.entries[] | select(.name == "Documents") | .size'
dd if=/dev/urandom of="$d/bench-freshness.bin" bs=1048576 count=1024
mo analyze --json ~ | jq '.entries[] | select(.name == "Documents") | .size'
broom scan --module diskusage --json --path ~ | jq '.tree.children[] | select(.name == "Documents") | .size'
rm "$d/bench-freshness.bin"
```

### What is not compared, and why

- **Removing.** No removal is timed. Mole's `clean` removes for good what
  its rules match, after one question about system caches; broom's
  `clean` takes what its rules preselect, caches for good and the rest to
  the Trash. They do not remove the same things, so their times would not
  be of the same work. The dry runs are the comparable unit.
- **Uninstalling.** `broom scan --module uninstall` finds what every
  installed application left, and what removed ones left, in one command;
  Mole finds the leftovers of the applications it is given (`mo uninstall
  --dry-run <name>`), and those of removed applications inside `mo clean`.
  No pair does the same work, so only what each finds is compared.
- **Large files, installers.** Mole lists the largest files it met as a
  by-product of `mo analyze` (and a 1 GB hint inside `mo clean`), and
  installer files in Downloads and other places with `mo installer`;
  broom has a module for large and old files with its own limits (100 MB,
  or a year unused and 10 MB) and lists only macOS installers in
  `/Applications`. What each finds of the planted files is shown; there is
  no timing pair.
- **Duplicates, startup items, application updates**: broom only.
  **Optimize, status, slim, Touch ID**: Mole only. Nothing to compare.
- **Interactive screens.** `mo clean` has none to drive (it is the same
  command as the dry run, with removal); Mole's `purge`, `uninstall` and
  `analyze` screens are driven by their dry-run or JSON forms, which do the
  same scan. broom's interface is not timed apart from its first screen:
  its scans are the ones its command line runs.
- **Mole's own update check** runs in the background of its interactive
  menu only; it does not delay the first screen measured.

## The machine

GitHub-hosted runners with the `macos-26` label: a virtual Apple M1 with 3
cores and 7 GB of memory, APFS, macOS 26. Each runner is a fresh virtual
machine, thrown away after the job; the image behind the label can differ
between runners of one run, and each runner's `env.txt` records it with
the macOS build. They are shared hosts and their timings vary: every
measurement is repeated, the two tools take turns, and the whole benchmark
runs on three runners at once.

What on such a machine may favour one tool or the other, and is recorded
or stated rather than controlled:

- The runner's shell has Full Disk Access, so neither tool meets a privacy
  refusal.
- Spotlight indexing is on (`env.txt`, `spotlight=`), and indexes the half
  million new files during the first hour of the runs; both tools meet it,
  the first pairs most.
- Mole runs thousands of short processes; creating a process costs more in
  a virtual machine than on a Mac.
- Mole's `run_with_timeout` uses `gtimeout` when coreutils is installed
  and a Perl helper otherwise (`env.txt`, `gtimeout=`).
- The runner image holds the Android SDK, .NET and the Azure CLI, which
  Mole's developer steps look at.

## The data

### How the table was chosen

A developer's Mac after a year, written by `tools/bench` (`bench home`)
from the table in [`tools/bench/table_test.go`](../tools/bench/table_test.go),
deterministically from the seed **20270112**: the same names, sizes,
contents and dates on every runner. It is meant to be a fair home for both
tools, not a showcase of either: the caches of the browsers, applications
and developer tools such a Mac has whether or not a tool has a rule for
them, and in particular the kinds Mole cleans and broom's first release
(0.2.0) did not select or had no rule for (the tool caches in `~/.cache`,
the `Code Cache`, `GPUCache` and Dawn folders of Electron applications,
Gradle's build cache, Cursor), as well as the kinds that release selected
and Mole leaves alone on purpose (Spotify's cache, the newest iOS
DeviceSupport). Sizes are of the
order such caches reach; they are not measured from a population of Macs,
and the totals of what each tool finds depend on them.

Every item is laid out the way the tool or application that writes it lays
it out: the number of entries at its top, the depth and fan-out of its
folders, the names, after the source in the column *Layout after* (listed
below the table). Where no source was found, the plainest layout is used
and the row says `plainest`. File sizes inside an item follow a log-normal
spread (σ = 1.3) for every kind; no source gives real distributions. No
layout was tuned toward a result: the first version of this benchmark
used two-hex-digit folders for most caches, and that choice changed one
result by a factor of two (see *Sensitivity* below), which is why every
kind now follows its source.

Applications that are sandboxed keep their caches, preferences and data in
their container, `~/Library/Containers/<identifier>/Data/Library`; the
others in `~/Library` itself
([Apple, The Mac Application Environment](https://developer.apple.com/library/archive/documentation/General/Conceptual/MOSXAppProgrammingGuide/AppRuntime/AppRuntime.html): "for apps running in a sandbox \[...\] the home directory is the app's container directory").
The projects are git repositories with their sources committed and their
build folders ignored; a Node project has npm's lockfile and the record npm
keeps in `node_modules` (`.package-lock.json`), newer than every file it
installed: what `npm install` writes, and what Mole requires before it
offers a `node_modules`
([project.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/project.sh#L826-L858)).
File contents are random bytes (a 64 MB pool from ChaCha8 with the seed, a
different stretch and header for every file), so that no two files are
equal unless the table makes a copy. Each file's modification time is set
to an age drawn from its row (days before the day of the run); folders the
data created get the time of their newest entry. The person's own files
carry the record of their last opening that Finder writes
(`com.apple.lastuseddate#PS`).

What the table cannot show: how often each kind occurs on real Macs and
how large it grows; the files' status-change times (all the day of the
run); APFS clones, compression, files synced by a cloud client; the Go
module cache's read-only permissions (written read-write here); and the
applications' own state (a running Slack holds its cache open, which both
tools treat with care).

### Where it goes, and what it must never touch

The data goes into the runner's real home folder (`/Users/runner`) and
`/Applications`, where both tools look. **`bench home` is for a
disposable machine only**: it writes half a million files into the home
folder it is given. It creates every file new and writes over none; where
the runner has a folder of the table already (Homebrew's downloads after
installing Mole, pip's cache, the Go caches the workflow's own build
fills, two caches of macOS services), it adds its files and records what
the folder held, which is left out of what a tool is said to have found; a
file of the table the machine already has under that name (Go's
`README` in its build cache) is left as it is. It refuses a project folder
that is there already (it then stops part-way, with the items before it
written); it runs git only in the project folders it created,
and sets the dates only of what it created.

The runner's home holds about 490,000 entries of its own before the data
(Xcode simulators, toolchains, the runner itself); the tools see those as
well, and what each lists of them is counted apart.

### The table

The data folder of each Electron application (Slack, VS Code, Discord,
Cursor) is written as a real one is, a Chromium profile: its `Preferences`
and `Network Persistent State`, its `Local Storage`, and VS Code's and
Cursor's `User` folder, beside the caches (the rows "profile data (not
caches)"; broom recognises a data folder by those two files), with the
`GrShaderCache` Electron keeps there and VS Code's and Cursor's downloaded
extensions (`CachedExtensionVSIXs`). These rows were added after the
numbers of broom 0.2.0 were published
([#70](https://github.com/adzpm/broom/pull/70)); they draw their random
numbers from their own paths, so every other file of the data is as it
was then, with the same name, size and date.

`bench table` prints it:

| Group | What | Where (the first) | Items | Files | Size | Age (days) | Layout after |
|---|---|---|---|---|---|---|---|
| cache | Chrome disk cache | `~/Library/Caches/Google/Chrome/Default/Cache/Cache_Data` | 1 | 24000 | 600 MB | 0–365 | chromium-simple |
| cache | Chrome code cache | `~/Library/Caches/Google/Chrome/Default/Code Cache/js` | 1 | 6000 | 120 MB | 0–365 | chromium-simple |
| cache | Chrome (second profile) disk cache | `~/Library/Caches/Google/Chrome/Profile 1/Cache/Cache_Data` | 1 | 6000 | 150 MB | 0–365 | chromium-simple |
| cache | Chrome (second profile) code cache | `~/Library/Caches/Google/Chrome/Profile 1/Code Cache/js` | 1 | 1500 | 30 MB | 0–365 | chromium-simple |
| cache | Chrome service worker cache | `~/Library/Application Support/Google/Chrome/Default/Service Worker/CacheStorage` | 1 | 4000 | 150 MB | 0–365 | chromium-cachestorage |
| cache | Firefox cache | `~/Library/Caches/Firefox/Profiles/k3x9q2va.default-release/cache2` | 1 | 10000 | 300 MB | 0–365 | firefox-cache2 |
| cache | Safari cache | `~/Library/Caches/com.apple.Safari/WebKitCache` | 1 | 3000 | 100 MB | 0–365 | webkit-cache |
| cache | Brave disk cache | `~/Library/Caches/BraveSoftware/Brave-Browser/Default/Cache/Cache_Data` | 1 | 3000 | 90 MB | 0–365 | chromium-simple |
| cache | Brave code cache | `~/Library/Caches/BraveSoftware/Brave-Browser/Default/Code Cache/js` | 1 | 750 | 18 MB | 0–365 | chromium-simple |
| cache | Edge disk cache | `~/Library/Caches/Microsoft Edge/Default/Cache/Cache_Data` | 1 | 3000 | 110 MB | 0–365 | chromium-simple |
| cache | Edge code cache | `~/Library/Caches/Microsoft Edge/Default/Code Cache/js` | 1 | 750 | 22 MB | 0–365 | chromium-simple |
| cache | Arc disk cache | `~/Library/Caches/Arc/User Data/Default/Cache/Cache_Data` | 1 | 3000 | 80 MB | 0–365 | chromium-simple |
| cache | Arc code cache | `~/Library/Caches/Arc/User Data/Default/Code Cache/js` | 1 | 750 | 16 MB | 0–365 | chromium-simple |
| cache | Vivaldi disk cache | `~/Library/Caches/Vivaldi/Default/Cache/Cache_Data` | 1 | 2000 | 60 MB | 0–365 | chromium-simple |
| cache | Vivaldi code cache | `~/Library/Caches/Vivaldi/Default/Code Cache/js` | 1 | 500 | 12 MB | 0–365 | chromium-simple |
| cache | Spotify cache | `~/Library/Caches/com.spotify.client/Data` | 1 | 1500 | 500 MB | 0–365 | spotify-path |
| appdata | Slack profile data (not caches) | `~/Library/Application Support/Slack` | 1 | 7 | 1 MB | 0–30 | chromium-profile |
| cache | Slack HTTP cache | `~/Library/Application Support/Slack/Cache/Cache_Data` | 1 | 6000 | 200 MB | 0–120 | chromium-simple |
| cache | Slack code cache | `~/Library/Application Support/Slack/Code Cache/js` | 2 | 2012 | 69 MB | 0–120 | chromium-simple |
| cache | Slack GPU and Dawn caches | `~/Library/Application Support/Slack/GPUCache` | 4 | 25 | 11 MB | 0–120 | chromium-block, electron-shader-cache |
| cache | Slack service worker cache | `~/Library/Application Support/Slack/Service Worker/CacheStorage` | 1 | 3000 | 100 MB | 0–120 | chromium-cachestorage |
| appdata | VS Code profile data (not caches) | `~/Library/Application Support/Code` | 1 | 9 | 1 MB | 0–30 | chromium-profile |
| cache | VS Code HTTP cache | `~/Library/Application Support/Code/Cache/Cache_Data` | 1 | 2000 | 80 MB | 0–120 | chromium-simple |
| cache | VS Code code cache | `~/Library/Application Support/Code/Code Cache/js` | 2 | 678 | 29 MB | 0–120 | chromium-simple |
| cache | VS Code GPU and Dawn caches | `~/Library/Application Support/Code/GPUCache` | 4 | 25 | 11 MB | 0–120 | chromium-block, electron-shader-cache |
| cache | VS Code extension downloads | `~/Library/Application Support/Code/CachedExtensionVSIXs` | 1 | 8 | 30 MB | 0–120 | vscode-vsix-cache |
| appdata | Discord profile data (not caches) | `~/Library/Application Support/discord` | 1 | 7 | 1 MB | 0–30 | chromium-profile |
| cache | Discord HTTP cache | `~/Library/Application Support/discord/Cache/Cache_Data` | 1 | 3000 | 120 MB | 0–120 | chromium-simple |
| cache | Discord code cache | `~/Library/Application Support/discord/Code Cache/js` | 2 | 1012 | 42 MB | 0–120 | chromium-simple |
| cache | Discord GPU and Dawn caches | `~/Library/Application Support/discord/GPUCache` | 4 | 25 | 11 MB | 0–120 | chromium-block, electron-shader-cache |
| appdata | Cursor profile data (not caches) | `~/Library/Application Support/Cursor` | 1 | 9 | 1 MB | 0–30 | chromium-profile |
| cache | Cursor HTTP cache | `~/Library/Application Support/Cursor/Cache/Cache_Data` | 1 | 2000 | 90 MB | 0–120 | chromium-simple |
| cache | Cursor code cache | `~/Library/Application Support/Cursor/Code Cache/js` | 2 | 678 | 32 MB | 0–120 | chromium-simple |
| cache | Cursor GPU and Dawn caches | `~/Library/Application Support/Cursor/GPUCache` | 4 | 25 | 11 MB | 0–120 | chromium-block, electron-shader-cache |
| cache | Cursor extension downloads | `~/Library/Application Support/Cursor/CachedExtensionVSIXs` | 1 | 8 | 30 MB | 0–120 | vscode-vsix-cache |
| cache | VS Code cached data | `~/Library/Application Support/Code/CachedData` | 1 | 1500 | 120 MB | 0–365 | vscode-cacheddata |
| cache | Cursor cached data | `~/Library/Application Support/Cursor/CachedData` | 1 | 900 | 70 MB | 0–365 | vscode-cacheddata |
| cache | Slack updates | `~/Library/Caches/com.tinyspeck.slackmacgap.ShipIt` | 1 | 300 | 150 MB | 0–365 | shipit |
| cache | VS Code updates | `~/Library/Caches/com.microsoft.VSCode.ShipIt` | 1 | 300 | 120 MB | 0–365 | shipit |
| cache | Cursor updates | `~/Library/Caches/com.todesktop.230313mzl4w4u92.ShipIt` | 1 | 300 | 130 MB | 0–365 | shipit |
| cache | Homebrew downloads | `~/Library/Caches/Homebrew/downloads` | 1 | 40 | 800 MB | 0–365 | homebrew |
| cache | npm cache | `~/.npm/_cacache` | 1 | 48000 | 720 MB | 0–365 | cacache |
| cache | pip cache | `~/Library/Caches/pip` | 1 | 4200 | 250 MB | 0–365 | pip-cache |
| cache | Yarn cache | `~/Library/Caches/Yarn/v6` | 1 | 12000 | 300 MB | 0–365 | yarn-cache |
| cache | pnpm store | `~/Library/pnpm/store/v10` | 1 | 15000 | 250 MB | 0–365 | pnpm-store |
| cache | Go build cache | `~/Library/Caches/go-build` | 1 | 25000 | 500 MB | 0–365 | go-build-cache |
| cache | Go module cache | `~/go/pkg/mod` | 1 | 53000 | 550 MB | 0–365 | go-module-cache |
| cache | Gradle dependency cache | `~/.gradle/caches/modules-2` | 1 | 12000 | 450 MB | 0–365 | gradle-dirs |
| cache | Gradle build cache | `~/.gradle/caches/build-cache-1` | 1 | 3000 | 300 MB | 0–365 | gradle-dirs |
| cache | Gradle transforms | `~/.gradle/caches/transforms-3` | 1 | 4000 | 120 MB | 0–365 | gradle-dirs |
| cache | Gradle version caches | `~/.gradle/caches/9.2` | 1 | 2000 | 60 MB | 0–365 | gradle-dirs |
| cache | Maven repository | `~/.m2/repository` | 1 | 6000 | 350 MB | 0–365 | maven-layout |
| cache | Cargo registry index cache | `~/.cargo/registry/index/index.crates.io-1949cf8c6b5b557f` | 1 | 900 | 40 MB | 0–365 | cargo-index |
| cache | Cargo downloaded crates | `~/.cargo/registry/cache/index.crates.io-1949cf8c6b5b557f` | 1 | 900 | 90 MB | 0–365 | cargo-home |
| cache | Cargo unpacked sources | `~/.cargo/registry/src/index.crates.io-1949cf8c6b5b557f` | 1 | 20000 | 360 MB | 0–365 | cargo-home |
| cache | CocoaPods cache | `~/Library/Caches/CocoaPods` | 1 | 3000 | 150 MB | 0–365 | cocoapods-cache |
| cache | JetBrains caches | `~/Library/Caches/JetBrains/IntelliJIdea2026.2` | 1 | 6000 | 300 MB | 0–365 | jetbrains-dirs |
| cache | Xcode DerivedData | `~/Library/Developer/Xcode/DerivedData/IosApp-bhxkzqlrgfkyafgzeuzkmuxfdkyy` | 3 | 19000 | 1100 MB | 0–365 | xcode-deriveddata |
| cache | Xcode module cache | `~/Library/Developer/Xcode/DerivedData/ModuleCache.noindex` | 1 | 1000 | 100 MB | 0–365 | xcode-deriveddata |
| cache | iOS DeviceSupport | `~/Library/Developer/Xcode/iOS DeviceSupport/iPhone16,2 18.5 (22F76)` | 4 | 2000 | 1200 MB | 30–300 | plainest |
| cache | uv cache | `~/.cache/uv` | 1 | 6000 | 400 MB | 0–365 | uv-cache |
| cache | pre-commit cache | `~/.cache/pre-commit` | 1 | 2500 | 80 MB | 0–365 | pre-commit-store |
| cache | Corepack cache | `~/.cache/node/corepack/v1` | 1 | 600 | 40 MB | 0–365 | corepack-home |
| log | application logs | `~/Library/Logs/JetBrains/IntelliJIdea2026.2` | 2 | 240 | 90 MB | 0–365 | jetbrains-dirs, plainest |
| log | crash reports | `~/Library/Logs/DiagnosticReports` | 1 | 250 | 25 MB | 0–365 | plainest |
| trash | Trash | `~/.Trash` | 1 | 120 | 200 MB | 1–60 | plainest |
| cache | other application caches | `~/Library/Caches/com.figma.Desktop` | 20 | 5000 | 400 MB | 0–365 | nsurlcache |
| project | project source | `~/Projects/shop-web` | 26 | 3120 | 78 MB | 2–730 | plainest |
| artifact | node_modules | `~/Projects/shop-web/node_modules` | 12 | 112000 | 1710 MB | 2–730 | npm-folders |
| artifact | .next | `~/Projects/shop-web/.next` | 3 | 4250 | 145 MB | 3–730 | nextjs |
| artifact | dist | `~/Projects/admin-panel/dist` | 9 | 540 | 56 MB | 2–640 | plainest |
| artifact | target | `~/Projects/ray-tracer/target` | 4 | 14000 | 3500 MB | 5–480 | cargo-build-cache |
| artifact | .venv | `~/Projects/ml-notebooks/.venv` | 4 | 15000 | 1020 MB | 40–590 | python-venv |
| artifact | __pycache__ | `~/Projects/ml-notebooks/src/__pycache__` | 4 | 160 | 4 MB | 40–590 | python-pycache |
| artifact | build (Gradle) | `~/Projects/android-app/build` | 2 | 4500 | 500 MB | 95–240 | plainest |
| artifact | .gradle | `~/Projects/android-app/.gradle` | 2 | 900 | 62 MB | 95–240 | plainest |
| artifact | Pods | `~/Projects/ios-app/Pods` | 2 | 5000 | 340 MB | 60–430 | cocoapods-pods |
| app | application | `/Applications/Lumen Notes.app` | 8 | 2400 | 1420 MB | 20–90 | plainest |
| leftover | Application Support | `~/Library/Application Support/Lumen Notes` | 8 | 1760 | 480 MB | 1–200 | plainest |
| leftover | Caches | `~/Library/Caches/com.lumensoft.LumenNotes` | 8 | 1200 | 320 MB | 1–200 | nsurlcache |
| leftover | Preferences | `~/Library/Preferences/com.lumensoft.LumenNotes.plist` | 8 | 8 | 0 MB | 1–200 | app-library, app-sandbox |
| leftover | Saved Application State | `~/Library/Saved Application State/com.lumensoft.LumenNotes.savedState` | 8 | 24 | 2 MB | 1–200 | app-library, app-sandbox |
| leftover | HTTPStorages | `~/Library/HTTPStorages/com.lumensoft.LumenNotes` | 8 | 24 | 1 MB | 1–200 | app-library, app-sandbox |
| leftover | WebKit | `~/Library/WebKit/com.lumensoft.LumenNotes` | 8 | 320 | 64 MB | 1–200 | plainest |
| leftover | Logs | `~/Library/Logs/Lumen Notes` | 8 | 240 | 48 MB | 1–200 | plainest |
| leftover | container metadata | `~/Library/Containers/de.fernweh.Maps/.com.apple.containermanagerd.metadata.plist` | 2 | 2 | 0 MB | 1–140 | app-sandbox |
| orphan | Application Support | `~/Library/Application Support/Gone Painter` | 6 | 1320 | 360 MB | 90–320 | plainest |
| orphan | Caches | `~/Library/Caches/com.gonesoft.Painter` | 6 | 900 | 240 MB | 90–320 | nsurlcache |
| orphan | Preferences | `~/Library/Preferences/com.gonesoft.Painter.plist` | 6 | 6 | 0 MB | 90–320 | app-library, app-sandbox |
| orphan | Saved Application State | `~/Library/Saved Application State/com.gonesoft.Painter.savedState` | 6 | 18 | 1 MB | 90–320 | app-library, app-sandbox |
| orphan | HTTPStorages | `~/Library/HTTPStorages/com.gonesoft.Painter` | 6 | 18 | 1 MB | 90–320 | app-library, app-sandbox |
| orphan | WebKit | `~/Library/WebKit/com.gonesoft.Painter` | 6 | 240 | 48 MB | 90–320 | plainest |
| orphan | Logs | `~/Library/Logs/Gone Painter` | 6 | 180 | 36 MB | 90–320 | plainest |
| orphan | container metadata | `~/Library/Containers/com.postboxlegacy.mail/.com.apple.containermanagerd.metadata.plist` | 2 | 2 | 0 MB | 170–320 | app-sandbox |
| user | documents | `~/Documents/Work` | 1 | 3000 | 300 MB | 1–1500 | plainest |
| user | pictures | `~/Pictures/Exports` | 1 | 400 | 800 MB | 10–900 | plainest |
| user | downloads | `~/Downloads/misc` | 1 | 300 | 200 MB | 1–700 | plainest |
| user | desktop | `~/Desktop/notes` | 1 | 80 | 50 MB | 1–200 | plainest |
| large | film, 1.2 GB, opened 500 days ago | `~/Movies/holiday-2025.mov` | 1 | 1 | 1200 MB | 500–500 | plainest |
| large | film, 700 MB, opened 30 days ago | `~/Movies/conference-talk.mp4` | 1 | 1 | 700 MB | 30–30 | plainest |
| large | screen recording, 400 MB, opened 800 days ago | `~/Movies/Screen Recording 2024-10-02.mov` | 1 | 1 | 400 MB | 800–800 | plainest |
| large | disk image, 600 MB, opened 450 days ago | `~/Downloads/ubuntu-24.04.1-live-server-arm64.iso` | 1 | 1 | 600 MB | 450–450 | plainest |
| large | archive, 40 MB, opened 420 days ago | `~/Documents/old-backup-2025.zip` | 1 | 1 | 40 MB | 420–420 | plainest |
| installer | disk image | `~/Downloads/Quarry-3.2.dmg` | 2 | 2 | 330 MB | 35–200 | plainest |
| installer | installer package | `~/Downloads/LumenNotes-2.1.pkg` | 2 | 2 | 170 MB | 300–400 | plainest |
| installer | zip archive | `~/Downloads/Tessellate-mac.zip` | 1 | 1 | 60 MB | 120–120 | plainest |
| duplicate | original | `~/Documents/Archive/core-lexer-000.jpg` | 120 | 120 | 1260 MB | 100–219 | plainest |
| duplicate | copy | `~/Downloads/core-lexer-000 (1).jpg` | 160 | 160 | 1680 MB | 20–69 | plainest |
| | **all** | | | **517530** | **31.3 GB** | | |

Layout sources (`plainest`: none found, the plainest layout):

- `chromium-simple`: Chromium's simple cache backend, an `index`, `index-dir/the-real-index` and one `<16 hex>_0` file per entry ([simple_util.cc](https://github.com/chromium/chromium/blob/d453d40ab6df/net/disk_cache/simple/simple_util.cc#L71), [simple_index_file.cc](https://github.com/chromium/chromium/blob/d453d40ab6df/net/disk_cache/simple/simple_index_file.cc#L246-L248)); a browser's cache folder is `~/Library/Caches/<its profile's path below Application Support>` ([user_data_dir.md](https://github.com/chromium/chromium/blob/d453d40ab6df/docs/user_data_dir.md#L193-L205)).
- `chromium-block`: the blockfile backend of the GPU and Dawn caches, `index`, `data_0` to `data_3`, `f_<6 hex>` ([backend_impl.cc](https://github.com/chromium/chromium/blob/d453d40ab6df/net/disk_cache/blockfile/backend_impl.cc#L60), [block_files.cc](https://github.com/chromium/chromium/blob/d453d40ab6df/net/disk_cache/blockfile/block_files.cc#L28), [f_](https://github.com/chromium/chromium/blob/d453d40ab6df/net/disk_cache/blockfile/backend_impl.cc#L777)).
- `chromium-cachestorage`: the service workers' cache, a folder per origin with `index.txt` and a cache per UUID ([cache_storage.cc](https://github.com/chromium/chromium/blob/d453d40ab6df/content/browser/cache_storage/cache_storage.cc#L65), [L311](https://github.com/chromium/chromium/blob/d453d40ab6df/content/browser/cache_storage/cache_storage.cc#L311)).
- `chromium-profile`: an Electron application's data folder is a Chromium profile, with `Preferences` and `Network Persistent State` as regular files ([chrome_constants.h](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/chrome/common/chrome_constants.h#L93-L109)), `Local Storage/leveldb`, and for VS Code and Cursor their `User` folder. Electron writes `Preferences` in the data folder ([electron_browser_context.cc](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/electron_browser_context.cc#L456)). `Network Persistent State` goes where the network service keeps its data: Electron gives it `<data folder>/Network`, with the data folder itself as the place of the data before a migration, and asks for the migration on macOS only when Chromium's `TriggerNetworkDataMigration` is on ([network_context_service.cc](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/net/network_context_service.cc#L89-L93), [L27-L36](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/net/network_context_service.cc#L27-L36)). Without the migration the data stays in the data folder ([network_sandbox_grant_result_helper.cc](https://github.com/chromium/chromium/blob/c939902b6dafdbe4085a31c5703569f2efd56588/content/browser/network_sandbox_grant_result_helper.cc#L72-L75)). The feature is off on macOS up to Chromium 160 ([content_features.cc](https://github.com/chromium/chromium/blob/c939902b6dafdbe4085a31c5703569f2efd56588/content/public/common/content_features.cc#L1338-L1346) in 160.0.8195.45, the Chromium of Electron 46, the newest major, in beta), and on from Chromium 161 ([7aa44c3](https://github.com/chromium/chromium/commit/7aa44c332ed78288202b359620bdec50da3ea3fb), 2 December 2026; [content_features.cc](https://github.com/chromium/chromium/blob/0fa6d857316cddedd8ef2037a348a7be9e2a0105/content/public/common/content_features.cc#L1316-L1322) in 162.0.8224.0, the Chromium of Electron's main branch). So every released Electron keeps the file at the root of the data folder on macOS, and the data has it there; an Electron built on Chromium 161 or later will move it to `Network/`, mark the move with `Network/NetworkDataMigrated` and delete the file at the root ([network_sandbox.cc](https://github.com/chromium/chromium/blob/0fa6d857316cddedd8ef2037a348a7be9e2a0105/content/browser/network_sandbox.cc#L370-L393)). That the four applications run a released Electron is observation, not source. No application of the table is given a `Partitions` folder, where Electron keeps the profiles of its other sessions ([electron_browser_context.cc, L408](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/electron_browser_context.cc#L408)); that none of the four uses one is observation too, and leaving partitions out can only lower broom's count: broom looks into them, Mole's Slack rule and its general pass do not.
- `electron-shader-cache`: `GrShaderCache`, which Electron, like Chrome, keeps in the data folder only, not in each profile ([electron_browser_client.cc](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/electron_browser_client.cc#L1368-L1382)); inside: the blockfile layout above.
- `vscode-vsix-cache`: VS Code's downloaded extensions, `CachedExtensionVSIXs/<publisher.name>-<version>` ([environmentService.ts](https://github.com/microsoft/vscode/blob/53e22f8aa5946d286eab3a97b26de88053d9d44e/src/vs/platform/environment/common/environmentService.ts#L126-L134), [extensionDownloader.ts](https://github.com/microsoft/vscode/blob/53e22f8aa5946d286eab3a97b26de88053d9d44e/src/vs/platform/extensionManagement/node/extensionDownloader.ts#L296-L297)).
- `firefox-cache2`: `entries/<SHA-1>`, `doomed/` and `index` ([CacheFileIOManager.h](https://github.com/mozilla/gecko-dev/blob/5836a062726f/netwerk/cache2/CacheFileIOManager.h#L41-L42), [CacheIndex.cpp](https://github.com/mozilla/gecko-dev/blob/5836a062726f/netwerk/cache2/CacheIndex.cpp#L33)).
- `webkit-cache`: Safari's network cache, `Version <n>/Blobs` and `Version <n>/Records/<partition>/Resource` ([NetworkCacheStorage.cpp](https://github.com/WebKit/WebKit/blob/497fa9a6c751/Source/WebKit/NetworkProcess/cache/NetworkCacheStorage.cpp#L55-L57), [L579](https://github.com/WebKit/WebKit/blob/497fa9a6c751/Source/WebKit/NetworkProcess/cache/NetworkCacheStorage.cpp#L579-L583)).
- `nsurlcache`: Foundation's URL cache in `~/Library/Caches/<identifier>`, `Cache.db` with `-shm` and `-wal`, and `fsCachedData/<UUID>` ([Apple Developer Forums](https://developer.apple.com/forums/thread/74020), [IIJ, mac_apt plugin](https://www.iij.ad.jp/en/dev/iir/pdf/iir_vol55_focus1_EN.pdf)).
- `shipit`: Squirrel.Mac's update cache, `ShipItState.plist` and `update.<random>/` with the downloaded application ([SQRLUpdater.m](https://github.com/Squirrel/Squirrel.Mac/blob/4ad097499fab/Squirrel/SQRLUpdater.m#L52), [SQRLDirectoryManager.m](https://github.com/Squirrel/Squirrel.Mac/blob/4ad097499fab/Squirrel/SQRLDirectoryManager.m#L106)).
- `vscode-cacheddata`: one folder per build commit ([codeCacheCleaner.ts](https://github.com/microsoft/vscode/blob/c8a9e84ff2ee/src/vs/code/electron-utility/sharedProcess/contrib/codeCacheCleaner.ts#L48)); the files inside: plainest.
- `spotify-path`: the path, `~/Library/Caches/com.spotify.client/Data` ([Spotify Community](https://community.spotify.com/t5/Desktop-Mac/Desktop-version-on-MacOs-Data-Cache/td-p/5634556)); inside: plainest (256 folders by two hex digits).
- `homebrew`: `<SHA-256>--<name>--<version>.<tag>.bottle.tar.gz`, as Homebrew names the files it downloads there itself on the runner (listed in each manifest's `before`).
- `cacache`: npm's cache, `content-v2/sha512/<2>/<2>/<rest>` and `index-v5/<2>/<2>/<rest>` ([hash-to-segments.js](https://github.com/npm/cacache/blob/247ca3c5ff43/lib/util/hash-to-segments.js#L6), [path.js](https://github.com/npm/cacache/blob/247ca3c5ff43/lib/content/path.js#L28), [entry-index.js](https://github.com/npm/cacache/blob/247ca3c5ff43/lib/entry-index.js#L283)).
- `pip-cache`: `http-v2/<5 one-character folders>/<hash>` with `.body`, and `wheels/<2>/<2>/<2>/<rest>/` ([network/cache.py](https://github.com/pypa/pip/blob/4a5856756699/src/pip/_internal/network/cache.py#L67-L73), [cache.py](https://github.com/pypa/pip/blob/4a5856756699/src/pip/_internal/cache.py#L73)).
- `yarn-cache`: Yarn 1's `npm-<name>-<version>-<hash>-integrity/node_modules/<name>/` with `.yarn-metadata.json` and `.yarn-tarball.tgz` ([config.js](https://github.com/yarnpkg/yarn/blob/c2dda503f375/src/config.js#L525-L540), [constants.js](https://github.com/yarnpkg/yarn/blob/c2dda503f375/src/constants.js#L89-L90)).
- `pnpm-store`: pnpm 10's store, `files/` and `index/` ([pnpm 10.0.0 release notes](https://github.com/pnpm/pnpm/releases/tag/v10.0.0)); the names inside: content hashes by two hex digits, after the same notes.
- `go-build-cache`: `<2 hex>/<64 hex>-a` and `-d` ([cache.go](https://github.com/golang/go/blob/203c30e5a71d/src/cmd/go/internal/cache/cache.go#L149)).
- `go-module-cache`: `<module>@<version>/` and `cache/download/<module>/@v/` ([Go Modules Reference, module cache](https://go.dev/ref/mod#module-cache)).
- `gradle-dirs`: `caches/modules-2`, `build-cache-1`, `transforms-3` and the version-specific folders ([Gradle, Gradle-managed directories](https://docs.gradle.org/current/userguide/directory_layout.html)); inside `modules-2`, `files-2.1/<group>/<module>/<version>/<SHA-1>/<file>`.
- `maven-layout`: `<group path>/<artifact>/<version>/<artifact>-<version>.jar` and `.pom` with their checksums ([Maven, repository layout](https://maven.apache.org/repositories/layout.html)).
- `cargo-home`, `cargo-index`: `registry/cache` holds the `.crate` archives, `registry/src` the unpacked crates, `registry/index` the index ([Cargo Home](https://doc.rust-lang.org/cargo/guide/cargo-home.html), [Registry Index](https://doc.rust-lang.org/cargo/reference/registry-index.html)); the bytes split about one to four between archives and sources, as compressed sources against unpacked ones.
- `cocoapods-cache`: `Pods/Release/<pod>/<version>-<hash>/`, `Pods/Specs/Release/` and `Pods/VERSION` ([cache.rb](https://github.com/CocoaPods/CocoaPods/blob/a4c819bb1be6/lib/cocoapods/downloader/cache.rb#L51-L52)).
- `jetbrains-dirs`: the system directory `~/Library/Caches/JetBrains/<product><version>` and the logs in `~/Library/Logs/JetBrains/<product><version>` ([JetBrains, directories used by the IDE](https://www.jetbrains.com/help/idea/directories-used-by-the-ide-to-store-settings-caches-plugins-and-logs.html)); inside: plainest.
- `xcode-deriveddata`: `Build/Intermediates.noindex` and `Build/Products` ([Apple, build settings reference](https://developer.apple.com/documentation/xcode/build-settings-reference), OBJROOT and SYMROOT), the index store and logs as Xcode writes them; the module cache in `ModuleCache.noindex`; inside: plainest.
- `uv-cache`: `CACHEDIR.TAG`, `.gitignore` and versioned buckets (`archive-v0`, `wheels-v8`, `simple-v28`) in `~/.cache/uv` ([uv-cache/src/lib.rs](https://github.com/astral-sh/uv/blob/3f339bd8176a/crates/uv-cache/src/lib.rs#L1379-L1383), [uv, cache directory](https://docs.astral.sh/uv/concepts/cache/)).
- `pre-commit-store`: `README`, `db.db`, `.lock` and a `repo<random>` clone per hook repository ([store.py](https://github.com/pre-commit/pre-commit/blob/60fc0f46df50/pre_commit/store.py#L64-L162)).
- `corepack-home`: `$HOME/.cache/node/corepack` ([Corepack README](https://github.com/nodejs/corepack/blob/8dd7b42c5627/README.md#L349-L351)); inside: plainest.
- `app-library`, `app-sandbox`: where an application keeps its data: `~/Library`, or for a sandboxed one its container ([Apple](https://developer.apple.com/library/archive/documentation/General/Conceptual/MOSXAppProgrammingGuide/AppRuntime/AppRuntime.html)); `HTTPStorages` and `Saved Application State` hold the files their names give; inside the rest: plainest.
- `npm-folders`: `node_modules` with a folder per package, scoped packages, nested `node_modules`, `.bin` ([npm, folders](https://docs.npmjs.com/cli/v11/configuring-npm/folders)).
- `nextjs`: `.next` with its build output and `.next/cache` ([Next.js, build caching](https://nextjs.org/docs/app/guides/ci-build-caching)).
- `cargo-build-cache`: `target/debug/deps`, `build`, `.fingerprint`, `incremental` ([Cargo, build cache](https://doc.rust-lang.org/cargo/reference/build-cache.html)).
- `python-venv`, `python-pycache`: `bin/`, `pyvenv.cfg`, `lib/python3.x/site-packages` ([venv](https://docs.python.org/3/library/venv.html)); `__pycache__/<module>.cpython-3xx.pyc` ([modules](https://docs.python.org/3/tutorial/modules.html)).
- `cocoapods-pods`: `Pods/` with `Manifest.lock`, `Pods.xcodeproj` and a folder per pod ([CocoaPods, using CocoaPods](https://guides.cocoapods.org/using/using-cocoapods.html)).

### Sensitivity: what the layout of a cache does to the junk timing

In the first version of this benchmark, the caches of twenty applications
in `~/Library/Caches` and VS Code's `CachedData` were folders of 150 to 260
entries named by two hex digits, a layout of the generator, not of the
applications. Mole handles each top-level entry of a cache it knows by
name as an item ("Figma cache · 162 items", "VS Code cache · 257 items"),
at 60 to 80 ms an item on these runners, and twelve of its rules (Figma,
Notion, Obsidian, Teams, Postman, Opera, WhatsApp, Telegram, Edge, Zoom,
Help, VS Code) took about half of its junk dry run; broom's time does not
depend on how a cache is laid out. A probe by the independent reviewer of
this benchmark, on the same runner image, with the same files and bytes but
those caches laid out as their applications lay them out (an NSURLCache
folder; two build folders in `CachedData`), four rounds per runner:

| Run, runner | Layout | broom (median) | Mole (median) | Mole / broom (95% interval) |
|---|---|---|---|---|
| [50403207401](https://github.com/adzpm/broom/actions/runs/50403207401), 1 | the first version's | 9.75 s | 166.9 s | 17.1 (12.5–20.3) |
| 50403207401, 2 | the first version's | 9.20 s | 181.4 s | 19.7 (11.0–23.7) |
| [50403922319](https://github.com/adzpm/broom/actions/runs/50403922319), 3 | the applications' | 7.24 s | 76.8 s | 10.6 (8.1–13.6) |
| 50403922319, 4 | the applications' | 10.7 s | 85.7 s | 8.0 (7.2–10.4) |

What Mole found did not change (7.27 GB against 7.34). So when a cache
Mole knows by name has hundreds of top-level entries, Mole's time grows
with them and broom's does not. The first version's published junk ratio
was 16.4 to 20.4; with every kind of the data laid out as its source says,
it was 6.95 to 7.81 with broom 0.2.0 and is 5.94 to 9.01 with 0.2.1
(below), in different runs, on other runners and on data that differ by
the Electron profiles, so that neither a slowdown nor a speed-up can be
read from the two. The same holds for any folder Mole handles entry by
entry: while the data was reworked, a layout that put each file of
Chrome's service worker cache in a folder of its own made Mole's junk run
take several times longer, until it was corrected to the cache's real
layout.

## How it runs

Everything is in [`scripts/bench.sh`](../scripts/bench.sh), started by the
workflow [`bench.yml`](../.github/workflows/bench.yml) by hand only. One
command measures given releases, on the default branch of this repository
or of a fork (add `-R <owner>/<repo>`):

```sh
gh workflow run bench.yml -f broom_version=0.2.1 -f mole_version=1.77.0
```

`any` for either takes whatever the tap or Homebrew gives that day; each
runner records what it installed. On each runner:

1. `brew update`, `brew install mole hyperfine` and `brew install --cask
   adzpm/tap/broom`, as a user installs them (a user's `brew install`
   updates Homebrew first; a runner image holds the formulae of the day it
   was built). The script stops if the releases installed are not the ones
   named.
2. `bench home` writes the data (above); the script writes broom's
   configuration and Mole's `purge_paths` (above).
3. Each command once, its output kept (what each finds), and Mole once
   more with `--debug` for the time of each of its steps.
4. The timings. Each round runs every command of a pair once under
   [hyperfine](https://github.com/sharkdp/hyperfine) (`hyperfine -N -i
   --runs 1`, no shell in between, a non-zero exit kept), the order
   reversed in every other round, so that neither tool always runs after
   the other. Rounds per runner: 10 cold and 20 warm for project folders
   and disk usage (and 20 walk); 5 cold and 10 warm for junk, and 4 with
   Mole's administrator rights. The first runs showed junk runs of minutes
   for Mole and a ratio far from 1 with a spread of a few percent; the
   other pairs are closer and get more rounds.
5. The freshness check, memory (2 runs of each command), start-up (15 of
   each, alternating).

It refuses to run anywhere but on a GitHub-hosted macOS runner (the guard
of `scripts/e2e.sh`), and every path it writes or removes is one of its
own: the files of the data, its work folder, broom's configuration file
and Mole's `purge_paths` (both absent on a runner, and refused if there),
the file of the freshness check, and Mole's cache folder, emptied before a
cold run. Workflow inputs: `broom_version`, `mole_version`, the numbers
of rounds, `quick` (two rounds of everything, to check the script; not
results), `main_build` (also time broom built from the commit, labelled
`broom-main`), `mole_script` (also measure a release of Mole installed
by its own install script, labelled, for when Homebrew lags behind) and
`pairs` (time only the pairs named, `diskusage` for instance, with their
memory; what each finds and the start-up are measured only in a run of
every pair).

### How the numbers are summed up

For each command, mode and runner: the median of the wall-clock times, the
interquartile range (25th to 75th percentile), the minimum and maximum, and
the median CPU time and peak memory. A run that ended with an error is
kept and counted (`exit≠0`): Mole's `purge` exits 1 when, after its whole
scan, it skipped a folder it found in use; its time is that of the same
work. Which process held the folder is not recorded; Spotlight's indexer,
which runs on these runners, is a guess. For each pair, the ratio of Mole's
median to broom's with a 95% bootstrap interval (10,000 resamples of both
samples, fixed seed). The verdict on a runner: broom is faster if the whole
interval lies above 1, Mole if below 1, and **no measurable difference** if
it holds 1. A conclusion is drawn only when every runner gives the same
verdict. With 5 runs (junk, cold) the interval is coarse: it decides a
verdict at a ratio far from 1, and is not quoted as precision. `bench
summary` writes every table here from the raw results, including the
ranges over the runners that the text quotes and the start-up ratios.

### By hand, on a disposable machine

These are the commands the script runs, for a GitHub-hosted runner or any
machine you will throw away. They write into the home folder of whoever
runs them; never run `bench home` on a Mac someone uses.

```sh
brew update && brew install mole hyperfine && brew install --cask adzpm/tap/broom
go test -c -o bench ./tools/bench
./bench home --home "$HOME" --apps /Applications --manifest manifest.json

mkdir -p ~/Library/Application\ Support/broom ~/.config/mole
printf '{"artifacts": {"folders": ["~/Projects"]}}\n' >~/Library/Application\ Support/broom/config.json
printf '%s\n' "$HOME/Projects" >~/.config/mole/purge_paths
mkdir -p /tmp/nosudo && printf '#!/bin/sh\nexit 1\n' >/tmp/nosudo/sudo && chmod +x /tmp/nosudo/sudo

# junk
hyperfine -N -i --runs 1 'broom scan --json'
hyperfine -N -i --runs 1 "env PATH=/tmp/nosudo:$PATH mo clean --dry-run"
# project folders
hyperfine -N -i --runs 1 'broom scan --module artifacts --json'
hyperfine -N -i --runs 1 "env PATH=/tmp/nosudo:$PATH mo purge --dry-run"
# disk usage
hyperfine -N -i --runs 1 "broom scan --module diskusage --json --path $HOME"
hyperfine -N -i --runs 1 "env PATH=/tmp/nosudo:$PATH mo analyze --json $HOME"
# cold: before each run; walk (Mole's first look): the last command alone
sync && sudo purge && rm -rf ~/.cache/mole
```

## Results

Measured on 2026-12-19 with **broom 0.2.1** (its tap) and **Mole 1.77.0**
(Homebrew's formula, a bottle), hyperfine 2.0.0, on three `macos-26`
runners of run [50525453974](https://github.com/adzpm/broom/actions/runs/50525453974):
macOS 26.7.3 (25G342), image 20261215.0569.1 on runners 1 and 2 and
20261207.0551.1 on runner 3, no `gtimeout`, Spotlight indexing on. A run
took 1 h 31 min to 1 h 51 min on each runner. Where this page describes
broom's defaults, it describes 0.2.1's.

### Time

Each cell: broom's median (interquartile range) / Mole's median
(interquartile range); then **Mole's median over broom's** and its 95%
interval. Above 1, broom is faster.

| Work | Mode | Runner 1 | Runner 2 | Runner 3 | Verdict |
|---|---|---|---|---|---|
| Junk | cold | 8.44 s (8.19–8.68) / 66.2 s (66.0–66.9); **7.84** (4.43–8.38) | 14.2 s (13.1–15.2) / 100.0 s (99.7–100.7); **7.03** (6.13–9.72) | 17.0 s (14.4–18.4) / 101.1 s (100.6–103.2); **5.94** (4.55–11.92) | broom faster on every runner |
| Junk | warm | 11.1 s (9.93–12.0) / 99.5 s (93.0–103.3); **9.01** (7.78–10.23) | 13.3 s (11.8–14.8) / 89.5 s (87.4–96.7); **6.72** (5.76–8.15) | 9.22 s (7.17–11.2) / 72.6 s (57.2–92.1); **7.88** (5.24–12.38) | broom faster on every runner |
| Project folders | cold | 5.48 s (5.05–6.51) / 45.1 s (43.3–46.3); **8.23** (6.72–9.10) | 4.73 s (4.58–5.15) / 36.1 s (35.6–38.4); **7.64** (6.82–8.40) | 3.05 s (2.48–3.38) / 23.5 s (23.0–23.7); **7.70** (6.15–9.88) | broom faster on every runner |
| Project folders | warm | 3.76 s (3.50–4.16) / 38.3 s (34.7–42.7); **10.19** (9.07–11.65) | 3.71 s (3.11–4.26) / 46.4 s (34.5–49.1); **12.53** (8.76–14.75) | 3.58 s (2.83–4.32) / 36.3 s (28.0–46.3); **10.13** (7.70–13.26) | broom faster on every runner |
| Disk usage | cold | 14.2 s (12.7–15.9) / 15.7 s (15.1–16.7); **1.11** (0.93–1.29) | 15.0 s (14.3–16.2) / 18.4 s (16.6–20.2); **1.23** (1.04–1.40) | 16.9 s (15.5–17.8) / 18.2 s (17.6–18.5); **1.08** (0.93–1.22) | runners disagree: broom faster on one, no measurable difference on two; **no conclusion** |
| Disk usage | first look (walk) | 13.0 s (11.5–13.9) / 16.2 s (14.8–17.2); **1.24** (1.11–1.37) | 10.2 s (9.10–12.0) / 11.9 s (11.1–14.9); **1.16** (1.00–1.47) | 12.2 s (11.3–14.5) / 15.1 s (13.3–17.2); **1.24** (1.02–1.39) | runners disagree: broom faster on two, no measurable difference on one; **no conclusion** |
| Disk usage | repeat look (warm) | 10.8 s (9.68–11.8) / 4.93 s (3.93–5.55); **0.46** (0.37–0.52) | 13.1 s (12.4–14.4) / 5.74 s (5.42–6.95); **0.44** (0.40–0.53) | 11.1 s (9.71–12.5) / 4.09 s (3.46–5.76); **0.37** (0.31–0.48) | Mole faster on every runner |

n per runner: junk 5 cold and 10 warm runs of each tool, project folders 10
and 20, disk usage 10, 20 and 20. Mole's `purge` exited 1 in 2, 3 and 0 of
the warm runs (a `node_modules` skipped as in use), kept in the figures.
With 5 runs the intervals of the junk cold row are coarse; the verdict
holds, the bounds are not precision.

Over the runners: junk 5.94 to 9.01 times less time for broom; project
folders 7.64 to 12.53; disk usage, Mole's median over broom's 1.08 to 1.23
cold and 1.16 to 1.24 on a first look (broom's median the lower on every
runner, measurably on one runner cold and on two on a first look: no
conclusion), 0.37 to 0.46 on a repeat look (Mole faster).

Since 0.2.0: broom's disk-usage walk lists a folder's entries with their
attributes in batches ([#71](https://github.com/adzpm/broom/pull/71); [how
the walk reads a folder](DISK-USAGE.md#how-the-walk-reads-a-folder)). Run
[50513351001](https://github.com/adzpm/broom/actions/runs/50513351001)
timed 0.2.0 and this walk together, interleaved on its own three runners
(not those of the run above), on the data without the Electron profiles:
the walk took 58.5 to 80.6% of 0.2.0's time in every mode, and 0.2.0 was
slower than Mole on every runner cold and on a first look. The published
run of 0.2.0
([50469311758](https://github.com/adzpm/broom/actions/runs/50469311758),
other runners, the same data as 50513351001) gave Mole faster cold (0.74
to 0.75), no conclusion on a first look (0.69 to 0.84) and 0.24 to 0.28 on
a repeat look.

Beside the pairs:

- broom at its default for project folders, searching the whole home
  folder instead of `~/Projects`: 5.14 s, 5.51 s and 5.79 s (warm
  medians), 6.27 to 8.43 times less than Mole's search of `~/Projects`
  (the ratio of the medians; `bench summary` gives no interval for it).
- Mole's junk dry run with administrator rights (`mole-sudo`, not a pair):
  107.9 s, 115.1 s and 72.5 s; broom in the same rounds 14.4 s, 14.7 s
  and 7.20 s. It adds 38.6 to 38.9 GB outside the data, 38.05 GB of it the
  simulators' shared cache in `/Library/Developer/CoreSimulator/Caches`,
  which broom does not touch.
- **Where Mole's junk time goes.** Its `--debug` run (not a timed run; the
  step times sum to 85.9, 100.5 and 70.1 s): the steps broom has no
  counterpart for in its junk scan (leftovers of removed applications, the
  large-file and project hints, launch agent and container checks) take
  7.0 to 13.2 s, 10.0 to 13.1%. The largest steps are its developer tools
  (30 to 37 s) and the user's caches and logs (17 to 23 s).
- **Where broom's disk-usage time goes.** Its own walk (`scanned_ms` in its
  JSON) is a median of 96 to 97% of its wall-clock time (50 runs per
  runner); the rest is starting and writing JSON, while the questions to
  macOS about the volume run beside the walk. broom and Mole both read a
  folder's entries with their attributes in batches with
  `getattrlistbulk`
  ([read_dir_darwin.go](https://github.com/tw93/Mole/blob/V1.77.0/cmd/analyze/read_dir_darwin.go#L224-L270));
  on a repeat look Mole reads its cache instead.

### Freshness of the repeat look

On every runner, `~/Documents` measured 1,599,998,483 bytes by Mole and
1,606,275,072 by broom before; after a file of 1 GiB (1,073,741,824 bytes)
was written into an existing folder two levels below `~/Documents/Work`,
Mole's `analyze --json` gave 1,599,998,483 again, and broom
2,680,016,896. That is the cache rule described above: the folders between
the home folder and the new file did not change, so their cached sizes were
used. Every earlier run of this benchmark gave the same, among them a
check with Mole 1.77.0 installed by its own script (three runners, run
[50313213853](https://github.com/adzpm/broom/actions/runs/50313213853)).

### Cost of the tool

| | broom | Mole |
|---|---|---|
| Installed (Homebrew; `du -sk`) | 42.9 MB (40.9 MiB), 3 files | 14.8 MB (14.1 MiB), 67 files |
| Downloaded | 15.5 MB | 5.3 MB |
| Start-up to the first full screen (median of 15, per runner) | 237, 305, 245 ms | 172, 246, 179 ms |
| Peak memory, junk scan (largest process / all processes) | 57 to 58 MB / 58 to 59 MB | 101 to 104 MB / 190 to 194 MB |
| Peak memory, project folders | 48 to 49 MB / 58 to 66 MB | 12 MB / 84 to 92 MB |
| Peak memory, disk usage of the home (1.16 to 1.19 million entries) | 169 to 173 MB / 169 to 173 MB | 30 to 33 MB / 31 to 34 MB |

Start-up: no measurable difference on any runner, though Mole's median was
the lower on all three (Mole's median over broom's 0.73, 0.81 and 0.73;
the intervals 0.56–1.03, 0.69–1.00 and 0.58–1.05 all reach 1). Memory: 2
runs each; Mole's sum over its processes counts shared pages once per
process, so its largest process is the figure to compare. broom's
disk-usage view keeps every folder and file it measured, with its name,
size, identity and dates, so that the screen can be browsed: 5.2 to 5.7
times Mole's memory here (about 108 bytes an entry live on the data, and
59 to 61% of 0.2.0's peak when run 50513351001 measured both on its own
runners: [how the walk reads a
folder](DISK-USAGE.md#how-the-walk-reads-a-folder)). In the junk scan it
is the other way round: broom used 55 to 56% of Mole's largest process.

### What each finds

Of the data, measured by `bench cover` (GB of allocated space; runners 1
and 3 alike, runner 2 at most 0.01 GB lower in a cell). broom's "selected"
is what `broom clean` takes without being told more; Mole's is what its dry
run says it would remove, the tool-run rows included. The first three rows
are what the two junk commands (`broom scan`, `mo clean --dry-run`) take;
the others are other commands.

| Data | Size | broom selects | broom lists, not selected | Mole would remove |
|---|---|---|---|---|
| Caches, logs, Trash (63 kinds, 104 folders) | 13.73 | 8.95 | 4.07 | 9.54 |
| The applications' own caches and logs, installed and removed (`~/Library/Caches/<identifier>`, `~/Library/Logs/<name>`, and the caches in sandboxed applications' containers), in the junk scans | 0.65 | 0.46 | 0.00 | 0.06 |
| `.next/cache` and `__pycache__` inside projects, in `mo clean` | — | — | — | 0.10 |
| **All the two junk commands would take of the data** | | **9.42** | | **9.70** |
| Project build folders (42 in 26 projects) | 7.67 | — (selects none; lists 7.67) | 7.67 | 6.26 (not the 3 projects changed this week) |
| Applications and what they left (8) | 2.35 | — (per application; lists 2.35) | 2.35 | 1.98 (`mo uninstall --dry-run <name>`, each) |
| What removed applications left (6) | 0.69 | — | 0.31 (`--module uninstall`) | 0.03 (`mo clean`) |
| Large and old files (5) | 2.94 | — | 2.94 (`--module large`) | 2.90 (largest files of `mo analyze`) |
| Installers in Downloads (5) | 0.56 | — | 0.42 (as large files) | 0.50 (`mo installer`) |
| Copies of files (160 copies of 120) | 1.68 of copies | — | 1.68 (`--module dupes`) | — |

Of the caches, logs and Trash, like with like, broom's defaults take 8.95
GB and Mole's dry run 9.54 GB, not the same things; broom lists 4.07 GB
more that it does not select. Two of Mole's figures depend on what is
installed on the runner, in opposite directions: uv's cache (0.41) is
counted because uv is not installed there, and pnpm's store (0.28) is not
counted for the same reason (both below). Over everything the junk
commands would take, applications' own caches included, it is 9.42
against 9.70. Neither tool takes anything of the Electron applications'
profile data. Kind by kind, where they differ:

- **Mole would remove, broom does not list**: Chrome's service worker cache
  (0.16). Mole has a rule for it
  ([caches.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/caches.sh#L139-L160)),
  in which it reads each origin's `index.txt` to protect the caches of web
  editors it knows; the generator writes random bytes there, so it
  protected none here, and on a real Mac it would keep some: the 0.16 is
  an upper bound. broom has no rule for a browser's service worker cache.
- **Both take**: the caches the four Electron applications keep in
  `~/Library/Application Support` (0.99 GB in all, with each tool: HTTP
  caches, code caches, GPU, Dawn and shader caches, and VS Code's and
  Cursor's `CachedData` and `CachedExtensionVSIXs`), broom by its rule
  `electron-caches` ([Rules](RULES.md#caches-in-application-support)),
  Mole by rules by name ([Slack,
  Discord](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/app_caches.sh#L1171-L1179),
  [VS
  Code](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/app_caches.sh#L626-L632),
  [Cursor](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/app_caches.sh#L667-L679))
  and a pass over every folder of `Application Support`
  ([user.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L2950-L2967),
  [candidates](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L3025-L3039)),
  which skips Cursor, a name on Mole's list of protected data
  ([app_protection_data.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh#L279-L281),
  [user.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L3009-L3016)),
  so that Cursor's `GrShaderCache` (2 MB) is broom's alone. Both take the
  two older iOS DeviceSupport versions (0.60) and keep the two newest.
- **Mole would remove, broom lists without selecting**: the Go module
  cache (0.67, which Mole empties with `go clean -modcache`), uv's,
  pre-commit's and Corepack's caches in `~/.cache` (0.51; broom lists the
  entries of `~/.cache` for you to check), Yarn's cache (0.33), the Trash
  (0.20; broom empties it only when you pick it), Cargo's downloaded crate
  archives (0.09; without one Cargo downloads the crate again,
  [Rules](RULES.md#what-is-listed-and-not-selected)), and among the "other
  application caches" Notion's and Obsidian's (0.04; broom lists their
  folders, `notion.id` and `md.obsidian`, without selecting them, as its
  note says, because they are not named after an application) and of the
  caches of macOS services, which broom never selects, Help's (0.01). uv's
  0.41 is there because uv is not installed on the runner: Mole then
  removes the whole cache by its own rule, once no uv process runs
  ([dev.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/dev.sh#L247-L265));
  with uv installed, as it is wherever a uv cache grows, Mole runs `uv
  cache prune`, which removes only what nothing uses.
- **broom selects, Mole leaves by its own choice**: the rest of Gradle's
  caches (0.50: the build cache, the transforms, the version caches; Mole's
  default whitelist keeps `~/.gradle/caches`,
  [base.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/base.sh#L222-L244));
  the sources Cargo unpacked (0.40; Mole cleans only the downloaded
  archives, and explains why,
  [dev.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/dev.sh#L1784-L1792);
  broom does the opposite, as Cargo unpacks the sources again from the
  archives without a download); JetBrains' indexes (0.19; Mole's default
  whitelist, same lines); the caches of JetBrains Toolbox and VLC (0.06;
  Mole's list of protected applications,
  [app_protection_data.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh));
  and the updates VS Code and Cursor downloaded (0.25; Mole lists
  Slack's). For these two the reason is Mole's protection of whole
  identifiers, not a rule about updates: its sweep of `~/Library/Caches`
  ([user.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L424-L475))
  hands each folder to `safe_clean_guarded`, which runs the same
  implementation as `safe_clean`, `_safe_clean_impl`
  ([clean.sh](https://github.com/tw93/Mole/blob/V1.77.0/bin/clean.sh#L1641-L1646)); that skips what
  `should_protect_path` protects ([L1048-L1051](https://github.com/tw93/Mole/blob/V1.77.0/bin/clean.sh#L1048-L1051));
  that checks the folder's name with `should_protect_data`
  ([app_protection.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection.sh#L848-L855)),
  which protects `com.microsoft.*`
  ([L236](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection.sh#L236))
  and, by Mole's list of protected data, Cursor's `com.todesktop.*`
  ([app_protection_data.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh#L279-L281)).
  Traced in Mole's code: the run's output does not name what Mole
  skipped.
- **broom selects, Mole keeps without administrator rights**: the caches
  the applications of the data keep in `~/Library/Caches/<identifier>` and
  their logs (0.46 of the second row; Mole takes 0.06), and Signal's cache
  (0.01, among the "other application caches"). They are Foundation
  URL caches, a `Cache.db` database with its files, as a real application
  writes them. Mole removes such a cache only when it can tell that no
  process has its database open, and for that it needs an `lsof` that sees
  every process; without administrator rights it asks `sudo -n lsof`, the
  refusing `sudo` makes the answer unknown, and it keeps the cache
  ("SQLite under user cache dir not conclusively idle, keep",
  [file_ops.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/file_ops.sh#L716-L790),
  [L1105](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/file_ops.sh#L1105)).
  With administrator rights Mole takes them (0.36 of the installed
  applications' and 0.27 of the removed ones'), the caches in sandboxed
  applications' containers included (0.16), which broom's junk scan does
  not look into. This is Mole on a Mac where `sudo` has not been used
  recently.
- **broom lists without selecting, Mole leaves**: Spotify's cache (0.50;
  both keep it because it can hold offline music, Mole by
  [app_caches.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/app_caches.sh#L2091-L2094));
  Gradle's dependency cache (0.48; the next build would download every
  dependency again); Maven's repository (0.36; Mole excludes it on purpose,
  [base.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/base.sh#L222-L244));
  Safari's cache (0.11; Mole has a rule, and kept it because a Safari
  process was running on the runner: "Live user cache owner running,
  keep"); the caches of 1Password, Docker and Raycast (0.06; broom holds
  back password managers, VPN and proxy clients, container and VM tools
  and launchers out of caution, [Rules](RULES.md#held-back-out-of-caution),
  Mole by its list of protected applications); and the caches of macOS
  services other than Help (0.11).
- **Neither**: Slack's service worker cache (0.11), Cargo's index cache
  (0.04) and pnpm's store (0.28; pnpm is not installed on the runner, and
  Mole then leaves the store "for manual review"; with pnpm installed it
  would run `pnpm store prune`, counted here at the whole store; broom's
  pnpm rule is the metadata cache in `~/Library/Caches/pnpm`, and it has no
  rule for the store, pnpm's default place on macOS).
- **Project folders**: broom lists every one and selects none; Mole's dry
  run without a terminal lists the folders of projects not changed in the
  last 7 days, and its screen shows the three recent ones too, unselected.
- **Applications**: Mole keeps by default the personal data it finds by an
  application's name (`Application Support/<name>`, 0.36 here; `mo
  uninstall --with-data` takes it).
- **Removed applications**: broom's uninstall module found five of the six
  and left Postbox Legacy (`com.postboxlegacy.mail`) on purpose: it does
  not offer leftovers whose identifier shares a telling word with an
  installed application (here Sparrowhawk Mail), and it never treats a
  folder named after an application's display name as a leftover of a
  removed one, only folders named after a bundle identifier
  ([Uninstalling](UNINSTALL.md) describes both, under "leftovers of
  removed applications"). Mole's `clean` found their logs and saved state.
- Outside the data, on the runner's own folders: broom listed 124 entries
  (1.05 to 1.06 GB, 14 of them selected, 0.06 to 0.07 GB; the log of the
  runner's agent, `~/Library/Logs/hca.log`, is listed and not selected,
  as a running process holds it open), Mole 111 (0.49 GB); with
  administrator rights Mole 117 to 219 (38.6 to 38.9 GB).

### broom's own choices a reader will ask about

The data shows defaults of broom that matter as much as its speed. It
selects what Mole keeps, most of it on purpose (see above): the build
cache, transforms and version caches of Gradle, the sources Cargo
unpacked, JetBrains' indexes, the updates VS Code and Cursor downloaded,
the caches of JetBrains Toolbox and VLC. It leaves for you to check what
Mole removes: the tool caches in `~/.cache`, the Go module cache, Yarn's
cache, Cargo's crate archives. It has no rule for pnpm's store or Chrome's
service worker cache, and its junk scan does not look into sandboxed
applications' containers.

Since 0.2.0, broom no longer selects Spotify's cache, the two newest
DeviceSupport versions, Gradle's dependency cache, Cargo's crate archives,
or the caches of password managers, VPN and proxy clients, container and VM
tools and launchers, in `~/Library/Caches` and in their data folders in
`Application Support`; it marks what a process holds open as in use, asking
`lsof` on every scan ([#68](https://github.com/adzpm/broom/pull/68),
[#73](https://github.com/adzpm/broom/pull/73)); and it lists and selects
the caches of Electron applications
([#67](https://github.com/adzpm/broom/pull/67),
[#72](https://github.com/adzpm/broom/pull/72)). On the earlier data, 0.2.0
selected 9.69 GB of the caches, logs and Trash (run
[50469311758](https://github.com/adzpm/broom/actions/runs/50469311758)).

### What this says

- **broom 0.2.1's junk scan took 5.94 to 9.01 times less time than Mole's
  dry run**, on every runner, cold and warm (the intervals from 4.43 to
  12.38), on a synthetic home on a 3-core CI virtual machine, with the
  caches laid out as their applications lay them out. With the first
  version's layout (hundreds of folders at the top of twenty caches) the
  ratio was 16.4 to 20.4; see *Sensitivity*. Of the data's caches, logs
  and Trash, broom's defaults take 8.95 GB and Mole's dry run 9.54 GB, not
  the same things, and broom lists 4.07 GB more that it does not select;
  with the applications' own caches, which Mole keeps without
  administrator rights, 9.42 against 9.70. Mole's figure includes uv's
  cache, which it empties whole only because uv is not installed on the
  runner. broom's largest process used 55 to 56% of Mole's.
- **broom found project folders 7.64 to 12.53 times faster**, both
  searching the same `~/Projects`, on every runner, cold and warm.
- **Mole measured the disk faster on a repeat look**, 0.37 to 0.46 of
  broom's time on every runner, answering from its cache, which did not see
  a file added below unchanged folders. On a first look and from a cold
  cache broom's median was the lower on every runner (Mole's over broom's
  1.08 to 1.24), measurably on two runners of three on a first look and on
  one cold: no conclusion, and no runner had Mole faster. broom's
  disk-usage view took 5.2 to 5.7 times Mole's memory (largest process).
- **No measurable difference** in start-up; Mole's median was the lower on
  every runner.
- No real Mac was measured.

## Raw data

The numbers above come from run
[50525453974](https://github.com/adzpm/broom/actions/runs/50525453974) of
`bench.yml` (its artifacts `bench-runner-1` to `-3` and `bench-summary`),
started by hand on `main` at 01c08b35, the commit of broom 0.2.1's tag,
with the script and workflow of that commit and its default rounds. Each
runner's artifact holds everything: `env.txt` (versions, image, install
times, `gtimeout`, Spotlight), `manifest.json` (every item of the data,
its size, its files, and what a folder held before),
`mole-purge_paths.txt` (before and after the runs), `findings/` (each
command's output once, Mole's `--debug` step times, the roots of its
tool-run cleanups), `coverage.json`, `timings/` (one hyperfine export per
run), `outputs/` (what every timed run printed), `memory.tsv`,
`startup.tsv`, `sizes.tsv`, `freshness.tsv` and the first screens. The
tables here are `bench summary` over the three runner folders. Artifacts
are kept 90 days, until 2027-03-19; the summary numbers are copied above.

Earlier runs, not used for the numbers above, and why:

- [50469311758](https://github.com/adzpm/broom/actions/runs/50469311758),
  the numbers of broom 0.2.0 published before these, on the data without
  the Electron profiles; the figures of 0.2.0 quoted above come from it.
- [50312077160](https://github.com/adzpm/broom/actions/runs/50312077160),
  the first full run: Homebrew's formulae on the runner images were of
  different days, and two runners installed Mole 1.76.0, one 1.77.0. With
  1.76.0 the disk-usage first look showed no measurable difference on both
  runners, and in cold mode one of them had broom faster (1.14, 1.03–1.28),
  where 1.77.0 was faster than broom. Those two runners were also on the
  older image (20261207), so release and image were confounded; in the next
  runs a runner on that image with Mole 1.77.0 had Mole faster too (0.79),
  which puts the difference on the release. Since then the script updates
  Homebrew first and stops unless it gets the release named. Junk, project
  folders and the repeat look gave the same verdicts as the other runs.
  The changes between the two releases
  ([V1.76.0...V1.77.0](https://github.com/tw93/Mole/compare/V1.76.0...V1.77.0))
  touch `clean`, `purge`, `uninstall` and `analyze`.
- [50364149283](https://github.com/adzpm/broom/actions/runs/50364149283)
  and
  [50349055150](https://github.com/adzpm/broom/actions/runs/50349055150),
  the first published numbers (four runners), on the first version of the
  data: most caches laid out as folders named by two hex digits, no
  `~/.cache` tool caches, no Electron `Code Cache` or GPU folders, Gradle
  and Cargo each one item. Their junk ratio, 16.4 to 20.4, was mostly that
  layout (see *Sensitivity*). With broom 0.2.0 they had broom faster at
  project folders on every runner, and Mole faster at disk usage on every
  runner: cold (0.66 to 0.75), on a first look (0.71 to 0.79) and on a
  repeat look (0.23 to 0.25). An independent review found the layout, a
  count of what Mole finds that left out its tool-run cleanups (the Go
  module cache), and other errors; this version answers it.
- [50313213853](https://github.com/adzpm/broom/actions/runs/50313213853):
  Mole 1.77.0 installed by its own install script (`mole_script`), beside
  Homebrew's, on three runners and the first data: junk warm 15.8 to 19.0,
  project folders warm 6.9 to 10.1, disk usage first look 0.70 to 0.81 and
  repeat look 0.24 to 0.25, the same verdicts as Homebrew's 1.77.0 on that
  data; and the freshness check, with the same result.
- [50403207401](https://github.com/adzpm/broom/actions/runs/50403207401) and
  [50403922319](https://github.com/adzpm/broom/actions/runs/50403922319): the
  reviewer's probe of the layouts (see *Sensitivity*).
- [50410760476](https://github.com/adzpm/broom/actions/runs/50410760476) and
  [50411322619](https://github.com/adzpm/broom/actions/runs/50411322619):
  `quick` runs that checked the reworked script (two rounds; not results).
  The second, with a check of the generated tree, showed layouts that still
  put one folder per file (the service workers' caches, uv's archives, the
  sources of Go modules and Cargo crates), which made Mole's junk run
  several times longer; they were fixed before the run above.

To run it again on a fork: Actions > bench > Run workflow on its default
branch, or

```sh
gh workflow run bench.yml -R <owner>/<repo> -f broom_version=0.2.1 -f mole_version=1.77.0
```

with `any` for a release that is whatever the tap or Homebrew gives that
day. The run above took 1 h 31 min to 1 h 51 min on each of three macOS
runners at once, then a summary job; the published run of 0.2.0 took
1 h 53 min to 2 h 1 min.
