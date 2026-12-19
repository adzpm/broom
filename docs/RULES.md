# Rules

**System junk**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `user-caches` | safe | for good | Per-application caches in ~/Library/Caches. Applications rebuild them when needed. |
| `electron-caches` | safe | for good | Caches of Electron applications (Slack, VS Code, Discord and others) in ~/Library/Application Support: downloaded pages and images, compiled scripts, graphics shaders, and the extension packages VS Code downloaded. Applications rebuild them, or download them again, when needed. |
| `user-logs` | safe | for good | Log files applications wrote to ~/Library/Logs. |
| `crash-reports` | safe | for good | Reports written when an application crashed or hung. Useful only while investigating that crash. |
| `trash` | caution | for good | Everything in the Trash of your home volume. |
| `dot-cache` | safe, every entry `check first` | to Trash | Folders and files command-line tools keep in ~/.cache. broom cannot tell which hold only a cache: each one is listed for you to check, and goes to the Trash. |

**Browsers**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `safari-cache` | safe | for good | Copies of pages, images and scripts Safari keeps to load sites faster. |
| `safari-history` | caution | for good | The list of pages visited in Safari's default profile: History.db in ~/Library/Safari, with its -wal, -shm and -lock files. Bookmarks, the Reading List, passwords and extensions stay. |
| `safari-cookies` | caution | for good | Cookies of Safari's default profile: Cookies.binarycookies in Safari's container. |
| `chrome-cache` | safe | for good | Copies of pages, images and scripts Chrome keeps to load sites faster. |
| `chrome-history` | caution | for good | The list of pages visited in every Chrome profile. |
| `chrome-cookies` | caution | for good | Cookies of every Chrome profile. |
| `chrome-sessions` | caution | for good | Open windows and tabs Chrome saved to restore them. |
| `edge-cache` | safe | for good | Copies of pages, images and scripts Edge keeps to load sites faster. |
| `edge-history` | caution | for good | The list of pages visited in every Edge profile. |
| `edge-cookies` | caution | for good | Cookies of every Edge profile. |
| `edge-sessions` | caution | for good | Open windows and tabs Edge saved to restore them. |
| `brave-cache` | safe | for good | Copies of pages, images and scripts Brave keeps to load sites faster. |
| `brave-history` | caution | for good | The list of pages visited in every Brave profile. |
| `brave-cookies` | caution | for good | Cookies of every Brave profile. |
| `brave-sessions` | caution | for good | Open windows and tabs Brave saved to restore them. |
| `arc-cache` | safe | for good | Copies of pages, images and scripts Arc keeps to load sites faster. |
| `arc-history` | caution | for good | The list of pages visited in every Arc profile. |
| `arc-cookies` | caution | for good | Cookies of every Arc profile. |
| `arc-sessions` | caution | for good | Open windows and tabs Arc saved to restore them. |
| `vivaldi-cache` | safe | for good | Copies of pages, images and scripts Vivaldi keeps to load sites faster. |
| `vivaldi-history` | caution | for good | The list of pages visited in every Vivaldi profile. |
| `vivaldi-cookies` | caution | for good | Cookies of every Vivaldi profile. |
| `vivaldi-sessions` | caution | for good | Open windows and tabs Vivaldi saved to restore them. |
| `chromium-cache` | safe | for good | Copies of pages, images and scripts Chromium keeps to load sites faster. |
| `chromium-history` | caution | for good | The list of pages visited in every Chromium profile. |
| `chromium-cookies` | caution | for good | Cookies of every Chromium profile. |
| `chromium-sessions` | caution | for good | Open windows and tabs Chromium saved to restore them. |
| `firefox-cache` | safe | for good | Copies of pages, images and scripts Firefox keeps to load sites faster. |
| `firefox-cookies` | caution | for good | Cookies of every Firefox profile. |
| `firefox-sessions` | caution | for good | Open windows and tabs Firefox saved to restore them. |

**Developer**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `xcode-derived-data` | safe | for good | Build products, indexes and logs of Xcode projects. The next build recreates them. |
| `xcode-device-support` | safe | for good | Debug symbols copied from connected devices, a folder per version of their system. Xcode copies them again when a device connects. The two newest versions of each kind of device are listed and not selected: copying them again takes minutes. |
| `xcode-archives` | caution | to Trash | Archived builds of your applications, kept by the Xcode Organizer. |
| `simulator-caches` | safe | for good | Caches of the iOS Simulator runtimes. |
| `simulator-unavailable` | caution | to Trash | Simulator devices whose runtime is not installed: they cannot boot. Read from disk; then simctl forgets each, so that Xcode no longer lists it. |
| `simulator-devices` | caution | to Trash | Every other simulator device, with what apps keep in it and when it last booted. Read from disk; a device that is not shut down stays. Then simctl forgets each. |
| `simulator-runtimes` | listed only | nothing | Simulator runtimes, read from disk, with the devices that use each and the command to remove one yourself. |
| `homebrew-cache` | safe | for good | Downloaded bottles and source archives. Homebrew downloads them again when needed. |
| `npm-cache` | safe | for good | Downloaded packages and npm logs, which npm downloads or writes again when needed. The packages of the commands npx runs are listed and not selected: a command started with npx runs from them. |
| `pnpm-cache` | safe | for good | Package metadata cached by pnpm, which it fetches again when needed. The packages of the commands pnpm dlx runs are listed and not selected: a command started with pnpm dlx runs from them. |
| `pip-cache` | safe | for good | Wheels and downloads cached by pip. pip downloads them again when needed. |
| `go-build-cache` | safe | for good | Compiled packages and test results. The next build recompiles what it needs. |
| `go-module-cache` | caution | for good | Source code of every Go module downloaded so far. |
| `gradle-cache` | safe | for good | Build caches of Gradle, which it makes again when needed: compiled build scripts, transformed and instrumented libraries, the local build cache. Its dependency cache (modules-2) is listed and not selected: the next build would download every dependency again. |
| `maven-repository` | caution | to Trash | Artifacts Maven downloaded or installed into ~/.m2/repository. |
| `cocoapods-cache` | safe | for good | Downloaded pods. CocoaPods downloads them again on the next install. |
| `cargo-registry-cache` | safe | for good | Downloaded crate archives and their unpacked sources. Cargo unpacks the sources again from the archives, without a download. The archives are listed and not selected: Cargo downloads a missing one again. |
| `jetbrains-caches` | safe | for good | The index and tmp folders of JetBrains IDEs: search indexes and temporary files. An IDE builds its indexes again on the next start, which takes a while. Nothing else of the IDE is touched: its file system cache and Local History stay. |
| `jetbrains-logs` | safe | for good | Log files of JetBrains IDEs. |
| `android-studio-caches` | safe | for good | The index and tmp folders of Android Studio: search indexes and temporary files. It builds its indexes again on the next start, which takes a while. Nothing else of the IDE is touched: its file system cache and Local History stay. |
| `docker-build-cache` | safe | by Docker | One entry: the records of the build cache no build uses and no image shares, pruned by their IDs. The next build makes them again. |
| `docker-dangling-images` | safe | by Docker | Images without a name that no container uses and no other image is built on, removed by ID, never forced, one at a time: one left without a name by an image that went is listed at the next scan. |
| `docker-unused-images` | caution | by Docker | Images no container uses, one by one, by ID or by every tag. Docker pulls or builds them again when needed. |
| `docker-stopped-containers` | listed only | nothing | Containers that are not running, with the command to remove them yourself. |
| `docker-volumes` | listed only | nothing | Volumes no container uses, with the command to remove them yourself. |

