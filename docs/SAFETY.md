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

Every removal is recorded in `~/Library/Logs/broom/removals.jsonl`, with
the original path and, for what went to the Trash, the exact path it has
there. A line is written before an entry is touched and another after; if
the log cannot be written, nothing more is removed.

Putting an entry back from the Trash goes through the same package and
the same discipline: directories are opened one by one without following
a link, the entry must be the object the log describes, the original path
is checked against the denylist again, and the move refuses to replace
anything.

In the interface the confirmation names every entry that is about to go.

More in [ARCHITECTURE.md](ARCHITECTURE.md).
