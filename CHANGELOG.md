# Changelog

## Unreleased

- Reduce allocations when merging snapshots with many rows in the same table.
- Text output: show control characters in names and messages as codes and keep labels on one line.

## 0.4.13 - 2026-12-22

**Highlights:** `sync --help` and `refresh --help` could start a real sync. Both now show usage without opening the archive. #201

- Show help without opening an archive or running a command, including nested commands and sync.
- Reject blank or missing selections and invalid limits before opening an archive. Accept inline option values such as `--limit=5`.

- Development: use the tiny AWS Crabbox class and automatic root disk sizing for routine checks.

## 0.4.12 - 2026-12-21

**Highlights:** Restore Zsh completion, correct Bash and Zsh suggestions, and fix four Go standard-library vulnerabilities.

- Register Zsh completion when sourced and complete `check-update` and only supported sync sources in Bash and Zsh.

- Select Go 1.27.5 for builds and CI to fix reachable standard-library vulnerabilities GO-2026-7038, GO-2026-7049, GO-2026-7051, and GO-2026-7052 while retaining the Go 1.27.4 minimum.

- Reduce the work needed to search notes by checking transcript chunks and panels separately.

- Update CrawlKit to 0.19.1, SQLite to 1.64.0, and compatible terminal, Go support, and memory dependencies; retain Go 1.27.4 and SQLite's matching libc. Thanks @dependabot! #182 #183

- Give routine dependency updates a seven-day Dependabot cooldown.

## 0.4.11 - 2026-12-05

**Highlights:** Accept valid whitespace in read-only SQL queries and refresh archive-safety, SQLite, and security-scanning dependencies.

- Accept tabs, Windows line endings, and form feeds after read-only SQL keywords instead of rejecting valid queries.

- Update CrawlKit to 0.18.0 for archive and snapshot safety fixes, refresh terminal and memory dependencies, and update vulnerability, dead-code, and secret scanners. Thanks @dependabot! #172

- Update CrawlKit to 0.19.0 and SQLite to 1.63.0 while retaining Go 1.27.4 and the matching SQLite libc runtime. Thanks @dependabot!

- Run secret scanning with TruffleHog 3.100.1 so the executable matches the workflow action. Thanks @dependabot! #176

- Use the shared Crabbox skill for maintainer proof instead of a vendored workflow copy; document installation and preserve repository approval rules.

## 0.4.10 - 2026-11-15

**Highlights:** Fix the Go standard-library security issue GO-2026-6859 and refresh SQLite dependencies.

- Build with Go 1.27.4 to fix GO-2026-6859 in the standard library.

- Pin modernc.org/libc to v1.80.1, matching SQLite v1.62.0's required dependency.

- Refresh SQLite, terminal metadata, Go support libraries, and secret scanning while retaining Go 1.27.4 and CrawlKit 0.17.4. Thanks @dependabot! #163 #164

- Run the dependency and lint status-only CI jobs on single-CPU Ubuntu containers while preserving their required check names and failure propagation.

## 0.4.9 - 2026-11-06

**Highlights:** Preserve literal SQLite paths when opening archives and checking freshness.

- Update CrawlKit to v0.17.4 to preserve literal SQLite paths when opening archives, taking snapshots, and checking freshness; reject ambiguous Windows paths.

- Keep snapshot CI build caches separate from validation jobs and refresh them when the release configuration or workflow changes.

- Share one Linux validation worker and Go cache for dependency checks, static analysis, tests, and CLI smoke checks, retaining the required dependency and lint status checks.

- Build and verify both macOS architectures on one CI worker, sharing setup and a cache containing both targets while retaining macOS 13 and Intel execution checks.

## 0.4.8 - 2026-10-26

**Highlights:** Honor context deadlines while waiting for SQLite locks, and update SQLite to 3.54.1 through CrawlKit v0.17.3.

- Update CrawlKit to v0.17.3 so SQLite lock waits honor context deadlines, with SQLite 3.54.1.

## 0.4.7 - 2026-10-23

**Highlights:** Archive the newest notes first during limited desktop-cache syncs, and build with Go 1.27.3 to fix reachable GO-2026-6809 by rejecting compromised eMudhra certificate keys.

- Archive the most recently updated notes first when a desktop-cache sync is limited (including the default limit of 100), instead of a random subset. Thanks @parth-garg01.
- Build with Go 1.27.3 to fix GO-2026-6809, rejecting compromised eMudhra certificate keys during certificate verification. Thanks @joshavant.
- CI: use macOS 27 for release verification and both CLI architectures, run Intel binaries under Rosetta, and enforce the macOS 13.0 minimum.

## 0.4.6 - 2026-10-16

**Highlights:** Fix large-archive private API sync and Unicode search matching, and include Go standard-library security fixes.