**Local AI models**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `ollama-models` | listed only | nothing | The folder where Ollama keeps its models, listed with its size and the number of models. broom does not remove them: Ollama does, with ollama rm. |
| `lmstudio-models` | caution | to Trash | Models LM Studio downloaded, one folder per model, in ~/.lmstudio/models and, from older versions, ~/.cache/lm-studio/models. |
| `huggingface-models` | caution | to Trash | Models in the cache of the Hugging Face hub, which Transformers, MLX and other tools share: one folder per model, with every revision of it. Links inside are moved with the folder, never followed. |
| `gpt4all-models` | caution | to Trash | Model files (.gguf) GPT4All downloaded to its folder in ~/Library/Application Support. |

**Other**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `ios-backups` | caution | to Trash | Backups of iPhone and iPad made by Finder on this Mac. |
| `device-firmware` | safe | for good | Software images (.ipsw) Finder or Apple Configurator downloaded to update or restore an iPhone or iPad. They are downloaded again when a device needs one. |
| `macos-installers` | caution | to Trash | Apple's installers of macOS in /Applications (Install macOS …), recognized by their bundle identifier. Apple offers an installer for download again. |

**Duplicates** (`--module dupes`)

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `dupes-files` | caution | to Trash | Files with exactly the same content as another file, which stays where it is. |

**Project artifacts** (`--module artifacts`, see [Project artifacts](ARTIFACTS.md))

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `artifacts-dependencies` | caution | to Trash | Packages a package manager installed into a project: node_modules, Pods, vendor, virtual environments. |
| `artifacts-build` | caution | to Trash | What a build or a tool made inside a project: target, build, dist, .next, __pycache__. |

**Disk usage** (`--module diskusage`)

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `diskusage-trash` | caution | to Trash | A file or folder you chose in the disk usage view. |
| `diskusage-snapshots` | caution | for good | A local snapshot of Time Machine you chose on the page of a volume, removed with tmutil. It does not go to the Trash, and `broom undo` cannot bring it back. |

Rules over data that regenerates remove it permanently. The rules over
data that does not come back (`xcode-archives`, `maven-repository`,
`ios-backups`, the models of LM Studio, the hub and GPT4All, the macOS
installers and the simulator devices) move it to the Trash, and
so does `dot-cache`, whose entries nobody can vouch for.

A model, an installer and an entry of `~/.cache` are each a judgment of
their own: nothing of them is preselected, naming their rule with
`--rule` takes nothing (and says how to take one), and `broom clean`
takes them only as paths named with `--path`. Ollama's folder is listed
only, and taken neither way.

Docker's objects are not files broom can move: the Docker daemon of this
Mac removes them, by the request the confirmation shows, and nothing
brings them back. broom does that only for what a build or a pull makes
again, and only lists the rest; it lists simulator runtimes and does not
remove them. Images and devices are never preselected; naming their rule
takes nothing, and they go from the command line only when named with
`--path`. See
[Docker and Xcode simulators](DOCKER-AND-SIMULATORS.md).

