# Settings and configuration

Press `s` on the main screen. A change is saved at once, as macOS saves
its own settings, and takes effect at once:

| Setting | |
|---|---|
| Language | Automatic, or one of the languages broom speaks, each in its own name |
| Motion | Automatic, On or Off (see [Motion](INTERFACE.md#motion)) |
| Large files: at least, Old files: ... | the limits of the large and old files scan |
| Duplicates: at least | the smallest file the duplicate finder compares |
| Exclusions | paths broom never scans and never removes, with everything inside |
| Rules | every rule of every module, on or off |

Taking an exclusion away is the one change that lets broom reach more, so
it asks first. From the command line, `broom config path`, `broom config
get [key]` and `broom config set <key> <value>` do the same (`broom config
--help` lists the keys).

The settings are a JSON file, `~/Library/Application
Support/broom/config.json`, written atomically and readable by you alone
(0600):

```json
{
  "version": 1,
  "language": "ru",
  "motion": "auto",
  "exclude": ["~/Library/Caches/com.example.keep"],
  "rules": {"trash": false},
  "duplicates": {"folders": ["~/Pictures", "/Volumes/Archive"], "min_size": 1000000},
  "artifacts": {"folders": ["~/Projects"]},
  "modules": {"large": {"min-size": "1GB", "older-than": "2y", "old-min-size": "10MB"}}
}
```

- `exclude`: paths that are never touched, with everything below them.
  Plain paths, not patterns. The duplicate finder does not search them.
- `rules`: switch a rule off by ID. A rule that is off finds nothing and
  removes nothing, on the command line and in the interface.
- `duplicates.folders`: the folders the duplicate finder searches instead
  of the home directory. `duplicates.min_size`: the smallest file it
  compares, in bytes (default 1000000).
- `artifacts.folders`: the folders the project-artifacts module searches
  instead of the home directory, each inside the home folder (see
  [Project artifacts](ARTIFACTS.md)).
- `modules`: the limits of a module's scan, as its flags take them; a
  flag given on the command line wins.

**Settings only add protection.** An exclusion or a rule switched off
keeps broom away from more, never from less: nothing in the file can
reach the paths broom always protects (the system, your keys, cloud
storage, the libraries of Photos and Music, ...), and what you made goes
to the Trash, never away for good, whatever the file says.

A file broom cannot read in full never stops it: what can be read of it
is used, the rest is the default, and every problem is a warning on the
main screen and in the output of `scan` and `clean`. When something that
may protect a path could not be read (the file is not JSON, an exclusion
is written as a pattern, a rule ID is misspelled, a setting is unknown),
the command line removes nothing (`clean` and `startup` exit with an
error) until the file is fixed; a dry run still shows what would go. A
file written by a newer broom is read for its exclusions and switched-off
rules only, and is never saved over. An exclusion that names nothing on
disk is a warning, and so is a switch for the rule of an application
(`uninstall-...`) that is not installed right now: applications come and
go. `scan` and `clean` say which file they read.

Earlier versions kept the file in `~/.config/broom/config.json` (or under
`$XDG_CONFIG_HOME`). Such a file is still read and never written: while
there is no file in the new place it is the configuration, and the first
change saves everything in the new place; after that, what the old file
excludes or switches off still counts, and the settings screen marks it
`old file`.
