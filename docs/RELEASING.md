# Releasing

chiron ships as one binary with the web UI embedded, for macOS and Linux on amd64 and arm64. Every archive is named `chiron-v<version>-<os>-<arch>.tar.gz` (for example `chiron-v0.4.0-darwin-arm64.tar.gz`). Releases are built with [GoReleaser](https://goreleaser.com) v2 from `.goreleaser.yaml`.

## Dry run

```bash
make snapshot        # goreleaser release --snapshot --clean
ls dist/             # chiron-v<version>-{darwin,linux}-{amd64,arm64}.tar.gz, checksums.txt
cat dist/homebrew/Casks/chiron.rb
```

A snapshot builds the web UI (`make web`), cross-compiles without CGO, and writes the archives, the checksums and the Homebrew cask into `dist/`. Nothing is uploaded. `make release` builds the same archives without GoReleaser.

## A release

1. Update `CHANGELOG.md` and make sure `make test` passes on `main`.
2. Tag: `git tag vX.Y.Z && git push origin vX.Y.Z`.
3. `GITHUB_TOKEN=… goreleaser release --clean` creates a **draft** GitHub release with the archives and `checksums.txt`. Check the files, then publish the draft.

## Homebrew

A cask is generated into `dist/homebrew/Casks/chiron.rb` and not uploaded (`skip_upload: true`). Once a tap repository (`<owner>/homebrew-tap`) exists:

1. In `.goreleaser.yaml` set `homebrew_casks[0].skip_upload` to `false`.
2. Run the release with `HOMEBREW_TAP_OWNER=<owner>` and `HOMEBREW_TAP_TOKEN=<a token that can push to the tap>`.
3. Users then install with `brew install <owner>/tap/chiron`.

The macOS binary is not notarized. Until it is, a downloaded binary may need `xattr -d com.apple.quarantine chiron` before the first run; the cask removes the quarantine flag after install.
