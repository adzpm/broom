# Installing broom

## Homebrew

```sh
brew install adzpm/tap/broom
broom --version
```

To update, `brew upgrade broom`; to remove it, `brew uninstall broom`.
The binary is universal (Apple silicon and Intel). It is not notarized by
Apple; the cask removes the quarantine flag on install, so Gatekeeper
does not block it.

## Prebuilt binary

Every [release](https://github.com/adzpm/broom/releases) has a
`broom_<version>_darwin_all.tar.gz` archive and `checksums.txt`. Unpack it
and put `broom` somewhere on your `PATH`. A binary downloaded with a
browser is quarantined by macOS; `xattr -d com.apple.quarantine broom`
lets it run.

## From source

With Go 1.27 or newer:

```sh
go install github.com/adzpm/broom/cmd/broom@latest
```

or from a checkout:

```sh
git clone https://github.com/adzpm/broom.git
cd broom
go install ./cmd/broom      # the binary goes to "$(go env GOPATH)/bin"
broom --version
```

`$(go env GOPATH)/bin` (usually `~/go/bin`) has to be on your `PATH`. With
[Task](https://taskfile.dev), `task install` does the same and stamps the
binary with the commit it was built from; `task build` only builds
`./broom` inside the checkout and installs nothing.

## What broom leaves behind

Its log in `~/Library/Logs/broom` and, if you changed any, its settings in
`~/Library/Application Support/broom`. Delete those two folders after
uninstalling to remove every trace.
