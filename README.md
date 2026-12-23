# broom

<p>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/banner-dark.svg">
    <img src=".github/assets/banner-light.svg" width="830" alt="broom: Sweeps what your Mac no longer needs">
  </picture>
  <br>
  <a href="https://github.com/topics/go"><img src="https://img.shields.io/badge/Go-C2410C?style=flat" alt="Go"></a>
  <a href="https://github.com/topics/tui"><img src="https://img.shields.io/badge/TUI-C2410C?style=flat" alt="TUI"></a>
  <a href="https://github.com/topics/macos"><img src="https://img.shields.io/badge/macOS-C2410C?style=flat" alt="macOS"></a>
  <a href="https://github.com/adzpm/broom/releases"><img src="https://img.shields.io/github/v/release/adzpm/broom?color=EEEEFB&amp;label=release&amp;labelColor=1A1AC8&amp;style=flat" alt="Latest release"></a>
  <a href="docs"><img src="https://img.shields.io/badge/docs-1A1AC8?style=flat" alt="Documentation"></a>
  <a href="https://github.com/adzpm/broom/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/adzpm/broom/ci.yml?label=ci&amp;labelColor=1A1AC8&amp;style=flat&amp;branch=main" alt="Build status"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/adzpm/broom?color=EEEEFB&amp;label=license&amp;labelColor=1A1AC8&amp;style=flat" alt="License"></a>
</p>

**A full-screen Mac cleaner in your terminal.** Caches, Docker,
simulators, apps, duplicates and disk usage in one window; every entry
shown before it goes; one binary without sudo.

<p>
  <img src="docs/broom.gif" width="830" alt="broom: the home screen with its modules, a scan of the junk cleanup, a simulator device ticked, the confirmation naming what goes and how, and what was freed">
</p>

- **Everything in one window.** Caches, logs and browser data; developer
  leftovers: Docker's build cache and images, Xcode simulator devices,
  project build folders; applications with what they left; duplicates;
  large and old files; disk usage with local Time Machine snapshots;
  startup items; applications that have a newer version.
- **You see every entry before it goes.** Each module lists what it found
  with its size and what it is; you tick what goes, and the confirmation
  names every entry and what happens to it.
