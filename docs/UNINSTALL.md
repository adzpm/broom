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
another copy of it is installed anywhere Spotlight knows.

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

Applications from the App Store are removed like any other; the App Store
can install them again.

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
(`[stays: shared]`) and does not count it into what the rule takes. A rule
switched off in the configuration holds for every copy of its
application. What is in `/Library` is listed under
`uninstall-needs-admin` and goes neither by rule nor by path: naming it
with `--path` is refused with "needs administrator rights, which broom
does not use".
