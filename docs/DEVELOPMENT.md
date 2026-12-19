# Development

```sh
task check      # format check, vet, lint, tests
task sandbox    # build a fixture home full of junk to try broom on
```

`BROOM_SANDBOX=<dir> broom` runs against a fixture built by
`scripts/sandbox.sh` instead of your home directory; the masthead says
`SANDBOX`. `task sandbox` also adds a simulated Docker and a simulated
Xcode with simulator devices (`scripts/sandbox-containers.sh`); a sandbox
never asks the real ones. `go test ./internal/screens` draws the screens in
[docs/screens](screens) again, from a sandbox and without a
terminal, and fails on any difference from what is committed, for every
language that has a folder there (`task screens:update` writes them;
`-update -lang de` for one language; `en-XA` is a pseudo-language whose
words are longer than any real one's). It takes seconds;
`scripts/screens.sh` does the same in tmux, slowly, for the few screens
a test cannot capture. `scripts/demo.tape`
records the demo GIF of the [README](../README.md) with [VHS](https://github.com/charmbracelet/vhs)
(see the comment at its top), and the four stills of its list of modules
in [screenshots](screenshots), from the same sandbox; VHS records
headless, in a terminal of its own. The tape starts broom only once the
build and the sandbox are ready, in one command, and waits for each
screen it shows. An interrupted recording leaves its `/tmp/broom-demo.*`
folder behind: remove it with `chmod -R u+w` first, as the sandbox holds
folders without write permission.

**The demo build.** The tape builds with `-tags demo`, a build no
release is made from. In a sandbox, and only there, it changes what is
drawn, never what is done:

- the scan and the clean wait `BROOM_DEMO_PACE` milliseconds at each
  entry, so that the progress can be seen (a sandbox is scanned in a
  blink);
- the disk is fixed: the VOLUME line of the main screen and Disk usage
  show the disk of the captures of [screens](screens) (494 GB, 163 GB
  free), so that a recording shows nothing of the Mac it is made on and
  comes out the same on every Mac;
- the `SANDBOX` chip is not drawn, so that the images show broom as a
  user sees it.

Nothing the sandbox does changes: it is the same fixture home, and
Docker, simctl, tmutil and launchd are still the simulated ones. Outside
a sandbox a demo build changes nothing: no wait, the real disk, and no
sandbox to label. The switch is `demo.Build` (`internal/demo`), a
constant chosen by the build tag: no variable, flag or `-ldflags` can
set it in another build, the release workflow refuses to build with a
tag, and `TestOnlyTheBuildTagMakesARecording` and
`TestASandboxCarriesItsChipInEveryBuildButTheDemo` fail if a normal
build drew a sandbox without its chip. The `check` job of CI also vets
the whole tree with the tag and runs `go test -tags demo ./internal/demo
./internal/shell`, so the demo build keeps compiling; under the tag the
tests that draw a sandbox's masthead skip (`drawsTheSandboxChip`), and
`TestADemoBuildDrawsNoSandboxChip` checks what the demo build draws
instead.

Tests never touch real data: inside a test binary the engine
refuses any path outside the temporary directory.

`.github/assets/social-preview.png` is the card GitHub shows for links to
the repository; it is uploaded by hand in Settings > General > Social
preview, as GitHub has no API for it. It is rendered from
`social-preview.svg` beside it, 1280×640:

```sh
rsvg-convert -w 1280 -h 640 .github/assets/social-preview.svg \
  -o .github/assets/social-preview.png      # brew install librsvg
```

The SVG holds the tile, the name on its board and the headline as
outlines, as the banners do, and the screen as an embedded PNG: the junk
cleanup of the demo sandbox, recorded by VHS with the demo build at font
size 28 in 84×24 cells. The layout comes from the Board look of adzpm/brand (commit
`1a4bccf`): new words or a new screen are drawn there, not edited in the
SVG.

To add a module, read [ARCHITECTURE.md](ARCHITECTURE.md). To
add a language, read [TRANSLATING.md](TRANSLATING.md). To lay out
a screen before it is built, open the screen designer,
`tools/designer/index.html`, in a browser: see
[DESIGNER.md](DESIGNER.md).

## End to end on a real Mac (CI only)

The tests and the sandbox work on fixture homes. The `e2e` job of
`.github/workflows/checks.yml` builds broom and drives the built binary,
through its interface and through its command line, against the **real**
home folder of a
GitHub-hosted macOS runner, a real macOS system that is thrown away after
the job, in parallel with the other checks. A pull request runs it on
macOS 26; a push to `main` and a release tag run it on macOS 26 and
macOS 15 (Apple silicon) and macOS 26 on Intel, so that a pull request
takes two of the five macOS runners an account gets at once.
`scripts/e2e.sh` is the whole of it; each case checks the result on disk,
not only what broom prints, and every check of "nothing changed" or "came
back" compares snapshots of the entries (each file's type, size,
modification time, inode, mode and SHA-256):

| Case | What it does on the runner |
|---|---|
| `ui-junk` | Through the screens, in a pseudo-terminal of 100x40: the home screen, Junk cleanup, the scan. The script's own cache and log are listed ticked, its Xcode archive (a caution rule) unticked; it selects nothing (`n`), ticks its three entries by hand through the filter, reads the confirmation (exactly those three, nothing of the runner's), confirms; on disk the cache and log are gone for good, the archive is whole in the Trash, the removal log says so. The configuration switches off every other rule. |
| `ui-uninstall` | A synthetic application with six leftovers, found through the list's filter, opened, every entry ticked, the confirmation read (exactly those seven), confirmed; all of it whole in the Trash. |
| `ui-undo` | The Undo screen: the runs of `ui-uninstall` and `ui-junk`, found by their identifiers in the details pane, ticked, the confirmation read (exactly the eight entries in the Trash), restored; every entry back, the same files with the same content, the bundle's signature verifies, what went for good stays gone. |
| `ui-unselectable` | A cache of root's (made with `sudo`) and one holding a locked file are listed with their badges, `ANOTHER USER'S` and `LOCKED`, and not ticked; "select suggested" (`a`) ticks an ordinary cache next to them and neither of the two, and the confirmation (read to its end) lists the ordinary one and neither of the two. It is declined: this case cannot send `y`. |
| `junk` | Puts real files into `~/Library/Caches`, `~/Library/Logs`, Xcode's archives and `~/.m2/repository`, and two data folders into `~/Library/Application Support`: a Chromium profile (its two files, `Cache/Cache_Data`, `Code Cache`, `Local Storage`) and a folder of the same shape without the two files. The scan lists the two caches of the profile, selected, and nothing else of either folder; `clean` takes the two caches for good and leaves the profile's files, its `Local Storage`, the folder around `Cache_Data` and the other folder as they were. `scan` and `clean --dry-run` change nothing (the entries, the Trash, the removal log), and the dry run names each entry with what would happen to it; `clean` removes the caches and logs for good and moves the rest to the Trash, whole; the removal log records each; `undo --last` puts every trashed entry back as the same files with the same content. An entry of `~/.cache` goes only when named with `--path`; naming its rule says so and takes nothing. |
| `uninstall-app` | Builds and signs a small application in `/Applications`, with leftovers in `~/Library`, and uninstalls it by its rule (`--dry-run` first, which must name every entry); checks the Trash, undoes, checks that every entry is back and the bundle's signature verifies. |
| `uninstall-cask` | The same with a cask of a throwaway local tap whose archive the job builds (`url "file://…"`, no download): Homebrew installs it and writes a real Caskroom record, which goes with the application (broom reads what uninstalling the cask does from Homebrew's receipt), so `brew list` no longer lists the cask; after the undo it does again, and `brew uninstall --cask` works on it. On Intel the Caskroom is `/usr/local/Caskroom`. |
| `startup` | A real launch agent in `~/Library/LaunchAgents`, loaded with `launchctl` in the login session: `broom startup disable` (checked with `launchctl print` and `print-disabled`), `enable`, `remove` once its program is gone, and `broom undo`. |
| `large`, `artifacts`, `diskusage`, `dupes` | A large file, an old file (dated, with the record of its last opening), `node_modules` and `target` in two git repositories, a folder named in another letter case than the disk has, and a duplicate, each named with `--path`: dry run, clean, undo. Naming nothing takes nothing, with the error that says so; naming the copy that stays is refused, with the reason. |
| `access` | Finds out what the runner's privacy protection allows: the step shell **has** Full Disk Access (the image grants it, and System Integrity Protection is off), so folders are closed two ways, by their permissions (`EACCES`) and by the macOS sandbox (`sandbox-exec`), which refuses with `EPERM` as TCC does, the Trash included. Closed places are listed as `no access`, every scan finishes and exits 0, and a clean and an undo work with the Trash closed to reading. A cache that cannot be listed is not selected and not taken even by its rule. A cache of root's (mode 755), made with `sudo` as a command run with `sudo` leaves one, is `held` (`another user's`): a plain clean leaves it, exits 0 and says so; named by its rule, it fails as `another user's`, without the Full Disk Access hint, and the removal log says what stayed. A cache of root's that the group `staff` may write to (mode 775), and one whose access control list lets runner delete its entries, are `full`, selected, and a plain clean removes them whole; one whose list only lets runner add entries is `held` and left. The plain dry run may name nothing but the case's own caches. |

The script refuses to start anywhere but on a GitHub-hosted macOS runner,
and only with `BROOM_E2E=on-a-disposable-runner` set as well. Besides
what GitHub sets (`GITHUB_ACTIONS`, `RUNNER_ENVIRONMENT`, `RUNNER_OS`,
`ImageOS`), it checks what the environment cannot fake: the user is
`runner` (`/usr/bin/id`), its home folder is `/Users/runner` as the
directory service says (`dscl`), and the machine is a virtual one
(`kern.hv_vmm_present` is 1 on every runner image, 0 on a Mac). It refuses
to be sourced. **Never run it on a Mac someone uses**: it removes, moves
and restores files in that home, loads launch agents and installs a cask.
Locally there are `task check` and the sandbox.

Every case keeps its evidence, the output of each command and the
snapshots, in an artifact of the job (`e2e-<image>-<attempt>`), and a
failed check says which and why in an annotation. After each case, passed
or not, the script takes away what that case made, so that one failure
does not cause the next. Nothing asserts how fast a process starts or
exits: the script waits on state (`launchctl print` until an agent runs
or is gone) with generous bounds, and every broom and brew command is
stopped after 300 seconds so that a hang fails with its evidence instead
of the job's timeout. Cases can be run one at a time: `scripts/e2e.sh
<binary> startup access`. The job builds without the Go cache: it would
otherwise save its small build cache under the key of the `macos (rest)`
job (`macos (screens)` builds without it for the same reason).

**What reads the fixtures.** A file just written is read soon after by
whatever watches the disk: Spotlight's importer (`mdworker_shared`),
Quick Look's thumbnail makers, on a Mac of one's own an antivirus. broom
marks what a process holds open as in use and does not select it, and
refuses it when it is named with `--path`. broom disregards the readers
macOS runs. The cases must not rest on that, because it is what they test.
This is how an Intel run of `large` once failed: Spotlight held the
freshly written fixture. So every case that checks what is selected or
names a fixture (`junk`, `access`, `large`, `artifacts`, `ui-junk`,
`ui-unselectable`) first calls `unheld` on its fixtures. It asks lsof as
root (`sudo -n`, so that it sees every process, whatever broom makes of
it) for any process that holds a file of them open or works in one, and
waits until none has for two seconds. After two minutes held it fails the
case, naming the holders. It fails at once if `sudo -n` is refused, and
when it had to wait it says for what, so a log shows how often a reader
was there. The fixtures of `large` and `artifacts` also lie in folders
named `*.noindex` (`~/BroomE2E-large.noindex`,
`~/BroomE2E-projects.noindex`), which Spotlight does not read at all.

`.github/workflows/e2e-tap.yml` covers what depends on others. It checks
the released cask (`scripts/e2e.sh tap`): `brew install --cask
adzpm/tap/broom`, that the quarantine flag is gone from the binary,
`broom --version` against the cask's version, a scan, and `brew
uninstall`. And it has broom of `main` uninstall a real third-party cask,
`itsycal`, downloaded from its vendor (`scripts/e2e.sh <binary>
uninstall-itsycal`): broom reads its definition from Homebrew's data, so
the Caskroom record goes with the application, `brew list` no longer
lists it, and after the undo it does again. Neither is the code of a pull request, so it runs
after every successful `release` workflow, every Monday (Homebrew, the
runner images and Gatekeeper change without a release of broom), and by
hand.

The interface cases send keys and read the screen through `tools/e2etty`,
a test binary (`go test -c -o e2etty ./tools/e2etty`): it runs broom in a
pseudo-terminal, keeps what broom draws in a terminal emulator
(`charm.land/cvt`) and answers on a socket with the screen as text, so
that they assert on the text, never on escape sequences. The runner images
have no tmux, and Homebrew builds it from source on Intel. Nothing waits
for a fixed time: after each key the script waits, up to two minutes, for
what the key must bring to the screen, and a timeout fails the case with
the last screen in the log. Before a removal is confirmed the script reads
the confirmation and fails if it lists anything but its own entries. They
run first, so that the Undo screen holds only their runs. Only one helper
sends `y`, and only on the very screen whose list it has just checked; the others refuse a `y`
as a key or in typed text. Before an uninstall is scanned, the script
checks that no other bundle of the application's identifier exists
anywhere (broom keeps the leftovers of an application Spotlight knows
another copy of): the bundle the cask's archive is packed from is built
in a folder named `*.noindex`, which Spotlight does not index, and removed
before the install.

`.github/workflows/bench.yml` runs the benchmark next to Mole
(`scripts/bench.sh`, with the same guard; the method and the results are
in [Benchmarks](BENCHMARKS.md)). It installs Mole on the runner, so it is
started by hand only (`gh workflow run bench.yml -f broom_version=<release>
-f mole_version=<release>`). A run of every pair takes two to three and a
half hours on each of three runners. `-f pairs=diskusage` times only the
pairs named, and `-f main_build=true` also times broom built from the
commit the run is started on. Its data generator, `bench home`, writes half a
million files into the home folder it is given: never run it on a Mac
someone uses.

What a hosted runner cannot show, to check by hand on a Mac of one's own:
before a release, the steps it touches; before a public launch, all of
them. No step sends anything of yours to the Trash or removes
it: each works on something made for the check and says how to put it
back. Where a step looks at what would go for good, it declines or
stops at a dry run.

- **Without Full Disk Access, for real.** Remove the terminal from System
  Settings > Privacy & Security > Full Disk Access (and quit it), then
  `broom scan`: Safari's cache and anything else TCC closes is listed as
  `no access`, the scan exits 0, and no permission dialog appears. Then
  move a throwaway entry to the Trash and back:

  ```sh
  mkdir -p ~/.cache/broom-check && echo check > ~/.cache/broom-check/a
  broom clean --path ~/.cache/broom-check --dry-run   # names only that entry
  broom clean --path ~/.cache/broom-check --yes
  broom undo --last --yes                            # it is back
  rm -rf ~/.cache/broom-check
  ```

  If the undo fails, the entry is in the Trash as `broom-check`; `broom
  undo --last` lists it, and Finder can drag it back.
- **With Full Disk Access granted** in System Settings: the same scan
  lists those places with their sizes, nothing `no access`.
- **App Management.** On macOS 13 and later, with the terminal *not*
  allowed under Privacy & Security > App Management: install a small
  notarized application you do not use from its `.dmg` (not with
  Homebrew), then `broom rules --module uninstall` for its rule and
  `broom clean --module uninstall --rule <its rule> --dry-run`, then
  without `--dry-run`. Note whether macOS asks or refuses, and that broom
  reports a refusal as such and leaves what the application keeps with
  it. `broom undo --last --yes` puts back whatever moved; delete the
  application afterwards.
- **An App Store application**: install a free one you do not use,
  uninstall it the same way, check it is in the Trash, `broom undo
  --last --yes`, and check it opens; then delete it.
- **The interface in your own terminal.** The cases draw in an emulator
  at 100x40, on a runner whose shell has Full Disk Access. In your own
  terminal application, at its usual size and once wider than 118
  columns (where the details move beside the list), with the terminal
  not in Full Disk Access: open Junk cleanup, select nothing (`n`), tick
  only the throwaway `~/.cache/broom-check` entry, check that the
  confirmation lists only it, clean, then put it back on the Undo
  screen. Uninstall the App Management test application above through
  the screens, note how a refusal is shown, and put back what moved on
  the Undo screen. Then, in Junk cleanup with what broom suggests
  selected, press `c` and scroll the confirmation to its end with the
  arrow keys (the counter "Showing … of …" must reach the total), and
  decline it with `n`: nothing is removed.

Since 0.2.1, in the interface unless a command is given:

- **Electron caches.** An Electron application you use (Slack, VS Code, Discord) open: Junk cleanup lists its `Cache/Cache_Data` and `Code Cache` under `electron-caches`, `in use`, not ticked; quit it and press `r`: ticked. Do not clean: they go for good.
- **Held back, both folders.** A password manager or Docker Desktop installed: its folder in `~/Library/Caches` and its Chromium caches in `~/Library/Application Support/<its name>` are listed `check first`, not ticked, with the note in the details.
- **Ticking a held-back entry by hand.** Select nothing (`n`), tick one of those entries (`space`), press `c`: the confirmation lists exactly it; decline with `n`, as it would go for good.
- **Held back on the command line.** `broom clean --path <that entry> --dry-run`: refused, "held back for you to check", pointing to the interface.
- **In use by a process.** `mkdir -p ~/Library/Logs/broom-check && echo x > ~/Library/Logs/broom-check/a.log`, then `tail -f ~/Library/Logs/broom-check/a.log` in another tab: `broom scan --module junk` shows `~/Library/Logs/broom-check  [in use by tail]`, not selected; stop `tail`, scan again: no longer in use; then `rm -rf ~/Library/Logs/broom-check`.
- **A fresh download is not held by Spotlight.** Download a file of some tens of MB that you want anyway (an application's `.dmg`), and within seconds run `broom clean --module large --min-size 10MB --path <that file> --dry-run`: `would trash`, never refused as `in use by mdworker_shared`; nothing moves.
- **Disk usage, time.** `time broom scan --module diskusage --json >/dev/null` on the home folder: note the time (and the previous release's on the same Mac, if you have it); Disk usage in the interface shows its first list after about as long.
- **Disk usage, browsing and the Trash.** `mkdir ~/broom-check-du && echo x > ~/broom-check-du/a`; in Disk usage go into folders and back (`enter`, `←`), move to `broom-check-du`, press `t` and confirm: it is in the Trash; put it back on the Undo screen, then `rm -rf ~/broom-check-du`.

## Releasing

A release is made by pushing a `v*` tag. The `release` workflow runs the
same checks as every pull request (`check`, `macos` (screens, and the
rest), `trivy`, `e2e`). They live in `.github/workflows/checks.yml`,
which `ci.yml` and `release.yml` both call, so the two cannot drift
apart. Then it runs [GoReleaser](https://goreleaser.com)
(`.goreleaser.yaml`, at the version pinned in `release.yml`). GoReleaser
builds the universal macOS binary, cross-compiled on Linux, as the
binaries are cgo-free. It creates the GitHub release with the archive and
`checksums.txt` using the workflow's `GITHUB_TOKEN`, and commits the
Homebrew cask to [adzpm/homebrew-tap](https://github.com/adzpm/homebrew-tap)
over SSH. The push to the tap uses a deploy key with write access to that
one repository; its private half is the `HOMEBREW_TAP_DEPLOY_KEY` Actions
secret of this repository. If the secret is missing, the workflow fails
before it releases anything. A published tag is never moved: if a
release fails, fix the cause and tag the next version.

When GitHub cancels a job of `ci` or `release` because no hosted runner
took it (mostly `macos`, after 15 minutes in the queue), the
`rerun-unacquired` workflow re-runs the failed jobs of that run by
itself, at most twice. So a release held up that way goes out without
anyone touching it. `scripts/rerun-unacquired.sh` decides, and never
re-runs a real failure or a run that a person or a newer push cancelled.

The steps, as 0.2.1 was released (`X.Y.Z` stands for the new version):

1. **Main's `ci` is green on the commit.** Tag the newest commit of
   `main`, and only once its `ci` run has passed every job:

   ```sh
   git fetch origin
   gh run list --workflow ci.yml --commit "$(git rev-parse origin/main)"
   gh run watch <run> --exit-status
   ```

   A job cancelled because no runner took it is re-run by
   `rerun-unacquired`. If it is not, re-run that run's failed jobs once
   (`gh run rerun <run> --failed`), and only for the newest run of `main`.
   `ci` has one concurrency group per branch with `cancel-in-progress`,
   so re-running an older run of `main` cancels the newer one. Any other
   failure means no tag: fix it on `main` first.

2. **The release build, locally.** On a Mac, at that commit, with
   GoReleaser at the version `release.yml` pins:

   ```sh
   task release:check   # the configuration is valid
   task snapshot        # dist/, nothing published; the version reads <last tag>-SNAPSHOT-<commit>
   git status           # clean: the snapshot runs `task tidy` first, and go.mod must not change
   lipo -info dist/broom_darwin_all/broom    # x86_64 arm64
   sb=$(mktemp -d)/sb; scripts/sandbox.sh "$sb"   # a fixture home
   for a in arm64 x86_64; do                 # x86_64 runs under Rosetta
     arch -$a dist/broom_darwin_all/broom --version
     BROOM_SANDBOX=$sb arch -$a dist/broom_darwin_all/broom scan --module diskusage --json >/dev/null && echo ok
   done
   ```

   Both architectures must start, print the version and finish the
   sandbox scan with exit status 0. The disk-usage walk calls libSystem
   through assembly and a `//go:cgo_import_dynamic`, so this is where a
   Go or GoReleaser upgrade that broke the build would show. If the
   snapshot fails or a binary misbehaves, there is no release. Then
   remove `dist/`; keep the sandbox for step 6.