- Hydrate private API documents in batches of at most 50 IDs so larger archives sync without HTTP 400 errors, retaining fail-fast archive protection if any batch fails. Thanks @ejadib.
- Match Unicode case consistently when searching note titles, bodies, summaries, transcripts, and panels, while preserving literal search terms. Thanks @SebTardif.
- Build with Go 1.27.2 to include standard-library security fixes required by the release vulnerability gate.
- Update the SQLite libc runtime to v1.78.0, GoReleaser to v2.18.3, govulncheck to v1.9.0, and deadcode tooling to v0.52.0; align source-install documentation with the existing Go 1.27.2 minimum.
- Update go-strftime to v1.1.0, deadcode tooling to v0.51.0, and TruffleHog to v3.99.0, retaining the Go 1.27.1 minimum.

## 0.4.5 - 2026-10-01

**Highlights:** Refresh SQLite and CrawlKit while keeping the Go 1.27.1 minimum.

- Update SQLite to v1.60.1 with its matching libc runtime while retaining the Go 1.27.1 minimum.
- Update CrawlKit to v0.16.7 to stay current with the shared crawler toolkit. Thanks @vincentkoc.
- Update CrawlKit to v0.16.6 to stay current with the shared crawler toolkit.
- Update TruffleHog to v3.97.9 for secret-scanning fixes. Thanks @dependabot.

## 0.4.4 - 2026-09-25

Includes all changes since the last published release, `v0.4.2`. This is the
successor to the unpublished `v0.4.3` attempt; its existing tag is preserved.

- Use the source commit's committer timestamp in UTC for GoReleaser binary build metadata instead of the build start time, so independent builds do not differ solely by their embedded date.
- Preview automatic release notes without creating or updating draft releases, preserving historical drafts while keeping pull request autolabeling enabled.
- Stop public API sync with an error when pagination revisits any cursor, preventing repeated page cycles from looping indefinitely.
- Update CrawlKit to v0.16.5 for snapshot import fixes and SQLite to v1.59.0 with its matching libc runtime; retain the Go 1.27.1 minimum. Thanks @dependabot.
- Replace Markdown exports atomically with private permissions, preserving previous files on write failure and avoiding writes through symbolic or hard links.
- Report archive read and completion-record write errors instead of silently exporting incomplete Markdown or reporting successful syncs; preserve the affected note's existing export on read failure.
- Allow deletion-only placeholders to acquire archived content while retaining note and child tombstones and normal precedence for populated notes.
- Preserve private API notes during desktop-cache fallback and reject older updates from the same source without losing deletion evidence.
- Include a stable note-ID digest in Markdown filenames to prevent same-title exports overwriting one another; existing export files are not removed.
- Include archived summaries in Markdown exports and human-readable `note get` output.
- Independently rebuild non-Darwin release binaries and compare their bytes before publication.

**Upgrade notes:** No database schema migration is required. Existing Markdown
export files are retained. Failed syncs may retain completed writes while
returning an error.

## 0.4.3 - 2026-09-25

**Release status:** `v0.4.3` was tagged, but its binary release was not published
because the independent rebuild byte comparison failed.

- Stop public API sync with an error when pagination revisits any cursor, preventing repeated page cycles from looping indefinitely.
- Update CrawlKit to v0.16.5 for snapshot import fixes and SQLite to v1.59.0 with its matching libc runtime; retain the Go 1.27.1 minimum. Thanks @dependabot.
- Replace Markdown exports atomically with private permissions, preserving previous files on write failure and avoiding writes through symbolic or hard links.
- Report archive read and completion-record write errors instead of silently exporting incomplete Markdown or reporting successful syncs; preserve the affected note's existing export on read failure.
- Allow deletion-only placeholders to acquire archived content while retaining note and child tombstones and normal precedence for populated notes.
- Preserve private API notes during desktop-cache fallback and reject older updates from the same source without losing deletion evidence.
- Include a stable note-ID digest in Markdown filenames to prevent same-title exports overwriting one another; existing export files are not removed.
- Include archived summaries in Markdown exports and human-readable `note get` output.
- Independently rebuild non-Darwin release binaries and compare their bytes before publication.

**Upgrade notes:** No database schema migration is required. Existing Markdown
export files are retained. Failed syncs may retain completed writes while
returning an error.

## 0.4.2 - 2026-09-05

**Highlights:** Private API sync now fails instead of reporting success when Granola data cannot be fetched, alongside safer snapshot imports and bounded API responses and retry waits.

- Preserve archived note bodies and fail sync when private API document batch hydration fails, instead of reporting a successful list-only archive. Thanks @SebTardif.
- Report private API transcript and panel fetch failures instead of recording incomplete syncs as successful; retain earlier writes for a later retry. Thanks @SebTardif.
- Reject absolute and parent-traversing snapshot shard paths through CrawlKit v0.14.9. Thanks @SebTardif.
- Cap private API response bodies at 64 MiB to prevent oversized responses from exhausting memory. Thanks @SebTardif.
- Cap public API rate-limit waits at 60 seconds, including oversized numeric and HTTP-date `Retry-After` headers, without overflowing the delay. Thanks @SebTardif.
- Bound release-check HTTP requests to 30 seconds so an unresponsive server cannot hang update checks indefinitely.
- Update Go to 1.27.1, SQLite to 3.53.4 through modernc.org/sqlite v1.58.0, terminal/runtime dependencies, GoReleaser, vulnerability/dead-code tooling, and TruffleHog secret scanning.