- **One binary, no sudo.** No administrator rights, no process of its
  own left running (one exception: a [snapshot removal](docs/DISK-USAGE.md#removing-snapshots)
  still going after ten minutes is left to finish), and the network only
  when you ask it to check your applications for updates.

```sh
brew install adzpm/tap/broom
broom
```

## What it does

- **[Junk cleanup](docs/RULES.md)**: caches, logs, crash reports, the
  Trash, browser data, leftovers of developer tools, local AI models,
  macOS installers, device software, and
  [Docker and Xcode simulators](docs/DOCKER-AND-SIMULATORS.md).
- **[Uninstall applications](docs/UNINSTALL.md)**, with what they left in
  `~/Library`, and Homebrew's record of a cask; what an installer
  package put elsewhere is listed.
- **[Large and old files](docs/LARGE-FILES.md)**, and
  **[duplicate files](docs/DUPLICATES.md)**.
- **[Project artifacts](docs/ARTIFACTS.md)**: `node_modules`, `target`,
  `build`, virtual environments and the like, in your projects, to the
  Trash.
- **[Disk usage](docs/DISK-USAGE.md)**: where the space went, folder by
  folder, and what of it macOS frees by itself: purgeable space and local
  Time Machine snapshots, which you can remove one by one.
- **[Startup items](docs/STARTUP.md)**: launch agents and login items,
  disabled or removed.
- **[Application updates](docs/UPDATES.md)**: which applications have a
  newer version (Homebrew, Sparkle, the App Store) and how to get it;
  installs nothing.
- **[Undo](docs/UNDO.md)**: put back what broom moved to the Trash.

<p>
  <img src="docs/screenshots/uninstall.png" width="410" alt="Uninstall applications: every application with its version, size, last use and status">
  <img src="docs/screenshots/disk-usage.png" width="410" alt="Disk usage: the volume, its purgeable space and local Time Machine snapshots, one of them selected">
  <br>
  <img src="docs/screenshots/project-artifacts.png" width="410" alt="Project artifacts: dependency and build folders grouped by project, with when each project last changed">
  <img src="docs/screenshots/application-updates.png" width="410" alt="Application updates: the installed and the available version of each application, and where the answer comes from">
</p>

## Next to Mole

[Mole](https://github.com/tw93/Mole) is the best-known open-source
cleaner for the Mac terminal, and it does more. Where the two differ:

| | broom | Mole |
|---|---|---|
| One window | every module in one full-screen interface | `mo` opens a menu that runs each command on its own; `analyze` and `status` are full-screen, and `uninstall`, `installer`, `slim` and `purge` show full-screen lists to pick from |
| Before anything goes | every entry listed; you tick; the confirmation names each | `mo clean` has no list to confirm (`--dry-run` previews); `uninstall`, `purge`, `installer`, `analyze` and `slim` show what they would remove and ask |
| Administrator rights | never asked for; what needs them is listed and left alone | asked for when a task needs them |
| In the background | no process of its own left running; the network only for the update check you start | looks for a newer Mole when an interactive command runs |
| What goes for good | caches, logs, crash reports, firmware downloads, Docker's build cache and dangling images; what you might want back only when you pick it; the rest to the Trash, for `broom undo` | what `clean`, `purge` and `installer` remove; `uninstall`, `analyze` and `slim` use the Trash |
| Only in Mole | — | `mo optimize` (maintenance), `mo status` (system monitor), Intel-code removal, installers in Downloads, Windows and Linux versions, a formula in Homebrew's own repository |

Sources, and mac-cleanup-py too: [docs/COMPARISON.md](docs/COMPARISON.md)
(as of 2026-12).

## Installation

```sh
brew install adzpm/tap/broom
```

Or unpack the binary of a [release](https://github.com/adzpm/broom/releases),
or build it with Go 1.27 or newer:

```sh
go install github.com/adzpm/broom/cmd/broom@latest
```

Updating, removing, Gatekeeper and what broom leaves behind:
[docs/INSTALL.md](docs/INSTALL.md).

## Usage

Run `broom` and the interface opens on the main screen: `space` selects,
`c` cleans (it lists every entry and asks first), `?` shows every key.
The keys and the layout: [docs/INTERFACE.md](docs/INTERFACE.md). It runs
on Apple silicon and Intel Macs, and speaks
[25 languages](docs/LANGUAGES.md).

The same work from a script:

```sh
broom scan                 # list what could be cleaned; changes nothing
broom clean --dry-run      # list what clean would remove; changes nothing
broom clean                # the same list, then asks before removing
broom undo --last          # put back what the most recent run trashed
```

Every command and flag: [docs/COMMAND-LINE.md](docs/COMMAND-LINE.md).
Settings and the configuration file:
[docs/CONFIGURATION.md](docs/CONFIGURATION.md).

## Safety

- **Nothing goes before you have seen it and said yes.** The confirmation
  names every entry, and a dry run (`--dry-run`) lists exactly what a real
  run acts on.
- **What you might want back goes to the Trash.** What is disposable
  (caches, logs, crash reports, firmware downloads) is removed for good;
  everything else, from duplicates to applications and their leftovers,
  is moved to the Trash. Emptying the Trash, and browser history, cookies
  and sessions, go for good too: they are marked caution and never
  selected for you. Two things cannot go to the Trash, and for them the
  confirmation says first that `broom undo` cannot bring them back:
  Docker images and build cache, which live inside Docker (broom has the
  Docker daemon of this Mac remove only the build cache, dangling images
  and images no container uses, which a build or a pull usually makes
  again, each image alone, and shows the exact requests first); and a
  local Time Machine snapshot, a moment the Mac can be restored to,
  which broom removes with tmutil only when you select it in Disk usage.
- **Undo.** `broom undo` puts back what broom moved to the Trash, to the
  path it came from (Finder's "Put Back" does not know it). See
  [Undo](docs/UNDO.md).
- **Every removal is logged** in `~/Library/Logs/broom/removals.jsonl`
  before and after it happens.

What it will not do:

- Remove anything you have not seen and confirmed.
- Follow a symbolic link, leave the directories a rule declares, or cross
  onto another volume.
- Touch your documents, photos, keys, keychains or iCloud Drive, whatever a
  rule or a setting says.
- Ask for administrator rights.
- Wipe free space, "free memory", or strip languages or architectures out
  of applications (an application update brings them back).

A scan changes nothing on disk, with one exception: the duplicate finder
reads the files it compares, and macOS then moves their access times (see
[Duplicate files](docs/DUPLICATES.md)). How every removal is checked:
[docs/SAFETY.md](docs/SAFETY.md).

## Full Disk Access

macOS keeps some folders (the Trash, Safari's data) from programs that were
not granted access. broom never asks for it and never fails on it: such a
location is listed as `no access`. To include it, grant Full Disk Access to
your terminal in System Settings > Privacy & Security, and scan again. A
folder closed by its file permissions (another user's, such as one of
root's after `sudo`) stays closed with Full Disk Access too; broom says
which it is.

## Documentation

| Page | What it covers |
|---|---|
| [Installing](docs/INSTALL.md) | Homebrew, a release binary, from source; what broom leaves behind |
| [The interface](docs/INTERFACE.md) | keys, what is preselected, motion and `NO_COLOR` |
| [Command line](docs/COMMAND-LINE.md) | `scan`, `clean`, `rules`, `undo`, `config` |
| [Rules](docs/RULES.md) | every rule of the junk cleanup, with its risk |
| [Docker and Xcode simulators](docs/DOCKER-AND-SIMULATORS.md) | images, build cache, simulator devices; runtimes listed |
| [Duplicate files](docs/DUPLICATES.md) | how copies are found, and which never are |
| [Large and old files](docs/LARGE-FILES.md) | what counts as old, what is left out |
| [Project artifacts](docs/ARTIFACTS.md) | dependency and build folders, and what git says of them |
| [Disk usage](docs/DISK-USAGE.md) | the folder by folder view; free and purgeable space, local snapshots |
| [Uninstalling applications](docs/UNINSTALL.md) | what counts as a leftover, what is refused, Homebrew casks and installer packages |
| [Startup items](docs/STARTUP.md) | launch agents and login items |
| [Application updates](docs/UPDATES.md) | where each answer comes from; what goes online, when, and what is sent |
| [Undo](docs/UNDO.md) | putting back what went to the Trash |
| [Settings and configuration](docs/CONFIGURATION.md) | the settings screen and `config.json` |
| [Languages](docs/LANGUAGES.md) | the 25 languages and how one is chosen |
| [How removal is kept safe](docs/SAFETY.md) | the checks before anything moves |
| [Next to other cleaners](docs/COMPARISON.md) | broom, Mole and mac-cleanup-py, claim by claim with sources |
| [Benchmarks](docs/BENCHMARKS.md) | broom timed next to Mole on GitHub's macOS runners: the method, the data, the results and their limits |
| [Development](docs/DEVELOPMENT.md) | tests, the sandbox, releasing |
| [Architecture](docs/ARCHITECTURE.md) | the engine, the modules, and how to add one |
| [Translating](docs/TRANSLATING.md) | adding or correcting a language |
| [Screen designer](docs/DESIGNER.md) | laying out a screen before it is built |

## Contributing

Issues and pull requests are welcome. `task check` runs the format check,
vet, lint and the tests; `task sandbox` builds a fixture home full of junk
to try broom on. More in [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md); to
add a module, read [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md), to add a
language [docs/TRANSLATING.md](docs/TRANSLATING.md), and to lay out a
screen [docs/DESIGNER.md](docs/DESIGNER.md).

## Feedback

Something broom should sweep and does not, or something it should leave
alone? [Open an issue](https://github.com/adzpm/broom/issues): a word on
what you saw is enough.

## License

[MIT](LICENSE)

---

[adz.pm](https://adz.pm)