3. **The tag**, annotated, on that commit:

   ```sh
   git tag -a vX.Y.Z -m "broom X.Y.Z" <commit>
   git push origin vX.Y.Z
   ```

   Neither the workflow nor GoReleaser needs an annotated tag. `on: push:
   tags: v*` starts on either kind. GoReleaser finds the tag on the
   commit and the previous tag for the changelog with `git` commands that
   count lightweight tags too. `.goreleaser.yaml` uses none of the tag
   message's fields. 0.1.5 to 0.2.0 were lightweight tags and released
   the same way. An annotated tag is used because it records who tagged,
   when and why: `git show vX.Y.Z` says so, and plain `git describe` sees
   only annotated tags.

4. **The workflow.** Watch it to the end:

   ```sh
   gh run list --workflow release.yml --limit 1
   gh run watch <run> --exit-status
   ```

   After it, `e2e-tap` installs the cask from the tap on macOS 26,
   macOS 15 and Intel, checks `broom --version` against it and runs a
   scan. Watch that run too.

5. **The notes.** GoReleaser writes the release's body as `## Changelog`
   and one line per commit since the previous tag. Above it goes text
   written for a user, by hand, once the release exists. It opens with
   what a user will notice, then the fixes, then what a script will
   notice (what `clean --yes` takes, new warnings, exit statuses). It
   ends with "The archive's SHA-256 is in `checksums.txt` below". Links
   point at the tag (`blob/vX.Y.Z/docs/...`), and figures are measured
   ones, with where they were measured. It is in English, and credits no
   tool that helped write it. The commit list stays below, as
   `## Changelog (every merged pull request)`.

   ```sh
   gh release view vX.Y.Z --json body -q .body > changelog.md
   # notes.md: the text above, then changelog.md with its heading renamed
   gh release edit vX.Y.Z --notes-file notes.md
   ```

