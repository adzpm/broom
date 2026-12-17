# Duplicate files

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
