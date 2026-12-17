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
