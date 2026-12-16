# broom

[![ci](https://github.com/adzpm/broom/actions/workflows/ci.yml/badge.svg)](https://github.com/adzpm/broom/actions/workflows/ci.yml)
[![license](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

A terminal cleaner for macOS. It finds what a Mac no longer needs (caches, logs,
the Trash, browser data, leftovers of developer tools), shows it as a list
with sizes, and removes only what you confirmed.

![broom: the main screen, a scan, the review, the confirmation and what was freed](docs/broom.gif)

What it does:

- **Junk cleanup**: caches, logs, crash reports, the Trash, browser data,
  leftovers of developer tools.
- **Uninstall applications**, with what they left in `~/Library`.
- **Large and old files**, and **duplicate files**.
- **Disk usage**: where the space went, folder by folder.
- **Startup items**: launch agents and login items, disabled or removed.
- **Undo**: put back what broom moved to the Trash.

It runs in a terminal on macOS (Apple silicon and Intel), needs no
administrator rights, and speaks [25 languages](#languages).

```sh
brew install adzpm/tap/broom
broom
```

---

## Table of contents

- [Safety](#safety)
- [Installation](#installation)
- [The interface](#the-interface)
- [Duplicate files](#duplicate-files)
- [Command line](#command-line)
- [Undo](#undo)
- [Uninstalling applications](#uninstalling-applications)
- [Rules](#rules)
- [Large and old files](#large-and-old-files)
- [Startup items](#startup-items)
- [Settings and configuration](#settings-and-configuration)
- [Languages](#languages)
- [How removal is kept safe](#how-removal-is-kept-safe)
- [Full Disk Access](#full-disk-access)
- [Development](#development)

---

## Safety

- **Nothing goes before you have seen it and said yes.** The confirmation
  names every entry, and a dry run (`--dry-run`) lists exactly what a real
  run acts on.
- **What does not come back goes to the Trash.** Only data that
  regenerates by itself (caches, logs) is removed for good; everything
  else, from duplicates to applications and their leftovers, is moved to
  the Trash.
- **Undo.** `broom undo` puts back what broom moved to the Trash, to the
  path it came from (Finder's "Put Back" does not know it). See
  [Undo](#undo).
- **Every removal is logged** in `~/Library/Logs/broom/removals.jsonl`
  before and after it happens.

What it will not do:

- Remove anything you have not seen and confirmed.
- Follow a symbolic link, leave the directories a rule declares, or cross
  onto another volume.
- Touch your documents, photos, keys, keychains or iCloud Drive, whatever a
  rule or a setting says.
- Ask for administrator rights.
- Wipe free space, "free memory", or strip languages and architectures out
  of applications. None of that helps on a modern Mac, and the last one
  breaks code signatures.

## Installation

### Homebrew

```sh
brew install adzpm/tap/broom
broom --version
```

To update, `brew upgrade broom`; to remove it, `brew uninstall broom`.
The binary is universal (Apple silicon and Intel). It is not notarized by
Apple; the cask removes the quarantine flag on install, so Gatekeeper
does not block it.

### Prebuilt binary

Every [release](https://github.com/adzpm/broom/releases) has a
`broom_<version>_darwin_all.tar.gz` archive and `checksums.txt`. Unpack it
and put `broom` somewhere on your `PATH`. A binary downloaded with a
browser is quarantined by macOS; `xattr -d com.apple.quarantine broom`
lets it run.

### From source

With Go 1.27 or newer:

```sh
go install github.com/adzpm/broom/cmd/broom@latest
```

or from a checkout:

```sh
git clone https://github.com/adzpm/broom.git
cd broom
go install ./cmd/broom      # the binary goes to "$(go env GOPATH)/bin"
broom --version
```

`$(go env GOPATH)/bin` (usually `~/go/bin`) has to be on your `PATH`. With
[Task](https://taskfile.dev), `task install` does the same and stamps the
binary with the commit it was built from; `task build` only builds
`./broom` inside the checkout and installs nothing.

### What broom leaves behind

Its log in `~/Library/Logs/broom` and, if you changed any, its settings in
`~/Library/Application Support/broom`. Delete those two folders after
uninstalling to remove every trace.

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
| `c` | clean what is selected (lists every entry and asks first) |
| `r` | scan again |
| `s` | settings (on the main screen) |
| `?` | help |
| `esc` | back |
| `q` | quit |

What is preselected: rules marked **safe**, whose data regenerates. Rules
marked **caution** are listed with what you would lose and are never
selected for you. Data of an application that is running is marked `in use`
and is not selected for you either.

Sizes are what the files occupy on disk, hard links counted once. Freed
space is an estimate: APFS can share blocks between files.

### Motion

The interface moves where it helps: the cursor glides between rows, a
checkbox flashes when it changes, the selected total counts to its new
value, the bar of a scan fills smoothly, and freed space counts up with a
burst of dust. Screens switch at once. Animation never slows a scan or a
clean and never holds a key back; on the main screen it rests after 45
seconds without a key, and then costs nothing.

`BROOM_REDUCED_MOTION=1` turns all of it off: springs jump to where they
go, and no frame is drawn that a key or the work did not ask for. Output
that is not a terminal never animates. The setting *Motion* (see
[Settings](#settings-and-configuration)) is Automatic, On or Off:
Automatic also stops all motion when *Reduce motion* is on in the
Accessibility settings of macOS; `BROOM_REDUCED_MOTION=1` wins over the
setting. With `NO_COLOR` the cursor is a
reversed band with a `▶` in its first cell (the band alone shows it with colors), and every state is a word or a shape, not only
a color.

A terminal of 80x24 is enough. Every screen has the masthead at the top:
the broom chip at the left with what is open, and at the right what it is
doing, then a `SANDBOX` chip when broom runs on a sandbox. On the main
screen, from 80x24, the facts follow under it: home, the volume's free
space, the last run, the configuration. The keys are always in the line
at the foot of the screen.

## Duplicate files

`Duplicate files` on the main screen finds files that are byte for byte
identical and moves the copies you choose to the Trash. One copy of each
set always stays.

```
 BROOM   DUPLICATE FILES                                      SEARCHED IN 1.8S
────────────────────────────────────────────────────────────────────────────────
  [-] ▾ trip-2024.mov · 3 copies of 25 MB                      3 items     49 MB
  [x]     ~/Desktop/old stuff/trip-2024 copy.mov                           25 MB
▌ [x]     ~/Downloads/trip-2024 (1).mov                                    25 MB
   ·      ~/Movies/trip-2024.mov                           STAYS             0 B
────────────────────────────────────────────────────────────────────────────────
  3 identical copies of 25 MB · moving the others frees ≈ 49 MB (estimate)
           created     modified    path
    extra  2026-12-13  2026-12-13  ~/Desktop/old stuff/trip-2024 copy.mov
  ▸ extra  2026-12-13  2026-12-13  ~/Downloads/trip-2024 (1).mov
    stays  2024-01-15  2024-01-15  ~/Movies/trip-2024.mov
────────────────────────────────────────────────────────────────────────────────
 Selected 2 of 7 extra copies · ≈ 49 MB
```

It opens on the folders to search (the home directory unless you add or
drop some) and the smallest file to compare (1 MB; `-` and `+` change it).
Then:

| Key | Action |
|---|---|
| `space` | select or deselect a copy, or every extra copy of a group |
| `enter` | on a copy: make it the one that stays; on a group: open or close |
| `s` | smart selection: keep the oldest, the newest, or the copies in a folder, and select the others |
| `a` / `n` | select every extra copy / nothing |
| `/` | filter by name or path |
| `c` | move the selected copies to the Trash (names each one, and what stays, and asks first) |
| `r` | search again |

- **Nothing is selected for you.** The copy marked `stays` (the oldest by
  creation time to begin with) cannot be selected, so a group can never be
  emptied.
- **Identical means identical.** Files are compared by size, then by a
  sample, then by the SHA-256 of their whole content; a resource fork
  counts as content. Right before a copy moves it is compared with the one
  that stays once more, byte for byte; if that copy is gone or changed, the
  group is left alone and the summary says why.
- **The copy that stays is a live one.** The Trash (also the bins other
  systems keep on a shared disk: `$RECYCLE.BIN`, `#recycle`,
  `.Trash-1000`, ...), caches, logs, temporary folders and every folder
  another part of broom cleans are never searched, even if you add them:
  a copy there could be gone tomorrow.
- **The Trash, always.** `broom undo` brings copies back (Finder's
  "Put Back" does not know where they came from).
- **Left out unless you add them:** `~/Library`, hidden folders, the
  folders of sync clients wherever they are (Dropbox, OneDrive, Google
  Drive and the like, `Dropbox (Work)`, a Dropbox folder that was moved
  or renamed), the folders applications keep in `~/Documents`
  (`Image-Line` and the like), other volumes. A file removed from a sync
  folder is removed on every device: adding the folder is you saying so.
- **Never searched:** repositories (any folder with `.git` in it, and
  bare ones: every file there is needed in its place), the dependencies
  and environments of projects (`node_modules`, `vendor`, Python and
  conda environments) and tool caches, application bundles and packages
  (`.app`, `.photoslibrary`, `.xcodeproj`, ..., and any folder the Finder
  shows as one file), files not downloaded from iCloud (their content is
  never read), symbolic links, `.DS_Store` and `._*` files. Folders macOS
  did not let broom into are listed as `no access`.
- **Program code is never a duplicate to remove.** Libraries and
  executables of other systems (`.dylib`, `.so`, `.dll`, `.exe`, ...) are
  not compared: a program needs each copy where it is.
- **The same as the large-files module.** What is not your own file to
  judge one at a time is decided in one place for both, so what one of
  them leaves out the other does not offer.
- **Comparing reads the files, and that changes their access times.** To
  tell whether two files are identical broom has to read them, and macOS
  notes on a file that it was read. Nothing else is changed by a search,
  and nothing is done to hide this: it is the one thing `broom scan
  --module dupes` changes on disk, and the screen where the folders are
  chosen says so before the search starts. broom itself never uses
  access times.
- **Hard links are not duplicates.** Two names of one file are shown as
  one; a copy that has other names is marked `hard link` and selected only
  if you point at it, because moving one name frees nothing.
- **Finder tags and comments go with the copy.** A copy that has tags or a
  comment the one that stays does not have is marked `tags differ` and is
  selected only if you point at it.
- **Freed space is an estimate.** APFS clones share blocks, so removing a
  cloned copy may free less than its size.

On the command line nothing is chosen for you either. `scan` lists the
extra copies there are if the oldest copy of each set stays, and `clean`
takes only the ones you name:

```sh
broom scan --module dupes                                  # the extra copies
broom scan --module dupes --json                           # with the copy that stays in "note"
broom clean --module dupes --path ~/Downloads/a.mov --dry-run
broom clean --module dupes --path ~/Downloads/a.mov --path "$HOME/Desktop/a copy.mov"
```

A named path must be an extra copy of that scan. The copy that stays is
not one, so it cannot be named, and no naming of paths takes every copy of
a set; to keep another copy, use the interface. If any named path is
refused, nothing goes. Without `--path`, `clean` takes nothing, `--rule`
and `--yes` included, and does not search either. Each named copy is
compared with the one that stays right before it moves, as in the
interface.

A folder named in `duplicates.folders` that was not searched is said, with
the reason, by `scan` and by `clean` (`Warning: the folder ~/NoSuchFolder
was not searched: not found`; in `--json`, under `warnings`): a mistyped
path does not read as "Nothing to clean".

## Command line

```sh
broom scan                 # list what could be cleaned; changes nothing (see below for duplicates)
broom scan --json          # the same, for scripts
broom rules                # every rule, with its risk
broom clean --dry-run      # list what clean would remove; changes nothing
broom clean                # the same list, then asks before removing
broom clean --yes          # remove without asking
broom clean --yes --rule npm-cache --rule go-build-cache
broom undo                 # list the runs that moved something to the Trash
broom undo --last          # put back what the most recent of them trashed
broom config get           # every setting and its value
broom config set language ru
broom --lang ru scan       # in Russian this once
broom --version
```

`broom clean` without `--rule` takes what the interface would preselect.
With `--rule` it takes exactly those rules, caution ones included. Data of
running applications is skipped unless `--include-running` is given.
Entries a scan holds back on its own (caches of macOS services, folders it
cannot attribute to an application) are never taken from the command line.
Without `--yes` and without a terminal to answer in, `clean` removes
nothing and exits with an error. Rules are named with `--rule` only: any
other argument is an error, not something silently ignored. Ctrl-C at a
`[y/N]` question ends the command there: nothing is removed, and what is
typed afterwards is not an answer.

A scan changes nothing on disk, with one exception that cannot be had
otherwise: the duplicate finder reads the files it compares, and macOS
then moves their access times (see [Duplicate files](#duplicate-files)).

A file name may hold a line feed, an escape sequence that clears the
screen, a mark that turns the direction of the text. What the commands
print for a person never passes such a character on: a name that has one
is printed in double quotes with it written out
(`"~/Downloads/a\x1b[2J\nb"`), on one line, and nothing else that reaches
the terminal can move the cursor either. `--json` output is for programs
and holds every name exactly, in the escapes of JSON.

## Undo

What broom moved to the Trash can be put back. Finder's "Put Back" does
not work for it (only Finder records where an entry came from); broom's
own removal log has the original path, the exact path in the Trash and
the identity of every entry it trashed.

```sh
broom undo                           # list the runs; in a terminal, ask which to restore
broom undo --run <run>               # restore one run (an identifier from the list, or its beginning)
broom undo --last                    # restore the most recent run
broom undo ~/Documents/report.pdf    # restore single entries by their original path
broom undo --last --dry-run          # list what would be restored; changes nothing
broom undo --last --yes              # restore without asking
broom undo --json                    # the list, for scripts
```

In the interface the same is the **Undo** entry of the main screen: runs
with their entries, `space` to select, `u` to restore what is selected
(every entry and the path it gets are listed first), `r` to read the log
again.

- An entry is restored only when it is still in the Trash where broom
  left it and is the same object. A run that was partly emptied from the
  Trash restores what is still there and names what is gone.
- Nothing is ever replaced. When something else is at the original path
  now, the entry stays in the Trash, or, with `--keep-both` (`b` in the
  interface), goes next to it under a new name: `report 2.pdf`. Two
  folders are never merged.
- A folder that is gone is made again only inside your home directory,
  and reported. Elsewhere the entry is left in the Trash.
- When the folder an entry was in is in the Trash too, that folder comes
  back first, with everything in it, and the entry goes into it. The plan
  lists the folder before anything moves. An empty folder is never made
  in place of one that is in the Trash.
- When the Trash holds several folders that had the same path one after
  the other, the one that comes back is the one the entry was in: the
  log tells them apart, the most recent is not taken for it.
- A folder comes back that way only together with the entry you asked
  for. If that entry cannot be put back after all (the folder holds
  something else under its name now), the folder stays in the Trash too.
  `--keep-both` restores the entry under a new name, and the folder with
  it.
- A path you name is a request for that entry. `broom undo <path> ...`
  restores what it can and then exits with an error when one of the named
  paths is not back, saying which and why (its place is taken, it is gone
  from the Trash, it was restored already); `--dry-run` ends the same way.
  A whole run (`--run`, `--last`) is different: what its plan leaves in
  the Trash is listed, and is not an error.
- `--last` is the run you just made. If that run only removed for good,
  there is nothing to undo, and an older run is not restored in its place:
  name it with `--run`.
- An exclusion added to the configuration since does not keep an entry
  from coming back to where it was.
- An entry trashed on another volume is restored on that volume only; if
  the volume is not mounted, undo says so.
- What was removed permanently cannot be restored. It is listed as such
  and never offered.
- Every restore is written to the removal log, and an entry that was put
  back is not offered again.
- Without `--yes` and without a terminal to answer in, `undo` restores
  nothing and exits with an error.

## Disk usage

The **Disk usage** view shows what takes the space, largest first, folder
by folder. It measures the home folder when it opens (`o` measures the
whole disk or another mounted volume instead), counting allocated size,
hard links once, never following a link and never entering another volume.
Measuring a home folder of two million entries takes about ten seconds.

| Key | Action |
|---|---|
| `enter` `→` `l` | open the folder |
| `⌫` `←` `h` | go up a folder |
| `s` | sort by size, name or number of items |
| `r` | measure the current folder again |
| `t` | move the entry to the Trash (lists it and asks first) |
| `o` | measure another location |

A folder broom cannot read shows `unknown`, not zero, and the folders
above it show their size as a lower bound (`≥`). Moving to the Trash goes
through the same checks and confirmation as cleaning: protected places are
refused with their reason, and nothing is ever removed for good. A folder
does not go when another volume is mounted inside it, when it holds a photo
or music library or a backup store, or when broom cannot read all of it:
moving it would take along what broom never moves. Nothing in `~/Library`
and no hidden entry at the top of the home folder (`~/.zshrc`, `~/.docker`)
is moved from this view: that is configuration, and the junk cleanup and
the uninstaller deal with it. `broom
undo` puts an entry back. On the system volume outside the home folder
the view only measures. On APFS the volume totals are approximate:
purgeable space and snapshots are not shown.

```sh
broom scan --module diskusage                      # the home folder, one level
broom scan --module diskusage --depth 3 --json     # three levels, for scripts
broom scan --module diskusage --path /Volumes/Backup
```

Nothing is chosen for you on the command line either: `broom clean
--module diskusage` takes only the entries named with `--path <absolute
path>` (repeatable), each inside the home folder or on another volume and
accepted by the engine; if one is refused, nothing goes and the reasons are
printed. Without `--path`, `--yes` takes nothing. `--dry-run` shows the
same list.

```sh
broom clean --module diskusage --dry-run --path ~/Projects/old-build
```

A path may be typed the way the volume finds it and not the way the disk
spells it: in another letter case, or with an accented letter written as
one character where the disk has two (`é` and `e` plus accent). broom
lists and moves the entry under the name the disk has, and two named
paths of which one lies inside the other are refused together however
each was typed: they are compared as the entries they are, not as text.

## Uninstalling applications

Open **Uninstall applications** on the main screen. It lists what is in
`/Applications` and `~/Applications` (and the folders inside them) with
version, size, when it was last used and whether it runs now; `s` sorts,
`/` filters. Enter on an application shows its bundle and everything it
left in your Library as a checkbox tree, each entry with its size and the
reason it is on the list. After you confirmed the full list, all of it is
moved to the Trash, and `broom undo` brings it back.

What counts as a leftover of an application:

- entries named exactly after its bundle identifier or after a helper
  inside its bundle, in `Application Support`, `Caches`, `Preferences` (and
  `ByHost`), `Containers`, `Saved Application State`, `HTTPStorages`,
  `WebKit`, `Logs`, `Cookies`, `LaunchAgents` and `Application Scripts` of
  `~/Library`;
- entries there whose name extends that identifier with a dot
  (`com.example.editor.ShipIt`), unless something else that is installed
  has an identifier in between: with `com.example.editor.plugins.Manager`
  installed too, `com.example.editor.plugins.cache` could be either's and
  stays;
- folders named after the application itself in `Application Support`,
  `Caches` and `Logs`, when no other application (and no application of
  macOS) has that name, none carries it inside its own name (Firefox and
  Firefox Developer Edition keep their profiles in one folder), and no
  other application of the same developer is installed;
- `Group Containers` the signature of the application, or of an extension
  inside it, entitles it to, when the group is its developer's, no other
  installed application uses it, and the signature of every other
  application of that developer could be read.

What could be another application's as well is listed with the reason,
cannot be ticked, and stays. So does everything an application left while
another copy of it is installed anywhere Spotlight knows.

What it refuses, with the reason on screen:

| | |
|---|---|
| Applications that ship with macOS | In `/System/Applications`, linked from there, or signed by Apple as part of the system. |
| Running applications | Quit it, then scan again. The same goes when the process list is unavailable. |
| Applications you have no right to move | Usually owned by root. Finder can move them to the Trash and asks for the password; what they left then shows up as leftovers of a removed application. |
| Applications locked in Finder | Untick Locked in Get Info, then scan again. |
| Applications whose `Info.plist` broom cannot read | The file is broken, too large, or in the old text format (OpenStep), which macOS still reads and broom does not. Without it nothing tells what belongs to the application: it is listed as `Info.plist not read` and left alone, nothing is offered with it, and no leftovers of removed applications are offered while it is installed, because one of them may be its own. |
| What an application keeps, without the application | Settings and data go only together with the bundle: unticking the application, or a bundle that did not move after all, keeps all of it. |
| Anything in `/Library` and other system-wide folders | Listed as "needs administrator rights", never removed. |
| A launch agent that launchd has loaded | broom does not unload agents. Its property list stays, running or not, until you quit the application or switch the agent off in the startup items. |

Applications from the App Store are removed like any other; the App Store
can install them again.

Between the confirmation and the move broom looks once more: an
application that was started meanwhile stays with everything it keeps, and
so does the list of an agent that was loaded meanwhile.

Press `o` in the list for **leftovers of removed applications**: entries
named after a bundle identifier that no installed application, none of
their helpers, nothing Spotlight knows on this Mac and no running process
has. broom leaves an entry alone whenever something still here might own
it (the same developer, a similar name, a command on your `PATH` or a
Homebrew formula of that name, a loaded launch agent, a lone preferences
file), and never selects one for you.

From the command line every application is a rule:

```sh
broom rules --module uninstall                     # the applications, as rules
broom scan --module uninstall                      # what belongs to each; changes nothing
broom clean --module uninstall --rule uninstall-com-example-editor --dry-run
broom clean --module uninstall --rule uninstall-com-example-editor
broom clean --module uninstall --path ~/Library/Caches/com.gone.painter   # one orphan
```

Without `--rule`, `broom clean --module uninstall` takes nothing. Orphans
are listed by `scan` and never taken by rule, with or without `--yes`:
each goes in the interface, or as a path named with `--path`, where the
named paths go all together or not at all and only orphans can be named.
`scan` marks what is listed with an application and stays
(`[stays: shared]`) and does not count it into what the rule takes. A rule
switched off in the configuration holds for every copy of its
application. What is in `/Library` is listed under
`uninstall-needs-admin` and goes neither by rule nor by path: naming it
with `--path` is refused with "needs administrator rights, which broom
does not use".

## Rules

**System junk**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `user-caches` | safe | for good | Per-application caches in ~/Library/Caches. Applications rebuild them when needed. |
| `user-logs` | safe | for good | Log files applications wrote to ~/Library/Logs. |
| `crash-reports` | safe | for good | Reports written when an application crashed or hung. Useful only while investigating that crash. |
| `trash` | caution | for good | Everything in the Trash of your home volume. |

**Browsers**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `safari-cache` | safe | for good | Copies of pages, images and scripts Safari keeps to load sites faster. |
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

**Other**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `ios-backups` | caution | to Trash | Backups of iPhone and iPad made by Finder on this Mac. |

**Duplicates** (`--module dupes`)

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `dupes-files` | caution | to Trash | Files with exactly the same content as another file, which stays where it is. |

Rules over data that regenerates remove it permanently. The three rules
over data that does not come back (`xcode-archives`, `maven-repository`,
`ios-backups`) move it to the Trash.

In `~/Library/Caches` broom preselects only folders named like an
application's bundle identifier (`com.example.app`). Other folders are
listed with `check first` and left for you to decide; a few that are known
not to be caches (Poetry's virtual environments, Deno's storage, browsers
installed by Playwright and Cypress) are never listed.

## Large and old files

The second module lists the biggest files in your home folder (100 MB and
up) and the ones not used for a long time (a year, 10 MB and up), grouped
by type (video, archive, disk image, installer, other) or by folder, sorted
by size or by age. Nothing is selected for you, and whatever you take goes
to the Trash; `broom undo` can move it back from there, going by the
removal log, while it is still in the Trash.

| Key | Action |
|---|---|
| `s` | sort by size or by age |
| `v` | group by type or by folder |
| `t` | change the limits and scan again |
| `o` | show the file, or the folder, in Finder |

A file's age goes by the last time macOS recorded it was opened in Finder
or an application (Spotlight's "Last opened" date), or, without such a
record, by its last change. Access times are not used: APFS does not keep
them up to date. A file without a record of opening whose own dates cannot
be relied on (moved, copied or changed here recently, or dated like a file
from an archive) is never called old. The details pane says which date a
file is judged by. A file open in a running program is
marked `in use` and not selected for you; this is checked again, with
`lsof`, right before the confirmation.

The scan stays out of `~/Library`, the Trash, hidden folders, application
bundles and document packages (and any folder Finder shows as one item),
photo and music libraries, the folders of sync clients it knows (also one
that was moved or renamed, by the mark the client leaves in it), project
and environment dependencies (`node_modules`, `vendor`, virtual and conda
environments), repositories (any folder with `.git` in it: every file of
a working tree is needed where it is), folders applications keep in
`~/Documents` (FL Studio's `Image-Line` and the like), Go's module cache
and other volumes. It leaves out program code (executables and libraries,
recognized by their names, by the permission to run them, or by the
content type Spotlight records) and iCloud files and folders that are not
downloaded. What is not your own file to judge one at a time is decided
in one place for this module and the duplicate finder, so what one of
them leaves out the other does not offer. It never follows a symbolic
link and never reads a file's contents, so not even access times change.
At most 10,000 files are listed.

A sync folder broom does not recognize is scanned like any other: trashing
a file there removes it on every device. Add such folders to `exclude` in
the configuration. Files in Desktop and Documents synced by iCloud ("Desktop
& Documents Folders") are listed like any other, without a mark that
trashing them removes them on your other devices too.

```sh
broom scan --module large
broom scan --module large --min-size 1GB --older-than 2y --old-min-size 50MB
broom clean --module large --path ~/Downloads/old.iso --path ~/Movies/a.mov --dry-run
```

Nothing is chosen for you here, on the command line either: `clean`
takes only the files named with `--path` (absolute paths), each of which
must be something this scan found. `--rule` alone, `--yes` alone take
nothing. If one named path is refused (not found by the scan, unreadable,
in use without `--include-running`, changed since), nothing is cleaned and
the reason is printed; `--dry-run` shows the same. This all-or-none check
happens before the run: if a file changes while the run is under way, it
is left alone, and what was already moved stays in the Trash, each move
written to the removal log.

## Startup items

Everything that starts by itself, in one list: your launch agents
(`~/Library/LaunchAgents`), login items and background items of
applications as System Settings lists them, and the launch agents and
daemons installed for all users (`/Library/LaunchAgents`,
`/Library/LaunchDaemons`). For each: what it runs, who signed it, when it
runs, whether it is loaded or running right now, and whether the program
it would run still exists. What is part of macOS itself (under `/System`)
is counted and not listed.

```sh
broom startup                          # the list; changes nothing
broom startup --json
broom startup disable --dry-run <label>
broom startup disable <label>          # asks, then switches the agent off
broom startup enable <label>           # switches it on again
broom startup remove <label>           # a broken agent: unload, then Trash
broom startup remove <file name>       # an empty property list: Trash
```

Only launch agents of your own can be changed:

- **disable** tells launchd not to load the agent again and unloads it from
  the running session (`launchctl disable`, then `launchctl bootout`). The
  property list stays where it is, the agent stays in the list as
  `disabled`, and **enable** undoes it (`launchctl enable`, then
  `launchctl bootstrap`).
- **remove** is for an agent whose program is gone: it is unloaded, then
  its property list moves to the Trash. An agent whose program is there is
  never removed, only disabled.
- **remove** also takes an empty property list (no bytes, or a dictionary
  without a key). launchd ignores such a file, so nothing starts or stops
  when it goes; it moves to the Trash, and only while no job of its name is
  loaded. Some applications leave an empty file on purpose, so that an old
  agent is not installed again: that is why it is never selected for you.

Both are rules of their own, `startup-broken-agent` and
`startup-empty-agent`, caution and Trash only, so `broom clean --module
startup --rule ...` works on them too, as far as nothing is loaded. A rule
switched off in the configuration takes nothing, whichever way it is asked
for: the scan lists nothing under it, and `broom startup remove` and the
`x` key refuse with "the rule ... is switched off in the broom
configuration", without unloading anything.

The confirmation shows the exact commands, and they are what runs. Each
command is written to `~/Library/Logs/broom/removals.jsonl` before it runs
and again after; a command that cannot be recorded does not run.

An action only ever reaches the service that the very file you pointed at
defines. launchd knows a service by its label, and any file may claim any
label, so broom leaves an agent alone, and says why, when:

- another property list defines the same label (in `/Library`, among
  Apple's own, inside an application, or a second file of yours): it is
  listed as `label clash`;
- the service loaded under the label was loaded from another file;
- the agent is loaded in the background session (`user/<uid>`), which
  broom does not change;
- the file is a symbolic link (it is shown as what it leads to), or has a
  second name somewhere (a hard link: it may be another service's file);
- the file changed after you confirmed: nothing runs, look again.

What a file in `~/Library/LaunchAgents` holds is not trusted. Only regular
files are opened (a named pipe or a device is listed and never read), the
size, the nesting and the number of values of a property list are capped,
and a file that cannot be read safely is one item marked `unreadable`. So
is a property list that gives its label or its program twice: Apple's own
readers disagree about which one counts. What is shown of a property list
is bounded too, however often it repeats itself.

Who made an agent is what its code signature says. broom does not verify
signatures (`codesign -dv` only displays them), so a name is shown only
when the chain of certificates is one Apple issues, and wherever it is
shown (the list, the details) it is marked `not verified`: a chain of
certificates named like Apple's can be made by anybody. Who made a login
item is what macOS wrote into its background items store; broom reads
the name there, verifies nothing either, and marks it `recorded by
macOS`. In the JSON output `developer_source` says which of the two a
name is (`code_signature` or `macos_record`); no field says a name was
verified, because broom verifies none.

Login items and system-wide items are shown, never changed: broom says
where to switch them (System Settings > General > Login Items &
Extensions; `o` opens it).

How the list is read, without administrator rights: property lists from the
three folders; `launchctl print` and `launchctl print-disabled` for what is
loaded, from which file, and disabled; `codesign -dv` for the signature; and, for login
items, the background items store that System Settings itself reads
(`/private/var/db/com.apple.backgroundtaskmanagement`). Apple documents no
way to list other applications' login items, and its diagnostic tool
(`sfltool dumpbtm`) asks for an administrator; the store is readable by
every user but its format is not documented, so when broom does not
recognize it, it says that login items could not be read instead of
guessing, and the details of every item read from it name the source.

## Settings and configuration

Press `s` on the main screen. A change is saved at once, as macOS saves
its own settings, and takes effect at once:

| Setting | |
|---|---|
| Language | Automatic, or one of the languages broom speaks, each in its own name |
| Motion | Automatic, On or Off (see [Motion](#motion)) |
| Large files: at least, Old files: ... | the limits of the large and old files scan |
| Duplicates: at least | the smallest file the duplicate finder compares |
| Exclusions | paths broom never scans and never removes, with everything inside |
| Rules | every rule of every module, on or off |

Taking an exclusion away is the one change that lets broom reach more, so
it asks first. From the command line, `broom config path`, `broom config
get [key]` and `broom config set <key> <value>` do the same (`broom config
--help` lists the keys).

The settings are a JSON file, `~/Library/Application
Support/broom/config.json`, written atomically and readable by you alone
(0600):

```json
{
  "version": 1,
  "language": "ru",
  "motion": "auto",
  "exclude": ["~/Library/Caches/com.example.keep"],
  "rules": {"trash": false},
  "duplicates": {"folders": ["~/Pictures", "/Volumes/Archive"], "min_size": 1000000},
  "modules": {"large": {"min-size": "1GB", "older-than": "2y", "old-min-size": "10MB"}}
}
```

- `exclude`: paths that are never touched, with everything below them.
  Plain paths, not patterns. The duplicate finder does not search them.
- `rules`: switch a rule off by ID. A rule that is off finds nothing and
  removes nothing, on the command line and in the interface.
- `duplicates.folders`: the folders the duplicate finder searches instead
  of the home directory. `duplicates.min_size`: the smallest file it
  compares, in bytes (default 1000000).
- `modules`: the limits of a module's scan, as its flags take them; a
  flag given on the command line wins.

**Settings only add protection.** An exclusion or a rule switched off
keeps broom away from more, never from less: nothing in the file can
reach the paths broom always protects (the system, your keys, cloud
storage, the libraries of Photos and Music, ...), and what you made goes
to the Trash, never away for good, whatever the file says.

A file broom cannot read in full never stops it: what can be read of it
is used, the rest is the default, and every problem is a warning on the
main screen and in the output of `scan` and `clean`. When something that
may protect a path could not be read (the file is not JSON, an exclusion
is written as a pattern, a rule ID is misspelled, a setting is unknown),
the command line removes nothing (`clean` and `startup` exit with an
error) until the file is fixed; a dry run still shows what would go. A
file written by a newer broom is read for its exclusions and switched-off
rules only, and is never saved over. An exclusion that names nothing on
disk is a warning, and so is a switch for the rule of an application
(`uninstall-...`) that is not installed right now: applications come and
go. `scan` and `clean` say which file they read.

Earlier versions kept the file in `~/.config/broom/config.json` (or under
`$XDG_CONFIG_HOME`). Such a file is still read and never written: while
there is no file in the new place it is the configuration, and the first
change saves everything in the new place; after that, what the old file
excludes or switches off still counts, and the settings screen marks it
`old file`.

## Languages

broom speaks 25 languages. Every one is written in its own name in the
settings, and has the tag you give to `--lang`:

| Tag | Language | Tag | Language | Tag | Language |
|---|---|---|---|---|---|
| `en` | English | `ja` | 日本語 | `pl` | Polski |
| `zh-Hans` | 简体中文 | `vi` | Tiếng Việt | `uk` | Українська |
| `es` | Español | `tr` | Türkçe | `th` | ไทย |
| `hi` | हिन्दी | `ko` | 한국어 | `nl` | Nederlands |
| `pt-BR` | Português (Brasil) | `fr` | Français | `ro` | Română |
| `bn` | বাংলা | `de` | Deutsch | `cs` | Čeština |
| `ru` | Русский | `id` | Bahasa Indonesia | `sv` | Svenska |
| `it` | Italiano | `zh-Hant` | 繁體中文 | `el` | Ελληνικά |
| | | | | `hu` | Magyar |

The interface, what the command line prints, and the reasons an entry is
left alone are translated, with the words macOS uses in that language for
what it names (the Trash, Finder, System Settings and its panes). What is
for programs stays English in every language: `--json`, the names of
commands and flags, the removal log, the configuration file. A text a
language does not have yet is shown in English. Numbers, sizes and dates
are written the way the language writes them (`1,5 ГБ`).

### Which language broom speaks

The language is the first of these that names a language broom has:

1. `--lang` (`broom --lang de scan`) or the environment variable
   `BROOM_LANG`: for this run only;
2. the setting *Language*, if it is not Automatic;
3. `LC_ALL`, `LC_MESSAGES`, `LANG` (`de_DE.UTF-8`);
4. the languages of macOS, preferred first (System Settings > General >
   Language & Region);
5. English.

A language broom has no catalog for is passed over, and the next source
decides: a Mac set to Danish and then German speaks German. `C` and
`POSIX` name no language. A locale is read the way it is usually
written: `ru_RU.UTF-8`, `pt-PT` and `pt_BR` are all Portuguese (Brazil),
`zh_TW`, `zh-HK` and `zh-Hant` find Traditional Chinese, every other
Chinese Simplified.

### Choosing a language

- In the interface: press `s` on the main screen, and choose *Language*:
  Automatic (it shows which language the system would pick) or one of the
  languages above. The choice is saved at once and applies at once.
- On the command line: `broom config set language de` saves it, `broom
  config set language auto` goes back to Automatic. `--lang` and
  `BROOM_LANG` win over the setting for one run.

```sh
broom --lang ja                  # the interface in Japanese, this once
BROOM_LANG=pt-BR broom scan      # the command line in Portuguese
broom config set language ru     # for good
```

To correct a text or add a language, read
[docs/TRANSLATING.md](docs/TRANSLATING.md).

## How removal is kept safe

One package, `internal/safedelete`, is the only code that removes or moves
files; a test and a lint rule keep it that way. Before it touches an entry
it checks that:

- the path is inside a directory its rule declares, and is not that
  directory itself;
- the path is one of the entries its rule is about, not just anything in
  the same folder;
- no directory on the way from the home directory is a symbolic link, the
  rule's own folder included, and none is on another volume;
- the entry is the same object the scan saw, and a directory has not
  gained or lost anything directly inside it since; one that changed is
  left alone;
- nothing on the hard denylist is involved: system directories, the home
  directory and its main folders, `~/Documents`, `~/Desktop`, `~/Downloads`,
  `~/Pictures`, `~/Music`, `~/Movies`, `~/.ssh`, `~/.gnupg`, keychains,
  iCloud Drive and other synced storage, mail and messages, photo
  libraries, Time Machine stores;
- the entry is not a symbolic link into a tree nothing may enter (the link
  to Safari that macOS keeps in `/Applications` leads to the system
  volume);
- what goes to the Trash can be moved at all: a folder that belongs to
  root or sits in a folder you cannot write to, and anything locked in
  Finder, is refused in the dry run already, not only when the move fails.

Every removal is recorded in `~/Library/Logs/broom/removals.jsonl`, with
the original path and, for what went to the Trash, the exact path it has
there. A line is written before an entry is touched and another after; if
the log cannot be written, nothing more is removed.

Putting an entry back from the Trash goes through the same package and
the same discipline: directories are opened one by one without following
a link, the entry must be the object the log describes, the original path
is checked against the denylist again, and the move refuses to replace
anything.

In the interface the confirmation names every entry that is about to go.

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
`scripts/sandbox.sh` instead of your home directory; the masthead says
`SANDBOX`. `go test ./internal/screens` draws the screens in
[docs/screens](docs/screens) again, from a sandbox and without a
terminal, and fails on any difference from what is committed, for every
language that has a folder there (`task screens:update` writes them;
`-update -lang de` for one language; `en-XA` is a pseudo-language whose
words are longer than any real one's). It takes seconds;
`scripts/screens.sh` does the same in tmux, slowly, for the few screens
a test cannot capture. `scripts/demo.tape`
records the GIF above with [VHS](https://github.com/charmbracelet/vhs)
(see the comment at its top). Tests never touch real data: inside a test binary the engine
refuses any path outside the temporary directory.

To add a module, read [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). To
add a language, read [docs/TRANSLATING.md](docs/TRANSLATING.md). To lay out
a screen before it is built, open the screen designer,
`tools/designer/index.html`, in a browser: see
[docs/DESIGNER.md](docs/DESIGNER.md).

### Releasing

A release is made by pushing a tag. On `main`:

```sh
git tag -a v0.1.1 -m "broom 0.1.1"
git push origin v0.1.1
```

The `release` workflow runs the same checks as every pull request (`check`,
`macos`, `trivy`; they live in `.github/workflows/checks.yml`, which `ci.yml`
and `release.yml` both call, so the two cannot drift apart) and then
[GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`): it builds the
universal macOS binary, creates the GitHub release with the archive and
`checksums.txt` using the workflow's `GITHUB_TOKEN`, and commits the
Homebrew cask to [adzpm/homebrew-tap](https://github.com/adzpm/homebrew-tap)
over SSH. The push to the tap uses a deploy key with write access to that one
repository; its private half is the `HOMEBREW_TAP_DEPLOY_KEY` Actions secret
of this repository. If the secret is missing the workflow fails before it
releases anything. A published tag is never moved: if a release fails, fix
the cause and tag the next version. `task release:check` validates the
GoReleaser config and `task snapshot` builds a local snapshot without
publishing.

When GitHub cancels a job of `ci` or `release` because no hosted runner
took it (mostly `macos`, after 15 minutes in the queue), the
`rerun-unacquired` workflow re-runs the failed jobs of that run by itself, at
most twice, so a release held up that way goes out without anyone touching
it; `scripts/rerun-unacquired.sh` decides, and never re-runs a real failure
alone or a run that a person or a newer push cancelled.

## License

[MIT](LICENSE)
