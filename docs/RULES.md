# Rules

**System junk**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `user-caches` | safe | for good | Per-application caches in ~/Library/Caches. Applications rebuild them when needed. |
| `user-logs` | safe | for good | Log files applications wrote to ~/Library/Logs. |
| `crash-reports` | safe | for good | Reports written when an application crashed or hung. Useful only while investigating that crash. |
| `trash` | caution | for good | Everything in the Trash of your home volume. |
| `dot-cache` | safe, every entry `check first` | to Trash | Folders and files command-line tools keep in ~/.cache. broom cannot tell which hold only a cache: each one is listed for you to check, and goes to the Trash. |

**Browsers**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `safari-cache` | safe | for good | Copies of pages, images and scripts Safari keeps to load sites faster. |
| `safari-history` | caution | for good | The list of pages visited in Safari: History.db in ~/Library/Safari, with its -wal, -shm and -lock files. Bookmarks, the Reading List, passwords and extensions stay. |
| `safari-cookies` | caution | for good | Cookies of Safari: Cookies.binarycookies in Safari's container. |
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
| `xcode-device-support` | safe | for good | Debug symbols copied from connected devices. Xcode copies them again when a device connects. |
| `xcode-archives` | caution | to Trash | Archived builds of your applications, kept by the Xcode Organizer. |
| `simulator-caches` | safe | for good | Caches of the iOS Simulator runtimes. |
| `homebrew-cache` | safe | for good | Downloaded bottles and source archives. Homebrew downloads them again when needed. |
| `npm-cache` | safe | for good | Downloaded packages, npx installs and npm logs. npm downloads packages again when needed. |
| `pnpm-cache` | safe | for good | Package metadata cached by pnpm. pnpm fetches it again when needed. |
| `pip-cache` | safe | for good | Wheels and downloads cached by pip. pip downloads them again when needed. |
| `go-build-cache` | safe | for good | Compiled packages and test results. The next build recompiles what it needs. |
| `go-module-cache` | caution | for good | Source code of every Go module downloaded so far. |
| `gradle-cache` | safe | for good | Downloaded dependencies and build caches of Gradle. Gradle fetches and rebuilds them when needed. |
| `maven-repository` | caution | to Trash | Artifacts Maven downloaded or installed into ~/.m2/repository. |
| `cocoapods-cache` | safe | for good | Downloaded pods. CocoaPods downloads them again on the next install. |
| `cargo-registry-cache` | safe | for good | Downloaded crate archives and their unpacked sources. Cargo downloads and unpacks them again when needed. |
| `jetbrains-caches` | safe | for good | The index and tmp folders of JetBrains IDEs: search indexes and temporary files. An IDE builds its indexes again on the next start, which takes a while. Nothing else of the IDE is touched: its file system cache and Local History stay. |
| `jetbrains-logs` | safe | for good | Log files of JetBrains IDEs. |
| `android-studio-caches` | safe | for good | The index and tmp folders of Android Studio: search indexes and temporary files. It builds its indexes again on the next start, which takes a while. Nothing else of the IDE is touched: its file system cache and Local History stay. |

**Local AI models**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `ollama-models` | caution | to Trash | Models Ollama downloaded or created, one entry per model and tag: its manifest, and the layers no other model uses. Layers another model uses stay for it. |
| `lmstudio-models` | caution | to Trash | Models LM Studio downloaded, one folder per model, in ~/.lmstudio/models and, from older versions, ~/.cache/lm-studio/models. |
| `huggingface-models` | caution | to Trash | Models in the cache of the Hugging Face hub, which Transformers, MLX and other tools share: one folder per model, with every revision of it. Links inside are moved with the folder, never followed. |
| `gpt4all-models` | caution | to Trash | Model files (.gguf) GPT4All downloaded to its folder in ~/Library/Application Support. |

**Other**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `ios-backups` | caution | to Trash | Backups of iPhone and iPad made by Finder on this Mac. |
| `device-firmware` | safe | for good | Software images (.ipsw) Finder or Apple Configurator downloaded to update or restore an iPhone or iPad. They are downloaded again when a device needs one. |
| `macos-installers` | caution | to Trash | Install macOS applications in /Applications. Each holds a whole macOS, 12 GB or more; the App Store downloads one again when needed. |

**Duplicates** (`--module dupes`)

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `dupes-files` | caution | to Trash | Files with exactly the same content as another file, which stays where it is. |

Rules over data that regenerates remove it permanently. The rules over
data that does not come back (`xcode-archives`, `maven-repository`,
`ios-backups`, the models, the macOS installers) move it to the Trash, and
so does `dot-cache`, whose entries nobody can vouch for.

A model, an installer and an entry of `~/.cache` are each a judgment of
their own: nothing of them is preselected, naming their rule with
`--rule` takes nothing, and `broom clean` takes them only as paths named
with `--path`.

In `~/Library/Caches` broom preselects only folders named like an
application's bundle identifier (`com.example.app`). Other folders are
listed with `check first` and left for you to decide; a few that are known
not to be caches (Poetry's virtual environments, Deno's storage, browsers
installed by Playwright and Cypress) are never listed.

