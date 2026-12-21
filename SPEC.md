# Original graincrawl design

This document records the initial design and experiments with Granola 7.162.5.
For supported commands and current source limitations, see the
[command reference](docs/commands.md) and [security model](docs/security.md).

## intent

Build `graincrawl` as the local-first crawler/archive tool for Granola notes,
transcripts, summaries, panels, and meeting metadata.

The product should feel like the other crawl apps:

- local SQLite archive
- deterministic sync runs
- readable JSON command surfaces
- optional terminal browser
- portable snapshot/export support
- strict handling of live app stores and secrets

The important difference is that Granola has multiple overlapping access
surfaces: a private API, an official public API, plaintext desktop cache,
Electron safeStorage encrypted JSON, OPFS SQLCipher state, and a bundled
companion CLI. `graincrawl` should treat those as source adapters with clear
trust and support boundaries, not one mushy importer.

## current findings

Verified against local Granola `7.162.5` on macOS.

Private API:

- `supabase.json` contains `workos_tokens.access_token`, `refresh_token`,
  `obtained_at`, `expires_in`, and user/workspace metadata.
- `POST https://api.granola.ai/v2/get-documents` works with no body or `{}`.
- `POST https://api.granola.ai/v2/get-documents` with
  `{ "include_shared_with_me": true }` returns `docs`, `deleted`, and `shared`.
- `POST https://api.granola.ai/v1/get-documents-batch` works with
  `{ "document_ids": [...] }`.
- `POST https://api.granola.ai/v1/get-document-transcript` works with
  `{ "document_id": "..." }`.
- `documentId` and `id` are not accepted by `get-document-transcript`.
- `POST https://api.granola.ai/v1/get-document-panels` works with
  `{ "document_id": "..." }`.

Local cache:

- `~/Library/Application Support/Granola/cache-v6.json` is plaintext on the
  tested install.
- It includes `documents`, `transcripts`, `meetingsMetadata`, notes markdown,
  notes plain text, people, calendar data, and transcript chunks.
- Feature flags currently show `encrypted_cache_storage` and
  `encrypted_supabase_storage` as disabled on the tested install.

Encrypted JSON:

- `storage.dek` is wrapped by Electron `safeStorage`.
- JSON encrypted payloads use AES-256-GCM with:
  - 12 byte IV prefix
  - encrypted payload body
  - 16 byte auth tag suffix
- A generic Electron process could not unwrap `storage.dek`.
- An Electron helper with app name set to `Granola` could unwrap `storage.dek`
  and decrypt `user-preferences.json.enc`.
- On the tested install:
  - `cache-v6.json` has no `.enc` sibling
  - `supabase.json` has no `.enc` sibling
  - `user-preferences.json.enc` decrypts successfully

OPFS:

- Granola stores OPFS files under Chromium `File System` origins.
- Active UI origin is `app://ui`.
- The OPFS SQLite database is opened as:
  `file:granola.db?vfs=multipleciphers-opfs-sahpool`.
- It uses SQLCipher via `PRAGMA cipher = 'sqlcipher'` and `PRAGMA legacy = 4`.
- The raw SQLite key is stored indirectly in `IndexedDB` database
  `granola-encryption`, object store `keys`:
  - `kek`: non-extractable WebCrypto AES-GCM key
  - `dek`: wrapped key plus IV
- Running an Electron probe under `app://ui` against a copied profile recovered
  the raw 32 byte SQLCipher key and opened the OPFS DB.
- Verified tables:
  - `system`
  - `ydocs`
  - `document_panels`
  - `calendar_events`
  - `pre_meeting_briefs`
  - `document_panels_fts*`
- Verified row counts in the copied profile:
  - `ydocs`: 27
  - `document_panels`: 1
  - `calendar_events`: 14
  - `pre_meeting_briefs`: 0
- `ydocs` prefixes were `notes` and `summary`.

Companion CLI:

- Granola ships a bundled binary:
  `/Applications/Granola.app/Contents/Resources/bin/granola`.
- It exposes:
  - `granola notes list`
  - `granola notes get`
  - `granola notes transcript get`
- The CLI talks to a desktop app socket and metadata file:
  - metadata: app data `Granola/companion-cli/companion-cli.json`
  - socket: temp `granola-companion-cli.sock`
- The desktop server is gated by Granola feature flag `companion_cli`.
- The tested local app did not have the companion server active.

## product stance

Default to the private API because it is the richest verified source and does
not require local DB surgery.

Use local files for fallback, diagnostics, and offline recovery.

Treat Keychain, safeStorage, OPFS, and WebCrypto paths as explicit unlock
operations. No surprise Keychain prompts. No background helper. No raw key or
token persistence unless the operator opts in.

`graincrawl` should be a sober archive tool, not a stealth extractor. The
operator should always know which trust boundary is being crossed.

