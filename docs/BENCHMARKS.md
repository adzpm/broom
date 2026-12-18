# broom next to Mole: benchmarks

How long broom and [Mole](https://github.com/tw93/Mole) take for the same
work, what each finds on the same data, and what each costs to run, on
GitHub-hosted macOS runners. The method comes first and was written down
before the numbers; the script and the workflow that produce them are in
this repository, and anyone can run them on a fork.

The results are at the end, with the run they come from. A number here is
never without the command line that produced it.

## What is compared

Only commands that do the same work, on the same tree, in the same job.

| Work | broom | Mole | Same work? |
|---|---|---|---|
| Junk: what can be cleaned from caches, logs and the Trash | `broom scan --json` | `mo clean --dry-run` | Both list what their junk cleanup would take, with a size for each entry, and change nothing. The scopes differ, and the comparison says how: Mole's dry run also looks for what removed applications left (broom does that in its uninstall module), checks for large files and project folders to hint at, and asks developer tools such as `npm` and `brew` about their caches; broom's scan also lists browser history, cookies and sessions (never selected for you). Mole's `--debug` prints the time of each of its steps, so the share of the steps broom has no counterpart for is shown next to the total. |
| Project build folders (`node_modules`, `target`, `.venv`...) | `broom scan --module artifacts --json`, searching `~/Projects` | `mo purge --dry-run` | Both find and size the dependency and build folders of projects. Mole searches a fixed list of folders (`~/Projects`, `~/dev`, `~/Code` and others; on the runner only `~/Projects` exists); broom searches the whole home folder unless told otherwise. broom is told `~/Projects` in its configuration, so both walk the same tree; broom at its default (the whole home) is timed as well, as `broom-home`. Without a terminal, Mole's dry run lists only the folders not changed in the last 7 days; it measures all of them first. |
| Disk usage of the home folder | `broom scan --module diskusage --json --path ~` | `mo analyze --json ~` | Both measure every file below the home folder and give the size of each folder in it. broom also asks macOS for the volume's free and purgeable space and its snapshots. Mole keeps the measurement of each folder in a cache (`~/.cache/mole`) for 7 days and reuses it while the folder's own modification time is unchanged; broom keeps none. Both are timed on a **first look**, Mole's cache emptied before every run (mode `walk`: what each takes to measure), and on a **repeat look**, with the cache Mole's previous run left (mode `warm`), where broom walks again. |

Each pair is timed **cold** and **warm**:

- **cold**: before every run the file system cache is emptied (`sync; sudo purge`)
  and, for Mole, its own cache folder `~/.cache/mole` is removed: the first
  look at the tree.
- **warm**: each command runs once untimed, then every run follows the one
  before it with nothing emptied: the tree is in memory, and Mole's cache
  holds what its previous run left.
- **walk** (disk usage only), the *first look*: the file system cache stays
  warm, Mole's cache is removed before each of its runs. For disk usage,
  `warm` is the *repeat look*.

Mole has administrator rights for part of its junk cleanup: system caches,
logs and more, in `clean_deep_system` and the other steps of its *System*
section, run only when `sudo` already works without a password. On a
user's Mac that is only after `sudo -v`; on the runner `sudo` never asks.
So Mole is run **without** administrator rights for the comparison (a
`sudo` that refuses stands first on its `PATH`; Mole asks `sudo -n -v` by
name), and once more **with** them, as `mole-sudo`, reported beside it and
not compared with broom: broom never asks for administrator rights, and
what Mole does with them (system caches) is work broom leaves alone.

### What each finds

Timings say nothing about what was found. After the data is written, each
command is run once more and what it lists is kept: broom's `--json`,
Mole's `~/.config/mole/clean-list.txt` (the file its dry run writes, one
path and size a line), the lines of `mo purge --dry-run`, the output of
`mo uninstall --dry-run <name>` for each application of the data, the
large files of `mo analyze --json`, and `mo installer --dry-run`. Then one
walk of our own (`bench cover`) measures, for every item of the data, the
space of its files that lie in or below a path a tool listed: allocated
blocks, a file with several names once, the same rule for both tools. A
tool that lists a folder above an item covers all of it, one that lists
part of it covers that part. What a tool lists outside the data (the
runner's own caches) is counted apart. Each tool's own size figures are
kept beside ours; they differ in rounding and units (Mole prints decimal
units with one or two decimals; broom counts allocated blocks).

### The cost of the tool itself

- **Size on disk**: what `brew install` put down and what it downloaded.
- **Start-up**: from starting the program in a terminal of 100x40
  (`tools/e2etty`, the repository's pseudo-terminal driver) to its first
  full screen: broom's home screen down to its last row (`09  Undo`),
  Mole's menu down to its last entry (`Status  Monitor system health`).
  Polled; the resolution is the time a poll takes, a few milliseconds.
- **Memory**: the peak of the sum of the resident memory of every process
  the command runs (sampled every 50 ms from its process group; Mole is a
  shell script that runs many programs) and the peak of the largest single
  process (`/usr/bin/time -l`).
- **CPU time and memory of every timed run**: user and system time of the
  command and all it ran, and its peak resident memory, as hyperfine 2
  records them for each run, next to every timing.

### Freshness, the other half of a repeat look

Mole keeps what `mo analyze` measured of each folder in `~/.cache/mole`
and uses it again for 7 days, as long as that folder's own modification
time and identity are unchanged
([loadCacheFromDisk](https://github.com/tw93/Mole/blob/V1.77.0/cmd/analyze/cache.go#L765-L790),
[7 days](https://github.com/tw93/Mole/blob/V1.77.0/cmd/analyze/constants.go#L18));
a folder's modification time changes when an entry is added, removed or
renamed in it, not below it. On its screen, `r` measures the folder shown
again with its cache dropped for it and everything below
([update.go](https://github.com/tw93/Mole/blob/V1.77.0/cmd/analyze/update.go#L912-L947)).
broom keeps nothing between runs and walks again every time. So next to
the timing of a repeat look stands what it returns: after the warm
disk-usage rounds the script writes a file of 1 GiB into an existing folder
two levels below `~/Documents/Work` and records what each tool says
`~/Documents` holds, before and after. By hand:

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
  Mole finds the leftovers of the applications it is given
  (`mo uninstall --dry-run <name>`), and those of removed applications
  inside `mo clean`. No pair does the same work, so only what each finds
  is compared, per application of the data.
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
machine of the same image, thrown away after the job; its exact image
version and macOS build are in each runner's `env.txt`. They are shared
hosts and their timings vary from run to run: every measurement is
repeated, the two tools take turns, and the whole benchmark runs on three
separate runners at once. The runner's shell has Full Disk Access, so
neither tool meets a privacy refusal.

## The data

A developer's Mac after a year, written by `tools/bench`
(`bench home`) from a table in
[`tools/bench/table_test.go`](../tools/bench/table_test.go),
deterministically from the seed **20270112**: the same names, sizes,
contents and dates on every runner. It goes into the runner's real home
folder (`/Users/runner`) and `/Applications`, where both tools look. Every
file is created new and none is written over; where the runner has a
folder of the table already (Homebrew's downloads after installing Mole,
pip's cache, the crash reports), its files are recorded and left out of
what a tool is said to have found of the data. File contents are
random bytes (a 64 MB pool from ChaCha8 with the seed, a different stretch
and header for every file), so that no two files are equal unless the
table makes a copy. Each file's modification time is set to an age drawn
from its row (days before the day of the run); folders get the time of
their newest entry. The person's own files also carry the record of their
last opening that Finder writes (`com.apple.lastuseddate#PS`), at the same
date. The projects are git repositories with their sources committed and
their build folders ignored, as projects are; a Node project has npm's
lockfile and the record npm keeps in `node_modules` (`.package-lock.json`),
newer than every file it installed. Mole leaves a `node_modules` alone
without both
([source](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/project.sh#L826-L858));
a first run without them showed it, and they are what `npm install`
writes. Files written with their content (manifests, lockfiles) are the
newest of their item.

What a synthetic home cannot have: the files' status-change times are all
the day of the run (only the kernel sets them), and nothing is an APFS
clone, compressed, or synced by a cloud client.

The runner's home holds about 490,000 entries of its own before the data
(Xcode simulators, toolchains, the runner itself); the tools see those as
well, and what each lists of them is counted apart.

`bench table` prints this table:

| Group | What | Where (the first) | Items | Files | Size | Age (days) |
|---|---|---|---|---|---|---|
| cache | Chrome disk cache | `~/Library/Caches/Google/Chrome/Default/Cache/Cache_Data` | 1 | 24000 | 600 MB | 0–365 |
| cache | Chrome code cache | `~/Library/Caches/Google/Chrome/Default/Code Cache/js` | 1 | 6000 | 120 MB | 0–365 |
| cache | Chrome disk cache (second profile) | `~/Library/Caches/Google/Chrome/Profile 1/Cache/Cache_Data` | 1 | 6000 | 150 MB | 0–365 |
| cache | Chrome service worker cache | `~/Library/Application Support/Google/Chrome/Default/Service Worker/CacheStorage` | 1 | 4000 | 150 MB | 0–365 |
| cache | Firefox cache | `~/Library/Caches/Firefox/Profiles/k3x9q2va.default-release/cache2` | 1 | 10000 | 300 MB | 0–365 |
| cache | Safari cache | `~/Library/Caches/com.apple.Safari/WebKitCache/Version 17/Blobs` | 1 | 3000 | 100 MB | 0–365 |
| cache | Spotify cache | `~/Library/Caches/com.spotify.client/Data` | 1 | 1500 | 500 MB | 0–365 |
| cache | Slack cache | `~/Library/Application Support/Slack/Cache/Cache_Data` | 1 | 6000 | 200 MB | 0–365 |
| cache | Slack service worker cache | `~/Library/Application Support/Slack/Service Worker/CacheStorage` | 1 | 2000 | 100 MB | 0–365 |
| cache | Slack updates | `~/Library/Caches/com.tinyspeck.slackmacgap.ShipIt` | 1 | 3 | 150 MB | 0–365 |
| cache | VS Code cache | `~/Library/Application Support/Code/Cache/Cache_Data` | 1 | 2000 | 80 MB | 0–365 |
| cache | VS Code cached data | `~/Library/Application Support/Code/CachedData` | 1 | 1500 | 120 MB | 0–365 |
| cache | VS Code updates | `~/Library/Caches/com.microsoft.VSCode.ShipIt` | 1 | 3 | 120 MB | 0–365 |
| cache | Discord cache | `~/Library/Application Support/discord/Cache/Cache_Data` | 1 | 3000 | 120 MB | 0–365 |
| cache | Homebrew downloads | `~/Library/Caches/Homebrew/downloads` | 1 | 20 | 800 MB | 0–365 |
| cache | npm cache | `~/.npm/_cacache` | 1 | 48000 | 720 MB | 0–365 |
| cache | pip cache | `~/Library/Caches/pip` | 1 | 4200 | 250 MB | 0–365 |
| cache | Yarn cache | `~/Library/Caches/Yarn/v6` | 1 | 12000 | 300 MB | 0–365 |
| cache | pnpm store | `~/Library/pnpm/store/v10/files` | 1 | 15000 | 250 MB | 0–365 |
| cache | Go build cache | `~/Library/Caches/go-build` | 1 | 25000 | 500 MB | 0–365 |
| cache | Go module cache | `~/go/pkg/mod` | 1 | 53000 | 550 MB | 0–365 |
| cache | Gradle caches | `~/.gradle/caches` | 1 | 17000 | 600 MB | 0–365 |
| cache | Maven repository | `~/.m2/repository` | 1 | 6000 | 350 MB | 0–365 |
| cache | Cargo registry | `~/.cargo/registry` | 1 | 21500 | 400 MB | 0–365 |
| cache | CocoaPods cache | `~/Library/Caches/CocoaPods/Pods` | 1 | 3000 | 150 MB | 0–365 |
| cache | JetBrains caches | `~/Library/Caches/JetBrains/IntelliJIdea2026.2` | 1 | 6000 | 300 MB | 0–365 |
| cache | Xcode DerivedData | `~/Library/Developer/Xcode/DerivedData` | 1 | 20000 | 1200 MB | 0–365 |
| cache | iOS DeviceSupport | `~/Library/Developer/Xcode/iOS DeviceSupport` | 1 | 2000 | 1200 MB | 0–365 |
| log | application logs | `~/Library/Logs/Bench Apps` | 1 | 900 | 90 MB | 0–365 |
| log | crash reports | `~/Library/Logs/DiagnosticReports` | 1 | 250 | 25 MB | 0–365 |
| trash | Trash | `~/.Trash/bench` | 1 | 120 | 200 MB | 1–60 |
| cache | other application caches | `~/Library/Caches/com.figma.Desktop` | 24 | 6000 | 470 MB | 0–365 |
| project | project source | `~/Projects/shop-web` | 26 | 3120 | 78 MB | 2–730 |
| artifact | node_modules | `~/Projects/shop-web/node_modules` | 12 | 112000 | 1710 MB | 2–730 |
| artifact | .next | `~/Projects/shop-web/.next` | 3 | 4250 | 145 MB | 3–730 |
| artifact | dist | `~/Projects/admin-panel/dist` | 9 | 540 | 56 MB | 2–640 |
| artifact | target | `~/Projects/ray-tracer/target` | 4 | 14000 | 3500 MB | 5–480 |
| artifact | .venv | `~/Projects/ml-notebooks/.venv` | 4 | 15000 | 1020 MB | 40–590 |
| artifact | __pycache__ | `~/Projects/ml-notebooks/src/__pycache__` | 4 | 160 | 4 MB | 40–590 |
| artifact | build (Gradle) | `~/Projects/android-app/build` | 2 | 4500 | 500 MB | 95–240 |
| artifact | .gradle | `~/Projects/android-app/.gradle` | 2 | 900 | 62 MB | 95–240 |
| artifact | Pods | `~/Projects/ios-app/Pods` | 2 | 5000 | 340 MB | 60–430 |
| app | application | `/Applications/Lumen Notes.app` | 8 | 2400 | 1420 MB | 20–90 |
| leftover | Application Support | `~/Library/Application Support/Lumen Notes` | 8 | 1760 | 480 MB | 1–200 |
| leftover | Caches | `~/Library/Caches/com.lumensoft.LumenNotes` | 8 | 1200 | 320 MB | 1–200 |
| leftover | Preferences | `~/Library/Preferences/com.lumensoft.LumenNotes.plist` | 8 | 8 | 0 MB | 1–200 |
| leftover | Saved Application State | `~/Library/Saved Application State/com.lumensoft.LumenNotes.savedState` | 8 | 24 | 2 MB | 1–200 |
| leftover | HTTPStorages | `~/Library/HTTPStorages/com.lumensoft.LumenNotes` | 8 | 16 | 1 MB | 1–200 |
| leftover | WebKit | `~/Library/WebKit/com.lumensoft.LumenNotes` | 8 | 320 | 64 MB | 1–200 |
| leftover | Logs | `~/Library/Logs/Lumen Notes` | 8 | 240 | 48 MB | 1–200 |
| leftover | Containers | `~/Library/Containers/de.fernweh.Maps` | 2 | 520 | 140 MB | 1–140 |
| orphan | Application Support | `~/Library/Application Support/Gone Painter` | 6 | 1320 | 360 MB | 90–320 |
| orphan | Caches | `~/Library/Caches/com.gonesoft.Painter` | 6 | 900 | 240 MB | 90–320 |
| orphan | Preferences | `~/Library/Preferences/com.gonesoft.Painter.plist` | 6 | 6 | 0 MB | 90–320 |
| orphan | Saved Application State | `~/Library/Saved Application State/com.gonesoft.Painter.savedState` | 6 | 18 | 1 MB | 90–320 |
| orphan | HTTPStorages | `~/Library/HTTPStorages/com.gonesoft.Painter` | 6 | 12 | 1 MB | 90–320 |
| orphan | WebKit | `~/Library/WebKit/com.gonesoft.Painter` | 6 | 240 | 48 MB | 90–320 |
| orphan | Logs | `~/Library/Logs/Gone Painter` | 6 | 180 | 36 MB | 90–320 |
| orphan | Containers | `~/Library/Containers/com.postboxlegacy.mail` | 2 | 520 | 140 MB | 170–320 |
| user | documents | `~/Documents/Work` | 1 | 3000 | 300 MB | 1–1500 |
| user | pictures | `~/Pictures/Exports` | 1 | 400 | 800 MB | 10–900 |
| user | downloads | `~/Downloads/misc` | 1 | 300 | 200 MB | 1–700 |
| user | desktop | `~/Desktop/notes` | 1 | 80 | 50 MB | 1–200 |
| large | film, 1.2 GB, opened 500 days ago | `~/Movies/holiday-2025.mov` | 1 | 1 | 1200 MB | 500–500 |
| large | film, 700 MB, opened 30 days ago | `~/Movies/conference-talk.mp4` | 1 | 1 | 700 MB | 30–30 |
| large | screen recording, 400 MB, opened 800 days ago | `~/Movies/Screen Recording 2024-10-02.mov` | 1 | 1 | 400 MB | 800–800 |
| large | disk image, 600 MB, opened 450 days ago | `~/Downloads/ubuntu-24.04.1-live-server-arm64.iso` | 1 | 1 | 600 MB | 450–450 |
| large | archive, 40 MB, opened 420 days ago | `~/Documents/old-backup-2025.zip` | 1 | 1 | 40 MB | 420–420 |
| installer | disk image | `~/Downloads/Quarry-3.2.dmg` | 2 | 2 | 330 MB | 35–200 |
| installer | installer package | `~/Downloads/LumenNotes-2.1.pkg` | 2 | 2 | 170 MB | 300–400 |
| installer | zip archive | `~/Downloads/Tessellate-mac.zip` | 1 | 1 | 60 MB | 120–120 |
| duplicate | original | `~/Documents/Archive/core-lexer-000.jpg` | 120 | 120 | 1260 MB | 100–219 |
| duplicate | copy | `~/Downloads/core-lexer-000 (1).jpg` | 160 | 160 | 1680 MB | 20–69 |
| | **all** | | | **482220** | **29.7 GB** | |

## How it runs

Everything is in [`scripts/bench.sh`](../scripts/bench.sh), started by the
workflow [`bench.yml`](../.github/workflows/bench.yml) by hand only. On
each runner:

1. `brew install mole hyperfine` and `brew install --cask adzpm/tap/broom`,
   as a user installs them; the script stops if the tap gives another
   broom than the release being measured.
2. `bench home` writes the data (above).
3. Each command once, its output kept (what each finds), and Mole once
   more with `--debug` for the time of each of its steps.
4. The timings. Each round runs every command of a pair once under
   [hyperfine](https://github.com/sharkdp/hyperfine) (`hyperfine -N --runs 1`,
   no shell in between), the order reversed in every other round, so that
   neither tool always runs after the other. Rounds per runner: 10 cold and
   20 warm for project folders and disk usage (and 20 walk); 5 cold and 10
   warm for junk, and 4 with Mole's administrator rights. The numbers come
   from a first run of two rounds on two runners: Mole's junk dry run took
   four to six minutes a run on this data, and the two tools differed by
   about twenty times with a spread of a few percent, so ten rounds settle
   it; the other pairs are closer and get more. With `main_build`, broom
   built from the commit (`broom-main`) is timed in the warm rounds too,
   labelled as such (on the day of the published run, `main` was the
   release).
5. The freshness check, memory (2 runs of each command), start-up (15 of
   each, alternating).

It refuses to run anywhere but on a GitHub-hosted macOS runner (the guard
of `scripts/e2e.sh`), and every path it writes or removes is one of its
own: the files of the data, its work folder, broom's configuration file
(absent on a runner), the file of the freshness check, and Mole's cache
folder, emptied before a cold run.

### How the numbers are summed up

For each command, mode and runner: the median of the wall-clock times, the
interquartile range (25th to 75th percentile), the minimum and maximum, and
the median CPU time. For each pair, the ratio of Mole's median to broom's
with a 95% bootstrap interval (10,000 resamples of both samples, fixed
seed). The verdict on a runner: broom is faster if the whole interval lies
above 1, Mole if below 1, and **no measurable difference** if it holds 1. A
conclusion is drawn only when all three runners give the same verdict.
`bench summary` writes the tables from the raw results of every runner.

### By hand

On a runner, or a Mac you are willing to change (the data goes into your
home folder; the script will not run there, but the commands will):

```sh
brew install mole hyperfine
brew install --cask adzpm/tap/broom
go test -c -o bench ./tools/bench
./bench home --home "$HOME" --apps /Applications --manifest manifest.json

# junk
hyperfine -N --runs 1 'broom scan --json'
hyperfine -N --runs 1 'mo clean --dry-run'        # with sudo refused: see above
# project folders (broom told ~/Projects: "artifacts": {"folders": ["~/Projects"]}
# in ~/Library/Application Support/broom/config.json)
hyperfine -N --runs 1 'broom scan --module artifacts --json'
hyperfine -N --runs 1 'mo purge --dry-run'
# disk usage
hyperfine -N --runs 1 "broom scan --module diskusage --json --path $HOME"
hyperfine -N --runs 1 "mo analyze --json $HOME"
# cold: before each run
sync && sudo purge && rm -rf ~/.cache/mole
```

## Results

RESULTS

## Raw data

RAWDATA
