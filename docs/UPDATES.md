# Application updates

Which of your applications have a newer version, where that answer comes
from, and how to get it. It lists the applications the uninstaller lists
(`/Applications`, `~/Applications` and the folders inside them). It
installs nothing and changes nothing. Where broom does not know, it says
`unknown`, and what it does know.

```sh
broom updates                # what is known from disk; goes nowhere
broom updates --check        # also asks the Sparkle feeds and the App Store, over HTTPS
broom updates --check --json # for scripts
```

In the interface, open **Application updates** on the main screen. The
list shows what is known from disk at once, and under it how many
servers a check would ask; `c` checks, `esc` stops a check, `s` sorts by
name, by source or by status, `/` filters by name, bundle identifier or
source. The pane under the list says what each source said, which one
manages the installed copy, and how to update: the `brew upgrade` command,
the App Store, or the application's own updater. `a` opens the
application's page in the App Store, for an application from there, once a
check has learned which page that is. Nothing in the list can be selected
for removal.

The command is named after the module, as `broom startup` is: it lists
every application, up to date or not, which a name like `outdated` would
not say.

## Where the answers come from

| Source | Installed | Available | Asked |
|---|---|---|---|
| **Homebrew** (a cask) | the version in Homebrew's record of the cask (`<prefix>/Caskroom/<token>`) | the cask data Homebrew keeps on disk: its API cache, or the clone of the cask's tap | never: it is read from disk |
| **Sparkle** | `CFBundleVersion` and `CFBundleShortVersionString` of the application | the feed the application names in `Info.plist` (`SUFeedURL`) | with `c` or `--check` |
| **App Store** (the application has the App Store's receipt) | `CFBundleShortVersionString` | Apple's public lookup, by bundle identifier, in the App Store's country of this Mac | with `c` or `--check` |

Everything else is `unknown`, with what is known: an application that
updates itself another way (Squirrel, electron-updater, Google's or
Microsoft's updater, Mozilla's) is listed as updating itself; one that
ships with macOS as kept up to date by Software Update; one that names no
source as having none broom knows.

**Homebrew.** broom runs no `brew` command: it reads the records in the
Caskroom of `/opt/homebrew`, `/usr/local` and `$HOMEBREW_PREFIX` (an
absolute path of plain characters only, as for the uninstaller), and the
cask data in Homebrew's cache (`~/Library/Caches/Homebrew`, or
where `HOMEBREW_CACHE` and `brew.env` put it). A cask belongs to the
application its `app` stanza puts into place, in the folder its
`config.json` names as Homebrew reads it: the `--appdir` given at
installation (`explicit`), then `HOMEBREW_CASK_OPTS` at installation
(`env`), then the section `default`, then `/Applications` (see
[Where the application of a cask is](UNINSTALL.md#where-the-application-of-a-cask-is)).
Where broom cannot read the definition (one in Ruby, say) or that
folder, it belongs to the application named like a link Homebrew left
in the record. `brew` may update itself when it
starts, and broom must not. So the answer is as fresh as Homebrew's last
update: the list says the date of that data, and `brew update` refreshes
it. When that data is more than a day old and offers nothing newer, the
status is not `up to date` but `no update known`: none was known on the
day of the data, and the details say to run `brew update` and look again.
An update that old data knows of is still an update. A cask whose
definition gives no single version (one per processor, say, or
`version :latest`) is `unknown`. Homebrew says a cask is outdated
when its record differs from its data; broom also looks at the
application itself, and calls it up to date when the application already
is the version Homebrew offers, or a newer one (it updated itself). A cask
that says its application updates itself (`auto_updates`) is listed as
managed by that application; `brew upgrade --cask --greedy <token>` is the
way through Homebrew.

**Sparkle.** broom judges the feed as Sparkle would: the newest item of
the default channel, for macOS, that this Mac can run (the minimum and
maximum version of macOS an item names, and `arm64` among its hardware
requirements), its `sparkle:version` compared with the application's
`CFBundleVersion`. Only an item without `sparkle:version` is compared by
its short version, with `CFBundleShortVersionString`: a build number is
never put against a marketing version. A newer version that needs a newer
macOS is named, and not offered. An application may change its feed at
run time, which `Info.plist` does not show; then the feed broom asks may
be an old one.

**App Store.** Apple's lookup sometimes lags behind the App Store by a
day, and does not list every application of the Mac App Store in every
country (Apple's own applications are missing from some). An answer meant
for the iPhone and iPad is not taken for the Mac's.

Where two sources know one application (a cask that also names a Sparkle
feed), both are shown, and the one that manages the installed copy is
marked: Homebrew, unless the cask says the application updates itself.
The list goes by the source that knows of a newer version, whichever it
is: in the hours after a release the vendor's feed has it and Homebrew's
data may not, and the details then say that Homebrew does not offer it
yet (`brew update` first). Where no source knows of a newer version, a
fresh answer goes before one from old Homebrew data.

Versions are compared part by part, numbers by value (`1.10` is newer
than `1.9`); a word for a prerelease (`1.0b2`, `2.0-beta`, `3.1 RC1`) is
older than the release; trailing zeros are equal (`1.0` is `1.0.0`). A
version with no number in it (`latest`) is not compared.

## Privacy

This is the one part of broom that goes online, and only when you ask.

- **When.** Only on `c` in this list, or `broom updates --check`. Opening
  the list, the main screen, `broom scan`, `broom clean` and every other
  command never go online; there is no check in the background and none
  on start.
- **What is contacted.** The server of each Sparkle feed an installed
  application names in its `Info.plist`, each asked only about its own
  feed; and `itunes.apple.com`, once for each application from the App
  Store. Before you press `c` the list says how many servers a check asks
  at least: a server may send the request on to another, up to three
  times, and only over HTTPS. A request that a public server sent on
  never connects to this Mac, its network, a link-local or a
  carrier-grade NAT address: broom judges the address each connection
  really goes to, when it is made, so a server that answers its DNS one
  way and then another gets nowhere. A feed whose own address is local is
  asked, and may send the request on locally: the application chose it.
  Through a proxy broom connects only to the proxy, which decides where
  the request goes; then only the proxy's own rules hold for redirects to
  local addresses. After the check the count, and `servers` in `--json`,
  are of every server reached, those it was sent on to included, their
  names made printable like any text from outside. Apple sees the requests about your App Store
  applications come together, from one address, within a second.
  Homebrew's data is read from disk; nothing of Homebrew is fetched.
- **What is sent.** A plain HTTPS `GET` of the address: for a feed, the
  address the application names; for the App Store, the bundle identifier
  of the application and the two letters of the country (`bundleId=…&
  country=am&entity=macSoftware`), which broom reads from the store
  agent's preferences, or from the region of the Mac. The user agent is
  `broom`; there are no cookies, no referrer, no identifier of you or of
  the Mac, and nothing about the other applications.
- **How.** HTTPS only: a feed whose address is `http://` is not fetched
  and is listed as an insecure feed. Certificates are verified as usual,
  and there is no way to skip that. The proxy is the one the environment
  names (`HTTPS_PROXY`, `NO_PROXY`), as Go's HTTP client takes it, and it
  sees the same user agent. Requests run four at a time, each within 15
  seconds, the whole check within 60; a check can be stopped, and its
  connections are closed when it ends.
- **What comes back is not trusted.** An answer is read up to a limit (4
  MB for a feed, 1 MB for the App Store), XML without entities of its own,
  with limits on nesting and on the number of items. A feed that cannot be
  read safely makes one application `check failed`, never the whole check.
  Every text that comes in (from a feed, the App Store, an `Info.plist`
  or Homebrew's files) is made printable as it comes in: no control
  character, escape sequence, line break or mark that turns the text
  reaches the screen, the command line or `--json`, nor a note or a
  command built from it. Release notes are never shown, only the link to
  them in `--json`.

## The JSON

`broom updates --json` prints one object: `checked`, `servers` (asked, or
to be asked), `app_store_country`, `homebrew` (`data`, `data_updated`,
`casks`), and `applications`, each with:

| Field | |
|---|---|
| `status` | `update_available`, `up_to_date`, `no_update_known` (Homebrew's data offers nothing newer and is more than a day old), `unknown`, `could_not_check`, or `not_checked` (without `--check`, or when the check was stopped before it got there) |
| `installed`, `installed_build` | `CFBundleShortVersionString` and `CFBundleVersion` |
| `available`, `source` | what the source the list goes by offers, and which source that is: `homebrew`, `sparkle`, `app_store` |
| `managed_by` | who keeps the installed copy up to date: `homebrew`, `app_store`, `application`, `macos`, or nothing |
| `how` | the command (`brew upgrade --cask zed`), `App Store`, `the application's own updater` or `Software Update` |
| `updater`, `note` | how it updates itself, where it does (`Squirrel`); what is known where no source answers |
| `sources` | every source that knows the application, the one that manages it first: `status`, `installed`, `available`, `note`, `error`, and for Homebrew `token`, `command` and `data_updated`, for the others `address` and `server`, for the App Store `store_page` |

The names and versions are exact; the notes and errors are in English.
