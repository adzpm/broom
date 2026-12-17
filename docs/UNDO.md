# Undo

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
  folders are never merged. Homebrew's record of a cask never gets a new
  name, `--keep-both` or not: Homebrew would read `zed 2` as another
  cask. It stays in the Trash ("something else is at the original path
  now") until the name is free, for example after `brew uninstall
  --cask zed`.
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
- A local Time Machine snapshot removed in Disk usage did not go to the
  Trash and cannot be brought back, by broom or by anything else. It is
  listed under "Local snapshots removed for good" (on the command line,
  after the runs; in `--json`, `snapshots_removed`) and never offered.
  One whose command did not end well, or whose outcome was never
  written, is listed as one that may have been removed (`failed`,
  `unfinished` in `--json`): a tmutil stopped half way has usually
  removed it.
  `--last` after such a run says that it moved nothing to the Trash.
- Every restore is written to the removal log, and an entry that was put
  back is not offered again.
- Without `--yes` and without a terminal to answer in, `undo` restores
  nothing and exits with an error.

What another program removed is not in the Trash and cannot be put back:
Docker images and records of the build cache (the confirmation said so
before they went). A simulator device goes to the Trash and comes
back with its data; CoreSimulator was told to forget it when it went, so
Xcode and simctl list it again only once the simulator service starts
anew, which a restart of the Mac does. `broom undo` says so after putting
a device back. A phone paired with a watch comes back unpaired. See [Docker and Xcode simulators](DOCKER-AND-SIMULATORS.md).
