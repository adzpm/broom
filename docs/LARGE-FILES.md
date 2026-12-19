# Large and old files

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
`lsof`, right before the confirmation. A file that macOS only reads
(Spotlight's importer indexing it, Quick Look drawing its icon) is not in
use: see [What macOS only reads](RULES.md#what-macos-only-reads). When the list of open files cannot be had in full (lsof
failed, was stopped at its time limit, or its output was cut short),
every file counts as possibly open, never as free: the scan says so in a
warning (`warnings` of `broom scan --json`, and printed by `scan` and
`clean`), and a file named with `--path` is refused unless
`--include-running` is given.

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