## Safari

`safari-history` takes exactly `History.db`, `History.db-wal`,
`History.db-shm` and `History.db-lock` in `~/Library/Safari`;
`safari-cookies` takes exactly `Cookies.binarycookies` in
`~/Library/Containers/com.apple.Safari/Data/Library/Cookies`. Bookmarks
(`Bookmarks.plist`), the Reading List, passwords (in the keychain), tabs,
extensions and settings are other files, which the engine refuses under
these rules. Both places are protected by macOS: without Full Disk Access
for the terminal they are listed as `no access`, as the Safari cache is.
While Safari runs, both are `in use`. Like the history and cookies of the
Chromium browsers, they go for good.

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

Safari profiles other than the default one were not looked at: their
cookies are not taken.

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

One entry per model, never preselected, always to the Trash: a model may be
one you made or fine-tuned, which does not download again. `broom undo`
puts it back.

- **Ollama** (`~/.ollama/models`, or `$OLLAMA_MODELS`): a model is its
  manifest (`manifests/<registry>/<namespace>/<model>/<tag>`) and the layers
  it names (`blobs/sha256-<hex>`), which other models may name too. A model
  goes with the layers no model that stays names, the layers first; its size
  is what that frees. Two models that share layers, taken together, take
  the shared layers too. A layer is never left behind with no model to name
  it, because Ollama deletes such a layer for good when it starts, and undo
  could not bring it back. Right before each file moves, the manifests are
  read again: a layer that a model pulled since names stays, and a model
  one of whose layers could not go stays too. If one manifest cannot be
  read (not JSON, too large, a layer named in a form Ollama does not
  write), nobody can tell which layers are shared, and no model is offered.
  broom never runs `ollama`. While Ollama runs, from its application or the
  command line, every model is `in use`: which one it has loaded is not
  known without asking it.
- **LM Studio** (`~/.lmstudio/models`, and `~/.cache/lm-studio/models` of
  older versions): one folder per model (`<publisher>/<model>`); `in use`
  while LM Studio runs.
- **Hugging Face hub** (`$HF_HUB_CACHE`, else `$HF_HOME/hub`, else
  `$XDG_CACHE_HOME/huggingface/hub`, else `~/.cache/huggingface/hub`): one
  folder per model (`models--<org>--<name>`), with every revision. The
  snapshots in it are links to its blobs; the folder moves whole, links as
  links, and a link that leads out of it is never followed. The hub's access
  token next to the cache is never listed.
- **GPT4All**: the `.gguf` files in
  `~/Library/Application Support/nomic.ai/GPT4All`; its own databases stay.

MLX models from the Hugging Face hub are in its cache. Jan was left out:
where it keeps models changed between its versions.

When the files of a model were last read is noted with it (the access time
of its largest file; what loads a model reads it). A folder an environment
variable names is looked at only when it is an absolute path inside your
home folder, on its volume, with no symbolic link on the way; otherwise the
place is listed as `not scanned`, with the reason, and nothing there or in
the default place is looked at.

## Installers and firmware

`device-firmware` takes the software images (`.ipsw`) that Finder keeps in
`~/Library/iTunes/iPhone Software Updates` (and the iPad and iPod folders)
and Apple Configurator in its group container. Each is several gigabytes,
and is downloaded again when a device is updated or restored.

`macos-installers` lists every `Install macOS *.app` in `/Applications`
with its size, never preselected, to the Trash. The App Store and
`softwareupdate` usually leave one owned by root: then it is listed as
`needs admin rights`, with the way through Finder, which asks for the
password, and the engine refuses it whatever is asked. An installer that
runs (the application itself, or `startosinstall` and its helpers from
inside the bundle) is `in use`, and right before it would move, the
processes are asked again.

The downloads of macOS updates (`/Library/Updates`, `/macOS Install Data`)
belong to the system and need administrator rights: broom does not touch
them. Old installer disk images are large files: see
[Large and old files](LARGE-FILES.md).

## `~/.cache` and `CACHEDIR.TAG`

Tools that follow the XDG layout keep their caches in `~/.cache`, and some
keep other things there. Nothing there is named after an owner, so every
entry is listed as `check first`, never selected for you, and goes to the
Trash. The Hugging Face hub (which keeps its access token there) and LM
Studio have rules of their own and are not in this list.

A folder that holds a `CACHEDIR.TAG` (the
[Cache Directory Tagging Specification](https://bford.info/cachedir/)) says
it is a cache. In `~/Library/Caches` among the folders not named like an
application, and in `~/.cache`, such a folder says so in its note ("The
program that made it marked it as a cache"). It is still never selected
for you: any program can write the file, and users of backup tools tag
folders they want left out of backups, a virtual machine as well as a
cache. The tag is recognized by a look at it, a regular file (not a link)
at least as long as its signature line, without opening it, the way the
project artifacts module does: no access time moves. Folders inside
projects are not looked at here.

