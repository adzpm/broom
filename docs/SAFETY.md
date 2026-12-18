# How removal is kept safe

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

Nothing in `/System`, `/usr`, `/bin`, `/sbin` and the other trees of the
system is ever touched, with one exception: Homebrew's record of a cask
in `/usr/local/Caskroom`, Intel's Caskroom. The uninstaller moves the
record of a cask (`<prefix>/Caskroom/<token>`) with the application
the cask installed, so that Homebrew no longer lists it, and
`internal/safedelete/caskroom.go` is where the protection of `/usr` is
lifted for exactly that: the folder of one cask, a direct child of the
Caskroom, named by the rule letter for letter, to the Trash and back.
Nothing deeper in a Caskroom goes, nothing goes from it for good, the
Caskroom itself never goes, and every other check above holds for the
record as well. The same holds in `/opt/homebrew/Caskroom`. A Homebrew
elsewhere, named only by `HOMEBREW_PREFIX`, is shown and never moved.

A folder named by an environment variable (`OLLAMA_MODELS`, `HF_HOME` and
their kin) is looked at only when it lies inside the home folder (not the
home folder itself), on its volume, with no symbolic link on the way, and
neither at nor above anything on the denylist nor inside a place whose
content the denylist protects (the user's own folders, iCloud Drive and
other synced storage, keys, mail); otherwise nothing there is declared,
listed or opened, and broom says the place was not scanned, and why. The
one rule outside the home folder, the macOS installers in `/Applications`,
names `Install macOS *.app` and takes only a bundle whose identifier is
Apple's installer's.

An entry the scan could not read in full, that holds a folder of
another user's, or that holds something locked (Finder: Get Info,
Locked), is never selected for you. One it could not open at all
(`no access`) cannot be selected. One it could read only in part
(`partly readable`) does not go whole: removed for good, what can be read
goes and the rest stays where it is; to the Trash, it is refused, because
nothing tells what the part that could not be read holds, and the
interface does not let it be ticked. One that holds another user's folder
(`another user's`), removed for good, keeps what that folder holds; one
that holds something locked (`locked`) keeps what is locked: broom never
unlocks it. To the Trash, such a folder or a locked file inside goes
along; an entry that is one itself cannot move, and cannot be ticked.

## The exceptions for simulator devices

The names above that are protected wherever they are have two exceptions,
both in one place (`internal/safedelete/devices.go`), approved by the
owner, and for one thing only: a whole simulator device moved to the
Trash by the rule of simulator devices of the junk cleanup. A device is a
folder of CoreSimulator's device set, and under `data` the file system of
a simulated iPhone, which keeps its own stores there:

- `.DocumentRevisions-V100`, `.Spotlight-V100` and `.fseventsd` standing
  directly in `~/Library/Developer/CoreSimulator/Devices/<UDID>/data/`;
- a `.photoslibrary` standing directly in
  `~/Library/Developer/CoreSimulator/Devices/<UDID>/data/Library/Photos/Libraries/`.

They hold only when the entry is the whole device folder, its name a UDID
of the form CoreSimulator gives, directly in the device set; the device
is one that scan read from the device set on disk (its `device.plist`),
and its `device.plist` still says it is shut down right before the move,
with no simulator running off it; and
each excepted entry is a real directory on the device's volume, reached
through real directories (the look through the device never follows a
link). The same names deeper in a device, directly in the device folder,
in `Devices` itself, anywhere else on disk, and for every other module
and rule stay protected; a path named on the command line for another
module never reaches them. A device that holds anything else the engine
protects is refused, and the scan lists it as staying, with the reason
and the command to remove it yourself. Switched off
(`safedelete.DeviceExceptions`), every device that ran is listed so.

## What another program removes

