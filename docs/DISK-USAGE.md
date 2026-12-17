# Disk usage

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
| `v` | the volume: free and purgeable space, local snapshots |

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
the view only measures.

## The volume

Under the list, the volume the measured place is on: its size, what is
used, what is free, and on APFS what of the used space is *purgeable*:
what macOS frees by itself when space is needed (caches it may drop,
local Time Machine snapshots it may remove). The line under it says what
Finder calls "Available" (free and purgeable together) and how many local
snapshots the volume has. The folders are shown as soon as they are
measured; these lines say "asking macOS…" until macOS has answered, at
most ten seconds for all its answers together. The answer is only ever
shown for the place it was asked about: measuring another place gives
up the question about the one on screen (its lines then say so, and `r`
asks again), and measuring a folder again leaves it running. `v`, shown
at the start of the volume line (and among the keys of a wide
terminal), shows all of it on a page of its own:

```
  ~ · /System/Volumes/Data · apfs

  Capacity       494 GB
  Used           331 GB  all the volumes of its APFS container together
  Free           163 GB  can be written right now (Avail in df)
  Purgeable      1.8 GB  macOS frees it by itself when space is needed
  Available      165 GB  free and purgeable together, as Finder counts

  LOCAL SNAPSHOTS · 3
  14 Dec 2026 10:05  Time Machine  purgeable
  14 Dec 2026 11:05  Time Machine  purgeable
  date unknown       other         com.example.backup.nightly · not purgeable
  Sizes: not reported by macOS.
  The sealed system of macOS, on /, is a snapshot as well: it is macOS itself,
  not space to get back, and is not counted here.

  GETTING THE SPACE BACK
  broom removes no snapshot. You can, in Terminal, without administrator
  rights:
    tmutil deletelocalsnapshots 2026-12-14-100512
      removes the Time Machine snapshots of that date, on every disk
    tmutil thinlocalsnapshots / 10000000000 4
      removes Time Machine snapshots to free up to 10 GB
```

Why `df` and Finder disagree: `df` (and *Free*) counts what can be
written right now; Finder's *Available* adds what macOS would purge to
make room. *Used* on APFS is every volume of the container together
(the system, the data, the VM swap, the recovery), because they share
one pool of space; `df -h /` shows the sealed system volume alone, a few
GB, in its *Used* column. The masthead of the main screen says the
volume's free space in the same sense as *Free* here.

The same numbers under their names in each place (the JSON names are
those the report had before, and stay for scripts):

| On the screen | `--json` (`volume`) | `df` | Finder | From |
|---|---|---|---|---|
| Capacity | `capacity` | Size | Capacity | `statfs` blocks |
| Used | `used` (`capacity` less `free`) | (the volume's own only) | (Finder's Used is this less Purgeable) | `statfs` |
| Free | `available` | Avail | | `statfs` f_bavail |
| (not shown) | `free` | | | `statfs` f_bfree, blocks reserved for the system included; the same as `available` on APFS |
| Purgeable | `purgeable` | | Purgeable | Foundation |
| Available | `available_with_purgeable` | | Available | `available` + `purgeable` |

Where the numbers come from, without administrator rights and without
anything that asks for a permission:

- *Capacity*, *Used*, *Free*: the statistics of the filesystem
  (`statfs`), the numbers of `df`.
- *Purgeable*: Foundation's volume capacity for important use
  (`NSURLVolumeAvailableCapacityForImportantUsageKey`, Apple's measure of
  what can be had for something the user asked for) less the available
  capacity, read through `osascript -l JavaScript`, which calls Foundation
  in its own process and sends no Apple event to any application. Go
  cannot call Foundation without cgo, and broom has none.
- *Snapshots*: `diskutil apfs listSnapshots -plist`, which lists them
  by name. Whose a snapshot is comes from its name:
  `com.apple.TimeMachine.<date>.local` is Time Machine's, and carries its
  date (exactly as Time Machine writes it: a name with anything else in
  that place is "other", and no command is printed for it);
  `com.apple.os.update-...` is a snapshot of a macOS update. On the
  system volume, `/`, that snapshot is the sealed system itself: every
  Mac has it, macOS runs from it, it is not space to get back, so it is
  not counted and the page says what it is in one line. Anything else
  belongs to another application, and is shown by its name. Measuring
  the home folder or the whole disk lists the snapshots of both volumes
  of the startup disk. The page lists the first 1,000 (oldest first) and
  counts the rest. diskutil says whether macOS may remove a snapshot by
  itself (*purgeable*) but neither it nor `tmutil` reports the size of a
  snapshot, or the date of one that is not Time Machine's: those are
  shown as not reported, never as a number broom made up. Disk Utility
  shows the sizes (View > Show APFS Snapshots).

A value macOS did not give is *unknown*, never zero: on a volume that is
not APFS (an SD card in HFS+, an exFAT stick, a network share), on a
volume Foundation does not measure (an attached disk image says nothing
is available for important use while it has free space), when a tool
does not answer within ten seconds, or when its answer is not what broom
understands. A volume broom cannot read at all says so instead of
its totals.

### Removing snapshots

broom shows snapshots and never removes one. For the user who wants the
space now, the page names the commands, which nobody needs administrator
rights for (checked on macOS 27.2, on snapshots made for the test and
removed again):

| Command | Administrator rights | What it removes |
|---|---|---|
| `tmutil localsnapshot` | no | (makes one, of every APFS volume Time Machine backs up; also when no backup disk is set) |
| `tmutil deletelocalsnapshots <date>` | no | the local Time Machine snapshots of that date, on every mounted disk |
| `tmutil thinlocalsnapshots <mount point> <bytes> <urgency>` | no | Time Machine snapshots of that volume, as many as it takes |
| `diskutil apfs deleteSnapshot <volume> -name <name>` | yes, by its manual ("ownership of the affected disks", and the internal disk belongs to root) | any snapshot, Time Machine's or not |

The `diskutil` line was not tried: diskutil works through DiskManagement,
the framework of Disk Utility, and that it would not put a password
dialog on the screen could not be known without running it. A
snapshot of a macOS update or of a backup application belongs to them:
tmutil does not touch it. Every snapshot that goes is a moment Time
Machine (or that application) can no longer restore.

```sh
broom scan --module diskusage                      # the home folder, one level, and its volume
broom scan --module diskusage --depth 3 --json     # three levels, for scripts
broom scan --module diskusage --path /Volumes/Backup
```

`broom scan --module diskusage` prints the volume as the page shows it,
after the folders. In `--json`, `volume` holds `capacity`, `free`
(including blocks reserved for the system), `available` (what `df` calls
available), `used`, `type` and `mount`, and:

- `purgeable` and `available_with_purgeable` (Finder's *Available*), in
  bytes, or `null` when macOS did not say, with `purgeable_note` saying
  why;
- `snapshots`: a list, empty when there are none, `null` when they could
  not be listed (`snapshots_note` says why), at most 1,000 of them, with
  `snapshots_total` saying how many diskutil listed. Each has `name`,
  `uuid`, `volume`, `kind` (`time-machine`, `macos-update`,
  `macos-system` for the sealed system on `/`, or `other`), `date`
  (RFC 3339, `null` when its name does not say), `purgeable` (`null` when
  diskutil did not say) and `size`, always `null`, with `size_note`.

`volume` is `null` when the volume could not be read, and `volume_note`
says so.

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