## non-goals

- no hosted service
- no browser UI in v1
- no mutation endpoints
- no writes to Granola app data
- no writes to `supabase.json`, `cache-v6.json`, OPFS files, IndexedDB files, or
  companion CLI metadata
- no automatic token refresh that mutates Granola state
- no hidden Keychain/safeStorage access during ordinary `status` or `notes`
  commands
- no vendoring Granola app bundle assets
- no crawlkit provider-specific code
- no transcript/audio recording or live meeting capture

## repository identity

- repo: `github.com/openclaw/graincrawl`
- module: `github.com/openclaw/graincrawl`
- binary: `graincrawl`
- language: Go for the CLI/archive
- encrypted JSON: in-process Go implementation after explicit authorization;
  future OPFS work may still require Electron
- shared library: `github.com/openclaw/crawlkit`
- default local app dir: `~/.config/graincrawl`

## source adapters

### `private-api`

Primary source.

Reads Granola's private API using the desktop WorkOS token from
`supabase.json`.

Capabilities:

- list notes
- hydrate notes by id
- hydrate transcript chunks
- hydrate panels/summaries
- include shared notes when requested
- eventually hydrate people, workspaces, document lists, attachments, and
  calendars if needed

Known read endpoints:

- `v2/get-documents`
- `v1/get-documents-batch`
- `v1/get-document-transcript`
- `v1/get-document-panels`
- `v1/get-document-lists`
- `v1/get-document-lists-metadata`
- `v1/get-people`
- `v1/get-workspaces`

Default request headers:

- `Authorization: Bearer <access_token>`
- `Content-Type: application/json`
- `X-Client-Version: <detected Granola version>`
- `X-Granola-Platform: darwin`
- `X-Granola-Workspace-Id: <active workspace id>` when available

Token behavior:

- Read `supabase.json` plaintext when available.
- If `supabase.json.enc` exists and is newer, require explicit unlock.
- If token is still valid, use it.
- If token is expired, default behavior is to fail with a clear message:
  `open Granola or run graincrawl unlock --allow-refresh`.
- Optional later behavior: refresh into `graincrawl`'s own credential store,
  not Granola's `supabase.json`.
- Never print tokens, refresh tokens, auth headers, or decoded JWTs.

API stability:

- This is private and unsupported.
- Every request wrapper should centralize endpoint names and payload shapes.
- `doctor api --probe` should make one low-cost read call and report only shape,
  status, and counts.
- Endpoint drift should be a normal diagnostic, not a panic.

### `public-api`

Optional official adapter.

Use this only when the operator supplies an official Granola public API key.
Business and Enterprise workspaces can create scoped personal API keys.

The adapter archives notes, summaries, calendar-event identity, and optional
transcripts. The official API does not expose panels or deletion events, so
graincrawl must not infer deletion from a note disappearing from a later page.

Configuration:

- `GRANOLA_PUBLIC_API_KEY`
- `allow_public_api = true` or `GRAINCRAWL_ALLOW_PUBLIC_API=true`
- never persist the API key in graincrawl config or SQLite

Commands should make source limitations obvious:

- `graincrawl sync --source public-api`
- `graincrawl sources`

### `desktop-cache`

Fallback and offline source.

Reads:

- `~/Library/Application Support/Granola/cache-v6.json`
- optionally configured profile path

Capabilities:

- notes and note metadata
- transcript chunks when present
- meeting metadata
- calendar event blobs
- feature flag/state diagnostics

Rules:

- Copy live files into a temp dir before parsing.
- Refuse files over a configured max size unless `--allow-large-cache`.
- Never write to the Granola profile.
- Validate top-level shape: `cache.version == 6`.
- Emit warnings for unknown major cache versions.

Encrypted cache behavior:

- If `cache-v6.json.enc` exists and is newer than plaintext, require
  `graincrawl unlock --surface encrypted-json`.
- Do not silently fall back to stale plaintext unless `--allow-stale-plaintext`
  is explicit.

### `encrypted-json`

Explicit macOS unlock source for Electron safeStorage-backed JSON files.

Inputs:

- `storage.dek`
- `cache-v6.json.enc`
- `supabase.json.enc`
- `user-preferences.json.enc`

Process:

1. Operator runs an explicit command:
   - `graincrawl unlock encrypted-json`
   - or `graincrawl sync --source desktop-cache --unlock encrypted-json`
2. CLI validates `allow_encrypted_json` and `keychain_prompt_mode`, then
   snapshots only the requested encrypted files into memory.
3. CLI reads the `Granola Safe Storage` / `Granola Key` generic password
   through `/usr/bin/security`.
4. CLI unwraps the Chromium `v10` safeStorage payload using the macOS
   PBKDF2/AES-CBC format.
5. CLI AES-GCM decrypts only the requested `.enc` files.
6. CLI imports data and clears sensitive byte buffers where practical.

