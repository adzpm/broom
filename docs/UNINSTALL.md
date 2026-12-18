# Uninstalling applications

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
another copy of it is installed anywhere Spotlight knows and is still on
disk. Spotlight can list a copy for a while after it was deleted (with
`rm`, or by another uninstaller); such a copy keeps nothing. A copy that
is there but cannot be read still counts. A copy on a disk that is not
connected is not known (Spotlight answers for the disks that are): what
the application left goes to the Trash with it, and `broom undo` brings
it back.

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
| Homebrew's record of a cask that does more than its application | Left to Homebrew, with the `brew uninstall --cask` command that removes all of it. broom runs no `brew` command. |
| What only the receipt of a package names | Listed, never removed: a receipt is a claim of whoever built the package. The receipt itself stays too; removing it needs an administrator. |

Applications from the App Store are removed like any other; the App Store
can install them again.

## Applications Homebrew installed

An application installed as a Homebrew cask says so in the list (`cask
zed`) and in its details. Homebrew counts a cask as installed while its
record is there: the folder `<prefix>/Caskroom/<token>`, which holds
`.metadata/<version>/<timestamp>/Casks/<token>.json` (Homebrew's
`cask/caskroom.rb`). broom reads the Caskroom of `/opt/homebrew`, of
`/usr/local` and of `$HOMEBREW_PREFIX`, and the definition Homebrew keeps
there of what uninstalling the cask does. It runs no `brew` command.

What broom does with the record of a cask:

- A cask that is its application and nothing else (no `uninstall`
  stanza beyond quitting the application, no `pkg`, no `binary`, no
  script) is removed whole: the application, what it left in your
  Library, and Homebrew's record, all to the Trash. Homebrew no longer
  lists it, and `broom undo` brings all of it back, after which Homebrew
  lists it again.
