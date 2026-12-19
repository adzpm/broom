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
| `r` | measure the current folder again; on the volume page, ask macOS about the volume and its snapshots again too |
| `t` | move the entry to the Trash (lists it and asks first) |
| `o` | measure another location |
| `v` | the volume: free and purgeable space, local snapshots |
| `space` | on the volume page: select a Time Machine snapshot |
| `x` | on the volume page: remove the snapshots selected, for good (lists them and asks first) |

A folder broom cannot read shows `unknown`, not zero, and the folders
above it show their size as a lower bound (`≥`). An entry whose access
control list denies reading its attributes (`chmod +a "everyone deny
readattr"`; `ls -l` cannot show it either) is measured all the same on
APFS and HFS+, from the listing of its folder; broom 0.2.0 showed it as
`unknown`. It cannot be moved to the Trash from here, as before. Moving to the Trash goes
through the same checks and confirmation as cleaning: protected places are
refused with their reason, and no file is ever removed for good (the one
thing this view removes for good is a local Time Machine snapshot you
select, see [Removing snapshots](#removing-snapshots)). A folder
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
  ◻ 14 Dec 2026 10:05  Time Machine  2026-12-14-100512 · purgeable
  ◻ 14 Dec 2026 11:05  Time Machine  2026-12-14-110508 · purgeable
  · date unknown       other         com.example.backup.nightly · not purgeable
  Sizes: not reported by macOS.
  The sealed system of macOS, on /, is a snapshot as well: it is macOS itself,
  not space to get back, and is not counted here.

  GETTING THE SPACE BACK
  Select a Time Machine snapshot with space and press x to remove it for good:
  broom lists it and asks first. From the command line:
    broom clean --module diskusage --snapshot 2026-12-14-100512
      removes that snapshot for good: it does not go to the Trash
  Or, in Terminal, without administrator rights:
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

A local Time Machine snapshot is a moment your Mac can be restored to.
broom removes one when you select it, and only then. Unlike caches and
logs, which broom also removes for good, a snapshot does not come back
by itself. It does not go to the Trash, `broom undo` cannot
bring it back, and files changed or deleted since that moment can no
longer be restored from it. Nothing is ever selected for you.

On the volume page the Time Machine snapshots have a box: `↑` `↓` move
between them, `space` selects, `x` removes what is selected. broom looks
at them once more and shows the confirmation: what it costs, in those
words; what broom established of a backup elsewhere, which is at most
that no Time Machine disk is set up (`tmutil destinationinfo -X`, which
needs no permission, says so) and otherwise that broom has not checked
whether a backup elsewhere holds these moments; and every snapshot with
the exact command that removes it. `y` removes them; `n`, `esc` and
`enter` go back. The summary says what is gone, by the list read again
afterwards, and the free space of each volume before and after.

```
  REMOVE 1 LOCAL SNAPSHOT FOR GOOD
  It does not go to the Trash, and broom undo cannot bring it back: files
  changed or deleted since that moment can then no longer be restored from it.
  No Time Machine disk is set up.

  14 Dec 2026 10:05  on /System/Volumes/Data
    com.apple.TimeMachine.2026-12-14-100512.local
    tmutil deletelocalsnapshots 2026-12-14-100512
  Every command is written to the log before it runs.
```

From the command line, by the date the page and `broom scan --module
diskusage` show (repeat `--snapshot` for several; if one of them cannot
go, none is removed):

```sh
broom clean --module diskusage --snapshot 2026-12-14-100512 --dry-run
broom clean --module diskusage --snapshot 2026-12-14-100512
```

`--dry-run` lists the same and changes nothing; without a terminal to
answer in, `--yes` is needed. `--snapshot` takes no `--path`, `--rule`
or `--include-running` with it: snapshots are removed in a command of
their own. The rule is `diskusage-snapshots`; switched off in the
configuration, no snapshot is removed, from the page or the command
line ("the rule diskusage-snapshots is switched off in the broom
configuration"), and while the configuration cannot be read in full,
none is either.

What is offered, and how it goes:

- Only a snapshot named exactly as Time Machine names it,
  `com.apple.TimeMachine.<date>.local`, on the volume the page shows. The
  sealed system of macOS, the snapshots of macOS updates and those of
  other applications are listed and never offered, by any route.
- Exclusions hold here too, by one rule: the snapshots of a volume are
  kept when the volume's own mount point is at or below a path the
  configuration excludes (for the startup disk: `/`,
  `/System/Volumes/Data`, or a folder above it such as `/System`). They
  are listed, cannot be selected, and the page says why; the command
  line refuses them with "excluded in the broom configuration". An
  exclusion of something inside a volume (`~/Projects`,
  `/Volumes/Backup/Photos`) does not keep that volume's snapshots.
- One command per snapshot: `tmutil deletelocalsnapshots <date>`, the
  date exactly as in the name. Never `tmutil thinlocalsnapshots` (it
  picks the snapshots itself), never a mount point (it takes every
  snapshot of the disk), never `diskutil apfs deleteSnapshot`.
- tmutil removes the snapshots of that date on every mounted disk, so the
  one rule is: when any other mounted volume lists a snapshot whose name
  holds the date, the snapshot stays, whatever that other snapshot's
  UUID (a copy made with `asr` carries the very names and UUIDs of its
  source, and is another disk all the same). The page does not offer
  such a snapshot and says why once; the command line and the second
  look refuse it.
- Right before each command, broom looks again, and the snapshot stays
  when it is not listed any more (or a snapshot of another identity has
  its name), is not Time Machine's, or when:
  - Time Machine is backing up: `tmutil status -X`, which any user may
    run, says `Running`;
  - something may be restoring from it: `tmutil` (as in `tmutil
    restore`), the Time Machine browser (`Time Machine.app`) or Migration
    Assistant is running, from the list of processes;
  - it is mounted: the table of mounts names it (`<name>@<device>`; the
    Time Machine browser mounts the snapshots it shows). On macOS 27.2
    tmutil removed a snapshot that was mounted and unmounted it from
    under whoever was reading it: that is why this is looked at.
  What cannot be read (the status, the processes, the mounts, a volume
  that does not answer) keeps the snapshot: in doubt, it stays. A restore
  that runs in another way (from the Recovery system, from another Mac)
  cannot be seen from here.
- Every command is written to `~/Library/Logs/broom/removals.jsonl`
  before it runs and after (`state-start`, `state-done`, action
  `delete-snapshot`); a command that cannot be written does not run, and
  none runs after it. An outcome that cannot be written is said.
- A command that has started is let finish. The snapshot is gone a
  second or two after tmutil starts, while tmutil takes 5 to 30 s to
  return, so a tmutil stopped half way has usually removed it. tmutil
  runs in a process group of its own, which the Ctrl-C of the terminal
  does not reach; Ctrl-C, SIGTERM and a closed terminal (SIGHUP) stop
  what would come after it, and broom, on the command line and in the
  interface alike, waits for the outcome and writes it to the log before
  it exits (the screen of the interface is gone then; the log has it);
  and broom waits for tmutil up to ten minutes, then leaves it running
  rather than stop it. The wait is said: the command line
  prints, before each command, that it runs and is let finish, and again
  on every Ctrl-C; in the interface the page of the removal says it, and
  `esc`, `q` and Ctrl-C (the key hint says "stop the rest") say that the
  command is being let finish and stop only what would come after it.
- Afterwards the snapshots are listed again, the volume of each alone
  (another disk attached or ejected meanwhile does not hide the answer),
  and what became of each is what the list says, whatever tmutil
  answered: one no longer listed is removed (with what tmutil said, if
  it failed); one still listed is not; one whose volume could not be
  listed again, or whose disk is no longer mounted, "may have been
  removed: could not be checked", and is counted as neither. The last
  line says all three counts: it never says that none was removed while
  one could not be checked.
- "If one cannot go, none is removed" holds for the plan. Once commands
  run, a later snapshot may be refused at its second look after an
  earlier one went; the summary says so.
- macOS does not say how much a snapshot held, so broom does not say
  what it freed: it says the free space of each volume a command ran on,
  before and after, which also counts whatever else was written
  meanwhile (APFS may give the space back a little later).
- `broom undo` lists a removed snapshot as gone for good, and offers
  nothing of it; one whose command did not end well, or whose outcome
  was never written, is listed as one that may have been removed.

All of this needs no administrator rights (checked on macOS 27.2, on
snapshots made for the test and removed again):

| Command | Administrator rights | What it does | broom |
|---|---|---|---|
| `tmutil localsnapshot` | no | makes one, of every APFS volume Time Machine backs up; also when no backup disk is set | never runs it |
| `tmutil deletelocalsnapshots <date>` | no | removes the local Time Machine snapshots of that date, on every mounted disk | runs it, for the snapshots you select |
| `tmutil status -X` | no | says whether a backup runs | reads it before removing |
| `tmutil destinationinfo -X` | no, and no Full Disk Access either | lists the Time Machine disks set up | reads it for the confirmation |
| `tmutil thinlocalsnapshots <mount point> <bytes> <urgency>` | no | removes Time Machine snapshots of that volume, as many as it takes | never runs it; the page shows it for you |
| `diskutil apfs deleteSnapshot <volume> -name <name>` | yes, by its manual ("ownership of the affected disks", and the internal disk belongs to root) | any snapshot, Time Machine's or not | never runs it |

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

## How the walk reads a folder

On APFS and HFS+, broom opens each folder once and reads its entries
together with their attributes (size on disk, identity, type, dates),
some hundreds at a time, with `getattrlistbulk(2)`
([bulk_darwin.go](../internal/modules/diskusage/bulk_darwin.go)). On any
other filesystem (ExFAT, network volumes), and for a folder whose bulk
listing fails part-way, it lists the folder by name and asks for each
entry's attributes on its own, as broom 0.2.0 did for every folder.
Either way each entry is described as `lstat` describes it
([equivalence_darwin_test.go](../internal/modules/diskusage/equivalence_darwin_test.go)),
but for an entry whose access control list refuses `lstat`, which only
the bulk listing measures (above).

The tree keeps every folder and file measured, so that the screen can be
browsed. On the data of the benchmark (`bench home`, 650,342 entries), the
walk's live heap with the result kept is about 108 bytes an entry
(`BenchmarkScan`,
[walk_bench_test.go](../internal/modules/diskusage/walk_bench_test.go)).
While a walk runs, the garbage collector's target is 20 (`walkGCPercent`,
[walk.go](../internal/modules/diskusage/walk.go)), which keeps the peak
close to what is live.

On GitHub's `macos-26` runners, run
[50513351001](https://github.com/adzpm/broom/actions/runs/50513351001)
timed broom 0.2.0, this walk and Mole 1.77.0 together, interleaved on each
of its own three runners, on one set of data: the benchmark's data as it
was before the Electron profiles were added, 72 files fewer (see
[Benchmarks](BENCHMARKS.md) for the method and the data). The build timed
there, f8a418e2, has the disk-usage module of 0.2.1 but for tests.
Medians:

| Mode | Runner | 0.2.0 | this walk | Mole | this walk / 0.2.0 |
|---|---|---|---|---|---|
| cold | 1 | 19.9 s | 11.7 s | 14.4 s | 58.7% |
| cold | 2 | 14.5 s | 9.66 s | 10.5 s | 66.7% |
| cold | 3 | 12.7 s | 10.2 s | 10.9 s | 80.6% |
| first look | 1 | 17.0 s | 9.94 s | 13.2 s | 58.5% |
| first look | 2 | 13.9 s | 8.66 s | 11.0 s | 62.2% |
| first look | 3 | 14.8 s | 9.25 s | 11.1 s | 62.6% |
| repeat look | 1 | 17.4 s | 10.7 s | 4.44 s | 61.7% |
| repeat look | 2 | 17.1 s | 10.1 s | 4.08 s | 59.2% |
| repeat look | 3 | 15.2 s | 11.0 s | 4.23 s | 72.6% |

The walk took 58.5 to 80.6% of 0.2.0's time (the ratio of the medians,
computed from the run's timings). Against Mole in the same run: 0.2.0 was
slower on every runner cold and on a first look; the walk was faster on a
first look on runners 1 and 3 (Mole's median over its 1.33 and 1.20) and
cold on runner 1 (1.23), with no measurable difference on the others; on a
repeat look Mole, answering from its cache, was faster than both. The peak
memory of the largest process (`/usr/bin/time -l`, the median of two runs
a runner): 0.2.0 281 to 292 MB, the walk 167 to 176 MB (59 to 61% of
0.2.0's, runner by runner), Mole 30 to 32 MB.
