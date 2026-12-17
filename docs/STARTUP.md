# Startup items

Everything that starts by itself, in one list: your launch agents
(`~/Library/LaunchAgents`), login items and background items of
applications as System Settings lists them, and the launch agents and
daemons installed for all users (`/Library/LaunchAgents`,
`/Library/LaunchDaemons`). For each: what it runs, who signed it, when it
runs, whether it is loaded or running right now, and whether the program
it would run still exists. What is part of macOS itself (under `/System`)
is counted and not listed.

```sh
broom startup                          # the list; changes nothing
broom startup --json
broom startup disable --dry-run <label>
broom startup disable <label>          # asks, then switches the agent off
broom startup enable <label>           # switches it on again
broom startup remove <label>           # a broken agent: unload, then Trash
broom startup remove <file name>       # an empty property list: Trash
```

Only launch agents of your own can be changed:

- **disable** tells launchd not to load the agent again and unloads it from
  the running session (`launchctl disable`, then `launchctl bootout`). The
  property list stays where it is, the agent stays in the list as
  `disabled`, and **enable** undoes it (`launchctl enable`, then
  `launchctl bootstrap`).
- **remove** is for an agent whose program is gone: it is unloaded, then
  its property list moves to the Trash. An agent whose program is there is
  never removed, only disabled.
- **remove** also takes an empty property list (no bytes, or a dictionary
  without a key). launchd ignores such a file, so nothing starts or stops
  when it goes; it moves to the Trash, and only while no job of its name is
  loaded. Some applications leave an empty file on purpose, so that an old
  agent is not installed again: that is why it is never selected for you.

Both are rules of their own, `startup-broken-agent` and
`startup-empty-agent`, caution and Trash only, so `broom clean --module
startup --rule ...` works on them too, as far as nothing is loaded. A rule
switched off in the configuration takes nothing, whichever way it is asked
for: the scan lists nothing under it, and `broom startup remove` and the
`x` key refuse with "the rule ... is switched off in the broom
configuration", without unloading anything.

The confirmation shows the exact commands, and they are what runs. Each
command is written to `~/Library/Logs/broom/removals.jsonl` before it runs
and again after; a command that cannot be recorded does not run.

An action only ever reaches the service that the very file you pointed at
defines. launchd knows a service by its label, and any file may claim any
label, so broom leaves an agent alone, and says why, when:

- another property list defines the same label (in `/Library`, among
  Apple's own, inside an application, or a second file of yours): it is
  listed as `label clash`;
- the service loaded under the label was loaded from another file;
- the agent is loaded in the background session (`user/<uid>`), which
  broom does not change;
- the file is a symbolic link (it is shown as what it leads to), or has a
  second name somewhere (a hard link: it may be another service's file);
- the file changed after you confirmed: nothing runs, look again.

What a file in `~/Library/LaunchAgents` holds is not trusted. Only regular
files are opened (a named pipe or a device is listed and never read), the
size, the nesting and the number of values of a property list are capped,
and a file that cannot be read safely is one item marked `unreadable`. So
is a property list that gives its label or its program twice: Apple's own
readers disagree about which one counts. What is shown of a property list
is bounded too, however often it repeats itself.

Who made an agent is what its code signature says. broom does not verify
signatures (`codesign -dv` only displays them), so a name is shown only
when the chain of certificates is one Apple issues, and wherever it is
shown (the list, the details) it is marked `not verified`: a chain of
certificates named like Apple's can be made by anybody. Who made a login
item is what macOS wrote into its background items store; broom reads
the name there, verifies nothing either, and marks it `recorded by
macOS`. In the JSON output `developer_source` says which of the two a
name is (`code_signature` or `macos_record`); no field says a name was
verified, because broom verifies none.

Login items and system-wide items are shown, never changed: broom says
where to switch them (System Settings > General > Login Items &
Extensions; `o` opens it).

How the list is read, without administrator rights: property lists from the
three folders; `launchctl print` and `launchctl print-disabled` for what is
loaded, from which file, and disabled; `codesign -dv` for the signature; and, for login
items, the background items store that System Settings itself reads
(`/private/var/db/com.apple.backgroundtaskmanagement`). Apple documents no
way to list other applications' login items, and its diagnostic tool
(`sfltool dumpbtm`) asks for an administrator; the store is readable by
every user but its format is not documented, so when broom does not
recognize it, it says that login items could not be read instead of
guessing, and the details of every item read from it name the source.
