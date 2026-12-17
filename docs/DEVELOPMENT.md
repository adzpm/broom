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

## Releasing

A release is made by pushing a tag. On `main`:

```sh
git tag -a v0.1.1 -m "broom 0.1.1"
git push origin v0.1.1
```

The `release` workflow runs the same checks as every pull request (`check`,
`macos`, `trivy`; they live in `.github/workflows/checks.yml`, which `ci.yml`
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