6. **What was published.** In a new, empty temporary folder (not with
   Homebrew, and never against your real home):

   ```sh
   v=X.Y.Z; u=https://github.com/adzpm/broom/releases/download/v$v
   curl -fsSLO $u/broom_${v}_darwin_all.tar.gz && curl -fsSLO $u/checksums.txt
   shasum -a 256 -c checksums.txt            # OK
   tar -xzf broom_${v}_darwin_all.tar.gz      # broom, LICENSE, README.md
   lipo -info broom                          # x86_64 arm64
   arch -arm64 ./broom --version; arch -x86_64 ./broom --version    # X.Y.Z, twice
   ```

   Run the sandbox scan of step 2 with this binary on both architectures,
   then remove the sandbox (`chmod -R u+w` first: it holds folders
   without write permission).
   Check the release has exactly the archive and `checksums.txt`, and is
   neither a draft nor a prerelease. Then check the cask:

   ```sh
   gh api repos/adzpm/homebrew-tap/contents/Casks/broom.rb -H 'Accept: application/vnd.github.raw'
   ```

   Its `version` must be X.Y.Z and its `sha256` the archive's line of
   `checksums.txt`. Its `url`, with the version put in, must be the URL
   downloaded above. Against the previous release's cask, only the
   version and the `sha256` change. Remove the temporary folder by its
   path.