- Otherwise Homebrew's record stays, listed as `stays: left to
  Homebrew` with the command that removes the cask completely while
  the application is installed, `brew uninstall --cask <token>`, and the
  reason. Once the application is gone, what clears the record is shown
  under leftovers of removed applications (below). broom still offers
  the application and what it left in your Library. The record stays
  when:
  - the cask does more than put its application into place: it installs
    a package, registers a launch daemon, agent or login item, links a
    command or shell completions, runs a script or deletes files on
    uninstall, or has a stanza broom does not know. That cannot be
    undone completely without Homebrew, and often not without a
    password; the details name what Homebrew would also remove;
  - broom could not read its definition: it is in Ruby (`.rb`), it is
    broken, it has no artifacts, an `app` stanza has a shape broom does
    not know, or its `variations` or `language_variations` (what differs
    on another macOS, processor or language) change its artifacts;
  - another application of the same cask stays installed (a cask can
    put several into place), where the cask put it or under its name
    anywhere in the list (moved there by hand): Homebrew must keep
    listing the cask that installed it;
  - more than one Homebrew lists the application (Apple silicon's and
    Intel's); the command then names the `brew` of each;
  - you have no right to move the record (another user owns it, or it
    is locked);
  - the Homebrew is one only `HOMEBREW_PREFIX` names: an environment
    variable does not decide what broom moves. A prefix that is not an
    absolute path of plain characters (letters, digits, `. _ + @ -`) is
    not read at all, so that the command broom prints is safe to paste;
  - you excluded it in the configuration; it is then not listed, and the
    details of the application say so.
The list of applications says which of these it is: that the record
goes with the application, that the cask put more in place (with the
command), or that the record stays with Homebrew and the screen of the
application says why.

### Where the application of a cask is

Where a cask put its application is read as Homebrew reads it
(`cask/config.rb`), from the record's `.metadata/config.json`, which
Homebrew reads through a link as well: the `appdir` given to `brew
install --cask` (the section `explicit`), otherwise the one of
`HOMEBREW_CASK_OPTS` when the cask was installed (`env`, most often
`--appdir=~/Applications`), otherwise the one of the section `default`,
otherwise `/Applications`, with `~` for your home folder. A section
Homebrew reads as empty (`explicit` that is `null` or `[]`, `env` that
is `[]`, `default` that is `null`) is read as empty too.

That folder is used only to find the application the cask names in it.
What broom lists and may move stays what is described above:

- a cask installed into `~/Applications`, or into a folder inside
  either Applications folder, is the cask of its application there,
  and goes whole with it like any other;
- a cask installed into a folder broom does not list (another volume) is
  matched to its application there only to know that it is still
  installed: nothing there is listed, and its record is not offered;
- a folder that is not an absolute path (after `~`), has a `..` in it or
  a character that does not print leaves the definition unread: the
  record stays with Homebrew;
- where broom cannot be certain where Homebrew looks, the folder is read
  as before, from `explicit` and `default` only. That is so when there is
  no `config.json`, or its `env` is `null` and `explicit` names no
  application folder: Homebrew then takes the folder from
  `HOMEBREW_CASK_OPTS` in the shell `brew` runs in, which broom cannot
  see. It is so too for a `config.json` Homebrew would not load the cask
  with or would read otherwise than broom: one that is broken, not a
  regular file, larger than broom reads, with a key twice, with a
  section of another type, or with a folder Homebrew cannot expand (a
  NUL, or `~name` for another user, in any of its folders).

### When the application of a cask is not found

A record whose application was dragged to the Trash by hand is what
makes Homebrew list a cask that is not there. Such records are shown
under leftovers of removed applications (`o`), and stay. broom says the
application is gone, and prints the command that removes the record,
`brew uninstall --cask --force <token>`, only when all of this holds:

- broom read the definition, and knows for certain where Homebrew looks
  for the application (above);
- that place is in `/Applications` or `~/Applications`, or a folder
  inside them that broom lists, reached without a link;
- the application is not there, and no application of the same name is
  anywhere in the list (one moved there by hand is still installed, and
  such a record is not shown at all).

`--force` does more than remove the record when the cask does more than
put its application into place: it runs the cask's own uninstall steps
(quitting the application or sending it a signal, wherever it runs;
unloading its launch jobs; removing the files of its packages; and the
rest) against whatever of it is still on this Mac. The note then says
so, in the words the details use for such a cask, always in the same
order. The note also says that, unless `HOMEBREW_NO_AUTOREMOVE` is set,
`brew uninstall` removes the formulae that only the cask needed
(Homebrew's autoremove).

Otherwise the record is listed apart, as one broom cannot judge:
Homebrew lists the cask, broom cannot tell whether its application is
installed, and the note says why. No command is printed for it.

The record is the one thing broom moves from the trees of the system,
and only this: the folder of one cask in `/opt/homebrew/Caskroom` or
`/usr/local/Caskroom`, named exactly, to the Trash. Intel's Caskroom
lies in `/usr/local`, inside `/usr`, which broom otherwise never
touches; see [How removal is kept safe](SAFETY.md).

## Applications a package installed

An application installed by an installer package (`.pkg`) often came
with more than its bundle: plug-ins in `/Library`, a helper daemon, a
command in `/usr/local`. macOS keeps a receipt of every package, a list
of what it installed, which `pkgutil` reads without administrator
rights. When a package installed an application, its details say which,
and list what else the receipt names that is still there (folders other
software uses as well, and Apple's own packages, are left out):

- what lies in a system-wide folder is listed as "needs administrator
  rights" and stays;
- what lies in your home folder, or anywhere you could move it, is
  listed as "named only by a receipt" and stays too, unless the
  leftover rules above find it on their own. A receipt is the word of
  whoever built the package: it is never a reason to move anything, and
  never takes the place of what the leftover rules give to another
  application;
- what it names inside a tree broom never enters (`~/.ssh`, the
  system) or inside a library package or a backup store (a Photos
  library, `Backups.backupdb`) is not looked at; the receipt says that some entries are not
  shown;
- the receipt itself is listed (`/private/var/db/receipts/<id>.plist`)
  and stays: only an administrator can remove it (`pkgutil --forget`),
  and it does no harm;
- an uninstaller of the vendor (`Uninstall Example.app`,
  `uninstall.sh`), in the bundle, next to it or among what the package
  installed, is named as the vendor's own way. broom does not run it.

The receipts are read once per screen, and only when an application is
opened (or by `broom scan --module uninstall`): with a hundred packages,
that takes about half a second. When `pkgutil` fails or hangs a few
times, the rest is not asked about, and the details say that the
receipts could not be read.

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
(`[stays: shared]`, `[stays: left to Homebrew]`, `[stays: named only by
a receipt]`) and does not count it into what the rule takes. The record
of a cask that goes whole is listed with its application and goes with
it (`/opt/homebrew/Caskroom/<token>`). A rule
switched off in the configuration holds for every copy of its
application. What is in `/Library` is listed under
`uninstall-needs-admin` and goes neither by rule nor by path: naming it
with `--path` is refused with "needs administrator rights, which broom
does not use".