Security rules:

- No hidden command or alternate Keychain entry point.
- No raw DEK logs.
- No raw token logs.
- No decrypted file written to disk.
- Keychain prompts must only happen inside explicit unlock commands.
- CLI output must say which surface triggered Keychain/safeStorage access.

Potential Keychain friction:

- macOS may bind the safeStorage secret to app name/service/account identity.
- The Keychain lookup may trigger a prompt that references `security` or
  graincrawl.
- If access is denied, `graincrawl` should degrade cleanly:
  `encrypted storage locked; rerun with --unlock or use private-api`.
- If the safeStorage format changes, fallback to asking the operator to open
  Granola and use API/companion CLI.

### `opfs`

Advanced local source.

This should not be v1 default. It is real, but it crosses too many fragile
boundaries to use silently.

Use cases:

- recover panel/calendar/Yjs state when private API is unavailable
- compare OPFS panel state to API/cache state
- future forensic/debug command

Process:

1. Copy Granola `IndexedDB` and `File System` directories into a temp profile.
2. Start a short-lived Electron helper with:
   - userData set to the temp profile
   - `app://ui` registered as secure/standard
   - no network requirement
3. Under `app://ui`, read IndexedDB `granola-encryption/keys`.
4. Use WebCrypto to unwrap the SQLCipher key.
5. Use Granola's installed app assets, not vendored assets, to load the same
   SQLite WASM/OPFS VFS path.
6. Open `granola.db` read-only when possible.
7. Query only whitelisted tables.
8. Return normalized rows to the Go CLI.
9. Delete temp profile.

Rules:

- Never operate directly on the live OPFS profile.
- Never persist the SQLCipher key.
- Never print the SQLCipher key.
- Refuse if Granola version cannot be detected.
- Version-gate the helper because minified export names may drift.
- Prefer read-only/select queries.
- Keep OPFS import behind `--source opfs` or `--unlock opfs`.

Whitelisted tables for initial support:

- `system`
- `document_panels`
- `calendar_events`
- `pre_meeting_briefs`
- `ydocs`

Initial OPFS import should store raw source rows plus enough normalized fields
for browsing. Do not attempt full Yjs reconstruction in v1 unless notes/panels
need it and the representation is stable.

### `companion-cli`

Potentially cleanest local source when Granola enables it.

The bundled CLI already exposes the product nouns we need:

- notes list
- notes get
- notes transcript get

`graincrawl` should detect it in `doctor` and prefer it only when:

- bundled binary exists
- companion metadata exists
- socket is reachable
- auth handshake succeeds

Do not depend on it for v1 because feature flag `companion_cli` may be off.

## CLI and configuration

See the [command reference](docs/commands.md) and
[example configuration](config.example.toml). Run `graincrawl init` to
generate the paths for the current machine.

## database model

Use `crawlkit/store` for SQLite open/migration hygiene when available.

Core tables:

- `source_objects`
- `notes`
- `note_revisions`
- `transcript_chunks`
- `document_panels`
- `calendar_events`
- `people`
- `workspaces`
- `sync_runs`
- `sync_items`
- `source_state`
- `attachments`
- `export_manifests`

`source_objects`:

- `source`: `private-api`, `public-api`, `desktop-cache`, `encrypted-json`,
  `opfs`, `companion-cli`
- `kind`: provider object kind
- `source_id`: provider id
- `document_id`
- `payload_json`
- `payload_hash`
- `observed_at`

`notes`:

- `id`
- `title`
- `type`
- `status`
- `created_at`
- `updated_at`
- `deleted_at`
- `workspace_id`
- `owner_json`
- `people_json`
- `calendar_event_id`
- `notes_plain`
- `notes_markdown`
- `summary_text`
- `summary_markdown`
- `source`
- `payload_hash`
- `last_seen_at`

`transcript_chunks`:

- `id`
- `document_id`
- `start_timestamp`
- `end_timestamp`
- `source`
- `is_final`
- `speaker_user_id`
- `text`
- `payload_hash`

`document_panels`:

- `id`
- `document_id`
- `title`
- `template_slug`
- `content_plain`
- `content_markdown`
- `content_json`
- `created_at`
- `updated_at`
- `last_viewed_at`
- `ydoc_version`
- `ydoc_cached_at`
- `source`

Indexes:

- notes by `created_at`
- notes by `updated_at`
- notes by `workspace_id`
- transcript chunks by `document_id,start_timestamp`
- panels by `document_id`
- source objects by `source,kind,source_id`
- FTS over title, notes plain/markdown, summary text, panel text, transcript
  text

## sync semantics

Private API sync:

