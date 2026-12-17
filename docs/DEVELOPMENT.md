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
(see the comment at its top). Tests never touch real data: inside a test binary the engine
refuses any path outside the temporary directory.

To add a module, read [ARCHITECTURE.md](ARCHITECTURE.md). To
add a language, read [TRANSLATING.md](TRANSLATING.md). To lay out
a screen before it is built, open the screen designer,
`tools/designer/index.html`, in a browser: see
[DESIGNER.md](DESIGNER.md).

## End to end on a real Mac (CI only)

The tests and the sandbox work on fixture homes. The `e2e` job of
`.github/workflows/checks.yml` builds broom and drives the built binary
through its command line against the **real** home folder of a
GitHub-hosted macOS runner, a real macOS system that is thrown away after
the job: on macOS 26 and macOS 15 (Apple silicon) and macOS 26 on Intel,
in parallel with the other checks, on every pull request, every push to
`main` and every release. `scripts/e2e.sh` is the whole of it; each case
checks the result on disk, not only what broom prints, and every check
of "nothing changed" or "came back" compares snapshots of the entries
(each file's type, size, modification time, inode, mode and SHA-256):

| Case | What it does on the runner |
|---|---|
| `junk` | Puts real files into `~/Library/Caches`, `~/Library/Logs`, Xcode's archives and `~/.m2/repository`. `scan` and `clean --dry-run` change nothing (the entries, the Trash, the removal log); `clean` removes the caches and logs for good and moves the rest to the Trash, whole; the removal log records each; `undo --last` puts every trashed entry back as the same files with the same content. An entry of `~/.cache` goes only when named with `--path`. |
| `uninstall-app` | Builds and signs a small application in `/Applications`, with leftovers in `~/Library`, and uninstalls it by its rule (`--dry-run` first); checks the Trash, undoes, checks that every entry is back and the bundle's signature verifies. |
| `uninstall-cask` | The same with a real Homebrew cask (`itsycal`, which is its application and nothing else): its record in the Caskroom goes with it and `brew list` no longer lists it; after the undo it does again, and `brew uninstall --cask` works on it. On Intel the Caskroom is `/usr/local/Caskroom`. |
| `startup` | A real launch agent in `~/Library/LaunchAgents`, loaded with `launchctl` in the login session: `broom startup disable` (checked with `launchctl print` and `print-disabled`), `enable`, `remove` once its program is gone, and `broom undo`. |
| `large`, `artifacts`, `diskusage`, `dupes` | A large file, an old file (dated, with the record of its last opening), `node_modules` and `target` in two git repositories, a folder named in another letter case than the disk has, and a duplicate, each named with `--path`: dry run, clean, undo; naming nothing takes nothing, naming the copy that stays is refused. |
| `access` | Finds out what the runner's privacy protection allows: the step shell **has** Full Disk Access (the image grants it, and System Integrity Protection is off), so folders are closed two ways, by their permissions (`EACCES`) and by the macOS sandbox (`sandbox-exec`), which refuses with `EPERM` as TCC does, the Trash included. Closed places are listed as `no access`, every scan finishes and exits 0, and a clean and an undo work with the Trash closed to reading. |

The script refuses to start anywhere but on a GitHub-hosted macOS runner
(it checks `GITHUB_ACTIONS`, `RUNNER_ENVIRONMENT`, `RUNNER_OS`, `ImageOS`,
the user `runner` and its home) and only with
`BROOM_E2E=on-a-disposable-runner` set as well. **Never run it on a Mac
someone uses**: it removes, moves and restores files in that home, loads
launch agents and installs a cask. Locally there are `task check` and the
sandbox.

Every case keeps its evidence, the output of each command and the
snapshots, in an artifact of the job (`e2e-<image>-<attempt>`). Nothing
asserts how fast a process starts or exits: the script waits on state
(`launchctl print` until an agent runs or is gone) with generous bounds,
and every broom command is stopped after 300 seconds so that a hang fails
with its evidence instead of the job's timeout. Cases can be run one at a
time: `scripts/e2e.sh <binary> startup access`.

`.github/workflows/e2e-tap.yml` checks the released cask instead: `brew
install --cask adzpm/tap/broom`, that the quarantine flag is gone from
the binary, `broom --version` against the cask's version, a scan, and
`brew uninstall` (`scripts/e2e.sh tap`). It tests a release, not a pull
request, so it runs after every successful `release` workflow, every
Monday (Homebrew, the runner images and Gatekeeper change without a
release of broom), and by hand.

What a hosted runner cannot show, to check by hand on a Mac of one's own
before a release that touches it:

- **Without Full Disk Access, for real.** Remove the terminal from System
  Settings > Privacy & Security > Full Disk Access (and quit it), then
  `broom scan`: Safari's cache and anything else TCC closes is listed as
  `no access`, the scan exits 0, and no permission dialog appears.
  `broom clean --rule maven-repository` (or any rule that trashes) and
  `broom undo --last` still move the entry to the Trash and back.
- **With Full Disk Access granted** in System Settings: the same scan
  lists those places with their sizes, nothing `no access`.
- **App Management.** On macOS 13 and later, with the terminal *not*
  allowed under Privacy & Security > App Management, uninstall a
  downloaded, notarized application (one installed from a `.dmg`, not
  Homebrew): note whether macOS asks or refuses, and that broom reports
  a refusal as such and leaves what the application keeps with it.
- **An App Store application**: uninstall one (owned by the user, signed
  by Apple's App Store), check it is in the Trash, and that `broom undo`
  brings it back and it opens.
- **The interface**: one clean, one uninstall and one undo through the
  screens, with the confirmation listing every entry.

## Releasing

A release is made by pushing a tag. On `main`:

```sh
git tag -a v0.1.1 -m "broom 0.1.1"
git push origin v0.1.1
```

The `release` workflow runs the same checks as every pull request (`check`,
`macos`, `trivy`, `e2e`; they live in `.github/workflows/checks.yml`, which `ci.yml`
and `release.yml` both call, so the two cannot drift apart) and then
[GoReleaser](https://goreleaser.com) (`.goreleaser.yaml`): it builds the
universal macOS binary, creates the GitHub release with the archive and
`checksums.txt` using the workflow's `GITHUB_TOKEN`, and commits the
Homebrew cask to [adzpm/homebrew-tap](https://github.com/adzpm/homebrew-tap)
over SSH. The push to the tap uses a deploy key with write access to that one
repository; its private half is the `HOMEBREW_TAP_DEPLOY_KEY` Actions secret
of this repository. If the secret is missing the workflow fails before it
releases anything. A published tag is never moved: if a release fails, fix
the cause and tag the next version. `task release:check` validates the
GoReleaser config and `task snapshot` builds a local snapshot without
publishing.

When GitHub cancels a job of `ci` or `release` because no hosted runner
took it (mostly `macos`, after 15 minutes in the queue), the
`rerun-unacquired` workflow re-runs the failed jobs of that run by itself, at
most twice, so a release held up that way goes out without anyone touching
it; `scripts/rerun-unacquired.sh` decides, and never re-runs a real failure
or a run that a person or a newer push cancelled.
