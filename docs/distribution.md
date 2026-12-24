# Distribution

`graincrawl` ships through GitHub Releases, Homebrew tap updates, and
Linux packages attached to each release.

macOS binaries require macOS 13 Ventura or newer, matching the
[Go 1.27 minimum](https://go.dev/doc/go1.27#darwin). The GoReleaser builds disable
CGO and use Go's default deployment target. Before publishing, inspect both
Darwin architectures from a snapshot or draft release:

```bash
otool -l path/to/darwin_amd64/graincrawl | grep -A3 LC_BUILD_VERSION
otool -l path/to/darwin_arm64/graincrawl | grep -A3 LC_BUILD_VERSION
```

Both must report `minos 13.0`; a higher target would exclude supported Macs.
CI builds and executes both architectures on the Apple Silicon `xcode-27`
runner, using Rosetta for x86_64, and checks this minimum automatically.

## Local Checks

```bash
make check
graincrawl check-update --json
```

The smoke target uses temp `HOME`, temp XDG dirs, temp config, temp cache, and a
temp SQLite database. Do not run distribution checks against a live personal
archive.

For credential-free development artifacts:

```bash
make snapshot
```

That creates local snapshot archives, checksums, `.deb`, and `.rpm` packages
under `dist/` without publishing or requiring signing credentials. The target
uses a pinned GoReleaser module version, so Go can fetch the tool when needed.

## Unified Release

Official releases use `.github/workflows/release-unified.yml`, which calls the
fleet release pipeline pinned to a reviewed commit from the v1 release line. For a rehearsal, use a dated changelog version on protected `main`:

```bash
gh workflow run release-unified.yml --repo openclaw/graincrawl --ref main -f version=X.Y.Z -f dry_run=true
```

A rehearsal signs and verifies builds without publishing. For an authorized
release, follow [RELEASING.md](../RELEASING.md). The pipeline validates the
signed tag, runs the GoReleaser matrix,
signs every Darwin binary as
`org.openclaw.graincrawl.graincrawl` with
`Developer ID Application: OpenClaw Foundation (FWJYW4S8P8)`, notarizes the
signed bytes, and independently verifies both macOS architectures before
publishing. Release notes are the byte-exact dated `CHANGELOG.md` section.

GoReleaser's nFPM configuration is auto-detected. The generated `.deb` and
`.rpm` files are included as top-level release assets and bound into
`ASSET-INVENTORY.json` and `SHA256SUMS` alongside the signed archives. The
pipeline then hands exact archive names and digests to
`openclaw/homebrew-tap` and opens a closeout pull request restoring the next
`## Unreleased` section.

## Legacy Manual Tools

`release-legacy.yml`, `release-assets.yml`, and `homebrew-tap.yml` are
manual-only fallbacks. They exist to validate or recover releases made by the
old local signing path and never trigger from tags or release publication.
The legacy macOS asset verifier also uses `xcode-27`; its Intel job asserts
Rosetta support and runs the verifier under `arch -x86_64`.
`make release-artifacts` remains an alias for the fail-closed `release` target,
and `scripts/package-graincrawl-release.sh` also points maintainers to
`release-unified.yml`; the former local path could sign macOS binaries without
notarizing them. `make release-snapshot` remains an alias for the credential-free
`snapshot` target. `make verify-release TAG=vX.Y.Z ARCHIVES='path ...'` remains
available for inspecting legacy archives and their per-archive `.sha256`
sidecars, including Apple notarization assessment, but it is not a publishing
path.

## Secrets

- `MACOS_SIGNING_P12` and `MACOS_SIGNING_P12_PASSWORD`: Foundation Developer ID
  identity for the ephemeral CI keychain
- `ASC_KEY_ID`, `ASC_ISSUER_ID`, and `ASC_PRIVATE_KEY_P8`: notarization API
  credentials
- `HOMEBREW_TAP_TOKEN`: token with Actions access to
  `openclaw/homebrew-tap`
