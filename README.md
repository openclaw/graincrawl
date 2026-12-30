# graincrawl

<img src="docs/graincrawl_banner.jpg" alt="graincrawl banner"/>

[![CI](https://img.shields.io/github/actions/workflow/status/openclaw/graincrawl/ci.yml?branch=main&style=flat-square&label=ci)](https://github.com/openclaw/graincrawl/actions/workflows/ci.yml)
[![GitHub release](https://img.shields.io/github/v/release/openclaw/graincrawl?style=flat-square)](https://github.com/openclaw/graincrawl/releases/latest)
[![Go version](https://img.shields.io/github/go-mod/go-version/openclaw/graincrawl?style=flat-square)](https://go.dev/)
[![License](https://img.shields.io/github/license/openclaw/graincrawl?style=flat-square)](LICENSE)
[![Homebrew](https://img.shields.io/badge/homebrew-openclaw%2Ftap-FBB040?style=flat-square&logo=homebrew)](https://github.com/openclaw/homebrew-tap/blob/main/Formula/graincrawl.rb)

`graincrawl` creates a private, local SQLite archive of Granola notes, transcripts, panels, people, workspaces, and sync metadata. It is for people who want searchable, exportable meeting data without writing to their Granola profile.

## Install

macOS binaries require macOS 13 Ventura or newer, matching the Go 1.27 minimum.

With Homebrew:

```bash
brew install openclaw/tap/graincrawl
```

From source (use Go 1.27.5 or newer for the standard-library security fixes; module compatibility remains Go 1.27.4):

```bash
go install github.com/openclaw/graincrawl/cmd/graincrawl@latest
```

## Quick start

Initialize the local config and archive, inspect the available Granola state, then sync:

```bash
graincrawl init
graincrawl doctor
graincrawl sync
graincrawl status
graincrawl notes
graincrawl tui
```

`sync` uses the configured source, which defaults to Granola's private desktop API session. When that session is unavailable and a readable plaintext desktop cache exists, an implicit sync falls back to the cache. Granola's official public API is also supported when explicitly enabled:

```bash
GRANOLA_PUBLIC_API_KEY="..." \
  GRAINCRAWL_ALLOW_PUBLIC_API=true \
  graincrawl sync --source public-api
```

For managed environments, inject `GRANOLA_PUBLIC_API_KEY` at runtime from the operator's secret manager instead of writing it to the config file.

## Sources and archive contents

The default private API source archives notes, transcripts, panels, people, workspaces, and retained source payloads. The desktop cache provides an offline fallback when `cache-v6.json` is readable. The official public API archives available notes, summaries, and transcripts, but does not expose panels or deletion events. All sources are read-only against Granola; graincrawl writes only to its own config, cache, and SQLite archive.

Granola 7.427 and later can store its data-encryption key in an app-scoped Keychain item that graincrawl cannot access. `graincrawl doctor` detects this boundary. Existing archived data stays readable, and the official public API remains independent of the local Keychain boundary. See the [security model](docs/security.md) for the exact source and legacy encrypted-JSON behavior.

Granola Basic users can [sync recent summaries through MCP](docs/commands.md#granola-basic-through-mcp) with `graincrawl sync --source mcp` after authorizing mcporter. This experimental source reads the active workspace and does not request transcripts.

For older notes, [import an explicitly mapped CSV export](docs/commands.md#granola-csv-exports). Granola provides the export by email. This manual path preserves the CSV alongside separate archive records and does not require an API key. Its real-world column format has not yet been verified.

## Find and export notes

Search the archive, inspect one note, or export Markdown:

```bash
graincrawl search "decision"
graincrawl note get <id>
graincrawl transcripts get <id>
graincrawl export markdown --out ./granola-notes
```

For automation, put `--json` before the command. The SQL surface is read-only:

```bash
graincrawl --json status
graincrawl --json notes
graincrawl --json sql "select count(*) as notes from notes"
```

SQL queries may use tabs and Windows line endings after statement keywords.

## Portable snapshots

Snapshots move the archive between machines without touching the live Granola profile:

```bash
graincrawl snapshot create --out ./graincrawl-snapshot
graincrawl import ./graincrawl-snapshot
```

Imports merge by default and keep existing local payloads on identity conflicts. `graincrawl import --replace ./graincrawl-snapshot` performs an exact restore and removes rows that are absent from the snapshot.

See the [command reference](docs/commands.md) for every command, flags, JSON output, and shell completion.

## Configuration

`graincrawl init` writes a private config file and creates the archive directories. Use `--config <path>` or `GRAINCRAWL_CONFIG` to select another config, and start from [`config.example.toml`](config.example.toml) when you need custom source, path, sync, or security settings. Use absolute paths inside TOML. The shell does not expand `~` in the file.

Passive update checks run at most once every 24 hours during interactive use. They are skipped for JSON output, CI, non-terminal stderr, and development builds. Set `GRAINCRAWL_NO_UPDATE_CHECK=1` or `CRAWLKIT_NO_UPDATE_CHECK=1` to disable them.

Release packaging and verification are documented in [docs/distribution.md](docs/distribution.md).

## Development

```bash
make build
make check
```

Contributions must preserve graincrawl's read-only boundary. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT. See [LICENSE](LICENSE).
