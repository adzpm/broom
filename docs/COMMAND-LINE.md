# Command line

```sh
broom scan                 # list what could be cleaned; changes nothing (see below for duplicates)
broom scan --json          # the same, for scripts
broom rules                # every rule, with its risk
broom clean --dry-run      # list what clean would remove; changes nothing
broom clean                # the same list, then asks before removing
broom clean --yes          # remove without asking
broom clean --yes --rule npm-cache --rule go-build-cache
broom clean --module diskusage --snapshot 2026-12-14-100512   # one local Time Machine snapshot, for good
broom undo                 # list the runs that moved something to the Trash
broom undo --last          # put back what the most recent of them trashed
broom updates              # which applications have a newer version; from disk only
broom updates --check      # also ask the Sparkle feeds and the App Store, over HTTPS
broom config get           # every setting and its value
broom config set language ru
broom --lang ru scan       # in Russian this once
broom --version
```

`broom clean` without `--rule` takes what the interface would preselect
(in the junk cleanup that includes Docker's build cache and dangling
images, which Docker removes by the commands the listing shows; see
[Docker and Xcode simulators](DOCKER-AND-SIMULATORS.md)).
Docker images, simulator devices and simulator runtimes are never
preselected: naming their rule takes nothing, and `--path` takes them by
the name `broom scan` prints (`docker:image/sha256:...`,
`simctl:runtime/...`, a device's folder), all of them or none. The
listing says, after the entries, what goes with them that their lines do
not name: the pairing of a paired simulator device (see
[Docker and Xcode simulators](DOCKER-AND-SIMULATORS.md)). An image of
Docker goes alone, without the images it is built on.
With `--rule` it takes exactly those rules, caution ones included. Data of
running applications is skipped unless `--include-running` is given.
Entries a scan holds back on its own (caches of macOS services, folders it
cannot attribute to an application, entries that hold more than junk, see
[What is listed and not selected](RULES.md#what-is-listed-and-not-selected),
and the caches of applications
[held back out of caution](RULES.md#held-back-out-of-caution))
are never taken from the command line: not by a plain `clean`, nor by
`--rule`, `--include-running` or `--path`, which says so and points to
the interface, where such an entry can be checked. What a process holds open is in use, as
the data of a running application is. When broom cannot read which
files are open (lsof does not answer), nothing that goes for good is
selected: `scan` and `clean` print a warning saying so (`broom scan
--json` has it in `warnings`), each such entry is marked `open files
unknown`, and a `clean` that was asked for such an entry (by its path,
by its rule, or, with neither, as a plain clean of what is safe) takes
what it can and ends with an error ("broom could not read which files
are open: nothing that goes for good was removed"), so that a script
can tell it from a run with nothing to clean. A run asked only for what
does not go for good (a rule that moves to the Trash, an entry of
`~/.cache` by path) does it all and ends without that error. A dry run only shows it; with
`--include-running` what is in use is taken anyway, and the run ends
without that error.
An entry the scan could read only in part (`partly readable`), that
holds another user's folder (`another user's`: one of root's that a
command run with `sudo` left), or that holds something locked in Finder
(`locked`), cannot go whole: `clean` takes it only
when its rule is named with `--rule` (or the entry with `--path`, for the
rules taken by path), and then reports it as failed and exits with an
error. `scan` and a plain `clean` say how many of each a plain clean
leaves, and how to take what can go of them. One it could not read at
all (`no access`) is never taken, by rule or by path. Full Disk Access is
suggested only for what macOS privacy protection refused; of what file
permissions closed (another user's folder, one of root's after `sudo`)
broom says that Full Disk Access would not open it.
Local AI models, macOS installers and the entries of `~/.cache` are taken
only as paths named with `--path`, all of them or none: naming their rule
with `--rule` takes nothing, and says so. Ollama's folder is listed only,
and taken neither way.
Without `--yes` and without a terminal to answer in, `clean` removes
nothing and exits with an error. Rules are named with `--rule` only: any
other argument is an error, not something silently ignored. Ctrl-C at a
`[y/N]` question ends the command there: nothing is removed, and what is
typed afterwards is not an answer.

`--snapshot <date>` (with `--module diskusage` only) removes local Time
Machine snapshots, named by the date `broom scan --module diskusage`
shows, all of them or none, for good: a snapshot does not go to the
Trash, and `broom undo` cannot bring it back. `--dry-run` lists the same
commands and runs none; without a terminal it needs `--yes`. It is a
flag of `clean` because removing is what `clean` does, and because it
works as `--path` does for the modules that never choose for you: only
what is named, and if one of them cannot go, none is removed (once
commands run, a later snapshot may still be refused at its second look
after an earlier one went: the summary says so). It comes alone, without `--path`, `--rule`
or `--include-running`. See
[Removing snapshots](DISK-USAGE.md#removing-snapshots).

A scan changes nothing on disk, with one exception that cannot be had
otherwise: the duplicate finder reads the files it compares, and macOS
then moves their access times (see [Duplicate files](DUPLICATES.md)).

A file name may hold a line feed, an escape sequence that clears the
screen, a mark that turns the direction of the text. What the commands
print for a person never passes such a character on: a name that has one
is printed in double quotes with it written out
(`"~/Downloads/a\x1b[2J\nb"`), on one line, and nothing else that reaches
the terminal can move the cursor either. `--json` output is for programs
and holds every name exactly, in the escapes of JSON.

In `broom scan --json`, `access` tells how much of an entry broom could
read and may remove: `full`; `partial`, part of it could not be read
(`partly readable`); `none`, it could not be read at all (`no access`);
`held`, it holds a folder of another user's that broom may not empty, or
is one and goes to the Trash (`another user's`); `locked`, it holds
something locked in Finder, or is locked and goes to the Trash
(`locked`; a locked file by itself too). Whether broom may empty a
folder of another user's, the system says, access control lists and
groups included: a list that lets you add entries and not delete them
does not count. Only `full` is ever `selected`. `along`, when there, is
what goes with the entry that its line does not name: `pair`, a simulator
device paired with another, whose pair simctl drops; `maybe-pair`, a
phone or a watch whose pairs broom could not read.

`broom updates` is the one command that can go online, and only with
`--check`: it then asks the Sparkle feed each application names and
Apple's App Store lookup, over HTTPS, and nothing else (see
[Application updates](UPDATES.md#privacy)). Without `--check` it prints
what is known from disk. `--json` gives each application a `status` of
`update_available`, `up_to_date`, `no_update_known` (old Homebrew
data offers nothing newer), `unknown`, `could_not_check` or
`not_checked`. `broom scan`, `clean` and `rules` refuse the module and
point at `broom updates`.
