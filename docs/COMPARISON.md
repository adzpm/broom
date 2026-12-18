# broom next to other terminal cleaners

As of 2026-12. broom as on its `main` branch then;
[Mole](https://github.com/tw93/Mole) at release V1.77.0 (commit
`93c4541`, still its latest release on 2026-12-18); [mac-cleanup-py](https://github.com/mac-cleanup/mac-cleanup-py)
at release 3.4.0 (commit `c8fbdb4`). Every claim about Mole and
mac-cleanup-py was read in its source or documentation at that release,
and links there. Neither was installed or run for this page. A cell
is empty where the source did not settle the question. Something wrong
or out of date? [Open an issue](https://github.com/adzpm/broom/issues).

broom is one full-screen application for all of its modules (caches
and logs, browser data, Docker and Xcode simulators, project build
folders, applications, large and duplicate files, disk usage with local
snapshots, startup items, application updates), shows every entry before
it goes, and runs as one binary without administrator rights. It does not try to match the others feature for feature, and
the tables say where they do more.

## Removing, and what you see first

| | broom | Mole | mac-cleanup-py |
|---|---|---|---|
| Removed for good | What is disposable: caches, logs, crash reports, build caches, the Go module cache, downloaded device firmware (`.ipsw`) ([rules](RULES.md)). Docker's build cache and dangling images, which Docker's own daemon removes ([Docker](DOCKER-AND-SIMULATORS.md)). Never selected for you, and only when you pick them: emptying the Trash; browser history, cookies and sessions; Docker images no container uses; local Time Machine snapshots ([rules](RULES.md), [snapshots](DISK-USAGE.md#removing-snapshots)) | What `mo clean`, `mo purge` and `mo installer` remove ([Safety][m-safety]). `mo clean` empties `~/.Trash` unless you keep it with `--whitelist` ([Clean][m-clean]) | Everything it removes: paths with `rm -rf` ([source][p-rm]), the rest with each tool's own clean command, such as `npm cache clean --force` or `go clean -modcache` ([source][p-tool-clean]). The `trash` module empties the Trash of every mounted volume ([source][p-trash]) |
| Moved to the Trash | Everything else: applications and their leftovers, duplicates, large files, broken startup items, Xcode archives, Maven's repository, iOS backups, project artifacts, Xcode simulator devices, local AI models, macOS installers, entries of `~/.cache` ([rules](RULES.md), [Safety](SAFETY.md)) | What `mo uninstall` (unless `--permanent`), `mo analyze` and `mo slim` remove ([Safety][m-safety]) | Nothing ([source][p-rm]) |
| Undo | `broom undo` puts entries back where they were, using the removal log. Finder's Put Back does not know them ([Undo](UNDO.md)) | No undo command ([commands][m-commands]). Its security audit: "Permanent cleanup has no general undo", since moving every cleanup to the Trash "would change its existing reclaim-space contract" ([M01][m-m01]) | No undo command ([options][p-options]) |
| Before anything is removed | Every entry is listed with its size, you tick what goes, and the confirmation names each and how it goes; for Docker it shows the exact requests. Caution rules are never preselected ([Interface](INTERFACE.md), [Docker](DOCKER-AND-SIMULATORS.md#what-the-confirmation-shows)). What it does not name is [below](#what-the-confirmation-does-not-name) | `mo clean` cleans what its rules find without a list to confirm ([source][m-clean-main]), after a hint to preview with `--dry-run` ([hint][m-dry-hint]). Before it starts, unless administrator rights are already cached, it asks whether to include system caches (Enter), skip them (Space) or cancel (Esc); it asks nothing else ([source][m-sudo-prompt]). `uninstall`, `purge`, `installer`, `analyze` and `slim` show what they would remove and ask ([Uninstall][m-uninstall], [Purge][m-purge], [Installer][m-installer], [Analyze][m-analyze], [Slim][m-slim]) | You pick the modules on the first run, from a list with none preselected, or later with `-c` ([source][p-first-run], [list][p-config]). After that, a run cleans every enabled module without asking again ([source][p-run]), except modules marked with a warning, which ask unless `-f` is given ([source][p-prompt]) |
| Dry run | `--dry-run` on `clean` (every module, snapshots included), `undo` and `startup` ([Command line](COMMAND-LINE.md), [Undo](UNDO.md), [Startup items](STARTUP.md)) | `--dry-run` on `clean`, `uninstall`, `optimize`, `purge`, `installer` and `slim` ([README][m-preview]) | `-n` estimates the total (paths with `-v`), then asks whether to go on ([source][p-dry]) |
| Removal log | `~/Library/Logs/broom/removals.jsonl`, a line before and after each removal. If it cannot be written, nothing more is removed ([Safety](SAFETY.md)) | `~/Library/Logs/mole/operations.log`, read with `mo history`, turned off with `MO_NO_OPLOG=1` ([Safety][m-safety]) | None; the space freed is printed ([source][p-main]) |
| Administrator rights | Never asked for. What needs them is listed and left alone ([Safety](../README.md#safety), [Uninstall](UNINSTALL.md)) | "Run Mole without `sudo`; it requests administrator access only when needed" ([Safety][m-safety]), for example for system caches in `mo clean` ([source][m-sudo-prompt]). `mo touchid` sets up Touch ID for `sudo` ([commands][m-commands]) | The `dns_cache` and `inactive_memory` modules run `sudo` ([source][p-sudo]) |
| Without Full Disk Access | Never asks for it. What it cannot read is listed as `no access` and cannot be selected ([Full Disk Access](../README.md#full-disk-access), [source](../internal/core/core.go#L59-L61)) | `mo clean` suggests granting it, and skips the Trash with a note ([hint][m-fda-hint], [Trash][m-fda-trash]) | Errors of `rm` are not shown ([source][p-errors]). The dry run counts files it cannot read as 0 bytes ([source][p-size]) |
| What it cannot remove whole | An entry it could read only in part (`partly readable`), that holds another user's folder (`another user's`) or something locked in Finder (`locked`) is not selected; a plain clean leaves it and says how many it left ([Command line](COMMAND-LINE.md)) | "When Mole cannot prove an item is safe to change, it skips or refuses it" ([Safety][m-safety]) | `rm -rf` removes what it can; what it cannot stays, without a word ([source][p-errors]) |
| In the background | Nothing of its own: no agent, no check on start; it waits for what it runs (a snapshot removal still running after ten minutes is left to finish) ([Application updates](UPDATES.md#privacy), [Removing snapshots](DISK-USAGE.md#removing-snapshots)) | A lookup for a newer Mole, started by interactive commands ([source][m-update-check]) | Nothing |
| Network | Only a check for application updates goes online, when you ask for it ([Application updates](UPDATES.md#privacy)). Docker is asked over its local socket only ([Docker](DOCKER-AND-SIMULATORS.md#which-daemon-one-of-this-mac-over-its-unix-socket)) | Looks for a newer Mole in the background when an interactive command runs: once a day, or an hour after a lookup that failed (not for Nix installs) ([source][m-update-check], [where][m-update-call]); `mo update` updates it | Nothing of its own; `-u` runs `brew update && brew upgrade` ([source][p-brew]) |

## The project

| | broom | Mole | mac-cleanup-py |
|---|---|---|---|
| Install | `brew install adzpm/tap/broom` from its own tap, a release binary, or `go install` ([Installing](INSTALL.md)) | `brew install mole` from Homebrew's own repository ([formula][m-formula]), an install script, or Nix ([Quick Start][m-install]) | `brew install mac-cleanup-py` from Homebrew's own repository ([formula][p-formula]) or `pip3 install mac-cleanup` ([Installation][p-install]) |
| Language | Go | Shell and Go ([bin][m-bin], [lib][m-lib], [cmd][m-cmd]) | Python 3.11 to 3.15 ([pyproject][p-pyproject]) |
| Licence | MIT ([LICENSE](../LICENSE)) | GPL-3.0. The Mole app (for Mac and Windows) is a separate download; Mole for Mac is proprietary ([note][m-app], [License][m-license]) | Apache-2.0 ([LICENSE][p-license]) |
| Platforms | macOS, Apple silicon and Intel | macOS 12 or newer, Intel and Apple Silicon ([Quick Start][m-quick]). Windows and Linux versions live in branches of the same repository ([README][m-platforms]) | macOS ([pyproject][p-pyproject]) |
| Interface | One full-screen terminal interface for every module, in [25 languages](LANGUAGES.md), and commands for scripts with `--json` ([Interface](INTERFACE.md), [Command line](COMMAND-LINE.md)) | `mo` opens a menu that runs each command on its own ([source][m-menu]); `mo analyze` and `mo status` are full-screen ([analyze][m-analyze-alt], [status][m-status-alt]), and `uninstall`, `installer`, `slim` and `purge` show full-screen lists to pick from ([lists][m-alt-lists], [purge][m-purge-list]); JSON from `analyze`, `status`, `history` and `uninstall --list` ([README][m-json]) | One command; a checklist of modules ([source][p-config]) |

## What each one covers

A dash means the area is not among the commands or modules the tool's
README lists.

| Area | broom | Mole | mac-cleanup-py |
|---|---|---|---|
| Caches and logs | Applications' caches and logs, crash reports; entries of `~/.cache`, each for you to check ([rules](RULES.md)) | `mo clean` ([Clean][m-clean]) | Modules such as `system_caches`, `system_log` ([modules][p-modules]) |
| Browser data | Caches and cookies of Safari, Chrome, Edge, Brave, Arc, Vivaldi, Chromium and Firefox; history of all but Firefox; sessions of all but Safari ([rules](RULES.md)) | Browser caches in `mo clean` ([Clean][m-clean]) | Caches of Chrome, Chromium and Arc ([modules][p-modules]) |
| Developer tool caches | Xcode, Homebrew, npm, pnpm, pip, Go, Gradle, Maven, CocoaPods, Cargo, JetBrains IDEs, Android Studio ([rules](RULES.md)) | Developer artifacts in `mo clean` ([Clean][m-clean]) | Homebrew, npm, pnpm, yarn, Bun, Go, Gradle, CocoaPods, Poetry, pyenv, Composer, Conan, NuGet, Xcode and more ([modules][p-modules]) |
| Project build artifacts (`node_modules`, `target`) | To the Trash; nothing is preselected, and a folder with an ordinary name (`build`, `dist`) is offered only when git ignores it ([Project artifacts](ARTIFACTS.md)) | `mo purge`, permanently; recently active projects are left unselected, and folders holding Git-tracked files are protected ([Purge][m-purge]) | — |
| Docker | The build cache no build uses and dangling images (selected for you); images no container uses, one by one, when you pick them; removed by the Docker daemon of this Mac over its socket, with the exact requests shown first; stopped containers and volumes listed only ([Docker](DOCKER-AND-SIMULATORS.md)) | `mo clean` prunes the build cache unused for 7 days and dangling images, when a local Docker engine answers ([source][m-docker], [check][m-docker-local]) | `docker system prune -af`, after asking ([source][p-docker]) |
| Xcode simulators | Devices whose runtime is gone and the other devices, one by one, when you pick them, to the Trash; runtimes listed with the command that removes one; caches of the runtimes ([Simulators](DOCKER-AND-SIMULATORS.md#simulator-devices-to-the-trash-then-simctl-forgets-them), [rules](RULES.md)) | `mo clean` deletes unavailable simulators ([source][m-simctl]) | Erases all simulators, after asking ([source][p-simulators]) |
| Local Time Machine snapshots | Listed in Disk usage with purgeable space; the ones you select are removed for good with `tmutil`, without administrator rights ([Removing snapshots](DISK-USAGE.md#removing-snapshots)) | Listed by `mo clean`, never removed ([source][m-snapshots]) | — |
| Applications and their leftovers | To the Trash, with Homebrew's record of a cask, read as Homebrew reads it ([Uninstalling](UNINSTALL.md)) | `mo uninstall` ([Uninstall][m-uninstall]) | — |
| Installer files | Apple's macOS installers in `/Applications`, to the Trash; iPhone and iPad software (`.ipsw`), removed for good, as it downloads again ([rules](RULES.md)) | `mo installer`: `.dmg`, `.pkg` and other installers in Downloads, Desktop and more ([Installer][m-installer]). With administrator rights, `mo clean` removes Apple's macOS installers older than 14 days, except the current version's ([source][m-macos-installers], [where][m-system-part]); it also removes `.ipsw` files ([source][m-ipsw]) | — |
| Local AI models | Models of LM Studio, the Hugging Face hub and GPT4All, to the Trash; Ollama's listed only ([rules](RULES.md)) | `mo clean` lists the size of LM Studio's models and of the Hugging Face cache for review, and never deletes downloaded models ([source][m-lmstudio], [why][m-models]) | — |
| Large and old files | To the Trash ([Large and old files](LARGE-FILES.md)) | Found by `mo analyze`, which moves what you confirm to the Trash ([Features][m-features], [Analyze][m-analyze]) | — |
| Duplicate files | To the Trash ([Duplicate files](DUPLICATES.md)) | — | — |
| Disk usage | Folder by folder, with purgeable space ([Disk usage](DISK-USAGE.md)) | `mo analyze` ([Analyze][m-analyze]) | — |
| Startup items | Launch agents and login items: disable, enable, remove broken ones ([Startup items](STARTUP.md)) | `mo optimize` reports broken launch agents ([source][m-broken-agents]); `mo clean` removes system launch agents and daemons of removed apps, with administrator rights ([source][m-orphan-services], [where][m-orphan-call]) | — |
| Application updates | Which applications have a newer version; installs nothing ([Application updates](UPDATES.md)) | — | `-u` upgrades Homebrew's packages ([source][p-brew]) |
| System maintenance | — | `mo optimize`: DNS, QuickLook and icon caches, databases ([Optimize][m-optimize]) | Flushes the DNS cache ([source][p-sudo]) |
| System monitor | — | `mo status`: CPU, memory, disk, network, battery, processes ([Status][m-status]) | — |
| Intel code in universal apps | — | `mo slim`, the original to the Trash ([Slim][m-slim]) | — |
| Free memory | — | — | `inactive_memory` runs `purge` ([source][p-sudo]) |
| Touch ID for `sudo` | — | `mo touchid` ([commands][m-commands]) | — |
| Launchers and agents | — | Raycast and Alfred launchers ([Quick Launchers][m-launchers]); a skill and plugins for coding agents ([README][m-agents]) | — |
| Exclusions and custom modules | Exclusions and settings in `config.json` ([Settings](CONFIGURATION.md)) | Protected paths with `--whitelist` ([Clean][m-clean]) | Modules of your own with `-p` ([options][p-options]) |

## What the confirmation does not name

The confirmation of broom names every entry you picked and what happens
to it. What it does not name:

- **From a script.** `broom clean --dry-run` lists what a clean would
  take; `broom clean --yes` removes without asking ([Command line](COMMAND-LINE.md)).
- **What is inside a folder.** A folder is named as the folder.
- **Docker's records.** The build cache is one entry; the confirmation
  shows its requests, its first records and how many more, and `v` shows
  every record ([Docker](DOCKER-AND-SIMULATORS.md#what-the-confirmation-shows)).
- **Parent images on Docker's classic image store.** Removing an image
  there also takes the untagged parent images nothing else uses; the
  containerd store, which Docker Desktop uses, has none
  ([Docker](DOCKER-AND-SIMULATORS.md#removing)).
- **A watch's pairing.** `simctl delete` drops a paired phone and watch's
  pair from the device set; `broom undo` puts the device back, not the
  pair ([Simulators](DOCKER-AND-SIMULATORS.md#simulator-devices-to-the-trash-then-simctl-forgets-them)).

[m-safety]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L152-L161
[m-clean]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L188-L220
[m-commands]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L63-L79
[m-m01]: https://github.com/tw93/Mole/blob/V1.77.0/SECURITY_AUDIT.md#L433
[m-clean-main]: https://github.com/tw93/Mole/blob/V1.77.0/bin/clean.sh#L2425-L2431
[m-dry-hint]: https://github.com/tw93/Mole/blob/V1.77.0/bin/clean.sh#L1757-L1758
[m-sudo-prompt]: https://github.com/tw93/Mole/blob/V1.77.0/bin/clean.sh#L598-L615
[m-uninstall]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L222-L254
[m-purge]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L400-L402
[m-installer]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L445-L447
[m-preview]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L82-L99
[m-fda-hint]: https://github.com/tw93/Mole/blob/V1.77.0/bin/clean.sh#L1915-L1921
[m-fda-trash]: https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L52-L58
[m-update-check]: https://github.com/tw93/Mole/blob/V1.77.0/lib/manage/update.sh#L970-L1024
[m-update-call]: https://github.com/tw93/Mole/blob/V1.77.0/lib/manage/update.sh#L1028-L1057
[m-install]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L30-L134
[m-bin]: https://github.com/tw93/Mole/tree/V1.77.0/bin
[m-lib]: https://github.com/tw93/Mole/tree/V1.77.0/lib
[m-cmd]: https://github.com/tw93/Mole/tree/V1.77.0/cmd
[m-license]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L524-L526
[m-app]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L19
[m-quick]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L32
[m-platforms]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L1
[m-json]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L344-L349
[m-docker]: https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/dev.sh#L2051-L2053
[m-simctl]: https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/dev.sh#L3643-L3647
[m-macos-installers]: https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/system.sh#L467-L469
[m-ipsw]: https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L3294-L3297
[m-lmstudio]: https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L4432
[m-docker-local]: https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/dev.sh#L1986-L2009
[m-system-part]: https://github.com/tw93/Mole/blob/V1.77.0/bin/clean.sh#L1980-L1984
[m-models]: https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L4493-L4509
[m-broken-agents]: https://github.com/tw93/Mole/blob/V1.77.0/lib/optimize/tasks.sh#L1275-L1280
[m-orphan-services]: https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/apps.sh#L1424-L1426
[m-orphan-call]: https://github.com/tw93/Mole/blob/V1.77.0/bin/clean.sh#L2051-L2054
[m-formula]: https://formulae.brew.sh/formula/mole
[m-menu]: https://github.com/tw93/Mole/blob/V1.77.0/mole#L255-L287
[m-analyze-alt]: https://github.com/tw93/Mole/blob/V1.77.0/cmd/analyze/view.go#L20
[m-status-alt]: https://github.com/tw93/Mole/blob/V1.77.0/cmd/status/main.go#L205
[m-alt-lists]: https://github.com/tw93/Mole/blob/V1.77.0/lib/ui/menu_paginated.sh#L7-L12
[m-purge-list]: https://github.com/tw93/Mole/blob/V1.77.0/bin/purge.sh#L119
[m-launchers]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L476-L497
[m-agents]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L46-L58
[m-snapshots]: https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/snapshots.sh#L1-L3
[m-features]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L21-L28
[m-analyze]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L290-L292
[m-optimize]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L256-L258
[m-status]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L311-L313
[m-slim]: https://github.com/tw93/Mole/blob/V1.77.0/README.md#L472-L474

[p-rm]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/core_modules.py#L114-L153
[p-trash]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/default_modules.py#L8-L12
[p-options]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/README.md#L104-L125
[p-config]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/config.py#L161-L199
[p-first-run]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/config.py#L44-L77
[p-prompt]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/core_modules.py#L22-L53
[p-dry]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/main.py#L70-L99
[p-main]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/main.py#L31-L50
[p-tool-clean]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/default_modules.py#L311-L377
[p-run]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/main.py#L52-L102
[p-formula]: https://formulae.brew.sh/formula/mac-cleanup-py
[p-sudo]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/default_modules.py#L420-L430
[p-errors]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/utils.py#L8-L29
[p-size]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/core.py#L154-L190
[p-brew]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/default_modules.py#L246-L263
[p-install]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/README.md#L76-L88
[p-pyproject]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/pyproject.toml#L1-L35
[p-license]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/LICENSE
[p-modules]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/README.md#L23-L74
[p-docker]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/default_modules.py#L275-L299
[p-simulators]: https://github.com/mac-cleanup/mac-cleanup-py/blob/3.4.0/mac_cleanup/default_modules.py#L85-L96
