# Command reference

`graincrawl` reads Granola data into its own local SQLite archive. Commands that inspect or sync Granola never write to the Granola profile.

## Global options

```text
graincrawl [--json] [--config <path>] [--version] <command> [args]
```

| Option | Purpose |
|---|---|
| `--json` | Write structured JSON. Put it before the command so free-form search and SQL arguments remain unambiguous. |
| `--config <path>` | Use a specific TOML config instead of the default or `GRAINCRAWL_CONFIG`. |
| `--version`, `-v` | Print build metadata. |
| `--help`, `-h` | Print the built-in command overview. |

Append `--help` or `-h` to a command or subcommand to print usage without opening the archive. Search for a literal flag with `graincrawl search -- --help`. Free-form SQL and search terms keep their usual meaning.

Supply values as `--option value` or `--option=value`. Omit an optional selector to use the default. Blank or missing values for `--config`, `--source`, `--unlock`, `--out` and `--limit` are errors. Specify each command option once. Limits must be positive integers.

## Setup and sync

| Command | Purpose |
|---|---|
| `graincrawl init` | Create the config and archive directories. |
| `graincrawl doctor` | Inspect Granola, config, archive, and unlock state without prompting for Keychain access. |
| `graincrawl sources` | Show which source adapters the current config allows. MCP requires explicit selection. This report does not check OAuth access. |
| `graincrawl sync` | Sync from the configured source; `refresh` is an alias. |
| `graincrawl sync --source private-api` | Require the private desktop API session. |
| `graincrawl sync --source public-api` | Use Granola's official API with `GRANOLA_PUBLIC_API_KEY`. |
| `graincrawl sync --source mcp` | [Read recent summaries through Granola MCP](#granola-basic-through-mcp) after authorizing mcporter. This full scan rejects `--limit`, `--no-transcripts`, `--no-panels` and `--unlock`. |
| `graincrawl sync --source desktop-cache` | Import the local plaintext desktop cache. |
| `graincrawl import-csv --namespace <name> --title-column <header> --summary-column <header> <file>` | Import an explicitly mapped CSV export. A transcript column may also be mapped. |
| `graincrawl sync --limit <n>` | Limit the number of notes processed. |
| `graincrawl sync --no-transcripts --no-panels` | Skip transcript and panel hydration for this run. |
| `graincrawl runs --limit <n>` | List recent sync runs. |
| `graincrawl status` | Show archive counts and the SQLite path. |

`private-api`, `public-api`, `mcp`, and `desktop-cache` are supported sync sources. `public-api` must be explicitly enabled with `allow_public_api = true` or `GRAINCRAWL_ALLOW_PUBLIC_API=true`; its key is read only from `GRANOLA_PUBLIC_API_KEY`. It archives notes, summaries, and transcripts available to the key, but the official API does not expose panels or deletion events.

Public API sync rejects missing or repeated pagination cursors instead of requesting the same pages indefinitely. Notes already archived remain available, but the failed run is not recorded as successful.

Desktop-cache sync processes notes by update time, newest first, then creation time and note ID to break ties. A limited sync, including the default limit of 100, therefore consistently archives the newest notes. This ordering also applies to unlocked encrypted desktop caches.

Private API document hydration uses sequential batches of at most 50 IDs, skipping the request when there are no IDs. All batches must succeed before notes are written. A failed batch request stops sync with a nonzero exit and no successful sync-run record; the deletion feed is also deferred, even when earlier batches succeeded. Existing archived notes stay unchanged, though workspace metadata may already have been retained. A successful empty batch response keeps the listed documents. Rerun sync after the upstream failure clears.

Private API sync stops and exits nonzero if an enabled transcript or panel fetch fails. It does not record a successful sync run. Writes completed before the error remain in the archive; later documents and the deletion feed are not processed. Rerun the same sync after the upstream failure clears to finish hydration and process deletions. Existing records are updated by identity rather than duplicated. Successful empty responses are valid, and `--no-transcripts` or `--no-panels` skips the corresponding fetch entirely.

Public API rate-limit responses are retried up to three times. Each `Retry-After` wait is capped at 60 seconds, so a distant retry date or oversized delay cannot stall sync for hours.

All sync sources exit nonzero if the completed run cannot be recorded in the archive. Already archived data remains available; rerun sync once the database write failure is resolved.

## Read the archive

| Command | Purpose |
|---|---|
| `graincrawl notes --limit <n>` | List archived notes. |
| `graincrawl search <query> --limit <n>` | Search archived notes. |
| `graincrawl note get <id>` | Show one archived note. |
| `graincrawl transcripts get <id>` | Show transcript chunks for a note. |
| `graincrawl panels get <id>` | Show panels for a note. |
| `graincrawl people --limit <n>` | List retained people source objects. |
| `graincrawl workspaces --limit <n>` | List retained workspace source objects. |
| `graincrawl sql <query>` | Run a read-only SQL query against the archive. |
| `graincrawl tui --limit <n>` | Browse archived notes in the terminal. |

Search matches literal substrings across note titles, bodies, summaries, transcripts, and panel content. Queries and archived text use the same Unicode lowercase conversion, so `ÉMILE` matches `Émile`. Percent signs, underscores, and backslashes remain literal characters; search does not rewrite archived text.

The TUI detail pane is assembled from the SQLite archive, including note text, transcript chunks, panels, and retained source metadata.

## Export and portability

| Command | Purpose |
|---|---|
| `graincrawl export markdown --out <dir> --limit <n>` | Export notes as Markdown. |
| `graincrawl snapshot create --out <dir>` | Create a portable crawlkit snapshot. |
| `graincrawl import <snapshot-dir>` | Merge a snapshot into the archive. |
| `graincrawl import --replace <snapshot-dir>` | Restore exactly, removing rows absent from the snapshot. |

Merge imports keep existing local payloads on identity conflicts and preserve tombstones found on either side.

Markdown export exits nonzero if a note's transcript or panels cannot be read. The affected note's output file is left unchanged; files exported earlier in the run remain. Empty transcript and panel sections are valid.

Notes without a creation date keep the existing `0001-01-01-` filename prefix and note-specific hash. This lets a repeat export replace the same file. The date inside the Markdown reads `unknown`.

Each Markdown file is written completely before replacing its destination, with owner-only read/write permissions (`0600`). Existing symbolic and hard links are replaced without changing their targets. A write or replacement failure leaves the previous destination intact.

Snapshot shard paths must be relative to the snapshot directory. Imports reject absolute paths and paths that traverse outside that directory.

## Security and diagnostics

| Command | Purpose |
|---|---|
| `graincrawl unlock` | Report whether an explicit unlock is possible. |
| `graincrawl unlock encrypted-json` | Explicitly access legacy encrypted JSON when enabled and still supported. |
| `graincrawl sync --source <source> --unlock encrypted-json` | Unlock legacy encrypted source state in memory for that sync. |
| `graincrawl secrets` | Report graincrawl-managed secret policy without printing secret values. |
| `graincrawl metadata` | Print crawlkit control metadata for scripts and dashboards. |
| `graincrawl check-update` | Check GitHub Releases for a newer version. |
| `graincrawl version` | Show version, commit, and build date. |

Legacy encrypted JSON requires `allow_encrypted_json = true` and an explicit unlock command or sync flag. Decrypted payloads stay in process memory. The [security model](security.md) documents the Keychain boundary and Granola 7.427+ behavior.

The public API key is never written to graincrawl config or SQLite. Inject it at runtime, for example with `op run --env-file <template> -- graincrawl sync --source public-api`.

Release-check HTTP requests time out after 30 seconds if the server does not respond.

## JSON and automation

Every command that returns data accepts the global `--json` option. For example:

```bash
graincrawl --json doctor
graincrawl --json status
graincrawl --json search "decision"
graincrawl --json sql "select source, count(*) as notes from notes group by source"
```

Text output shows control characters in titles and notes as codes such as `\u001b`. Titles stay on one line, while note text and SQL values keep tabs and line breaks. Use `--json` for the original values.

`graincrawl metadata` describes the stable crawlkit control surfaces available to scripts and status dashboards.

## Shell completion

```bash
# bash
source <(graincrawl completion bash)

# zsh, after initializing completion with autoload -Uz compinit && compinit
source <(graincrawl completion zsh)
```

Both shells complete `check-update` and suggest `private-api`, `desktop-cache`, `public-api`, and `mcp` for `sync --source`. Zsh also supports installing the generated script as `_graincrawl` in a directory on `$fpath` before running `compinit`.

## Granola CSV exports

Before committing, the importer validates the new rows with CrawlKit's snapshot exporter. This writes a temporary, unencrypted snapshot in a private `graincrawl-snapshot-validation-*` directory under the OS temporary directory. Normal completion and errors remove it. A forced termination can leave it behind. Use a private temporary location with enough free space.

Granola's [Basic plan](https://docs.granola.ai/help-center/managing-your-account/subscriptions-and-billing) offers a CSV through Settings > Profile > Generate CSV. Open the emailed link with the same Granola account and extract the CSV from the ZIP into a private directory. [Granola exports](https://docs.granola.ai/help-center/sharing/exporting-notes) cover owned notes with summaries in the selected workspaces. Deleted notes and notes without summaries are excluded. Check your file's headers locally before importing. Do not share the CSV to obtain help.

```sh
graincrawl import-csv --namespace personal --title-column document_title \
  --summary-column summary --transcript-column transcript /private/path/notes.csv
```

These headers were verified against one Granola export. Omit `--transcript-column transcript` if the column is missing. Leaving it unmapped skips transcript indexing, but the archive still retains the complete input file. Specify a summary column, a transcript column, or both. Use the same namespace when repeating an import from the same account. Each row keeps all its columns and the original CSV bytes are retained in the archive and snapshots. Identical rows with the same column mapping deduplicate. A changed row or different mapping becomes a separate record, and these CSV records do not merge with records from API or cache sources. Blank titles or blank mapped content, duplicate rows, duplicate headers, malformed CSV, links and files above 64 MiB are rejected. Portable snapshots also limit each encoded row to 64 MiB, including its newline. The original file is stored as base64, and JSON escaping can expand individual rows. Even a file below the input limit can exceed the snapshot limit. GrainCrawl checks every affected record before commit and rolls back the entire import if any record is too large. Split large exports at CSV record boundaries, keep the header in each file and use the same namespace and mapping. If one record alone exceeds the limit, splitting the file will not help.

No source dates or speaker labels are inferred. Times shown for CSV notes are unknown. Import preserves the CSV's limitations and cannot establish account-wide completeness. This is a manual export and import, and is not an automatic provider sync. Automated tests use synthetic data only.

## Granola Basic through MCP

This experimental reader scans the [30 days available on Basic](https://docs.granola.ai/help-center/managing-your-account/subscriptions-and-billing) through the [Granola MCP server](https://www.granola.ai/mcp). It uses the connected account's access. Check which account and workspaces are connected before you run it. The first successful capture binds the archive to a hash of the login email. Use a separate archive if that email changes.

Install mcporter and Node on your PATH. The synthetic transport test used mcporter 0.18.0. Create a dedicated JSON file outside your archive and point `GRANOLA_MCP_CONFIG` to its absolute path. The file selects only the official server. Keep tokens out of it.

```json
{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp","auth":"oauth"}}}
```

Use a separate archive for each Granola login. Sync checks the account before listing meetings. Snapshot imports roll back if the resulting archive would contain MCP notes from different accounts. If Granola omits a summary even when requested individually, check access in the active workspace or import an available CSV export.

Authorize once in the browser, then run the sync separately.

```sh
export GRANOLA_MCP_CONFIG="$HOME/.config/granola-mcp.json"
mcporter auth granola --config "$GRANOLA_MCP_CONFIG"
```

Sync uses cached credentials. Repeat authorization if access expires. The reader calls `get_account_info`, `search_meetings` and `get_meetings`. The [Basic tool limits](https://docs.granola.ai/help-center/sharing/integrations/mcp) exclude transcript tools and normally allow ten detail requests per hour. This reader requests up to ten meetings at a time and makes at most ten detail calls per run. Both crawlers share the provider's quota when connected to the same account.

Each scan covers only the [active workspace](https://docs.granola.ai/help-center/sharing/integrations/mcp). Select each additional workspace in Granola and rerun sync separately. Keep the workspace unchanged during each scan. The crawler never switches workspaces.

A scan lists the rolling window and checks the account again before accepting results. If the quota runs out, retry after an hour. Partial batches are stored as sensitive plaintext under `granola-mcp-progress` in the user's private cache, keyed by account. They are outside the archive and backup. A retry lists the window again and uses saved summaries only for IDs still present. Saved details keep their original fetch time so that resuming cannot overwrite newer summaries restored from a snapshot. Older checkpoints without a fetch time are treated as undated. A resumed result can include older text until the next fresh scan. A successful archive commit clears the active checkpoint. When a checkpoint reaches seven days, the next scan preserves it as `stale-*.json` before requesting fresh details.

**Review stale and unlisted summaries manually.** If a saved meeting disappears from a complete, nonempty listing, the reader moves its summary out of the active checkpoint before requesting more details. Look for `stale-*.json` and `unlisted-*.json` in `~/Library/Caches/granola-mcp-progress` on macOS or `$XDG_CACHE_HOME/granola-mcp-progress` (normally `~/.cache/granola-mcp-progress`) on Linux. These plaintext files may be the only copy. They are outside the archive and snapshots. Copy anything you need to secure storage before removing the files manually. GrainCrawl never expires these copies. The operating system may clear the cache.

When the server marks a listing incomplete, the reader retries smaller time ranges. An empty scan, a persistently incomplete range or an unexpected schema stops the scan. Check the selected workspace if the listing is empty. Retry later if MCPorter reports an offline connection or an HTTP 5xx service error. A record with an explicitly empty summary counts as skipped. If every summary is empty, check the selected workspace or retry when summaries are available.

If a retry reports an invalid or inaccessible checkpoint, check permissions on the private cache directory and file. Move only the affected account's damaged checkpoint to a private location before restarting the scan. Preserve it until you verify the new archive. A fresh scan can miss pending summaries that have left the window. Reauthorizing alone cannot repair a damaged checkpoint.

The archive stores an account-scoped ID, title, meeting time and summary. The reader excludes separate private notes, attachments, transcripts and credentials. Text itself can still contain private information. Tests used synthetic JSON and tagged text responses and a synthetic OAuth cache. The live response format and token renewal remain unverified.

Run `graincrawl sync --source mcp` after authorization. If a sync reports that it committed but could not remove its checkpoint, the notes are already in the archive. Check the permissions on `granola-mcp-progress` in your user cache and remove only the completed checkpoint before the next scan. Keep unfinished batches and `unlisted-*.json` files separate. The private desktop and API sources keep their existing defaults. Use [CSV import](#granola-csv-exports) to bring in older exports. The two paths use separate identities and can overlap. No automatic account-wide reconciliation is implied.