A local Time Machine snapshot cannot go to the Trash either:
`diskusage-snapshots` removes for good, with tmutil, only what you
select or name, and says so first (see
[Removing snapshots](DISK-USAGE.md#removing-snapshots)).

In `~/Library/Caches` broom preselects only folders named like an
application's bundle identifier (`com.example.app`), and not those of the
table in [What is listed and not selected](#what-is-listed-and-not-selected). Other folders are
listed with `check first` and left for you to decide; a few that are known
not to be caches (Poetry's virtual environments, Deno's storage, browsers
installed by Playwright and Cypress) are never listed. A folder there that
broom cannot open (one of root's, or one macOS protects) is listed as
`no access`, and one with such a folder inside as `partly readable`; one
of root's that it can read (a command run with `sudo` makes them) is
listed as `another user's`, since what it holds cannot be removed. None
of them is preselected. A cache of a macOS service that macOS closes is
listed as in use by macOS, as when it can be read.

## What is listed and not selected

A rule over junk may still find an entry that is not junk, or one whose
removal costs something you would notice. Such an entry is listed with a
note that says what it holds and what removing it costs, and is held
back the way an entry of a caution rule is: it is never preselected,
neither `--rule` nor `--include-running` takes it, and it goes only when
you check it in the interface.

| Rule | Entry | What it holds, and why it stays | Source |
|---|---|---|---|
| `user-caches` | `org.R-project.R` | Files of R packages, and the global package cache of renv, which the library of every renv project links to: removed, those projects break until renv installs each package again, downloading or compiling it. | renv's default cache path on macOS, [R/paths.R](https://github.com/rstudio/renv/blob/main/R/paths.R); "renv will just add a link from the project library to the global cache", [Introduction to renv](https://rstudio.github.io/renv/articles/renv.html) |
| `user-caches` | `com.spotify.client` | Music and podcasts downloaded to play offline can be kept with Spotify's cache: removed, they have to be downloaded again. | Spotify asks to "turn off any cache clearing" apps when downloads fail, [Listen offline](https://support.spotify.com/us/article/listen-offline/) |
| `user-caches` | `org.Zellij-Contributors.Zellij` | The sessions Zellij can bring back after they ended, and the permissions given to its plugins (`permissions.kdl`). | `ZELLIJ_CACHE_DIR`, `ZELLIJ_SESSION_INFO_CACHE_DIR`, `ZELLIJ_PLUGIN_PERMISSIONS_CACHE`, [zellij-utils/src/consts.rs](https://github.com/zellij-org/zellij/blob/main/zellij-utils/src/consts.rs) |
| `user-caches`, `electron-caches` | the caches of password managers, VPN and proxy clients, tools that run containers or virtual machines, and launchers | **Held back out of caution, not for a known loss**: see [Held back out of caution](#held-back-out-of-caution). | |
| `xcode-device-support` | the two newest folders of each `* DeviceSupport` | The symbols of the system a connected device ran last, which Xcode copies again from the device at its next connection, in minutes. Older versions are selected as before. Newest is the folder that changed last (Xcode makes it when it copies); of folders of the same time, the one of the higher system version, compared as versions (10.2 after 9.3). A DeviceSupport folder that cannot be read keeps every version. | Mole keeps the two newest too (`clean_xcode_device_support`, [dev.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/dev.sh#L2841-L2844)) |
| `cargo-registry-cache` | the folders of `~/.cargo/registry/cache` | The crate archives Cargo downloaded. Without one, Cargo downloads the crate again, even when its sources are still unpacked, and builds fail offline. The unpacked sources in `~/.cargo/registry/src` stay selected: a crate whose sources are gone is unpacked again from its archive, without a download. Cargo 1.88 and later remove what goes unused themselves. | `download`, [registry/download.rs](https://github.com/rust-lang/cargo/blob/8bb896a712175641ccf8fe9d10791d092b39b883/src/sources/registry/download.rs#L25-L82) (an archive that is there is ready, any other is downloaded); `unpack_package`, [registry/mod.rs](https://github.com/rust-lang/cargo/blob/8bb896a712175641ccf8fe9d10791d092b39b883/src/sources/registry/mod.rs#L556-L600) (sources marked `.cargo-ok` are used, others are unpacked from the archive) |
| `gradle-cache` | `modules-*` | Gradle's dependency cache: what it downloaded, which every build reads from there. Removed, the next build of each project downloads it all again, and fails offline. Gradle removes what goes unused for 30 days itself. Everything else in `~/.gradle/caches` Gradle makes itself, and stays selected. | [Gradle-managed directories](https://docs.gradle.org/current/userguide/directory_layout.html): `modules-2` holds "downloaded module dependencies"; version caches "are recreated on first use", the build cache and transforms are made locally |
| `npm-cache` | `_npx` | The packages of the commands npx runs: a command started with npx (a language server, an MCP server) runs from them, and can fail when they go while it runs. npx installs them again the next time. | "the package will be installed to a folder in the npm cache", [npm exec](https://docs.npmjs.com/cli/v11/commands/npm-exec) |
| `pnpm-cache` | `dlx` | The same for `pnpm dlx`. | `dlx-cache-max-age`, [pnpm settings](https://pnpm.io/settings#dlxcachemaxage) |

The rule over application caches selects a folder named like an
application (`com.example.app`) when that application does not run:
macOS asks applications to keep in `~/Library/Caches` only what they can
make again ([File System Programming Guide](https://developer.apple.com/library/archive/documentation/FileManagement/Conceptual/FileSystemProgrammingGuide/MacOSXDirectories/MacOSXDirectories.html):
"cached data that can be regenerated as needed. Apps should never rely on
the existence of cache files"). The folders of the table are those known
to break that rule. The others are taken on trust: an application that
keeps something it cannot make again in its cache folder, and is not in
the table, loses it.


### Held back out of caution

The caches of four kinds of applications are listed and not selected,
wherever they are: password managers and authenticators, VPN and proxy
clients, tools that run containers or virtual machines, and launchers.
Not for a known loss: their makers do not document what they keep in
their caches, and a mistake with any of them (a password manager, the
network connection, a virtual machine) would cost more than the little
space the caches take.

In `~/Library/Caches` other cleaners keep them out the same way: Mole
matches these applications by bundle identifier, in
`should_protect_data` and `DATA_PROTECTED_BUNDLES`
([app_protection.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection.sh),
[app_protection_data.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh)).
The Chromium caches in their data folders are another matter: Mole's
generic pass over `~/Library/Application Support`,
`clean_application_support_logs`
([user.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/user.sh#L2969-L3060)),
takes `Code Cache`, `GPUCache` and the others of every folder whose name
its lists do not match. Of the data folders below its lists match only
`OpenVPN Connect`, `Mullvad VPN` and `mihomo-party`, and Mole takes
mihomo-party's caches all the same, in a step of its own that names them
([app_caches.sh](https://github.com/tw93/Mole/blob/V1.77.0/lib/clean/app_caches.sh#L2299-L2308)).
Holding those caches back is
broom's own caution, for the same reason and to treat each application's
caches alike, not the practice of other cleaners.

One table, `keptApps` in `internal/modules/junk/keep.go`, serves two
rules, so that they cannot disagree:

- `user-caches` holds back a folder of `~/Library/Caches` named like the
  application's bundle identifier (the pattern below, matched whole,
  ignoring the letter case);
- `electron-caches` holds back the Chromium caches (`Cache/Cache_Data`,
  `Code Cache`, `GPUCache` and the others of
  [Caches in Application Support](#caches-in-application-support)) in the
  data folder of an application of the table that is built on Electron,
  and in its partitions. These are Chromium's documented caches, which
  it makes again, and the note says so: they are held back for the same
  caution, not because they hold anything else. The application is
  known by the name of its data folder alone, matched whole (ignoring
  the letter case): `Docker` or `Docker Desktop Helper` is not `Docker
  Desktop`. A data folder carries no bundle identifier that the rule
  could read while the application is closed, so the name comes from
  the application's own source where it is public (its Electron
  `productName`, which names `app.getPath("userData")`), and otherwise
  from the `zap` stanza of its Homebrew cask, which names the folders
  the application leaves.

An application not built on Electron has no data folder in the table.
One built on Electron whose data folder is not named by a public source,
or that keeps it deeper than one level (as Rancher Desktop does now) or
outside Application Support, is not held back there: the rule does not
know the folder, or does not look into those places.

| Kind | Application | Bundle identifier (`user-caches`) | Its source | Data folder (`electron-caches`) | Its source |
|---|---|---|---|---|---|
| Password managers and authenticators | 1Password | `com.1password.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — | 1Password 8 keeps its data, and so its Chromium caches, in its group container, `~/Library/Group Containers/2BUA8C4S2C.com.1password` ([1Password's SSH agent docs](https://developer.1password.com/docs/ssh/get-started/) use that container; a 1Password founder's [opbookmarks](https://github.com/dteare/opbookmarks/blob/5f17b64f8f050ccacc0b01386dc08ff544c5ff48/src/main.rs#L79) reads its `Library/Application Support/1Password/Data`), where the rule does not look: there is nothing to hold back |
| Password managers and authenticators | 1Password 7 | `com.agilebits.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Password managers and authenticators | LastPass | `com.lastpass.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Password managers and authenticators | Dashlane | `com.dashlane.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Password managers and authenticators | Bitwarden | `com.bitwarden.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh); the bundle: `com.bitwarden.desktop`, [cask bitwarden](https://formulae.brew.sh/cask/bitwarden) `quit` | `Bitwarden` | `productName`, [electron-builder.json](https://github.com/bitwarden/clients/blob/f16227fe3714f06768fb207ef7f40ba87412cb35/apps/desktop/electron-builder.json#L6) |
| Password managers and authenticators | KeePassXC | `org.keepassxc.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Password managers and authenticators | Authy | `com.authy.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Password managers and authenticators | Yubico Authenticator | `com.yubico.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Password managers and authenticators | Proton Pass | `me.proton.pass.*` | [cask proton-pass](https://formulae.brew.sh/cask/proton-pass); the bundle: `me.proton.pass.electron`, the cask's `zap` | `Proton Pass` | `productName`, [package.json](https://github.com/ProtonMail/WebClients/blob/c11609448d30d8e414ec61d45c1ebfec99d2703e/applications/pass-desktop/package.json#L94) |
| Password managers and authenticators | NordPass | `com.nordsec.nordpass*` | [cask nordpass](https://formulae.brew.sh/cask/nordpass); the bundle: `com.nordsec.nordpass`, the cask's `quit` | `NordPass` | [cask nordpass](https://formulae.brew.sh/cask/nordpass) `zap` (closed source) |
| Password managers and authenticators | Enpass | `in.sinew.Enpass*` | [cask enpass](https://formulae.brew.sh/cask/enpass) | — |  |
| Password managers and authenticators | Keeper | `com.keepersecurity.*` | [cask keeper-password-manager](https://formulae.brew.sh/cask/keeper-password-manager); the bundle: `com.keepersecurity.passwordmanager`, the cask's `zap` | `Keeper Password Manager` | [cask keeper-password-manager](https://formulae.brew.sh/cask/keeper-password-manager) `zap` (closed source) |
| Password managers and authenticators | MacPass | `com.hicknhacksoftware.MacPass` | [cask macpass](https://formulae.brew.sh/cask/macpass) | — |  |
| Password managers and authenticators | KeeWeb | `net.antelle.keeweb` | `appBundleId`, [Gruntfile.js](https://github.com/keeweb/keeweb/blob/ad7891de92cf666400a6b4c859eeb731b0f68761/Gruntfile.js#L398) | `KeeWeb` | `name`, [desktop/package.json](https://github.com/keeweb/keeweb/blob/ad7891de92cf666400a6b4c859eeb731b0f68761/desktop/package.json#L2); [cask keeweb](https://formulae.brew.sh/cask/keeweb) `zap` |
| Password managers and authenticators | Buttercup | `pw.buttercup.desktop` | `appId`, [package.json](https://github.com/buttercup/buttercup-desktop/blob/cb98fe711b555fb1b0e3f7ffdc3a85cd844d7307/package.json#L68) | `Buttercup` | `name`, [package.json](https://github.com/buttercup/buttercup-desktop/blob/cb98fe711b555fb1b0e3f7ffdc3a85cd844d7307/package.json#L2); [cask buttercup](https://formulae.brew.sh/cask/buttercup) `zap` |
| VPN and proxy clients | Tailscale | `*tailscale*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | WireGuard | `*wireguard*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | ZeroTier | `*zerotier*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | Cloudflare WARP | `*1dot1dot1dot1*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | NordVPN | `*nordvpn*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | ExpressVPN | `*expressvpn*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | Proton VPN | `*protonvpn*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | Surfshark | `*surfshark*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | Windscribe | `*windscribe*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | Mullvad VPN | `*mullvad*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh); the bundle: `net.mullvad.vpn`, [cask mullvad-vpn](https://formulae.brew.sh/cask/mullvad-vpn) `quit` | `Mullvad VPN` | `productName`, [package.json](https://github.com/mullvad/mullvadvpn-app/blob/08618b4407b05afb4e7dc5bf6361171505aef56d/desktop/packages/mullvad-vpn/package.json#L4) |
| VPN and proxy clients | Private Internet Access | `*privateinternetaccess*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | OpenVPN Connect | `*openvpn*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh); the bundle: `org.openvpn.client.app`, [cask openvpn-connect](https://formulae.brew.sh/cask/openvpn-connect) `quit` | `OpenVPN Connect` | [cask openvpn-connect](https://formulae.brew.sh/cask/openvpn-connect) `zap` (closed source) |
| VPN and proxy clients | Amnezia | `org.amnezia.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | Surge | `com.nssurge.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | Clash | `com.clash.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | ClashX | `com.west2online.ClashX*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | Clash Verge | `*clash-verge*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | V2Ray clients | `*v2ray*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | sing-box | `*sing-box*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | ShadowsocksX | `com.qiuyuzhou.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| VPN and proxy clients | Tunnelblick | `net.tunnelblick.*` | [cask tunnelblick](https://formulae.brew.sh/cask/tunnelblick) | — |  |
| VPN and proxy clients | Viscosity | `com.viscosityvpn.*` | [cask viscosity](https://formulae.brew.sh/cask/viscosity) | — |  |
| VPN and proxy clients | Cisco Secure Client | `com.cisco.secureclient.*` | [Cisco's code](https://github.com/cisco-ai-defense/defenseclaw/blob/8142d1cee0b7fde99797c3f5519d8f7c55c7f684/internal/config/managed.go) | — |  |
| VPN and proxy clients | GlobalProtect | `com.paloaltonetworks.GlobalProtect*` | [Microsoft's Intune profile](https://github.com/microsoft/shell-intune-samples/blob/a4f5eeaefe395fb36c70ea41823dabac94fa4db2/macOS/Custom%20Profiles/GlobalProtect/GlobalProtect%20Enforcer/GlobalProtectEnforcer.mobileconfig) | — |  |
| VPN and proxy clients | Clash Party (mihomo-party) | `party.mihomo.*` | `appId`, [electron-builder.yml](https://github.com/mihomo-party-org/clash-party/blob/dac2888116770f1acc8de645ce1e39be8e2d534e/electron-builder.yml#L1); the bundle: `party.mihomo.app`, which electron-builder, its macOS build, takes from that `appId` | `mihomo-party` | `name`, [package.json](https://github.com/mihomo-party-org/clash-party/blob/dac2888116770f1acc8de645ce1e39be8e2d534e/package.json#L2); [cask clash-party](https://formulae.brew.sh/cask/clash-party) `zap`. Current versions move their Chromium caches into `mihomo-party/cache` ([dirs.ts](https://github.com/mihomo-party-org/clash-party/blob/dac2888116770f1acc8de645ce1e39be8e2d534e/src/main/utils/dirs.ts#L30-L68)), two levels down, where the rule does not look |
| VPN and proxy clients | IVPN | `net.ivpn.*` | [cask ivpn](https://formulae.brew.sh/cask/ivpn) `quit` (`net.ivpn.client.IVPN`) | `IVPN` | `productName`, [ui/package.json](https://github.com/ivpn/desktop-app/blob/e9f49b8e0b3f8e77c71f06214454b5d17af52808/ui/package.json#L4) |
| VPN and proxy clients | Pritunl Client | `com.electron.pritunl` | its macOS build calls `@electron/packager` with the name `Pritunl` and no `appBundleId` ([client/package.js](https://github.com/pritunl/pritunl-client-electron/blob/8cd3c77cf5271b9c93c237b8a3a874c63cb53603/client/package.js#L11-L14)), so the bundle gets packager's default, `com.electron.` and the name in lower case ([mac.ts](https://github.com/electron/packager/blob/319389d106ea82806a8bd4c5fa67804ae806b143/src/mac.ts#L222)); [cask pritunl](https://formulae.brew.sh/cask/pritunl) signals and zaps `com.electron.pritunl`. (The `appId` in package.json's `build` section is electron-builder's, which the macOS build does not use.) | `pritunl` | `name` (the application's name, as Electron reads it), [client/package.json](https://github.com/pritunl/pritunl-client-electron/blob/8cd3c77cf5271b9c93c237b8a3a874c63cb53603/client/package.json#L2); [cask pritunl](https://formulae.brew.sh/cask/pritunl) `zap` |
| Containers and virtual machines | Docker Desktop | `com.docker.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh); the bundle: `com.docker.docker`, [cask docker-desktop](https://formulae.brew.sh/cask/docker-desktop) `quit` | `Docker Desktop` | [cask docker-desktop](https://formulae.brew.sh/cask/docker-desktop) `zap` (closed source) |
| Containers and virtual machines | OrbStack | `dev.orbstack.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Containers and virtual machines | OrbStack (earlier) | `dev.kdrag0n.MacVirt` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Containers and virtual machines | UTM | `com.utmapp.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Containers and virtual machines | VMware Fusion | `com.vmware.fusion` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Containers and virtual machines | Parallels Desktop | `com.parallels.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Containers and virtual machines | VirtualBox | `org.virtualbox.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Containers and virtual machines | Rancher Desktop | `io.rancherdesktop.*` | [cask rancher](https://formulae.brew.sh/cask/rancher); the bundle: `io.rancherdesktop.app`, the cask's `quit` | `Rancher Desktop` | `OldUserData`, [paths_darwin.go](https://github.com/rancher-sandbox/rancher-desktop/blob/a33b8765d418baaadfb1ea300193af786b0119bc/src/go/rdctl/pkg/paths/paths_darwin.go#L47): the data folder of earlier versions; current ones keep it in `rancher-desktop/electron` ([background.ts](https://github.com/rancher-sandbox/rancher-desktop/blob/a33b8765d418baaadfb1ea300193af786b0119bc/background.ts#L67)), two levels down, where the rule does not look |
| Containers and virtual machines | Podman Desktop | `io.podmandesktop.*` | [cask podman-desktop](https://formulae.brew.sh/cask/podman-desktop); the bundle: `io.podmandesktop.PodmanDesktop`, the cask's `quit` | `Podman Desktop` | `name`, [product.json](https://github.com/containers/podman-desktop/blob/4ac90a5dae9241d2ee5628deb2f0e28c39e4c215/product.json#L3), the `productName` of its build |
| Containers and virtual machines | VirtualBuddy | `codes.rambo.VirtualBuddy` | [cask virtualbuddy](https://formulae.brew.sh/cask/virtualbuddy) | — |  |
| Launchers | Raycast | `com.raycast.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Launchers | Raycast (new) | `com.raycast-x.*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Launchers | Alfred | `com.runningwithcrayons.Alfred*` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Launchers | Quicksilver | `com.blacktree.Quicksilver` | [Mole](https://github.com/tw93/Mole/blob/V1.77.0/lib/core/app_protection_data.sh) | — |  |
| Launchers | LaunchBar | `at.obdev.LaunchBar` | [cask launchbar](https://formulae.brew.sh/cask/launchbar) | — |  |

## In use

An entry is in use, and not selected for you, when the application it
belongs to runs (by its name, its bundle identifier, or a lock it keeps),
or when a process of yours holds it open, or a file in it, whatever the
process is. A log that a background agent keeps writing, a cache a
command-line program holds open, a socket a daemon listens on in its
cache folder, the shared cache a booted simulator maps: none is named
after an application that runs, and each is in use. Removed, a file that
is open goes from its folder and not from the disk: the process keeps
writing into it unseen, or fails when it looks for the next file it
expects there.

Every rule that removes for good asks this, once a scan: lsof lists the
files your processes hold open (`lsof -u <you>`; without administrator
rights it sees your processes, not those of root). What broom itself and
the lsof it started hold open, or work in, counts for nobody: broom
started from inside a cache folder does not keep that folder. A name
lsof prints escaped (one with a line feed, a tab or a backslash) is read
back to the name it is. Right before the
confirmation broom asks again, for what you checked, and right before
each entry goes the engine asks once more (an answer stands for a
second, so that a clean of many entries does not ask once an entry). An
entry that turned open since is left. When lsof cannot be asked, any
entry may be open: nothing that goes for good is selected, each is
marked `open files unknown`, and the scan says so once, as a warning
(in `warnings` of `broom scan --json`, and printed by `scan` and
`clean`). A `clean` that was asked for such an entry (not `--dry-run`,
not `--include-running`) then ends with an error after what it could take,
as described in [Command line](COMMAND-LINE.md). An entry the scan said was in use, and that you checked yourself
(or took with `--include-running`), goes all the same, as before.
Safari's history and cookies ask lsof about their own files instead.

### What macOS only reads

Some programs of macOS open a file only to read it, on their own, at any
moment and most of all right after the file is written or downloaded:
Spotlight's importer (`mdworker_shared`, `mdworker` before macOS 10.13)
reads it to index it, Quick Look's thumbnail makers
(`com.apple.quicklook.ThumbnailsAgent`, `QuickLookSatellite`,
`quicklookd`) to draw its icon. Such a reader loses nothing when the file
goes: it reads, and stops, and reads the file again wherever it is next.
Counted as "in use", it made a file you named refused at random ("in use
by mdworker_shared") and an entry of a plain scan silently not selected,
whenever an indexer happened to be reading it. So a file or a folder
that only these readers hold open is not in use, in every check of open
files: the junk rules that remove for good, large and old files, and
project artifacts, at the scan, before the confirmation and right before
the removal, for good or to the Trash alike (either way the reader keeps
reading what it opened, and loses nothing).

A reader is told by the program it runs, not by its name: of each
process lsof lists the files mapped in it, and first the program the
kernel loaded (its first `txt` entry), where the command name of `ps` is
its `argv[0]`, which any program sets as it likes. The program must
be one of the names above and lie in `/System/Library/Frameworks`,
`/System/Library/PrivateFrameworks` or `/System/Library/CoreServices`, on
the sealed system volume that only an update of macOS writes (not below
a firmlink to the data volume, nor reached through
`/System/Volumes/Data`). A program of the same name anywhere else, and a
process that calls itself so, still holds what it opens. Reading the
program takes no other command, only one more field of the lsof broom
already runs; on GitHub's macOS runners it added no measurable time to
lsof, and about a hundredth of a second to a scan.

Still in use, and so a refusal that names one of them is expected:

- Quick Look's previewer (`QuickLookUIService`), which holds a file while
  you have its preview on screen, something you are doing;
- XProtect's scanning service, which scans a download as you, and whose
  program lies in `/Library/Apple`, protected but not on the sealed
  volume: the rule's places do not include it;
- `mediaanalysisd` and `photoanalysisd`, which read photos and videos to
  analyse them: no case of theirs refusing a file has been seen, and a
  reader is added only on such evidence;
- the iCloud and File Provider agents (`bird`, `cloudd`,
  `fileproviderd`), which do not only read: they download, evict and
  upload, and what they hold may change under them;
- everything that is not macOS's (antivirus, sync and backup clients),
  which cannot be told by where it lives.

Spotlight's servers (`mds`, `mds_stores`) and Time Machine (`backupd`)
run as root, and the lsof of your processes never sees them.

## Caches in Application Support

An Electron application (Slack, VS Code, Discord, Notion, Figma, Postman,
Cursor, and many more) is Chromium inside, and Chromium keeps its caches
where Electron keeps the application's data:
`~/Library/Application Support/<application>`. The same folder holds what
does not come back: cookies and the sign-in, Local Storage, IndexedDB,
Session Storage, the service workers, the application's own files. So
`electron-caches` takes only folders of exact names, and only in a folder
that Chromium's own files show to be a Chromium profile.

A folder is a profile when it holds the two files Chromium writes in
every profile, each a regular file of exactly its name
([chrome_constants.h](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/chrome/common/chrome_constants.h#L93-L109)):

- `Preferences`, in the folder itself, where Electron keeps it
  ([electron_browser_context.cc](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/electron_browser_context.cc#L456));
- `Network Persistent State`, in the folder itself or in its folder
  `Network` (a real folder, not a link to one). It is the network
  service's file, and goes where the network service keeps its data.
  Electron gives it `<profile>/Network`, with the profile folder itself
  as the place of the data before a migration, and asks for the
  migration on macOS only when Chromium's `TriggerNetworkDataMigration`
  is on
  ([network_context_service.cc](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/net/network_context_service.cc#L87-L93),
  [L27-L36](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/net/network_context_service.cc#L27-L36);
  Chrome does the same,
  [profile_network_context_service.cc](https://github.com/chromium/chromium/blob/c939902b6dafdbe4085a31c5703569f2efd56588/chrome/browser/net/profile_network_context_service.cc#L1405-L1409)).
  Without one, the data stays in the profile folder
  ([network_sandbox.cc](https://github.com/chromium/chromium/blob/0fa6d857316cddedd8ef2037a348a7be9e2a0105/content/browser/network_sandbox.cc#L515-L528),
  [network_sandbox_grant_result_helper.cc](https://github.com/chromium/chromium/blob/c939902b6dafdbe4085a31c5703569f2efd56588/content/browser/network_sandbox_grant_result_helper.cc#L72-L75)).
  The feature is off on macOS up to Chromium 160
  ([content_features.cc](https://github.com/chromium/chromium/blob/c939902b6dafdbe4085a31c5703569f2efd56588/content/public/common/content_features.cc#L1338-L1346),
  160.0.8195.45) and on from Chromium 161
  ([7aa44c3](https://github.com/chromium/chromium/commit/7aa44c332ed78288202b359620bdec50da3ea3fb);
  [content_features.cc](https://github.com/chromium/chromium/blob/0fa6d857316cddedd8ef2037a348a7be9e2a0105/content/public/common/content_features.cc#L1316-L1322),
  162.0.8224.0). A migration copies the network files into `Network`,
  writes `Network/NetworkDataMigrated`, and only then deletes the copies
  in the profile folder; a profile made after the change has them in
  `Network` only
  ([network_sandbox.cc](https://github.com/chromium/chromium/blob/0fa6d857316cddedd8ef2037a348a7be9e2a0105/content/browser/network_sandbox.cc#L584-L677)).
  Electron runs no field trials of Chromium's, only those given with
  `--force-fieldtrials`, and has no seed of variations
  ([`InitializeFieldTrials`, feature_list.cc](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/feature_list.cc#L130-L136)),
  so the default the feature is built with decides. So an Electron
  application keeps the file in the profile folder up to Chromium 160,
  in `Network` from an Electron built on Chromium 161, and in both
  while a migration runs or after one that stopped half way. An
  application may also switch the feature on or off itself (with
  `--enable-features` or `--disable-features`); the rule does not
  depend on it, since both places count. Each of these is recognized,
  and what is listed is the same in each. Which Chromium a given
  application runs is not something the rule knows or needs.

That nothing else holds a `Preferences` file beside a
`Network/Network Persistent State` is reasoning from the names, not
something a source proves: both are exact names of Chromium's, and the
second is the file of Chromium's network service, in the folder
Chromium names for it. So a folder with both is taken to be a profile
of Chromium, of a browser or of an application built on it. The file
counts nowhere else: not in a
`Network` that is a link, not as a folder or a link of that name, not
deeper in `Network` or anywhere else in the profile, and the marker
`NetworkDataMigrated` alone is no evidence. The rule never takes
`Network` or anything in it (cookies, `TransportSecurity`, `Trust
Tokens` move there too): none of the cache names is in it, and the
engine refuses any other name.

The rule looks at every folder directly in `~/Library/Application Support`
that is one, and at each folder in its
[`Partitions`](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/electron_browser_context.cc#L408)
that is one (the profiles of the application's other sessions). In a
profile it takes:

| Folder | What Chromium keeps there | Source |
|---|---|---|
| `Cache/Cache_Data` | The HTTP cache: pages, images, scripts. Only `Cache_Data`, never `Cache` itself | `kCacheDataDirectoryName`, [content/browser/network_service_instance_impl.h](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/content/browser/network_service_instance_impl.h#L38-L45); Electron puts the cache at `<profile>/Cache`, [network_context_service.cc](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/net/network_context_service.cc#L93-L95) |
| `Code Cache` | Compiled JavaScript and WebAssembly | [content/browser/storage_partition_impl.cc](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/content/browser/storage_partition_impl.cc#L1666-L1674) |
| `GPUCache`, `DawnWebGPUCache`, `DawnGraphiteCache`; `DawnCache` (the WebGPU cache's name before Chromium 124) | Compiled GPU programs | [gpu/ipc/common/gpu_disk_cache_type.cc](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/gpu/ipc/common/gpu_disk_cache_type.cc#L43-L53), and [before](https://github.com/chromium/chromium/blob/123.0.6312.0/gpu/ipc/common/gpu_disk_cache_type.cc#L35-L44) |

and in the application's data folder only (not in a partition):

| Folder | What is kept there | Source |
|---|---|---|
| `ShaderCache`, `GrShaderCache`, `GraphiteDawnCache`, `GPUPersistentCache` | Shaders the GPU process compiled | `ElectronBrowserClient::GetShaderDiskCacheDirectory` and its siblings, [electron_browser_client.cc](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/electron_browser_client.cc#L1368-L1382) |
| `CachedData` | VS Code's compiled code of its own scripts, a folder per release; VS Code removes the old ones itself | [src/mainImpl.ts](https://github.com/microsoft/vscode/blob/53e22f8aa5946d286eab3a97b26de88053d9d44e/src/mainImpl.ts#L667), [codeCacheCleaner.ts](https://github.com/microsoft/vscode/blob/53e22f8aa5946d286eab3a97b26de88053d9d44e/src/vs/code/electron-utility/sharedProcess/contrib/codeCacheCleaner.ts) |
| `CachedExtensionVSIXs` | The last extensions VS Code downloaded, twenty at most; it downloads one again when it needs it | [environmentService.ts](https://github.com/microsoft/vscode/blob/53e22f8aa5946d286eab3a97b26de88053d9d44e/src/vs/platform/environment/common/environmentService.ts#L126-L134), [extensionDownloader.ts](https://github.com/microsoft/vscode/blob/53e22f8aa5946d286eab3a97b26de88053d9d44e/src/vs/platform/extensionManagement/node/extensionDownloader.ts) |

The last two only in a data folder that also holds VS Code's `User`
folder (its settings): VS Code and the editors built on it (Cursor and
VSCodium, for example) keep them.

The HTTP cache, the code cache and the shader cache are what Chromium
itself clears as "Cached images and files"
([`DATA_TYPE_CACHE`](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/content/public/browser/browsing_data_remover.h#L89),
[what it clears](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/content/browser/browsing_data/browsing_data_remover_impl.cc#L464-L597)),
and Chromium makes each again when it finds it missing.

Left out on purpose:

- **`Service Worker/CacheStorage`** (and the rest of `Service Worker`):
  what a site or an application put there itself with the Cache API, often
  to work offline. Chromium counts it as site data with Local Storage and
  IndexedDB (`DATA_TYPE_DOM_STORAGE`, in
  [browsing_data_remover.h](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/content/public/browser/browsing_data_remover.h#L82-L85)),
  not as a cache, and clears it only with cookies and other site data.
  An application may work without it only after downloading it again, or
  not at all while offline.
- **`Crashpad/completed`**: reports of crashes, not a cache, and small;
  Crashpad prunes them itself.
- **A `Cache` folder without `Cache_Data`**: the HTTP cache of Chromium
  before 2021, and in any other application a folder of that name means
  nothing. Neither is told from the other by its name.
- **The folders of the browsers broom has rules for** (Chrome, Edge,
  Brave, Arc, Vivaldi, Chromium) are their rules' own, and the rule does
  not look into them. A browser keeps its HTTP cache and code cache in
  `~/Library/Caches` on a Mac, where its cache rule takes them, and in its
  profiles in Application Support only GPU and shader caches of a few
  megabytes, which no rule takes. Nothing in a browser's profile is
  selected by this rule: its history, cookies and sessions stay with their
  own rules, never selected for you.
- **A folder deeper than one level** (`Microsoft/Teams`): applications
  that keep their data there are not looked at.

A cache goes for good, as the caches in `~/Library/Caches` do, and is
selected for you unless its application runs, or is one of those
[held back out of caution](#held-back-out-of-caution). Whether it runs is told
two ways, and either is enough:

- **Chromium's lock.** While a Chromium application runs with a single
  instance, its process singleton keeps `SingletonLock` in the data
  folder: a symbolic link whose target is no file but
  `<host>-<process id>`
  ([chrome_constants.h](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/chrome/common/chrome_constants.h#L127-L128),
  [how it is made](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/chrome/browser/process_singleton_posix.cc#L1110-L1120),
  [how it is read](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/chrome/common/process_singleton_lock_posix.cc#L13-L46)).
  Chrome takes it always; an Electron application when it asks for a
  single instance
  ([`app.requestSingleInstanceLock`](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/shell/browser/api/electron_api_app.cc#L1117-L1148),
  built from Chromium's code on macOS,
  [BUILD.gn](https://github.com/electron/electron/blob/f7895cd80ff05e3611a9b13b8592bb89249b1e35/chromium_src/BUILD.gn#L150-L152)),
  which most do. The lock goes when the application quits. After a crash
  it stays, and Chromium's next start removes it when no process of that
  id runs
  ([process_singleton_posix.cc](https://github.com/chromium/chromium/blob/00454fc5d3a42cf4acc94a343ea2ad29cd515a35/chrome/browser/process_singleton_posix.cc#L909-L944)).
  broom reads the link's target, never follows it: when a process of that
  id runs, the data folder and its partitions are in use, by that
  process. A lock left by a crash whose process id now belongs to
  another process counts too, which errs toward in use. A lock taken on
  another host (a home folder shared over the network) counts as in use,
  as Chromium treats it. A lock of this host whose process is gone, a
  regular file of that name, or a link whose target is not
  `<host>-<process id>` says nothing.
- **The name.** The data folder is named after the application
  (`Slack`, `Code`, `discord`): while one of that name runs (ignoring the
  letter case), its caches are in use. Not every folder is named so
  (Discord PTB keeps `discordptb`): for those, the lock is what tells.

A cache in use is listed as such and not selected, and right before the
confirmation broom asks both again. Without the list of running
applications nothing of the rule is selected. An application that keeps
no lock and whose folder is named otherwise is not seen to run; a cache
of an application that runs can be selected by hand. Chromium rebuilds
it either way, but the application may misbehave until it is started
again.

Only real folders are entered and taken: a symbolic link in the place of
a data folder, of `Partitions` or of a partition, of a cache or of a
folder on the way to one is not followed, and one inside a cache goes as
a link. A file of a cache's name is not a cache. A data folder,
`Partitions` or `Cache` the scan cannot read is passed over; a cache it
cannot read is listed as `no access`, and cannot be selected. A cache on
another volume than Application Support, or below a folder that is, is
not listed: the engine would not remove it.

The engine refuses, under this rule, any name in Application Support but
the folders above, whatever a scan reports. Right before it removes one,
the rule looks again at what the scan looked at, and the engine refuses
the entry when it no longer holds: every folder on the way is a real
folder of exactly its listed name, the profile it is in still has both of
Chromium's files, the network file in either of its places (and so does
the data folder above a partition), and
VS Code's two folders still have `User` beside them. A dry run lists
what the names allow; that last look comes only at the removal. The
duplicate finder never keeps a copy in one of those caches, and still
searches the rest of Application Support when you choose a folder there.

## Safari

`safari-history` takes exactly `History.db`, `History.db-wal`,
`History.db-shm` and `History.db-lock` in `~/Library/Safari`;
`safari-cookies` takes exactly `Cookies.binarycookies` in
`~/Library/Containers/com.apple.Safari/Data/Library/Cookies`. Bookmarks
(`Bookmarks.plist`), the Reading List, passwords (in the keychain), tabs,
extensions, settings and the other databases next to the history
(`PerSitePreferences.db`, `CloudTabs.db`, `AutoFillCorrections.db`) are
other files, which the engine refuses under these rules. Both places are
protected by macOS: without Full Disk Access for the terminal they are
listed as `no access`, as the Safari cache is. Like the history and cookies
of the Chromium browsers, they go for good.

Both rules are about Safari's default profile. Where Safari keeps the
history and cookies of other profiles could not be seen on the Mac this was
written on (it has only the default one), and broom does not guess at paths:
their files are not taken.

In use means Safari itself runs (its own executable, or the application
known as `com.apple.Safari`), or a process holds the file open: broom asks
`lsof` at the scan and again right before each file goes. With Safari
closed, a helper that lives inside `Safari.app` (`SafariLinkExtension`) and
background agents (`SafariBookmarksSyncAgent`, `SafariLaunchAgent`) run all
the time; on the Mac this was written on, with Safari closed, none of them
held the history or the cookie file open (`lsof` listed nothing). What holds
them while Safari is open was not observed, so as not to open Safari: the
check by `lsof` covers whatever process it is. The Safari cache keeps the
wider match it always had.

Safari keeps the state of its iCloud sync of the history (the change token
of the server, the generation it last synced) and the removals it still has
to send to iCloud (`history_tombstones`) inside `History.db` itself. What
Safari does when it finds the file gone, on this Mac and on your other
devices, Apple does not document, and broom has not tried it on a real
account: Safari may download the history from iCloud again, and it cannot
be ruled out that it treats the empty database as the truth and sends it
on. The caution of the rule says so; to clear the history everywhere, use
History > Clear History in Safari, which Apple documents as clearing it on
every device signed in to iCloud.

## Firefox history

There is no rule for the history of Firefox, on purpose. Firefox keeps the
history and the bookmarks in one database, `places.sqlite`: removing the
file loses every bookmark, tag and keyword. A rule would have to delete the
history inside the database and prove that the bookmarks are untouched,
which needs three things broom does not have:

- an operation that changes a file in place (by `sqlite3`) and keeps a copy
  of it in the Trash, where the engine today only removes and moves;
- an undo that puts that copy back over the changed database, where
  `broom undo` today never replaces anything that is at the original path;
- a real Firefox profile to prove it on: the Mac this was written on has
  none.

With Firefox Sync, the history could also come back from the account.
`firefox-cookies` and `firefox-sessions` stay as they were.

## Local AI models

**Ollama** (`~/.ollama/models`, or `$OLLAMA_MODELS`) is listed, never
removed: one row with the size of the folder, the number of models its
folders name, and the commands that remove one (`ollama list`, `ollama rm
<model>`). Ollama 0.40 keeps the names of models in a second tree
(`manifests-v2`, names as links to manifest blobs) next to the older one,
and decides from both which layers are still in use; broom cannot be shown
to read a store the way the release in use does, and removing a layer a
model still needs breaks that model, so it leaves removal to Ollama. The
count comes from the folder entries of both trees (a model named in both
once, `.DS_Store` and other dot names never); no file in the folder is
opened. A folder whose layout broom does not recognize is still shown, with
its size. The row is the only place the folder appears: a rule that lists a
whole folder (`~/.cache`, `~/Library/Caches`) leaves out the entry that is,
holds or lies inside it, and the folder counts toward no total, in the
interface and on the command line. `broom rules` shows the rule as
`listed only`, going `nothing`.

LM Studio, the Hugging Face hub and GPT4All: one entry per model, never
preselected, always to the Trash: a model may be one you made or
fine-tuned, which does not download again. `broom undo` puts it back.

- **LM Studio** (`~/.lmstudio/models`, and `~/.cache/lm-studio/models` of
  older versions): one folder per model (`<publisher>/<model>`); `in use`
  while LM Studio runs.
- **Hugging Face hub**, found the way the `huggingface_hub` library finds
  it (`constants.py`): `$HF_HUB_CACHE`, else `$HUGGINGFACE_HUB_CACHE`, else
  `$HF_HOME/hub`, else `$XDG_CACHE_HOME/huggingface/hub`, else
  `~/.cache/huggingface/hub`, a leading `~` being the home folder. One
  folder per model (`models--<org>--<name>`), with every revision; datasets
  and spaces of the hub are not models and are not listed. The snapshots in
  it are links to its blobs; the folder moves whole, links as links, and a
  link that leads out of it is never followed. The hub's access token next
  to the cache is never listed.
- **GPT4All**: the `.gguf` files in
  `~/Library/Application Support/nomic.ai/GPT4All`; its own databases stay.

MLX models from the Hugging Face hub are in its cache. Jan was left out:
where it keeps models changed between its versions.

When the files of a model were last read is noted with it, on the date of
your time zone (the access time of its newest-read file; what loads a model
reads it).

A folder an environment variable names (`OLLAMA_MODELS`, `HF_HUB_CACHE`,
`HUGGINGFACE_HUB_CACHE`, `HF_HOME`, `XDG_CACHE_HOME`) is looked at only when
it is an absolute path (or starts with `~/`) inside your home folder, not
the home folder itself, on its volume, with no symbolic link on the way,
neither at nor above anything broom protects (`~/.ssh`, the keychains, …)
nor inside a place whose content it protects (Documents, Desktop,
Downloads, Movies, Music, Pictures, iCloud Drive, `~/Library/CloudStorage`,
mail and messages, keys) nor inside a library package. `XDG_CACHE_HOME` set
to `~/Library/Caches` is not looked at either: the rule over application
caches looks through that folder already. Otherwise nothing
there or in the default place is declared, listed or opened, and broom
says so with the variable and the reason: one row in the interface, a
warning on the command line.

## Installers and firmware

`device-firmware` takes the software images (`.ipsw`) that Finder keeps in
`~/Library/iTunes/iPhone Software Updates` (and the iPad and iPod folders)
and Apple Configurator in its group container, and nothing else there.
Each is several gigabytes, and is downloaded again when a device is updated
or restored.

`macos-installers` lists, with its size, never preselected, to the Trash,
each `Install macOS *.app` in `/Applications` that is Apple's installer by
its bundle identifier (`com.apple.InstallAssistant.…`, read from its
`Info.plist`): an application of another identifier, a file or a link that
only carries the name is not listed, and right before the move the
identifier is read again. The App Store and `softwareupdate` usually leave
one owned by root: then it is listed as `needs admin rights`, with the way
through Finder, which asks for the password, and the engine refuses it
whatever is asked. An installer that runs (the application itself, or
`startosinstall` and its helpers from inside a bundle of that name, from
any volume) is `in use`, and right before it would move, the processes are
asked again.

The downloads of macOS updates (`/Library/Updates`, `/macOS Install Data`)
belong to the system and need administrator rights: broom does not touch
them. Old installer disk images are large files: see
[Large and old files](LARGE-FILES.md).

## `~/.cache` and `CACHEDIR.TAG`

Tools that follow the XDG layout keep their caches in `~/.cache`, and some
keep other things there. Nothing there is named after an owner, so every
entry is listed as `check first`, never selected for you, and goes to the
Trash. The Hugging Face hub (which keeps its access token there) and LM
Studio have rules of their own and are never in this list, wherever their
caches are.

A folder that holds a `CACHEDIR.TAG` (the
[Cache Directory Tagging Specification](https://bford.info/cachedir/)) is
one its program says is a cache. In `~/Library/Caches` among the folders
not named like an application, and in `~/.cache`, such a folder says so in
its note ("It has a CACHEDIR.TAG file"). It is still never selected for
you: any program can write the file, and users of backup tools tag folders
they want left out of backups, a virtual machine as well as a cache. The
tag is recognized by a look at it, a regular file (not a link) at least as
long as its signature line, without opening it, the way the project
artifacts module does: no access time moves. Folders inside projects are
not looked at here.
