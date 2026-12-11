# Core 0.131.0: import an Obsidian vault, and check one

Prepared 2026-12-11 by Claude (thread "Build Obsidian release D importer"). Obsidian parity release D, the Core part
(build plan "Obsidian parity: build plan"), with Slate Viewer 0.88.0. Tier: Core: bringing your own notes into your
own instance is a personal need, and nothing here is about hosting or organisations. In Company 0.96.120. 0.128.0
stays for rename release 2.

## What changes

- **`import`** (POST `.../import?folder=`, new; site, REST, apps that write files; `obsidian_import.go`): the body is a
  vault as a zip (at most 100 MB, the most Cloudflare passes in one request; Slate Viewer splits a bigger vault into
  several zips of whole files). Files keep their places under `folder`. Left out: `.obsidian/` (Obsidian's settings),
  `.trash/`, other names starting with a dot, and zip litter (`__MACOSX/`, `.DS_Store`, `Thumbs.db`, `desktop.ini`,
  `._*`, not reported). Nothing already there is replaced (checked without regard to capitals), so sending a zip again
  adds only what is missing. Text files become ordinary files (UTF-16/32 with a BOM converted); pictures, PDFs and
  other files become virtual files, never converted (no Docling run). Locks, GitHub folders (refused), file-name rules,
  the 100 MB file limit, the space's 5 GB of virtual files, its file count and text limits all apply; a zip may unpack
  to at most 1 GB (zip bombs). New folders get their AGENTS.md and settings file. One commit,
  "Import from Obsidian: N files into F". Answers `{space, folder, oldState, newState, imported, notes, attachments,
  skipped: [{path, why, reason}]}` (why: obsidian, trash, hidden, name, exists, clash, locked, size, type, space, stored: a picture or other file the bucket could not take just then; the rest still comes in),
  201 when it added files.
- **`vault-report`** (GET `.../vault-report?folder=`, new; read; `vault_report.go`): what to look at in a folder holding
  a vault, imported or synced in: notes and other files counted; Obsidian's own folders found; links that reach no file
  (`[[wiki links]]` and embeds by B's resolver over the space's shown files, with the folder's aliases; Markdown links
  relative to the note), up to 1000 with the total; and files using what Collumii doesn't show as Obsidian does: canvas,
  base, Excalidraw, Kanban, Dataview, Tasks and search-query blocks, Templater `<% %>` and Obsidian template words
  `{{date}}` `{{time}}` `{{title}}` (Collumii writes `{{@today:FMT}}`), up to 200 files each with the count. The report
  note Slate Viewer writes ("Obsidian import report*.md") is left out.
- **The service comes back after any reboot** (small bugs, Dave 2026-12-11; `data_lock.go`, new, used by `Open` and
  `MigrateAccounts`). The data directory lock `.service-lock` holds the owner's pid and now, on Linux, its boot id
  (`/proc/sys/kernel/random/boot_id`). A start that finds a lock takes it over when the owner is gone: the lock names an
  earlier boot, its pid is this process, or no running process of this program has that pid (on Linux the pid's
  `/proc/<pid>/exe` must be this program; a reboot hands old pids to others); a lock with no pid file older than 30
  seconds counts as left behind too. It logs `service lock-taken-over reason=...`. A lock held by a live metatrash
  process is still refused ("held by running pid N"). Before, every start refused until someone removed the folder
  (ip-172-31-16-53 looped 76 times after a hard reboot on 2026-12-11). `metatrash check` says "left behind ... the next
  start takes it over". `deploy/metatrash.service`: `After=network-online.target mariadb.service`,
  `Wants=network-online.target`.
- **Sign-ins last while they are used** (small bugs, Dave 2026-12-11; `sessions.go`, `accounts.go`,
  `account_http.go`). Sessions were already stored in `metatrash_sessions` and reloaded at start, but each ended 24
  hours after signing in, used or not, so a person who signed in the day before an update was signed out after it
  (the reboot on 2026-12-11 logged `account sessions-loaded count=0`). Now each recorded use (at most every 5 minutes)
  moves the end to 7 days later (`sessionLifetime`), never past 30 days from signing in (`sessionMaxLifetime`); the
  row's `expires_at` follows (only forward). The cookie lasts 30 days; the server ends the session sooner when unused.
  Steps that need a recent sign-in still ask after 10 minutes. Sessions signed in before this release slide too on
  their next use.
- `api/tool-schema.json` restMappings `importVault` and `vaultReport`.
- Shared fixture `internal/service/testdata/obsidian-vault.json` (skip rules and two reports), run by Go, Slate Viewer's
  zip splitter (TypeScript) and its desktop vault check (Rust).

## Tested (cloud)

Go 1.27.5: `go build ./...`, `go vet ./...`, `go test ./...` (database tests run in CI). New: `TestVaultSkipFixture`,
`TestVaultReportFixture`, `TestVaultEntryName`, `TestImportVaultOverREST`, `TestDataLockTakeover` (dead, reused, own and garbage
pids, an earlier boot, a live holder of this program), `TestSessionSlides`.

## Release

Tag `v0.131.0` on the `obsidian-d` head, as in Company 0.96.120's guide. No database, grant or config change. The systemd unit change needs `systemctl daemon-reload` where a server uses
Core's unit.
