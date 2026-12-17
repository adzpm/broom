# Command line

```sh
broom scan                 # list what could be cleaned; changes nothing (see below for duplicates)
broom scan --json          # the same, for scripts
broom rules                # every rule, with its risk
broom clean --dry-run      # list what clean would remove; changes nothing
broom clean                # the same list, then asks before removing
broom clean --yes          # remove without asking
broom clean --yes --rule npm-cache --rule go-build-cache
broom undo                 # list the runs that moved something to the Trash
broom undo --last          # put back what the most recent of them trashed
broom updates              # which applications have a newer version; from disk only
broom updates --check      # also ask the Sparkle feeds and the App Store, over HTTPS
broom config get           # every setting and its value
broom config set language ru
broom --lang ru scan       # in Russian this once
broom --version
```

`broom clean` without `--rule` takes what the interface would preselect.
With `--rule` it takes exactly those rules, caution ones included. Data of
running applications is skipped unless `--include-running` is given.
Entries a scan holds back on its own (caches of macOS services, folders it
cannot attribute to an application) are never taken from the command line.
Local AI models, macOS installers and the entries of `~/.cache` are taken
only as paths named with `--path`, all of them or none, never by `--rule`;
an Ollama model named so takes the layers that go with it, and the dry run
lists each of them.
Without `--yes` and without a terminal to answer in, `clean` removes
nothing and exits with an error. Rules are named with `--rule` only: any
other argument is an error, not something silently ignored. Ctrl-C at a
`[y/N]` question ends the command there: nothing is removed, and what is
typed afterwards is not an answer.

A scan changes nothing on disk, with two exceptions that cannot be had
otherwise: the duplicate finder reads the files it compares, and macOS
then moves their access times (see [Duplicate files](DUPLICATES.md)); and
the junk cleanup reads the manifests of Ollama, small files Ollama writes
to say which layers each model uses, whose access times move the same way.

A file name may hold a line feed, an escape sequence that clears the
screen, a mark that turns the direction of the text. What the commands
print for a person never passes such a character on: a name that has one
is printed in double quotes with it written out
(`"~/Downloads/a\x1b[2J\nb"`), on one line, and nothing else that reaches
the terminal can move the cursor either. `--json` output is for programs
and holds every name exactly, in the escapes of JSON.

`broom updates` is the one command that can go online, and only with
`--check`: it then asks the Sparkle feed each application names and
Apple's App Store lookup, over HTTPS, and nothing else (see
[Application updates](UPDATES.md#privacy)). Without `--check` it prints
what is known from disk. `--json` gives each application a `status` of
`update_available`, `up_to_date`, `no_update_known` (old Homebrew
data offers nothing newer), `unknown`, `could_not_check` or
`not_checked`. `broom scan`, `clean` and `rules` refuse the module and
point at `broom updates`.
