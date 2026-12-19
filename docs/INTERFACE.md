# The interface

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
selected for you. Data of an application that is running, and what a
process of yours holds open, is marked `in use` and is not selected for you
either. An entry the scan cannot vouch for, or one that holds more than junk
(offline music, packages projects use, the newest debug symbols, see
[What is listed and not selected](RULES.md#what-is-listed-and-not-selected)),
is marked `check first`, and its note says why; one that is only listed says why it stays (`needs
admin rights`, `not scanned`, `listed only`, `booted`) and
has no box.

Some entries cannot go whole, and are never selected for you:

- A folder broom cannot open at all is marked `no access` and has no
  box. The cache of a macOS service stays marked `in use`, open or not.
- One it could read only in part is marked `partly readable`: what it
  could not read would stay. Removed for good, it can be ticked by hand;
  what can be read of it then goes, and the summary lists it as failed,
  `partly readable`. One that would go to the Trash has no box, because
  the move refuses a folder it cannot look through; an application in
  the uninstaller whose own bundle is partly readable says so on its
  row, as one that runs or needs admin rights does.
- One that holds another user's folder, such as one of root's that a
  command run with `sudo` left in `~/Library/Caches`, is marked
  `another user's`: broom may not remove what that folder holds. Removed
  for good, it can be ticked by hand: what you own of it goes, and the
  summary lists it as failed, `another user's`. To the Trash it goes
  whole when the folder is inside it; when the entry is that folder
  itself (a `node_modules` of root's after `sudo npm install`, a leftover
  of root's in the uninstaller) it cannot move, and has no box. Whether
  broom may empty a folder of another user's, the system says: a folder
  of root's that the group `staff` may write to, or whose access control
  list lets you delete what is in it, is not another user's in this
  sense; one whose list only lets you add to it is.
- One that is locked, or holds something locked (Finder: Get Info,
  Locked), is marked `locked`: nothing removes a locked file, and broom
  does not unlock what you locked. Removed for good, it can be ticked by
  hand: the rest of it goes, and the summary lists it as failed,
  `locked`. To the Trash it goes whole with a locked file inside, and
  not at all when it is locked itself, which then has no box.

After a failure the summary suggests Full Disk Access only when macOS
privacy protection refused something, which it opens. What file
permissions closed it says so of instead: Full Disk Access would not open
it; an entry that both closed gets both. Of what another user owns or
what is locked, the mark says all there is.

What another program removes (Docker's images and build cache) shows the
command that removes it, in the details and on the confirmation, which
says that it does not go to the Trash. The confirmation also says what
goes with an entry that its line does not name: the pairing of a
simulator device paired with another (a watch with a phone), which
simctl drops and `broom undo` does not bring back. An image of Docker
goes alone: the images it is built on stay, and the next scan lists each
one without a name as a dangling image.

Sizes are what the files occupy on disk, hard links counted once. Freed
space is an estimate: APFS can share blocks between files.

## Motion

The interface moves where it helps: the cursor glides between rows, a
checkbox flashes when it changes, the selected total counts to its new
value, the bar of a scan fills smoothly, and freed space counts up with a
burst of dust. Screens switch at once. Animation never slows a scan or a
clean and never holds a key back; on the main screen it rests after 45
seconds without a key, and then costs nothing.

`BROOM_REDUCED_MOTION=1` turns all of it off: springs jump to where they
go, and no frame is drawn that a key or the work did not ask for. Output
that is not a terminal never animates. The setting *Motion* (see
[Settings](CONFIGURATION.md)) is Automatic, On or Off:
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
