# broom

[![ci](https://github.com/adzpm/broom/actions/workflows/ci.yml/badge.svg)](https://github.com/adzpm/broom/actions/workflows/ci.yml)
[![license](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

A terminal cleaner for macOS. It finds what a Mac no longer needs (caches, logs,
the Trash, browser data, leftovers of developer tools), shows it as a list
with sizes, and removes only what you confirmed.

```
 ╱╱ broom  ›  Junk cleanup                                     scanned in 8.7s
────────────────────────────────────────────────────────────────────────────────
▌ [-] ▾ System junk                                           50 items    6.4 GB
  [-]   ▸ Application caches                                  31 items    2.5 GB
  [x]   ▸ Application logs                                     4 items     13 MB
  [ ]   ▸ Trash  caution                                      14 items    3.9 GB
  [-] ▾ Developer                                             46 items     33 GB
  [x]   ▸ npm cache                                            3 items    3.9 GB
  [ ]   ▸ Go module cache  caution                            20 items    4.1 GB
────────────────────────────────────────────────────────────────────────────────
 Selected 41 of 107 · ≈ 30 GB
```

Work in progress: junk cleanup is here; an application uninstaller, large
file and duplicate finders, startup items and a disk usage view are next.

---

## Table of contents

- [What it will not do](#what-it-will-not-do)
- [Installation](#installation)
- [The interface](#the-interface)
- [Command line](#command-line)
- [Rules](#rules)
- [Configuration](#configuration)
- [How removal is kept safe](#how-removal-is-kept-safe)
- [Full Disk Access](#full-disk-access)
- [Development](#development)

---

## What it will not do

- Remove anything you have not seen and confirmed. A dry run lists exactly
  what a real run acts on.
- Follow a symbolic link, leave the directories a rule declares, or cross
  onto another volume.
- Touch your documents, photos, keys, keychains or iCloud Drive, whatever a
  rule or a setting says.
- Ask for administrator rights.
- Wipe free space, "free memory", or strip languages and architectures out
  of applications. None of that helps on a modern Mac, and the last one
  breaks code signatures.

## Installation

With a Go toolchain:

```sh
go install github.com/adzpm/broom/cmd/broom@latest
```

Or build from a checkout with [Task](https://taskfile.dev): `task build`.

## The interface

Run `broom`.

| Key | Action |
|---|---|
| `↑` `↓` or `k` `j` | move |
| `space` | select or deselect an entry, a rule or a category |
| `enter` | expand or collapse |
| `←` `→` or `h` `l` | collapse, expand |
| `/` | filter by name or path |
| `a` / `n` | select what broom suggests / nothing |
| `c` | clean what is selected (asks first) |
| `r` | scan again |
| `?` | help |
| `esc` | back |
| `q` | quit |

What is preselected: rules marked **safe**, whose data regenerates. Rules
marked **caution** are listed with what you would lose and are never
selected for you. Data of an application that is running is marked `in use`
and is not selected for you either.

Sizes are what the files occupy on disk, hard links counted once. Freed
space is an estimate: APFS can share blocks between files.

## Command line

```sh
broom scan                 # list what could be cleaned; changes nothing
broom scan --json          # the same, for scripts
broom rules                # every rule, with its risk
broom clean --dry-run      # list what clean would remove; changes nothing
broom clean                # the same list, then asks before removing
broom clean --yes          # remove without asking
broom clean --yes --rule npm-cache --rule go-build-cache
broom --version
```

`broom clean` without `--rule` takes what the interface would preselect.
With `--rule` it takes exactly those rules, caution ones included. Data of
running applications is skipped unless `--include-running` is given.
Without `--yes` and without a terminal to answer in, `clean` removes
nothing and exits with an error.

## Rules

**System junk**

| Rule | Risk | What it removes |
|---|---|---|
| `user-caches` | safe | Per-application caches in ~/Library/Caches. Applications rebuild them when needed. |
| `user-logs` | safe | Log files applications wrote to ~/Library/Logs. |
| `crash-reports` | safe | Reports written when an application crashed or hung. Useful only while investigating that crash. |
| `trash` | caution | Everything in the Trash of your home volume. |

**Browsers**

| Rule | Risk | What it removes |
|---|---|---|
| `safari-cache` | safe | Copies of pages, images and scripts Safari keeps to load sites faster. |
| `chrome-cache` | safe | Copies of pages, images and scripts Chrome keeps to load sites faster. |
| `chrome-history` | caution | The list of pages visited in every Chrome profile. |
| `chrome-cookies` | caution | Cookies of every Chrome profile. |
| `chrome-sessions` | caution | Open windows and tabs Chrome saved to restore them. |
| `edge-cache` | safe | Copies of pages, images and scripts Edge keeps to load sites faster. |
| `edge-history` | caution | The list of pages visited in every Edge profile. |
| `edge-cookies` | caution | Cookies of every Edge profile. |
| `edge-sessions` | caution | Open windows and tabs Edge saved to restore them. |
| `brave-cache` | safe | Copies of pages, images and scripts Brave keeps to load sites faster. |
| `brave-history` | caution | The list of pages visited in every Brave profile. |
| `brave-cookies` | caution | Cookies of every Brave profile. |
| `brave-sessions` | caution | Open windows and tabs Brave saved to restore them. |
| `arc-cache` | safe | Copies of pages, images and scripts Arc keeps to load sites faster. |
| `arc-history` | caution | The list of pages visited in every Arc profile. |
| `arc-cookies` | caution | Cookies of every Arc profile. |
| `arc-sessions` | caution | Open windows and tabs Arc saved to restore them. |
| `vivaldi-cache` | safe | Copies of pages, images and scripts Vivaldi keeps to load sites faster. |
| `vivaldi-history` | caution | The list of pages visited in every Vivaldi profile. |
| `vivaldi-cookies` | caution | Cookies of every Vivaldi profile. |
| `vivaldi-sessions` | caution | Open windows and tabs Vivaldi saved to restore them. |
| `chromium-cache` | safe | Copies of pages, images and scripts Chromium keeps to load sites faster. |
| `chromium-history` | caution | The list of pages visited in every Chromium profile. |
| `chromium-cookies` | caution | Cookies of every Chromium profile. |
| `chromium-sessions` | caution | Open windows and tabs Chromium saved to restore them. |
| `firefox-cache` | safe | Copies of pages, images and scripts Firefox keeps to load sites faster. |
| `firefox-cookies` | caution | Cookies of every Firefox profile. |
| `firefox-sessions` | caution | Open windows and tabs Firefox saved to restore them. |

**Developer**

| Rule | Risk | What it removes |
|---|---|---|
| `xcode-derived-data` | safe | Build products, indexes and logs of Xcode projects. The next build recreates them. |
| `xcode-device-support` | safe | Debug symbols copied from connected devices. Xcode copies them again when a device connects. |
| `xcode-archives` | caution | Archived builds of your applications, kept by the Xcode Organizer. |
| `simulator-caches` | safe | Caches of the iOS Simulator runtimes. |
| `homebrew-cache` | safe | Downloaded bottles and source archives. Homebrew downloads them again when needed. |
| `npm-cache` | safe | Downloaded packages, npx installs and npm logs. npm downloads packages again when needed. |
| `yarn-cache` | safe | Packages downloaded by Yarn. Yarn downloads them again when needed. |
| `pnpm-cache` | safe | Package metadata cached by pnpm. pnpm fetches it again when needed. |
| `pip-cache` | safe | Wheels and downloads cached by pip. pip downloads them again when needed. |
| `go-build-cache` | safe | Compiled packages and test results. The next build recompiles what it needs. |
| `go-module-cache` | caution | Source code of every Go module downloaded so far. |
| `gradle-cache` | safe | Downloaded dependencies and build caches of Gradle. Gradle fetches and rebuilds them when needed. |
| `maven-repository` | caution | Artifacts Maven downloaded or installed into ~/.m2/repository. |
| `cocoapods-cache` | safe | Downloaded pods. CocoaPods downloads them again on the next install. |
| `cargo-registry-cache` | safe | Downloaded crate archives and their unpacked sources. Cargo downloads and unpacks them again when needed. |
| `jetbrains-caches` | safe | Indexes and caches of JetBrains IDEs. An IDE rebuilds them on the next start, which takes a while. |
| `jetbrains-logs` | safe | Log files of JetBrains IDEs. |
| `android-studio-caches` | safe | Indexes and caches of Android Studio. It rebuilds them on the next start, which takes a while. |

**Other**

| Rule | Risk | What it removes |
|---|---|---|
| `ios-backups` | caution | Backups of iPhone and iPad made by Finder on this Mac. |

Every rule removes permanently: what it covers regenerates, or you chose it
knowing what goes.

## Configuration

Optional, at `~/.config/broom/config.json` (or under `$XDG_CONFIG_HOME`):

```json
{
  "exclude": ["~/Library/Caches/com.example.keep"],
  "rules": {"trash": false}
}
```

- `exclude`: paths that are never touched, with everything below them.
- `rules`: switch a rule off by ID.

A config file that cannot be parsed stops broom rather than being ignored.

## How removal is kept safe

One package, `internal/safedelete`, is the only code that removes or moves
files; a test and a lint rule keep it that way. Before it touches an entry
it checks that:

- the path is inside a directory its rule declares, and is not that
  directory itself;
- no directory on the way is a symbolic link, and none is on another
  volume;
- the entry is the same object the scan saw; one that changed is left
  alone;
- nothing on the hard denylist is involved: system directories, the home
  directory and its main folders, `~/Documents`, `~/Desktop`, `~/Downloads`,
  `~/Pictures`, `~/Music`, `~/Movies`, `~/.ssh`, `~/.gnupg`, keychains,
  iCloud Drive and other synced storage, mail and messages, photo
  libraries, Time Machine stores.

Every removal is appended to `~/Library/Logs/broom/removals.jsonl`.

More in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Full Disk Access

macOS keeps some folders (the Trash, Safari's data) from programs that were
not granted access. broom never asks for it and never fails on it: such a
location is listed as `no access`. To include it, grant Full Disk Access to
your terminal in System Settings > Privacy & Security, and scan again.

## Development

```sh
task check      # format check, vet, lint, tests
task sandbox    # build a fixture home full of junk to try broom on
```

`BROOM_SANDBOX=<dir> broom` runs against a fixture built by
`scripts/sandbox.sh` instead of your home directory; the title bar says
`sandbox`. Tests never touch real data: inside a test binary the engine
refuses any path outside the temporary directory.

To add a module, read [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## License

[MIT](LICENSE)
