# broom next to Mole: benchmarks

How long broom and [Mole](https://github.com/tw93/Mole) take for the same
work, what each finds on the same data, and what each costs to run, on
GitHub-hosted macOS runners. The method comes first and was written down
before the numbers; the script and the workflow that produce them are in
this repository, and anyone can run them on a fork.

The results are at the end, with the runs they come from. A number here
is never without the command line that produced it. In short: broom's
junk scan took 17 to 20 times less time than Mole's dry run, and its
search for project folders 8 to 12 times less; Mole measured the disk
about 1.3 times faster on a first look and about 4 times faster on a
repeat look from its cache, which did not see a file added below
unchanged folders, and with an eighth of broom's memory; start-up showed
no measurable difference.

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
  Polled every 20 ms; the resolution is a few tens of milliseconds.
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
machine, thrown away after the job; the image version behind the label can
differ between runners of one run (it did, see the results), and each
runner's `env.txt` records it with the macOS build. They are shared
hosts and their timings vary from run to run: every measurement is
repeated, the two tools take turns, and the whole benchmark runs on
several separate runners (three are started at once; the results below
come from four). The runner's shell has Full Disk Access, so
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

1. `brew update`, `brew install mole hyperfine` and `brew install --cask
   adzpm/tap/broom`, as a user installs them (a user's `brew install`
   updates Homebrew first; a runner image holds the formulae of the day it
   was built). The script stops if Homebrew gives another Mole, or the tap
   another broom, than the releases being measured (workflow inputs
   `mole_version`, and `BENCH_BROOM_VERSION`); each runner records what it
   installed in its `env.txt`.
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
the median CPU time and peak memory. A run that ended with an error is
kept and counted (`exit≠0`): Mole's `purge` exits 1 when, after its whole
scan, it skipped a folder it found in use (Spotlight indexing the new
data is the likely holder); its time is that of the same work. For each pair, the ratio of Mole's median to broom's
with a 95% bootstrap interval (10,000 resamples of both samples, fixed
seed). The verdict on a runner: broom is faster if the whole interval lies
above 1, Mole if below 1, and **no measurable difference** if it holds 1. A
conclusion is drawn only when every runner gives the same verdict.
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

Measured on 2026-12-18 with **broom 0.2.0** (from its tap) and **Mole 1.77.0**
(Homebrew's formula 1.77.0, a bottle), hyperfine 2.0.0, on four `macos-26`
runners: macOS 26.7.3 (25G342), images 20261215.0569.1 (runners 1–3) and
20261207.0551.1 (runner 4). One run of the whole benchmark took 3 h 5 min
to 3 h 15 min on each runner.

### Time

Each cell: broom's median (interquartile range) / Mole's median
(interquartile range); then **Mole's median over broom's** and its 95%
interval. Above 1, broom is faster.

| Work | Mode | Runner 1 | Runner 2 | Runner 3 | Runner 4 |
|---|---|---|---|---|---|
| Junk | cold | 13.4 s (12.1–15.4) / 227 s (223–228); **17.0** (14.1–20.4) | 13.1 s (12.8–13.6) / 245 s (241–250); **18.7** (14.6–19.9) | 13.5 s (12.9–14.7) / 222 s (215–236); **16.4** (14.3–22.2) | 8.1 s (7.5–8.8) / 143 s (140–147); **17.5** (13.3–20.1) |
| Junk | warm | 11.7 s (10.7–12.2) / 238 s (233–245); **20.4** (19.2–23.2) | 5.3 s (5.1–6.1) / 103 s (102–112); **19.4** (16.1–24.2) | 13.3 s (12.3–14.0) / 226 s (216–234); **17.0** (14.9–19.3) | 6.7 s (6.4–6.9) / 132 s (130–132); **19.7** (18.9–20.8) |
| Project folders | cold | 6.5 s (5.9–7.2) / 55.5 s (53.4–57.5); **8.6** (7.5–9.7) | 3.5 s (3.1–3.9) / 27.1 s (25.0–27.7); **7.8** (6.6–8.8) | 5.4 s (5.2–6.2) / 50.4 s (46.5–52.5); **9.3** (7.4–10.4) | 3.3 s (2.9–3.9) / 33.5 s (32.9–34.9); **10.2** (8.4–12.1) |
| Project folders | warm | 5.0 s (4.8–5.6) / 52.7 s (51.6–54.9); **10.5** (9.8–11.0) | 3.8 s (2.9–4.7) / 41.2 s (38.1–43.8); **10.9** (9.4–13.9) | 3.3 s (2.9–4.2) / 37.5 s (35.0–40.6); **11.4** (9.4–13.1) | 2.8 s (2.2–3.0) / 32.7 s (31.7–34.0); **11.8** (10.8–14.4) |
| Disk usage | cold | 23.3 s (21.6–27.4) / 17.1 s (14.6–19.0); **0.74** (0.54–0.88) | 24.3 s (22.1–25.1) / 16.0 s (14.9–16.9); **0.66** (0.59–0.77) | 21.9 s (20.5–22.5) / 15.4 s (13.9–17.3); **0.70** (0.62–0.85) | 14.3 s (13.8–15.2) / 10.7 s (10.0–11.4); **0.75** (0.66–0.86) |
| Disk usage | first look (walk) | 21.9 s (20.5–23.7) / 16.7 s (14.4–17.5); **0.76** (0.65–0.83) | 21.2 s (18.9–23.7) / 15.1 s (13.7–15.9); **0.71** (0.63–0.80) | 19.7 s (17.9–22.5) / 14.6 s (14.0–14.9); **0.74** (0.65–0.79) | 12.0 s (11.9–12.4) / 9.5 s (9.3–10.2); **0.79** (0.76–0.83) |
| Disk usage | repeat look (warm) | 22.3 s (21.1–25.0) / 5.3 s (4.9–6.1); **0.24** (0.21–0.27) | 21.2 s (20.4–22.9) / 5.3 s (4.8–5.6); **0.25** (0.23–0.27) | 18.7 s (16.7–19.9) / 4.3 s (3.7–5.1); **0.23** (0.21–0.27) | 12.2 s (11.9–12.7) / 2.9 s (2.7–3.1); **0.24** (0.22–0.26) |

n: junk 5 cold and 10 warm runs of each tool, project folders 10 and 20,
disk usage 10, 20 and 20, per runner. Every runner gives the same verdict
in every row: **broom faster** for junk and project folders, **Mole
faster** for disk usage. Mole's `purge` exited 1 in 2, 0, 2 and 1 of the
cold runs and 0, 6, 2 and 2 of the warm runs (a folder skipped as in use;
see above), kept in the figures.

Beside the pairs:

- broom at its default for project folders, searching the whole home
  folder instead of `~/Projects`: 6.2 s, 5.4 s, 4.0 s and 4.2 s (warm
  medians), still 8 to 9 times less than Mole's search of `~/Projects`.
- Mole's junk dry run with administrator rights (`mole-sudo`, not a pair):
  283 s, 140 s, 281 s and 204 s; broom in the same rounds 12.8 s, 5.2 s,
  9.5 s and 6.7 s. It adds 38.6 GB outside the data, almost all of it
  Xcode's simulator caches in `/Library`, which broom does not touch.
- **Where Mole's junk time goes.** Its `--debug` step timings: of 138 to
  220 s, the steps broom has no counterpart for in its junk scan (leftovers
  of removed applications, the large-file and project hints, launch agent
  and container checks) take 9.5 to 14 s, 6 to 7%. The rest is caches,
  developer tools and applications, the same kind of work as broom's.
- **Where broom's disk-usage time goes.** Its own walk (`scanned_ms` in its
  JSON) is 90% of the wall-clock time; the rest is starting, asking macOS
  about the volume and writing JSON. broom lists each folder and then
  calls `fstatat` for every entry; Mole reads a folder's entries with
  their attributes in batches with `getattrlistbulk`
  ([read_dir_darwin.go](https://github.com/tw93/Mole/blob/V1.77.0/cmd/analyze/read_dir_darwin.go#L224-L270)).

### Freshness of the repeat look

On every runner, `~/Documents` measured 1,599,998,478 bytes by Mole and
1,606,303,744 by broom before; after a file of 1 GiB (1,073,741,824 bytes)
was written into an existing folder two levels below `~/Documents/Work`,
Mole's `analyze --json` still gave 1,599,998,478, and broom gave
2,680,045,568. The same on the two runners of the check with Mole 1.77.0
installed by its own script (run
[50313213853](https://github.com/adzpm/broom/actions/runs/50313213853)).
That is what the cache rule above gives: the folders between the home and
the new file did not change, so their cached sizes were used. Mole's
README mentions the cache of `analyze` only for partial results ("do not
replace complete cached measurements"); on its screen, `r` measures a folder again without the cache. No
report of it for the command-line `mo analyze` was found in Mole's
issues; the nearest, [#1650](https://github.com/tw93/Mole/issues/1650),
is about the separate Mole app for Mac and was closed on 2026-10-03.

### Cost of the tool

| | broom | Mole |
|---|---|---|
| Installed (Homebrew) | 41.3 MB, 3 files | 14.5 MB, 67 files |
| Downloaded | 14.9 MB | 5.2 MB |
| Start-up to the first full screen (median of 15, per runner) | 0.34, 0.20, 0.42, 0.24 s | 0.29, 0.17, 0.43, 0.21 s |
| Peak memory, junk scan (all processes / largest) | 54 MB / 53 MB | 195–201 MB / 102–104 MB |
| Peak memory, project folders | 55–61 MB / 46–47 MB | 84–93 MB / 11 MB |
| Peak memory, disk usage of the home (about 1.09 million entries) | 277–284 MB / 259–266 MB | 34–36 MB / 33–35 MB |

Start-up: no measurable difference on any runner (Mole's median over
broom's 0.83, 0.87, 1.03, 0.88; every 95% interval holds 1). Memory: the
peak of the summed resident memory of the command's process group,
sampled every 50 ms, and of its largest process, 2 runs each; hyperfine's
per-run peak (the largest process) is in the tables of the raw data and
agrees. broom's disk-usage view keeps every folder and file it measured,
with its name, size, identity and dates, so that the screen can be
browsed. A heap profile of the same walk over the data alone (572,000
entries, on a Mac, in a test of the repository) holds 71 MB live, about
130 bytes an entry; the Go heap's headroom comes on top.

### What each finds

Of the data, measured by `bench cover` (GB of allocated space; identical on
all four runners):

| Data | Size | broom | Mole |
|---|---|---|---|
| Caches, logs, Trash (32 kinds, 55 folders) | 11.82 | 10.57 listed, 8.74 selected for you (`broom scan`) | 7.34 (`mo clean --dry-run`) |
| Project build folders (42 folders in 26 projects) | 7.67 | 7.67 (`--module artifacts`; nothing selected for you) | 6.26 (`mo purge --dry-run`: not the projects changed in the last 7 days) |
| Applications and what they left (8) | 2.49 | 2.49 (`--module uninstall`) | 2.00 (`mo uninstall --dry-run <name>`, each) |
| What removed applications left (6) | 0.83 | 0.31 (`--module uninstall`), 0.28 of it also in `scan` | 0.28 (`mo clean`) |
| Large and old files (5) | 2.94 | 2.94 (`--module large`) | 2.90 (largest files of `mo analyze`) |
| Installers in Downloads (5) | 0.56 | 0.42 (as large files) | 0.50 (`mo installer`) |
| Copies of files (160 copies of 120) | 1.68 of copies | 1.68 (`--module dupes`) | — |

Kind by kind, where they differ:

- **Mole lists, broom does not**: the caches Electron applications keep in
  `~/Library/Application Support` (Slack's `Cache`, VS Code's `Cache` and
  `CachedData`, Discord's `Cache`: 0.54 GB). Mole has rules for them by
  name ([Slack, Discord](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/app_caches.sh#L1171-L1179),
  [VS Code](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/app_caches.sh#L626-L632))
  and a pass over every folder of `Application Support` for Chromium's cache
  folders, `Cache` and `CachedData` among them when the folder also holds one of
  Chromium's marks ([source](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L2950-L2967),
  [candidates](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L3025-L3039)).
  Also `.next` build caches inside projects (0.09 GB, in `mo clean`).
- **broom lists, Mole does not**: the Go module cache (0.67 GB), Gradle's
  caches (0.63), Maven's repository (0.36), JetBrains' indexes (0.15),
  Spotify's cache (0.50; Mole protects it for offline music,
  [source](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/app_caches.sh#L2091-L2094)),
  Safari's cache (0.11), the sources Cargo unpacked (0.42; Mole lists
  Cargo's downloaded archives), two of four iOS DeviceSupport versions
  (Mole keeps the two newest, [source](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/dev.sh#L2841-L2844)),
  updates VS Code downloaded (0.12), and the `Application Support` folders
  of installed applications in an uninstall (0.48; Mole keeps data found
  by name unless `--with-data`), and the WebKit data and containers removed
  applications left (0.11, with `--module uninstall`). Of these, broom selects for you the Gradle caches, Cargo's
  sources, Spotify's cache, JetBrains' indexes, VS Code's updates and the
  DeviceSupport; the Go module cache, Maven's repository and Safari's cache
  are listed for you to check.
- **Neither**: Chrome's and Slack's service worker caches (0.26 GB) and
  pnpm's store (0.28; both list pnpm's metadata cache only).
- Project folders: Mole left out the three projects changed in the last 7
  days (its non-interactive dry run lists only the others) and, in some
  runs, a `node_modules` it found in use; broom lists every one and
  selects none.
- Outside the data, on the runner's own folders: broom listed 124 entries
  (1.05 GB, 15 of them selected for you), Mole 111 (0.49 GB); with
  administrator rights Mole 116 (38.6 GB).

### What this says

- **broom is faster where it lists what can go**: its junk scan took 17 to
  20 times less time than Mole's dry run on every runner, cold and warm, and
  listed more of the data (10.6 GB against 7.3 GB); its search for project
  folders took 8 to 12 times less.
- **Mole is faster at measuring the disk**: about 1.3 times on a first look
  (Mole 1.77.0; with 1.76.0, in a first run not used here, there was no
  measurable difference on two runners of three), and about 4 times on a
  repeat look, when it answers from its cache; the repeat look did not see
  a file added below unchanged folders. broom's disk-usage view also takes
  eight times Mole's memory.
- **No measurable difference** in start-up.

## Raw data

The numbers above come from two runs of `bench.yml` with the same script,
started by pushes to the branch of the pull request that added it (a
trigger that was removed before it was merged; the workflow is started by
hand only):

- [50364149283](https://github.com/adzpm/broom/actions/runs/50364149283):
  runners 2, 3 and 4 above (its `bench-runner-1`, `-2`, `-3`);
- [50349055150](https://github.com/adzpm/broom/actions/runs/50349055150):
  runner 1 above (its `bench-runner-3`; its other two jobs were never given
  a machine and were cancelled).

Each runner's artifact holds everything: `env.txt` (versions, image,
install times), `manifest.json` (every item of the data, its size and its
files), `findings/` (each command's output once, Mole's `--debug` step
times), `coverage.json`, `timings/` (one hyperfine export per run),
`outputs/` (what every timed run printed), `memory.tsv`, `startup.tsv`,
`sizes.tsv`, `freshness.tsv` and the first screens. Each run's
`bench-summary` sums up its own runners; the tables here are `bench
summary` over the four runner folders together. Artifacts are kept 90
days, until 2027-03-18; the summary numbers are copied above.

Two other runs are not used. In the first full run,
[50312077160](https://github.com/adzpm/broom/actions/runs/50312077160),
Homebrew's formulae on the runner images were of different days: two
runners installed Mole 1.76.0 and one 1.77.0, released the same day. Its
disk-usage timings differed with the release (with 1.76.0, no
measurable difference on two runners; with 1.77.0, Mole faster), so since
then the script updates Homebrew first and requires 1.77.0. The changes between the two
releases ([V1.76.0...V1.77.0](https://github.com/tw93/Mole/compare/V1.76.0...V1.77.0))
touch `clean`, `purge`, `uninstall` and `analyze`; junk, project folders
and the repeat look gave the same verdicts as above. Run
[50313213853](https://github.com/adzpm/broom/actions/runs/50313213853)
installed Mole 1.77.0 with its own install script (`mole_script`), for
when Homebrew lags behind a release; Homebrew already had 1.77.0, and it
repeated the freshness check on two runners with the same result.

To run it again: fork the repository, then Actions > bench > Run
workflow (or `gh workflow run bench.yml -f mole_version=1.77.0`), on the
default branch. It takes about three and a quarter hours of three macOS
runners at once, then a summary job.