## v0.4.1 - 2026-08-14

- Update the minimum Go toolchain to 1.26.6 to resolve GO-2026-5026, GO-2026-5972, GO-2026-6090, and GO-2026-6218.
## v0.4.0 - 2026-08-03

- Add an explicit official Granola public API source for scoped read-only note,
  summary, and transcript archiving without depending on the desktop app's
  local encryption key.
- Rewrite the README around installation and first-use workflows, with the full command reference moved into `docs/commands.md`.

## v0.3.7 - 2026-08-02

- Fall back to a readable desktop cache when implicit private API sync has no local credentials, while keeping explicit private API failures path-free.
- Honor trailing `--json` for structured subcommands and searches with an
  explicit query, while preserving literal `--json` arguments and free-form SQL.
- Restore Crabbox validation with a root volume that fits the current AWS
  developer image.
- Update CrawlKit to v0.14.5 and pick up the corrected `go-colorful` v1.4.1
  terminal color conversion.
- Avoid `SQLITE_BUSY` failures when concurrent commands open an archive whose
  schema is already current.

## v0.3.6 - 2026-08-01

- Standardize maintainer Make targets, keep local release commands fail-closed on unified CI, and require notarization when verifying legacy macOS archives.
- Refresh terminal width, syscall, text, and SQLite runtime dependencies.
- Update CrawlKit, SQLite, vulnerability/dead-code tooling, and GitHub Actions dependencies.

## v0.3.5 - 2026-07-26

- Re-release v0.3.4's content through the official signed and notarized release pipeline; v0.3.4's macOS archives were signed but not notarized.

## v0.3.4 - 2026-07-26

- Detect Granola 7.427+'s app-scoped Keychain migration, fail local sync and unlock with honest diagnostics, and return a nonzero status instead of silently importing nothing. Thanks @nwoonet.

## v0.3.3 - 2026-07-18

### Highlights

- Preserve explicit Granola deletions as durable tombstones across notes, transcripts, panels, and source objects.

### Snapshots

- Make portable snapshot imports merge by default, retaining destination-only records and local conflict winners; keep `--replace` for explicit exact restores.

### Dependencies

- Update CrawlKit to v0.14.3 and refresh its SQLite runtime dependencies.

### Release engineering

- Ship the first notarized macOS release through the unified OpenClaw pipeline, with `.deb` and `.rpm` packages bound into the verified asset inventory.

## v0.3.2 - 2026-07-09

- Add Developer ID signing and pre-publish verification for official macOS archives.
- Update CrawlKit to v0.13.4.
- Update Go to 1.26.5 to remove GO-2026-5856 from the `crypto/tls` dependency graph.

## v0.3.1 - 2026-06-19

- Update `golang.org/x/sys` to remove GO-2026-5024 from the Windows dependency graph.
- Refresh terminal rendering, Unicode text, and SQLite runtime dependencies.
- Treat `%`, `_`, and backslashes literally in archive search and update CrawlKit.

## v0.3.0 - 2026-06-11

- Add explicit in-memory encrypted Granola JSON unlock for cache import and private API authentication.
- Add a clear diagnostic when Granola desktop exposes encrypted-only state, thanks @elijahmuraoka.

## v0.2.1 - 2026-05-18

- Accept plaintext Granola cache version 8 for desktop-cache sync, including
  empty local caches with no recordings or documents.
- Expose an explicit desktop-cache import command in crawlkit metadata.

## v0.2.0 - 2026-05-18

- Preserve explicit `sync --no-transcripts` and `--no-panels` opt-outs when
  config defaults enable those archive sections.
- Bump routine Go module and GitHub Actions dependencies.
- Add `graincrawl check-update` and passive release notices backed by
  `crawlkit/releasecheck`.
- Move documented Homebrew installs to `openclaw/tap`.
- Add a repo-local `graincrawl` agent skill for local archive, freshness,
  source-unlock, and verification workflows.
- Add `graincrawl sql` for read-only local archive queries and document
  agent-friendly SQL examples in the repo-local skill.
- Add the project banner image and README placement.

## v0.1.0

- Scaffold `graincrawl` as a local-first Granola archive CLI.
- Add Granola private API and desktop cache sync adapters.
- Add SQLite archive commands for notes, transcripts, panels, people,
  workspaces, search, runs, Markdown export, snapshots, and TUI browsing.
- Add CI, release, Homebrew tap, and package distribution scaffolding.