Docker's images and records of its build cache are not files of this Mac
broom can move to the Trash. The Docker daemon that keeps them removes
them, and nothing brings them back: this is one of the two exceptions
to "what does not come back goes to the Trash" (the other is a local
Time Machine snapshot you select, see
[Local Time Machine snapshots](#local-time-machine-snapshots)), and it
is written into the confirmation, above the exact requests. It is held to what a build or a
pull makes again; what holds data (stopped containers, volumes) is
listed and never removed, and simulator runtimes are listed only.

- broom speaks only to a Docker daemon of this Mac, over its unix socket,
  found the way `docker` finds it but by reading files, without
  connecting anywhere. An endpoint of another machine is one listed line,
  and nothing is dialed. broom runs no `docker`, no `ssh`, no plugin.
- The socket and every folder on the way to it belong to you or to root,
  and no other user may change them; once connected, broom asks the
  kernel which user answers on the socket it reached, and goes on only
  for you or root: so it is never another user's socket.
- Every request goes to exactly the socket that was checked, and names
  it, in version 1.44 of the API: the confirmation and both lines of the
  removal log show it as the `curl` command that sends the same request.
- The requests are a short list of exact shapes, checked before a
  connection is made: one image by ID or one reference of it, never
  forced; records of the build cache by their IDs, anchored so that the
  daemon's pattern match takes those records and no other. A prune whose
  answer names any other record stops the run. Never a prune of images,
  containers, volumes or the system.
- Right before the requests broom asks once more whether the entry may
  still go: an image a container started using, or whose references
  changed, stays; a record a build started using, or an image started
  sharing, the daemon keeps.
- What the run reports is read from the daemon after it: an image still
  there is not called removed, and records still there are named with
  why they stayed.
- What the daemon answers is untrusted: bounded, decoded field by field,
  and no name of the wrong form ever goes into a request.

Each request is written to the removal log before it is sent and again
after, and one whose first line cannot be written is not sent.

The scan runs no other program to list the simulators: it reads them
from disk. After you confirmed, `xcrun simctl delete` makes
CoreSimulator forget a device broom already moved to the Trash, and only
when simctl's own idea of where the device keeps its data is exactly the
folder that moved and nothing is there any more: simctl deletes what it
finds there for good. See [Docker and Xcode simulators](DOCKER-AND-SIMULATORS.md).

## Local Time Machine snapshots

The other exception to "what does not come back goes to the Trash": a
local Time Machine snapshot is not a file, the engine never removes
one, and it cannot go to the Trash. Unlike caches and logs, it does not
grow back by itself: it is a moment your Mac can be restored to. It goes only when you select it on the page of a
volume in Disk usage, or name it by its date with `broom clean --module
diskusage --snapshot <date>`, and it is fenced the way a launchctl
command is:

- only a snapshot named exactly as Time Machine names it is offered;
  the sealed system of macOS, the snapshots of updates and those of
  other applications never are;
- the confirmation says, in those words, that it does not go to the
  Trash and `broom undo` cannot bring it back, and of a backup elsewhere
  only what broom established: that no Time Machine disk is set up, or
  that it has not checked whether a backup holds these moments; the
  answer taken without a word is no;
- the command is `tmutil deletelocalsnapshots <date>`, one per snapshot,
  shown in the confirmation and run as shown; a test holds tmutil to
  that form and the date to the form of a Time Machine date, so that no
  mount point and no thinning ever reaches it;
- tmutil takes the date on every mounted disk, so a date any other
  mounted volume has a snapshot of is refused, whatever its UUID;
- a volume whose own mount point is at or below an excluded path keeps
  its snapshots (an exclusion inside a volume does not);
- right before each command broom looks again: still listed, still Time
  Machine's, no backup running, nothing restoring from Time Machine, not
  mounted; what cannot be read keeps the snapshot;
- every command is written to the removal log before and after, and
  one that cannot be written does not run; once started it is let
  finish (the terminal's Ctrl-C does not reach it), and what became of
  the snapshot is what the list read afterwards says;
- the rule `diskusage-snapshots` can be switched off like any other.

See [Removing snapshots](DISK-USAGE.md#removing-snapshots).

Every removal is recorded in `~/Library/Logs/broom/removals.jsonl`, with
the original path and, for what went to the Trash, the exact path it has
there. A line is written before an entry is touched and another after; if
the log cannot be written, nothing more is removed.

Putting an entry back from the Trash goes through the same package and
the same discipline: directories are opened one by one without following
a link, the entry must be the object the log describes, the original path
is checked against the denylist again, and the move refuses to replace
anything.

In the interface the confirmation names every entry that is about to go,
and every command that is about to run.


More in [ARCHITECTURE.md](ARCHITECTURE.md).