1. Load token source.
2. Check expiry.
3. Fetch documents with `include_shared_with_me`.
4. Upsert note summaries and source payloads.
5. For changed/new notes, call `get-documents-batch`.
6. If enabled, call transcript endpoint per changed/new note.
7. If enabled, call panels endpoint per changed/new note.
8. Record deleted ids from API response.
9. Record sync run counts and endpoint statuses.

Desktop cache sync:

1. Snapshot cache file into temp dir.
2. Parse shape and version.
3. Upsert documents, transcripts, meeting metadata, and source payloads.
4. Mark source as `desktop-cache`.
5. Do not interpret absent objects as deleted unless source has complete list
   semantics.

Encrypted JSON sync:

1. Require explicit unlock.
2. Decrypt target JSON files in memory after authorization.
3. Reuse desktop cache or supabase token parser.

OPFS sync:

1. Require explicit unlock.
2. Copy profile state to temp dir.
3. Open OPFS DB through helper.
4. Import whitelisted tables.
5. Normalize document panels/calendar events when practical.
6. Store opaque Yjs state as source payload until a stable reconstruction path
   exists.

Companion CLI sync:

1. Detect companion metadata and socket.
2. Authenticate using metadata token.
3. Use notes list/get/transcript commands.
4. Normalize output using the same note/transcript model.

Conflict behavior:

- Prefer private API for canonical note metadata.
- Prefer private API transcripts over cache transcripts when ids match.
- Prefer latest `updated_at` for notes/panels when source reliability is equal.
- Keep all raw source payloads for audit.
- Show source disagreements in `doctor data` or `graincrawl note diff <id>`.

## keychain and unlock process

This is the riskiest part. Make it boring and explicit.

Encrypted JSON implementation:

- no hidden command or alternate executable mode
- runs only after public command authorization checks
- Keychain timeout: 30 seconds
- snapshots requested encrypted files into memory before Keychain access
- clears the Keychain secret, DEK, encrypted snapshot, and decrypted payload
  buffers where practical

Unlock surfaces:

- `encrypted-json`: Electron safeStorage plus AES-GCM JSON decrypt
- `opfs`: IndexedDB/WebCrypto unwrap plus OPFS SQLCipher open
- future `api-refresh`: optional token refresh into graincrawl-owned keychain

Rules:

- `graincrawl status` and ordinary `graincrawl notes` must not trigger
  Keychain prompts.
- Commands that may prompt must include `unlock` or `--unlock`.
- Command output must identify the surface that triggered Keychain access.
- In JSON mode, report `requires_unlock` instead of prompting unless
  `--unlock` is present.
- The decryptor returns only requested data, never the raw safeStorage DEK.
- Raw `/usr/bin/security` stderr is discarded.
- The decryptor refuses unknown safeStorage prefixes and malformed encrypted
  payload formats.
- Helper refuses to read live OPFS directly; it must copy first.

Keychain UX:

- If macOS prompts, the prompt may name `security` or graincrawl.
- Document this in `doctor encrypted-json --explain`.
- If access is denied, exit non-zero with an actionable message.
- Do not retry in a loop. One prompt attempt per command.

## security and privacy

Default redactions:

- tokens
- refresh tokens
- decoded JWT payloads
- email addresses in non-verbose doctor output
- transcript text in diagnostics
- note body text in diagnostics
- raw Keychain/safeStorage errors that include secret material

File permissions:

- config dir: `0700`
- database: `0600`
- temp dirs: `0700`
- exported snapshots: normal user-readable unless `--private-mode`

Network:

- private API source should only call allowlisted read endpoints.
- no mutation endpoints in v1.
- no telemetry.
- no upload.

Data deletion:

- `graincrawl reset` deletes only graincrawl state.
- Never delete Granola profile files.

## crawlkit boundary

Keep provider-specific code in `graincrawl`.

Use `crawlkit` for:

- config path/runtime dir helpers
- SQLite open/migration hygiene
- output envelopes
- progress logs
- snapshots
- mirror/export support
- TUI row presentation if it fits
- safe local cache snapshot helpers if generic enough

Do not add Granola-specific API clients, schemas, OPFS helpers, Electron
helpers, or token parsing to `crawlkit`.

If OPFS/keychain helper patterns later repeat across multiple crawl apps, move
only the generic process supervisor/temp-copy/redaction mechanics into
`crawlkit`, not Granola logic.

## validation plan

Unit tests:

- config defaults
- migrations
- API response parsers
- cache parser
- transcript ordering
- panel markdown/plain extraction
- source conflict handling
- redaction
- output envelopes

Integration tests:

- private API client with fixture transport
- desktop cache import from temp fixture
- encrypted JSON unlock with synthetic encrypted payloads
- OPFS helper behind a build tag or manual macOS test

Run `make check` for the local gate. Use temporary config, profile, cache,
and database paths for manual checks. See [CONTRIBUTING.md](CONTRIBUTING.md)
for the read-only boundary.
