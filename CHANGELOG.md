# Changelog

## 0.157.0 - Busy spaces pack themselves (2026-12-26)

Tier: Core (anyone running their own server meets the same growth). On top of 0.156.1.

- **A space whose loose Git objects pass 64 MB is flagged for packing**, and one background worker packs flagged spaces one at a time (oldest flag first, 10 seconds apart, `git repack -d` at one thread and low priority), then measures the space again at once, so its limit and Settings show the smaller size straight away. Every version is kept. Past 20 packs a pack combines them into one. Each commit writes a fresh `.metatrash/files.json` (every file in the space) as a loose object, so a space with thousands of files grew by about a megabyte a change: in December 2026 a run of ~2,500 moves added 2.8 GB to one space in a day, which packs into about 50 MB, and the space hit its limit between nightly repacks.
- The estimate of a space's loose objects comes from each full measurement (on start and daily) plus what each commit adds, so a busy space is packed soon after a restart too. A pack runs in the space's write queue: that space's writes wait for it (seconds at 64 MB). A nightly `git gc --auto` (Company `deploy/repack.sh`) can stay as a backstop.
- **mtsync names a refused move as a move**: "moving a to b was refused by the space: ...", not "b was not uploaded". It is still kept and tried again like a refused upload.
- Tests: `TestAutoPackPacksABusySpace`, `TestAutoPackCombinesPacks`, `TestAutoPackOneAtATime`. No schema, grant, configuration or dependency change.

## 0.156.1 - Tool titles inside the annotations too (2026-12-25)

Tier: Core. On top of 0.156.0.

- **Each tool's title is also `annotations.title`**, where Claude's connector directory portal looks for it (it flagged every tool of 0.156.0 as "Missing title annotation"). The top-level `title` stays, as the MCP spec has it. Module tools with a `Title` get it in both places too. Tool schema 0.26.0.
- Tests: `TestEveryToolHasTitleAndHint` and `TestModuleToolTitleAndHints` check `annotations.title`.

## 0.156.0 - Connector tools carry titles, for Claude's connector directory (2026-12-24)

Tier: Core (anyone listing their own instance as a connector meets the same rule). On top of 0.155.0.

- **Every MCP tool has a `title`** ("Read file", "Search space", "Push to GitHub", ...) next to its existing `readOnlyHint`/`destructiveHint` annotations. Claude's connector directory (claude.ai/directory/manage) refuses a server whose tools lack either. Tool schema 0.25.0; no other change to the tools.
- **Module tools can say the same**: `extension.Tool` gains `Title`, `ReadOnly` and `Destructive`. With `Title` set, Core sends the title and the annotations (`readOnlyHint`, and `destructiveHint` for a tool that changes things); without it the tool is sent as before.
- Tests: `TestEveryToolHasTitleAndHint`, `TestModuleToolTitleAndHints`. No schema, grant, configuration or dependency change.

## 0.155.0 - Uploads the space refused don't hide in the log (2026-12-23)

Tier: Core. On top of 0.154.0. With Slate Viewer 0.113.0. See docs/release-0.155.0.md.

- **mtsync keeps refused uploads** (a space at its storage limit, a file too large) in `.mtsync/state.json` (`notUploaded`), lists them (`mtsync list`: `  not uploaded <path>: <reason> (since <time>)` under the folder; `list -json`: `notUploaded`), and offers them again every 15 minutes, at `mtsync sync`, or when the file changes. Before, the refusal was a single log line and the folder still read "in sync".
- **The owner is emailed when the space's own limit refuses someone else's change**, once a day per space, with a link to the space's settings.

## 0.154.0 - Errors people can do something about (2026-12-23)

Tier: Core. On top of 0.153.0. See docs/released/release-0.154.0.md.

- **Unexpected errors carry a reference** ("Something went wrong on the server (reference K7QX2M). Try again; ..."), logged as `request failed ref=K7QX2M: <error>`, instead of "Service operation failed.".
- **Lost file content says what to do** (upload it again or delete it) instead of "try again later", and the file shows on the activity line (kind `file`) until then. Still 503 `unavailable`.
- **Skips that need a person count as failures**: the agent's daily cap, the folder's hourly limit, no agent for the action.
- **An email when an action fails**: whoever pays, once a day per action, with the hint and a link to `#failed-runs`.
- **Conversion failures are kept** across a clean restart (`conversion-failures.json`), and a file the converter gave up on stays listed with why.
- **mtsync `activity FOLDER`** (`-json`): the activity line for the desktop app.

## 0.153.0 - Failed agent runs you can find, try again or dismiss (2026-12-23)

Tier: Core. On top of 0.152.2. See docs/released/release-0.153.0.md.

- **Failed runs stay on the activity line** until their action works again (within 7 days), as the account menu counts them; before, the line dropped them after 15 minutes. Each failed run carries `job` and `hint` (what to do, in plain words: out of credit, key refused, provider busy, too big, ...).
- **Try again or dismiss**: `POST /api/v1/site/spaces/{owner}/{slug}/failed-runs {"jobs", "do": "retry"|"dismiss"}` (website, folder settings ability). Retry queues the file again for whoever pays (re-run rules, `actionPayer`) and marks the old run `retried`; dismiss marks it `dismissed`. No schema change.
## 0.152.2 - One file the space can't give no longer stops a folder's sync (2026-12-23)

Tier: Core (anyone syncing a folder with their own instance can meet a file whose content is gone). On top of 0.152.1. With Slate Viewer 0.110.2. See docs/release-0.152.2.md.

- **mtsync skips a file whose content the space can't give** (503 `unavailable` on `GET .../content`, e.g. content lost from the bucket) and syncs the rest: the pass completes and the folder's state is saved. Before, one such file failed every pass, so a first download never finished (Dave's dave-zap/metatrash sync, stuck on `branding/collumii-logo-themes.png`, whose content was lost in November).
- Two quick tries for that answer, not twenty: twenty held the whole folder for about twenty minutes a pass.
- The skipped file is named once in the log (`skipped <path>: the space can't give its content ...`), kept in `.mtsync/state.json` (`unavailable`), tried again after an hour, at once when the space has a new version, and forgotten when it is deleted there or downloads.
- `mtsync list` shows `  skipped <path>: <reason> (since <time>)` under the folder and `mtsync list -json` gives each folder `skipped: [{path, key, reason, since}]`; the folder stays in sync. Slate Viewer 0.110.2 shows them on the sync chip.
- Any other download error still fails the pass, and now names the file.
- Tests: `TestSyncSkipsUnavailableContent`, `TestSyncDownloadErrorNamesFile`, `TestListFoldersJSON` (skipped). No server, database or config change.

## 0.152.1 - Lenses, not bases (2026-12-22)

Tier: Core. On top of 0.152.0. See docs/release-0.152.1.md.

- **Lenses**: the agents' `file_formats` guide is now kind `lens` ("# Lenses", `formats/lens.md`); `base` still answers with it. It says a lens is kept in Obsidian's base format and to call it a lens with people. Tool schema, README and docs/dashboards.md say lenses. The `.base` format and the query's `base` key are unchanged.

## 0.152.0 - Text PDFs read on the server; failed agent runs under your account (2026-12-22)

Tier: Core. On top of 0.151.0. See docs/release-0.152.0.md.

- **PDFs with a text layer are read on this server** when a converter extension (the Runpod compactor) does conversions: a PDF with text on every page and no pictures goes through poppler-utils' `pdftotext` at once (`docling: ... read on this server from its text layer (N pages, Xs)`), not to the converter. Scanned pages (a page with under 20 letters or digits), PDFs with pictures and Convert again still go to the converter. Without `pdftotext` and `pdfimages` every PDF goes to the converter, as before, and the start says so.
- **Failed agent runs under your account**: `GET /api/v1/site/todo` gives each space `failedRuns`, the folder action runs that failed and haven't worked since, in the last 7 days, for people who can change the space; they count in `total` (the account icon's red number). Slate Viewer 0.110.0 shows them in the account menu.

## 0.151.0 - Sign-in holds up under attack and restarts; replace your authenticator app (2026-12-21)

Tier: Core. On top of 0.150.0. See docs/released/release-0.151.0.md.

- **Separate day's budgets for emailed codes**: addresses with an account (sign-in, confirming it's you) get `mail:signin:day` 300, new addresses (sign-up, new address) keep `mail:global:day` 100. With the sign-up budget spent, a new address gets the usual page and no email (so the answer doesn't tell which addresses have accounts); journal `mail budget used up: no more sign-up codes are sent ...`.
- **Rate limits survive a restart** (security review F7): `rate-limits.json` in the data folder, saved every 30 s while changed and at stop, loaded at start (`rate-limits loaded count=N`).
- **The accounts secret is kept** in `account-secret` (0600, made at first start); it was new at every start.
- **Waiting sign-in state survives a clean restart**: emailed codes and attempt counts, spent proof-of-work and passkey challenges, and app connections in progress (pending OAuth requests, answers, unexchanged codes) go to `signin-state.json` at stop and are read back and the file deleted at start. After a crash, challenges issued before the start are refused.
- **Sign-in no longer holds the accounts lock across the database** (F4, sign-in paths): `startSession` replaces `startSessionLocked`; code, passkey, authenticator, recovery and extension sign-ins hold the lock only to spend the code and reserve the session.
- **Replace the authenticator app**: `POST /api/v1/site/account/security/totp/replace`, `.../totp/replace/enable {"code"}`, `.../totp/replace/cancel`; security state `totp.replacing` with the new QR and key. Needs a fresh confirmation; swap signs out other sessions and emails a notice. Slate Viewer 0.109.0 shows it.
- **Change the server's authenticator-app key** without breaking apps: accounts config `totpOldKeyFiles` (up to 4); at start, secrets sealed with an old key are sealed again under `totpKeyFile`'s, journal `totp-keys resealed=N unreadable=M`.
- No configuration change needed and no database change. Rollback to 0.150.0 is safe (it ignores the new files; don't roll back with `totpOldKeyFiles` set after re-sealing, as 0.150.0 then can't open the new seals with the old key).
- Tests: `TestRotateTOTPKey`, `TestVerifyReleasesLockDuringAccountLookup`, `TestStartSessionBoundsWithoutLock`, `TestRateLimitsSurviveRestart`, `TestSignInCodesOutliveSignUpFlood`, `TestSignInStateSurvivesCleanRestart`, `TestReplaceAuthenticatorApp`.

## 0.150.0 - Names that pass as the service are refused, and forms take no card numbers (2026-12-20)

Tier: Core (any server owner needs to stop people passing as their service; Collumii adds its own words through its brand). On top of 0.149.0. See docs/released/release-0.150.0.md.

- **Protected names** (new public package `names`, `internal/service/protected_names.go`): names are compared by their skeleton (lowercase, accents dropped, wide letters plain, lookalikes made the same: 0/o, 1/i/l/|, rn/m, vv/w, Cyrillic and Greek letters that look Latin, separators removed, doubled letters made one). No username, space address or space name people choose may contain a brand word: "Metatrash", the brand's `Name` and its new `ProtectedNames` (so `collumii-payments`, `co11umii`, `colummii` and a space called "Collumii Billing" are refused). No username may be a reserved word on its own (`names.Reserved`: support, billing, security, admin, verify, ...; `acme-support` stays free). New space names may not hold invisible or direction-turning characters (zero-width, bidi overrides). Checked where people choose: the username check and suggestions, choosing a username, creating a space. Names already taken stay; admins still give any name with `users rename` and `spaces rename`.
- **Brand** `ProtectedNames`: up to 20 more words, each 3 to 32 letters and digits.
- **Forms take no card numbers** (`forms.go`, `names.CardNumber`): a text, textarea or number answer holding a payment card number (13 to 19 digits, spaces or hyphens between, a card network's start, passing the Luhn checksum) is refused with "Don't send a card number in a form. Payments never go through a form here, so a form asking for one is not genuine."
- **Console** `names check [-word WORD]... [-json]`: lists usernames and spaces already taken that would now be refused. Changes nothing.
- No configuration or database change. Rollback to 0.149.0 is safe.
- Tests: `names/names_test.go`, `TestProtectedNames`, `TestProtectedNamesAgainstDatabase`, `TestCheckAnswers` (card cases), `TestNameFindings`.

## 0.149.0 - The public space's own name and address, and usernames for new accounts (2026-12-20)

Tier: Core. On top of 0.148.0 (both ride the same site release). See docs/released/release-0.149.0.md.

- **The public space's name and address** (`config.go`, `public_address.go`): in `spaces.json` the `public` space may have `"title"` (one line, at most 80 characters, such as "Collumii demo") and `"address"` (a valid lowercase username, such as "demo"). With an address, the website shows the space at `/spaces/<address>/…`; `/spaces/public/…` answers 301 to the same place (query kept), so old links keep working. Inside, the space is still `public`: the site API, apps and spaces.json keep that name. The title names it in page titles, `llms.txt`, the app's space list and connected AI apps. The address is a reserved username: nobody can choose it. Without either key nothing changes.
- **Usernames for new accounts** (`username_suggest.go`, `site_account.go`): `GET /api/v1/site/account/username` answers the username, or a free suggestion made from the email address. `POST /api/v1/site/account/username/check` `{"username"}` answers `{"available", "message"?, "suggestions"?}`; a name that can't be had comes with up to three free names close to it. Only an account without a username may check (409 after), at most 30 checks per account and 100 per IP address in 10 minutes. The site session answers `needsUsername: true` until one is chosen, which opens Slate Viewer 0.103.0's getting-started wizard.
- No database change. **Order matters:** add `"title"` and `"address"` to spaces.json only once 0.149.0 is running, then restart; take them out again before rolling back, because older versions refuse unknown keys in spaces.json and would not start.
- Tests: `TestPublicSpaceAddressAgainstDatabase`, `TestUsernameSuggestionAgainstDatabase`, `TestUsernameBase`, `TestPublicAddressConfig`.

## 0.148.0 - Changing data without editing the page (2026-12-20)

Tier: Core (assigning the level by organisation policy is Collumii Enterprise). On top of 0.147.0; all ride the same site release. Dave's decision of 2026-12-19: changing data (tick, drag, pick a status) is apart from changing the page.

- **`read_data` level** (`space_levels.go`, `site_api.go`, `oauth_store.go`, `invitation_permission.go`, `account_apps.go`): a member or invitation may read, change data, or write. `levelRank`, `lowerLevel` and `memberLevel` order them; `accessibleSpace.CanChangeData`; the session lists `read_data`. Connected apps of such a member only read (unchanged `effectiveAccess`).
- **Data route** (`data_changes.go`): `POST /api/v1/site/spaces/{space}/data` sets and removes notes' properties, or adds a note holding only properties, changed by the service on the note as it is now. For `read_data`: plain Markdown notes only; no templates, forms, filed copies, reserved keys or template read-only keys.
- **Database**: `deploy/account-data-level.sql` (CHECK constraints allow `read_data`); `deploy/account-schema.sql` too.
- Tests: `data_changes_test.go`. See docs/released/release-0.148.0.md.

## 0.147.0 - A short sign-up page for new visitors (2026-12-20)

Tier: Core. On top of 0.146.1 (both ride the same site release). See docs/released/release-0.147.0.md.

- **`/login/start`** (`account_http.go`, `web/login.html`): the sign-in page with only a heading, the email box and "Email me a code", one line, and "Already have an account? Sign in" (to `/login`). For someone who has just pressed a "start" button: the full page's passkey, provider, authenticator app and recovery code choices are still one click away. Sending, the code card and signing in are the full page's own; a form that fails (bad address, page left open) shows the short page again. A signed-in browser goes on as from `/login`. A waiting provider sign-in or a code to enter shows the full page, which explains those.
- **Brand** `StartTitle`, `StartNote`: the short page's heading and line (one line each, at most 200 bytes); Core's are "Create your account" and "A space of your own. No password needed."
- **Extensions**: the HTTP a handler gets also implements `extension.SignUp` (`RedirectToStart`): `RedirectToLogin` to `/login/start`, remembering the page asked for the same way.
- `/login/send` accepts one more field, `start` (only from the short page). No configuration, no database change. Rollback to 0.146.1 is safe (`/login/start` then answers "not found").
- Tests: `TestLoginStartPage`, `TestLoginStartPageBrand`.

## 0.146.1 - Drawings get their own font on sites with their own build (2026-12-20)

Tier: Core. On top of 0.146.0. See docs/released/release-0.146.1.md.

- **Excalidraw's fonts** (`frontend.go` `SetFrontend`): a site with its own Slate Viewer build (Collumii) now loads the `.woff2` files under `assets/excalidraw/` too. Slate Viewer's build copies them there itself, so the manifest never named them and they answered 404 since Slate Viewer 0.101.0 (drawings fell back to a plain font). Found by Collumii 0.96.138's check 4b on testserver.
- No configuration, no database change, no new route. Rollback to 0.146.0 is safe.
- Tests: `TestFrontendDrawingFonts`.

## 0.146.0 - A second check that a request stays in its own spaces (2026-12-19)

Tier: Core. On top of 0.145.2. Ships in Collumii 0.96.138. See docs/released/release-0.146.0.md.

- **Space clearance** (`clearance.go`): each request carries the spaces its door let it into; the repository's read and write entry points check it. `global.clearance`: `"log"` (default: journal line `SECURITY space-clearance breach`), `"enforce"` (also answer "not found"), `"off"`.
- Cross-space features that already checked now record it: form copies to another same-owner space, reviewers reading the original form, the account to-do list.
- **Fix:** folder-action offers on the account page now need current read access to the space (`actionOfferFor`, `siteSpaceLevelByID`); before, starting the job was enough.
- No database change, no new route. Rollback to 0.145.2 is safe without `global.clearance`.
- Tests: `TestClearanceListRules`, `TestClearanceEnforcedDoorsAgainstDatabase`, `TestNoRouteReachesAnotherCustomersSpaceAgainstDatabase` (every site resource and MCP tool against another customer's space), and `TestMain` failing the package on any breach.

## 0.145.2 - The home page with a query is a missing page (2026-12-18)

Ships in Collumii 0.96.137. See docs/released/release-0.145.2.md.

- **`/?rdt_cid=...` no longer lands on the public space** (`browser.go` `serveBrowser`): the home page takes no query, and `/` with one redirected to `/spaces/public/`, so every Reddit ad click since 15 Nov landed on the public space's dashboard. It is now the styled "This page isn't here" page (404, or the JSON error for a program), the same rule as every other page (0.125.1). Ads link to a page that takes their tags instead (Collumii /intro). Plain `/` is unchanged.
- No configuration, no database change, no new route. Rollback to 0.145.1 is safe.
- Tests: `TestAppHomeAgainstDatabase` (`/?rdt_cid=`, `/?anything`, `/?utm_source=`, browsing and not).

## 0.145.1 - A link property is one value (2026-12-18)

Ships in Collumii 0.96.135 (with Slate 0.42.1, Slate Viewer 0.101.1). See docs/released/release-0.145.1.md.

- **A link property is one value** (`dashboard_query.go` `frontMatterList`): Obsidian writes a link property quoted, `client: "[[Acme]]"`; `query` gave it as a list holding `[Acme]`, so bases showed "[Acme]" and couldn't follow the link. Now it is the one value `[[Acme]]`; `["[[a]]", "[[b]]"]` stays a list. Found while making samples for Collumii 0.96.134's checks.
- No configuration, no database change, no new route. Rollback to 0.145.0 is safe.
- Tests: `TestMarkdownRowValuesLinks`.

## 0.145.0 - Agents learn the drawing, canvas and base formats (2026-12-17)

Obsidian release L (Dave's roadmap phases 3 to 8, thread "Build Excalidraw, calendar, tasks, Gantt and reporting"). Tier: Core. **On top of 0.144.0**, in Company 0.96.134 with Slate Viewer 0.101.0 and Slate 0.42.0. Guide: [docs/released/release-0.145.0.md](docs/released/release-0.145.0.md).

- **New MCP account tool `file_formats`** (`file_formats.go`, guides in `internal/service/formats/*.md`, embedded): how to write the files Slate Viewer draws as more than text, so an agent can make and change them: Excalidraw drawings (`.excalidraw`, Obsidian's `.excalidraw.md`; simple "skeleton" elements are completed when the drawing opens), JSON Canvas boards, and bases (views, the calendar, tasks, timeline, gantt and chart view keys, links between notes, and task notes with TaskNotes' property names). `kind` picks one guide (drawing, canvas, base); without it, all. Read-only, OAuth connections only, 60 calls a minute per grant. `tools/list` for an account connection now has 23 tools; `api/tool-schema.json` lists it.
- No configuration, no database change, no new route. Rollback to 0.144.0 is safe.
- Tests: `TestFormatGuides`; the account tool list in `oauth_resource_test.go` (23 tools, `file_formats` answers).

## 0.144.0 - Rows for whole Obsidian bases and Kanban boards (2026-12-17)

Obsidian releases J and K (thread "Build Obsidian releases J and K"). Tier: Core (one person on their own instance sees and edits their own notes as bases and boards). **On top of 0.143.1**, in Company 0.96.133 with Slate Viewer 0.100.0 and Slate 0.41.0. Guide: [docs/released/release-0.144.0.md](docs/released/release-0.144.0.md).

- **`query` with `lists: true`** (`dashboard_query.go`): each row also carries `lists` (fields holding more or fewer than one value, all values), `size` (bytes) and the limit goes up to 2000 (still 500 without it). Slate 0.41.0 evaluates the whole base (filters, formulas, sorting, grouping, summaries) on these rows.
- **`times: true`** (with `lists` only): `modified` and `created` per row, from one `git log --first-parent` walk of the space's history (`file_times.go`, at most 3000 commits; older files get the oldest time seen). Used when a base names `file.mtime` or `file.ctime`.
- mtsync `query` passes the new row fields through. `docs/dashboards.md` lists the keys.
- Tests: base rows in `TestDashboardQuery` (lists, size, times, limit 2001 refused, times without lists refused).

## 0.143.1 - Same code as 0.143.0, test file formatted (2026-12-16)

No code change. `internal/service/export_note_test.go` wasn't gofmt-formatted, so CI stopped v0.143.0 at its gofmt step; this tag carries the formatted file. In Company 0.96.131 with Slate Viewer 0.99.0 and Slate 0.40.0. Guide: [docs/released/release-0.143.0.md](docs/released/release-0.143.0.md).

## 0.143.0 - Export notes as Word, PDF and HTML (2026-12-16)

Obsidian release I (thread "Continue small fixes and Obsidian release I"). Tier: Core (one person on their own instance wants their notes out as Word, PDF or a web page). **On top of 0.142.0**, in Company 0.96.131 with Slate Viewer 0.99.0 and Slate 0.40.0. Guide: [docs/released/release-0.143.0.md](docs/released/release-0.143.0.md).

- **`POST .../export-note`** (`export_note.go`): `{"path", "format": "docx" | "pdf" | "html", "markdown"?}` answers the note as a download, made by Pandoc on the server; PDF through Typst. Needs Read files (`exportNote` ability). Off unless `global.export` names the programs; then 404 `export_unavailable` (PDF alone is refused when `typst` is not set).
- **Safe by construction**: Pandoc first only parses (raw HTML, raw TeX, raw attributes and YAML metadata off, `--sandbox`); the server walks the document, drops anything raw and swaps each picture for a copy of a file of the same space (from Git or the bucket, never the disk or the web) or its words; only then does Pandoc write, in a fresh folder, and Typst draws with that folder as its root. Records and virtual notes are refused, Markdown is capped at 2 MB (413), 30 exports per client and 120 per space in 10 minutes, one at a time by default, each stopped after 60 s, Pandoc's heap capped at 512 MB.
- **`global.export`**: `enabled`, `pandoc`, `typst`, `maxRunning` (1-8), `timeoutSeconds` (5-300), `memoryMB` (64-4096), `tempDir`. An older binary refuses a configuration with this key: take it out before rolling back.
- **`deploy/pandoc/install.sh`**: installs Pandoc 3.14 and Typst 0.15.1 (pinned SHA-256, arm64 or amd64) to `/usr/local/bin`, `--check` to only check; prints the `global.export` block.
- Website boot: the `custom` theme (Slate Viewer 0.99.0's own theme) starts on its base colours, so pages don't flash.
- New `docs/export.md`. Tests: `TestExportPicturePath`, `TestStripFrontMatter`, `TestExportConfigCheck`, `TestSafeExportAST`, `TestExportNoteWithPandoc` (Word, HTML and PDF; needs pandoc and typst on PATH, skipped otherwise), `TestExportNoteUnavailable`.

## 0.142.0 - SQL can't fill the server (2026-12-13)

Thread "Check SQL and DuckDB query safety" (report: Company `notes/sql-duckdb-safety-2026-12-13.md`, findings D-01 to D-03). Tier: Core (any instance with spaces' databases or web-shared spaces has the same risk). **On top of 0.141.0**, in Company 0.96.130. Guide: [docs/released/release-0.142.0.md](docs/released/release-0.142.0.md).

- **One SQL change adds at most 64 MB** (D-01, `data_db.go`): the storage gates are asked about a write's text, so before 0.142.0 a 47-character `INSERT ... zeroblob(900000000)` added about 1.7 GB (database plus WAL). Each write now runs on one connection whose `max_page_count` is the database's pages plus 64 MB (never past 1 GB) and whose longest value is 32 MB (`SQLITE_LIMIT_LENGTH`, so `randomblob()` can't take the server's memory); both are put back afterwards. Past the cap: `storage_limit` (507), "split it into smaller changes". `journal_size_limit` (64 MB) trims the WAL after a checkpoint.
- **DuckDB's temp space is capped** (D-02, `data_sql.go`): `max_temp_directory_size` equals `memoryMB` in both runs, before `lock_configuration`. Before, a query needing no source (a big sort over `range()`) could spill up to 90% of the temp folder's free space, which is RAM where `/tmp` is tmpfs. It now stops with DuckDB's out-of-memory error.
- **SQL rate limit and slot wait**: 60 statements a minute per client (30 for web visitors) on `POST .../sql`, 60 per MCP connection on `execute_sql`; a query waits at most 10 s for a free turn (`sql_busy`).
- **Parameters refused in writes** (D-03, `data_sql_parse.go`): `?`, `:name`, `@name`, `$name`, `#name` are never bound, and SQLite reads `$name(...)` differently from Core's tokenizer, which could hide a second statement (blocked before only by the driver's unbound-parameter error). A write that leaves a temporary table, view or trigger is refused.
- `docs/data-sources.md`: the caps, the limits, and `tempDir` on disk where `/tmp` is tmpfs.
- Tests: `TestSQLWriteCaps`, `TestSQLReadTempCap` (needs `METATRASH_TEST_DUCKDB`).

## 0.141.0 - The graph (2026-12-13)

**The graph** (Obsidian release H): `GET .../graph` answers every note of a space as a dot and every link between notes as a line, for Slate Viewer's Graph View and local graph. It comes from the links index, so it works with the search index off. Notes come sorted by path, then the pictures and other files notes link to and the wiki links that find no note yet (id `?` plus the name in lower case), each with its tags and how many links touch it. `prefix=` keeps one folder, `hidden=true` takes hidden files too; folders' AGENTS.md are left out; at most 5,000 dots (the most linked), `truncated` when cut. A read like `links` and `tags`: apps need Read files. New `internal/service/graph.go`; shared fixture `internal/service/testdata/graph.json` (the desktop app's Rust twin must agree). In Company 0.96.130 with Slate Viewer 0.98.0 and Slate 0.39.0. Guide: [docs/released/release-0.141.0.md](docs/released/release-0.141.0.md).

## 0.140.0 - No tags from links to headings (2026-12-13)

A link to a heading, `[text](#anchor)`, or a reference definition, `[r]: #anchor`, no longer adds a tag to the Tags panel, `tag:` searches or the finder (`tagAt` in `internal/service/note_facts.go`). In Company 0.96.129 with Slate Viewer 0.97.1. Guide: [docs/released/release-0.140.0.md](docs/released/release-0.140.0.md).

## 0.139.1 - Same code as 0.139.0, after a docs commit (2026-12-13)

No code change. A docs commit (release guide 0.136.0 moved to `docs/released/`) landed on main after v0.139.0 was tagged, so Company 0.96.128 pins this tag instead of reusing v0.139.0. In Company 0.96.128 with Slate Viewer 0.97.0. Guide: [docs/released/release-0.139.1.md](docs/released/release-0.139.1.md).

## 0.139.0 - Settings kept with the account (2026-12-13)

Thread "Fix findings from the 0.96.126 test run". Tier: Core (the same tools on every computer you sign in from). With Slate Viewer 0.96.0, in Company 0.96.127. **On top of 0.138.1**. Guide: [docs/released/release-0.139.0.md](docs/released/release-0.139.0.md).

- **`GET/PUT /api/v1/site/settings`** (`account_settings.go`): small website settings kept with the signed-in account, any JSON up to 16 KiB under a name (at most 32 per account; `null` forgets one). Slate Viewer 0.96.0 keeps the tool layout there, so a new browser has it.
- **Database**: new table `metatrash_account_settings` (`deploy/account-settings.sql`, additive, schema stays v25; also in `deploy/account-schema.sql`) and its grants (`deploy/account-grants.sql`). Until both are applied the routes answer 404 `settings_unavailable` and the website keeps settings in the browser. Deleting an account deletes its settings.
- Tests: `TestAccountSettingsAgainstDatabase`.

## 0.138.1 - mtsync program test passes on Windows (2026-12-12)

Thread "Stay signed in as several accounts". Test-only fix; no change to the server or mtsync. **On top of 0.138.0**, which was tagged but failed Core CI on the Windows runner.

- `TestProgramsStayOnlineOnly` wrote `tools/setup.exe.`, a name Windows cannot create, so mtsync (correctly) reported it as un-syncable on that computer and the test failed. It now uses `tools/Setup.EXE`; trailing dots and spaces stay covered by `TestFileTypes`.

## 0.138.0 - When files last changed, for sorting by date (2026-12-12)

Thread "Build Obsidian release G". Tier: Core (sorting your own notes by date). With Slate 0.38.0 and Slate Viewer 0.94.0, in Company 0.96.126. **On top of 0.137.0**.

- **`GET .../times?folder=`** (`file_times.go`): the last-changed time (RFC 3339, from the space's history, newest 3000 commits) of each file and folder directly in a folder; `truncated` when older ones weren't looked at. Outsiders are checked like history. The website's Files list sorts by date with it.
- Tests: `TestFileTimesOverREST`.

## 0.137.0 - Stay signed in to several accounts in one browser (2026-12-12)

Thread "Stay signed in as several accounts" (Dave 2026-12-12). Tier: Core (sessions and sign-in; one person running their own instance with a work and a home account needs it too). With Slate Viewer 0.94.0, in Company 0.96.126. **On top of 0.136.0**.

- **Several accounts per browser** (`browser_accounts.go`): like Google, signing in to another account no longer signs the first one out. Up to 5 accounts per browser; each keeps its own ordinary session (own ten-minute confirm, own row on Security, own expiry, own organisation sign-in checks). The session cookie still holds the account the pages use; the new `__Host-metatrash-accounts` cookie (HttpOnly, Secure, SameSite=Strict) holds the others' tokens, most recently used first. Switching swaps a token between the two cookies and changes nothing on the server. Signing in to an account already signed in here replaces its older session; a sixth account signs out the one used longest ago. Listing accounts doesn't count as using them, so idle ones still expire.
- **Site API**: `GET /api/v1/site/session` adds `accounts` (the other accounts signed in here: `account`, `email`) and `maxAccounts`; if the account in use ended while others are still signed in, it takes the one used most recently. `POST /api/v1/site/accounts/switch` and `/accounts/signout` with `{"account": name}` switch to, or sign out of, one account (signing out of the one in use hands over to the one used just before). `POST /api/v1/site/logout` and the `/logout` form now sign out **every** account in the browser, so a shared computer is left signed out.
- **Another tab switched**: a write from a page of an account that is still signed in here, after another tab switched, answers `409 account_switched` ("You switched to ... in another tab. Reload this page ...") instead of "The page is out of date".
- **Add another account**: `GET /login/another` is the sign-in page while signed in, saying the account in use stays signed in. The code page for another address says the same instead of "signs it in ... instead".
- **Extensions**: `extension.BrowserSessions.StartSession(w, r, token)` (implemented by the HTTP a handler gets) starts a session the same way, for Microsoft and Google sign-in. When the request comes back from the identity provider's site it carries none of the browser's Strict cookies, so the session waits in `__Host-metatrash-adding` (Strict, 5 minutes) and the next request from this site adds it beside the accounts already signed in (before this, such a sign-in replaced the browser's session cookie and left the old session running until it expired).
- Tests: `TestBrowserAccounts`, `TestSignInFromAnotherSiteKeepsAccounts`; `TestCrossSiteLinkAndSwitchingAccounts` now expects the first account to stay signed in.
- No database, grant or config change.

## 0.136.0 - Security sweep leftovers: mail budgets, mtsync keeps programs online, pinned CI (2026-12-12)

Thread "Sweep source and infrastructure for security issues" (security sweep 2026-12-10, audit 2026-12-03 leftovers). Tier: Core (each protects one person running their own instance). With Slate 0.37.1 and Slate Viewer 0.93.1, in Company 0.96.125. **On top of 0.135.0**.

- **Mail budgets kept apart** (`signin_http.go`, `agent_runner.go`, `space_transfer_http.go`; SW-04): folder-action notices and space-transfer offers no longer spend the sign-in codes' 100 a day, so a busy folder action can't stop people signing in. Notices: one per action per day, at most 5 a day per account, 100 a day in all (`mail:action-notice:day`); transfer offers 100 a day (`mail:transfer:day`).
- **mtsync keeps programs online only** (`cmd/mtsync/programs.go`, `sync.go`; F-06): a program or shortcut put in a space by someone else (`.exe`, `.msi`, `.lnk`, `.url`, `.hta`, `.vbs`, `.jar`, `.iso`, `.dmg`, `.app`, `.command`, `.desktop` and the like) is never downloaded into the synced folder; mtsync logs "kept ... online only" once per version. Your own local ones still upload, a deletion in the space still removes the local copy, and a change in the space never replaces yours. Scripts and macro documents (`.bat`, `.cmd`, `.ps1`, `.js`, `.py`, `.sh`, `.docm`, `.xlsm`, ...) are downloaded, and on Windows marked as coming from the internet (Mark of the Web), so PowerShell, Windows and Office treat them as untrusted.
- **mtsync.json is signed** (`scripts/manifest-sign`, release workflow; F-03): the release signs `mtsync.json` with an Ed25519 key kept only in the `release` environment's secret `MTSYNC_MANIFEST_KEY` and publishes `mtsync.json.sig`; Slate Viewer 0.93.1 installs mtsync only from a signed manifest, so on macOS and Linux too a release someone else uploads is refused. The release fails if the secret is missing.
- **`extension.Write.Settings`** (`git.go`, `owned_spaces.go`, `billing_gates.go`): true when a change edits, moves or deletes a folder settings file (`.mt.json`, `.metatrash.json`); creating a new folder's settings doesn't count. Lets an extension refuse settings changes (locks, access, actions) to people who may otherwise change files; Company 0.96.125 refuses them for read-write guests.
- **CI**: every GitHub action pinned to a commit SHA (SW-10), same major versions.
- Tests: `TestNoticesNeverSpendCodeBudget`, `TestProgramsStayOnlineOnly`, `TestFileTypes`, `TestChangesSettings`.
- No database, grant or config change. See docs/released/release-0.136.0.md.

## 0.135.0 - Deleting an account asks extensions first; leftovers from the security audits (2026-12-11)

Thread "Fix the roadmap items for Sunday's release". Tier: Core (a hook any extension can use, and fixes that matter to one person running their own instance); Company 0.96.123 uses the hook to cancel a deleted account's Paddle subscription. With Slate Viewer 0.92.0. **On top of 0.134.0**; Company 0.96.123 is installed straight after 0.96.122.

- **`Hooks.AccountDeleting`** (`extension/extension.go`, new): asked while an account is being deleted, after Core's own checks (owned spaces) and before anything is recorded, with the account's row locked. An error refuses the deletion with that error; the account stays as it was. The delete's time limit is 40 seconds (was 10) so an extension can call a payment provider.
- **One sender per inbound email** (`email_parse.go`, `email_in.go`): a message with several `From:` headers, or one header naming several addresses, has no single sender. Every address it names is checked against a folder's block list, and a folder that takes email only from allowed senders refuses it (403 `sender_refused`), so an allowed address can't be slipped in beside another.
- **mtsync** reads a folder's status file again (up to four tries) when it is caught halfway through being written, instead of reporting a broken folder.
- Tests: `TestDeleteAccountAgainstDatabase` (the hook refuses, nothing is recorded; then it allows), `TestEmailSeveralSenders`.
- No database, grant or config change. See docs/released/release-0.135.0.md.

## 0.134.0 - Converted pages know their original, deleted files come back, owners wipe history (2026-12-11)

Obsidian parity release E, the Core part, with Slate Viewer 0.91.0. Tier: Core (each is something one person running their own instance needs; organisation admins get the owner's wipe through acting-for-owner, no Company code). **On top of 0.133.0 (rename release 2)**; both in Company 0.96.122.

- **Converted pages say where they came from** (`converted_pages.go`, `docling_pair.go`): a page paired with an upload starts with front matter `original:` (relative to the page, `.mt.assets/report.pdf`), `converter:`, `converted:` (date) and `hash:` (sha256 of the text after the front matter), instead of the line `> [Open original PDF](...)`. Pages with that line are still read. When the page takes the upload's place, links to the upload in the space's notes now go to the page (one commit, "Links to X now go to Y").
- **`reconvert`** (POST, new): `{path, ifInState, replace}` writes a converted page again from its original's newest conversion (POST `convert?path=<original>` first for a fresh one), keeping its own front matter and adding missing figures. A page edited since it was converted (or converted before 0.134.0) is refused with 409 `page_edited` unless `replace`; History keeps the old text. A write ability; refused in GitHub folders.
- **Deleted files** (GET `deleted?folder=`, new): the files deleted from the space (or a folder) that aren't back, newest first, with who and when (at most 200). Like History, it is the members' only: a visitor of a space shared on the web gets 403 `history_hidden` unless the space opens its History (as does `usage`). **`restore`** (POST, new) `{path, revision, ifInState}` puts one back as it was just before that delete; a virtual file comes back with the same content (the sweep keeps what history names).
- **Usage split** (GET `usage`, new): `{current, history, databases, total}`: the files as they are now, their older versions and deleted files, and the databases.
- **Owners wipe history** (GET/POST `wipe-history`, website only, new): the space's owner, or someone acting for the owner, wipes the history before a date (`{before, confirm: true}`), as `metatrash spaces wipe-history -before` does. It runs in the background; GET says how it went. The old repository stays in `<data>/history-backups/` (named `<space>-owner-<time>.git`) for 7 days, then the service removes it; the console's backups stay as before. The space is measured again straight after, so Settings shows it smaller.
- `testdata/converted-pages.json` (new): one fixture that Metatrash and Slate Viewer both run. Tests: `TestConvertedPageFrontMatter`, `TestConvertedPagesFixture`, pairing and reconvert in `docling_pair_test.go`, `TestSpaceHistoryOnTheWebsite` (deleted list, restore, usage, the owner's wipe and its backup pruning). Tool schema: `restMappings` for the five routes.
- No database, grant or config change. See docs/released/release-0.134.0.md.

## 0.133.0 - Folder settings are .mt.json, new pictures and attachments go to .mt.assets/ (2026-12-11)

Release 2 of the rename (Dave, 2026-11-16; thread "Rename to hidden .mt system files"). **Needs Core 0.124.0 (Company 0.96.112) released and running first**: it reads both names, so rolling back from this release to it keeps every setting. Tier: Core. With Slate Viewer 0.90.0, in Company 0.96.122 (installed right after 0.96.121).

- **Renamed when a space opens** (`git.go` `provision`, `folder_config_rename.go`): every folder's `.metatrash.json` becomes `.mt.json` in one commit per space ("rename every folder's .metatrash.json to .mt.json"), as moves, so each file keeps its ID and its history follows. Where a folder already had both, `.mt.json` stays and the old file goes (history keeps it). Afterwards there is nothing left to rename, so later starts commit nothing. A space that can't take the commit (storage limit) logs `settings files not renamed` and keeps working on the old name.
- **New folders get `.mt.json`** (`folderConfigName`). Either name still reaches a folder's one file, for clients that send the old name (older mtsync, agents with old instructions).
- **New files go to `.mt.assets/`** (`assetsFolderName`): converted originals and their figures (pairing, `docling_pair.go`, `docling_converter.go`; the page links `> [Open original PDF](.mt.assets/...)`), email attachments and the original message (`.mt.assets/<id>/`), form photos. Existing `assets/` folders stay where they are and keep working (notes link into them); an upload in either is never converted by itself.
- **mtsync** gives a new local folder `.mt.json`. Tool schema 0.24.0: descriptions say `.mt.json`; `clients.mtsync.minVersion` 0.124.0 (the first that knows both names). The root AGENTS.md template and docs say `.mt.json` and `.mt.assets/`.
- Tests: `TestRenamedFolderConfigs` (a space with old names, one folder with both, is renamed on opening, IDs kept, the stale copy dropped, once only, both names then reach the file and its lock), and the existing tests now expect the new names.
- No database, grant or config change. See docs/released/release-0.133.0.md.

## 0.132.0 - Typed properties for a folder's notes (2026-12-11)

Obsidian parity release F, the Core part, with Slate 0.36.0 (property panel, editable grids) and Slate Viewer 0.89.0 (lenses). Tier: Core (seeing and editing your own notes' properties is a personal need). In Company 0.96.121.

- **Templates declare property types**: a template's front matter may hold a `properties:` block, one line per property, `name: type [options] [read-only]`; types `text`, `number`, `date`, `time`, `tick`, `list`, `choice` (`choice open|waiting|done`), with `checkbox`/`boolean`, `tags`/`multitext` and `select` as other names. `properties` joins `newName` as a template-only key: a file made from the template (from-template, today) doesn't get it.
- **`properties`** (GET `.../properties?folder=`, new; `properties.go`): `{folder, templates, declared, used, truncated}`. `declared` comes from the folder's default template, then its other templates (the first declaration of a name wins); `used` lists the front matter names the space's notes use (up to 5000 notes, at most 300 names, most used first) with a type guessed from their values, as dashboard queries guess them. A read ability; open to apps and the site API.
- **`mtsync properties FOLDER`** (new, `-json`): the same answer for a synced folder, with paths relative to it; the desktop Slate Viewer asks it for a dashboard's lens. `cmd/mtsync/properties_test.go`.
- `testdata/properties.json` (new): one fixture that Metatrash, Slate and Slate Viewer all run. `properties_test.go`: the fixture, and the route over REST (declared and used, a bad folder refused, the block stripped from a new file).
- Claude ran gofmt, vet and `go test ./...` with the database tests against MariaDB. See docs/released/release-0.132.0.md.

## 0.131.1 - A sign-in test that still expected one-day sessions (2026-12-11)

0.131.0 was tagged but its CI stopped at `TestSessionsSurviveRestart` (a database test, run only in CI): its "expired" session was two days old, which 0.131.0's seven-day sessions don't count as expired. The test now makes it older than a session's lifetime. No program code changed; otherwise the same as 0.131.0. Claude ran gofmt, vet and `go test ./...` with the database tests against MariaDB. See docs/released/release-0.131.1.md.

## 0.131.0 - Import an Obsidian vault from a zip, and check a vault folder (2026-12-11)

Obsidian parity release D, the Core part (build plan "Obsidian parity: build plan"), with Slate Viewer 0.88.0 (Import from Obsidian, Check Folder as Obsidian Vault). Tier: Core (bringing your own notes into your own instance is a personal need). In Company 0.96.120; 0.128.0 stays for rename release 2.

- **`import`** (POST `.../import?folder=`, new; `obsidian_import.go`): a vault as a zip body (at most 100 MB; Slate Viewer splits bigger ones into several zips of whole files). Files keep their places under `folder`; `.obsidian/`, `.trash/`, other hidden names and zip litter are left out; nothing already there is replaced (capitals ignored), so a zip sent again adds only what is missing. Text becomes ordinary files, everything else virtual files, never converted. Locks, file-name rules and the space's limits apply; GitHub folders are refused; at most 1 GB unpacked per zip. One commit. Answers `{imported, notes, attachments, skipped: [{path, why, reason}], oldState, newState}`, 201 when it added files.
- **`vault-report`** (GET `.../vault-report?folder=`, new; `vault_report.go`): counts, Obsidian's own folders found, links that reach no file (wiki links and embeds through the links index's resolver; Markdown links), and files using canvas, base, Excalidraw, Kanban, Dataview, Tasks or query blocks, Templater or Obsidian's `{{date}}`/`{{time}}`/`{{title}}`.
- Shared fixture `internal/service/testdata/obsidian-vault.json` (Go, Slate Viewer TypeScript and Rust). Tool schema restMappings `importVault`, `vaultReport`.
- **The service comes back after any reboot** (`data_lock.go`, new; small bugs, Dave 2026-12-11): the data directory lock (`.service-lock`) now records the boot it was taken in, and a start takes over a lock its owner left behind (an earlier boot, or no running process of this program has its pid) instead of refusing with "data directory locked" until someone removes it by hand (ip-172-31-16-53 looped 76 times after a hard reboot). A lock held by a running metatrash process is still refused. `metatrash check` says when a lock was left behind. `deploy/metatrash.service` starts after the network is up and after MariaDB.
- **Sign-ins last while they are used** (`sessions.go`, `accounts.go`; small bugs, Dave 2026-12-11): a website sign-in now ends 7 days after its last use, at most 30 days after signing in, instead of 24 hours after signing in whatever happened. Sessions were already kept across restarts (`metatrash_sessions`); the 24 hours is why people signed in the day before an update found themselves signed out after it. The cookie lasts 30 days; steps that need a recent sign-in still ask after 10 minutes.
- Tests: `TestVaultSkipFixture`, `TestVaultReportFixture`, `TestVaultEntryName`, `TestImportVaultOverREST`, `TestDataLockTakeover`, `TestSessionSlides`; `go test ./...` passes (database tests run in CI). No database, grant or config change. See docs/released/release-0.131.0.md.

## 0.130.1 - Newer golang.org/x/net and x/text (govulncheck) (2026-12-10)

0.130.0 was tagged but its release stopped at the new govulncheck job: Core calls two known vulnerabilities. GO-2026-6860 (quadratic time coalescing text nodes in `golang.org/x/net/html`, reached from `htmlToMarkdown`) is fixed in x/net v0.62.0, and GO-2026-5970 (an infinite loop on invalid input in `golang.org/x/text`, reached from `legacySlug`'s `norm.Form.String`) in x/text v0.39.0. go.mod now has x/net v0.62.0 and x/text v0.43.0 (which that x/net needs; x/text is a direct dependency now), x/sync v0.24.0 and x/sys v0.49.0, and its language version is 1.26.0 (x/net v0.62.0 asks for it; the toolchain stays go1.27.5). Otherwise the same as 0.130.0. Claude built, vetted and ran `go test ./...` with Go 1.27.5. See docs/released/release-0.130.1.md.

## 0.130.0 - Daily notes and template dates: `{{@today:FMT}}`, a Today note with to-dos carried over (2026-12-10)

Obsidian parity release C, the Core part (build plan "Obsidian parity: build plan"), with Slate 0.35.0 (slash commands, folding, word count) and Slate Viewer 0.87.0 (command palette, own hotkeys, Today's note, templates at the cursor, Replace). Tier: Core (anyone running their own instance wants a daily note and dated templates). Putting Today's note in a person's Private space on a hosted site needs no Company code: that is Core's solo space, which the Viewer prefers. In Company 0.96.119; 0.128.0 stays for rename release 2.

- **Dates in templates take a format** (`template_dates.go`, new): `{{@today:dddd D MMMM YYYY}}`, `{{@now:HH:mm}}` with Moment's tokens (YYYY YY GGGG Q MMMM MMM MM M DDDD DDD DD D Do dddd ddd dd d WW W HH H hh h mm m A a, `[literal text]`), English names. Plain `{{@today}}` and `{{@now}}` are as before. Applies everywhere templates are filled (new files, `newName:`).
- **`today`** (POST, new; site, REST, apps that write files): `{ "folder": "Daily/", "today"?: "YYYY-MM-DD", "now"?: "HH:mm" }` (the caller's own day and time; the server's otherwise) opens or makes `folder/YYYY-MM-DD.md`. A new note starts from the folder's default template (a form template is refused) or the built-in text (a dated heading, `## To do`, `## Notes`); the unfinished to-dos of the newest earlier daily note in that folder (outside code, with the sub-items under them; orphaned sub-items dedented) go into `{{@todos}}`, or a `## Carried over` section when the template has none, skipping ones already there. The earlier note is not changed. Answers `{ space, path, created, carried, from, newState }`, 201 when made, 200 when it was there. Written create-only on the state it read, so two clicks make one note.
- Shared fixtures `internal/service/testdata/template-dates.json` and `daily.json`, run by Go and by Slate Viewer's TypeScript twin (`src/lib/daily.ts`, `templates.ts`).
- **Builds use Go 1.27.5** (go.mod `toolchain` line; Go 1.25 is out of support); CI checks the toolchain and runs govulncheck, which gates releases (security sweep 2026-12-10, SW-01; Dave: "next release latest GO version, and tests"). README and mtsync README say Go 1.27.5 or later.
- Tests: `TestTemplateDatesFixture`, `TestDailyFixture`, `TestTodayOverREST`; `go test ./...` passes (database tests run in CI). No database, grant or config change. See docs/released/release-0.130.0.md.

## 0.129.0 - Links and finding: a links index on disk, one file finder, backlinks, tags, search operators (2026-12-09)

Obsidian parity release B, the Core part (Company docs/collumii-vs-obsidian.md; build plan "Obsidian parity: build plan"), with Slate 0.34.0 (`[[` suggestions) and Slate Viewer 0.86.0 (finder, Links and Tags panels, hover previews). Tier: Core (anyone running their own instance needs to find notes, see what links where and keep links whole when notes move). In Company 0.96.118; 0.128.0 stays for rename release 2.

- **Links index on disk** (`note_facts.go`, `links_store.go`, new): each space's Markdown links, `[[wiki links]]` (`![[embeds]]` too), `#tags` (body and `tags:`) and `aliases:` kept by Git blob in `<data>/links/<c-name|o-id>.json.gz`, read once, written in the background (atomically, pruned to the blobs the space still has), at most 50,000 contents in memory per space. Independent of the search index (works with it off). Replaces the in-memory link cache. A deleted space's file goes with it; `Close` waits for writes in flight.
- **Wiki links resolve the way Slate Viewer's `wiki.ts` does** (`wikiResolver`): exact path suffix, then case-insensitive and the legacy slug, then `aliases:`; the nearest folder wins, then the shortest path. One fixture, `internal/service/testdata/wikilinks.json`, is run by Go, Slate Viewer's TypeScript and its Rust twin.
- **`links`** (GET, existing) now counts wiki links too, and adds each linking file's `lines` (up to 3), `outgoing` (every link out: path, or name with `missing`, `embed`) and, with `unlinked=true`, `unlinked` (files that name the note or an alias as a whole word outside links and tags, found through `search`, up to 50; `links` counts lines). Answers stay compatible (fields added).
- **`find`** (GET, new; site, REST, apps with read): the file finder behind Go to File and `[[`. `query`, `path` (the file it was typed in: nearer files first), `limit` (default 20, at most 50), `hidden`. Answers `names` (fuzzy name matches, kind `name`, then `alias` rows with the alias) and `text` (up to 10 files whose text holds the query, with the first line, through `search`, so the search index speeds it up when on).
- **`tags`** (GET, new): every tag in the space with how many notes carry it; `hidden` takes hidden files in.
- **Search operators** in ranked search (`search_rank.go`): `path:`, `file:`, `tag:` (child tags included) and `"phrases"` (quoted values allowed); operators alone list the files that pass.
- **Moving or renaming a note rewrites `[[wiki links]]` to it** (small bug 41; `wikiLinkEdits`, `moveResolvers`): a link that found the old note still finds it, written as the shortest name that resolves from the linking note, keeping `#heading`, `|label` and `!`; a link written as a path stays a path. Markdown links as before.
- `golang.org/x/text` is now a direct dependency (accent folding for the legacy slug; already in go.sum).
- Test fix (36c4ebd): `TestLoginBotChecksHTTP` no longer fails when a clock minute ends mid-test (the one-a-minute limit's window is clock-aligned).
- Tests: `TestWikiLinkFixture`, `TestParseNoteFacts`, `TestMoveUpdatesWikiLinks`, `TestLinksBacklinksOutgoingUnlinked`, `TestFindAndTags`, `TestLinksStoreOnDisk`; `go test ./...` passes (database tests run in CI). No database, grant or config change; the `links` folder is made in the data folder on first write. See docs/released/release-0.129.0.md.

## 0.127.0 - Videos play on the website: YouTube, Vimeo and a space's own clips; maths (2026-12-09)

Obsidian parity release A, the Core part (Company docs/collumii-vs-obsidian.md; build plan "Obsidian parity: build plan"), with Slate 0.33.0 (Obsidian Markdown). Dave, 2026-12-09: change the page's security policy in the same release, so a space's own clips and attachments play, and YouTube and Vimeo players too ("Yes, players only, in release A"). Tier: Core (anyone running their own instance needs a document's videos and formulas to show). In Company 0.96.117; 0.126.0 stays unused (rename release 2 takes a later number).

- **App page CSP** (`app_http.go appCSP`): `media-src 'self' blob:` (sound and video from the site itself and blob: copies the page made; other sites' media stay refused) and `frame-src https://www.youtube-nocookie.com/embed/ https://player.vimeo.com/video/` (`appVideoFrames`: the two players Slate embeds, by path). Slate 0.33.0 talks to them by postMessage, so neither site's script runs in the page. Every other frame (Loom, generic embeds, any site) still falls to `default-src 'none'`. TestAppCSP holds both values exactly and checks each frame source is one player's https path.
- **Clips at path?raw** (`media.go`, new; `serveRawFile`, was `serveRawImage`; `serveVirtual`): sound and video files (mp4, m4v, mov, webm, ogv, mkv, mp3, m4a, aac, wav, ogg, oga, opus, flac, 3gp) are sent as themselves, inline, typed by their name (never by what an uploader said) and sandboxed (CSP `sandbox`, nosniff) as pictures are, with byte ranges (`http.ServeContent`: Range, If-Range, HEAD, 416), an ETag (Git blob or SHA-256) and `Cache-Control: private, no-cache, no-transform`; one answer may run 30 minutes. Before, ?raw answered a Git-kept clip 404 and sent a virtual one as an attachment without ranges (Safari plays nothing without ranges, and seeking needs them everywhere). Other files still answer 404 to ?raw.
- **Virtual clips in ranges** (`s3.go openRange`, optional `objectRangeOpener`): a range is a signed ranged GET to the bucket (only a 206 of the asked length is taken), so seeking in a 100 MB video doesn't send the whole file through the server; a closed range (Safari's first request is `bytes=0-1`) asks the bucket for just that (`closedRange`), unless If-Range names another version. A store without ranges skips to the place.
- **Maths** (`browser.go`, `frontend.go`): `/assets/maths/maths.js` and `/assets/maths/maths.css` (KaTeX 0.16.47, its fonts inside the CSS as data: URLs, which the page's `font-src 'self' data:` allows), which Slate 0.33.0 loads the first time a document has a formula: the frontend bundle's `slate/maths/` when it has them, else the embedded `web/maths/` (from Slate 0.33.0). ETag and 304 like slate.js. `scripts/build-frontends.ps1` copies `maths/` to `internal/service/web/` and to Slate Viewer's `public/slate/`.
- Tests: `TestAppCSP`, `TestRawClips`, `TestBucketMediaWithoutRanges`, `TestClosedRange`, `TestS3OpenRange`, `TestSlateAndMermaidAssets`, `TestFrontendEditorIsolation`. No database, grant or config change. See docs/released/release-0.127.0.md.

## 0.125.3 - Live editing presence; guided tours past the missing page (2026-12-09)

Dave's checks of Company 0.96.115 on testserver, and the automated browser run for Slate Viewer 0.82.0. Tier: Core. For Company 0.96.116, with Slate Viewer 0.83.0. See docs/released/release-0.125.3.md.

- **An editor that left stays gone** (`live_documents.go`, `left`): a long poll the browser gave up on still waited on the server and, woken by the leave, put the editor back for a minute: a second cursor of the same person. Its requests now get `410 left`.
- **Others see a newcomer at once**: joining wakes the others' long polls (it took up to 25 seconds).
- **Guided tours and the missing page** (`web/tour-return.js`, from the thread "Plan the Collumii interactive demo"): a tour's own page (one that exists only in the visitor's tab) reloaded, or reached with Back, gets the missing page for a moment and then the space's home page, where the tour reopens its step.
- Test: `TestLiveLeftEditorStaysGone`; `missing_page_test.go` checks the script tag. No database or config change.

## 0.125.2 - gofmt for 0.125.1 (2026-12-09)

0.125.1's CI stopped at gofmt: the `HomeURL` field added to `oauthPage` in `internal/service/oauth_server.go` was not aligned with its neighbours. Formatting only; no behaviour change. For Company 0.96.114, in place of 0.125.1. See docs/released/release-0.125.2.md.

## 0.125.1 - A proper "page not found" page instead of the JSON 404 (2026-12-08)

Dave, 2026-12-08 (thread "Fix missing-file JSON page trapping users"): a missing file showed bare JSON with no way on, and the site's home page kept sending him back to it. Tier: Core. For Company 0.96.114, with Slate Viewer 0.77.1.

- **404 page** (`owned_space_http.go leaveMissingPage`, `web/oauth.html` mode `missing`): a browser opening a missing file, folder or space gets "This page isn't here" with Go to the space's home page (when it exists), Your spaces and Home, status 404, instead of 0.108.1's redirect. Programs still get the JSON 404.
- **Public space** (`browser.go`): its missing files and folders get the same page; they used to answer JSON, which is what trapped Dave (the nightly reset and the test cases remove its pages).
- Unknown query, malformed space name or unloaded repository: the page too, for browsers.
- Test: `TestMissingPageShowsPage` (was TestMissingPageRedirects). No database or config change. See docs/released/release-0.125.1.md.

## 0.125.0 - Install the site as an app (2026-12-07)

Dave, 2026-12-07 (thread "Fix back button and make Collumii installable"): make the site installable (a PWA) now, with the browser Back/Forward fix in Slate Viewer 0.75.0; a store app comes later. Tier: Core (anyone running their own instance gets an installable site). In Company 0.96.112, after 0.123.0 (live editing) and 0.124.0 (rename release 1).

- **Web app manifest** (`app_install.go`, new): `/manifest.webmanifest` names the site (the brand's name and description), opens at the home page full screen (`display: standalone`), scope the whole site, with 192 and 512 px icons and a maskable one when the brand has it. Every app page links it, with `theme-color` and the home-screen title (`app_http.go`); the app page's CSP adds `manifest-src 'self'` (TestAppCSP).
- **Service worker** (`web/sw.js`, served at `/sw.js`, `Cache-Control: no-cache`; registered by `web/app-start.js`): stores nothing; it only answers a page that can't be opened offline with a short "You're offline" page. API calls, files and assets go to the network untouched.
- **Brand** (`extension.Brand`): `AppIcon192`, `AppIcon512`, `MaskableIcon` (PNG, at most 256 KiB), `ThemeColor`, `BackgroundColor` (#rrggbb); empty keeps Core's (Slate Viewer's icon, white).
- Tests: `TestInstallableApp`, `TestAppCSP`, `TestValidBrand`. No database or config change. See docs/released/release-0.125.0.md.

## 0.124.0 - Folder settings read as .mt.json too, .mt.assets/ counts as assets (2026-12-07)

Dave, 2026-11-16 (thread "Tidy folder properties and hidden files"), built 2026-12-07 (thread "Rename to hidden .mt system files"): `.metatrash.json` becomes `.mt.json` and `assets/` becomes the hidden `.mt.assets/`, over two releases so a rollback never loses a folder's settings. This is release 1, in the same Company release as live editing (0.123.0): it reads the new names and still writes the old ones. Tier: Core. With Slate Viewer 0.76.0.

- **Either settings name** (`folder_config.go`): a folder's settings file is `.mt.json` or `.metatrash.json`; where a folder has both, `.mt.json` is read. Every check that knew `.metatrash.json` (locks, delete locks, actions, schedules, services, GitHub folders, publishing, templates, the web sharing settings, the home page) knows both. Both are kept and can't be moved or deleted.
- **One file per folder**: read, write, edit and append of either name reach the file the folder has (`configAlias`, in `dispatchRepository`, `mutate`, `edit`, `appendText` and module reads), so a client still sending `.metatrash.json` after the rename, or one sending `.mt.json` before it, never makes a second file. A folder without one still gets `.metatrash.json`.
- **`.mt.assets/`** (`docling.go`, `docling_pair.go`): counts as an assets folder, as `assets/` does: an upload there is never paired or converted by itself. New pictures, attachments and originals still go to `assets/` in this release.
- **GitHub folders**: a repository's `.mt.json` is skipped on pull, like `.metatrash.json`, and neither is pushed.
- **mtsync**: knows both names as folder files (never deleted locally, restored when deleted) and doesn't start a folder that has either.
- `renameFolderConfigs` (`folder_config_rename.go`, new) renames every folder's file to `.mt.json` in one commit; nothing calls it in this release (rename release 2, a later Core release, does at startup). Tests: `TestFolderConfigNames`, `TestRenamedFolderConfigs` (a renamed space keeps its locks under either name).
- No database, grant or config change. See docs/released/release-0.124.0.md.

## 0.123.0 - Live editing on the website; agents see live text (2026-12-07)

Steps 3 to 5 of the Collumii autosave and live editing design (Company docs/collumii-autosave-live-editing.md), Dave 2026-12-07: build the rest to clear the decks. Tier: Core. With Slate 0.32.0 and the Slate Viewer release that turns live mode on.

- **Live documents** (`live_documents.go`, `live_text.go`, new): people with autosave on edit one shared copy of a file and see each other's changes and cursors as they type. The service orders the changes (CodeMirror's collab protocol: changes on an old version are refused, the editor catches up and resends), stores each in the account database before it answers, keeps the text every 100 changes, and commits on the autosave timer as the first person who changed it, with the others in `Co-authored-by:` trailers (history: `with`). Ctrl+S commits at once.
- **Changes from outside** (agents, mtsync, a draft saved over it) are merged into the live text and sent to the editors; a clash holds the commits until someone keeps the live text or takes the file's. A move or delete ends the document.
- **Agents see live text**: an agent's read, and any change to a file with uncommitted live changes, commits them first (`liveFlush`); a GitHub push and a folder delete commit the space's.
- **Site API**: `GET/POST/DELETE /api/v1/site/spaces/{space}/live?path=P` (join, changes after a version with a 25-second wait, send changes and cursor, commit, resolve, leave).
- **Limits**: 20 editors a file, 2,000 documents a server, 1 MB a request, 2,000 recent changes in memory (an editor further behind opens the file again); an hourly log line with counts.
- **Database**: `deploy/account-live-documents.sql` (two new tables, additive, schema stays v25; also in `deploy/account-schema.sql`) and `deploy/account-grants.sql`. Until both are applied the routes answer 404 `live_unavailable` and the website autosaves as before.
- Tests: `TestLiveChanges`, `TestLiveDocumentsAgainstDatabase`. Full suite passes against MariaDB 10.11. See docs/released/release-0.123.0.md.

## 0.122.0 - App permissions: what each connected app may do in each space (2026-12-07)

Dave, 2026-12-07 (thread "Adversary data-exfiltration sweep"): connected apps need finer permissions, including a privileged one to change settings and a highest one to change app permissions. Dave chose what the settings switch covers: locks, sharing on the web, what visitors see, time zone; members stay people-only. Tier: Core. With Slate Viewer 0.71.0, after Company 0.96.111.

- **Nine switches per app per space** (`app_abilities.go`, new; docs/app-permissions.md): readFiles, writeFiles, deleteFiles, readTables, changeRows, manageTables, folderSettings, spaceSettings, appPermissions. Stored in `metatrash_oauth_grant_spaces.abilities`; NULL keeps the defaults, so every app keeps what it had. Checked at every MCP tool, REST call, module tool and upload, for SQL by statement (rows vs tables) and for settings by key (`locks.go`).
- **spaceSettings**: the app may change `locked`, `deleteLock` and `public` (never an `everyone` lock), and with the owner's app sharing and time zone through the new `space_settings` tool.
- **appPermissions**: the new `app_permissions` tool lists the person's apps on a space and sets another app's ordinary switches; never its own, never the privileged ones.
- **Settings → Services** (`site_services.go`, `account_apps.go`): each app's spaces carry `id`, `permissions` and `allowed`; `POST .../services/apps/{id}/permissions {space, permissions}` sets them. Turning on needs a sign-in within 10 minutes; privileged switches email the person.
- **Database**: `deploy/account-app-permissions.sql` (additive column) and `deploy/account-grants.sql` (UPDATE (permission, abilities)). Without them the switches stay at their defaults.
- **Security headers on every answer** (`http.go`, ZAP scan 2026-12-07): `X-Frame-Options: SAMEORIGIN` (pages that say DENY or `frame-ancestors 'none'` keep that) and `Strict-Transport-Security: max-age=31536000`.
- Tests: `TestAbilityBasics`, `TestAppPermissionsAgainstDatabase`. See docs/released/release-0.122.0.md.

## 0.121.0 - Security sweep: SQL in safe mode, what a space shared on the web shows (2026-12-07)

Dave, 2026-12-07, after the outside-adversary sweep (thread "Adversary data-exfiltration sweep", report in the Company repo's notes/security-sweep-2026-12-06.md): fix S-01, and make going public say and decide exactly what is shared. Tier: Core. With Slate Viewer 0.70.0, for Company 0.96.111.

- **SQL runs in DuckDB's safe mode** (`data_sql.go`, S-01): the sources go into a database file by a run with no query text in it, then the query runs on that file alone with `-safe -readonly`: no file or shell access and none of the program's dot-commands. Query, search or filter text with a line starting with `.` is refused before anything runs.
- **What visitors see** (`public_access.go`, new; S-02, S-03): someone reading a space only because it is shared on the web, and everyone in a spaces.json public space, sees tables and History only as the space root's `.metatrash.json` `"public"` allows: `{"history": true, "tables": {"visits": "read", "sales.orders": "write"}}`. Tables are hidden by default (they don't show in `databases`, data sources or SQL); `write` lets signed-in visitors change rows where they may change files (the public space) and nothing more. History hidden: 403 `history_hidden` on history and `revision=`, and the file list says `"history": false`. Only a person who is a member changes `public` (`locks.go`), on the root only.
- **Share on the web summary** (`GET`/`POST .../publishing`, the website, the owner): counts files, uploaded files and saved versions, lists tables with rows and level, and writes `public`.
- **Activity** (`activity.go`, S-04): visitors of a web space don't see who is reading or the agents' jobs, and aren't shown as reading.
- Tests: `TestExecuteSQLDotLines`, `TestPublicConfig`, `TestPublicTablesForOutsiders`, `TestPublicAccessAgainstDatabase`. No database, grant or config change. See docs/released/release-0.121.0.md.

## 0.120.1 - History of a file no commit names answers empty, not 404 (2026-12-06)

Dave, 2026-12-06, after the public space's history was wiped with 0.120.0 (Company 0.96.109): History showed "File or revision not found". Tier: Core. With Slate Viewer 0.68.2, in Company 0.96.110.

- **History of a file no commit names** (`service.go` history, `hasFileID`): a file's history is found from the commits that name its ID, and a reset's or a wipe's one commit names none, so every file not changed since answered 404 "File or revision not found", which the website showed as an error (in the public space since the nightly resets of 0.118.0). A file that is in the space now answers an empty history; an ID not in the space is still 404.
- Tests: `TestSpaceReset` asks the history of a file after the wipe (empty) and of an unknown ID (404); it failed before the fix.

## 0.120.0 - Wipe a space's history; the public demo keeps its source's history (2026-12-06)

Dave, 2026-12-06: the public space's nightly copy of dave-zap/grandiose-bridges should keep history, so visitors can compare versions of files (mock histories to be added later), and the working history in grandiose-bridges must go first. He asked for a generic console command: any space, a date, a selection of files. Tier: Core (one person running their own instance may want to tidy or drop a space's history the same way; no billing, organisation or sign-in provider involved).

- **Resets can keep the source's history** (`space_reset.go` `SpaceReset.History`, `onSourceHistory`): `"history": true` in a spaces.json `reset` copies the source's commits and puts the reset's commit on top. Default unchanged: one commit.
- **`metatrash spaces wipe-history <space> [-before TIME] [-timezone ZONE] [-files PATTERN]`** (`wipe_history.go`, new; `console`): for an owned space (owner/slug) or a spaces.json space, the running service rewrites the history and keeps the files, IDs and text as they are now. No options: one commit. `-before`: earlier commits squashed into one, later ones kept with their authors, times and messages. `-files` (comma-separated folders, path globs or name globs): only those files' earlier versions go (they hold their version at the cut), and commits left with nothing else are dropped. The old repository is kept in `<data>/history-backups/`. Asked through `<data>/resets/*.wipe`; logged as `wipe history: ...`.
- Tests: `TestWipeHistory`, `TestSpaceReset` (history reset, wipe of the source), `TestSpacesWipeHistoryAsks`. Guide: docs/space-reset.md. No database or grant change; spaces.json `reset` gains an optional `history` (add it only after the new binary is installed). See docs/released/release-0.120.0.md.

## 0.119.2 - Small bugs: moves answer the file as it is, agents told where uploads work, links ready sooner, mtsync keeps saves made during a pass (2026-12-06)

Dave's next small-bugs batch (thread "Zap the next small bugs batch"), with Slate Viewer 0.68.1 and Slate 0.31.1. Tier: Core (each is something one person running their own instance needs). Built on 0.119.1, which is not released on its own.

- **A move with `updateLinks` answers the moved file as it is now** (`service.go` mutate): when the move also rewrote the moved file's own links, the answer's `file.blob` and `file.bytes` were still the ones from before the move, so an agent holding that blob was refused as stale on its next edit. Found in an agent check, 2026-12-05.
- **`upload` tells agents where a ticket works** (`mcp_upload.go`, `api/tool-schema.json`): the PUT has to come from a computer that has the file and can reach the site, which a cloud sandbox often can't; the note says so and suggests the person's own computer. The inline ceiling it offers is now a practical few hundred KB (at most 300 KB) instead of three quarters of the request limit ("about 98304 KB"), since an agent writes every base64 character into its own call.
- **Links are ready when a space opens** (`links.go` `warmLinks`): listing a space now reads its Markdown files' links into the index in the background, once per state and one space at a time, so the first rename or move asking "which files link here?" doesn't wait for every file to be read. Before, the index filled only on the first lookup.
- **mtsync no longer loses a save made while a pass runs** (`cmd/mtsync/watch.go`, `sync.go`): after each pass the loop took a fresh scan of the folder as "what the pass saw", so a file saved after the pass's own scan (while it downloaded or saved its state) counted as already handled and never went up until it changed again. The loop now compares with what the pass actually saw plus the files it wrote itself (`pass.seen`). This was the real cause of the `TestLoopUploadsLocalSaves` failures on the Windows and macOS CI runners (0.91.0, 0.92.0, 0.117.0), where a pass's last steps are slow enough for the test's save to land in between; the test's timeout is unchanged.
- Tests: `TestMoveUpdatesMarkdownLinks` checks the answered blob and size; `TestListWarmsLinks`; `TestSaveDuringPassStillCounts` saves a file in the middle of a pass and checks the next pass uploads it.

## 0.119.1 - Autosave works in the public space (2026-12-06)

- **Working files in the public space** (`site_api.go` `siteSpaceLevel`): a spaces.json space such as the public one answered no access level to the working files routes, so every keep was refused as "You can read this space but not change it". The website's dot turned red and leaving the file asked to save. Anyone signed in now gets `read_write` there, as for the site's other writes; signed out stays `read_only`. Found by Dave on collumii.com, 2026-12-06.
- Tests: `TestWorkingFilesAgainstDatabase` keeps and commits a working file in the public space, and refuses it signed out.

## 0.119.0 - Autosave and private drafts on the website (2026-12-06)

Step 1 of the Collumii autosave and live editing design (Company docs/collumii-autosave-live-editing.md, sections 2a and 14), agreed with Dave on 2026-12-06. Tier: Core (one person on their own instance wants their changes safe and committed without remembering to save). With Slate Viewer 0.68.0. Built on 0.118.1 (the demo space reset and its -accounts-config fix).

- **Working files** (`working_files.go`, new): what a person is editing on the website, kept in the account database between their keystrokes and Git, one row per person, space and path, with the state and text the changes are based on. The website sends the whole text a moment after each change. Nothing is lost when the tab closes, the browser crashes or the service restarts.
- **Autosave**: a row in `autosave` mode is committed as its person (history names them, app "Metatrash website") 10 seconds after the last change, or at most 60 seconds after the first uncommitted one while they keep typing. The row then stays, clean, so the next change carries on from that commit (an editor that hasn't heard of it yet is no conflict); clean rows go after an hour. Timers are in memory; on start the service schedules every row still waiting. The commit counts as the space's write; the keystroke saves don't reserve the space's operations (the site's per-person rate limit covers them).
- **Drafts**: with autosave off a row is `draft`: nothing commits it, only its person sees it, Save writes the file as before and drops the row.
- **Never over someone else's change**: the commit is a write with the row's base state, so if the file changed since (an agent, mtsync, another person) it is refused; the row stops with `conflict` and a note ("The file changed since you started editing. Compare and save it.") and waits for the person. A refused write for any other reason (locks, limits) stops it the same way with the reason; rate limits and a busy service are tried again in 30 seconds.
- **Site API** (`site_api.go`): `GET /api/v1/site/working` (the person's unsaved files in all their spaces, `unavailable` where the space can't be opened now), `DELETE /api/v1/site/working?space=S&path=P` (discard), `GET/PUT/POST /api/v1/site/spaces/{space}/working?path=P` (one row with its text; keep `{text, mode, ifInState, fresh}`, where `fresh` starts the row again from `ifInState` after the editor read the file; `{"commit": true}` commits now, Ctrl+S, 409 `state_mismatch` when the file changed underneath). Keeping needs write access; at most 50 unsaved files per person (409 `limit_reached`) and 4 MB of text per file (413). The site's request context is built in one place now (`siteUserContext`).
- **Database**: new table `metatrash_working_files` (`deploy/account-working-files.sql`, additive, schema stays v25; also in `deploy/account-schema.sql` for new installations) and its grants (`deploy/account-grants.sql`: SELECT, INSERT, DELETE and UPDATE of the changeable columns). Until both are applied the routes answer 404 `working_unavailable`, the log says "working files: autosave is off until deploy/account-working-files.sql is applied", and the website saves as before. Deleting an account deletes its rows.
- Tests: `TestWorkingFilesAgainstDatabase` (refusals, keep, timer commit as the person, an editor's stale state after its own commit, a change underneath stops autosave and Ctrl+S, fresh start, drafts not committed by the timer but by Ctrl+S, discard, rows found after a restart, the timer firing, the 50-file limit); `TestAccountGrantsMatchSQL` covers the new grants. Full suite passes against MariaDB 10.11.

## 0.118.1 - `spaces reset` takes -accounts-config; pictures, forms and notices show in the public space (2026-12-06)

- **`metatrash spaces reset`** (`console/console.go`): it refused `-accounts-config`, which the server's `mt` passes to every `spaces` command, so on ip-172-31-16-53 it stopped with "flag provided but not defined: -accounts-config" (found turning on the reset after Company 0.96.107). It now takes the flag and ignores it. Until this is installed, `sudo -u metatrash touch /var/lib/metatrash/resets/public.now` asks for a reset the same way. Test: `TestSpacesResetTakesAccountsConfig`. See docs/released/release-0.118.1.md.
- **Pictures and downloads in the public space** (`browser.go` `serveBrowser`): its addresses refused every query but `?format=md`, so after the first reset every picture on its pages failed with 400 "Unknown or duplicate query parameter." (Dave, 2026-12-06). They now take `?raw` (a picture as itself; a virtual file's content, inline for pictures) and `?download` (an attachment), as an owned space's do, and a virtual file's `?format=md` is its text instead of its pointer. Test: `TestSpaceReset` reads the copied picture, Word file and its text over the web.
- **Forms and notices in the public space** (`dashboard_http.go` `serveNotices`, `submissions.go` `serveSubmissions`): a dashboard's `show: form` card there asked a signed-in person to sign in (Dave, 2026-12-06). A spaces.json space now answers its notices and forms as not done yet, for everyone, and records nothing; acknowledging a notice or sending a form there gets 403 `forbidden` saying it is a demo space. Dave chose this over keeping records for the public space; public forms for a business's own contact page are a separate, later feature. Needs Viewer 0.67.1. Test: `TestSpaceReset`.

## 0.118.0 - Reset the public space every night from one of your spaces (2026-12-05)

Dave, 2026-12-05: the fictional company Grandiose Bridges (dave-zap/grandiose-bridges) is copied into the public space every night, so anyone can play there and whatever they trash is put back. Dave chose the existing public space over a new open space. Tier: Core (one person running their own instance may want a resettable demo space the same way; no billing, organisation or sign-in provider involved).

- **`reset` in spaces.json** (`config.go` `SpaceConfig.Reset`; `space_reset.go`, new): `{"from": "owner/slug", "every": "day 03:00", "timezone": "Pacific/Auckland"}` on a spaces.json space. `every` uses folder actions' schedule words (`schedules.go`); `timezone` defaults to UTC. The service checks every 30 seconds; a reset missed while it was down runs when it starts; a failed one tries again 15 minutes later. Logged as `space reset: ...`.
- **What a reset does** (`resetFrom`): copies every file of the source as it is now, with the same IDs, into a new one-commit history built beside the space and swapped in through the space's write queue, so visitors' changes don't stay in History and Git storage stays flat. `.metatrash.json` files lose `actions` and `services` (a spaces.json space refuses them); record pointers are left out. `.metatrash/locks.json` comes from the source; `.metatrash/reset.json` records the source, its state and the time.
- **Virtual files in a spaces.json space** (`virtual.go` `filesID`; `virtual_sweep.go`): content is read from `files/c-<name>/` in the bucket. Only a reset puts it there (`copyVirtual`, copying only objects not already there, through a temporary file); visitors' uploads stay refused. The daily sweep now covers spaces.json spaces too.
- **Databases** (`data_db.go` `snapshot`, `replace`): every database of the source is copied with `VACUUM INTO` and swapped in with each database's writes held; the visitor's tables go.
- **`metatrash spaces reset <name> [-data DIR]`** (`console`): asks the running service for a reset now (a file in `<data>/resets/`).
- Guide: docs/space-reset.md. Tests: `TestSpaceReset` (files, settings without actions, virtual files read from the copy, databases, one commit, visitors' changes gone at the next reset, nothing copied twice, sweep), `TestSpaceResetSetting`, `TestNextReset`. No database or grant change; spaces.json gains an optional key (add it only after the new binary is installed). See docs/released/release-0.118.0.md.

## 0.117.0 - Agents upload pictures, PDFs and other files (2026-12-05)

Dave's small bugs list, item 26: the MCP had no way to put a file that isn't text into a space. Tier: Core (an agent on one person's own instance needs it the same way).

- **`upload` tool** on `/mcp/account` (`mcp_upload.go`, new; `mcp.go`; `api/tool-schema.json`): `{space, path, ifInState, content?, type?}` stores a virtual file, as an upload on the website does (reads, search and conversion follow). With `content` (standard base64) the file comes in the call, up to the space's request limit, and the answer is write's. Without it the answer is a one-time upload ticket: `uploadUrl` (`/api/v1/uploads`), `method` PUT, `headers` (`Authorization: Bearer mtu_...`), `expiresAt`, `maxBytes` (100 MB) and a curl `example`.
- **`PUT /api/v1/uploads`** (`http.go`): the file's bytes, with the ticket as the bearer credential, never in the URL. A ticket works once, for 15 minutes, for the connection, space, path and ifInState it was asked for; only its SHA-256 is kept, in memory (a restart forgets open tickets). The PUT checks again that the connection exists (`grantLive`) and may still write the space (`agentSpaceAccess`), so a revoked or narrowed connection can't use it; a request with an Origin header (a web page) is refused. The change is the agent's, as for its other writes.
- **Limits**: 20 open tickets per connection, 60 tickets per 10 minutes per connection, 10,000 open on the server; uploads also count against the space's write rates and storage like any write. The public space keeps no virtual files, so it refuses uploads (`forbidden`).
- Tests: `TestMCPUpload` (inline, ticket, refusals before the ticket is spent, reuse, stale ifInState, expiry, revoked connection, read-only connection, the per-connection cap); `TestOAuthProtectedMCPAgainstDatabase` counts 20 tools. No database, grant or configuration change. See docs/released/release-0.117.0.md.
- **Clearer ticket answer** (Dave, 2026-12-05: will agents understand it?): besides `example` (curl) the answer has `examplePowerShell` (Windows PowerShell, where `curl` is something else) and `note`, which says in words to run one from a shell or code tool with FILE replaced, that the ticket works once for that path until when, and to send the file in `content` as base64 when the address can't be reached (with the size). The tool description says the same.
- **Flaky test fixed** (`agent_jobs_test.go`): `TestDatabaseAgentJobs` stops its runner before it plants a job left by a restart; a running runner could claim that job first, which failed CI for the v0.116.0 tag (`claim false <nil>`). Test only; v0.116.0's code is unchanged.

## 0.116.0 - The "private" address kept for Private spaces, a links index, and moves that keep links working (2026-12-05)

Dave's small bugs list, items 24 and 17 b and c. Tier: Core, all of it (one person's own instance has the same addresses and the same links). With Slate Viewer 0.66.0. Built on 0.115.0 (the compactor release).

- **"private" is kept for Private spaces** (item 24; `solo_spaces.go` `soloAddress`, `refuseSoloAddress`; `owned_spaces.go`, `account_http.go`, `space_rename.go`, `space_move.go`): an ordinary space can't be made at `private` or `private-N` (N a number), renamed to one by an administrator (`mt spaces rename`), or moved to another account while it has one, because that is where someone's Private space goes (`reserveSoloSpace`, 0.108.0). The site and the OAuth sign-up page say "The address “private” is kept for each person's own Private space. Choose a different name." (409 `reserved`). Solo spaces are made as before; a space made at one of those addresses before keeps it (the Private space then takes the next free private-N, as before).
- **Links index** (item 17b; `links.go`, new): for every Markdown file the paths its links reach: `[text](page.md)`, pictures, `[text](folder/)`, reference definitions; not web addresses, site addresses (`/…`), anchors on the same page, wiki links (found by name) or anything in code or front matter. A file's links are read from its text once and kept in memory by blob hash (up to 50,000 files' worth), so a lookup reads only what changed since the last one; after a restart it fills again as it's asked. `GET .../links?path=<file or folder>` (REST and site API; a read) answers `linkedFrom`: the files that link there, with how many links each (for a folder, links to anything in it from outside it).
- **Moves keep links working** (item 17c; `service.go`, `folder_move.go`, `links.go` `moveLinks`, `rewriteLinks`): a move's body may say `"updateLinks": true`. Then, in the move's one commit, links in other files to what moved are rewritten to its new place, and the moved files' own relative links to what stayed are rewritten from their new place. A link keeps its anchor (`#…`), query, `./`, `<…>` and %-escaping; a link that still reaches its file is left alone. Files the writer may not change (readOnly, GitHub folders) keep their links and are listed. The answer has `links: {updated, skipped}`. Without `updateLinks` a move changes no links, as before. Slate Viewer 0.66.0 asks before it updates other pages. Agents get it too: the MCP `move` tool takes `updateLinks` (`api/tool-schema.json`, `mcp.go`).
- **Originals in `assets/` aren't converted by themselves** (from the compactor thread, Dave 2026-12-05: a major bug; `docling.go` `wantsAt`, `textAt`, `inAssetsFolder`; `docling_pair.go`, `activity.go`, `edit.go`, `search_index.go`, `search_rank.go`, `virtual.go`): a document kept in an `assets/` folder (the original beside its converted page) is no longer sent for conversion by uploads, reads, search or activity; Convert to Markdown still converts it. `searchKey` now takes the path. Tests in `docling_converter_test.go`, `docling_pair_test.go`.
- Tests: `TestSoloAddress`, `TestOrdinarySpaceRefusesSoloAddress`, `TestParseLinks`, `TestRewriteLinks`, `TestMoveUpdatesMarkdownLinks`, `TestMCPSmoke` (move with updateLinks). No schema, grant or configuration change. See docs/released/release-0.116.0.md.

## 0.115.0 - Pictures converted when asked (2026-12-05)

Dave, 2026-12-05: a photo should convert like any other document, but only when someone asks. Tier: Core (with Slate Viewer 0.65.0).

- **Pictures on request** (`internal/service/docling.go`, `docling_fresh.go`, `docling_pair.go`): JPEG, PNG and TIFF uploads are no longer converted by themselves, nor when read or indexed. Convert again (Convert to Markdown in the Viewer) converts one with the converter extension when it lists the format; the Viewer then writes `<name>.md` with the text and moves the picture into `assets/`, as for a PDF. Text from an earlier conversion is still read. `doclingQueue.handles` (what the converter can do when asked) is split from `wants` (what it converts by itself).
- **Convert again respects `Converter.Spaces`**: a space the converter extension doesn't take answers `not_convertible` ("Documents in this space aren't converted yet.") instead of converting there.
- Tests: `TestConverterExtension` (a picture isn't sent unasked; asked, it converts and isn't paired by the server). Release notes: docs/released/release-0.115.0.md.

## 0.114.0 - Grid cards, SQL cards for visitors, clearer table locks, and database rules (2026-12-05)

Tier: Core, all of it (one person's own instance browses its tables the same way; the database rules hook is neutral, and Company organisations use it for Enterprise rules). With Slate 0.30.0 and Slate Viewer 0.64.0.

- **Grid pages** (`data_sql.go` `sqlPage`, `executeSQLPage`; `http.go`; `dashboard_http.go` `serveSQLPage`): REST/site `POST .../sql` with `"read": true` takes `"page"`: `size` (1 to 200), `offset`, `sort` and `desc`, `search` in `columns` (ignoring case), and `filters` (column equals value, as text); the answer has that page's rows and `total`. `"page": {"values": "<column>"}` answers a column's different values (up to 200) for a filter. The page wraps the card's SELECT: names only ever as quoted identifiers, values as quoted literals, and the wrapped query goes through the same one-SELECT check and lockdown, so a page can't change what runs. A page without `"read": true` is refused.
- **SQL cards for visitors** (`site_api.go`): signed out, the site API runs `POST .../sql` reads on a space shared on the web, as it already did for query cards (0.99.2); a change still answers 401, and a private space stays private.
- **`locked` on every table** (`data_sources.go`): list_data_sources and get_schema give `"locked": false` too, so an agent never has to read a missing field.
- **Lock wording** (`data_db.go`): `table_locked` says the table "is locked by a person" (it said "was made by a person", wrong when a person locked an agent's table).
- **Database rules hook** (`extension.Hooks.DatabaseRules`, `extension.DatabaseRules`; `data_rules.go`, new; `data_db.go`): an extension may narrow the space databases of an owner's spaces: `Off` (tables not listed or readable, no writes or new databases, files kept; files stay readable as sources; `databases_off` 403), `MaxDatabases` (fewer than 10, main included; spaces over it keep theirs), `MaxBytes` (a smaller cap per database, checked on the change's pages before it commits; `storage_limit` 507, undone), `AgentNoSchema` (agents' CREATE/ALTER/DROP refused, `agent_no_schema` 403) and `AgentReadOnly` (agents' changes refused, `agent_read_only` 403). Asked on each database request for owned spaces; several modules combine to the strictest; an error refuses as unavailable. `GET .../databases` answers `max`, `maxBytes` (new), `off`, `agentNoSchema` and `agentReadOnly`.
- **Uploads convert first**: the document converter queue has an urgent lane for conversions a person is waiting for (uploads, Convert again). Workers take it before conversions that reads and the search index asked for, so a backlog (a new converter converts every document again) no longer holds uploads back, or drops them when the queue is full. A file queued in both lanes converts once. `internal/service/docling.go`, `docling_fresh.go`, `docling_pair.go`; test `TestDoclingUploadGoesFirst`.
- Tests: `TestSpaceDatabaseReads` (pages, sorting, search, filters, values, quoting attempts, a change and an oversized page refused), `TestSpaceDatabaseAgainstDatabase` (`locked: false` listed; signed out: private space 401, web space read and page allowed, change and lock 401, page without read 400; database rules: owner asked, agent schema and read-only rules, a person unaffected, fewer databases, a smaller cap, off, an error). Guide: docs/data-sources.md. No schema, grant or configuration change. See docs/released/release-0.114.0.md.

## 0.113.0 - A converter extension, figures beside paired pages, photos read for text, and the Elastic License 2.0 (2026-12-05)

Collumii moves all document conversion to its GPU compactor on Runpod (Dave, 2026-12-04). Tier: Core for the hook (any module can plug a converter in; one person's own instance keeps using `agents.docling`), Company for the Runpod client.

- **Converter extension** (`extension/converter.go`, `internal/service/docling_converter.go`, new): a module's `Hooks.Converter` (at most one) converts documents in place of the `agents.docling` HTTP service, through the same queue, Markdown store and pairing. It names its version (the converted-text ident follows it, so a new version converts files again when they're next read), its formats, a size cap, workers and a timeout. A timeout or `extension.ErrConvertLater` retries after 15 minutes; other failures keep the daily retry and give up after 3. The admin page shows "converter extension <version>". `Converter.Spaces`, when set, limits it to the spaces it accepts, for a trial or a staged switch; files in other spaces stay unconverted (plain text, as before).
- **Figures kept**: a converter may return PNG figures (up to 200, 20 MB each, 100 MB together). They're stored beside the converted text, and pairing writes them as virtual files in `assets/<stem>/figure-0001.png`, with the page's figure links pointing there. Pairing stops if that folder is already taken.
- **Photos read for text**: JPEG, PNG and TIFF pictures are converted when the converter lists them, so `read` and search see the text in a photo. A picture is never paired: it stays a picture.
- **Licence**: Metatrash is under the Elastic License 2.0 (`LICENSE`, new). Anyone can run, change and fork it, including businesses on their own servers, but not offer it to others as a hosted or managed service without written permission from Zaptronics Limited. The README says so instead of "open-source".
- Tests: `TestConverterExtension`, `TestConverterFigureRules`, `TestConverterSpaces`. Release notes: docs/released/release-0.113.0.md.

## 0.112.1 - Go formatting fix for 0.112.0 (2026-12-05)

- `internal/service/types.go`: two struct fields lined up the way `gofmt` wants. Core 0.112.0's CI stopped on its `gofmt` check (the tag was already pushed, so this is a new version). No behaviour change; everything in 0.112.0 below ships as 0.112.1.

## 0.112.0 - Data sources: find structured data, query it with SQL, and keep tables in a space database (2026-12-04)

Slices 1 to 3 of the Collumii data sources architecture (Dave, 2026-12-04; Company docs/collumii_data_sources_architecture.md). Tier: Core: one person running their own Metatrash needs their agents to find the data in a space, and it builds on the dashboard query (0.99.0), which is Core.

- **list_data_sources** (MCP, tool schema 0.23.0; REST `GET .../data-sources?prefix=`): the structured data in a space, found at head without browsing: `.csv` files, folders of filed form copies (`forms`), and folders of two or more Markdown notes that share a front matter field besides common page keys (`notes`). Each has a logical name made from its path (`service/jobs/` is `service_jobs`; clashes get `_2`), its kind, path, a description and `capabilities` (`query` for now). Dot folders and folders over 5,000 files are left out. `data_sources.go` (new).
- **get_schema** (REST `GET .../schema?source=`): one source by name or path (a `.csv` file or a folder ending in `/`, listed or not): its rows and each field's type (`date`, `time`, `number`, `boolean`, `list` or `text`, guessed from the values), how many rows fill it and up to three examples. It reads rows as the dashboard query does (`loadQuerySource`), so a card sees the same fields.
- Discovery is cached by the space's files, and each Markdown file's front matter keys by blob, so after a change only new files are read.
- **Folder actions** may list `list_data_sources` and `get_schema` in `tools`. Like `submit` they are opt-in, so other jobs' tool definitions stay under the runner's size budget. A job is pinned: it sees only sources under its folder, with paths from its folder, and `get_schema` refuses names and paths outside it (`not_found`). An action with no `tools` list that calls an opt-in tool is now refused ("This action doesn't list ... in its tools") instead of running it; `submit` was already refused in `callTool`. `runner_tools.go`, `actions.go` (`allows`), `agent_runner.go`.
- **execute_sql** (MCP; REST `POST .../sql` `{"sql": ...}`): one read-only SELECT (DuckDB dialect) over the sources, which are tables by their logical names; up to 10 sources, 500 rows (`truncated`), columns with types, rows as arrays. Runs the DuckDB program (1.4 or later; the Metatrash build stays pure Go) as a separate process per query, locked down before the query: only the named sources, written as CSV into a fresh folder from the files at head (scoped like get_schema), are readable (`allowed_directories`, `enable_external_access = false`), no extensions, memory and one thread capped, `lock_configuration`; DuckDB's parser checks the SQL is one SELECT in a run of its own first (`json_serialize_sql` of the wrapped query); empty environment, time limit (`sql_timeout`), output cap (`result_too_large`), concurrency cap (`sql_busy`). Off unless `global.sql` names the program (`enabled`, `duckdb`, `maxRunning` 2, `timeoutSeconds` 20, `memoryMB` 256, `tempDir`); the service checks its version at start. Off answers `sql_unavailable` (503). Sources list the `sql` capability when it is on. Opt-in for folder actions like the other two. `data_sql.go` (new), `config.go`, `dashboard_http.go` (`serveSQL`).
- Site API: `data-sources` and `schema` (GET), `sql` and `table-lock` (POST), `databases` (GET, POST).
- **Databases count toward storage**: `spaceUsage` keeps the space's databases (`databases/<key>/`, with WAL files) next to Git and files; `Total` adds them, so the owner's space limit, the billing write gates (`checkWrite`) and Settings include them. No new column: `metatrash_space_usage.git_bytes` stores Git plus databases (`admin_storage.go` says so). A change through execute_sql asks `checkWrite` first (DELETE and DROP count as only removing) and updates the usage after; the daily measure and start-up measure them too. Site account answers carry `databases` per space and in the account total.
- **SQL dashboard cards**: REST/site `POST .../sql` takes `"read": true`, which refuses a change (`sql_error`) before access is checked; Slate 0.29.0's `sql:` cards (Slate Viewer 0.63.0) send it, so viewing a dashboard never writes.
- **More databases per space**: the owner (or someone who acts for them) adds up to 9 next to `main` (`GET/POST .../databases`, people only; names `^[a-z][a-z0-9_]{0,31}$`, not DuckDB's own schema names) and removes them with their tables. execute_sql's new `database` input (MCP, REST body) sends a change to one (`not_found` if missing). Reads name their tables `<database>.<table>` (DuckDB schemas; a table is copied in when both words appear); list_data_sources lists them by that name with `database` and `table`. `table-lock` takes `database`.
- **A database per space** (slice 3; Dave 2026-12-04: it replaces the planned Markdown "Tables for agents", writes go through execute_sql). Each space has a SQLite database `main` (modernc.org/sqlite v1.59.0, pure Go; under the data folder's `databases/<c-name|o-id>/main.sqlite`, outside Git; made on the first write; WAL, `trusted_schema` off, defensive mode, 1 GB cap via `max_page_count`, `storage_limit` 507 when full; removed with a purged space). execute_sql sorts its statement (`data_sql_parse.go`, a small lexer: one statement, any `;` ends one): INSERT/UPDATE/DELETE/REPLACE (also after WITH) and CREATE/ALTER/DROP TABLE, CREATE [UNIQUE] INDEX, DROP INDEX run on the database in a transaction, one writer at a time, 20 s; everything else is a read through DuckDB. Writes need write access (MCP and REST choose read or write access from the SQL; REST reads the body first); a folder scope refuses them. No temporary or virtual tables, views or triggers (also checked in `sqlite_master` after the statement); `_metatrash*` and `sqlite_*` names are reserved. Table locks (Dave's rule): a table a person creates is locked, so agents may change its rows and indexes but not alter, rename or drop it (`table_locked` 403, rolled back); tables agents create stay theirs; a person releases or sets a lock with REST/site `POST .../table-lock` (people only; a settings page comes later). The registry is `_metatrash_tables` in the database. Tables are sources of kind `table` (whole space only; `database`, `createdBy`, `locked`; capabilities `write` and `sql`); a file source with a table's name gets `_file`. A SELECT naming a table gets it copied by Go into the query folder as fully quoted CSV with typed columns (`BIGINT`/`DOUBLE` when every value fits, else `VARCHAR`; NULL as a bare `\N`, `allow_quoted_nulls = false`), at most 200,000 rows a table; DuckDB never opens the SQLite file (its `sqlite` extension would bypass the lockdown). Tool schema: execute_sql's description, `readOnlyHint` false, `destructiveHint` true, and write fields in its output (`database`, `changed`, `created`, `altered`, `dropped`; only `space` required). `data_db.go`, `data_sql_parse.go` (new), `data_sql.go`, `data_sources.go`, `http.go`, `mcp.go`, `dashboard_http.go` (`serveTableLock`), `service.go`, `space_delete.go`.
- Tests: `TestDataSources`, `TestDataSourcesPinnedAgent`, `TestSQLConfigCheck`, `TestExecuteSQL` (joins, limits, timeout, and escape attempts: other statements, `read_csv`/`read_text` of other paths, `getenv`, unlisted sources, settings), `TestExecuteSQLPinnedAgent` (new; the SQL ones need `METATRASH_TEST_DUCKDB`, the duckdb program, and skip without it); `TestMCPSmoke` (13 tools) and `TestOAuthProtectedMCPAgainstDatabase` (19 account tools) count the new tools. `TestSortSQL`, `TestSpaceDatabase` (writes, locks person vs agent, renames, release, refusals, scope, listing, removal), `TestSpaceDatabaseReads` (DuckDB, joins across databases) and `TestSpaceDatabaseAgainstDatabase` (MariaDB: site and app writes, locks and release, read-only refusal, storage counted and the space limit, adding, using and removing a database) for slice 3. CI: `.github/workflows/ci.yml` installs DuckDB 1.4.4 from PyPI and sets `METATRASH_TEST_DUCKDB`, so the SQL tests run there too. Full suite with MariaDB and DuckDB 1.4.4 (also DuckDB 2.0.1 for the SQL tests). No account database schema or grant change. New Go dependency: modernc.org/sqlite v1.59.0 (with modernc.org/libc, mathutil, memory; golang.org/x/sys 0.47.0, x/sync 0.22.0), pure Go, about 6 MB more binary. Configuration: optional `global.sql`; the databases need nothing. Guide: docs/data-sources.md; docs/dashboards.md points to it. See docs/released/release-0.112.0.md.

## 0.111.1 - The docs stay out of Visited (2026-12-04)

- **The site session names the docs space** (small bugs item 21; Dave, 2026-12-04: the Collumii docs showed under Visited in the space picker as dave-zap's). `GET /api/v1/site/session` now also answers `docsSpace` (accounts.json `docsSpace`, owner/slug) beside `docs`, so the site app can list the docs only under Help. The docs space is already public, so this reveals nothing new. `site_api.go`; `site_api_test.go` checks it.
- Site app: Slate Viewer 0.62.1. No schema, grant, configuration or dependency change.

## 0.111.0 - Security fixes from the source audit (2026-12-03)

From the source security audit of 2026-12-03 (Company docs/security-audit-2026-12-03.md). Tier: Core, all of it: each closes a hole in what a self-hosted Metatrash does.

- **Only the space owner connects a folder to GitHub** (F-02, High). A GitHub folder pulls and pushes through the space owner's GitHub installation, which may reach every repository of their organisation, but any writer of the space (a member, a read-write guest, or their connected agent) could write a folder's `.metatrash.json` naming another repository of the owner's, then pull its source into the space or push into it. Now adding a `github` service or changing its `repo`, `branch`, `push` or any other field needs the space owner or someone who acts for them (`extension.Hooks.ActsFor`, an organisation's admin), as actions already did; a folder action's job only when its payer is the owner and no contributor pays. Removing a GitHub service, and every other key, stay with the locks. The same repository in other capitals is no change. `services_writer.go` (new, `checkServicesWriter`, called beside `checkActionsWriter` in `service.go`).
- **Email allow lists need proof of the sender** (F-04, Medium). An allowed sender was refused only when DMARC failed, but SES reports GRAY when the sender's domain has no DMARC record, and a mail drop that sends no checks counted as no failure: anyone could put an allowed address in From. An allow match now needs DMARC to pass, or, with no DMARC record (`gray`/`none`), DKIM to pass with every DKIM signature's `d=` the From domain or a domain within it or containing it. No checks proves nothing. `email_in.go` (`senderProven`), `email_parse.go` (`dkimDomains`). docs/email.md says so. Folders without an allow list are unchanged.
- **One public-address check** (F-05, Low). `web_fetch` and agent provider endpoints used `publicAddr`, which let NAT64 (`64:ff9b::/96`), 6to4 (`2002::/16`), `0.0.0.0/8`, `192.0.0.0/24` and the documentation and benchmark ranges through; it is gone and they use `publicAddress`, the OAuth client metadata check. Not reachable on today's IPv4-only servers. `agent_store.go`, `web_fetch.go`, `oauth_clients.go`.
- **Image alt text** (F-01): the site's own copy of Slate in `internal/service/web/slate.js` gets Slate 0.28.2's one-character fix (`alt=""${...}"` → `alt="${...}"`), so alt text in a table can't add `style=` (a full-page overlay) or event handlers to a picture. Company builds the site from its pinned Slate, which needs Slate 0.28.2.
- Tests: `TestGitHubServicesOwnerOnly`, `TestGitHubServiceKeys`, `TestSenderProven`, `TestPublicAddressRanges` (new); `TestReceiveEmail` also refuses GRAY, missing and SPF-only checks and takes a DKIM-signed sender without DMARC. No schema, grant, dependency or configuration change. See docs/released/release-0.111.0.md.

## 0.110.1 - Organisation admins manage folder actions (2026-12-02)

Dave, testing Company 0.96.94: an organisation admin adding a folder action to an organisation space was told it wasn't theirs ("you can add, change or remove only your own actions").

- **Whoever acts for a space's owner** (an organisation's admin, `extension.Hooks.ActsFor`) adds, changes and removes its folder actions as the owner would. Nobody signs in as an organisation, so its spaces could have no owner actions at all. `actions.go` (`checkActionsWriter`). Members still manage only their own (`"member"`) actions.
- `TestActingOwnerAgainstDatabase` checks an admin adding an action.

## 0.110.0 - Download files and folders (2026-11-30)

Dave, testing Company 0.96.89: a right-click Download for files and folders in the site app.

- **path?download** sends any file of an owned space as an attachment (`application/octet-stream`, sandboxed, `nosniff`), a virtual file as its content. Anyone who may read the space may download (members, or anyone for a space readable on the web). `owned_space_http.go` (`serveDownload`).
- **folder/?export** sends that folder as a zip: its files at their paths inside it, no manifest, named `<owner>-<space>-<folder>-<date>-<state>.zip`, with the same rate limits as a space export. Same readers as ?download; the whole space (`/?export` on the top folder) is still for members only, and the docs space has neither. `export.go` (`exportZip` takes a folder, `exportName`), `http.go` (`serveExport`).
- `TestDownloadFileAndFolderAgainstDatabase` (MariaDB).

## 0.109.0 - Converting again, safer sweeps, settings that follow moves (2026-11-30)

Small bugs batch items 9 to 17 (Dave, 2026-11-29/30), with 0.108.1's missing-page fix (never tagged on its own) folded in.

- **Read-only check for lost virtual-file content** (item 9; Dave, after 7 Nov uploads lost their content to the old staging server's sweep). `metatrash virtual-files check [<space>] [-json]` lists every current virtual file, in every owned space, whose content (or its text or Markdown) is not in the bucket: space, path, what is missing, size, when the current version was committed, sha256. One bucket listing per space; it changes nothing. `virtual_check.go`, `console/virtual.go` (new).
- **The sweep never deletes from a bucket another server shares** (item 10). The daily sweep of unused virtual-file content now deletes only when the bucket's `files/owner.json` names this server's origin (the accounts config `origin`); otherwise it logs `virtual files sweep: refused, nothing deleted: …` and stops. A clone or a second server sharing the bucket has its own origin, so it refuses. Nothing claims a bucket by itself: `metatrash virtual-files claim` on the owning server writes the marker (`-force` replaces one naming another server); `virtual-files owner` shows it; `virtual-files sweep -dry-run [<space>] [-json]` lists what the sweep would delete without deleting. **Until the marker is written the sweep deletes nothing** (storage only grows), so a release claims the bucket on the server that owns it. `virtual_owner.go` (new), `virtual_sweep.go`, `agent_config.go` (`webDownloadsConfig.store`).
- **Convert again** (item 12, with 13): `POST .../convert?path=<file>` (site and OAuth resources, owned spaces, a signed-in person, write access) converts a PDF, Word, PowerPoint or Excel virtual file again with Docling, skipping the Markdown kept for its content and the rest a failure started (a day, or for good after three tries); `GET` the same says `queued`, `converting`, `converted`, `failed` (with `reason`) or `idle`. The new Markdown replaces the old one (same key) and the read cache. 20 a person an hour (`rate_limited`), the queue's bound (`docling_busy`); other types `not_convertible` (415, in words: "a picture", "a zip file"), larger than `maxMB` `too_big` (413), no Docling `docling_unavailable` (503). A success now also ends the rest an earlier failure started. `docling_fresh.go` (new), `docling.go`, `http.go`, `site_api.go`, `virtual.go` (`textCache.replace`).
- **Why a conversion failed, in a word** (item 13): activity's failed conversions carry `reason`: `unreachable`, `busy`, `timeout`, `no_text`, `too_big`, `missing_content` or `error`, so the site app can say it plainly. `activity.go`.
- **Folder settings follow moves** (item 17; Dave moved his templates folder into another folder and the meetings folder's settings still named the old path). A file or folder move now updates, in the same commit, every `.metatrash.json` in the space whose paths it moves: `templates` and `defaultTemplate` (absolute stay absolute, relative stay relative, with `../` when needed), and the names a folder keeps for itself, `home`, `children` and `readOnly`, when the file stays in that folder. A moved folder's own relative template paths to files that stayed behind are rewritten from its new place. Patterns (`*.pdf`), keys the writer may not change (locks), GitHub folders and settings that no longer parse are left alone. Markdown links and front matter are not changed (later, with a links index). `folder_refs.go` (new), `folder_move.go`, `service.go`.
- **No more bare JSON for a page that has gone** (Dave, after releasing 0.96.87: signing in on collumii.com reopened the last place the browser had open, which was gone, and showed `{"error": {"code": "not_found", "message": "File or revision not found."}}`). A person opening a site page in the browser (a navigation: `Sec-Fetch-Mode: navigate`, not `?format=md`, `?raw` or `?export`) whose file or folder isn't there is sent to the space's top folder, which opens its home page; when the space itself is gone, can't be opened by this account, or its home page is the missing one, to `/spaces/` (the public space). Both are pages the site app then remembers as the last place, so it can't loop. Signed out, a private space still asks for sign-in first, and a space this account can't open is treated like one that doesn't exist, so nothing new is revealed. Programs (web_fetch, configure, scripts) don't navigate and still get the 404. `owned_space_http.go`, `missing_page_test.go` (new, MariaDB).

- Site app: Slate Viewer 0.57.0 (Convert to Markdown converts afresh and waits, names both files when assets/ has the original, pop-ups for failed conversions, converting from drop to done, the activity poll no longer restarts every 3 s); Slate 0.28.0 (front matter title as the heading, front matter collapsed in Edit).
- Tests: `TestVirtualBucketOwnerAndCheck`, `TestDoclingConvertAgain`, `TestMoveUpdatesSettingsPaths`, `TestMoveKeepsLockedSettingsPaths`, `TestRelativePath` (new), `TestMissingPageRedirects` (new in 0.108.1, MariaDB). No schema, grant or dependency change. Configuration: none, but see the bucket owner above. See docs/released/release-0.109.0.md.

## 0.108.0 - Folders stay until deleted, the delete lock, and solo spaces (2026-11-29)

- **A folder stays when its last file goes** (Dave, testing 0.96.83: deleting the last file in a folder deleted the folder, its AGENTS.md and .metatrash.json with it). File deletes, moves, extension changes and folder deletes no longer remove emptied folders or their emptied parents; a folder goes only when it is deleted itself. `removeEmptyFolderFiles` is gone. `service.go`, `extension_tools.go`, `folder_delete.go`, `folder_files.go`.
- **Folder moves**: `move` with `from` naming a folder moves everything under it, subfolders too, in one commit, keeping IDs and history (REST, site and OAuth resources, MCP, folder actions); Slate Viewer's Rename of a folder on the website used to answer "File or revision not found". Refused: into itself, onto an existing file or folder (`destination_exists`), GitHub folders at either end (`protected_file`), files locked against the writer at either end (`read_only_file`), and for agents a move that would change the locks (`locked`) the folder takes from around it (`locked_setting`) or take it out of a folder locked "all" (`delete_locked`). The result holds `folder` ({path, from, files}) and `file` is the folder's .metatrash.json. `folder_move.go` (new).
- **Empty folders through delete**: `delete` with `path` naming a folder that holds only its own AGENTS.md and .metatrash.json deletes it, so agents can remove an empty folder; one with other files answers `folder_not_empty` (409). The result holds `folder`.
- **`deleteLock`** in a folder's `.metatrash.json` (Dave: a switch to stop accidental deletions, easy to undo): `"folder"` stops deleting the folder itself and any folder holding it; `"all"` also stops deleting any file at any depth in it and any subfolder. It applies to people and agents alike, and only people set or lift it (always locked for agents in `checkLocks`). Never inherited through `inherit`. Refusals answer `delete_locked` (403). Writes and moves are not deletes and stay allowed. `delete_lock.go` (new), `folder_config.go`, `locks.go`.
- **mtsync**: a folder deleted or renamed on the computer is deleted in the space with one `DELETE .../folder` (when nothing under it changed in the space since it was last agreed), so it no longer comes back with its AGENTS.md and .metatrash.json. On a refusal it deletes file by file as before; a file a delete lock keeps is put back (`delete_locked`, like `read_only_file`). `cmd/mtsync/sync.go`, `client.go`.
- Tool schema: `write` lists `deleteLock` and says folder files stay; `move` and `delete` describe folders; their results may hold `folder`. Folder-action tool texts likewise. New spaces' AGENTS.md template says folders stay until deleted.
- **Solo spaces** (Dave, collaborative forms and workflows slice 3a: every account's Private space, its own and unshareable). A solo space belongs to its owner alone, for good: invitations (`solo_space`, 409), making it readable on the web, moving it, offering it to someone else and deleting it are all refused, at the database methods, so the site, admin commands and extensions alike; making it private stays allowed. The owner's own apps, agents, folder actions and MT Sync work in it as in any space. It doesn't count against the space allowance (`max_private_spaces`, the site's `canCreate`, OAuth's owned count) and doesn't block deleting the account: the purge marks it deleted, so the deleted-space purge removes it. Only extension code makes one: `extension.SoloSpaces` (the module's Host) `EnsureSoloSpace(userID, name)`, at most one live per account, at `<username>/private` (`private-2` and so on when the address is taken), `ErrSoloNeedsUsername` without a username, `ErrSoloUnavailable` without the column. The site session and account answers mark it `privateSpace`; `extension.Write` gains `Solo` and `SpaceBytes` so a WriteGate can treat it differently. The mark is the new column `metatrash_spaces.solo`, added by `deploy/account-solo-spaces.sql` (additive; 0.107.0 ignores it); without it everything works as before and no solo space can be made. `solo_spaces.go` (new), `extension/extension.go`, `extensions.go`, `owned_spaces.go`, `human_memberships.go`, `space_move.go`, `space_transfer.go`, `space_delete.go`, `account_delete.go`, `oauth_store.go`, `oauth_server.go`, `site_api.go`, `site_account.go`, `billing_gates.go`, `git.go`, `account_database.go`, `deploy/account-schema.sql`.
- **Form sections** (Dave, collaborative forms and workflows slice 3b: forms that several people complete in turn). A line holding only `{{section id=manager title="Manager approval"}}` starts a section; every field belongs to the section it follows, so the first section line comes before the first field. IDs are short names (lowercase letters, digits, `-`), unique in the form; at most 20 sections, each with a field; quizzes take none. A template without section lines is unchanged. Core leaves section lines out of a filed copy and otherwise fills in a form with sections whole; sending one section at a time is Company's workflows (Enterprise). `internal/service/form_sections.go`.
- **`extension.Forms`** for modules (type-assert the Host): `ReadForm` (a template and its sections, fields and front matter keys), `CheckSection` (one section's answers checked as the submissions resource checks a whole form, with the answers of earlier sections for show-if) and `RenderForm` (the filed copy with only some sections). **`extension.SpaceAccess`**: `SpaceAccessFor(user, owner/slug)` answers a space's ID, owner and read_only or read_write as the website decides it.
- Slate 0.27.0: `{{section}}` lines in forms; fill mode for one section (`startFill({ template, section, earlier })`).
- Tests: `TestFormSections`, `TestFormsHost` (new).
- Site app: Slate Viewer 0.54.0 (delete lock in Folder Properties; website delete wording; the Private space button, picker section and settings).
- Tests: `TestFolderMoveAndDeleteLock` (new), `TestFolderFiles`, `TestDeleteFolder`, `TestFolderConfigRules`; mtsync `TestSyncDeletesGoneFolders` (new), `TestSyncBothWays`; `TestSoloSpacesAgainstDatabase` (new; needs the test database with the solo column). Schema: `deploy/account-solo-spaces.sql` (one additive column, no new grant). No configuration or dependency change; a `.metatrash.json` with `deleteLock` does not validate on 0.107.0. See docs/released/release-0.108.0.md.

## 0.107.0 - Deleting a folder (2026-11-29)

- **A whole folder can be deleted** (Dave, small bugs batch item 7: on the website, Delete on a folder answered "File or revision not found", and a folder holding only its own AGENTS.md and .metatrash.json could not be removed anywhere). `DELETE /api/v1/spaces/{space}/folder?path=<folder>` (and the site and OAuth resources) with `{"ifInState", "strict"?}` removes every file under the folder, subfolders and the folder's own files included, in one commit, and the folder files of parents it leaves empty, as a file delete does. It answers `{space, oldState, newState, folder, deleted, rebased?}`. Refused: the space root, a path ending in `/`, a folder that is, holds or sits inside a GitHub folder (`protected_file`), any folder holding a file locked against the writer (`read_only_file`, nothing deleted), more than 5,000 files, and a missing folder (404, "There is no folder ..."). With an older ifInState and `strict: false` it goes ahead only when nothing under the folder changed, no file added either. MCP's `delete` is unchanged (files only; tool schema unchanged). `folder_delete.go` (new), `http.go`, `site_api.go`, `service.go`.
- Site app: Slate Viewer 0.53.0 (Delete on a folder uses it).
- Tests: `TestDeleteFolder` (an empty folder, a folder with a subfolder in one commit, a sibling left alone, rebased vs added file, strict, a locked file, the root and bad paths, GET refused, an emptied parent removed); `TestSiteOffersFromTemplate` allows a DELETE-only resource. No schema, grant, configuration or dependency change. See docs/released/release-0.107.0.md.

## 0.106.0 - Bigger list pages and versioned Slate addresses (2026-11-28)

- **A list page may hold up to 1,000 files** (Dave, small bugs batch: opening dave-zap/metatrash, about 2,787 files, took 28 list requests one after another, 3.1 s, on the site). `limit` on `files` (REST, site and OAuth resources) now goes up to `maxListLimit` (1,000; 100 before); history pages stay at 100 and search at its own maximum; the MCP tool schema keeps 100 as the most an agent asks for, so agents keep reading small pages. Every page already sorted the whole snapshot, so a tenth of the pages is a tenth of that work. Older clients asking 100 are unchanged. `service.go` (`page`), `http.go` (`parseQuery`).
- **Slate's files get versioned addresses** (Dave, small ideas item 15: with fixed names, a cache in front of the site such as Cloudflare could keep serving an old Slate after a release). The app page links `/assets/slate.js?v=<hash>` and `/assets/slate.css?v=<hash>`, the hash being the first 16 hex digits of the SHA-256 of the file this server sends (embedded or the frontend bundle's), worked out once per file. That address answers `Cache-Control: public, max-age=31536000, immutable`; the plain address or an old hash answers `no-cache`, and every answer has an `ETag`, so a check of an unchanged file is a 304. Slate finds `mermaid/`, `languages/` and `charts/` next to its own address, so they are unaffected. `editor_version.go` (new), `browser.go`, `app_http.go`.
- Site app: Slate Viewer 0.52.0 (lists a space 1,000 files a page, then refreshes with `since=` changes only).
- Tests: `TestListPageLimit` (1,000 in one page, 100 still pages, 1,001 and history 101 refused, query parsing), `TestSlateVersionedAddresses` (the page links both hashes, a year for the current hash, `no-cache` otherwise, 304 on a matching ETag). No schema, grant, configuration, tool schema or dependency change. See docs/released/release-0.106.0.md.

## 0.105.0 - Record pointers and the record filter hook (2026-11-28)

- **Record pointers** (Dave, collaborative forms and workflows slice 2): a new kind of file whose text names a record an extension keeps (`record`, and optional `section`, `step`, `org`, `form`, `from`) instead of holding content. Only extension code writes one: `extension.FileChange.Record` in `SpaceFiles.Apply`, or `extension.RecordWriter.OpenSpace` (the module's Host) outside a tool call, in account spaces only. The index marks it (`record` on the file), as it marks virtual files, so the same text from anywhere else is never one, and writing it to a new path is refused (`record_pointer`). Writes, edits, appends and uploads over a pointer are refused (`record_pointer`); writing back its unchanged text (an older sync client) changes nothing; moving it within its space keeps it working; a GitHub pull over it makes an ordinary file. Without an extension that answers for records, nothing can make one, and any that exist read blank.
- **The filter hook**: `extension.Hooks.RecordView` is asked on every read of a record pointer, with the reader (the signed-in account, the app's account, or a job's payer; empty for space keys and visitors) and the route (`page`, `api`, `mcp`, `runner`), and answers the Markdown that reader may see, the attachments it may link, or no access (a blank file with a note). Never cached; `read` with `ifBlob` never answers unchanged for one. Where it applies: the space's page with `?raw` and `?format=md` (`Cache-Control: no-store`), REST and site `GET .../file` and `.../content`, MCP `read`, and folder-action jobs. Pointer only: MT Sync (its OAuth client), revisions and history, export, GitHub push. The search index and search skip their text (the name still lists), dashboards and notices skip them, and they can't be templates. A read answers `recordFiles` (name to route) for the attachments the view may link.
- **Record attachments**: `GET /api/v1/records/{record}/sections/{section}/files/{name}` for the person signed in to the site. `extension.Hooks.RecordFile` checks the reader and names the space and path of the attachment; Core streams it only when that file is virtual, with `no-store`. Anything the extension refuses, a forged or guessed section, and a path that isn't a virtual file read as 404. At most one extension may set the record hooks.
- `records.go` (new), `extension/records.go` (new), `extension/extension.go`, `extension/tools.go`, `service.go`, `edit.go`, `extension_tools.go`, `extensions.go`, `owned_space_http.go`, `virtual_http.go`, `site_markdown.go`, `search_index.go`, `search_rank.go`, `dashboard_query.go`, `dashboard_http.go`, `github_pull.go`, `git.go`, `snapshot_cache.go`, `types.go`, `mcp.go`, `agent_runner.go`, `http.go`, `templates.go`.
- Tests: `TestRecordPointers` (each reader's view, routes, line ranges, ifBlob, MT Sync and revisions get the pointer, every refused write, the unchanged write, a move, search, a new step, revoking), `TestRecordPointerHTTP` (page, REST content, attachments for each reader, forged sections, a non-virtual path, revoking), `TestRecordPointerInJobs` (a job reads as its payer), `TestRecordHooksChecked` (no extension reads blank). No schema, grant, configuration, tool schema or dependency change. See docs/released/release-0.105.0.md.

## 0.104.0 - Failed conversions stop after three tries (2026-11-28)

- **A file Docling can't convert stops counting as failed** (Dave, small bugs batch: the site's Files list said "6 failed" for good in a space, with no way to tell what it meant). A conversion that fails is tried again a day later (`doclingRetryAfter`) and listed in activity as failed until then, so a file the converter can never read was listed as failed forever. After `doclingGiveUpAfter` (3) failed tries in a row it is no longer tried or listed; agents keep reading its plain text, as before. A changed file is new content and is tried afresh; a busy converter ("tried again in a few minutes") doesn't count as a try. The record is in memory (at most 10,000 files), so a restart allows another three tries. `docling.go` (`tries`, `gaveUp`, `resting`).
- Site app: Slate Viewer 0.51.0 (the activity line says what failed and lists it; folders show a mark; sync conflicts panel; the space stays open when a listing fails once; the New File/Folder name box takes one Enter).
- Tests: `TestDoclingRemote` (three tries, then not listed or queued again). No schema, grant, configuration or dependency change. See docs/released/release-0.104.0.md.

## 0.103.1 - Fix: New from a template on the website (2026-11-28)

- The website's own API (`/api/v1/site/spaces/...`) didn't offer `from-template`, so in Slate Viewer on the site every New File from a template (and New File in a folder with a default template) answered "File or revision not found" and made nothing (found by Dave on the test clone with 0.96.78). `siteResources` now has `from-template` (POST). REST, the OAuth resource and MCP `write` with `fromTemplate` were not affected. `site_api.go`. Test: `TestSiteOffersFromTemplate`. See docs/released/release-0.103.1.md.

## 0.103.0 - Markdown templates (2026-11-28)

- **Markdown templates** (Dave, collaborative forms and workflows slice 1: a folder whose new files start as meeting notes): a folder's `.metatrash.json` may list `templates` (up to 20 `.md` files of the same space; a leading `/` is the space root, any other path is from the folder whose settings name it, `../` allowed but never above the root) and `defaultTemplate` (the one a plain New File starts from; `""` turns an inherited one off). Both are inherited with `inherit: true` and lockable (`locked: {"templates": ..., "defaultTemplate": ...}`). A template is an ordinary Markdown file: `{{@today}}`, `{{@now}}`, `{{@name}}`, `{{@email}}` and `{{@title}}` (the new file's name) are filled in, anything else is copied as written, and front matter `newName: "{{@today}} Meeting"` names the new file (a colon in the time becomes a dot, slashes and colons in names become hyphens; numbered "Meeting 2" when the name is taken) and is left out of the new file (with the whole front matter block when nothing else is in it). Form templates (a `form` key) are refused (`form_template`): they are filled in and sent, not copied. `@today` and `@now` are the person's own date and time when their client sends them (within a day, as for forms), otherwise the space's time zone; `@name` and `@email` are the signed-in account's (a space key gives its author name and no address).
- **Making a file from one**: `POST /api/v1/spaces/{space}/from-template` (and the site and OAuth resources) `{"template"?, "folder", "name"?, "ifInState", "today"?, "now"?}`, one commit, 201 with the write result. Without `template` the folder's `defaultTemplate` is used (`no_default_template` when it has none); without `name` the template's `newName` (refused when it has none). MCP `write` takes `fromTemplate` (a `.md` file of the space) in place of `text`: the new file at `path` starts from it, and an existing `path` is refused. Missing or non-Markdown templates answer `template_not_found`; templates come from the same space only. Locks and read-only files apply as to any write. `templates.go` (new), `folder_config.go`, `service.go`, `http.go`, `mcp.go`, `types.go`.
- Site app: Slate Viewer 0.50.0 (New File starts from the folder's default template with its name filled in; New from "template" entries and New Blank File in the Files menu; Folder Properties, General: New files).
- Tests: `TestTemplateSettingsChecked`, `TestResolveTemplate`, `TestStripTemplateKeys`, `TestNewFilesFromTemplates` (inherit, lock, default, numbered names, the person's clock, a clash, missing, form and other-space templates, MCP write), `TestNewFileFromTemplateOverREST`; `TestParseFolderConfig` names the new lockable keys. No schema, grant, configuration or dependency change. Tool schema 0.22.0: write takes `fromTemplate` (`text` is no longer required by the schema; one of the two is), its description names `templates` and `defaultTemplate`, and `restMappings` has `fromTemplate`. See docs/released/release-0.103.0.md.

## 0.102.1 - Fixes for 0.102.0's read confirmations (2026-11-27)

0.102.0 failed its database tests in CI and was never pinned; this is the same release with two fixes.

- A `POST .../acknowledgements` body with no `version` was read as version 0 (a folder that asks for new files) instead of being refused with 400 (`TestAcknowledgementsAgainstDatabase`). The version is now required (`*int`); 0 is still accepted when given. `acknowledgements.go`.
- Confirming a new file stored version 0, which the column's check `metatrash_acknowledgements_version` (version > 0) refuses, so it answered 500 (`TestNewFilesNeedReading`). Rows for a folder that asks for new files now keep version 1 (`rowVersion`); the answers still say version 0, and any row of the file counts as read. No schema change. `reading.go`, `acknowledgements.go`, `submissions.go` (sending a form there).

## 0.102.0 - New files need reading, dashboard cards that list files (2026-11-27)

- **New files need reading** (Dave: a folder option so any new file is marked new, gets the red dot and goes on everyone's list to read and confirm): an acknowledge service may say `"newFiles": true` in a folder without a `publishedVersion`. Each tracked file (by default every `.md` file in the folder and its subfolders, or the service's `files`) that arrives after the setting was turned on is to be read once by everyone in the space: a dot, a count, I Have Read This. Files already there when it was turned on are not asked for (the server finds that commit in the settings file's history, as it does for published versions), a file moved in from elsewhere counts as new, and later edits don't ask again (confirming any text of a file counts). Turning it off and on again asks only for files added after the newest turn-on. A subfolder with its own `publishedVersion` keeps its versions. `newFiles` with `publishedVersion` is refused (one or the other). `GET .../acknowledgements` lists such a folder with `newFiles: true`, version 0, revision the space now, timestamp when it was turned on, and only its new files; `POST` takes version 0 for them; the report counts them too. Sending a form there confirms it, and a dashboard notice refuses them like a published file. `reading.go` (new), `publish.go` (`settingsHistory` split from `publishPoints`; the cache keeps the history), `acknowledgements.go`, `folder_config.go`, `email_in.go`, `dashboard_http.go`, `submissions.go`. mtsync: `policies` says "new files need reading, since …", `ack FILE 0` confirms one, `readers` says "(new file)".
- **Dashboard card source: a pattern** (Dave: a card that lists a folder's files matching a wildcard as links, for a table of contents, links to other dashboards or a list of forms): `source: forms/*.md`, `*.dash.md`, `guides/**/*.md`. `*` is any characters within a name, `?` one, `**` on its own any number of folders; matching ignores case. Every matching file is a row, of any type, with `name`, `file` and `folder`, plus a Markdown file's front matter (so `columns: title` shows titles). Folders' `AGENTS.md` and `.metatrash.json`, and anything under a dot folder, are left out; 5000 rows at most, as for a folder. `show: list` already links each row to its file, so no Slate change is needed. Access is the space's, as for every card: whoever can read the space can open every file it lists. `dashboard_query.go` (`resolveQuerySource` returns the kind; `matchQueryPattern`; `patternRows`).
- Site app: Slate Viewer 0.49.0 (Folder Properties, Publishing: When to ask, As soon as a new file arrives; the reading bar says New in folder).
- Tests: `TestNewFilesFolders` (existing files not asked for, new and moved-in files asked for, edits keep it, off and on again, a published subfolder), `TestNewFilesStatus`, `TestNewFilesSetting`, `TestNewFilesNeedReading` (database: confirm with 0, not 1, edits don't ask again, the report, off and on again, a published subfolder), `TestQueryPatternMatch`, and patterns in `TestDashboardQuery`. No schema, grant, configuration or dependency change; version 0 fits the existing column. Tool schema: write's description names `newFiles`; query's source and the acknowledgements resource describe patterns and version 0. See docs/released/release-0.102.0.md.

## 0.101.0 - Folder order, run an action again, invitation app permission (2026-11-23)

- **Folder order** (`sort` in `.metatrash.json`, Dave: a per-folder option for reverse order): `"z-a"` lists the folder's files and subfolders Z to A, `"a-z"` (or none) A to Z; subfolders come first either way. Only for people: Slate Viewer and the website use it, agents and the API still list by path. Never inherited; lockable (`locked: {"sort": ...}`); a wrong value is refused with `sort is "a-z" ... or "z-a"`. The list answer marks a folder's `.metatrash.json` with `sort` (derived on each snapshot, like `readOnly`), so the Viewer needn't read every settings file; the tool schema's file objects allow it. `folder_config.go`, `folder_files.go`, `git.go`, `types.go`, `api/tool-schema.json`.
- **Run a folder action again** (Dave: after changing an agent's instructions, run them on all the files again; up to 100 files, confirm first): `POST /api/v1/site/spaces/{owner}/{slug}/rerun` `{"folder", "action", "confirm"}`, the website only, a signed-in person with write access. `confirm: false` answers how many files the action covers now, five of their names, who pays and on which model; `confirm: true` queues one job per file. Only whoever pays may: the owner (or someone who acts for them) for an owner's action, the member for their own action, or a person who opted in to an action whoever brings a file pays for (they pay for all of it). Refused for a schedule-only action, over 100 files, while jobs of the action are still waiting or running, and after 10 re-runs a space an hour. A re-run's jobs carry Git's null hash as their commit, which keeps them out of the folder's 20-jobs-an-hour count, and the agent is told the file is being run again and to check what earlier runs left. `rerun.go` (new), `agent_jobs.go`, `agent_runner.go`, `http.go`, `site_api.go`.
- **App permission on a pending invitation** (Dave: set permissions before they accept): a space's Members page can choose what an invited person's connected apps may do (read and write, or read only) on the invitation itself; accepting it starts the membership with that choice. `POST /api/v1/site/account/spaces/{id}/invitation-agent` `{"invitation", "permission"}`, and `invite` takes an optional `permission`; the sharing answer gives each invitation its `agentPermission`. Kept in the new column `metatrash_invitations.agent_permission` (`deploy/account-invitation-permission.sql`, additive, schema stays v25; grant `UPDATE (agent_permission)` on invitations in `account-grants.sql`). Without the column the server works as before and offers no choice (logged once). `invitation_permission.go` (new), `human_memberships.go`, `human_membership_http.go`, `site_account.go`, `account_database.go`, `admin.go`.
- Site app: Slate Viewer 0.48.0 (order in Files, Run Again on All Files, invitation permission) and Slate 0.26.2 (diagrams fit at any page zoom).
- Tests: `TestRerunAction` (ask first, who may, the hour count, the prompt, a member's action, a scheduled one), `TestFolderSort`, `TestDatabaseInvitationPermission` (default, owner only, kept on inviting again, copied on acceptance, fixed once accepted; re-run jobs left out of the hour count in the database); `TestParseFolderConfig` names the new lockable keys. Database: one additive column and grant (above). Tool schema: `sort` on file objects and in write's description. No configuration or dependency change. See docs/released/release-0.101.0.md.

## 0.100.2 - Clearer passkey message, higher example rate limits (2026-11-22)

- **Passkey sign-in message**: when the browser answers `NotAllowedError` to "Sign in with a passkey", the sign-in page said "Cancelled or timed out", but browsers answer the same when the device simply has no passkey for the site (on purpose, so a site can't learn which passkeys exist). It now says no passkey was used, that passkeys made for an old address of the site don't work here, and how to sign in by email and add one (`internal/service/web/passkey.js`). Nothing about the account is revealed (Dave, 2026-11-21).
- **Example rate limits**: `config/spaces.example.json` allowed 120 reads a minute per client per space and 1,200 for the whole server, which one person browsing with dashboards and an agent reaches ("Rate limit reached"). It now has `clientReads` 600, `clientWrites` 120, `spaceReads` 3000, `spaceWrites` 300, and global `reads` 30000, `writes` 3000. Existing servers keep their own spaces.json until changed (Dave, 2026-11-21).
- Site app: Slate Viewer 0.47.2 (no false "save changes?" or conflict prompts, new documents open at the top, last place kept across sign-out, clearer passkey message when confirming it's you).
- No schema, grant, dependency or tool schema change. See docs/released/release-0.100.2.md.

## 0.100.1 - Browser hardening headers (2026-11-22)

- Every answer now carries `Permissions-Policy` (camera, microphone, location, USB, serial, HID, Bluetooth, MIDI, motion sensors and screen capture off; no page uses them, and a form's photo field is a file input, which it doesn't affect) and `Cross-Origin-Opener-Policy: same-origin-allow-popups` (another site's window can't keep a handle on ours; popups we open, such as Paddle's, still work). Both are set in `ServeHTTP` next to `X-Content-Type-Options`. Header graders had marked them missing (Dave, 2026-11-22).
- Tests: `TestWebReadableSpaceAgainstDatabase` checks both headers on a web page. No schema, grant, configuration, dependency or tool schema change.

## 0.100.0 - Extensions can decide what a person may do in a space (2026-11-20)

- **SpaceLevels hook** (`extension.Hooks.SpaceLevels`, `extension.SpaceLevels`; `internal/service/space_levels.go`, new): an extension may decide, for the spaces of some owner accounts, what an account may do in each: `Owners` names those owners, `Spaces` maps a space ID to `read_only` or `read_write`, and a space of theirs missing from it is hidden. For those owners a membership (a personal share) can only lower the extension's level or suspend it, never open a space on its own. Owning a space or acting for its owner (ActsFor) still decides first, SpaceGate is still asked, and a space readable on the web stays readable. Answers are cached for 10 seconds per account; two extensions deciding the same space give the lower level; an error refuses the account the spaces of owners it doesn't own or act for, as unavailable. Without the hook nothing changes. Metatrash's Company edition uses it for an organisation's Access page rows per Microsoft tenant.
- Wherever Core worked out a member's access, it now asks the hook too: the site API (`siteSpaceAccess`), a space's pages and files (`serveOwnedSpace`), apps and Sync (`agentSpaceAccess`, the `spaces` tool), the spaces list on the site and the consent page (`accessibleSpaces`, which also lists spaces the hook opens without a membership), consent and Change spaces (`checkGrantChoice`: consent given through a level alone records no membership, like an owner's), Connected apps (`account_apps.go`) and reviewers (`canWriteSpace`). Not yet: a notice's list of readers (`spaceReaders`) counts members only.
- Tests: `TestSpaceLevelsCombineAndMemberAccess`, `TestSpaceLevelsAgainstDatabase` (a level without a membership opens a space read-only on the site, in the spaces list and through apps; read-write writes; a share lowers it; a share in a space without a level opens nothing; no level hides it again). No schema, grant, configuration, dependency or tool schema change. See docs/released/release-0.100.0.md.

## 0.99.4 - Serves Slate's code colouring (2026-11-19)

- **Code colouring files**: Slate 0.26.0 colours code files and fenced code blocks with CodeMirror's language packs, which it loads on demand from `languages/` next to its `slate.js`. A frontend bundle's `slate/languages/**/*.js` now comes with its `slate.js` (`SetFrontend` in `frontend.go`) and is served at `/assets/languages/...` (`browser.go`); chunk names carry a content hash, so `chunks/` answers are cached for a year. Only a bundle has them, because the chunks use the CodeMirror inside that bundle's `slate.js`; without one (Core's own older embedded Slate, which doesn't ask) the path is 404.
- Site app: Slate 0.26.0 and Slate Viewer 0.46.0 (diagram zoom and full-size view, coloured code files edited and previewed in CodeMirror, coloured fenced code blocks, no Preview button).
- Tests: `TestFrontendEditorIsolation` (served from the bundle only, `.js` only, no `..`, 404 without a bundle). On Windows the database tests that write an accounts.json (`TestDatabaseAdmin*`, export, space rename) wrote the test database config's path unescaped, so a `C:\...` path made invalid JSON ("invalid account configuration"); they escape it now (`testJSONString`). Test-only. No schema, grant, configuration, dependency or tool schema change. See docs/released/release-0.99.4.md.

## 0.99.3 - Optional storage limit per space (2026-11-19)

- **Space storage limits** (Dave: a space should have no size of its own, only the owner's account-wide allowance, with an optional cap per space): an owner can give one of their spaces a limit in Settings → Spaces → (space) → General. A change that adds to a space at or over its limit is refused with 507 `space_limit`, "This space is limited to 2.0 GB by its owner and holds 2.0 GB, so the change doesn't fit…", wherever it comes from (website, apps, Sync, folder actions, GitHub folders, virtual file refreshes); a change that only removes files still goes through. The limit counts what Settings shows the space taking up (its Git repository with every version, plus its virtual files). It is checked in `checkWrite` before the extensions' WriteGate, so on a hosted service the owner's allowance still applies on top. `space_limit.go`.
- Site API: `POST /api/v1/site/account/spaces/{id}/storage-limit` `{"limit": bytes}` (null or 0 removes it; at least 10 MB), owners and those who act for them only; the account answer has `spaceLimits: true` when the server can keep limits, and each space its `limit`.
- **Database**: new column `metatrash_spaces.storage_limit_bytes` from `deploy/account-space-storage-limit.sql` (additive; schema stays v25; an older executable ignores it) and grant `UPDATE (storage_limit_bytes)` in `deploy/account-grants.sql` (run after the column exists). Fresh installations get the column from `account-schema.sql`. Without the column the server starts as before, logs that limits are off, and Settings offers none.
- Per-space ceilings in spaces.json (`maxFiles`, `maxFileBytes`, `maxCurrentTextBytes`, `maxRepositoryBytes`) are unchanged: they protect the server's disk. To let spaces grow up to the owner's allowance, raise `defaults.storage.maxRepositoryBytes` to what the disk can hold.
- Site app: Slate 0.25.0 and Slate Viewer 0.45.0 (code block copy button, nested fences, code spans of any length, clearer "already exists" message, Settings → General, Change Space Help group, storage limit field).
- Windows: creating a space's repository retries its final rename for up to two seconds when Windows answers "Access is denied" (an antivirus scanner or the search indexer briefly holding a file), as mtsync already does. It failed TestSmoke and TestRepositoryBytesCallbacksOutsideLock on the release laptop.
- Tests: `TestCheckSpaceLimit`, `TestSpaceStorageLimitAgainstDatabase` (set, list, refuse over it, remove, a stranger can't). See docs/released/release-0.99.3.md.

## 0.99.2 - Dashboards work for visitors to a space shared on the web (2026-11-19)

- **Signed-out queries** (Dave: the docs space's example dashboards showed errors to visitors): the site API refused every signed-out POST, and a card's query is a POST only to carry its body. `POST /api/v1/site/spaces/{space}/query` now answers a visitor with the same access as reading the space's files, so it works in a space shared on the web (and the public space) and is still refused (401) in a private one. It keeps the site's Origin check; there is no CSRF token to check signed out, and nothing is changed. Signed in, nothing changes (`site_api.go`).
- **Notices for visitors**: `GET .../notices` signed out shows each notice and form as not done instead of 404; acknowledging still needs signing in, now with "Sign in to acknowledge this notice." (`dashboard_http.go`, `noticeStatus` skips the per-person lookups without a person).
- Tests: `TestSiteAPIAgainstDatabase` (signed-out query refused while private, answered once shared on the web, refused from another site or without Origin; notices not done; acknowledging and writing need signing in). No schema, grant, configuration, dependency or tool schema change. See docs/released/release-0.99.2.md.

## 0.99.1 - A space's web address opens on its dashboard; forms file in their own space (2026-11-18)

- **The website opens a space on its home page**: a space's address (`/spaces/owner/space/`, and the public space's) now opens the top folder's `home` setting when that file is there, else `dashboard.md`, else README.md as before (`browser.go` `homePage`, `owned_space_http.go`). 0.99.0 taught only Slate Viewer, so on the website the setting and dashboard.md were ignored. Names match without regard to case.
- **`submitTo` paths, breaking** (Dave's rule): `/owner/space/folder/`, with the leading `/`, is a space (with the same owner, as before); any other path is a folder of the form's own space from the form's folder (`done/`, `reports/done/`, `../done/`), and a path above the top of the space is refused. A form written the old way, `owner/space/folder/`, now files into a folder `owner/space/folder/` beside it: add the leading `/`. `submissions.go` (`formTarget`, `relativeSubmitTo`), `forms.go`; tests' forms updated.
- **docs/dashboards.md** gains a whole example dashboard (a count, a pie, a table and a notice over a CSV file) and the `submitTo` forms.
- Tests: `TestRelativeSubmitTo`; `TestDashboardNoticesAgainstDatabase` also files copies beside the form, in a subfolder, up a folder, in a space by `/owner/space/`, and the old way (now a folder), and checks the home page. No schema, grant, configuration, dependency or tool schema change. See docs/released/release-0.99.1.md.

## 0.99.0 - Dashboards: cards over folders and CSV files, notices, forms without review (2026-11-18)

- **Dashboard queries** (`internal/service/dashboard_query.go`, new): a dashboard card (a ```` ```card ```` fence that Slate 0.24.0 draws) names a source, a folder of Markdown files (each a row, its front matter keys the fields, a filed form copy's answers too) or a CSV file (first line names the fields), and a query: `where` (conditions separated by `;`, the operators of forms' `show-if`, `today` and `@me`), `group`, `measure` (`count`, `sum|avg|min|max FIELD`), `sort`, `limit` (1 to 500), `columns`. Answered from the files at head, so a saved change shows on the next refresh; a source's parsed rows are cached by its files' blobs. Up to 5000 rows per source. Guide: `docs/dashboards.md`.
- **`POST .../query`** on the HTTP API, the account API and the site API (a read, sent as JSON); **MCP tool `query`** on `/mcp` and `/mcp/account` so an agent can check a card before writing it (not offered to folder actions). Tool schema 0.21.0.
- **Notices** (`GET .../notices?paths=`, `POST .../notices {"path", "blob"}`, account and site APIs; `dashboard_http.go`, new): a Markdown file without form fields shown as a card is acknowledged by a person for its current text, kept in `metatrash_acknowledgements` (version 1, no schema change); the GET also says whether the person sent each form (for its current text). Files an acknowledge service tracks still use acknowledgements; agents can't acknowledge.
- **`review: none`** in a form's front matter files copies as `status: complete`: nothing waits for review, and reviewing one is refused (409 `no_review`). Quizzes are always marked. `forms.go`, `submissions.go`, `reviews.go`.
- **Folder setting `home`** (`.metatrash.json`): the `.md` file in that folder it opens on (Slate Viewer 0.44.0; without it a space opens on its root `dashboard.md`, then README.md). Never inherited; lockable. `folder_config.go`.
- **mtsync** `query DASHBOARD QUERY`, `notices FILE...`, `notice FILE BLOB` (`cmd/mtsync/dashboards.go`, new) for Slate Viewer on the desktop.
- **Charts on the website**: `/assets/charts/charts.js` serves Slate 0.24.0's Chart.js module (`internal/service/web/charts/`, embedded), which Slate loads only for a pie, bar or line card; a front-end bundle's `slate/charts/charts.js` wins when it has one (`browser.go`, `frontend.go`). `scripts/build-frontends.ps1` copies Slate's `charts/` to `internal/service/web/charts/` and Slate Viewer's `public/slate/charts/`.
- New tests `TestDashboardQuery`, `TestQueryWhereParse`, `TestFolderHomeSetting`, `TestDashboardNoticesAgainstDatabase` (MariaDB: notices, forms done, `review: none` in the same space, `@me`); tool counts updated. No schema, grant, configuration or dependency change. See docs/released/release-0.99.0.md.

## 0.98.1 - The Spaces page knows when a space needs a plan; signing in goes back to your work (2026-11-17)

- **`createNeeds`** on the site API's account (`GET /api/v1/site/account`, `site_account.go`): when the account has room for a space but the billing gate (`extension.Hooks.SpaceCreateGate`) refuses one with `subscription_required`, `canCreate` is false and `createNeeds` carries the gate's message, so the website offers a plan instead of a Create space form that fails. Only that refusal counts: an unreadable billing state leaves `canCreate` as before. Without a gate nothing changes. Slate Viewer 0.43.0 uses it.
- **After signing in** (`account_http.go` `signedInHome`), a browser that wasn't sent to sign in by a page goes to the site's home (`/`), where the site app reopens the space and document it had open last, or to `/spaces/` on a site without a docs space, instead of Settings → Spaces. Pages that sent the browser to sign in still get it back, and the old `/account` addresses still open Settings. Tests updated (`account_switch_test.go`, `accounts_test.go`, `signin_test.go`, `totp_test.go`; `site_api_test.go` checks both homes).
- `TestBillingGatesAgainstDatabase` checks it with a new account (refused, unreadable billing state, allowed). Example names in README.md, cmd/mtsync/README.md and tests now use `acme` (no behaviour change). No schema, grant, configuration, dependency or tool schema change. See docs/released/release-0.98.1.md.

## 0.98.0 - Modules can add agent tools (2026-11-16)

- **`extension.Hooks.Tools`** (new `extension/tools.go`): a module adds agent tools (name, optional group, description, a shorter description for jobs, JSON Schema, `Call`). Core offers them on the account MCP endpoint (`/mcp/account`; not the anonymous `/mcp`) and to folder actions whose `"tools"` list names them or their group (always opt-in: an action without a `tools` list gets none of them). Core checks each call's arguments against the schema. Names must not clash with Core's tools. `internal/service/extension_tools.go` (new), `extensions.go`, `mcp.go`, `agent_runner.go`, `actions.go`, `runner_tools.go`.
- **`ToolCall.Open`** gives a tool a space's files after Core's own access checks for the caller (an app's connection and its read-only or read-write grant; a job's own space and folder): `Read` takes a snapshot of files with their blobs (virtual files listed without content; limits on count and bytes), and `Apply` makes a set of changes as one commit, refusing all of them with `conflict` if any file changed since its blob, and holding them to locks, write gates, folder files and name rules; `.metatrash.json` and virtual files can't be changed this way. `extension.ToolError` shows the agent a code and message.
- New tests `TestModuleToolRegistration`, `TestModuleToolsInJobs` and `TestModuleToolsOnMCPAgainstDatabase` (MariaDB: listed on `/mcp/account` only, read-only grant refused for Apply, one commit, conflict). No schema, grant, configuration, dependency or tool schema change. Tier: Core (a small hook; Company's isolated compute is its first user). See docs/released/release-0.98.0.md.

## 0.97.2 - Several email addresses in one folder (2026-11-16)

- **A folder can have several email services**, each with its own address and its own allowed and blocked senders, told apart by a new `name` (lowercase letters, digits and hyphens, up to 40): `{"services": [{"type": "email"}, {"type": "email", "name": "alerts", "allow": ["sns.amazonaws.com"]}]}`. Each name may appear once per folder, and at most one service has no name. The unnamed service keeps exactly the address it had (the HMAC input is unchanged without a name), so existing addresses keep working; a named one's tag also covers its name. Slate Viewer 0.42.0 shows each as a Receive email action under Automation. `internal/service/email_in.go`, `folder_config.go`.
- REST resource `email` takes `&name=` (`GET .../email?folder=inbox/&name=alerts`) and answers `{"folder", "name", "address"}`; without a name it gives the unnamed service's address, or the folder's first. `email_http.go`.
- New test `TestSeveralEmailAddresses`; `TestEmailServiceConfig` updated. No schema, grant, configuration, dependency or tool schema change. See docs/released/release-0.97.2.md.

## 0.97.1 - Uploaded pictures get a smaller preview copy (2026-11-15)

- **Picture previews.** Uploading a JPEG, PNG or GIF (`PUT .../content`, which the website's Upload, Slate Viewer and mtsync use) whose longer side is over 1280 pixels, or which is over 512 KB, also stores a smaller copy beside it: `photo.jpg` gets `photo.preview.jpg` (1280 pixels on the longer side, JPEG quality 82; `.preview.png` when the picture has see-through parts). Documents can show the copy instead of the full-size file: `![Site photo](assets/site.preview.jpg)`. The copy is turned the way the photo's Exif orientation says, so it shows the right way up anywhere, and keeps no metadata (no Exif, so no GPS). It is an ordinary virtual file in its own commit after the original's; uploading a new version of the picture makes it again. The upload's answer names it (`"preview": "photos/site.preview.jpg"`). No preview is made from a file already named `*.preview.*`, from a picture over 50 megapixels, or over a file at that name that isn't a virtual file (someone's own note stays); a preview that can't be made leaves the upload as it was. WebP pictures get none yet (Go's standard library can't read them). `internal/service/virtual_preview.go` (new), `virtual_upload.go`, `types.go` (`WriteResult.preview`).
- New tests `TestMakePreview`, `TestOrient`, `TestPreviewPath` and `TestPicturePreviewAgainstDatabase` (MariaDB: upload, preview read back, no preview for small pictures or previews, a note at the preview's name left alone). No schema, grant, configuration, dependency or tool schema change. See docs/released/release-0.97.1.md.

## 0.97.0 - Best matches: search by words, across spaces; folders receive email; sign-in fixes (2026-11-15)

- **`search` with `rank: true`** finds the files that best match the query's words instead of exact lines: words in any order, any case, each matching the start of a word (`refund` finds "Refunds"), best first, each file with its best lines (up to 3, the lines holding most of the words). For agents that don't know the exact wording. `limit` counts files (default 10, at most 50); `prefix` works as usual; `regex`, `context` and `revision` are refused with it. Scoring: each word weighed by how rare it is in the space (BM25's idf), its uses counted with diminishing returns, a bonus when it's in the file's name (more) or folder, and more for files holding more of the words; ties go by path. Scores are worked out from the files' text, so the answer is the same with the search index on or off; the index (0.96.0) only chooses which files to read, plus those whose name or folder matches and those it hasn't caught up with. Exact-line search is unchanged. `internal/service/search_rank.go` (new), `service.go`, `types.go`.
- **Every space at once:** on the account connection (`/mcp/account`), `search` with `space: "*"` and `rank` searches every space the connection may read (read-only ones too), at most 50, four at a time; each file names its `space`, `states` gives each space's snapshot and `skipped` names spaces left out. Each space goes through its usual access check and read limits. The anonymous `/mcp` refuses `*`. `mcp.go`.
- **HTTP API and site API:** `rank=true` on `GET .../search` (`http.go`), so the website can offer the same search; a signed-out visitor can rank a web-readable space (the public space, the docs space) under the usual read limits.
- **Tool schema 0.20.0:** `search` gains `rank`, `space` accepts `*`, and its output may carry `files`, `states` and `skipped` instead of `matches` (only `space` and `truncated` are always there). Clients that don't send `rank` see no change.
- New tests `TestRankedSearch` (index and full scan give the same ranked answer for many queries, limits, a prefix and a file changed since indexing; refused combinations), `TestRankedSearchREST`, `TestBestLines` and `TestRankedSearchAllSpacesAgainstDatabase` (MariaDB: connected spaces only, read-only included, website visitor on public but not private, anonymous `*` refused). No schema, grant or configuration change. See docs/released/release-0.97.0.md.
- **Email service** (`{"type": "email"}` in a folder's `.metatrash.json`, owned spaces; optional `allow`, `block`, `address`, `history`): the folder gets its own address (`<space id>-<HMAC tag>@<domain>`) and every message sent to it becomes one Markdown file with front matter (from, to, subject, date, message_id, thread, reply_to_file, checks), its attachments and the original `.eml` virtual files under `assets/<id>/` (Docling converts PDFs and Word files). Folder actions run on the new file. A reply finds the message it answers anywhere in the space by the `-<id>.md` ending, links to it and loses the quoted history (`"history": "keep"` keeps it). Duplicates (same Message-ID) are filed once. Open to anyone unless `allow` is set; `block` wins; a DMARC fail counts as forged for allow lists; virus or spam verdicts are refused. `internal/service/email_in.go`, `email_parse.go`, `email_file.go`, `folder_config.go`.
- **Mail drop** `POST /email/inbound` (bearer secret, `X-Metatrash-Recipient`, optional `X-Metatrash-Checks`) for one's own mail server; **`extension.EmailReceiver`** for modules (Company's Amazon SES receiver); REST resource **`email`** (`GET .../email?folder=`) gives the owner a folder's address. `accounts.json` gains `email` {enabled, domain, keyFile, secretFile}. `email_http.go`, `accounts.go`, `http.go`, `site_api.go`, `extension/extension.go`.
- New tests `TestEmailServiceConfig`, `TestSenderRules`, `TestParseEmail`, `TestStripQuoted`, `TestReceiveEmail`, `TestEmailInboundHTTP`, `TestEmailConfigSettings`. No schema, grant or dependency change. Guide: `docs/email.md`. See docs/released/release-0.97.0-email.md.

- **The login email's link really signs in from webmail now.** 0.95.31's Continue page reloaded with `location.replace("/login#code=…")`, but that is the address the tab is already on, fragment and all, and a browser treats going to the same address with the same `#fragment` as a jump within the page, not a load. So nothing reloaded: the page stayed on "Continue", and its button (the bare `/login`) led to an empty code card. The Continue page now keeps the fragment in the tab's `sessionStorage` for up to a minute and loads the bare address, which sends the SameSite=Strict cookies; `login.js` on the next page puts the fragment back and signs in as before. Checked in Chromium with a cross-site link and a Strict cookie. Without `sessionStorage` the page still loads and the code is entered by hand. `internal/service/web/login.js`.
- **A sign-in page left open no longer answers with a JSON error.** Its forms carry a token tied to the 20-minute sign-in cookie; once that ran out, sending a form showed `{"error":"forbidden","message":"This form expired…"}`. Now the server shows the sign-in page again (403, a new sign-in cookie, a fresh proof-of-work challenge) with the note "This page had been open a while, so it expired. We’ve refreshed it: please try again.", keeping the address typed and the authenticator or recovery form open; a code form whose code can no longer work asks for a new code. Nothing is sent or signed in, and forms from another site are still refused first (exact `Origin`). Signing out when the session already ended goes to the sign-in page instead of an error. `login.js` also reloads the page when you come back to a tab that has been open more than 15 minutes, so the form usually works the first time. `internal/service/account_http.go` (`renderExpiredLogin`), `web/login.js`; test `TestLoginExpiredPage`.
- Sign-in fixes: no schema, grant or configuration change. See docs/released/release-0.97.0-login.md.

## 0.96.0 - Search index: fast search in large spaces, same results (2026-11-14)

- **Optional search index** (`global.searchIndex` in the spaces configuration; off unless set). The server keeps one Bleve index per space, outside the repositories, and `search` reads only the files that can hold the query instead of every file. The usual line scan still decides every match, so results, order, `limit`, `context`, `prefix` and `ignoreCase` are exactly as before; the MCP tool, the HTTP API and folder actions all gain at once. The index holds words only (Unicode words, lower case, no stemming, no positions, no stored text). A query's first and last words may be parts of longer words (`ogin` in `login`), matched against the space's word list. Regex searches, searches of an older `revision`, queries without a word (`->`) and spaces whose index is closed, opening or full read every file as before. `internal/service/search_index.go`, `edit.go`.
  - **Keeping up:** each file's indexed content is recorded by Git blob (or, for a virtual file, the object its text comes from: Docling's Markdown when Docling converts it, else the pointer's text). A file whose blob differs from what was indexed is always read, so a search never misses a just-saved change, and a background worker (one per server, batches of 4 MB of text) brings the index up to date. Deleted files never show. Restarts keep the indexes; an index of another schema version, or one that won't open, is built again.
  - **Open indexes:** opened in the background on a space's first search (that search reads every file), shared by concurrent searches, closed after `idleMinutes` (default 10) without use, at most `maxOpen` (default 50) at once; a search never waits for one.
  - **Storage:** index folders (`<data>/search/c-<name>` or `o-<id>` by default) are not in Git, exports, storage usage or limits. A deleted space's index is removed.
- **`metatrash search-index status [<space>] [-json]`** and **`metatrash search-index rebuild <space>|-all`**: files indexed, waiting and size per index; ask the running server to build one again. `metatrash check` says whether the index is on. `console/console.go`, `console/help.go`, `internal/service/admin.go`.
- New dependency `github.com/blevesearch/bleve/v2 v2.6.1` (pure Go). New tests `TestSearchIndexMatchesFullScan` (800 random searches equal a full scan), `TestSearchIndexWhileBehind`, `TestSearchIndexRestartRebuildAndStatus`, `TestSearchIndexIdleClose` and `TestSearchIndexConfig`; `METATRASH_TEST_SEARCH_INDEX=1` runs the other tests with the index on. Setup guide: `docs/search-index.md`. No schema, grant or tool schema change. See docs/released/release-0.96.0.md.

## 0.95.31 - The login email's link signs in from webmail (2026-11-14)

- The link in the login email (`/login#code=123456`, 0.95.28) opened from webmail arrives without the SameSite=Strict cookies, so the sign-in page answers with its Continue page, which reloads from this site. That reload went to the bare `/login` and dropped the `#code=` fragment, so the page flashed "Continue" and then showed an empty code card. The Continue page now loads `login.js`, which reloads with the address's fragment kept (`location.replace`); its `<meta refresh>` moved into `<noscript>` so the two can't race. `internal/service/web/login.html`, `web/login.js`; test `TestCrossSiteLinkAndSwitchingAccounts` checks the new page. No server, schema or grant change. See docs/released/release-0.95.31.md.

## 0.95.30 - mtsync: synced folders follow the move too (2026-11-14)

- 0.95.29 moved mtsync's folder list and saved sign-ins from https://metatrash.com to https://collumii.com, but each synced folder also records its server in `.mtsync/state.json`; the service then refused the folder ("already syncs … on https://metatrash.com; use another folder"). `openSyncer` now reads a moved server as its new address (`currentServer`) and saves it back. `cmd/mtsync/sync.go`; test `TestOpenSyncerMovedServer`. No server change. See docs/released/release-0.95.30.md.

## 0.95.29 - After the move to collumii.com: footer lines, mtsync's new address, renaming spaces (2026-11-14)

- **Page footers can have up to three lines** (`footer` in `.metatrash.json`): lines are separated by `\n`; tabs, carriage returns and other control characters are still refused, as is a fourth line (`maxFooterLines`). Slate Viewer 0.39.0 shows each line centred and edits them in a three-line box; older Viewers refuse to save a footer with a line break. Tool schema 0.19.1 says so. `internal/service/folder_config.go`.
- **mtsync talks to https://collumii.com by default**, where the hosted service moved (Company 0.96.44). Folders added for `https://metatrash.com`, a saved sign-in for it and `-server https://metatrash.com` all follow the move (`movedServers`), so existing synced folders keep working without a redirect (a 301 can turn an upload into a read). If the site refuses the old sign-in at the new address, mtsync says to run `mtsync login`, as for an expired one. `cmd/mtsync/main.go`, `registry.go`, `auth.go`.
- **`metatrash spaces rename <owner/slug|id> <new name> [-slug NEW-SLUG]`**: an administrator gives an owned space a new name and, with `-slug`, a new address under the same owner. The space keeps its ID, files, history, members, invitations and app connections. Like a move, the old address keeps leading to it (`metatrash_space_aliases`), so links, synced folders and agents using it still work, and the owner can't create a new space there while it does; renaming back drops that alias. For the docs space it prints the `docsSpace` setting to change. Needs a new grant: run `deploy/account-grants.sql` (`UPDATE (name)` on `metatrash_spaces`) before installing. `internal/service/space_rename.go`, `console/console.go`.
- Folder actions' web requests name the project, not a site, in their User-Agent: `(folder actions; +https://github.com/davezap/metatrash)`.
- New tests `TestRenameSpaceAgainstDatabase` (MariaDB) and `TestCurrentServer`; footer rules in `TestFolderConfigRules`. No schema change; one new grant; tool schema 0.19.1. See docs/released/release-0.95.29.md.

## 0.95.28 - Brands: an edition can name and dress the service (2026-11-13)

- **`extension.Brand`** (new `extension/brand.go`, `Hooks.Brand`): one module may give the service its own name, home page title and description, a wordmark for the sign-in pages, a stylesheet for them and the site's icons. Company uses it for Collumii (Company 0.96.43). Without a brand nothing changes: the service is Metatrash. Two modules that both set one, or a brand with an invalid name or an unsafe wordmark, stop startup. `internal/service/brand.go`.
  - **Where the name changes:** page titles (`Sign in — …`, the app connection and provider return pages, the public space and docs titles, the home page), the fixed text of the sign-in, app connection and provider return pages, every email (subject, text and the `From:` display name; `sendMail` puts the name for "Metatrash", so extensions' mail through `extension.Mailer` follows too) and new authenticator-app entries (`otpauth` issuer and label; entries made before keep their name).
  - **Where it doesn't:** tools and technical names keep theirs: Metatrash Sync, the GitHub app, `X-Metatrash-*` headers, Git trailers, the User-Agent, what agents are told (MCP instructions, `llms.txt` text apart from the docs title) and API error text. A user's own text that says "Metatrash" (a space's name in an email) is renamed too; that's cosmetic.
  - **Wordmark:** trusted inline `<svg>` with a `<title>` and no script, style attribute, event handler, link, image or foreignObject (the sign-in pages' CSP allows none). It replaces the text wordmark at the top of those pages. **`/assets/brand.css`** is the brand's stylesheet, linked after `signin.css` (404 without one). **`/favicon.ico`** and **`/apple-touch-icon.png`** serve the brand's icons when it has them.
- **Link previews** (any instance): every site app page now has Open Graph and X card tags: the site name, the page's title (already its `<title>`) and the home page description. A brand's `ShareImage` (PNG, 1200 by 630, at most 1 MiB) is served as **`/assets/share.png`** and named as `og:image` with a large card; without one the card is the small kind. `internal/service/app_http.go`, `browser.go`.
- **HTML email** (brands only): a brand with a `MailHeader` (trusted markup with inline styles, no script, link, image, form or `url()`) and optional `MailAccent` and `MailBackground` colours gets every email sent as `multipart/alternative`: the same text, plus a simple HTML version (the header, the text's paragraphs escaped with its https addresses as links, the name at the foot). Core alone still sends plain text only. `internal/service/account_mail.go` (`mailHTML`).
- **Login code emails carry a sign-in link** (any instance): `…/login#code=123456` beside the code. The code rides after `#`, so it never reaches the server, its logs or a Referer. On the code page of the browser that asked for it, `login.js` enters the code and sends the form; signed in as someone else, it only fills it in. In any other browser (another device, a mail scanner) the code can't work, as before, and the page says to open the link where the code was asked for or type the code there. The code stays in the email, and nothing is spent by opening the link elsewhere. If the link opens in a new tab, the tab that was waiting for the code hears of it (`BroadcastChannel`, same browser only), checks `/api/v1/site/session` until this browser is signed in as the address it was waiting for, then says "You're signed in" and that it can be closed (the login pages' CSP gains `connect-src 'self'` for that). `account_mail.go` (`loginMailBody`), `account_http.go`, `web/login.js`, `web/login.html`.
- New tests `TestBrandText`, `TestValidBrand`, `TestBrandOneModule`, `TestBrandPagesAndAssets`, `TestBrandMail`, `TestBrandLinkPreviews`, `TestBrandHTMLMail` and `TestLoginMailLink`; `totpURI` takes the issuer. No schema, grants, configuration, tool schema or dependency changes. See docs/released/release-0.95.28.md.

## 0.95.27 - Extensions can send email; shorter console help (2026-11-13)

- A module's `extension.Host` now also implements `extension.Mailer`: `SendMail(ctx, to, subject, body)` sends one plain-text message through the service's own mail settings (accounts.json `smtp*`), the ones sign-in codes use. A module type-asserts its Host to `extension.Mailer`. The subject must be printable ASCII (at most 200 characters); the address is normalised as sign-in addresses are. An error wrapping the new `extension.ErrMailRejected` means the send will never succeed (an invalid or reserved `.invalid` address, a bad subject, or a 5xx answer from the mail server), so an outbox can stop retrying it; any other error may be temporary. Company's launch emails (Company 0.96.38) use it. `internal/service/extensions.go`.
- **Console help is shorter and complete.** `mt help` now lists each top-level command on one line with its subcommands (`users  accounts: list, show, usage, …`), and `mt <command> help` (or `mt help <command>`, `-h`, `--help`) prints that command in full with its arguments; `mt help all` prints every command in full. `mt users` or `mt spaces` without a subcommand shows that command's help instead of everything. A build that adds its own commands registers them with the new `console.AddHelp(console.HelpGroup{…})` (a group with an existing name, such as `users`, adds its subcommands to it) and `console.AddHelpNote`, so Company's billing, launch, orgs and `users comp|uncomp` appear in the same list. `console/help.go`.
- New tests `TestExtensionSendMail`, `TestHelpListsGroupsAndAddedCommands` and `TestEveryCommandHasHelp`. No schema, grants, configuration, tool schema or dependency changes. See docs/released/release-0.95.27.md.

## 0.95.26 - Billing gates: extensions can refuse writes, new spaces and new accounts (2026-11-13)

- Three new extension hooks, for Company billing (release 1 of the seats and billing plan). Each is asked at the one place the thing happens, so every path is covered. A `*server.Error` refusal is answered as it is (say what to do); any other error is logged and refuses as 503 `unavailable`. Without an extension that sets them, nothing changes. `internal/service/billing_gates.go`.
  - `WriteGate(ctx, extension.Write)` before a change is committed to an account-owned space (`commitFilesLocked`, after the new objects are staged): the website, apps (MCP and REST), Sync, folder actions, GitHub folders and refreshed virtual files. `extension.Write` gives `ActorID` (the person, or the account a folder action runs for; empty for a space key or the service itself), `OwnerID`, `SpaceID`, `Bytes` (what the change's new Git objects take up) and `OnlyRemoves` (the change only deletes files). It runs with the space's write lock held, so it must answer quickly. Virtual file bytes (B2) are not included yet.
  - `SpaceCreateGate(ctx, userID)` before a space is created (`createOwnedSpace`: the website and the Connect page).
  - `AdmitAccount(ctx, userID, email)` before a new account is made at a first sign-in with an emailed code (`FindOrCreate`, under the registration lock, with the ID the account will have). A refusal makes no account and is shown on the sign-in page; existing accounts are never asked.
- Folder actions (their `runner.md` entry and their tools), GitHub auto-pull and virtual file refreshes now record the account they act for (`withActor`), which `WriteGate` sees as `ActorID`; signed-in requests use their identity.
- New tests `TestActorOf`, `TestOnlyRemoves`, `TestGateAnswer` and `TestBillingGatesAgainstDatabase`. No schema, grants, configuration, tool schema or dependency changes. See docs/released/release-0.95.26.md.

## 0.95.25 - A page for held-back spaces, a tidier Connect page, repeated Connect presses, and a guarded append (2026-11-11)

- **Held-back spaces in the browser:** a person opening a space an extension holds back (`SpaceGate`, for example a Company organisation pinned to Microsoft tenants) now gets a page in the sign-in look instead of the JSON error: the extension's message, **Sign-in settings** (`/spaces/#settings/security`), **Your spaces**, and a Sign out link to sign in another way. Only page navigations get it (`Sec-Fetch-Mode: navigate`, or an HTML `Accept` without that header); `?raw`, `?format=md`, `?export`, scripts and apps still get the JSON with its code. Same status code (403). `sendGateRefusal` and `wantsPage` in `owned_space_http.go`; the page is the `notice` mode of `web/oauth.html`.
- **Connect an app:** for a new account, "Create your first space" now sits below "Choose spaces", above Connect and Cancel. The Connect and Cancel buttons belong to the consent form through `form="consent-form"`, so Enter still connects.
- **A second press of Connect or Cancel** (a double click, or pressing again while the page is slow) used to land on "This connection request expired", because the first press had used the request up, and the browser showed that page instead of returning to the app. For a minute after a decision, a repeated press from the same browser and session (checked with the form's token) is sent where the first went, with the same answer. Nothing is approved twice; a press after a Cancel still cancels.
- **Signing in to continue a connection** (an emailed code, a passkey, Microsoft) restarts the request's ten minutes, and its cookie's.
- **The expired page** now says that requests also end if Metatrash restarts (they are kept in memory), and that nothing was connected: go back to the app and connect again from there.
- **`append` takes `ifBlob`** (MCP, REST `POST …/append`, folder-action jobs): the text is added only when the file still has that blob, the one from the caller's last read, write or append; otherwise nothing is added and the answer is 409 `conflict` with `currentState`. A missing file never matches. A client that resends an append after a lost answer (a timeout, a retry) can no longer add it twice. Without `ifBlob` nothing changes. It is the base guard patch sync needs before it can send a log's new lines as an append. Tool schema 0.19.0 (`append` gains `ifBlob`; REST body lists it).
- New tests `TestOAuthRepeatedConnectAgainstDatabase` and `TestOAuthRenewPendingAfterSignIn`; `TestSpaceGateAgainstDatabase`, `TestOAuthFirstSpaceSetupAgainstDatabase` and the consent flow test check the new behaviour. No schema, grants, configuration, tool schema or dependency changes. See docs/released/release-0.95.25.md.

## 0.95.24 - Space gates: an extension can hold an owner's spaces back (2026-11-11)

- Extensions can refuse an account the spaces of an owner it isn't itself: `extension.Hooks.SpaceGate(ctx, userID, ownerID) error`. Core asks before a signed-in person or their app opens such a space: the site API (`siteSpaceAccess`), the space's pages, files and `?export` (`serveOwnedSpace`), apps and Sync (`agentSpaceAccess`). A `*server.Error` refusal is answered as it is, so it can say what to do (Company answers 403 `microsoft_sign_in_needed`); any other error refuses as 503 and isn't cached. Owners, acting for an owner (`ActsFor`), membership and web visibility still decide everything else: a gate only takes access away. A space readable on the web stays readable by anyone, read-only for a held-back member. Answers are cached per account and owner for 10 seconds. `internal/service/space_gate.go`.
- Held-back spaces are left out of the `spaces` tool and of the account-wide My Submissions and to-do count (`GET /api/v1/site/submissions`, `GET /api/v1/site/todo`). They stay in the website's space lists, where opening one says why.
- Managing a space as the owner you act for (the sharing page and every action on it) and moving it out (`…/move`) need what opening it needs, so someone held back can't make it readable on the web or take it away. Moving a space into an owner you are held back from is refused too.
- Company organisations (0.96.33) use it so an organisation pinned to Microsoft tenants opens its spaces only to people with a Microsoft sign-in from them in the last 7 days.
- New tests `TestSpaceGateFunc` and `TestSpaceGateAgainstDatabase`. The account-wide lists now read each joined space's owner ID. No schema, grants, configuration or dependency changes; without an extension that sets `SpaceGate`, nothing changes. See docs/released/release-0.95.24.md.

## 0.95.23 - Acting for an owner account, and moving spaces to it (2026-11-10)

- Extensions can name the owner accounts an account may act for: `extension.Hooks.ActsFor(ctx, userID)` returns user IDs. Core treats that account as the owner of those accounts' spaces wherever it asks "is this the owner?": the website (reading, writing, the space page, `GET /api/v1/site/session`), apps (consent with write access, `spaces`, every tool call), forms reviewing, and Settings → Spaces. Company organisations (0.96.32) use it so an organisation's admins run its spaces. Answers are combined across extensions and cached per account for 10 seconds, so a change reaches open sessions and connected apps within that time; an error grants nothing and is not cached. `internal/service/acting_owners.go`.
- Managing a space you act for: the sharing page and every action on it (invite, cancel, suspend, restore, remove, agent permission, visibility, time zone, transfer offer and cancel, delete) run as the space's owner, while rate limits, Confirm it's you and notices stay with the person doing it. Making such a space readable on the web emails that person ("The space … which you manage"), not the owner account.
- `GET /api/v1/site/account` lists the spaces you act for after your own, each with `owner` (the owner account's username) and `space` (owner/slug); they don't count toward your own allowance, and show their storage. App consent pages list them as owned spaces; they don't count as your own for the first-space setup.
- Moving a space between your own account and one you act for: `POST /api/v1/site/account/spaces/{id}/move` with `{"owner": "<username>"}`, after Confirm it's you. There is no offer to accept, since the same person decides for both sides; otherwise it is a transfer: the space keeps its ID, files, history, members, invitations and app connections, its old address keeps leading to it, the new owner's allowance and addresses are checked, and a pending transfer offer is dropped. Moving your own space away leaves you a read-write member; moving it back takes that membership away; an account you act for is never made a member. The mover gets a "A Metatrash space was moved" email. `GET …/account` answers `manages` (the usernames you act for) and the sharing state answers `moveTo` (where this space can go). A transfer offer made while acting for the owner is refused ("Move the space to your own account first"). `internal/service/space_move.go`.
- **Sign-in page, after a provider sign-in no account has linked yet** (Microsoft, from Company): the page is now "Finish signing in with Microsoft". It explains that the first time you confirm your email address with an emailed code, that the code signs you in to your account with that address or creates one if there is none, and that you then link the Microsoft account. That provider's button is no longer offered again (it led back to the same page); a small "Not you? Use another Microsoft account" starts over. The page still doesn't say whether an account exists for the address, so it can't be used to find out who has one. `web/login.html`, `web/signin.css`, `renderLogin`; new test `TestExtensionLoginWaitingPage`.
- Mail is never sent to an address in the reserved `.invalid` domain (RFC 2606), which owner accounts nobody signs in as use.
- Not covered yet: folder actions and GitHub links in such spaces still need the owner account itself, which nobody signs in as.
- New tests `TestActingOwnersFunc`, `TestActingOwnerAgainstDatabase`, `TestMoveSpaceAgainstDatabase` and `TestExtensionLoginWaitingPage`. No schema, grants, configuration or dependency changes; without an extension that sets `ActsFor`, nothing changes. See docs/released/release-0.95.23.md.

## 0.95.22 - My Submissions and the to-do count across all spaces (2026-11-10)

- Two new site API routes for the signed-in person (401 signed out), so the website's account menu and My Submissions cover every space they can open, not only the one in view. `GET /api/v1/site/submissions` lists their receipts from all spaces, newest first (200 rows, as before); `?id=ID` answers one with its text and answers. Each receipt adds `space` (the form's space, owner/slug), `current` (the form's path there now, when they can still open the space and the form is still there, found by its file ID) and `sameForm` (that form's text, or its published text in a published folder, is still the text the answers were given to, from the recorded `template_blob`). Slate Viewer 0.36.0 uses `sameForm` for "Use These Answers". `GET /api/v1/site/todo` answers `total` and, per space with something waiting, `toRead`, `toReview` and `sentBack`, computed as `GET …/acknowledgements` does (reviewing only where they can write); `partial` is set when some spaces were not checked (over 40, or busy). Both open at most 40 spaces, each a read on that space's rate limits. `forms_account.go`; the receipts query (`submissionRows`) now also serves the per-space list.
- The site session answer has `docs` (`/docs/`) when the site has a docs space (`docsSpace` in accounts.json), signed in or not, so Slate Viewer's Change Space can link the documentation now that the home page reopens the last place.
- `TestQuizzesAgainstDatabase` checks the count per space (to review, sent back, nothing from spaces the person can't open) and the account-wide receipts (space, current path, sameForm turning false when the form changes, one receipt with answers, not someone else's); `TestSiteAPIAgainstDatabase` checks the routes, signed out and bad queries, and the session's `docs`. No schema, grants, configuration or dependency changes. See docs/released/release-0.95.22.md.

## 0.95.21 - Approved copies listed for a green tick (2026-11-09)

- `GET …/acknowledgements` also answers `approved` (sorted space paths, always present): the filed copies in the space a reviewer approved (a quiz's: passed), for anyone who can read the space. Slate Viewer 0.35.2 ticks them in the file tree. Read with the same query as `toReview` (`status IN ('submitted', 'approved')` on the `target_space_id` index); copies moved or deleted drop out. mtsync `policies` passes it on, relative to the synced folder.
- `TestQuizzesAgainstDatabase` checks it after approvals; mtsync `TestPoliciesAndAck` checks the folder cut. No schema, grants, configuration or dependency changes. See docs/released/release-0.95.21.md.

## 0.95.20 - Forms waiting for you: copies to review and forms sent back (2026-11-09)

- `GET …/acknowledgements` also answers `toReview` and `toFix` (sorted space paths, always present). `toReview` lists the filed copies in the space whose status is still `submitted` (a quiz's too, while written answers wait for a tick), for a caller who can write to the space, as reviewing needs; others get an empty list. It is shared: once anyone approves, declines or asks for more, the copy leaves everyone's list, and a fixed copy sent again arrives as a new one. `toFix` lists the forms in the space whose newest copy the caller sent was sent back for more information (`needs-info`); sending it again clears it. Both come from `metatrash_form_submissions` on existing indexes; copies moved or deleted from the space drop out. Slate Viewer 0.35.1 marks them with the red dot it gives files to read.
- mtsync `policies` passes both through, relative to the synced folder (`-json`), and lists them in its text answer. Older servers answer neither, which mtsync and Slate Viewer treat as none.
- `TestQuizzesAgainstDatabase` checks both lists through submit, needs-info, resend and approve, and that a read-only member reviews nothing; mtsync `TestPoliciesAndAck` checks the folder cut. No schema, grants, configuration or dependency changes. See docs/released/release-0.95.20.md.

## 0.95.19 - Guided forms: default answers, show-if, auto flow and photo fields (2026-11-09)

- Form fields take `default=`: text, or `@name`, `@email`, `@today` and `@now` (the sender's username, email address, local date and local time). Slate fills defaults in before the person starts; an answer left out of a submission (mtsync, REST, agents' `submit`) takes the default too, so a sent blank stays blank. A multiple choice's default lists its options with `|`. Defaults are checked when the template is read (a choice's default must be one of its options; `@name` only on text fields, `@today` on dates and text, and so on) and again like any answer when the form is sent.
- Fields take `show-if=`: `field` (answered), `!field` (not answered), `field=A|B`, `field!=A`, and `>`, `>=`, `<`, `<=` for numbers, dates (`today` too) and times. It names a field asked before its block. The block is the field's paragraph (to a blank line, heading, list, table or code), or its own line in a list item or table row, with a choice's options; every field in it shares the condition. A question not asked isn't required, its answer is ignored when sent, and the filed copy leaves the block and its answer out. Reviews re-render copies the same way. Quizzes don't mark questions a person wasn't asked.
- Submissions take `now` (HH:MM) beside `today`; without it `@now` uses the space's time zone. mtsync submit sends both. Metatrash Sync's space listing and `mtsync -json whoami` include the person's `email` (other apps' listings don't), and so does the site session, so Slate Viewer can fill in `@email`.
- `autoFlow: true` in a form's front matter (Slate shows its heading sections one at a time) must be true or false; the server checks the whole form as before.
- Photo fields: `{{photo name=… max=N}}` (1 to 10 photos, default 1; `required` means at least one; 20 in a form; not in quizzes; no default; show-if can't name one). The answer is a list of data URLs (`data:image/jpeg;base64,…`) or paths of .jpg/.png pictures in the form's space. The server keeps JPEG and PNG only (10 MB a photo, 40 MB a submission), checks their size, and takes out metadata: a JPEG's Exif and XMP (GPS, camera), IPTC and comments, keeping an Exif of only the orientation; a PNG's text, time and Exif chunks. Each photo is stored as a virtual file at `<submitTo folder>assets/<receipt>-<field>-<n>.jpg` in the same commit as the copy (the review space's virtual files count, as uploads do); the answer becomes the list of those paths, and the copy shows them as pictures. Needs the `agents.downloads` bucket, like other virtual files. A submission's body may now be about 54 MB; the other answers keep their 64 KB. `mtsync submit -photo FIELD=PICTURE` (repeatable) adds pictures; mtsync reads answers up to 64 MB and allows ten minutes to send large ones. `forms_photo.go`.
- Tool schema 0.18.1: `submit`'s answers description mentions defaults, show-if and photos (paths of pictures in the space, or data URLs). New tests: `TestGuidedFormParse`, `TestGuidedFormAnswers`, `TestShowIfHolds`, `TestGuidedFormsAgainstDatabase`, `TestAutoFlowKey`, `TestPhotoFieldParse`, `TestCleanPhoto`, `TestPhotoAnswers`, `TestPhotoFormsAgainstDatabase`, mtsync `TestAddPhotos`. Claude ran the full Go suite with MariaDB in a scratch copy; David runs the release. See docs/released/release-0.95.19.md.

## 0.95.18 - Isolate CI database fixtures between test processes (2026-11-09)

- Recreate only the Linux job's disposable MariaDB service database after the focused action-discovery race/SQL checks and before the full Go suite. Each Go test process chooses a different owned-repository directory; reusing the first process's ready-space rows caused cascading missing-repository failures in the second process.
- Keep both test invocations, runtime-grant schema setup, the additive queue index, and the production missing-repository guard. No runtime, schema definition, dependency, configuration or scheduler-policy change from 0.95.17. Existing tags stay intact; see docs/released/release-0.95.18.md. CI rerun/release remain pending David.

## 0.95.17 - Bounded discovery of independent action jobs (2026-11-09)

- Discover one oldest queued job per eligible space before limiting results. Traverse immutable space IDs with a bounded cursor, two eight-space pages per pass, the existing ten-second pass deadline and a one-second continuation. Preserve per-space `(queued_at, job_id)` ordering; cross-space scheduling rotates instead of prioritising the oldest global job rows. Keep two action jobs globally and one per space.
- Add an additive `(status, space_id, queued_at, job_id)` index, repeatable operator SQL and race/MariaDB regressions for busy backlogs, cursor/wrap, lost claims, errors, cancellation and actual query plans. Existing atomic job claims and single-process lifecycle remain; this is not account-wide fairness, durable leases or multi-process execution. See docs/released/release-0.95.17.md. David runs tests/builds; none run by Codex.

## 0.95.16 - Docling pairing regression fixture recovery (2026-11-09)

- Let the pairing regression observe the existing two-minute background pairing budget plus five seconds of grace, and the configured conversion budget plus its existing 30-second backstop and five seconds of grace. Real Git work must still finish successfully; callback errors fail on the test goroutine instead of appearing as teardown cancellation noise.
- Use the existing valid Word fixture for the DOCX pairing case instead of the invalid `PK word` placeholder. All move, identity, content and keep-in-place assertions remain. No runtime, timeout policy, configuration, schema, dependency or mtsync behavior change. David runs checks; see docs/released/release-0.95.16.md.

## 0.95.15 - Resilient pinned Jsign download for release signing (2026-11-08)

- Fetch Jsign 7.5 from Maven Central first, with GitHub release assets as a fallback. Both use the existing SHA-256 pin. Bound connection/transfer time and retries, verify before using the JAR, fail immediately on a checksum mismatch, and stop publication if neither source works. This addresses repeated GitHub HTTP 504 failures before signing in v0.95.14.
- No runtime, schema, configuration, dependency version or mtsync behavior change. David runs builds/tests, tags and publishes; v0.95.14 is never replaced. See docs/released/release-0.95.15.md.

## 0.95.14 - Optional change-wait lifecycle observer (2026-11-08)

- Add a construction-only `server.Config.ListWaitObserver` composition contract for admitted, saturated and finished change waits, with bounded outcome values and elapsed duration. No identities, space names or credentials are passed. Nil keeps the default behavior; hosted metrics and load policy remain in Company.
- Keep the 256-waiter default, retry advice and authentication/authorization ordering. No schema, configuration, tool-schema or mtsync change. See docs/released/release-0.95.14.md. David runs builds and tests; none run by Codex.

## 0.95.13 - `version` lists every part of the build and its libraries (2026-11-08)

- `metatrash version` (and `mt version`) names each part of the build with its version: Metatrash Core, any application built on Core (it adds itself with the new `console.AddComponents`), the Slate Viewer and Slate front ends with their commits (from the site build's `frontends.json`; `console.SetFrontend` points it at an application's own build), and Go, then the front-end libraries bundled into the site when the build recorded them (David, 2026-11-08).
- `version -all` (or `--all`) also lists the third-party Go libraries compiled in, by name and version, from the binary's build information.
- `version -core` prints only Core's version, as `version` did before: scripts that compare it should use `-core`.
- No database schema, grants, configuration, tool-schema or mtsync change.

## 0.95.12 - Agents may send forms and change actions, where the folder's locks allow (2026-11-08)

- Two new lock levels, beside `agents` and `everyone`, for `locked` and `readOnly` (David, 2026-11-08): `folderAgents` stops only the agents of folder actions (jobs), `connectedAgents` only other agents (assistants connected over MCP, apps, space keys, GitHub pulls). `agents` still stops both. When locks combine, the one that stops more wins; `folderAgents` plus `connectedAgents` counts as `agents`. Refusals name who is locked out.
- `locked` takes two names that are not keys: `fillForms` (who may send the folder's forms) and `takeQuizzes` (who may send its quizzes), at the same levels, inherited with `locked`. `everyone` stops people too.
- Agents may send forms (David, 2026-11-08: the platform, not the model's instructions, is the boundary): `POST .../submissions` no longer refuses agents, and the account MCP endpoint (`/mcp/account`) has a new `submit` tool, `{space, path, answers, resends?, today?}`. The saved form decides where its copy goes, as for a person; the agent needs read access only, and sends as the person it is connected as. The copy gets `submittedVia: "<app> (agent)"` (kept when it is reviewed), and sending it confirms no reading for the person. Refused: where `fillForms` (or `takeQuizzes` for a quiz) stops the agent (403 `locked_form`), and any form with a signature field (403 `person_must_sign`: only a person signs). Reviews and acknowledgements stay person-only.
- Folder action jobs may use `submit` when the action lists it in `tools` (it is never offered otherwise, so existing jobs see the same tools). A job sends forms in its own folder only, as the account that pays for it.
- Actions are governed by locks now (David, 2026-11-08). Before, only a person could add, change or remove actions. Now whoever the folder's locks allow may, for an account: a person or an agent connected as one acts as that account (the owner, or a member for their own actions, as before). A folder action's job acts as the account paying for it. It never changes or removes the action it runs for, and changes no actions when a contributor pays. Space keys and GitHub pulls change none. Jobs may now write `.metatrash.json` files in their folder where the locks allow; `runner.md` stays the runner's.
- Every space starts with default locks in its root `.metatrash.json` (new folders inherit them): `actions`, `publishedVersion`, `readOnly` and `services` are locked for `folderAgents`, and `takeQuizzes` for `agents`. Everything else, filling in forms included, is open until the owner locks it. Spaces made before 0.95.12 get the same locks once, at startup, in one commit. They go in every settings file that doesn't inherit (the root, and folders that left their parent's settings), outside GitHub folders, and keep any lock already set on the same name. A service file (`.metatrash/locks.json`) records that this happened, so a lock the owner lifts later stays lifted.
- Because a lock now applies everywhere, agents can no longer drop `"inherit": true` from a folder's settings. They set up a GitHub folder with `{"inherit": true, "services": [...]}`, and the refusal says so. A new `.metatrash.json` inside a GitHub folder starts from nothing, as a repository file.
- Tool schema 0.18.0: `submit` on the account endpoint; the new lock levels in `readOnly` results and in the write tool's description. No database schema, grants, configuration or mtsync change.
- Core, by the open-core test: it is the lock mechanism and forms every self-hosted instance has. Per-organisation agent policy and audit reports are Enterprise (docs/roadmap-agent-security.md in Company).
- Tests: TestLockLevels, TestLocksByAgentKind, TestJobChangesActions, TestFormLocks, TestDefaultLocksAdded, TestRunnerSubmitTool, TestActionsWhoMayChange; TestAgentSubmitsForms and TestFormSubmissionsAgainstDatabase with MariaDB.

## 0.95.11 - Folder addresses without a slash, safer file names, no sign-in lockout (2026-11-08)

- A folder's site address without its trailing slash (`/spaces/{owner}/{slug}/guides`, `/docs/guides`, `/spaces/public/archive`) answered 404, because the server looked for a file of that name. When no file has that path and a folder does, it now redirects (302) to the address with the slash, keeping the query, which then opens the folder's page as before. Slate Viewer 0.33.0's Copy Address gives folders their slash too (David, 2026-11-08).
- A file always wins: Git, like every file system, can't hold a file and a folder of the same name in one folder, so the redirect can't hide a file. It is temporary (302) because the folder may later be replaced by a file of that name. `?raw` on a folder name is still refused, and a name that is only the start of a folder's name is still not found.
- Core, not Company, by the open-core test: every self-hosted instance serves folder addresses. TestSmoke and TestAppPagesAgainstDatabase cover the redirect, the query, `?raw` and the not-found cases.
- New file and folder names (writes that create a file, moves, uploads, through MCP, REST, the site and mtsync) may not hold characters that change how a name reads without being seen: direction overrides, isolates and marks (U+202A-202E, U+2066-2069, U+200E, U+200F, U+061C; `invoice<U+202E>fdp.exe` shows as `invoiceexe.pdf`), zero-width space, word joiner and invisible operators (U+200B, U+2060-2064), the byte-order mark, soft hyphen, Mongolian vowel separator, Hangul fillers and line/paragraph separators. The refusal is 400 `invalid_request` naming the character. ZWJ and ZWNJ stay allowed (emoji sequences and several scripts need them). Files that already have such names keep them and can still be read, renamed and deleted; GitHub folder pulls mirror the repository's names as they are. mtsync shows the refusal for that file as for any other refused upload. `filenames.NewName`; TestNewName and TestSmoke cover it. Core: a safety check every instance needs (it came from the 2026-11-07 review).
- At the limit of 4,096 browser sessions across all accounts, signing in now ends the session idle longest (by last use) instead of answering 503 `sessions_busy` to everyone until sessions expire. TestSessionLimitEndsIdlest covers it. Core: any instance with enough people reaches the limit.
- No schema, grants, configuration, tool-schema or mtsync change.

## 0.95.10 - Forms: ask the sender for more information (2026-11-08)

- A reviewer can send a form's copy back with `{"status": "needs-info", "note": "..."}` on `POST .../reviews` (the note is required and says what to add or change). Forms only: a quiz is marked, not sent back. The copy's front matter and the sender's receipt show `needs-info` and the note. Core, not Company, by the open-core test (David, 2026-11-07): it completes the review loop a single self-hosted instance already has.
- The sender sends the form again with `"resends": "<receipt id>"` on `POST .../submissions` (mtsync: `submit -resends ID`). The new copy is filed as usual with `resends: <id>` in its front matter, and the old copy becomes `resent`: its file gets `status: resent` and `resentAs: <new id>` in the same commit (when both are in the same review space) and its receipt text and status follow. A copy is sent again once: the server claims it before filing, and gives it back to `needs-info` when filing fails. Refusals: `resends` that is not one of the person's copies of this form (400), a copy that is not `needs-info` (409 `not_needs_info`), a quiz (400). Reviewing a `resent` copy answers 409 `resent`; reviewing the new copy keeps its `resends` line. A reviewer may still approve or decline a `needs-info` copy, after which it can't be sent again.
- mtsync: `submit -resends ID`; `submissions` shows "Needs more information (fix it and send it again with -resends ID)" and "Sent again"; `review` takes `"needs-info"`.
- No schema or grants change: `status` was already VARCHAR(16) and the runtime grant already covers `status` and `text`. No configuration or tool-schema change (forms are REST only). TestQuizzesAgainstDatabase covers asking, the refusals, resending once, the old copy's file and receipt, and reviewing both copies; TestMarkResent the front-matter change; the mtsync tests `-resends` and the new status lines.

## 0.95.9 - Space activity: conversions, agent jobs and who is here (2026-11-07)

- New `activity` call for account spaces (`GET /api/v1/account/spaces/{owner}/{slug}/activity`, and `/api/v1/site/spaces/…/activity` for the site), so a client can show what is happening beyond the files instead of leaving people to wait for files to move (David, 2026-11-07). It answers `{space, docling, items}`; each item has `kind`, `path` (or `folder`), `state`, a `message` for a person and `since`:
  - `conversion`: Docling's queue and pairing, `queued` (with `ahead`), `converting`, `pairing`, `failed` and `retrying` (with the reason and `retryAt`), `kept` (converted but left where it is, with why: the page exists, an `assets/` or GitHub folder, over the converter's size limit, a refused move) for an hour, and `converted` on the new page (with `from`) for 15 minutes.
  - `agent`: folder action jobs from the account database (`queued`, `running`, and `done`, `failed` or `skipped` for 15 minutes after).
  - `presence`: signed-in site pages that send `?viewing=<path>` are listed to the space's other readers for a minute after they last asked, with the file they have open.
- Docling's queue now remembers when each conversion was queued and started and why it failed; pairing reports why it left an upload where it is. Conversions and presence live in memory: a restart forgets them, and each Metatrash process answers for its own.
- TestActivity covers the conversion states, pairing results, agent jobs, presence and the HTTP answer; TestPresenceBoard the presence board; TestDatabaseAgentJobs the new job query with the runtime grants. No schema, grants, configuration, tool-schema or mtsync change.

## 0.95.8 - Uploads become Markdown pages; uploads on the site (2026-11-07)

- Pairing (docs/docling.md): once Docling has converted an upload, the server moves `report.pdf` to `assets/report.pdf` (same file ID and history) and writes `report.md` in its place, starting with an "Open original PDF" link, as Slate Viewer's Convert to Markdown does. The site and Slate Viewer then open the Markdown, and the person may delete the original. Only uploads are paired (David's choice); files stored before stay where they are. Left where they are too: uploads into an `assets/` folder, ones whose `.md` or `assets/` copy exists, refreshing web downloads, files in GitHub folders, files changed before the conversion finished, and moves the folder's locks refuse. After pairing, `report.md` is an ordinary file that a later Docling never rewrites. `agents.docling.pair: false` turns it off; `metatrash check` shows it.
- Word (.docx), PowerPoint (.pptx) and Excel (.xlsx) files are converted and paired too, when the converter names them on its version line (`metatrash-docling 4 … formats pdf,docx,pptx,xlsx`); an older converter is sent PDFs only. Their Markdown comes in one piece, without page markers. Pictures are not converted. Uploads named .pptx or .xlsx get their media types.
- metatrash-docling 4 (deploy/docling/metatrash_docling.py): `convert` takes .pdf, .docx, .pptx and .xlsx files by extension, `serve` takes `format=` on `/convert`. Its version line changes, so PDFs get new Markdown as they are read or uploaded. No new packages: Docling's standard install already reads these formats.
- The site API takes uploads (`PUT /api/v1/site/spaces/…/content`, as on the account REST API) from a signed-in page with its CSRF token, so the website's Files list can take dropped and picked files (Slate Viewer 0.29.0).
- TestDoclingPairing covers the move and page, Word uploads, existing pages, refreshing downloads, assets/ originals, files stored before pairing and pair off; TestDoclingPairable the rules.

## 0.95.7 - Docling converter fixes (2026-11-07)

- Docling Markdown keeps `<`, `>` and `&` as typed. Docling had escaped them as HTML (a `VMS>` prompt read as `VMS&gt;`). The converter's version line changes (`metatrash-docling 3`), so PDFs are converted again as they are read or uploaded.
- `metatrash-docling serve` logs each conversion's size and seconds (or why it failed), for measuring the converter machine.
- deploy/docling/install.sh installs python3.11 with dnf when it is missing (Amazon Linux 2023's python3 is 3.9, too old for Docling).

## 0.95.6 - Docling on a machine of its own (2026-11-07)

- A Docling conversion needs 1-2 GB of memory, more than a small Metatrash server can spare (metatrash.com's staging server has about 1.8 GB). `metatrash-docling serve` now runs the converter as an HTTP service on another machine (one conversion at a time, models loaded once, bearer token, 503 while busy, 422 for a PDF it can't convert), and `agents.docling` takes `url` and `tokenFile` instead of `command` to use it. Metatrash starts even when the converter is down: it learns the converter's version at start and every five minutes and converts nothing until then; unreachable or busy conversions are retried in 15 minutes, failed PDFs in a day. The queue, stored Markdown, reads, search and sweep are unchanged.
- deploy/docling/install-server.sh sets up the converter machine (install.sh, a system user, a token, a hardened systemd unit with MemoryMax=90%); install.sh now builds in /var/tmp, since /tmp is often a small memory disk (it ran out of space on Amazon Linux 2023). docs/docling.md describes both ways.
- TestDoclingRemote covers the version handshake, busy/unreachable retries, an unconvertible PDF, reads of remote Markdown, wrong tokens and the url/tokenFile settings. The service's HTTP layer was checked with a stand-in converter (auth, limits, busy, errors). No schema, grants, tool-schema or mtsync change.

## 0.95.5 - About page home and Docling PDF conversion (2026-11-07)

- The site's home page opens the docs space's `about.md` (the metatrash-com docs space renamed `introduction.md` to `about.md`; `/about` already led there). A docs space that still has only `introduction.md` keeps opening on it, then the space's first note as before. The home page's title is now "Metatrash — where AI agents work together", with a matching description. TestAppHomeAgainstDatabase covers both names and the title.
- Optional Docling conversion for PDF virtual files (docs/docling.md): with `agents.docling` in accounts.json, a bounded background queue (default 1 worker, 600 s, 200 pages, 50 MB, OCR auto) runs `metatrash-docling` (deploy/docling: pinned Docling 2.148.0 in its own virtual environment, offline models, heading hierarchy from bookmarks/numbering/font style, tables, `<!-- page N -->` markers) after each PDF upload, and the first time an older PDF's text is read. The Markdown is stored beside the content as `files/<space>/<sha256>.docling-<converter>.md`; `read` and `search` use it once made (the note says "converted with Docling"; until then pdftotext's text and a note that a better conversion is on its way). Nothing is committed, so history, mtsync, GitHub folders and folder actions see no change. Failed conversions keep pdftotext's text, are logged and retried after a day. The daily sweep removes Markdown of content no commit names; space deletion removes it; it isn't counted as storage. The service checks `metatrash-docling version` at start and `metatrash check` shows the version and limits. Without `agents.docling` nothing changes.
- New tests: TestDoclingConversion (queue, read/search, failure, bucket reuse after restart, sweep), TestDoclingCommand (settings, command line, environment, errors; not on Windows), TestDoclingKey. No schema, grants, tool-schema or mtsync change.

## 0.95.4 - Site icon (2026-11-07)

- Serve a favicon: /favicon.ico (Slate Viewer's app icon, 16-256 px) and /apple-touch-icon.png (256 px), cached for a day. The app page and the sign-in, app connection and GitHub return pages link both; those three pages' Content-Security-Policy adds img-src 'self' so browsers that apply it to icons still load it. TestSlateAndMermaidAssets checks both files. No schema, configuration, tool-schema or mtsync change.

## 0.95.3 - B3 HTTP long-poll capacity and sync backoff (2026-11-07)

- Bound the serial-append integration test's real-Git bursts to four concurrent writes while retaining all twelve writes, unique-line assertions and an exact line-count check. David's laptop rerun had one failure: the twelve-at-once serial burst exhausted a queued operation's existing 30-second deadline. This aligns with the Company composition fixture correction; gated scheduler contract tests retain admission/order coverage. Runtime deadlines, serialization and queue limits are unchanged. The corrected fixture has not been rerun by Codex.

- Add optional spaces.json global.maxListWaiters, defaulting to the existing 256 held requests when omitted/zero, with accepted explicit values 1–65536. The limit is per process and separate from write scheduling. Retain the 25-second wait, cancellation/shutdown wakeups, and immediate ordinary-list fallback when full. Unchanged after= responses that could not wait add optional retryAfterSeconds: 5 and matching Retry-After/no-store headers; changed states and ordinary lists receive no delay advice. Authentication, query validation and rate limits still precede dispatch.
- Have mtsync long polls combine after= with since= for cheap unchanged responses. Probe compatibility once and retain after= without since= on older servers. Honor saturation advice only when the state is unchanged, jitter immediate fallback polling and use bounded exponential/jittered reconnect delays. Existing 429/503 retries now spread attempts and honor both Retry-After forms; cancellation, retry count, token refresh and the permanent virtual_unavailable exception remain. Keep legacy client/server interoperability and current client minimums.
- Add config/default/boundary, saturation/header, unchanged/changed, slot-release, client retry-floor/jitter/cancellation and old-server protocol regressions for David/Actions. No new socket protocol, persistent connection manager, browser changes, schema, grants, dependencies, lockfiles or tool-schema changes. See docs/long-polling.md. Company chooses hosted capacity and validates proxy/resource budgets; no live setting is raised by this release. Core v0.95.3 / Company v0.96.10 instructions are private docs/release-0.96.10.md. Codex has not run tests/builds or established a capacity improvement.

## 0.95.2 - B2 grouped Git reads and bounded folder settings (2026-11-06)

- Make invalid-ingress-policy coverage independent of repository provisioning: construct an empty Service, assert the specific policy error and nil handler, and verify failed validation does not freeze configuration. David's second complete laptop run passed the corrected runner tests but failed this unrelated fixture's temporary-directory rename with Windows "Access is denied" before exercising ingress validation. This removes unnecessary setup from that test; it does not change or claim to fix Windows repository-rename behavior. Corrected ingress coverage remains for David/Actions.

- Fix the agent-runner test harness to wait for the per-space worker to finish recording runner.md, rather than treating terminal job status plus a 50 ms pause as log completion. David's full laptop run passed the new batch/config/snapshot regressions but failed TestRunnerLimitsAndFailures and TestRunnerChoosesAgent while their final log entries were still being written. The helper now checks worker completion without repeated Git reads and allows 30 seconds for the existing recording path. Runtime job/log ordering is unchanged; corrected tests have not been rerun by Codex.

- Stream Git batch stdout directly into validated object bodies, deduplicate requests and limit each request-scoped process to 64 objects. Check exact response order, sizes, types, terminators and trailing bytes; cap stderr at 8 KiB, retain the hardened Git environment and 15-second child timeout, and kill/reap failed reads. The per-object wire ceiling is the larger of 128 MiB and configured file/current-text limits; whole-result memory still follows the requested contents. Search, export and historical virtual-object sweeping share this reader.
- Replace the unbounded parsed folder-settings map with a per-repository LRU bounded at 256 blobs/4 MiB estimated retained storage. Batch cold reads, serialize overlapping cold loads with cancelable admission, preserve invalid-config semantics, bypass oversized retention and return deep copies of nested settings. Derive snapshot folder flags from one config pass and reuse parsed settings in service/published-version checks.
- Batch GitHub-folder .gitignore reads, preserving nested ignore/negation behavior, folder scope, sorted send/skip lists and missing-object failures. Add protocol, binary/empty/multi-batch, cancellation/retry, stderr bound, config eviction/isolation/concurrency and ignore-selection regressions, plus scalar/batch read benchmarks. Together with 0.95.1's snapshot coverage these form one combined validation candidate.
- No schema, grants, configuration, dependencies, lockfiles, tool-schema or frontend change. HEAD/ancestry and authorization freshness remain separate from immutable caches. No persistent Git workers, maintenance, search index or Company scheduling-policy changes. Tests/benchmarks/builds deliberately deferred to David/Actions; no performance claim. Release as new v0.95.2; Company v0.96.9 adoption and combined validation/rollout commands are in private docs/release-0.96.9.md.

## 0.95.1 - Reuse immutable Git snapshots (2026-11-06)

- Cache decoded indexes and revision-derived folder protection/lock flags per repository, with LRU eviction at four revisions or 8 MiB of estimated storage. Coalesce simultaneous loads of a revision; failed and oversized loads are not retained. Return independent maps and virtual/stale metadata to readers and writers.
- Keep HEAD fresh and validate historical ancestry before cache access. Changed-list requests and paired config/action-trigger comparisons reuse one captured HEAD, removing duplicate revision probes while keeping the unchanged-list fast path. Reopened repository handles start cold; permissions and live virtual refresh status are outside this cache.
- Add cache isolation, byte/entry eviction, concurrent load, cancellation, failure retry, HEAD/ancestry/reopen regressions and cold/warm snapshot benchmarks for David/Actions. No schema, grants, configuration, dependencies, lockfiles, frontend or tool-schema change. Existing parsed-config caching is unchanged; batched/persistent Git processes remain future work. Codex has not run tests/builds or measured a speedup. Company adoption and release commands: private docs/release-0.96.8.md (Core v0.95.1 / Company v0.96.8).

## 0.95.0 - Maintained repository quota accounting (2026-11-06)

- Avoid full historical repository walks on warm commits in Core-created plain bare repositories. Keep a separate in-memory quota counter, measure cold/reopened handles, reserve staged bytes before promotion, and account for actual object/ref growth after success. SQL-seeded account usage is reporting only. Quota arithmetic and filesystem summation reject overflow.
- Invalidate accounting on partial promotion/ref failure; restart always scans before admission. Reconcile daily and once before a conservative quota refusal. Reflogs, symbolic refs and unfamiliar repository config keep full-walk admission. Existing scheduler ordering, serial default, file-byte quota definition and 4096-byte admission allowance remain; external maintenance/writers must stop the service.
- Share reconciliation with the account storage meter and keep callbacks outside the accounting mutex. Add focused warm/cold/reopen, quota, partial-move/ref-failure, unsupported-layout, symlink and parallel-space regressions for David/Actions. No schema, grant, configuration, dependency, tool-schema or frontend changes. Tests/builds not run by Codex. Release with new v0.95.0; company v0.96.7 instructions and scripts are in private docs/release-0.96.7.md. Company pin remains pending David's Core commit/release.

## 0.94.3 - Sync regression and scheduler startup cleanup (2026-11-06)

- Fix TestSyncBothWays, which still expected .vscode/settings.json to be refused after 0.94.2 intentionally allowed ordinary dotfiles. Explicitly check that the dotfile uploads, and keep warning-once/local-preservation coverage with a file above the key-connected test space's 64 KiB text limit. The 0.94.2 Linux, Windows and macOS CI failures all reported this stale assertion; the service tests passed.
- Construct/validate the write scheduler before provisioning configured repositories. A failed factory now fails before Git/filesystem setup; any later startup failure closes the constructed scheduler before releasing the data-directory lock. Strengthen factory-error assertions so an unrelated early startup failure cannot masquerade as missing cleanup, and add a deterministic provisioning-failure cleanup/lock-release regression.
- Normal running write policy, schema, dependencies, configuration and tool-schema minimum are unchanged. Release with new v0.94.3; never replace v0.94.2. Company 0.96.6 records the actual new committed Core pin after David releases it. Instructions are in private docs/production-0.96.6.md. David/Actions run tests; Codex has not run them.

## 0.94.2 - Unicode filenames and safe platform sync (2026-11-06)

- Preserve Unicode, spaces, punctuation and case in file/folder names, including PDF uploads, tool-schema paths, folder child settings, dotfiles outside GitHub folders and empty-folder sync. Keep the existing 240 UTF-8 byte/eight-segment limits. Reject invalid UTF-8, control characters, separators, traversal and reserved Git/service/client metadata paths.
- mtsync skips names Windows cannot represent (including device names and trailing dots/spaces) and protects files/folder prefixes that collide by case on a case-insensitive sync root. Skipped files remain untouched on both sides; unrelated files sync and status reports the affected paths. The schema's recommended mtsync minimum becomes 0.94.2: update clients before broad names are created; this metadata does not forcibly stop old running clients.
- Distinguish invalid content paths from malformed query parameters. Add Unicode write/read/move/history, path-boundary, PDF upload/download and platform/collision regressions for David/Actions. No schema, configuration or dependency migration. Pair with Slate Viewer 0.27.3 to preserve names in creation/rename dialogs. Company release instructions are in private `docs/release-core-0.94.2.md`. Tests/builds not run by Codex.

## 0.94.1 - Composable HTTP ingress limits (2026-11-05)

- Add optional constructor-only `server.Config.IngressLimits`, copied and validated before serving. Nil retains 2,400 global and 240 per-client-IP requests per minute; both configured values must be positive and the client limit cannot exceed global. Admission still covers every route and uses the existing atomic limiter and retryable 429 response.
- Keep application policies outside Core. Standalone and existing compositions retain their defaults; no JSON setting, schema, dependency or frontend change. Add regression coverage for defaults, validation, independent global/client enforcement and copied policy. David/Actions run tests; company release instructions are in private `docs/release-0.96.3.md`.

## 0.94.0 - Pluggable write scheduling, serial by default (2026-11-05)

- Add the trusted build-time `extension.WriteScheduler` contract and optional `server.Config.WriteScheduler` factory. Core keeps a bounded, single-worker FIFO queue by default; it contains no concurrent scheduling policy, account budgets, concurrency JSON settings or write-scheduler metrics. The existing `spaces.json` maxQueuedWrites remains unchanged. Queue saturation from an implementation maps to retryable HTTP 503 queue_full.
- Supply stable repository and owner-group keys for mutations, GitHub commits/baselines, form filing/reviews, provisioning and usage measurement. Provisioning uses the future repository path; changing an owner does not change the space key. Account-wide creation/transfer constraints remain in database transactions.
- Keep generic lifecycle safety in Core: retirement blocks stale/pending writes, joins the running write without queue admission, and retains the closed handle on timeout to prevent unsafe purge. Shutdown and failed startup close the selected scheduler before releasing storage or closing the database. Implementations must preserve per-space FIFO, join active callbacks and be owned per server.
- Add serial-default, composition, lifecycle, error-mapping and source-boundary regression coverage for David/CI. No schema, grants, dependencies, tool schema, frontend or Core configuration changes. No tests/builds run by Codex. Application-specific scheduling is supplied by the composing application; company staging instructions remain in the private repository.

## 0.93.1 - Cheap unchanged change checks (2026-11-04)

- REST and site API lists with `since=` now check the current Git revision first. When it matches, return the existing empty changes response without loading either file index, folder settings or blob contents. Changed/unknown states keep the existing diff/ancestry path; authentication, quotas, validation and long-poll waiting remain in place. Ordinary listings and `after=` without `since=` retain their file-list response.
- Add rate-limited, aggregate journal counters for revision probes, unchanged responses, diff fallbacks, probe failures and cumulative probe time. No new endpoint or configuration. Add focused regression coverage and an old-path/new-path benchmark for David to run; no tests or benchmarks run by Codex.
- No schema, grants, dependencies, configuration, tool schema or frontend changes. mtsync's minimum server version remains 0.61.0. Company release instructions are in the private `metatrash.com` repository, `docs/release-0.95.8.md`; company must pin the committed Core revision before building.

## 0.93.0 - Yearly billing (2026-11-02)

Schema v25 and a new grant (apply `deploy/account-schema-v25.sql` and `deploy/account-grants.sql` before the new binary starts). New optional `planYearlyPriceId` and `storageYearlyPriceId` in `accounts.json`'s `paddle` part, both or neither (see Pricing and checkout in docs/deployment.md). Tool-schema unchanged; mtsync's `minVersion` stays 0.61.0. Release it together with a new Slate Viewer website build (run `scripts/build-frontends.ps1`): Slate Viewer 0.27.0. CI applies schema v25 (copy `.github/workflows/ci.yml` by hand).

- **Yearly plan**: US$100 a year (NZ$100, A$150, £100, €100, C$140: ten times each monthly price, "2 months free"), with the same 30-day card trial. Extra storage on a yearly plan is US$10 per GB a year. The prices are in the Paddle catalog, sandbox and live (IDs in docs/release-0.93.0.md).
- **Pricing page**: a Monthly / Yearly switch when the server has yearly prices. Paddle previews both cycles at once, so switching shows the other price straight away; Start free trial opens the checkout with the chosen plan price. Without yearly prices the page is as before.
- **The server follows either plan price**: a subscription is a Personal plan whichever plan price it has, and its billing cycle is stored (`billing_interval`, from Paddle's `billing_cycle`, else from the plan price). Extra storage is counted at either storage price.
- **Extra storage follows the cycle**: Settings adds storage at the storage price matching the subscription's cycle, because Paddle bills every item of a subscription on one cycle. A yearly subscription on a server without yearly prices is told storage can't be changed yet. The storage preview says `interval`, so Settings shows "a year" and "the rest of this year".
- `GET /api/v1/site/account`'s `billing` has `interval` (`month` or `year`); Settings → Billing says "billed yearly" and "Paddle charges the first year". `mt billing show` has a Billed line, and the console's billing list carries the interval.
- Tested against MariaDB (full run): yearly subscriptions stored and shown as yearly, storage added to one at the yearly storage price with the yearly plan kept, the interval in Settings, the preview and the console, and the configuration checks (both yearly prices or neither, all four different). Browser-checked with the Viewer website build against a stand-in Paddle: the switch, both cycles' prices and wording, the checkout opening with the yearly price, desktop and phone width.

## 0.92.1 - Storage hints, CI schema, Viewer change notes (2026-11-02)

No schema, grant or `accounts.json` change; tool-schema unchanged; mtsync's `minVersion` stays 0.61.0. Release it together with a new Slate Viewer website build (run `scripts/build-frontends.ps1`): Slate Viewer 0.26.1.

- **Settings → Billing → Storage** says why extra storage can't be changed instead of showing nothing: a comped plan, a payment past due, a paused subscription, or a server without a Paddle API key (Viewer 0.26.1).
- **CI**: `ci.yml` applied schema v24 but recorded the database as v23, so every database test failed in 0.91.0 and 0.92.0 CI (`account schema v24/migration is not ready`). It now records v24. (Copy `.github/workflows/ci.yml` by hand.)
- **mtsync test**: `TestLoopUploadsLocalSaves` missed its time on GitHub's Windows and macOS machines twice. It now waits up to 30 s and prints mtsync's own log when it fails or is slow, to find out why; it passes in well under a second on Linux.
- Slate Viewer 0.26.1 also fixes Check for Updates' change notes, which broke when the docs became the site app in 0.87.0: it reads the change-logs folder's `llms.txt` and each note's `?format=md`, which this server already serves.

## 0.92.0 - Extra storage from Settings (2026-11-02)

No schema, grant or `accounts.json` change; tool-schema unchanged; mtsync's `minVersion` stays 0.61.0. The Paddle API key now also needs **Subscriptions: write** (see Pricing and checkout in docs/deployment.md); without it Settings says the server's key can't change subscriptions. Release it together with a new Slate Viewer website build (run `scripts/build-frontends.ps1`): Slate Viewer 0.26.0 has the new Storage part of Settings → Billing. Phase 3 of the payment rollout (`business/payment-rollout-plan.md`), last part. Still test mode, and nothing is limited yet.

- **Settings → Billing → Storage** shows what the spaces use against the allowance, with a bar, and changes the extra storage in 1 GB steps, from what the spaces already need up to 100 GB (the Paddle price's limit). **Check the price** asks Paddle what the change costs before anything happens, in the subscriber's own currency with tax: what is charged now for the rest of the month and the monthly amount from the next bill. The change itself needs a sign-in or confirmation within the last 10 minutes.
- **`POST /api/v1/site/account/billing/storage`** `{"storageGb": n, "preview": true}` answers Paddle's preview (`PATCH /subscriptions/{id}/preview`) as `preview` (`now`, `next`, `nextAt`, `monthly`, amounts in the currency's smallest unit), and `{"storageGb": n}` makes the change (`PATCH /subscriptions/{id}`). The server reads the subscription's items from Paddle first and sends them all back with only the storage item changed (Paddle removes any item left out); 0 removes the storage item. The new state is stored straight away, and the webhook that follows finds it applied.
- **Billing**: an active subscription is prorated and charged (or credited, for a reduction) at once (`prorated_immediately`), and a failed payment leaves it unchanged (`on_payment_failure: prevent_change`). During the free trial Paddle allows no billing for item changes, so a trialing subscription is changed with `do_not_bill`: the extra storage is free until the trial ends and then billed with the plan. Paddle's preview accepts adding the storage item to a trialing subscription, but its error text says items can't be added or removed in a trial; if the real change is refused, Settings says to try again after the trial (Dave's sandbox check below).
- **Refused**: below what the spaces use (`at least N GB extra`), when what they use can't be measured (reductions only), a comped account, a payment past due or a paused subscription (with what to do instead), no subscription (404), and Paddle errors, each with its own message. 30 requests per 10 minutes per account.
- `GET /api/v1/site/account`'s `billing` has `storageChange`, `storageMinGb` and `storageMaxGb`.
- Tested against MariaDB (full run): the preview without a recent sign-in, the change needing one, the items and proration mode sent to Paddle (plan kept, storage set or removed, `do_not_bill` while trialing), a declined payment changing nothing, out-of-range and malformed amounts, no subscription, Settings' new fields, the least storage for a given usage, and each Paddle refusal's message. Browser-checked with the Viewer website build against a stand-in Paddle API: the usage bar, the stepper, the price shown before the change, the change for an active subscriber, the trial wording at phone width in dark, and Confirm it's you when the sign-in is older than 10 minutes. Not yet checked against Paddle itself: Dave's sandbox test after deploy.

## 0.91.0 - Billing state from Paddle (2026-11-02)

Schema v24 and new grants (apply `deploy/account-schema-v24.sql` and `deploy/account-grants.sql` before the new binary starts). New optional `webhookSecretFile` and `apiKeyFile` in `accounts.json`'s `paddle` part (see Pricing and checkout in docs/deployment.md). Tool-schema unchanged; mtsync's `minVersion` stays 0.61.0. Release it together with a new Slate Viewer website build (run `scripts/build-frontends.ps1`): Slate Viewer 0.25.0 has Settings → Billing. Phase 3 of the payment rollout (`business/payment-rollout-plan.md`), second part. Still test mode, and nothing is limited yet.

- **`POST /paddle/webhook`** takes Paddle's events. Each is checked against the `Paddle-Signature` header (HMAC-SHA256 with the notification destination's secret key, more than one signature allowed while a secret is rotated, at most 5 minutes old), then applied once: the event ID goes into the new table `metatrash_paddle_events` in the same transaction, so a repeat delivery answers `duplicate`. A database failure answers 503 so Paddle tries again; events with no use here are recorded as `ignored` and answered 200.
- **Billing state**: one row per account in the new table `metatrash_subscriptions` (Paddle customer and subscription IDs, status, extra storage in GB, trial end, current period end, next bill, scheduled cancel or pause, cancelled at). An older description of a subscription never replaces a newer one (Paddle's `updated_at`), whatever order events arrive in. When an account has a live subscription, a second one being cancelled is ignored; a second live one replaces it and is logged, since Paddle still bills the first.
- **Whose subscription**: the account in the checkout's custom data (`metatrash_user_id`), then the account already holding that subscription, then the one holding that Paddle customer (a subscription started from Paddle's portal). If none, the event is recorded as `unlinked` and nothing changes. A `transaction.completed` naming an account whose subscription event never arrived reads the subscription from Paddle (with an API key).
- **The entitlement module** (`entitlement(user)`): plan `free`, `trial`, `individual` or `comped`, status `active`, `past_due`, `read_only` (paused) or `cancelled`, storage allowance (1 GB with any plan plus the extra storage bought, none on free) and trial end. Every later check asks it; nothing does yet (phase 4 gates writing and new spaces on it).
- **Comped accounts**: `metatrash_users.comped_at`. A comped account is a full subscriber with no charge.
- **Daily check**: with `apiKeyFile`, every subscription not cancelled more than 30 days ago is read from Paddle again 10 minutes after start and every 24 hours after, and applied like an event. Event records older than 90 days are removed.
- **Settings → Billing** (`GET /api/v1/site/account` has `billing`): the plan, trial end and first charge date, renewal, a scheduled cancellation, a failed payment, the storage allowance against what the spaces use, a Start your free trial button for an account without a plan, and **Manage subscription**, which opens Paddle's customer portal (`POST /api/v1/site/account/billing/portal`, an authenticated portal session made on request and never stored; it needs a sign-in or confirmation within the last 10 minutes). The pricing page offers Manage your plan instead of a second checkout to someone who already has one.
- **Console**: `metatrash users comp <who>`, `metatrash users uncomp <who>`, `metatrash billing show [<who>] [-json]` (every account with a plan or a subscription, or one) and `metatrash billing events [-outcome unlinked] [-json]`. `users show` prints the plan.
- An account removed for good loses its subscription row and its comp. (Cancelling the subscription with the account is phase 4.)
- Tested against MariaDB (full run): signatures (good, rotated, wrong secret, other body, too old or new, missing parts), the entitlement for each status, Paddle's subscription payload, the webhook signed and unsigned, applied once, an older description arriving late, unlinked and unknown accounts, a missed subscription event recovered from the completed transaction, a second subscription for the same customer, the daily check catching a missed cancellation, the API calls carrying the key and `Paddle-Version`, the portal needing a recent sign-in, Settings and the pricing page, and comping from the console. Browser-checked with the Viewer website build: Settings → Billing for a trial and a free account, in light and dark and at phone width, Manage subscription asking to confirm it's you, and the pricing page for a subscriber. Not yet checked against Paddle itself: Dave's sandbox test after deploy.

## 0.90.1 - Sign in before the trial checkout (2026-11-02)

No schema, grant or `accounts.json` change; tool-schema unchanged; mtsync's `minVersion` stays 0.61.0. Release it together with a new Slate Viewer website build (run `scripts/build-frontends.ps1`): Slate Viewer 0.24.1 has the new button.

- **Start free trial needs an account.** Signed out, the button goes to **`/pricing/start`**, which sends the browser to sign in and remembers where it was going. Existing people sign in; new people make their account there with the email code. Signing in comes back to `/pricing?start=trial`, which opens the checkout by itself with the email filled in and the account ID in the custom data. Before, a signed-out checkout made a Paddle subscription that belonged to no account (Dave found it testing 0.90.0). Signed in, `/pricing/start` goes straight to the checkout.
- **The prices stay public**: `/pricing` and `/checkout` show everything signed out; only starting the trial asks to sign in (Dave, 2026-11-02).
- **Arriving from another site** (a search result, an email, Paddle's payment link), the browser holds back the SameSite=Strict session cookie, so a signed-in visitor looked signed out. The pricing pages now reload once from this site when no session cookie came with a cross-site request (`Sec-Fetch-Site: cross-site`), as `/login` does; the reload is same-site, so it cannot loop, and `?_ptxn=` survives it.
- Tested against MariaDB (full run): `/pricing/start` signed out (303 to `/login`, return cookie set) and signed in (303 to `/pricing?start=trial`), signing in coming back to it, `start` only for a signed-in `?start=trial`, and the cross-site reload. Browser-checked with a stand-in for Paddle.js: the signed-out button and note, and the checkout opening by itself after sign-in with `?start=trial` taken out of the address.

## 0.90.0 - Pricing and checkout, in test mode (2026-11-02)

No schema or grant change; tool-schema unchanged; mtsync's `minVersion` stays 0.61.0. New optional `paddle` part in `accounts.json` (see Pricing and checkout in docs/deployment.md). Release it together with a new Slate Viewer website build (run `scripts/build-frontends.ps1 -Install`, since the Viewer has a new npm package): Slate Viewer 0.24.0 has the pages. Phase 3 of the payment rollout (`business/payment-rollout-plan.md`), first part: there is no billing state yet, no webhooks and nothing is limited.

- **`/pricing`** shows the Personal plan and the extra storage (1 GB) add-on with prices from Paddle (`Paddle.PricePreview`), exactly as Paddle formats them for the visitor's country and currency, tax included where Paddle collects it. The page does no price arithmetic and no formatting of its own.
- **Start free trial** opens Paddle's one-page checkout in an overlay (`Paddle.Checkout.open`, `displayMode: overlay`, `variant: one-page`) for the plan alone: Paddle refuses a checkout that mixes a price with a trial and one without, and the trial already includes 1 GB, so storage is bought later (Dave, 2026-11-02). A completed checkout goes to **`/welcome`**. The signed-in person's email is filled in, and their account ID goes into the checkout's custom data (`metatrash_user_id`) for phase 3's webhooks.
- **`/checkout`** is the same page, set in Paddle as the default payment link: a link Paddle makes for a transaction (`/checkout?_ptxn=txn_...`) opens that checkout there.
- **Country**: Cloudflare's `CF-IPCountry` header picks the prices when it names a country; without it (or with `XX` or `T1`) no country is passed and Paddle finds it from the visitor's IP address. Checkout asks for the country again, and that decides tax and currency.
- **Configuration**: `"paddle": {"enabled": true, "environment": "sandbox" | "production", "clientToken": "test_..." | "live_...", "planPriceId": "pri_...", "storagePriceId": "pri_..."}`. Nothing has a default: a missing environment, a token for the other environment (or an API key), or a malformed price ID stops the service at startup. Without the part, or with `"enabled": false`, the three pages answer 404. The client-side token is public by design; the Paddle API key is not used by the server and never belongs in `accounts.json` or the page.
- **The pages** are the Viewer website build's second entry (`src/pricing.ts`), served with their settings in `<meta name="metatrash-pricing">`. Their CSP allows Paddle.js (`script-src https://cdn.paddle.com`, `frame-src`/`connect-src https://*.paddle.com`, inline styles); the app page's stricter CSP is unchanged. `/pricing` is indexable, `/checkout` and `/welcome` are `noindex`. In the sandbox the page shows a Test mode badge.
- **Legal links for Paddle's website review**: the sign-in, app connection and GitHub/Microsoft return pages link Refunds (`/docs/legal/refunds.md`) next to Privacy and Terms when there is a docs space, and the pricing pages have Terms, Privacy, Refunds and About at the bottom. The refund policy itself is a page of the docs space.
- The app page now finds its script by name in the build's manifest (`src/main.ts`) and collects the stylesheets of chunks it shares with the pricing page.
- Tested against MariaDB (full run): the settings' rules, the country header, the manifest with two entries, and the pages signed out and signed in (email, account ID, `noindex`, CSP, 404 when off, 405 for POST). Browser-checked against a local server with a stand-in for Paddle.js (the cloud sandbox cannot reach Paddle's CDN): prices shown from the preview, the checkout opened with the right settings and items and no country when Cloudflare names none, `/welcome`, in light and dark and at phone width. Not yet checked against Paddle itself: Dave's end-to-end sandbox test after deploy.

## 0.89.0 - Measuring storage (2026-11-02)

Schema v23 and new grants (apply `deploy/account-schema-v23.sql` and `deploy/account-grants.sql` before the new binary starts). No `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Release it together with a new Slate Viewer website build (run `scripts/build-frontends.ps1`): Slate Viewer 0.23.0 shows the numbers in Settings. Phase 1 of the payment rollout (`business/payment-rollout-plan.md`): nothing is limited yet.

- **Each owned space is measured**: its Git repository on disk (every version of every text file, so history counts) plus the unique objects under `files/<space ID>/` in the space-files bucket (every kept version of its virtual files). An account's total is the sum of the ready spaces it owns; spaces shared with you count for their owners. Deleted spaces waiting to be purged are counted apart and not in the total.
- **Kept up to date cheaply**: a commit already knows the repository's size, so it adds what it moved in; storing a virtual file adds its object once (the same content twice counts once), and the daily sweep takes off what it removes. Numbers are written to the new table `metatrash_space_usage` a few seconds after a change, and everything is measured in full when the service starts and every 24 hours after.
- **Settings → Spaces shows them**: each space's size next to it (with Git and files in its tooltip), and a Storage section with the account's total, how much is text with its history and how much is files, deleted spaces still counted, when it was measured, and a note that history counts and deleting a file may not free any space. The site API's `GET /api/v1/site/account` has `storage` and a `usage` on each owned space.
- **New console commands**: `mt users usage [<who>] [-json]` (accounts by storage, largest first) and `mt spaces usage [<who>] [-json]` (owned spaces, or one account's, with Git, files, objects and when each was measured).
- A purged space's usage row is deleted with it.
- Tested against MariaDB (full run, and `-race` on the storage, delete and owned-space tests): a write's size matches a walk of the repository, objects count once and only after the first listing, the sweep takes off what it removes, a full measurement agrees with the running count, and the database row, Settings JSON and console views match; a deleted space counts apart and its row goes at purge. Browser-checked with the Viewer website build against a local server: Settings → Spaces in light and dark and at phone width.

## 0.88.0 - A page footer for folders (2026-11-02)

No schema, grant or `accounts.json` change; tool-schema 0.17.4 (the write tool's description names `footer`); mtsync's `minVersion` stays 0.61.0. Release it together with a new Slate Viewer website build (run `scripts/build-frontends.ps1`): Slate Viewer 0.22.0 draws the footer and edits it in Properties.

- **New `.metatrash.json` key `footer`**: one line of Markdown the website shows centred below a rule at the bottom of every page of the folder and the folders under it, for example `":metatrash: is a ⚡[Zaptronics](https://zaptronics.co.nz/) product"`. A page uses the footer of the nearest folder at or above it that sets one, whether or not folders inherit; `""` turns it off from that folder down. Lockable like any key.
- **Checked like the other keys**: at most 500 characters on one line (no line breaks, tabs or control characters), no HTML (no `<` or `>`), and links only to `https://` or `mailto:` addresses or to pages of this site starting with `/` (such as `/docs/about.md`), so a link reads the same from every folder. A refusal says which rule.
- **Drawn by the site app, not the server**: Slate Viewer reads the folders' settings and draws links, `**bold**`, `*italic*` and `` `code` `` as page elements, never as HTML, so the CSP and Slate's no-attribute rule for HTML stay as they were. `:metatrash:` is the Metatrash wordmark as on the sign-in page. The footer is never put in the files: `?format=md`, exports and `llms.txt` don't carry it.
- Slate Viewer 0.22.0 also fixes the address bar keeping another file's address when you go back to the page you first opened.
- Tested: the key's rules (unit tests, `go vet`). Browser-checked with the Viewer website build against a stand-in site API: the footer on a page, in a subfolder, turned off with `""` below it, light and dark, phone width, its site link opening in place, its web link opening a new tab, and printing.

## 0.87.0 - The app at the spaces' own addresses (2026-11-01)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Release it together with a new Slate Viewer website build (run `scripts/build-frontends.ps1`): the Viewer source changed too.

- **The site app moved from `/app/...` to the spaces' own addresses**: `/spaces/{owner}/{slug}/[path]`, `/spaces/public/[path]`, and `/docs/[path]` for the docs space. The address bar, Copy Address, links between spaces and Settings (`/spaces/#settings/...`) all use them. `/spaces` on its own opens the public space.
- **`/docs/...` links open in the app**: a link to `/docs/...` from a page in any space opens that page of the docs space in place (in the docs space itself it just opens the file); before, it went to the old plain pages. Links to another space open that space's page.
- **The old site pages are gone**: the server-rendered file pages and their files (`web/page.html`, `style.css`, `activity.js`, `copy.js`, `document.js`) are deleted, with the code that built their file trees. `/about` goes to `/docs/about.md` (or the public space when there is no docs space).
- **Old `/app/...` links still work**: they redirect permanently (301) to the new address, keeping the query; ones into the docs space go to `/docs/...`. `/app/assets/` still serves the app's own files.
- **Agents, search engines and no-JavaScript readers still get the text** from the same addresses: `?format=md`, `Accept: text/markdown`, `?raw`, `?export`, folder Markdown, `llms.txt` and HEAD are unchanged. Each app page names its Markdown with `<link rel="alternate" type="text/markdown">` and a no-JavaScript link to it; private and non-indexable pages carry `noindex`.
- Emails, sign-in returns and redirects that pointed at `/app/#settings` now point at `/spaces/#settings`.
- Tested against MariaDB (full run). Browser-checked against a local server: the home page, relative and `/docs/` links, a link from a private space to `/docs/`, a link to the public space, old `/app/` addresses, `/spaces`, Settings and `/account`.

## 0.86.0 - A new sign-in page (2026-11-01)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. No new website build is needed.

- **The sign-in page is a page of its own in the app's look**: a card in the middle of the page with Slate Viewer's colours, in the theme you chose in the app (light, dark or paper), or your system's light or dark setting if you haven't chosen one. The site header and the green home-page style are gone from it.
- **The buttons have moved**: Sign in with a passkey and Sign in with Microsoft come first, as one-tap buttons with their icons, then "or use your email" and the email form with Email me a code as the main button. The authenticator app and recovery codes are under Other ways to sign in at the bottom. After a code is sent, the code box is large and centred, with Send a new code and Try another way below it.
- **The app connection (OAuth consent) page and the GitHub and Microsoft return pages have the same look**: the app asking to connect in a highlighted box, the spaces in a list with each one's access on the right, and Cancel and Connect at the bottom right (Connect stays the button Enter presses).
- New assets: `/assets/signin.css` (these pages' styles, with the Viewer's colour tokens) and `/assets/theme.js` (reads the app's saved theme before the page paints). These pages' CSP now allows `script-src 'self'` for it. `style.css` is unchanged and still styles the home, about and plain space pages.
- Tested against MariaDB (every sign-in, consent and return test passes unchanged in what they check). Browser-checked against a local server: sign-in, the code page, the consent page signed in and signed out, and a Microsoft return, each in light, dark and paper, on desktop and phone width.

## 0.85.0 - Settings shows counts (2026-11-01)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. No server code change: release it together with a new Slate Viewer website build (run `scripts/build-frontends.ps1` before committing).

- **Pages that list things show how many, on the right of the side**: Your spaces, Shared with you, Invitations (highlighted while something waits), Connected apps, Agents, Actions you pay for, GitHub, Passkeys, Microsoft accounts, Recovery codes (how many are left) and Signed-in devices. A part the server doesn't offer shows no number. The counts follow each change.
- **The tabs are in a new order**: Profile, Spaces, Services, Security. `#settings` on its own opens Profile.
- Browser-checked against a local server on desktop and phone, as an owner and as someone with only an invitation.

## 0.84.0 - Settings split into pages (2026-11-01)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Release the server together with a new Slate Viewer website build: run `scripts/build-frontends.ps1` before committing.

- **Each Settings tab is split into pages, listed under it in the side** (`#settings/{tab}/{page}`): Spaces (Your spaces, Shared with you, Invitations, with the waiting count on Invitations), Security (Email, Passkeys, Authenticator app, Microsoft accounts, Recovery codes, Signed-in devices), Services (Connected apps, Agents, Actions you pay for, GitHub) and Profile (Username and email, Delete account). Each owned space's settings have three pages along the top: General (readable on the web, time zone), Members (invite, invitations, members) and Ownership (transfer, delete) at `#settings/spaces/{space}/{general|members|ownership}`. On a phone the list shows every page under its tab's heading.
- **Old addresses still work**: an address without a page, such as `#settings/security` in older emails, opens the tab's first page; `#settings/services/apps/{id}` and `#settings/services/actions/{job}` are unchanged.
- **Returns go to their own page**: GitHub's return page continues to `#settings/services/github`; linking a Microsoft account, and signing in while a Microsoft account waits in this browser, come back to `#settings/security/microsoft`; the email-change code email points to `#settings/security/email`.
- **Invitation and ownership offer emails point to Invitations**: they link `#settings/spaces/invitations` and name its buttons (Accept, Take ownership). Your spaces shows a note linking to Invitations while something is waiting.
- **The app connection (OAuth consent) and GitHub pages link to Settings**: their header link goes to `/app/#settings` instead of the old `/account` address.
- The dialog's close button sits further from the right edge, clear of the scroll bar.
- Tested against MariaDB (the GitHub and Microsoft return tests check the new addresses). Browser-checked with the website build against a local server: every page on desktop, phone width, an unknown space, a space by id and by owner/slug, and the phone's back button.

## 0.83.0 - Space links open in the app (2026-11-01)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. No new website build is needed. The last part of step 5 of "Settings dialog and space picker" in the roadmap.

- **A link to a space's page opens it in the app**: opening `/spaces/{owner}/{slug}/{path}`, `/spaces/public/{path}` or `/docs/{path}` from outside the site (a link on another site, in an email or a PDF, a bookmark or the address bar) now goes to the same file at `/app/{owner}/{slug}/{path}` (`/app/public/…`, and the docs space's own address for `/docs/…`), which then asks a signed-out visitor to sign in as before.
- **The plain pages stay** for everything else, so they are still the no-script and indexable view: moving between plain pages, the app's no-script "Plain" link, `?raw`, `?export`, `?format=md` and `Accept: text/markdown`, `/llms.txt`, `HEAD`, and search engines and other programs. The rule is the browser's own Fetch Metadata: only a top-level navigation (`Sec-Fetch-Mode: navigate`, `Sec-Fetch-Dest: document`) from outside this site (`Sec-Fetch-Site: none`, `cross-site` or `same-site`) is redirected, with 302.
- Tested: each kind of link and address (escaped paths, a space's bare address, the public space, `/docs` and `/docs/`), and each case that keeps the plain page.

## 0.82.0 - The old account pages are gone (2026-11-01)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. No new website build is needed (the Slate Viewer build from 0.81.0 stays). Step 5 of "Settings dialog and space picker" in the roadmap, except the `/spaces/...` and `/docs/...` redirect, which comes in its own release.

- **The old account page and its forms are deleted**: `web/account.html`, `web/account.js` (`/assets/account.js` is gone) and every `/account/...` form route (username, spaces, sharing, invitations, ownership offers, deleting a space or the account, connected apps, agents, opt-ins, GitHub and Security). Everything is in the Settings dialog and its `/api/v1/site/account/...` routes. The old addresses (`/account`, `/account/security`, `/account/services`, `/account/apps/{id}`, `/account/actions/{job}` and the rest) still redirect into the dialog, and to sign-in first when signed out; a post to an old form route now gets 404.
- **The sign-in page has its own template**, `web/login.html`, made from the signed-out half of the old account page, with only `login.js` and `passkey.js`. Its CSP's `form-action` allows only this site and Microsoft's sign-in. `/logout` stays a form. After signing in you go to `/app/#settings/spaces` unless you were on your way to a page.
- **Emails, notices and messages say Settings**: the links in sign-in change, account deletion, web-readable space, connected app, ownership offer and invitation emails go to `/app/#settings/{spaces|security|services|profile}`; a skipped action links `/app/#settings/services/actions/{job}`; GitHub's return page says "Back to Settings"; and the messages that said "Your account" (choosing a username, GitHub connections, passkeys, agents) name the Settings tab.
- **Confirm it's you has one route**, `/api/v1/site/account/confirm/{send|verify|totp|passkey}`: the copies in the Security change function are removed, and `security/confirm/...` no longer exists.
- `passkey.js` keeps only sign-in (with conditional UI and forgetting a passkey the site does not know); adding a passkey is the Settings dialog's.
- Tested against MariaDB: the tests for the old forms now post the JSON the dialog sends and read `GET /api/v1/site/account/security` and `/confirm` instead of the old page (passkeys, the authenticator app, recovery codes, email sign-in, email change, devices, Microsoft, ownership transfer, GitHub, connected apps, account and space deletion), and a test checks that the old page, `account.js` and the old form routes are gone. Browser-checked against a local server: the sign-in page and Settings → Security on desktop and phone, and the old links' redirects signed in and out.

## 0.81.0 - Security in the Settings dialog (2026-10-31)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Release the server together with a new Slate Viewer website build: run `scripts/build-frontends.ps1` before committing. Step 4 of "Settings dialog and space picker" in the roadmap.

- **Security is a tab of the Settings dialog** (`#settings/security`): whether you can make changes now (with Confirm it's you now), your email address (send a code to a new one, enter it, cancel), email codes on or off, passkeys (add, rename, remove), Microsoft accounts (link, link the one waiting in this browser or don't, remove), the authenticator app (set up with a QR code and the setup key, turn on, cancel, remove), recovery codes (create; new codes stay on screen with Copy until you leave the tab) and signed-in devices (sign one out, sign out everywhere else). The buttons are always there: a change that needs a sign-in within the last 10 minutes asks you to confirm it's you, then carries on. Profile's "Change it in Security" now opens this tab.
- **Results float at the top of the dialog** for 10 seconds, with × to close them sooner, in Spaces, Services and Security, so a result shows without scrolling you away from what you were doing. A problem stays until you close it, or until you move to another tab.
- **`/account/security` redirects** to `/app/#settings/security`. Linking a Microsoft account, and signing in with one this browser is waiting to link, now come back to the dialog. The old form routes still work until the clean-up release.
- **`/api/v1/site/account/security`** (site_security.go): `GET` the sign-in methods, recovery codes, email address and devices (the authenticator app's QR code comes as a `data:` image URL, so the dialog never puts server markup into the page), and `POST security/{route}` for each Security form route with the same fields as JSON: `passkeys/{add|rename|remove}`, `totp/{start|enable|remove}`, `recovery/create`, `email-login`, `email/{change|verify|cancel}`, `sessions/{end|remove}` and `microsoft/{link|confirm|forget|remove}` (`microsoft/link` answers `{"redirect"}`). The form route and the JSON route now run one function, `signInChange`, with the same rate limits, emails and step-ups; a step-up answers 403 `step_up_needed`, including the email address change's own.
- Tested against MariaDB: every route, signed out, without the token, unknown and Confirm-it's-you routes (404), the step-ups from a stale session, setting up and turning on the authenticator app, recovery codes shown once, email sign-in off and on, an email change and cancel, signing devices out, and Microsoft routes when it is not set up; the redirect and the Microsoft return. The tests for the old form routes now read the old page directly. Browser-checked with the website build against a local server: the old link, setting up the authenticator app after an emailed confirmation code, recovery codes, a wrong email code (the problem stays past 10 seconds until ×), a result fading after 10 seconds, Profile's link, a result in Services, and phone width.

## 0.80.0 - Services in the Settings dialog (2026-10-31)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Release the server together with a new Slate Viewer website build: run `scripts/build-frontends.ps1` before committing. Step 3 of "Settings dialog and space picker" in the roadmap.

- **Services is a tab of the Settings dialog** (`#settings/services`): connected AI apps (the connector address with Copy, each app's spaces and access, Change spaces, Revoke), agents (Test, Make default, Change name, daily cap or key, Remove, Add an agent), the actions you pay for in other people's spaces (Opt out), and GitHub (Connect GitHub and Link an existing installation go to github.com and come back to the dialog, On GitHub, Disconnect). A connection's spaces have their own page, `#settings/services/apps/{id}`, and so does an action that skipped one of your files, `#settings/services/actions/{job}`, where you opt in to pay for it.
- **Two more steps need Confirm it's you** (a sign-in within the last 10 minutes), in the dialog and on the old form routes: giving a connected app a space it did not have, or write access where it could only read (narrowing and revoking never ask), and adding an agent, because an agent's endpoint receives the files its folder actions read. A script that got into a page can't open your spaces to an app or an endpoint of its own. This finishes the "controls against malicious code" list from 0.79.0.
- **`/account/services`, `/account/apps/{id}` and `/account/actions/{job}` redirect** to `/app/#settings/services`, `…/services/apps/{id}` and `…/services/actions/{job}`, so the links in older emails and the opt-in emails still work. GitHub's return page now continues to the dialog. `/account/security` is unchanged until the next release; the old form routes still work until the clean-up release.
- **`/api/v1/site/account/services`** (site_services.go): `GET` services, `GET apps/{id}`, `POST apps/{id}/spaces` (`{"spaces": {"<space id>": "none|read_only|read_write"}}`) and `apps/{id}/revoke`, `POST agents` and `agents/{id}/{test|default|change|remove}`, `GET actions/{job}` and `POST actions/{job}/optin`, `POST optins/{id}/optout`, `POST github/{connect|link}` (answers `{"redirect"}`, the github.com address, and sets the attempt cookie) and `github/{installation}/disconnect`. Same site API checks as the rest of the account routes. The form handlers for agents, opt-ins, app spaces, revoke and GitHub now call the same functions as these routes.
- Tested against MariaDB: every new route, the step-ups (and narrowing without one), another account's agents, opt-ins and connections, unknown fields and values, read-only connections, and the redirects; the tests that read the old Services page now read the JSON. Browser-checked with the website build against a local server: the old link, adding an agent with an emailed confirmation code, Test, Change, Change spaces, Revoke, Remove, an unknown action link, and phone width.

## 0.79.1 - Ship the Settings dialog's website build (2026-10-31)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0.

- **0.79.0 shipped without the new website build**: `internal/service/web/app/` still held the 0.78.0 Slate Viewer build and `slate.js` was Slate 0.20.0, so the account menu's Settings went to `/account`, which now redirects to `/app/#settings/spaces`, and the old app opened the public space instead of the dialog. This release carries the Slate Viewer website build with the Settings dialog and Slate 0.20.1, built with `scripts/build-frontends.ps1`, and `internal/service/web/frontends.json` records which versions they are.

## 0.79.0 - Settings dialog in the site app (2026-10-31)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Release the server together with a new Slate Viewer website build and Slate 0.20.1: run `scripts/build-frontends.ps1` first. Step 2 of "Settings dialog and space picker" in the roadmap.

- **Settings is a dialog in the app**, opened from the account button, the space picker's gear (that space's page), New space and Invitations. Its address is `#settings/<tab>` on any app page, so it can be linked and the browser's Back works. Tabs: **Spaces** (invitations and ownership offers to accept, your spaces, shared spaces, a new space), each owned space's own page (open, download, readable on the web, time zone, invite, invitations, members and what their apps may do, transfer ownership, delete), and **Profile** (username, email, delete account). **Security** and **Services** still open the account pages; they move in the next two releases. On a phone it is full screen, with the tabs as a list.
- **Confirm it's you inside the dialog.** A change that needs a sign-in within the last 10 minutes answers 403 `step_up_needed`; the dialog asks for a passkey, the authenticator app or an emailed code, then makes the change.
- **Making a space readable on the web now needs that confirmation too**, in the dialog and on the old form route, like offering or deleting a space. With settings sharing a page with Markdown other people write, a script that got into the page can't open a space to everyone on its own (it can't answer a passkey prompt or read your inbox).
- **`/account`, `/account/mine`, `/account/shared`, `/account/profile` and `/account/sharing/{id}` redirect** to `/app/#settings/spaces`, `#settings/profile` and `#settings/spaces/{id}`. `/account/security` and `/account/services` are unchanged; the old form routes still work until the clean-up release.
- **`/api/v1/site/account`** (site_account.go): `GET` the account, its spaces, invitations and offers; `GET spaces/{id}/sharing`; `GET confirm`; and `POST` username, spaces, `spaces/{id}/{visibility|timezone|invite|cancel|suspend|restore|remove|agent|transfer-offer|transfer-cancel|delete}`, `invitations/accept`, `offers/{accept|decline}`, `delete` and `confirm/{send|verify|totp|passkey}`. They sit behind the site API's checks (site address, Origin, Sec-Fetch-Site, the session's `X-Metatrash-CSRF` on writes), need a signed-in session, take strict JSON, use the same database calls, rate limits and emails as the form routes, and answer with the same notices.
- **Controls against malicious code** (Dave's condition for this release): the app's Content-Security-Policy is now one function with a test that fails if it loosens (no inline script, no eval, no frames); Slate 0.20.1 refuses links with control characters, found by a new hostile-Markdown test that clicks every link in edit, preview and source modes (raw HTML stays escaped, Mermaid stays `strict`, the Viewer has no `{@html}`).
- **`scripts/build-frontends.ps1`** builds Slate and Slate Viewer's website build from the sibling checkouts, copies Slate into Slate Viewer and both into `internal/service/web/`, and writes `internal/service/web/frontends.json` with each one's version and commit, so a Metatrash commit records which front-end sources it carries. It changes files only, never commits.
- Tested against MariaDB: every route, signed out (401), without the token and from another origin (403), a member managing the owner's space (404), the step-up on readable on the web, transfer offer, space delete and account delete, a wrong confirmation code, and the redirects. The older tests that read the moved pages now read the JSON instead. Browser-checked with the website build against a local server: an old `/account` link, accepting an invitation, a space's page, making it readable with an emailed confirmation code, inviting and cancelling, suspending and restoring, offering and cancelling ownership, Esc, the picker's gear, Profile, and phone width.

## 0.78.0 - Space picker and account menu in the site app (2026-10-31)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Release the server together with a new Slate Viewer website build (`npm run build:web`, copied into `internal/service/web/app/`). Step 1 of "Settings dialog and space picker" in the roadmap.

- **Change Space opens a space picker** under the button instead of going to Your account: a filter box, then Recent (the last five spaces opened in this browser), Public, Your spaces and Shared with you, each with its address and *can edit*, *read only* and *public* (readable on the web) marks. Below a line, **Visited** lists other people's web-readable spaces this browser opened, each with × to forget it. Arrow keys and Enter pick, Esc closes; picking opens the space at `/app/owner/slug/`. Signed out, the picker shows the public space and visited spaces, next to Sign In.
- **An account button** next to it shows who is signed in, with **Settings** (Your account for now) and **Sign out**.
- **`GET /api/v1/site/session`** now marks each space `owned` and `web` (readable on the web) and gives `waiting`, the invitations and ownership offers waiting for the person, which the picker shows as Invitations (n).
- **`POST /api/v1/site/logout`** signs the browser out, with the same Origin, Sec-Fetch-Site and `X-Metatrash-CSRF` checks as other site API writes. The app needs it because its pages send no referrer, so a plain form post to `/logout` arrives with `Origin: null` and is refused. `/logout` and this route share one sign-out.
- Tested against MariaDB: the session marks, `waiting` counted for the invited person only, and logout refused without the token, from another origin and by GET, ending only that session. Browser-checked with the website build against a local server: the picker for an owner, a member and a stranger who opened a web-readable space, filtering, Enter, Recent, the account menu and sign out, and a phone-width screen signed out.

## 0.77.1 - Lock the public space's AGENTS.md (2026-10-31)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing. Optional new `people` in `spaces.json` (deployment.md, Public space).

- **The public space's root `AGENTS.md` is locked.** Its `.metatrash.json` now has `readOnly` `{"AGENTS.md": "everyone", ".metatrash.json": "agents"}` (written through the MCP tools on 2026-10-31, so already live), and `AGENTS.md` itself says what the public space is and that every other file there is untrusted. Agents and anonymous clients can't change either file.
- **Only listed people can lift a lock in the public space.** Locks tell agents from people by the client: a Metatrash Sync (mtsync, Slate Viewer) or website editor write counted as a person's. In an owned space only the owner and members can make those, but anyone can sign in on the public space, so anyone could have lifted the lock and rewritten `AGENTS.md`. Now such a write in a `spaces.json` space counts as a person's only when the account's username is in that space's new `people` list (up to 50 usernames); otherwise it is held to locks as an agent's is. With no `people`, nobody can lift a lock there.
- Tested against MariaDB: with `people` naming one account, a second account can neither rewrite the locked `AGENTS.md` nor its `.metatrash.json`, through Sync or the website, the listed account can't write the `everyone`-locked file either but can lift the lock, and with `people` empty nobody can lift it. The same test fails on 0.77.0 (the second account lifts the lock, through either). `spaces.json` refuses `people` that are not usernames. Full suite.

## 0.77.0 - Sign in with Microsoft (2026-10-31)

Schema v22 and grants (`metatrash_identities`): apply `deploy/account-schema-v22.sql`, then `deploy/account-grants.sql`, before starting it. No tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing. Off until `accounts.json` has `"microsoft": {"enabled": true, …}` with an Entra app registration (deployment.md, Sign in with Microsoft). Step 1 of "Sign in with Google and Microsoft" in the roadmap.

- **Sign in with Microsoft** on the sign-in page, for work, school and personal Microsoft accounts. An account is recognised by its Microsoft tenant and object IDs, never by the email address Microsoft sends, which a tenant's admin can set to anyone's.
- **First time:** a Microsoft account no Metatrash account has linked signs no one in. The sign-in page says so and fills in its address; after signing in another way (new people make an account with an emailed code), Security asks **Link this Microsoft account?** or **Don't link it**. It waits ten minutes, only in that browser.
- **Security → Microsoft accounts** lists linked accounts (up to 10) with when each was linked and last used. **Link a Microsoft account** and removing one need a sign-in or confirmation in the last 10 minutes, email the usual sign-in method notice, and removing one signs out your other sessions.
- Checks: the ID token's RS256 signature against Microsoft's published keys (fetched again at most every five minutes for an unknown key), the issuer for the token's own tenant, the audience, its times with two minutes' slack, and a nonce; a random state and a PKCE verifier per attempt, held server-side for ten minutes and bound to the browser by a Lax cookie (the Strict ones don't come back from Microsoft), single-use. Each attempt writes a `login microsoft` journal line.
- Workplace spaces (access from Entra app roles) and Sign in with Google follow in 0.78.0 and 0.79.0.
- Tested against MariaDB with a fake Microsoft that signs its own tokens: the sign-in, its state, nonce and PKCE checks, a replayed reply, a cancelled one and a refused code; a token claiming another account's address waiting instead of signing in; linking after signing in, linking from Security (refused without a fresh session), refusing a Microsoft account already linked to another account, removing one, and the notices. Every ID token refusal (other tenant's issuer, audience, expired, no nonce, other signer, unknown key, `none` and `HS256`). Full suite, and the sign-in tests with `-race`.

## 0.76.0 - Fixes from the sign-in security review (2026-10-31)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing. The review is [docs/security-review-2026-10-31.md](https://github.com/Zaptronics/metatrash.com/blob/main/docs/security-review-2026-10-31.md): it found no way into an account without a sign-in method; these are its budget and availability findings.

- **Authenticator app: at most 10 codes a day per address** (and per account when confirming), on top of 5 per 15 minutes, so steady guessing of six-digit codes gets about 1% in a year instead of about 40%. When wrong codes at the sign-in page use up the day, the account gets one email saying so; until 00:00 UTC that address signs in with a passkey, an emailed code or a recovery code, and the page says that. (F1)
- **Security notices have their own daily budget** (200), apart from the 100 emailed codes a day, so whoever spends the code budget can no longer also stop the "sign-in method added", "recovery code used" and similar emails. A spent code budget now writes `mail budget used up: …` to the journal (once an hour), and a skipped notice `security notice not sent …`. (F2)
- **A slow database no longer holds up every signed-in request.** Looking up the account behind a session ran inside the lock every sign-in and session check shares; it now runs after the lock is released, saves only the last-used time, and expired entries are swept from memory once a minute instead of on every request. (F4)
- **New emails to the owner:** "An app was connected to your Metatrash account" (which app, read or read-and-change, how many spaces) on every connection, and "A Metatrash space is now readable on the web" when a space is made readable. Both keep access after a session ends, so a stolen session can no longer add them unnoticed. (F5)
- **Behind Cloudflare:** the Apache example and deployment.md (Apache) show the `mod_remoteip` lines that make Apache, the login log and the rate limits see people's own addresses instead of Cloudflare's, with a check for whether the server needs them. (F3; no code change)
- Tested against MariaDB: the daily cap (ten wrong codes over two quarter hours, one notice, then even the right code refused with the new message and no second notice), notices with the code budget used up, the app-connected and readable-on-the-web emails (none for making a space private), and the account lookup running while another request takes the lock, with an expired session still refused between sweeps. Full suite, and the sign-in tests with `-race`.

## 0.75.0 - The home page and phones in Slate Viewer's UI (2026-10-31)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing, with a new website build of Slate Viewer copied into `internal/service/web/app/` first. Step 5 of "Slate Viewer's UI on the website" in the roadmap.

- **metatrash.com opens the docs.** `/` is the app on the docs space's `introduction.md` (its first note if there is none), while the docs space is readable on the web; otherwise the built-in home page as before. It is indexed, keeps `/` in the address bar for the introduction, and has a link to `/docs/introduction.md` for browsers without JavaScript. The old home page's MCP addresses, public-space link and recent activity are not shown there for now.
- **Phones:** at 800 pixels wide or less the sidebar becomes a drawer over the document, one section at a time from the icon bar, closing when a file opens or when you tap beside it. The header drops Back/Forward, the folder name, Print and the status chip, and Change Space shortens to Spaces.
- **The address bar follows the open file** (`/app/owner/slug/file`), so a reload or a copied address opens it again.
- **Signed out,** the header has Sign In instead of Change Space, there is no Edit switch on a space readable on the web, and the app no longer asks for read records (no more 404 in the console).
- Every `/app/` page has a `<noscript>` link to the same file's server-rendered page; `/spaces/` and `/docs/` are unchanged.
- Tested against MariaDB: the home page falls back to the built-in one while the docs space is private, opens the first note without `introduction.md` and `introduction.md` once it exists, with the address kept, no `noindex` and the no-JavaScript link. In headless Chromium against a local server: the home page signed out (Sign In, no switch, no console errors) and signed in as the owner (Change Space, the switch), a link from it moving the address to `/app/…`, and at phone size the drawer opening from the icon bar and closing when a file is picked. Full suite.

## 0.74.0 - The site's header for Slate Viewer's UI (2026-10-31)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing, with a new website build of Slate Viewer copied into `internal/service/web/app/` first. Step 4 of "Slate Viewer's UI on the website" in the roadmap.

- **Spaces open for reading.** An **Edit** switch in the header turns editing on; it stays on for the browser tab's session, in every space. It isn't shown where the person can only read (the public space signed out, a read-only member, a space readable on the web). New files, renaming and moving follow the switch too.
- **Header:** Print, a theme selector (Match system, Light, Dark, Paper) and **Change Space**, which goes to Your account for now. The Metatrash wordmark goes to the home page as before.
- **Desktop-only parts hidden:** the browser keeps its own Ctrl+N, Ctrl+W, Ctrl+O, Ctrl+Shift+R, Ctrl+1…9 and zoom keys; the Files menu offers Copy Address instead of Show in Explorer and Copy Path, Open in New Tab instead of New Window; new folders (not on the site API yet) and Close Folder are gone; the status chip shows only files still to read and the file's size, with no sync menu. Messages are titled Metatrash.
- **A save the server refuses** because the file changed since it was read now asks again with the server's version (Compare, Keep Mine or Cancel), as when the change is noticed before saving, instead of saying to copy your changes and reload.
- Tested in headless Chromium against a local server: the page opens read-only with the switch off, the switch turns editing on and off, a save goes through, a change made on the server meanwhile brings up the question and Compare shows both versions, the switch stays on after a reload, the theme selector switches to dark, and the public space signed out shows no switch. No Go code changed besides the version.

## 0.73.0 - Slate Viewer's UI on the site, first look (2026-10-31)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing. Step 3 of "Slate Viewer's UI on the website" in the roadmap. Nothing links to it yet: the `/spaces/` pages are unchanged.

- **`/app/{owner}/{slug}/[path]` and `/app/public/[path]`** open the space in Slate Viewer's own UI, at the file in the path: the Files tree, search, history, the editor and saving, with the person's own access through the site API (0.72.0). `/app/` goes to the public space. The space's bare address gets its trailing slash, and an address from before a transfer goes to the current one.
- Signed out, a private space sends the browser to sign in and back to the same `/app/` page after; a link from another site reloads once first, as the `/spaces/` pages do. Signed in without access, 404.
- **The Viewer's website build** (`npm run build:web` in Slate Viewer) is copied into `internal/service/web/app/` and embedded. The page names its entry script and stylesheet from the build's `.vite/manifest.json`; `/app/assets/…` serves the hashed files with a year's caching. Without a build there, `/app/` pages answer 404 "The new viewer is not in this build".
- The page keeps the site's CSP (no inline script). `/assets/app-start.js` sets the saved theme before the page paints and gives the editor's `<style>` elements this page's nonce, which the CSP allows for styles only.
- Tested against MariaDB: the owner's page carries the space and file, the top folder opens with no file, the bare address redirects, a stranger gets 404, signed out goes to sign in (with the return cookie) and a cross-site link reloads first, the public space and a web-readable space open signed out, the entry script is served and cached, the manifest, the README and other paths in the folder are not served. In headless Chromium against a local server: the page opens a note styled with no CSP errors, typing and Ctrl+S saves it through the site API, the public space opens signed out, and a private space signed out goes to sign in. Full suite.

## 0.72.1 - Site API from the address bar (2026-10-30)

No schema, grant, `accounts.json` or tool-schema change. Only the server needs releasing.

- **`/api/v1/site/session` opens in the browser's address bar.** 0.72.0 refused every request whose `Sec-Fetch-Site` wasn't `same-origin`, and a browser sends `none` for an address you type or a bookmark, so the check after deploying answered "Unrecognized origin." Reads now accept `none`; writes still need `same-origin` (as well as the Origin and CSRF checks).
- Tested: an address-bar read answers 200 and an address-bar write 403, with the rest of the site API test as before.

## 0.72.0 - Site API for the signed-in browser (2026-10-30)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing. Step 2 of "Slate Viewer's UI on the website" in the roadmap: nothing on the site uses it yet.

- **`/api/v1/site/`** is the account REST resource again for the website's own pages, signed in with the session cookie instead of an OAuth token, and running the same handlers. `GET /api/v1/site/session` says who is signed in, gives the page its CSRF token and lists their spaces with `read_only` or `read_write`; `/api/v1/site/spaces/{owner}/{slug}/{resource}` (or `spaces/public/…`) offers `file`, `files`, `history`, `search`, `edit`, `move`, `append`, `export`, reading `content`, `acknowledgements`, `submissions` and `reviews`. GitHub pull/pending/push, uploads and `configure` stay with the OAuth resource for now. See Site API in `docs/api-contract.md`.
- **The person's own access:** the owner can change a space, a member as their permission allows (the same one mtsync uses), and anyone, signed in or not, can read a space that is readable on the web. Signed out, a private space and a missing one both answer 401.
- **Three locks on writes:** a signed-in session, an `Origin` header that is the site's, and the session's token in `X-Metatrash-CSRF`; reads refuse another origin or a cross-site `Sec-Fetch-Site` too. The cookie stays SameSite=Strict and writes must be JSON.
- Changes show in history as the account's username through `Metatrash website`, as a person (so, like Slate Viewer, it can change files locked to `agents`).
- Tested against MariaDB: the session signed out and in (token, spaces and access), owner reads and writes, a stranger (404) and signed out (401) refused, writes without a token, with another session's token, without or with another Origin, and signed out refused, a cross-site read refused, the author in history, a read-only member refused and a read-write one allowed, a suspended member refused, a web-readable space read signed out but not written by a stranger, acknowledgements and submissions for the signed-in person, the routes not offered (404) and wrong methods (405). Full suite.

## 0.71.0 - Delete your account (2026-10-30)

**Schema v21 and grants.** Before starting 0.71.0: stop the service, back up, apply `deploy/account-schema-v21.sql` as the schema administrator, then `deploy/account-grants.sql` (new: `UPDATE (deletion_requested_at, deleted_at)` on `metatrash_users`). No `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing. CI needs `.github/workflows/ci.yml` to apply v1–v21 (in this delivery).

- **Delete account** at the bottom of Profile. It needs a sign-in or confirmation within the last 10 minutes and your email address typed (case and surrounding spaces don't matter). It's refused while you own a space that isn't deleted; the card says how many and points to Manage sharing, where you delete each one or offer it to a member.
- **At once:** you're signed out everywhere and land on the sign-in page with a notice, your connected apps and their tokens are removed, folder actions you opted into stop, ownership offers to you are withdrawn, and you're emailed.
- **30 days to change your mind.** Signing in again in that time cancels the deletion, with an email saying so. Connected apps have to be connected again.
- **Then purged** by the folder actions runner's daily housekeeping, with deleted spaces: memberships, agents and their keys, GitHub connections, passkeys, the authenticator app, recovery codes, sessions, old addresses and web references go, and invitations you accepted become cancelled. The account row stays with its ID only (email `deleted-<id>@deleted.invalid`, no username), because other people's acknowledgements, form submissions and purged spaces still name it. The address can sign up again as a new account. A final email goes to it. Log lines start `deleted accounts:`.
- `mt users list` shows `deletion pending` or `deleted`, and `mt users show` when the deletion was asked and when it will be purged.
- Tested against MariaDB: Profile hides the form until confirmed (403 without) and while a space is owned (409 when posted), a wrong address (400), another form's token (403), then the email in other case; afterwards both of the account's sessions are signed out, the session cookie cleared, the connected app refused (401), the notice sent; a new sign-in cancels it (with its email) and a purge 30 days on leaves it alone; asked again, nothing purged at 29 days 23 hours, then at 30 days the row anonymised, memberships, sessions and app connections gone, the acknowledgement kept, the old address no longer finding it, the final email sent, and the address signing up as a new account. Full suite with schema v21 and the grants check.

## 0.70.0 - mtsync: Sync now and live check times (2026-10-30)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only mtsync needs releasing (the server is unchanged from 0.69.1). For Slate Viewer 0.21.0's sync menu.

- **`mtsync sync [FOLDER|SPACE]`** asks the running service to sync now, every folder or one: a pass runs even if nothing seems to have changed, and a folder waiting a minute to retry after an error (signed out, say) tries at once. The command leaves a request file (`mtsync-service.sync` beside `mtsync-service.stop`) that the service picks up at its next 3-second tick, waits for it to be taken, and says so; the log shows `[owner/slug] sync requested`. It refuses when the service isn't running or the folder isn't registered. Slate Viewer's **Sync now** runs it.
- **"in sync, checked <time>" is the last check.** It used to be the end of the last pass, so a quiet folder showed the same time for hours. Now a scan that finds nothing new while the waiting request to the space is answering counts as a check too, so the time stays within a few seconds of now; while the space can't be reached it stops moving.
- **The folder is scanned every 2 seconds** (`-interval` default, was 5), so saves start uploading sooner. Scans only read file sizes and times. Retries after a failure still wait at least 5 seconds a step (up to a minute), as before.
- Tested: a poke sends a local save at once with a one-minute interval; quiet scans count as checks only while the space is watched; against a running service, `mtsync sync FOLDER` sends a save the one-minute scan hadn't reached, by space and for every folder, the log line, and the refusals (service not running, unregistered folder). Full mtsync suite, also with `-race` for the loop and service tests; `GOOS=windows go vet`.

## 0.69.1 - The file viewer on a phone (2026-10-30)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing (the site's page, style and script).

- **The document gets the screen.** On a window 800 px wide or less, the explorer tree no longer sits above the document taking a quarter of the height (and the 210 px column between 540 and 800 px is gone). It is a drawer: a **Files** button beside the file's tab slides it in over the document, with the open file shown and focused. Choosing a file closes it and opens the file in place as before; tapping outside it or Escape closes it too.
- The rest of the chrome shrinks to a line each on small screens: a shorter header, the space bar's first part only, no repeated file heading (the tab names the file), and a footer with just its links.
- Without JavaScript the tree stays above the document as before. Wider windows are unchanged.
- Docs pages (`/docs/`), owned spaces and the public explorer all use it.
- Tested in Chromium at 390×844 (touch) against a page rendered from the real template: before and after screenshots, the drawer opening with the current file focused, a file chosen from it opening in place with the drawer closed, Escape and the backdrop closing it (focus back on Files), no sideways scroll, 1280 px unchanged, and the no-JavaScript fallback.

## 0.69.0 - GitHub changes arrive on their own (2026-10-30)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing. The GitHub App already sends push events (its "Subscribe to events" has Push).

- **Pushes to GitHub are pulled into the space.** When the app receives a `push` delivery for a branch, every GitHub folder that mirrors that repository and branch is pulled in the background, exactly as the `pull` tool does, as the space's owner (history shows the app `GitHub auto-pull`). Only spaces whose owner linked the installation that sent the delivery are looked at. The webhook still answers at once.
- **Conflicts stop it, as before.** A file changed both here and on GitHub, a first pull that doesn't match, or the pull allowance stops that folder's pull with nothing changed, logged as `github auto-pull:`; the next push, or a pull by hand, tries again. Pushes that arrive while a folder is being pulled make one more pull when it finishes.
- **Opting out:** `"pull": "agent"` in the folder's github service pulls only through the tool. `"auto"` stays the default, so existing GitHub folders start following their branch.
- Tags, deleted branches and other events are still acknowledged and ignored.
- Task T011 from `build/`.
- Tested: reading push deliveries (a branch with a slash; tags, deleted branches, no installation, a bad repository name and broken JSON ignored); against a fake GitHub, a push pulled into the matching folder (repository name in another case) but not one set to `agent` or one on another branch, the pull commit's app, nothing pulled for another installation or one the owner hasn't linked, a conflicting change left in place, and a push during a running pull kept for one more pull. Full suite.

## 0.68.0 - Streamed virtual-file uploads (2026-10-30)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing.

- **Uploads don't sit in memory.** `PUT …/content` (mtsync and Slate Viewer uploads of pictures, PDFs, Word files and text over the file limit) used to read the whole file, up to 100 MB, into memory before storing it, so a few at once could run the server out. Now the body goes to a temporary file beside the repositories (`.upload-*` in the data directory, not `/tmp`, which can be memory) as it arrives, while its SHA-256, Git blob hash, type sniff and text check are worked out; the file is then streamed to the bucket, signed with that hash, and removed. Word files are read a part at a time and PDFs by pdftotext straight from the file; only HTML is still read whole to make its Markdown. Path, space and bucket checks happen before the body is read, so a refused upload isn't spooled first.
- A body cut off part way is refused (400) with nothing stored and nothing left on disk. The 100 MB limit, the hashes and the pointer are unchanged.
- Folder actions' `web_fetch` with `path`, refreshes and GitHub pulls still store content they already hold in memory (bounded by their own limits).
- Task T005 from `build/`.
- Tested: UTF-8 checking across every split of multi-byte characters, NUL, bad and cut-off bytes; spooling 3 MB (hashes, sniffed head, the file's bytes, nothing left after close or after a cut-off body); the bucket's streamed PUT (signed payload hash, length, the file from its start); against MariaDB, a 40 MB upload generated as it is read stored by stream with under 16 MB allocated in all, its pointer's hash, size and type, and a cut-off upload (400, nothing stored, no temporary file left). Full suite.

## 0.67.0 - Delete a space (2026-10-30)

**Schema v20 and grants.** Before starting 0.67.0: stop the service, back up, apply `deploy/account-schema-v20.sql` as the schema administrator, then `deploy/account-grants.sql` (new: `UPDATE (deleted_at, slug)` on `metatrash_spaces`). No `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing. CI needs `.github/workflows/ci.yml` to apply v1–v20 (in this delivery).

- **Delete a space** from the bottom of its Manage sharing page. It needs a sign-in or confirmation within the last 10 minutes and the space's name typed (case and surrounding spaces don't matter), and the section offers Download first. The space disappears for everyone at once: the website, the owner's and members' connected apps, folder actions, schedules, and the account lists. Pending invitations and an ownership offer end. It stops counting toward the owner's allowance straight away.
- **Kept 30 days.** The repository, virtual files and address stay for 30 days; creating a space at that address says until when it is held. `mt spaces restore <owner/slug|id>` brings a deleted space back (restart the service afterwards), and `mt spaces list` shows `deleted (purged <date>)`; `mt spaces export` still works on it.
- **Purged after 30 days** by the folder actions runner's daily housekeeping, before the virtual files sweep: the space's objects under `files/<space id>/` in the bucket, then its repository, then the row becomes `purged` with slug `deleted-<space id>` (the address is free again), and its old transfer addresses, schedules and refresh rows are deleted. Log lines start `deleted spaces:`. A server without folder actions doesn't purge. Backups keep their own copies (up to 12 months).
- The site's docs space can't be deleted while `docsSpace` names it.
- Also: connected apps and member opt-in lists no longer show spaces that aren't ready.
- Task T006 from `build/`.
- Tested against MariaDB: the sharing page hides the form until confirmed (403 without), a wrong name (400), a member (404), another form's token (403), then a delete with the name in other case; afterwards the owner and member get 404 on the website and errors from their apps, neither account lists it, the pending invitation is cancelled, a second delete is 404, the address is refused as held and the allowance count is 0; the operator's view (purge 30 days on), restore, a second restore refused, the space reopening for the member's app; deleting again, nothing purged at 29 days 23 hours, then at 30 days the repository and only that space's bucket objects gone, the row purged with its new slug, restore refused, and the address reusable. Full suite with schema v20 and the grants check.

## 0.66.0 - mtsync brings new empty folders to the space (2026-10-30)

No schema, grant or `accounts.json` change; tool-schema 0.17.3 (one description); mtsync's `minVersion` stays 0.61.0. Release the server (for the tool description) and mtsync.

- **New empty folders reach the space.** A folder only exists in a space once it holds a file, so a new empty folder used to stay on your computer. mtsync now puts a `.metatrash.json` (`{"inherit": true}`) in a new empty local folder; it syncs up and the space adds the folder's `AGENTS.md`, which comes back down. Slate Viewer's New Folder gets this through mtsync. Left alone: folders inside a GitHub folder (everything there belongs to the repository), every folder of a read-only space, names the space refuses (`New folder`, dot names: they are started once renamed), and a folder a deletion emptied but couldn't remove because another program held it open.
- **Making an empty folder from an agent:** the `write` tool's description now says that writing a folder's `AGENTS.md` or `.metatrash.json` makes an empty folder, which the space has always allowed. No new tool, so no extra tokens per session.

## 0.65.0 - Download a space from Your account (2026-10-30)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing.

- **Download a space** from Your account: each space row (yours and the ones you joined) has a Download icon that saves the space as a zip, the same one the REST export makes, virtual files included, with `.metatrash-export.json`. The link is `/spaces/<owner>/<slug>/?export`, for the space's owner and members only: a space readable on the web is still not downloadable by visitors (404), and only the top folder takes `?export`. It shares the export allowances (60 per space and 10 per client in ten minutes).

## 0.64.1 - Slate 0.20.0: line breaks in tables (2026-10-30)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only the server needs releasing.

- **Slate 0.20.0 on the website**, as in Slate Viewer 0.20.4: documents show `<br>` as a line break (several lines in one table cell) and a few plain inline tags (`<b>`, `<i>`, `<sub>`, `<sup>` and the like). Tags with attributes and any other HTML still show as typed.

## 0.64.0 - mtsync pulls and pushes GitHub folders (2026-10-30)

No server, schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only mtsync needs releasing.

- **`mtsync pull FOLDER`, `mtsync pending FOLDER` and `mtsync -m MESSAGE push FOLDER`** ask the server to pull, compare or push a GitHub folder inside a registered folder (the existing REST routes), so a person can without an agent. FOLDER is a local folder; mtsync names it by its path in the space, with a registered folder's prefix, and shows paths as they are in the synced folder (a pull's skipped files by their path in the repository). `-json` answers with the server's fields for editors (a refusal as `{"error": ...}`), the first step towards Pull and Push in Slate Viewer. These requests may take ten minutes, as the server allows. Push sends what the space holds, so edits still waiting to upload are not in it.
- Task T010 from `build/`, written by the conductor.
- Tested: against a fake server, pull naming `docs/site/` for `site/` in a folder registered as `dave/work/docs` and reporting skipped and local changes; pending with paths cut to the synced folder and `-json` lists never null; push refused without a message, sending the message, and a refusal printed as JSON; the registered folder itself, a folder outside any registered one, and the root of a whole space (refused).

## 0.63.0 - list marks stale virtual files; browsers forget unknown passkeys (2026-10-30)

No schema, grant or `accounts.json` change. tool-schema.json is 0.17.2 (`stale` on list's files); mtsync's `minVersion` stays 0.61.0.

- **Stale marks in `list`:** a virtual file whose refreshes from its source are failing now carries `stale: {since, reason}` in `list` (MCP, REST and folder actions; a full list and one with `since`), as `read` does since 0.60.2, so an agent sees it without reading each file. The marks come from one query per list, made only when a listed file has a refresh schedule.
- **Browsers forget passkeys Metatrash doesn't know:** signing in with a passkey that has no record here (removed from the account, or the account is gone) still says it isn't registered, and the sign-in page now also asks the browser to stop offering it (`PublicKeyCredential.signalUnknownCredential` with the site's relying party ID and that credential ID; Chrome 132 and later, ignored where the function is missing). The page only repeats the credential ID the browser just sent, so it says nothing about which accounts exist.
- **Fix (0.62.0):** an mtsync service test still called `listFolders` the old way, so `go test ./cmd/mtsync` didn't build. 0.62.0 was never tagged; release 0.63.0, which includes it.
- Tasks T002 and T003 from `build/`, written by the conductor directly: workers now take reading jobs only.
- Tested: the refresh test lists the folder while its file is stale (the mark with the same since as `read`, and in a `since` list) and after a refresh works again (no mark); against MariaDB, an unknown passkey's refusal page naming that credential and the site's relying party ID for the browser, and a plain sign-in page naming none, and the whole suite; in Chromium, the page calling `signalUnknownCredential` where it exists and doing nothing where it doesn't.

## 0.62.0 - mtsync spaces and list answer in JSON (2026-10-30)

No server, schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0. Only mtsync needs releasing.

- **`mtsync spaces -json`** answers `{"server", "spaces": [{"space", "name", "access"}]}`, with `access` as the server gives it (`read_only` or `read_write`); no spaces is `[]`.
- **`mtsync list -json`** (and `status -json`) answers `{"serviceRunning", "folders": [{"folder", "space", "server", "state", "lastSync", "error"}]}`. `state` is `stopped` (service not running), `starting` (nothing reported yet), `in-sync` or `error`; `lastSync` is RFC 3339 UTC and left out when there has been none. Editors (Slate Viewer first) no longer need to parse the text, which is unchanged. Closes editor gaps G4 and G5.
- First change built through `build/` in dave-zap/metatrash (task T001): a MiniMax folder action drafted it from the conductor's brief, and the conductor reviewed and tested it.
- Tested: `list -json` with no folders, one in sync, one with an error and the service stopped, and the text output in the same cases; `spaces -json` against a fake server, an empty list, and the text output.

## 0.61.1 - Virtual HTML files download as they are (2026-10-28)

No schema, grant, `accounts.json` or tool-schema change; mtsync's `minVersion` stays 0.61.0.

- **Fix:** mtsync never finished downloading a virtual file holding HTML (a file made with `configure` from a web page). It kept writing an `.mtsync-*.tmp` file beside it and deleting it again, which Slate Viewer showed for a moment on each pass. Cloudflare adds its analytics script to every HTML answer, so the download no longer matched the file's SHA-256. `GET …/content` now sends virtual files as `application/octet-stream`, and every download (`…/content` and `?raw`) carries `Cache-Control: no-store, no-transform`, so a proxy passes the bytes through unchanged.
- **mtsync tests** print the requests they saw when a request count is wrong (the 0.61.0 release run once counted 3 requests where 2 were expected).
- Tested: the content download test now expects `application/octet-stream` and `no-transform`.

## 0.61.0 - mtsync and GitHub folders handle virtual files (2026-10-27)

No schema, grant or `accounts.json` change. **Release mtsync 0.61.0 with this server:** tool-schema.json is 0.17.1 and raises mtsync's `minVersion` to 0.61.0 (pull and push descriptions). **Recommended:** `ProxyTimeout 660` in the Apache config (was 60; docs/deployment.md, Apache), since a GitHub pull or push that moves virtual files can take minutes before it answers.

- **mtsync syncs virtual files** (the live tests made a conflict copy each time `configure` or a refresh rewrote a pointer): mtsync now downloads a virtual file's content (`GET …/content`, checked against its SHA-256, written beside the file then renamed into place) instead of its text, and compares virtual files by content, so a change to a pointer alone changes nothing locally. A new local binary, an edited virtual file, and text over the space's file limit are uploaded as virtual files (`PUT …/content`, up to 100 MB). A virtual file with a source can't be changed locally: the space's version is put back and the edit kept as a conflict copy, as for files locked for everyone. A folder synced by an older mtsync holds such files' text; the first pass lists the space in full and replaces that text with the file, without conflict copies. Spaces reached with a key still keep binaries local.
- **New mtsync commands:** `mtsync virtual PLACE` lists the virtual files in a folder (type, size, source; `-json` for editors) and `mtsync text FILE` prints the space's text for one (a PDF or Word file's Markdown). `mtsync show` prints a virtual file's content at a revision. `mtsync export` streams the zip to a temporary file and renames it, so a space with virtual files is no longer cut at 256 MB.
- **GitHub folders pull and push binaries:** with the space-files bucket, pull keeps binaries, non-UTF-8 text and files over the space's file limit (up to 100 MB each, 512 MB per pull, within the space's 5 GB) as virtual files instead of skipping them; files over the limit are read one at a time as raw blobs. Push sends a virtual file's content as a blob (`POST /git/blobs`, its hash checked) and points the tree at it; one push sends up to 40 MB of text and 512 MB of virtual files. Both compare a virtual file by its content's Git blob hash (new `gitBlob` in `virtual`, and a `git` line in new pointers), so `pending` no longer lists virtual files under `notPushed`, and a pointer-only change is not pending. A virtual file stored before 0.61.0 has no `gitBlob`: it shows as modified once and push reads its content for the hash. Text pulled over a virtual file makes it an ordinary file again (before, the index kept it marked virtual).
- **Sign-in pages are no longer a file's content** (the live tests stored a private space's sign-in page as a virtual file): signed out, a private space's `?format=md`, Markdown `Accept` or `?raw` request now answers 401 instead of redirecting to sign in, so `web_fetch` and `configure` fail with "the page needs a sign-in" and store nothing. A browser opening the link (HTML, or `?raw` in the address bar) still goes to sign in. Any site's 401 or 403 now says so in the fetch error.
- **Long requests:** content uploads and downloads and exports may run for 30 minutes, and GitHub pulls and pushes (REST and MCP) for 11, past the service's 15-second read and 45-second write timeouts, which these requests now lift for themselves. Pull and push time limits are 10 minutes (were 3).
- Tested: mtsync against a fake account space with virtual files: a download whole without reading text, a pointer-only change making no conflict copy, a sourced file put back with one copy of the edit, a new picture uploaded and its edit uploaded once, text over a virtual file uploaded as its content, long text uploaded as a virtual file, a delete, the migration from an old base without conflict copies or uploads, and a binary over a key staying local; GitHub pull keeping a picture, Latin-1 text and text over the file limit as virtual files (one raw blob fetch), nothing pending after the pull or after a pointer-only change, a new picture pushed as a blob, GitHub then holding both pictures, and text from GitHub replacing a virtual file; without the bucket, binaries still skipped; against MariaDB, signed-out `?format=md`, Markdown Accept and `?raw` answering 401, a browser still sent to sign in, and the virtual-file REST and page checks.

## 0.60.2 - Virtual files kept up to date from a URL (2026-10-27)

**Schema v19 and grants:** stop the service, back up, apply `deploy/account-schema-v19.sql` (new table `metatrash_virtual_refresh`) and `deploy/account-grants.sql`, then deploy; `metatrash check` reports v19 and no missing grants. No `accounts.json` change; refreshes use the web downloads already set up (`agents.downloads`). tool-schema.json is 0.17.0 (new `configure` tool and REST route, `refresh` in `virtual`, `stale` on read). mtsync's `minVersion` is unchanged. **CI:** `.github/workflows/ci.yml` now applies schema v1-v19; the device tools can't write under `.github/`, so the new file is at the repository root as `ci.yml`: move it over the old one before committing.

- **configure** (MCP on `/mcp/account`, `POST …/configure` over REST): sets a virtual file's `source` (an http or https URL) and `refresh` (an `every` schedule, as for folder actions: `hour`, `day 06:00`, `weekday 08:00`, `monday 08:00`, `month 1 09:00`, in the space's time zone). A new or changed source is fetched at once, for the space owner and under `web_fetch`'s rules and daily limit, so Claude can now make a virtual file from a URL (such as a `forms-guide.md` refreshed daily from `/docs/guides/forms.md?format=md`). Changing only the schedule rewrites the pointer; `source: ""` stops refreshing and keeps the content. An ordinary file is refused (`not_virtual`). Folder actions' agents don't get it: they keep using `web_fetch`'s `path`, which only fetches URLs they have seen.
- **Refresh:** the runner fetches each scheduled file when its time comes (two at a time), asking the site whether it changed first. New content is a new version committed by the owner through "Metatrash refresh", so History shows it and folder actions fire; unchanged content makes no commit. Schedules follow a file through moves. `web_fetch` with `path` to a file from the same source keeps its schedule.
- **Stale flag:** a failed refresh keeps the last content and records when and why in the database (not in Git, so no commits). `read` carries `stale: {since, reason}` with a `note`, and the file's page shows "Stale", until a refresh works again. `list` doesn't show it yet.
- Dropped from the plan: a retention policy. Every version stays (Settled with Dave), and the 0.60.1 sweep removes only content no version names.
- Tested: configure making a file from a URL with a schedule (pointer `refresh` line, schedule row), refusals (ordinary file, refresh without a source, a bad schedule, a new path without a source, nothing to change, a non-http URL), a schedule change without a fetch, a refresh committing new content by "Metatrash refresh", an unchanged one committing nothing, a failing source marking the file stale from the first failure and clearing once it works, a moved file still refreshing, removing the source removing the schedule, and the runner not offering `configure`; against MariaDB, MCP `configure` with the row in `metatrash_virtual_refresh`, a stale read over MCP and the page, REST `configure` changing the schedule, refusals over REST, and removing the source removing the row; MCP lists 14 account tools.

## 0.60.1 - Virtual files: search, pictures, export, sweep (2026-10-27)

No schema, grant or `accounts.json` change. **Optional, recommended:** add a second lifecycle rule to the downloads bucket, file path `files/`, days till hide empty, days till delete `7` (docs/deployment.md, Folder actions), so content the sweep removes is deleted a week later rather than kept hidden. tool-schema.json is 0.16.1 (read and search descriptions only). mtsync's `minVersion` is unchanged.

- **Search inside virtual files:** `search` (MCP, REST and folder actions) looks in a virtual file's text, the same text `read` gives (a text file's content, the Markdown of a PDF, Word or HTML file), and never in pointers. Texts are cached in memory (up to 64 MB, least recently used out first), so repeated searches don't fetch them from the bucket again; a text the bucket can't give is skipped.
- **Pictures for models:** reading a virtual PNG, JPEG, GIF or WebP picture up to 5 MB over MCP adds it to the result as image content, and a folder action's agent gets it as an image block, so the model sees it; the `note` says it is shown. REST reads stay JSON only.
- **Export with binaries:** the space zip holds each virtual file's content at its path (binaries stored without compression), the manifest marks them (`virtual` per file, `"virtualFiles": "content"`), and `?virtual=list` gives pointers instead (`"pointers"`). The zip is built in a temporary file beside the repository, not in memory; with virtual files it may take up to 30 minutes. The console export (`metatrash spaces export`) has no bucket and gives pointers.
- **Streamed downloads:** `GET …/content` and a page's `?raw` stream a virtual file from the bucket instead of holding it in memory (uploads still hold one file, up to 100 MB).
- **Sweep:** once a day (an hour after start, then every 24 hours) the service deletes content under `files/<space ID>/` that no version of any file in the space names and that is over a day old (an upload stores its content before committing the pointer). Old revisions keep resolving. The journal logs what each sweep removed ("virtual files sweep").
- Not yet: `configure`, scheduled refresh and the stale flag come in 0.60.2. mtsync's `export` reads at most 256 MB, so a space whose export is larger needs `?virtual=list` or mtsync 0.61.0.
- Tested: search finding a Word file's Markdown and a CSV's content, not pointers, and answering from the cache with the bucket's text gone; a picture read with and without image support, and through the runner's read tool; export with content and with pointers, and the manifest; the sweep removing an old orphan only (keeping both versions of a file, a fresh orphan and a non-hash key), and the old version still reading after it; S3 listing over two pages, streamed open and delete against a fake bucket; against MariaDB, MCP image content for a picture, REST export with content and with `?virtual=list`, and an unknown export option refused.

## 0.60.0 - Virtual files (2026-10-27)

No schema, grant or configuration change: virtual files use the `agents.downloads` bucket, under `files/` (outside the `web/` lifecycle rule; docs/deployment.md). tool-schema.json is 0.16.0 (file results may carry `virtual`; read may carry `note`). mtsync's `minVersion` is unchanged.

- **Virtual files** (Dave's design; docs/roadmap.md, Binary files and conversion; docs/api-contract.md, Virtual files): content kept outside Git that appears in a space as an ordinary file. Git holds a small pointer at the file's own path (`metatrash-virtual 1`, the content's SHA-256, size, type, its text's hash and the source URL), so history, moves, deletes, locks and folder-action triggers work unchanged and each pointer revision is a version of the content. The content goes to the bucket once per space by hash, with its text beside it: the content itself for text, the Markdown for PDF (with `pdftotext`), Word and HTML files.
- **Reading:** `read` returns the text, a PDF or Word file as its Markdown by default, with a `note` saying what it is; a picture or other file without text returns the note only. Line ranges, `ifBlob` and old revisions work. `list` and every file result carry `virtual: {sha256, size, type, textSha256?, source?}`. Search leaves virtual files out for now.
- **Writing:** `write`, `edit` and `append` over a virtual file are refused (`virtual_file`), so an older mtsync that sees the pointer as text can't damage it; writing the pointer unchanged changes nothing, and pointer text can't be written to a new path. Move and delete work as for any file.
- **Making one:** `PUT /api/v1/account/spaces/{owner}/{slug}/content?path=&ifInState=` uploads a file (any type, up to 100 MB; 5 GB of current virtual files per space) and `GET …/content?path=` downloads one, for mtsync and Slate Viewer in 0.61.0. A folder action's `web_fetch` takes `path` and saves its download in the folder as a virtual file; fetching to the same path again saves a new version.
- **On the website** a virtual file's page says what it is, links Download (`?raw`; pictures show on the page), and shows its text; `?format=md` gives the text.
- **GitHub folders** leave virtual files out of push for now (`pending` lists them under `notPushed`); 0.61.0 handles binaries on pull and push.
- Next, 0.60.1: `configure` (source, refresh and retention), refresh on an `every` schedule with a stale flag, the sweep of unused content, export with binaries, search inside virtual text, pictures shown to models, and streamed downloads.
- Tested: the pointer format and media guessing; a Word upload (bucket object, pointer in Git, `list`, Markdown read and line range), refused write, edit, append and pointer writes, the same pointer written again, search not matching pointers, a picture without text, a CSV read as itself, a new version with the old revision still reading the old content, a move, and no bucket (`virtual_unavailable`); `web_fetch` with `path` saving a Word file and reading its Markdown; against MariaDB, upload and download over REST (stale and missing `ifInState` refused), an MCP read and refused write, the page with Download, `?raw` inline for a picture, `?format=md` for a Markdown file and not for a picture, and a signed-out `?raw` sent to sign in.

## 0.59.2 - Folder addresses and folder llms.txt (2026-10-27)

No schema, grant or configuration change. tool-schema.json is unchanged (0.15.1).

- **A folder's address answers** (Dave: `https://metatrash.com/docs/legal/` was an error): agents and people trim a link back to its folder to look around. A browser now goes to the folder's page, chosen as for a space's top: its `README.md`, else its first Markdown file, else its `AGENTS.md`. A client asking for Markdown (`?format=md` or `Accept: text/markdown`) gets the folder's `README.md`, or, without one, the list of the folder's pages and subfolders' pages with their `?format=md` links. A folder that doesn't exist is not found.
- **`llms.txt` in every folder**: `/docs/legal/llms.txt` lists just that folder's pages, the same way the top one lists the space's (useful in big spaces, where the top list stops at 2,000 pages). A folder with its own `llms.txt` file gets that file.
- Tested: the folder list (its pages only); against MariaDB, `/docs/legal/` in a browser, as Markdown without and then with a `README.md`, `legal/llms.txt`, and missing folders; the public space's folder address, folder `llms.txt` and folder Markdown.

## 0.59.1 - Markdown for agents (2026-10-27)

No schema, grant or configuration change. tool-schema.json is unchanged (0.15.1).

- **Every page's Markdown at its own address** (docs/roadmap.md, Binary files and conversion): add `?format=md` to a page in a space, the public space or `/docs/`, or ask for it with `Accept: text/markdown`, and the site sends the file as it is (`text/markdown; charset=utf-8`; other text files as `text/plain`) instead of the HTML page around it. The access rules are the page's own: a private page still needs its member signed in. Browsers never ask for Markdown, so they get the page as before. The Markdown copies are `noindex` and sandboxed; each HTML page names its Markdown in a `Link` header and a `<link rel="alternate" type="text/markdown">`.
- **`llms.txt`**: `/docs/llms.txt` (also at `/llms.txt`, where AI tools look first), `/spaces/public/llms.txt` and `llms.txt` at the top of any space you can read list its Markdown pages, top folder first and then one section per folder, each linking the page's `?format=md` address. A space with its own `llms.txt` file gets that file instead.
- **`web_fetch` asks for Markdown first** (`Accept: text/markdown, text/html;q=0.9, …`): a Metatrash page comes back as the document itself rather than the page with the Markdown inside a code block, and other sites that keep Markdown versions send those. Sites that don't still send HTML, converted as before.
- Tested: the Accept ranking (browsers' headers, Markdown first, Markdown ranked below HTML, `q=0`); llms.txt's layout and escaped links; against MariaDB, a private page's Markdown (signed out to sign in, a stranger not found, the owner by `?format=md` and by Accept, a browser's Accept still HTML), then readable on the web (anonymous, the space's top, the bare space address keeping `?format=md`, a JSON file as plain text, other queries and missing files not found, the `Link` header and head link, `llms.txt`), `/docs/` and `/llms.txt`, a space's own `llms.txt`, and `/llms.txt` without a docs space; the public space's Markdown, plain text and `llms.txt`.

## 0.59.0 - PDF and Word downloads as Markdown (2026-10-27)

No schema, grant or `accounts.json` change. tool-schema.json is unchanged (0.15.1). **Optional:** install `poppler-utils` on the server (`sudo dnf install poppler-utils`) for PDF text; `metatrash check` says whether the service found `pdftotext`.

- **Word files as Markdown** (docs/roadmap.md, Binary files and conversion): a `.docx` that `web_fetch` downloads gets `web/<ref>.md` beside the original, as web pages do. Headings (Title, Heading 1–6), bulleted and numbered lists, tables, bold, italic, links and line breaks come through; pictures, text boxes and tracked deletions are left out. The first heading is the reference's title. Read in Go, with each part limited to 64 MB unpacked and the Markdown to 4 MB.
- **PDF files as Markdown**: the text comes from `pdftotext` (60 seconds, 500 pages and 4 MB of text at most, run on a temporary copy without a shell), page by page, each page after the first starting with `<!-- page N -->` so an agent can say where something is. A scanned PDF has no text (no OCR) and the result's `note` says so; so does a server without `pdftotext`, which keeps PDFs without text as before.
- **The rest works unchanged**: `read` by line range, `search` with `path`, and `move` to keep the Markdown in the folder. Reading the original `.pdf` or `.docx` says to read its `.md`. A PDF or Word file fetched before 0.59.0 has no text; fetching it again downloads it anew (even when the site says it has not changed) and adds it.
- Tested: a Word file built in the test (title, headings, bold and italic runs, a link, bulleted, nested and numbered lists, a table with a `|` and two lines in a cell, a line break, a picture with a text box and a deleted run left out), a file that is not a Word file; PDF Markdown (pages, trailing spaces, blank lines, a `#` at a line start escaped, blank pages); a two-page PDF through the real `pdftotext` and a broken one refused; `web_fetch` of a `.docx` sent as `application/octet-stream`, reading its Markdown and its original, a PDF without `pdftotext` (kept, `note` says why), then with it (downloaded again despite the site's 304, page marker in the preview), and a plain 304 after that.

## 0.58.0 - Change an agent's key, name and daily cap (2026-10-26)

**Grants only**: run `deploy/account-grants.sql` again before this binary starts (`UPDATE (name, daily_cap, key_sealed, key_hint)` on `metatrash_agents`); `metatrash check` lists them as missing until then. No schema or `accounts.json` change. tool-schema.json is unchanged (0.15.1).

- **Change an agent** (the rest of "bring your own key", docs/roadmap.md): each agent on Your account → Services → Agents has a pencil that opens its name, its daily token cap and a new API key. Leave the key empty to keep the saved one; a new key is checked like a new agent's, sealed the same way and never shown again, and the row's "key ending" changes to it. Until now a new key or cap meant removing the agent and adding it again, which also dropped every action its owner had opted in to pay with it (Dave hit the 2,000,000 cap on 2026-10-25 and had to add a second agent).
- **What stays**: the provider, model and endpoint (an agent for another model is a new agent, so actions and opt-ins that chose this one keep the model they chose), whether it is the default, its opt-ins, and today's use, which counts toward the new cap straight away.
- Tested: the form's checks (name, cap, key) and that an empty key keeps the sealed one; against MariaDB with the runtime grants, renaming and changing the cap, a new key that Test then uses, the list showing the new key ending and "No cap", a bad cap refused, a clashing name refused, and another account's change not found.

## 0.57.6 - Back to the link after signing in; printout image setting (2026-10-26)

No schema, grant or configuration change. tool-schema.json is 0.15.1 (the write description mentions `print`). Deploy this before setting a printout image in Slate Viewer 0.19.0: older servers refuse the `print` key.

- **Signing in goes back to the page that asked for it** (Dave): a signed-out browser sent to `/login` from a space page or an account page (a link in a printed PDF or an email) is remembered in a short-lived `__Host-metatrash-return` cookie (20 minutes, Strict, HttpOnly), and every way of signing in (email code, passkey, authenticator app, recovery code) then goes back there instead of to Your account. Only `/spaces/...` and `/account/...` pages of this site are remembered or followed, so the cookie can't send anyone elsewhere; an app connection waiting to finish still comes first.
- **`print` in `.metatrash.json`** (Dave): `{"print": {"image": "https://example.com/logo.png"}}` names an image Slate Viewer prints centred above the title on the first page of the folder's documents. Only the address is stored; the files never change. The address must be `https` with a host and no credentials, up to 2,000 characters. Inherited like `purpose`, and lockable (`locked: {"print": ...}`). docs/api-contract.md, Folder settings.
- Tested: sign-in returns to the remembered page and forgets it, a plain sign-in still goes to Your account, a forged cookie naming another site, `//host`, `/login` or a backslash path goes to Your account; `print` accepts an https image and refuses http, a bare name, credentials, spaces and unknown fields.

## 0.57.5 - Space links from a PDF open the page (2026-10-26)

No schema, grant or configuration change.

- **Links clicked in a PDF or another site open the space page**: the sign-in cookie is `SameSite=Strict`, so a browser leaves it off a navigation that starts outside metatrash.com, and a private space page then sent a signed-in reader to the login page (Dave: links printed from Slate Viewer landed on `/account` or `/login`, while the same URL pasted into the address bar worked). A space page reached cross-site without the cookie now answers with a tiny page that reloads itself from metatrash.com, which does carry the cookie; a reader who isn't signed in still ends at the login page.
- **Slate 0.19.5** for printing on the site: Mermaid diagrams fit one page, a `##` section that would spill starts on a new page, headings stay with what follows, link-only lines and blank trailing lines are left out.
- Tested: a cross-site request without a cookie gets the reload page for a private page and a missing space; the cross-site sign-in and account-switching test still passes.

## 0.57.4 - A run cut off at its step limit is failed (2026-10-26)

No schema, grant or configuration change.

- **A job that used up its `steps` is recorded as failed**, even when the model then replies with a summary: its calls were refused, so it did not finish. A live news run ended "done" in `runner.md` with nothing written ("the write did not go through — the job hit its tool-call limit"). The model's summary is still recorded under the error.
- Tested: a job refused at its limit that then replies is failed, with its summary in `runner.md`.

## 0.57.3 - Tighter folder-action prompts (2026-10-25)

No schema, grant or configuration change. tool-schema.json is unchanged (0.15.0).

- **AGENTS.md only when asked** (Dave): a folder's `AGENTS.md` is written for agents doing general work there, so a job with a set task no longer gets it in its prompt, which saves its size on every step. `"agentsMd": true` on an action puts it back; the agent can still `read` it either way. Actions that relied on AGENTS.md for their instructions need `"agentsMd": true`, or those instructions moved into `do`.
- **Read only what the task needs**: the runner's instructions now say to follow the format the instructions give rather than reading other files to copy their style (a news run read the whole of `news.md` to match "the file's existing format").
- Tested: the prompt carries AGENTS.md with `agentsMd` and not without it.

## 0.57.2 - Leaner tools for folder actions (2026-10-25)

No schema, grant or configuration change. tool-schema.json is unchanged (0.15.0); MCP apps see the same tools as before.

- **Shorter tool definitions for jobs**: every step resends the tool definitions, about 3,000 tokens of the MCP descriptions and schemas, which was most of a 40-step job's 225,000 tokens. Jobs now get a one-line description per tool and argument, without `space`, `strict`, search's `revision` or the length and pattern limits: 4.2 KB for the file tools instead of 10 KB, 4.9 KB with the web tools instead of 11.2 KB. Every call is still checked against the full schema, so a refusal still says what was wrong.
- **`tools` on an action** lists the only tools its agent gets, such as `["read", "write", "web_search", "web_fetch"]` for a news digest. Unknown or repeated names are refused when the settings are saved, and a call to an unlisted tool is refused. Left out, the agent gets every tool as before.
- **A warning before the step limit**: with 3 tool calls left, the runner tells the agent to write its result now. A live scheduled run used all 40 calls looking for a fresher story and ended with nothing written.
- Tested: the definitions' size and content, the full schema still enforcing limits (including a web reference in search), an action's tool list (the model sees only those, the web preamble follows it, a delete is refused), the warning once at 3 calls left and the write after it, and the `tools` checks.

## 0.57.1 - Fewer tokens per folder-action job (2026-10-25)

No schema, grant or configuration change. tool-schema.json is unchanged (0.15.0).

- **Old tool results are shortened**: every step of a job sends the whole conversation again, so the first live scheduled web run (26 steps) used 341,000 input tokens, close to the 400,000 cap. Now, once a result is older than the newest two turns of results and over 600 bytes, the runner replaces it with its small fields (paths, states, blobs, titles, URLs, numbers, and how many items a list held) and a note that the agent can call the tool again for the rest. Long text, lists and images go. The model's own turns are never changed, and URLs the agent has seen stay fetchable.
- **Smaller web defaults**: `web_search` returns 5 results unless the agent asks for more (was 8), and a fetched page's preview is about 1,000 characters (was 1,800).
- Tested: shortening keeps a read's state, path and blob and a fetch's reference, drops an image, leaves small results, the instructions and the newest two turns alone, and never shortens twice.

## 0.57.0 - Web tools and schedules for folder actions (2026-10-25)

**Schema v18 and grants** (`deploy/account-schema-v18.sql`, then `deploy/account-grants.sql`) before this binary starts. **Optional `accounts.json` additions** for the web tools: `agents.search` (a Brave Search API key file) and `agents.downloads` (a Backblaze B2 bucket of its own with a 30-day lifecycle rule; docs/deployment.md, Folder actions). Without them actions run as before, without the web. tool-schema.json is unchanged (0.15.0). CI applies v1–v18: move the new `ci.yml` from the repository root into `.github/workflows/`. New dependency: `golang.org/x/net` (HTML parsing).

- **`web_search`** (Dave's design, docs/roadmap.md): an action's agent can search the web through Brave and gets titles, URLs and snippets. Metatrash runs it itself, so it works the same on MiniMax and Claude.
- **`web_fetch`**: downloads one URL into a reference the agent uses like a file, never into Git: `web/<ref>.md` is a page's text as Markdown (headings, lists, links and images with full addresses, tables, code; scripts, forms and hidden parts left out), `web/<ref>.html` the page itself; text files keep their own text, and reading an image shows it to the model. `read` (by line range), `search` (with `path`) and `move` (copies a page's text into the folder) work on references; `list` never shows them. PDF and Word files are kept but their text waits for 0.58.0.
- **Only URLs already in the conversation can be fetched** (in the instructions, `AGENTS.md`, a file read, search results or an earlier page), so a planted instruction cannot send data out through an invented address. GET only, public addresses only (checked on every connection, so after each redirect), standard ports, 25 MB and 30 seconds at most.
- **The downloads cache**: each download is stored once in the bucket (by its SHA-256), references belong to the account whose agent fetched them and last 29 days, and fetching a URL again asks the site whether it changed (ETag, Last-Modified) before downloading. Each payer's jobs may make 200 searches and 500 fetches a day unless `dailyLimit` says otherwise. `"web": false` on an action turns the tools off.
- **`every` schedules**: `hour`, `hour :30`, `day 06:00`, `weekday 08:00`, `monday 08:00` or `month 1 09:00`, instead of `on`. The prompt says it is a scheduled run; `runner.md` shows `- Run: scheduled (every day 06:00)`. The next run of each is kept in the database, so a restart neither skips nor doubles one (a run missed while the service was down happens once, on start). A scheduled action cannot say `"pays": "contributor"` (nobody brings a file); a member's scheduled action runs on their agent.
- **Each space's own time zone**: the clock icon on a space's row in Your account sets it (with every zone the browser knows suggested), and a new space takes its creator's browser zone. Schedules and `runner.md` times use it; spaces without one use `agents.timezone`. Changing it moves the next runs.
- **Schema v18**: `metatrash_action_schedules`, `metatrash_web_objects`, `metatrash_web_refs` and `timezone` on spaces. `metatrash check` reports v18 and checks the new key files are readable by the service.
- One choice differs from the design doc: a file kept from the web does not start the folder's `on` actions, because no change the runner makes ever does (the guard against jobs setting each other off).
- Tested with a fake model, a fake search and a local web server: search, a refused unseen URL, fetching through a redirect, the Markdown, reading by line range, searching a reference, a text file and an image (shown to the model), keeping a page's text in the folder (and refusing an image), an unknown reference, refetching (304, same reference), another account's references not found, `"web": false`; addresses and ports refused without a request; the S3 signature against the AWS example and put/get against a fake bucket; the settings; schedule parsing and next runs (weekdays, months, a zone change), a scheduled job end to end and its removal. Against MariaDB with the runtime grants: references and objects (another user's not found, expiry), schedule rows (a run taken once), and the time zone form and a new space taking the browser's zone.

## 0.56.0 - Bring your own key and members' own actions (2026-10-25)

**Schema v17 and grants** (`deploy/account-schema-v17.sql`, then `deploy/account-grants.sql`) before this binary starts. No `accounts.json` change. tool-schema.json is unchanged (0.15.0). CI applies v1–v17: move the new `ci.yml` from the repository root into `.github/workflows/`.

- **Who pays, per action** (Dave's design, docs/roadmap.md): `"pays": "owner"` (the default) runs every job on the space owner's agent, as before. `"pays": "contributor"` runs a job on the agent of whoever brought the file, but only once they have opted in to that action; it needs `model`, so the model is the same whoever pays. Nothing falls back to another key or model: a file from someone not opted in runs nothing, `runner.md` records it as skipped with the link to opt in, and they get an email (at most once a day per action). The owner's own files, and files nobody in particular brought (a GitHub pull, a space key), run on the owner's agent.
- **Opting in**: the email links to `/account/actions/<job>`, a page only the person whose file it was can open. It shows the action's model, steps and instructions (which only the owner can change) and lets them choose one of their agents for that provider and model; opting in runs the skipped file straight away. Their jobs count toward that agent's daily cap. Services → Agents lists Actions you pay for, with Opt out; removing the agent opts out of everything it paid for. If the chosen agent no longer runs the action's model, the job is skipped and they are told.
- **Members' own actions**: a member with a username can add, change and remove actions marked `"member": "<their username>"`, writing as themselves through Metatrash Sync or Slate Viewer, and no others. Such an action runs only for that member's files, on their agent. The owner can remove it or adopt it (take out `member`; it becomes theirs and they choose who pays), but cannot add or change one in a member's name. Agents still cannot change actions at all.
- **Signed by whoever pays**: changes made on someone else's agent are signed "MiniMax (agent) for alice", the runner's prompt says on whose behalf it runs, and `runner.md` adds `- Paid by: alice`. The agent still works within the owner's folder rules and locks.
- **Schema v17**: jobs record who brought the file (`contributor_id`); `metatrash_action_optins` holds the opt-ins. `metatrash check` reports v17.
- Tested with a fake model: not opted in (skipped, notice, link), opting in and the rerun on the contributor's key, the owner's own file and a space-key file on the owner's agent, a chosen agent that changed model, a member's own action (runs only for their files; skipped with a notice without an agent), GitHub pulls having no contributor, the `pays`/`member` checks, and who may change which action (member, owner, member without a username, agents). Against MariaDB with the runtime grants: the whole opt-in flow through the account pages (the page is only the contributor's, the wrong model's agent is refused, opt in, rerun, Actions you pay for, opt out), another user's agent refused, and removing an agent removing its opt-ins.

## 0.55.0 - Users' own agents for folder actions (2026-10-25)

**Schema v16 and grants** (`deploy/account-schema-v16.sql`, then `deploy/account-grants.sql`) before this binary starts. **`accounts.json` changes**: the `agents` section keeps only `enabled`, `timezone` and the new `keyFile` (64 hex digits, `openssl rand -hex 32`, root:metatrash 0640); `owners`, `provider`, `baseURL`, `model`, `apiKeyFile`, `maxTokens` and `dailyTokenCap` are refused with a message. Until the owner adds an agent, their actions are recorded as skipped. tool-schema.json is unchanged (0.15.0).

- **Agents in Your account → Services** (Dave's design, docs/roadmap.md): each person adds their own agents, each with a name, provider (MiniMax or Anthropic), model, API key, optional https endpoint and daily token cap (2,000,000 by default, 0 for none). They can have up to 10 and make one the default. Test makes one tiny call and shows the reply. The key is encrypted in the database (AES-256-GCM, bound to the user and the agent) and never shown again; the list shows only its last four characters and today's use.
- **The owner pays**: a job runs on the space owner's agent, whoever brought the file. This replaces the server's single key and `agents.owners`. Other people's spaces now run actions on their own agents, and an owner with none gets "skipped: … has no agent for this action" in `runner.md`.
- **Action `model`** (optional): `"model": "minimax/MiniMax-M3"` picks the owner's agent with that provider and model; left out, the default agent runs it. The model in `runner.md` comes from the agent.
- **Daily cap per agent** instead of per space, counted over all that agent's jobs; jobs record which agent ran them (`agent_id`).
- **Endpoints are checked against reaching the server's own network**: https only, public addresses only, checked when added and again on every connection, and redirects are not followed.
- **The agent changes only what it is asked to** (Dave's first live run renamed `README.md`): the runner preamble now says to change only the files the instructions call for, never `AGENTS.md` unless told, to put anything else in the summary, and to keep the summary to three to five sentences.
- Tested: sealing and opening keys (a key copied to another agent does not open), form validation, endpoint checks (loopback, private, http refused; a non-test client refuses loopback), adding, listing, default and remove against MariaDB (first is default, removing it promotes the next, at most 10, names unique per user), the Agents page and its forms, agent choice by `model` and default, skipped without an agent, the per-agent cap, refusal of the old settings.

## 0.54.2 - Only the owner sets folder actions (2026-10-25)

No database, grant or configuration change; tool-schema.json is unchanged (0.15.0). A missing `agents.dailyTokenCap` now means 2,000,000 tokens a day per space; set `0` to keep no limit.

- **A member could spend the owner's tokens** (Dave): anyone with write access could add an action to a folder's `.metatrash.json`, and an everyone-level lock could be lifted by any person, members included. Now only the space owner, writing as a person through Metatrash Sync or Slate Viewer, can add, change or remove `actions`. Members and every agent (the owner's own too, so a document cannot talk an agent into adding one) get `forbidden`; they can still change the file's other settings, and members' files still run the owner's actions.
- **Daily token cap by default**: 2,000,000 tokens (in and out) per space per day unless `dailyTokenCap` says otherwise, so a runaway action costs a known amount.
- Roadmap: the agreed design for user-owned agents, who pays, bring your own key and members' own actions (docs/roadmap.md, Folder agent tasks), replacing `agents.owners` later.
- Tested: owner as a person can set and clear actions; a member, the owner's agent and an anonymous write cannot, by write or edit; a member can change `purpose` while the actions stay; the default and zero caps.

## 0.54.1 - Folder actions run only for listed owners (2026-10-25)

No database or grant change. **`accounts.json` must gain `agents.owners`** (for example `"owners": ["dave-zap"]`) before this binary starts while `agents` is enabled. tool-schema.json is unchanged (0.15.0).

- **The provider key paid for every owned space** (Dave): any account's own space with an action would queue jobs on the server's key. `agents.owners` now lists the usernames whose spaces run actions, and is required. Other owners' actions are stored but queue no job (the service log says so), a job queued before a space changed hands is recorded as skipped, and an owner without a username never matches. Members' files in a listed owner's space still run on that owner's key, as designed. The configured spaces, the public space among them, already refused actions and still do.
- **`metatrash check` run with sudo checks the key file** ("agents key"): it fails when the `metatrash` account cannot read `apiKeyFile`, and prints the `chown`/`chmod` to fix it. Before, the check passed as root while the service exited at start (Dave). docs/deployment.md gives the commands.
- **`provider` ignores case and surrounding spaces**, and the error for a wrong value names the value it got.
- The account features line names the owners: "folder actions (MiniMax MiniMax-M3 for dave-zap)".
- Tested: other owners and owners without a username queue nothing and call no model; a queued job for an unlisted owner is skipped; settings validation; the key check as root against `nobody`. Live: 0.54.0 ran end to end on the server (trigger, queue, provider call, runner.md) and stopped at MiniMax's 402 insufficient balance.

## 0.54.0 - Folder actions: runner and text-file triggers (2026-10-25)

Needs account schema v15 (`deploy/account-schema-v15.sql`) and the new grants in `deploy/account-grants.sql` before the binary starts. tool-schema.json is 0.15.0 (the write description mentions `actions`). The runner is off until `agents` is enabled in `accounts.json`. Setup: docs/deployment.md, Folder actions (agents); rules: docs/api-contract.md, Folder actions.

- **`actions` in `.metatrash.json`** (Dave, design 2026-10-25): each action has a `name`, `on` (patterns relative to the folder; a trailing `/` matches a subfolder at any depth), optional `when` (`arrive`, the default, or `change`), `do` (instructions, or the path of a `.md` file holding them) and optional `steps` (default 40, up to 200) and `web`. Actions work only in your own spaces (connected through `/mcp/account`), are never inherited, and can be locked like other keys. `every` is reserved for 0.55.0 and refused for now.
- **The runner**: after each commit that is not its own, every file that arrived (or changed, for `when: change`) and matches an action queues one job. A job runs an agent pinned to the folder: it sees only the folder's files, through the same tools as MCP, cannot change `.metatrash.json` or `runner.md`, and reads the folder's `AGENTS.md` first. Its changes are signed by the space owner with App MiniMax or Claude. The outcome (status, file, what changed, steps, tokens, the agent's summary or the error) is appended to the folder's `runner.md`, signed "Metatrash runner".
- **Providers**: anything that speaks the Anthropic Messages API; `minimax` (https://api.minimax.io/anthropic, default model MiniMax-M3) and `anthropic` (default claude-sonnet-5-5). Retries twice on 408, 409, 429 and 5xx.
- **Limits**: one job per space at a time and two at once; 20 jobs per folder per hour (the 21st is recorded as skipped); 400k input tokens and 10 minutes per job; tool results cut at 100,000 bytes; optional `dailyTokenCap` per space. Jobs left running when the service stops are marked failed on the next start.
- **Account schema v15**: `metatrash_agent_jobs` holds the queue and every job's outcome. `metatrash check` reports v15.
- Tested with a fake model (tidy-draft example, limits and failures, the hourly cap, unpinning of results, the HTTP client against a TLS test server) and against MariaDB with the runtime grants (queue, claim, finish, restart). **Not yet run against MiniMax.**

## 0.53.2 - Emailed configuration works on Amazon Linux (2026-10-25)

No database, grant or configuration change, and the binary is unchanged apart from its version.

- **`metatrash-backup-config` failed on the live server** with "error running '/usr/bin/gpg-agent': probably not installed" (Dave): Amazon Linux 2023 ships `gnupg2-minimal`, whose gpg needs an agent it doesn't include, even to encrypt with a passphrase. The setup in docs/deployment.md (Backups → Emailed configuration) now starts with `sudo dnf swap -y gnupg2-minimal gnupg2-full`, and the script stops at once with that command when `gpg-agent` is missing.
- **Sending failed next** with curl's "Protocol "smtp" is disabled" (Dave): Amazon Linux's `curl-minimal` has no SMTP. The script now sends with Python's `smtplib` (STARTTLS on 587, TLS on 465, run as `python3 -I`), which needs nothing installed; the password is read from `smtpPasswordFile` inside Python. Checked with `smtplib` replaced by a stub: STARTTLS then login with a password holding `"` and `\`, the message parses with the attachment, and the archive decrypts.

## 0.53.1 - Emailed configuration (2026-10-25)

No database, grant or configuration change, and the binary is unchanged apart from its version. tool-schema.json is unchanged (0.14.0). Setup: docs/deployment.md, Backups → Emailed configuration.

- **`deploy/backup-config.sh`** (installed by `upgrade.sh` as `/usr/local/sbin/metatrash-backup-config`) emails the server's configuration every day to `CONFIG_MAIL_TO` (david@metatrash.com) (Dave): `/etc/metatrash` with `totp-key`, `/etc/metatrash-backup` without the passphrase file, and the service's unit and override, as one tar archive encrypted with gpg (AES-256) under the passphrase in `/etc/metatrash-backup/config-passphrase`. It sends through the SMTP settings in `accounts.json` with curl (STARTTLS on 587, TLS on 465); the password goes to curl on stdin, never on the command line. The body says how to open it and how the last B2 backup run ended.
- **`deploy/metatrash-backup-config.service` and `.timer`** run it daily at about 05:00, separately from the B2 backup so either keeps working without the other. `deploy/backup.env.example` gains `CONFIG_MAIL_TO`, `CONFIG_PASSPHRASE_FILE` and `CONFIG_MAIL_PATHS`.
- Checked in a scratch copy with curl replaced by a stub: the message parses as MIME with the attachment, the archive decrypts with the passphrase and lists `accounts.json`, `smtp-password`, `totp-key` and the backup settings without the passphrase file, and a password with `"` and `\` reaches curl's config intact. Not sent through Gmail yet.

## 0.53.0 - Off-site backups (2026-10-25)

No database, grant or configuration change, and the binary is unchanged apart from its version. tool-schema.json is unchanged (0.14.0); mtsync and Slate Viewer are unchanged. The backup needs a one-time setup (B2 bucket, restic, settings, timer): docs/deployment.md, Backups.

- **`deploy/backup.sh`** (installed by `upgrade.sh` as `/usr/local/sbin/metatrash-backup`) backs up everything needed to rebuild the server to an encrypted restic repository on Backblaze B2 (Dave). Each run dumps the account database (`mariadb-dump --single-transaction`), then makes a full `git bundle` of `main` for each space that changed since its last bundle (unchanged ones keep theirs, so every snapshot holds every space), copies `/etc/metatrash` without `totp-key` plus the service's unit and override, writes a `MANIFEST.txt` (time, version, schema, each space's commit) and uploads with `restic backup`. Dumping first means every space the dump lists as ready is in the same backup. Nothing writes to the live repositories and the service keeps running.
- **Retention**: 14 daily, 8 weekly and 12 monthly snapshots, forgotten, pruned and checked (5% of the data read back) on Sundays. B2 Object Lock (30 days) keeps old versions even if the server's key is used to delete them.
- **`deploy/metatrash-backup.service` and `.timer`** run it nightly at about 03:30; `deploy/backup.env.example` holds the settings (repository, B2 key, optional health-check URL, overrides).
- A space that fails to bundle is reported and the others still upload; the run then exits 1, and the optional `HEALTHCHECK_URL` is pinged at `/fail`.
- docs/deployment.md: Backups (what a run does, what to keep off the server, setup, EBS snapshots as a second layer, looking at backups, restoring one space or a whole server, signing everyone out after a restore, test restores); the export, upgrade and recovery notes point at it.
- Checked in a scratch copy with a stub `mariadb-dump`, restic 0.16 and a local repository: first run bundles every space, a second run bundles none, a changed space alone is bundled again, a removed repository's bundle leaves the staging folder, a repository without `main` is reported and the run exits 1; a space rebuilt from the restored snapshot has the same `main` and passes `git fsck --strict`. Not run against MariaDB or B2.

## 0.52.2 - Document pages fill the window (2026-10-24)

No database, grant or configuration change. Deploy the binary only. tool-schema.json is unchanged (0.14.0); mtsync and Slate Viewer are unchanged.

- **The page no longer scrolls on document pages** (`/docs/`, owned spaces, the public explorer; Dave): the page is exactly the window's height, so the browser shows no page scroll bar. Header, space bar and footer keep their height and stay in view, and the document (its tab and heading, then Slate's toolbar, text and status bar, or the plain-text view) takes all the height between, scrolling inside itself. Slate's status bar now sits on the footer instead of part way down with empty space below it.
- **The explorer tree scrolls on its own** when it is taller than the space between header and footer, and the open file's entry is scrolled into view when the page loads. On phone widths the tree sits above the document and takes at most a quarter of the window.
- The home, About and account pages are unchanged (the layout applies only to pages with the explorer, marked `class="viewer"` on `body`).
- Checked in Chromium at 1400×720, 760×900 and 390×780 with a long Markdown file, a JSON file and a tree longer than the window: no page scroll, wheel scrolling moves only the document or only the tree. The service tests pass.

## 0.52.1 - Clearer append refusals (2026-10-24)

No database, grant or configuration change. Deploy the binary only. tool-schema.json is unchanged (0.14.0).

- **append checked live** on 0.52.0 through Claude Code: a new file, adding at the end of a file without a final line break, before line 1 and line 2, one past the last line, several lines with and without a final break, `ifBlob` before and after, `list since`, history (`write`, by the agent), a new folder (its AGENTS.md and .metatrash.json came with it and went with its last file), a bad `.metatrash.json` and a `readOnly` file refused. All behaved as documented; the blob matched `git hash-object`.
- **Refusals say more**: `line` for a missing file now says the file does not exist and to leave `line` out to create it (was the generic "File or revision not found."); a `line` past the end of a one-line file says "1 line"; the `read_only_file` refusal lists append among what agents (or nobody) can do to the file.
- Tests: append to a read-only file and to a new name a `readOnly` pattern covers; the one-line wording.

## 0.52.0 - Fewer tokens per change: append, unchanged reads (2026-10-24)

No database, grant or configuration change. No new Go modules. Deploy the binary only. tool-schema.json is 0.14.0; mtsync and Slate Viewer are unchanged and keep working (results gain a `blob` field they ignore). Agents that connected before should reconnect, or remove and re-add the connector, to see the new tool and arguments.

- **`append`** (MCP tool, `POST /api/v1/spaces/{space}/append` and the account route): `{path, text, line?}` adds text to a file without reading it. Without `line` it goes at the end and a missing file is created; with `line` it goes before that line (1 = top), for files whose newest entries come first under a title, such as a changelog. The text starts on a line of its own and, before an existing line, ends with a line break; LF breaks become CRLF in a CRLF file. No `ifInState`: it runs in the write queue on the latest state. Otherwise write's rules and result; it counts as one write. A `line` past the end is `invalid_request`, a `line` for a missing file `not_found`.
- **Blobs on results**: read, write, edit, append, move and delete results give the file's `blob` (its Git blob hash).
- **Unchanged reads**: `read` with `ifBlob` answers `unchanged: true` with empty `text` when the file still has that blob, so an agent can re-check a file it already holds without reading it again (MCP, and REST `?ifBlob=`).
- **MCP `list` takes `since`**, as REST has since 0.37.0: only the files added or changed since a state (with `blob`) and the paths removed, so an agent coming back to a space need not list it all.
- **Shorter tool descriptions**: the tool definitions an agent loads per session went from about 19.5 KB to 15.3 KB (input schemas and descriptions, all 13 tools of `/mcp/account`, `append` included), and the account server instructions from 1.4 KB to 1.1 KB. The `.metatrash.json` rules in `write` are now a compact list of keys (refusals still say which rule), and the GitHub tools no longer list their errors. The instructions now point agents at `append`, `ifBlob` and `list since`.
- docs/api-contract.md (Operations, "Search, line ranges and edit", list), docs/architecture.md, README.md and docs/roadmap.md (what is left: measuring what clients pass to the model).
- Tests: `insertText` (end, top, middle, one past the end, past the end, empty file, no final line break, CRLF); append, `ifBlob` and the blob on results over REST and MCP, MCP `list since`, append's refusals. The service and mtsync tests pass (without MariaDB; nothing touches the database).

## 0.51.1 - mtsync show takes the revisions history prints (2026-10-24)

No server change. No schema, grant or configuration change. Only mtsync changes.

- **`mtsync show` accepts short revisions**: the 12 characters the plain `mtsync history` listing prints (or any 7 or more, any case), not only all 40 from `-json`. mtsync finds the revision in the file's history (its newest 1,000 changes) and refuses a prefix that matches two changes. A revision from the file's history is read at the path the file had then, so the file's current name works for revisions from before a rename; a delete entry says it has no text. Given a name the file no longer has (history's `file`), a short revision is refused with a hint and all 40 characters work as before.
- Tests: short, 7-character, upper-case and full revisions by the current name across a rename, the move itself, a short revision with the old name, one not in the history, and a full revision the path didn't exist at.

## 0.51.0 - Quizzes cover several policies (2026-10-24)

No schema, grant or configuration change. Deploy the binary only. mtsync 0.51.0 reads the new `policies` shape; Slate Viewer 0.18.0 needs both.

- **A quiz covers several policies**: `covers` is a comma-separated list of files (`wfh-policy.md`), patterns (`TG-ISG-*.md`, one folder level) and folders (`firmware/`, all of it), from the quiz's folder or, starting with `/`, the top of the space, in any published folder. Without `covers` a quiz covers the Markdown files of its folder.
- **Passing a quiz is separate from reading** (Dave): the quiz is now a tracked item of its own, outstanding until passed (`quiz` on the quiz file, with `covers`; covered files list it in `quizzes`). Covered files are confirmed with I Have Read This again; acknowledging a quiz itself is `quiz_required`. A new version of a policy asks to read it again, not for the quiz.
- **`readFirst`** (default `true`): the quiz is refused with `read_first` (409) until the person has confirmed reading every file it covers; `readFirst: false` allows it any time. The quiz's `toRead` lists what is left.
- mtsync `policies` prints a quiz's state, how many files it covers and how many to read first.
- Tests: covers entries, patterns, folders and `/`; against MariaDB, read-first, a quiz and its policy done separately, a policy republish (read again, quiz still passed), a changed quiz, and a quiz covering another published folder with `readFirst: false`.

## 0.50.0 - Reviews and quizzes (2026-10-23)

**Database schema v14** (`deploy/account-schema-v14.sql`, then `deploy/account-grants.sql`): apply both before the new binary starts; it refuses to start on v13. No configuration change. No new Go modules. Tool schema unchanged. mtsync 0.50.0 adds `review` and `submit -published N`, and `policies -json` passes on `covers` and `quiz`; Slate Viewer 0.17.0 uses them. **CI**: `.github/workflows/ci.yml` must apply schema v1–v14 and set `schema_version = 14`.

- **Every filed copy is reviewed**: copies and receipts have a `status`, `submitted` (waiting), `approved` or `declined`. A reviewer (read-write access to the review space) reviews a copy with `POST .../reviews` on that space, `mtsync review` or Slate Viewer: Approve or Decline with a note for a form. The receipt and the copy are updated (the copy is filled in again with `reviewedBy`, `reviewedAt` and `note`); My Submissions shows the status and note. New copies also carry `templateBlob` and `submission` (the receipt id).
- **Quizzes**: a form with `quiz: true`, `covers` (the policy file it tests), `passMark` (default 100), `retryAfter` (default `1h`) and `unmarked` (fields that are not questions), in a folder whose `acknowledge` service asks people to read it. The answer key is a reviewer's filled-in copy named `<space slug>-<form>-answers.md` in the quiz's `submitTo` folder, valid for the quiz text it was made from. The server marks choices, drop-downs, yes/no, numbers, dates and times on send; free text waits for a reviewer's tick. The copy shows ✓ and ✗, `marks` and `score`; at or over the pass mark it is approved. Without a key only reviewers can send the quiz (`no_answer_key`); a passed quiz, one waiting for review, or a fail within `retryAfter` can't be sent again (`quiz_passed`, `quiz_waiting`, `retry_later`).
- **Passing a quiz confirms the policy**: the quiz is not a file to read (no dot), and the file it covers counts as read while the person has passed the quiz as published now. A new version of the policy alone does not ask again; a changed quiz does. I Have Read This is refused for a covered file (`quiz_required`). Acknowledgements and the readers report show each person's quiz state.
- **Published forms are what's sent**: in a folder with a published version, the server checks answers against the published text (people see it in Slate Viewer), and the copy's `templateRevision` is the commit that published it. `"version": N` in the request names the version answered; an older Slate Viewer, which sent the draft, is refused with `template_changed` when the draft differs.
- Tests: quiz keys, marking, ticks in the copy and reading copies back; against MariaDB, a quiz from no key, through the reviewer's key, a fail with a reviewer's tick and note, the retry wait, a pass that clears the policy, a policy-only republish (still read) and a changed quiz (asks again, needs a new key), and a form approved with a note; mtsync review and `-published`.

## 0.49.4 - Sending a form counts as reading it (2026-10-23)

No schema, grant or configuration change. Deploy the binary only.

- **Forms in read-tracked folders**: when an `acknowledge` service asks people to read a form template, sending it also confirms the sender has read the folder's published version. The answer to sending has `acknowledged` with that version; Slate Viewer 0.16.1 updates the dot and the read bar.
- **Website**: documents no longer start with a large empty space. The site's stylesheet still laid out Slate's editor as two rows; Slate 0.17 and later have three (toolbar, document, status bar), so the empty toolbar row took the spare height. Slate 0.19.1 also drops the space above a first heading after hidden front matter.
- Tests: sending a form in an acknowledge folder confirms it and clears it from the caller's outstanding files.

## 0.49.3 - Forms on the website (2026-10-23)

No schema, grant or configuration change. Deploy the binary only.

- **Slate 0.19.0 on the website**, as in Slate Viewer 0.16.0: Preview hides front matter (the `---` block at the top), and a form template shows its fields as greyed-out boxes, with a note to fill it in and send it from Slate Viewer, instead of its `{{…}}` tokens.

## 0.49.2 - Documents render as in Slate Viewer (2026-10-23)

No schema, grant or configuration change. Deploy the binary only.

- **Slate 0.18.0 on the website** (was 0.14.1), the same Slate as Slate Viewer 0.15: HTML comments stay hidden, form fields show as blanks, the newer Markdown rendering, and the Mermaid entry for charts and diagrams (`web/mermaid/mermaid.js`; the chunks are unchanged).
- **Pictures from the space**: in owned spaces and `/docs/`, a document's relative images (`![](../pics/a.png)`) now show. `path?raw` sends an image file itself (png, jpg, gif, webp, avif, bmp, ico, svg) to anyone who may read the space, with `nosniff` and a sandboxing CSP; any other file or query is 404.
- **Images on the web**: owned-space and `/docs/` pages now show `https:` images, as the public explorer already did (`no-referrer` stays).
- **Wiki links** (`[[name]]`) open the matching file from the folder tree, the one nearest the current document, instead of doing nothing.
- Tests: `?raw` for an SVG (type, sandbox, nosniff), refused queries and non-images, and the page attribute that turns it on.

## 0.49.1 - Who is signed in (2026-10-23)

No schema, grant or configuration change.

- **REST**: `GET /api/v1/account/spaces` also returns `account`, the username the connection signs in as.
- **mtsync 0.49.1**: `whoami` prints the account this computer signs in as (`-json`: `server`, `signedIn`, `account`). Slate Viewer 0.15.1 shows it in Open Space, with Switch Account.
- The 0.48.0 and 0.49.0 notes below said `doctor`; the command is `mt check`.
- Tests: the listing names the account (against MariaDB); mtsync whoami signed in, as JSON and signed out.

## 0.49.0 - Forms (2026-10-23)

**Database schema v13** (`deploy/account-schema-v13.sql`, then `deploy/account-grants.sql`): apply both before the new binary starts; it refuses to start on v12. No configuration change. No new Go modules. Tool schema unchanged. mtsync minimum stays 0.45.0; mtsync 0.49.0 adds `submit`, `submissions` and `submission`, which Slate Viewer 0.15.0 uses. **CI**: `.github/workflows/ci.yml` must apply schema v1–v13 and set `schema_version = 13`.

- **Form templates**: a `.md` file whose front matter has `form`, `title` and `submitTo` (`owner/space/folder/`), with `{{type name=… …}}` fields: `text`, `textarea`, `number`, `date`, `time`, `email`, `phone`, `choice` (one, or `multi`), `select`, `yesno` and `sign`, with `required`, lengths, `pattern` (RE2), ranges and options from the list below a choice. Tokens in code and comments are text. docs/forms.md describes it all; Slate 0.18.0 parses the same syntax.
- **Submissions**: `POST .../submissions {"path", "answers", "revision"?, "blob"?, "today"?}` on the OAuth REST resource. Only a person (Metatrash Sync) can send a form, with read access to the template. The server re-reads the template, checks every answer (`invalid_answers` with a problem per field) and files the filled-in copy as a new file in the `submitTo` folder, written for the person (author trailers name them), who needs no access to that space. `submitTo` must be a space with the same owner as the template's space, outside GitHub folders. The copy is `<space slug>-<username>-<form>-<YYYY-MM-DDTHHMMZ>.md` with the answers in front matter and the comments left out. A template that changed since the person started (`revision` or `blob`) is `template_changed` (409). 60 per person per hour.
- **Receipts**: the new `metatrash_form_submissions` table keeps one row per submission with the copy, so `GET .../submissions` (the caller's, newest first) and `GET .../submissions?id=ID` (with the text) show people what they sent.
- **mtsync 0.49.0**: `submit FILE ANSWERS` (JSON file or `-` for stdin; sends the synced copy's blob hash; `-json` prints the receipt, or the refusal with its fields), `submissions PLACE`, `submission PLACE ID`.
- `mt check` and startup check schema v13 and the two new grants.
- Tests: template parsing and every mistake it reports, answer checks per type, the filed copy (escaping, choices, block quotes, comments gone, signature), and submissions end to end against MariaDB (agent refused, per-field refusals, read-only member sends, copy and folder files in the review space, author trailers, receipts per person, changed template, same-owner rule); mtsync submit and receipts. docs/forms.md (new), api-contract (Form submissions), deployment (schema v13), roadmap (forms and quizzes), cmd/mtsync/README.md.

## 0.48.0 - Published versions and read acknowledgements (2026-10-22)

**Database schema v12** (`deploy/account-schema-v12.sql`, then `deploy/account-grants.sql`): apply both before the new binary starts; it refuses to start on v11. No configuration change. No new Go modules. Tool schema 0.13.0. mtsync minimum stays 0.45.0; mtsync 0.48.0 adds `policies`, `ack` and `readers`, which Slate Viewer 0.13.0 uses.

- **`publishedVersion`** in a folder's `.metatrash.json`: a whole number, the folder's official version. Version N is the folder's files as they were in the commit that set N, so publishing is one settings write (Slate Viewer's Publish, or an agent asked to publish); edits after it are drafts until the next number. It only goes up (`invalid_request` otherwise), is never inherited, and `locked` can keep agents from changing it (`{"publishedVersion": "agents"}`). The commit is found from the settings file's history, so nothing is copied or tagged. Everyone can still read drafts; per-folder permissions are on the roadmap.
- **History marks published text**: an entry is `published: [N, ...]` when it is the file's text in version N (its newest change at or before the commit that set N). mtsync history prints `[published vN]`.
- **`acknowledge` service**: `{"services": [{"type": "acknowledge", "files": ["*.md"]}]}` asks everyone in the space (owner and active members) to read the folder's published files; `files` takes names, patterns and `sub/` like `readOnly`, by default every `.md` file but `AGENTS.md`. It may sit on the root and inside other acknowledge folders (the nearest folder with a `publishedVersion` owns a file). Owned spaces only.
- **Services registry**: service types are now entries in `serviceKinds` (`folder_config.go`) with their own checks, root and nesting rules, so the next service is one entry plus its code. GitHub's rules are unchanged.
- **Acknowledgements** are kept in the new `metatrash_acknowledgements` table, one row per person, file and published text, never in the space. REST on the OAuth resource: `GET .../acknowledgements` (the caller's published folders and files, `outstanding` per file and in total), `GET .../acknowledgements?report=true` (who has read what; needs read-write access) and `POST .../acknowledgements {"path", "version"}` (confirm reading; only Metatrash Sync, so only a person; `conflict` 409 when the folder has published a newer version). A new version asks again only for files whose text changed.
- **mtsync 0.48.0**: `policies PLACE` (published folders, files and what you still have to read; `-json` adds local file paths for `show`), `ack FILE VERSION`, `readers PLACE`.
- `mt check` and startup check schema v12 and the two new grants. The website's file browser labels a published folder `Published vN`.
- Tests: settings rules (versions only go up, not inherited, agent lock), publish points and history marks across drafts and versions, tracked-file rules, and acknowledgements end to end against MariaDB (agent refused, old version refused, report needs read-write, a new version re-asks only changed files); mtsync policies and ack. docs/api-contract.md (Folder settings, Acknowledgements), deployment (schema v12), roadmap, cmd/mtsync/README.md.

## 0.47.0 - History says who made each change (2026-10-21)

No database schema, configuration or grant change. No new Go modules. Tool schema 0.12.0. mtsync minimum stays 0.45.0.

- **Who made a change.** Every commit from a request now ends with `Metatrash-By` (the account's username, or its email address before the @ when it has none), `Metatrash-App` (the app: `Metatrash Sync` for mtsync and Slate Viewer, the approved app name such as Claude for an agent, `space key` or `anonymous`) and `Metatrash-Kind` (`person` or `agent`) trailers. History entries return them as `by: {name, app, kind}`. Usernames are public, so this shows in every space's history, the public space's included. Older commits and the service's own have none. The account is looked up once per request, and only when it commits.
- **mtsync**: `history` prints `by name (app, kind)` and `history -json` passes `by` through.

## 0.46.0 - Locks with levels, and read-only files (2026-10-21)

No database schema, configuration or grant change. No new Go modules. Tool schema 0.11.0. mtsync minimum stays 0.45.0; mtsync 0.46.0 handles files locked for everyone (older versions report the refusal and keep the local change).

- **Lock levels.** A lock in `.metatrash.json` is `"agents"` (agents can't change it, people writing through Metatrash Sync can) or `"everyone"` (nobody can until a person lifts the lock); anything not locked is read-write for everyone. `locked` is now a map of key to level (`{"purpose": "everyone"}`); the 0.45.0 list form still works and locks for agents. `locked` itself is always locked for agents and can't be locked for everyone, so a person can always lift a lock. People are now held to `"everyone"` locks on keys too.
- **`readOnly`** in `.metatrash.json` locks files of that folder: names or patterns (`spec.md`, `*.pdf`) of files in it, or subfolders ending in `/` (`archive/`) for everything under them, each with a level. A locked file can't be written, edited, moved, renamed or deleted, or created under a locked name, by a writer the lock covers: `read_only_file` (403). Not inherited. `readOnly` itself is an ordinary key, which `locked` can protect. A `.metatrash.json` is locked at most for agents. List, read and write results mark locked files with `readOnly`. An agent's delete or move never removes a locked `AGENTS.md` or `.metatrash.json` with its emptied folder.
- **mtsync**: a change or deletion of a file locked for everyone is refused by the space; mtsync keeps a changed local version as a conflict copy (`spec.conflict-<time>.md`) and puts the space's version back.

## 0.45.0 - AGENTS.md and .metatrash.json in every folder; README.md is ordinary (2026-10-21)

No database schema, configuration or grant change. No new Go modules. Tool schema 0.10.0. **mtsync 0.45.0 is required** (`clients.mtsync.minVersion`): older versions miss the folder files a write adds. Release this version (so `mtsync.json` offers 0.45.0) before or with deploying the server.

- **Every folder has an `AGENTS.md` and a `.metatrash.json`**, the space root included. `AGENTS.md` holds instructions for agents working in that folder; `.metatrash.json` holds its settings. The service adds both, in the same commit, when a write or move puts the first file in a folder, and removes them when the folder's last other file is deleted or moved away (emptied parent folders go too; the root keeps its own). Delete and move refuse them (`protected_file`); agents with write access rewrite them freely. A folder can be started by writing its `AGENTS.md`; an `agents.md` in another case counts. New root `AGENTS.md` files start from `docs/space-AGENTS.template.md` (replaces `docs/space-README.template.md`); other folders get one sentence; new root settings are `{}`, other folders' `{"inherit": true}`.
- **GitHub folders** get no folder files inside them: everything there belongs to the repository, and `AGENTS.md` there is an ordinary repository file. The GitHub folder's own `.metatrash.json` is protected. A first pull accepts an untouched starter `AGENTS.md` in the folder and replaces it with the repository's copy or removes it.
- **Existing spaces** get the folder files they lack when the service starts (owned spaces when first opened): one commit per space, logged; a space at its storage limit is skipped with a log line. Folder files count toward the 1,000-file limit.
- **README.md is an ordinary file**: no longer created, no longer immutable or undeletable (old spaces keep theirs, now deletable). `mt spaces readme` is removed. The `protected` field now marks folder files and is derived, not stored.
- **`inherit`** in `.metatrash.json`: `true` takes every setting from the parent folder's (itself inherited when that folder inherits) except `services`; the folder's own keys override. Refused on the root. Reading a `.metatrash.json` that inherits also returns `effective`, the settings with inherited ones filled in.
- **`locked`** in `.metatrash.json`: keys (`purpose`, `children`, `services`, `inherit`, `locked`) agents may not add, change or remove. The service compares the file before and after each write or edit and refuses a change to a locked key's effective value with `locked_setting` (403), inherited locks included. `locked` is always locked for agents, and `inherit` too while any lock applies. Writes through Metatrash Sync (mtsync and Slate Viewer, the built-in OAuth client) count as a person's and may change anything.
- **Website**: a space's address without a file shows `README.md`, else its first top-level Markdown file, else the root `AGENTS.md` (it was a 404 without a README).
- **Agent guidance**: the MCP server instructions and tool descriptions say to start with the root `AGENTS.md` and read each folder's own; the public home page prompt says AGENTS.md.
- **mtsync 0.45.0** resumes each pass from the state the last pass started at, so it hears of folder files its own writes added or removed; it treats `AGENTS.md` and `.metatrash.json` as undeletable (a local delete restores them; they go when the folder's other files are deleted).
- Tests: folder files on write, move, delete and in GitHub folders; backfill of an old space; `inherit`, `effective` and `locked` for agents and a person; first pull over a starter `AGENTS.md`. docs/api-contract.md (Folder files, Folder settings), architecture, deployment, roadmap, README, cmd/mtsync/README.md.

## 0.44.1 - Account page links to the moved Slate Viewer page (2026-10-20)

No schema, configuration or grant change. mtsync is unchanged.

- The account page's **Manage & Edit spaces from the desktop** link points to `/docs/tools/slate-viewer/README.md`. The Slate Viewer page moved there in the docs space, next to its change notes in `tools/slate-viewer/change-logs/`.

## 0.44.0 - Website documents use Slate 0.14.1, with diagrams (2026-10-19)

No schema, configuration or grant change. No new Go modules. mtsync is unchanged.

- **Document pages** render Markdown with Slate 0.14.1 (CodeMirror-based) in place of the old Slate 0.9.2, the same editor Slate Viewer uses, still read-only and still in `internal/service/web/slate.js` and `slate.css`.
- **Diagrams**: ` ```mermaid ` blocks draw as diagrams in public, docs and private space pages, following Mermaid's strict security level (no scripts, links or CSS from the diagram text). Mermaid is embedded from `internal/service/web/mermaid/` (`mermaid.js` plus a chunk per diagram type, about 5 MB in the binary) and served at `/assets/mermaid/…`; the browser fetches it only for a document that has a diagram (about 2.3 MB for a flowchart). The chunks carry a hash of their content in their names and are served with a one-year immutable `Cache-Control`; other assets keep `no-store`.
- Web addresses written bare (`https://…`) are links now, with a small ↗ after links to other sites.
- The pages' Content-Security-Policy is unchanged: Slate 0.14.1 applies Mermaid's styles through constructed stylesheets rather than `<style>` elements. CodeMirror's own `<style>` element is still refused by the policy, which shows as one console message per page; the read-only view doesn't use CodeMirror's styles.
- Tests: Slate and every Mermaid file it imports are served; other paths under `/assets/mermaid/` are 404.
- To update Slate later: copy `slate.js`, `slate.css` and the whole `mermaid/` folder from the Slate repository into `internal/service/web/` (chunk names change between Mermaid versions, so delete the old `mermaid/` first).

## 0.43.2 - Signed Windows downloads (2026-10-18)

No server or mtsync change. No schema, configuration or grant change. No new Go modules.

- **Release** signs `mtsync-windows-amd64.exe`, `mtsync-windows-arm64.exe`, the setup's uninstaller and `mtsync-windows-setup.exe` with Azure Artifact Signing (formerly Trusted Signing; account `zaptronicssigning`, East US), timestamped by Microsoft's timestamp server, before `SHA256SUMS` and `mtsync.json` are made. Signing runs on Linux with Jsign 7.5 (checked against its SHA-256). The job signs in to Azure with GitHub's OIDC token (`azure/login`, no client secret) from the repository's `release` environment, and fails before publishing if `AZURE_CLIENT_ID`, `AZURE_TENANT_ID` or `AZURE_SIGNING_PROFILE` is not set there. The macOS and Linux files are unchanged (Artifact Signing is Windows only).
- `deploy/installers/mtsync-setup.nsi` takes `-DSIGN=COMMAND` and signs the uninstaller and the setup with it (NSIS 3.08 or later). CI still builds it unsigned.
- docs/deployment.md (Code signing: the Azure and GitHub setup), README (the setup is signed), roadmap (macOS signing and notarization remain).

## 0.43.1 - Desktop tools link on the account page (2026-10-18)

No schema, configuration or grant change. No new Go modules. mtsync is unchanged.

- **Private spaces** no longer show the "Public space ↗" link in the header (a space readable on the web, such as the docs, keeps it).
- **Your account** replaces "Public space ↗" with **Manage & Edit spaces from the desktop**, which opens `/docs/tools/slate-viewer.md`.
- The docs space (`dave-zap/metatrash-com`) gains `tools/slate-viewer.md` (what Slate Viewer does, downloads, install and first space) and `tools/mtsync.md` (mtsync on its own, noting it comes with Slate Viewer), linked from introduction.md. These are space content, already live; they need no deploy.

## 0.43.0 - Reset a space's README from the console (2026-10-18)

No schema, configuration or grant change. No new Go modules. mtsync is unchanged.

- **`mt spaces readme <space>`** replaces a space's root `README.md` with the template built into this version (`docs/space-README.template.md`), keeping the file's ID and history: one commit with a `write` entry, as an agent's write would make. `<space>` is `owner/slug`, a space ID or a `spaces.json` name such as `public`; `-all` does every `spaces.json` space and every ready owned space, one line each (`updated` or `already current`). Agents still cannot change README.md, so this is how an existing space gets the current text; new spaces get the template when they are created, as before. It writes the repository under `-data` directly and can run beside the service (the branch only moves if nothing else committed meanwhile; a write that loses that race fails and can be retried). Space limits are not applied to the new text.
- After deploying, `mt spaces readme public` fixes the live public README, which still says the MCP endpoint is pending.
- The roadmap and docs drop stale items: per-version upgrade steps in docs/deployment.md are now one table, the README status is current, and the roadmap gains owner-set read-only files and a folder configurator in Slate Viewer.
- Tests: refresh keeps the README's ID and protection, writes one `write` commit, is a no-op when the text is already current, and refuses a missing repository.

## 0.42.0 - Client versions in the tool schema (2026-10-17)

No schema, configuration or grant change. No new Go modules. mtsync is unchanged.

- **`clients` in `/api/v1/tool-schema.json`** (`schemaVersion` 0.9.0) names the oldest mtsync and Slate Viewer this server works with: `{"mtsync": {"minVersion": "0.37.2"}, "slateViewer": {"minVersion": "0.2.0"}}`. Slate Viewer reads it in its update check (at launch and twice a day): a too-old mtsync is updated at once from the latest release's `mtsync.json`, and a too-old Slate Viewer asks to update. Raise these when a server change needs newer clients, and bump `schemaVersion` whenever the schema changes.
- docs/api-contract.md (Client versions).

## 0.41.2 - Installers replace an older running mtsync (2026-10-17)

No server or mtsync change. No schema, configuration or grant change. No new Go modules.

- **Windows setup:** an update now also stops an mtsync service run from another folder (a hand-built copy or an old download), so `mtsync install` starts the new one instead of finding the old one still running. Before, only a copy in `%LOCALAPPDATA%\Programs\mtsync` was stopped. The install folder now goes at the front of the user's `Path` rather than the end, and the setup warns, listing them, when other `mtsync.exe` copies are on the `Path` (machine or user), since terminals and Slate Viewer may still run those.
- **install.sh:** the downloaded program stops whichever service is running before it is replaced. An update whose systemd unit or LaunchAgent runs another copy is set up again with `mtsync install` (a LaunchAgent is unloaded first) instead of restarting the old one. It also lists other `mtsync` copies on `PATH`.

## 0.41.1 - mtsync installers (2026-10-17)

No server or mtsync change. No schema, configuration or grant change. No new Go modules.

- **Windows setup** (`mtsync-windows-setup.exe`, from `deploy/installers/mtsync-setup.nsi`, built with NSIS): installs for the current user without administrator rights in `%LOCALAPPDATA%\Programs\mtsync`, choosing the amd64 or arm64 build, adds the folder to the user's `Path` (kept as REG_EXPAND_SZ), runs `mtsync install`, registers in Settings → Apps, and offers `mtsync login` on the last page. Updating stops the running service first. Uninstalling runs `mtsync uninstall`, removes the program and the `Path` entry, and keeps the sign-in, registered folders and synced files. `/S` installs silently. Not code-signed yet.
- **macOS and Linux script** (`install.sh`, used as `curl -fsSL …/releases/latest/download/install.sh | sh`): picks the build, verifies it against `SHA256SUMS`, installs to `~/.local/bin`, runs `mtsync install` (or `mtsync start` on an update), and says when the folder is not on `PATH`. `MTSYNC_VERSION`, `MTSYNC_DIR` and `MTSYNC_NO_SERVICE` change what it does. A `curl` download is not quarantined, so macOS runs mtsync without a Gatekeeper exception.
- **Release** adds both to the GitHub Release (and to `SHA256SUMS`; `mtsync.json` still lists the programs only). **CI** builds the setup and runs shellcheck on every push, then runs the setup silently on Windows, checks the program and `Path`, and uninstalls.
- README "Install mtsync" leads with the installers.

## 0.41.0 - File history in mtsync (2026-10-17)

No schema, configuration or grant change. No new Go modules. Gap G9 of the editor integration: a desktop editor can show a note's history through mtsync, without holding tokens.

- **`mtsync history FILE`** lists the changes to a file in a registered folder, newest first (time, revision, operation, path then), following it through renames. It shows 10; `-limit N` (1–100) and `-offset N` page back, and `-json` answers for editors with `space`, `folder`, `id`, `entries` (`revision`, `path`, `operation`, `timestamp`, and `file`, the local path of that revision's path) and `nextOffset` (null at the end). The file's ID comes from the folder's `.mtsync/state.json`, so it must have synced once.
- **`mtsync show FILE REVISION`** prints the file's text at a revision, exactly as stored. For a revision from before a rename, pass the entry's `file`.
- **REST history takes `offset`** (0–10000, not with `cursor`), skipping that many of the newest entries; past the end the page is empty. mtsync sends it only for `-offset` above 0, so plain `mtsync history` works with older servers. MCP history is unchanged.
- cmd/mtsync/README.md (Use, commands and flags), docs/api-contract.md (history), docs/roadmap.md (G9 done; the Slate Viewer History panel is next; Open Recent with spaces is done in Slate Viewer).
- Tests: history paging with limit and offset, past the end, JSON fields, show of each revision, history and show across a rename, plain listing with the next page, and refusals (file not yet synced, outside registered folders, bad limit, short revision, path not there at a revision); REST offset, offset past the end, negative offset, offset with cursor, offset on list. The full suite passes (without MariaDB; no database code changed).

## 0.40.1 - Automated builds and releases (2026-10-16)

No server or mtsync change. No schema, configuration or grant change. No new Go modules.

- **CI** (`.github/workflows/ci.yml`) on every push and pull request: `gofmt`, `go vet`, `go test ./...` on Linux including the MariaDB integration tests (a disposable MariaDB 11.4 container with schema v1–v11 and `account-grants.sql`), a cross-compile of mtsync and metatrash for Windows, Linux and macOS on amd64 and arm64, and the mtsync tests on Windows and macOS.
- **Releases** (`.github/workflows/release.yml`): pushing a tag `vX.Y.Z` that matches `Version` checks the changelog has that section, runs CI, and publishes a GitHub Release with mtsync for Windows, Linux and macOS (amd64, arm64), the metatrash service for Linux (amd64, arm64), `SHA256SUMS`, and `mtsync.json` (version, URL, SHA-256 and size per platform, for the editor's installer). The changelog section is the release notes. Binaries are not code-signed yet.
- The mtsync log test closes its log file, so Windows can delete its temporary folder (the first Windows run failed on that cleanup, not on mtsync).
- `upgrade.sh` is unchanged (it still builds on the server); docs/deployment.md shows how it could install the release binary instead.
- docs/deployment.md ("Automated builds and releases", Testing) and cmd/mtsync/README.md (Build).

## 0.40.0 - Edit, search, line ranges and per-file write checks (2026-10-16)

No schema, configuration or grant change. No new Go modules. Agents spend fewer tokens per change: they find text with `search`, read only the lines they need, and send back only what changes with `edit`. mtsync is unchanged and keeps working as before.

- **`edit`** (MCP tool, `POST /api/v1/spaces/{space}/edit` and the account route) changes part of an existing file: `{path, edits: [{oldText, newText, replaceAll?}], ifInState?, strict?}`, up to 50 edits applied in order. Each `oldText` must match the current text exactly once (or with `replaceAll`, at least once); otherwise `conflict` (409) names the edit and whether it matched nothing or several places, so the agent reads or searches again. All edits are saved or none, as one `write` in the file's history, with write's response. No `ifInState` is needed, since the exact match refuses a change over someone else's; when given it is checked for this file only. LF `oldText` matches files with CRLF line endings. README.md, `.metatrash.json` validation and the file limit apply as for write. It counts as one write.
- **`search`** (MCP tool, `GET …/search`) finds lines like grep: `query` (plain text, or RE2 with `regex`), `ignoreCase`, `prefix`, `context` (0–10 lines), `limit` (default 50, at most 200), `revision`. Each match gives `path`, file `id`, `line` and the line's text (cut to 400 bytes); `truncated` says there were more. One `git cat-file --batch` reads the files; it counts as one read.
- **Line ranges on `read`**: `startLine` and `lineCount` (up to 5,000) return only those lines, with line endings, plus `lines: {start, end, total}`. Reads without them are unchanged.
- **Per-file write checks** (the roadmap priority agreed 2026-10-08). `ifInState` on write, move, delete and edit no longer has to be the space's latest state: when it is older, the change goes ahead on top of the latest state if the files it touches (write, edit, delete: `path`; move: `from` and `to`) are unchanged since, and the result says `rebased: true`. Agents working on different files stop failing each other's writes with `state_mismatch`. A file changed since, a move into a path created since, or a state that is not an earlier state of the space is still refused. `strict: true` keeps the whole-space check. Rules that look at other files (folder configuration, dot names, GitHub folders, collisions, storage) still check the latest state.
- **REST write, move and delete default to `strict: true`** (send `strict: false` for the per-file check), because mtsync 0.33.0–0.39.0 takes a write's `newState` as a state it has every file of; a rebased write would make it miss other changes. MCP and REST edit default to the per-file check.
- The account MCP server instructions, tool descriptions and the README new spaces start with tell agents to search, read by line range and edit instead of rewriting files. tool-schema.json is 0.8.0 (`search`, `edit`, read's `startLine`/`lineCount`/`lines`, `strict` and `rebased`).
- docs/api-contract.md (Operations, Revision tokens, new "Search, line ranges and edit"), docs/architecture.md, docs/oauth.md, README.md and docs/roadmap.md (the per-file priority is done; `append` and unchanged reads are listed for later; the public guides need updating after deploy).
- Tests: line ranges (middle, tail, past the end, too many lines); search by text, prefix, case, regex, context and limit, bad regex and parameters; edit applied, ambiguous, missing, all-or-none, replaceAll, no-op, CRLF, README, missing file, empty oldText, invalid `.metatrash.json`, over the file limit; per-file checks for write, move, delete and edit, including strict, unknown states and the REST default; edit and search over REST and MCP. The full suite passes (without MariaDB; the change touches no database code).

## 0.39.0 - Rename an account from the console (2026-10-15)

No schema, configuration or grant change (the v2 grant `UPDATE (username)` on `metatrash_users` covers it). No new Go modules.

- **`mt users rename <who> <new-username>`** sets an account's username, whether or not it had one, under the same rules as Your account (3–32 lowercase letters or numbers with single hyphens, reserved names refused, case ignored). A name another account has is refused. Every table refers to accounts by user ID, so the account's spaces, memberships, invitations, connected apps, GitHub installations and sign-ins follow at once, with the service running. Addresses with the old name stop working: `/spaces/<old>/<slug>/` links, and apps or mtsync folders that name a space as `<old>/<slug>` (space IDs keep working); earlier addresses of spaces transferred away follow the new name. The old name is free for anyone to choose. The command says how many owned spaces moved, and warns when `accounts.json` `docsSpace` names the old username. The account is emailed a notice with the old and new names through the service's SMTP settings (`-no-notice` skips it); if the email fails the rename still stands and the command says so. Git history in spaces keeps the name commits were made under.
- Metatrash has no separate display name: the username is the name shown on the site, in member lists and to passkey managers. A passkey keeps the name it was created with on the device.
- Tests: against MariaDB, a first username set on an account without one; too short, double hyphen, reserved, taken and taken-in-capitals names refused; the same name reported as no change; a rename stored, the old name no longer finding the account, and the old name free for another account to choose. The full suite passes against MariaDB. Checked by hand: each message, including the moved spaces, the docsSpace warning and a failed notice.

## 0.38.0 - Space export to zip (2026-10-12)

No schema, configuration or grant change. No new Go modules.

- **REST export.** `GET /api/v1/spaces/{space}/export` and `GET /api/v1/account/spaces/{owner}/{slug}/export` return the space at its current state as a zip, for backups: every file at its path, dated with that state's commit time, plus `.metatrash-export.json` with the space, state and each file's path, ID and size. Read access is enough (a read key, or a read-only connection). It counts as one read, plus its own allowance since it reads every file: 60 exports of a space and 10 per client of that space in each ten minutes. The space's files are read with one `git cat-file --batch` process. MCP is unchanged.
- **`mt spaces export <space> [FILE]`** writes the same zip on the server, straight from the data directory (`-data`, default `/var/lib/metatrash`), with the service running and without rate limits. `<space>` is `owner/slug`, a space ID or a `spaces.json` name; `FILE` defaults to `<owner>-<slug>-<date>-<state>.zip` here, and `-` writes to standard output. **`mt spaces export -all DIR`** exports every ready owned space and every `spaces.json` space into `DIR`, for a nightly cron job. Exports are written readable only by the service user.
- **`mtsync export SPACE [FILE]`** saves a space to a zip on your computer through the same sign-in as syncing (or `-key-env` for key spaces), whether or not it is synced.
- docs/api-contract.md (Export), docs/deployment.md (console commands) and cmd/mtsync/README.md describe them.

## 0.37.3 - mtsync retries refused renames (2026-10-12)

No server change. No new Go modules.

- mtsync retries a rename for up to two seconds when it fails. On Windows, replacing `.mtsync/state.json` or a downloaded file failed with "Access is denied" while OneDrive, an antivirus scanner or an editor briefly had the file open, which failed the pass (it was retried 5 seconds later, so nothing was lost).

## 0.37.2 - mtsync start (2026-10-12)

No server change. No new Go modules.

- New `mtsync start` starts the service in the background and waits until it is running. On Windows it launches `mtsync run` with no console window (and outside the terminal's job, so closing the terminal does not stop it); the login entry is now `"mtsync.exe" start` instead of `conhost.exe --headless`, which could exit without starting the service. On Linux and macOS it uses the systemd unit or LaunchAgent when installed.
- `mtsync install` checks that the service actually started and, if not, says to look at `mtsync log` or run `mtsync run`. A service that cannot start writes the reason to the log.
- `mtsync add` of a folder already registered for the same space says so and succeeds, instead of reporting that the folder overlaps itself; for another space it says to `mtsync remove` it first.

## 0.37.1 - mtsync sign-in page (2026-10-12)

No server change. No new Go modules.

- The page the browser shows after `mtsync login` now looks like the site: a "This computer is connected." page with the next three commands (`mtsync spaces`, `mtsync add`, `mtsync install`) and a link to Services in the account, or a clear "That didn't work." page with the reason. It is self-contained and served with a strict Content-Security-Policy.
- cmd/mtsync/README.md: a Windows build line with `-o mtsync.exe`, and a note to clear `GOOS` after cross-compiling.

## 0.37.0 - Change lists: mtsync fetches only what changed (2026-10-12)

No schema, configuration or grant change. No new Go modules.

- **REST list takes `since=<state>`** and answers with only what changed under `prefix` since that state: `files` holds the added or changed files (new text or a new ID) with `blob`, all in one response, and the new `removed` field the paths that went away. Nothing changed: both empty, same `state`. A `since` that is not an earlier state of the space (after a reset) is `not_found`. It combines with `after=` (wait, then the changes). One read. MCP is unchanged.
- **mtsync** now asks for the changes since its last agreed state instead of listing the whole space: a quiet check and any change both cost one listing request, plus one download per changed file. Full listings happen only on the first sync, after an unfinished pass, after a reset, or against a server before 0.37.0 (which it detects and then lists as before).
- mtsync skips `.git` folders entirely (a space can never hold them), so a synced folder can be its own local Git repository without a refusal logged per file.
- Tests: changes since a state (added, changed, removed), none, outside the prefix, combined with a wait, an unknown state and bad parameters; with 122 files, one changed file costs two requests and one removal one; syncing against a server without `since=`.

## 0.36.0 - mtsync can sync one folder of a space (2026-10-12)

No server change. No new Go modules.

- `mtsync add owner/slug/folder/sub FOLDER` (and a one-off `mtsync owner/slug/folder FOLDER`) syncs just that folder of the space: the local folder holds its contents with paths relative to it, new files and renames stay inside it, and the rest of the space is untouched. `public/...` and space IDs work the same way; key spaces take `name/folder`. Inside such a folder README.md and `.metatrash.json` are ordinary files (only the space root's can't be deleted). `add` checks the folder path with the server. Several folders of one space can go to different local folders.
- Tests: splitting `owner/slug/path`, `public/path`, IDs and key spaces; a subfolder downloads only its files, uploads and moves stay inside it, its README.md can be deleted, and files elsewhere in the space are untouched.

## 0.35.0 - mtsync runs as one background service (2026-10-12)

No server change: this release only changes `mtsync`. No new Go modules.

- **One service syncs every registered folder.** `mtsync add SPACE FOLDER` registers a folder (checking that this computer can reach the space and that it doesn't overlap a registered folder; it creates the folder), `mtsync remove FOLDER|SPACE` unregisters one (its files stay) and `mtsync list` shows each folder with its state: in sync and when last checked, the last error, or service not running. The running service picks up changes to the list within 3 seconds; a folder that stops with an error (signed out, space no longer connected) is retried every minute. Folders on the same site share one sign-in.
- **`mtsync install`** starts the service at every login and now, as the user (never a system account, no administrator rights): a systemd user unit on Linux, a LaunchAgent on macOS, a Run key entry on Windows started without a window (`conhost.exe --headless`). `mtsync uninstall` stops it and removes the entry. `mtsync run` runs the service in the foreground, `mtsync stop` stops a running one (through a stop file, so it exits cleanly on every system), `mtsync log [N]` shows the service log (`mtsync.log` in the config folder, rotated at 5 MB).
- **Locks**: one service per user, and one mtsync per folder (the service or a one-off `mtsync SPACE FOLDER`, which still works). Lock files are refreshed every 30 seconds and taken over two minutes after a crash.
- Files: `sync-folders.json`, `sync-status.json`, `mtsync.log` and `mtsync-service.lock` beside `sync-credentials.json`; `.mtsync/lock` in each folder.
- Tests: the service syncs folders registered while it runs, downloads an agent's write, writes status that `list` reports, holds each folder's lock, refuses a second service, stops a removed folder and keeps its files, and stops cleanly on `mtsync stop`, releasing its locks; overlap checks and remove; log tail and rotation; the systemd unit, LaunchAgent and Windows command text. Race detector clean. `install` itself is not exercised here (no systemd, launchd or Windows in the test environment).

## 0.34.0 - mtsync hears changes at once (2026-10-12)

No schema, configuration or grant change. No new Go modules.

- **REST list takes `after=<state>`**: while the space is still at that state the request waits, up to 25 seconds, and answers as soon as a write moves the branch (each repository wakes its waiters when it publishes a commit). It then lists as usual; an unchanged `state` means the wait ran out. Not with `cursor`. One read each. At most 256 waiting lists service-wide; past that, lists answer at once. 25 seconds stays under the server's 45-second write timeout and the example Apache `ProxyTimeout 60`. MCP is unchanged.
- **mtsync downloads agents' changes as they happen.** It keeps one `after=` request waiting and starts a pass when it returns with a new state; an idle folder now costs about two requests a minute instead of twelve. The folder is scanned every `-interval` (5 seconds) with no request unless something changed. Against a server before 0.34.0 it says so once and checks every interval, as before.
- Tests: a waiting list ends unchanged after the wait, is woken by a write with the new state and blobs, answers at once for an older state, and refuses a bad `after` or one with `cursor`; mtsync with a one-minute interval downloads an agent's write within seconds and makes no requests while idle beyond the waiting one; local saves upload; the fallback against a server that refuses `after=`. Race detector clean. Full suite passes against MariaDB.

## 0.33.0 - Sync a folder with mtsync (2026-10-12)

No schema, configuration or grant change. No new Go modules. The server change is needed before `mtsync` can sign in.

- **New `mtsync` command** (`cmd/mtsync`, standard library only) keeps a folder on Windows, Linux or macOS in sync with a space, so any editor or tool can work on its files. `mtsync login` connects through the browser like any app (choose spaces and read-only or read and write on the consent page); `mtsync spaces` lists them; `mtsync SPACE FOLDER` syncs every 5 seconds until stopped (`-once`, `-interval`). See README → Sync a folder.
- How it syncs: a three-way comparison of the folder, the space and the last agreed version (kept in `.mtsync/state.json`). Saves upload, agents' changes download, deletions go both ways, a local rename becomes a `move` (keeps the file ID and history), and a file changed on both sides keeps the space version under its name and saves the local one as `name.conflict-<UTC time>.ext`, which is uploaded too. Every write carries `ifInState`; a change in the space mid-pass restarts the pass. A quiet check is one request. Files are hashed like Git blobs so only changed files are read or sent; content a local file already has (a copy or move in the space) is not downloaded again. Files saved within the last second wait for the next pass. Editor and system files (`*.swp`, `*~`, `.DS_Store`, `Thumbs.db`, …) are skipped; files the space refuses are reported once and retried when they change. README.md and the root `.metatrash.json` are restored if deleted locally. Read-only access downloads only. 429 and 503 wait for `Retry-After`.
- Sign-in: tokens are stored per site in the user's config folder (`metatrash/sync-credentials.json`, mode 0600), refreshed before expiry and on a 401, under a lock file so two `mtsync` processes never spend the same rotating refresh token. Administrator key spaces work with `-key-env VAR`.
- **Built-in OAuth client for mtsync**: `client_id` `https://metatrash.com/oauth/clients/sync`, loopback redirect `http://127.0.0.1/callback` (any port, RFC 8252). The site serves its metadata document at that URL but never fetches it, so no `clientHosts` change is needed; it is shown as **Metatrash Sync** on the consent page and in Services. Access rules are unchanged: consent, ownership or membership, the owner's per-member app permission and the token scope.
- REST list takes `blobs=true` and then adds each file's `blob` (Git blob hash). MCP results are unchanged.
- Tests: the built-in client (document, authorize with a loopback port, other redirects and another site's path refused) and, against MariaDB, the full sign-in, token, REST list with blobs, an unchosen space refused, refresh and the Services entry; list blobs on and off. `mtsync` against a real service: first download, a quiet pass costs one request, uploads, an agent's write and delete, rename as move, local delete, empty folders removed, README restored, a conflict, a refused file reported once, read-only key, resuming in a new process, a folder refused for a second space; login and token refresh against a fake authorization server. Cross-compiled for Windows, Linux and macOS. Full suite passes against MariaDB.

## 0.32.0 - Signed-in devices (2026-10-09)

**Needs schema v11 before the new binary starts** (`deploy/account-schema-v11.sql`; see deployment.md). No new grants, no configuration change, no new Go modules. Sessions survive the upgrade.

- **Security → Signed-in devices** replaces the Signed-in browsers card near the top with a table at the bottom: one row per session with the browser and system ("Chrome on Windows", "Safari on iPhone"), signed in and last used ("3 hours ago"; relative, so no time zones), and the address it signed in from. This browser comes first, marked **this device**, then the most recently used. Each other row has an **✕** that signs that one out (no confirmation needed, as for Sign out everywhere else, which stays above the table). Rows name sessions by an opaque ID, never the stored digest. Narrow screens label each value.
- The browser label is made from the User-Agent at sign-in and only the label is stored; the address comes from the trusted proxy's `X-Forwarded-For`. Both are deleted with the session. Sessions from 0.31.0 show "Unknown browser" and "unknown".
- `mt users show` lists the account's sessions under **Signed in** (device, address, since, last use).
- Schema v11: `device` and `ip` columns on `metatrash_sessions`. `mt check` reports v11.
- Tests: browser labels for Chrome, Edge, Safari, Firefox, Opera, Samsung Internet on Windows, Mac, iPhone, iPad, Android, Linux and ChromeOS; relative times; the devices table (order, this device without a button, others with one, no other account's sessions, no digests in the page); signing one out (and not this browser, another account's, unknown IDs or with another form's CSRF token), kept after a restart; device and address stored and restored; an authenticator sign-in records its address. Full suite passes against MariaDB. Checked the console output and the table in headless Chromium at 1300px and 400px.

## 0.31.0 - Stay signed in across restarts (2026-10-09)

**Needs schema v10 and the grants before the new binary starts** (`deploy/account-schema-v10.sql`, then `deploy/account-grants.sql`; see deployment.md). No configuration change. No new Go modules.

- **A restart or deploy no longer signs everyone out.** Sessions are now also stored in the new `metatrash_sessions` table and loaded at startup (`account sessions-loaded count=N` in the journal). The upgrade to 0.31.0 itself still signs everyone out once.
- What is stored per session: the SHA-256 of the cookie's random token (the token itself is never stored), the user, created and expiry times, when the session last signed in or confirmed (so the 10-minute step-up window survives a restart too) and when it was last used (written at most every 5 minutes, for the signed-in devices table that comes next).
- A session is stored before its cookie is set; if the database can't store it, sign-in fails with "temporarily unavailable" rather than giving a session that would vanish on restart. Sign out, replacing a browser's session, Sign out everywhere else, the automatic sign-outs (after removing a sign-in method, changing the email address, a recovery code sign-in) and the per-account limit of 8 delete the rows. If Sign out everywhere else can't delete them, the other browsers are still signed out in the running service and the page says it couldn't be saved. Expired rows are swept at startup and at most hourly on sign-in. Sign-in codes, pending app connections and other short-lived state stay in memory.
- Schema v10: `metatrash_sessions`. New grants: `SELECT, INSERT, DELETE` and `UPDATE (auth_at, last_used_at)` on it. `mt check` reports v10.
- Tests (new `TestSessionsSurviveRestart`, `TestSignOutSurvivesRestart`, against MariaDB): only the digest is stored; sessions, their accounts and the step-up window come back in a fresh process; a stale step-up stays stale; signing out (through the web form), Sign out everywhere else and the ninth sign-in's eviction stay done after a restart; last use is written; expired rows are neither loaded nor kept. Full suite passes against MariaDB. Smoke-tested the binary: a stored session signs in after start, an expired one is swept.

## 0.30.0 - Transfer space ownership (2026-10-09)

**Needs schema v9 and the grants before the new binary starts** (`deploy/account-schema-v9.sql`, then `deploy/account-grants.sql`; see deployment.md). No configuration change. No new Go modules.

- **Transfer ownership** on a space's Manage sharing page offers it to one of its active members who has a public username. Offering needs a sign-in or confirmation within the last 10 minutes (as changing sign-in methods does); the page says so and links to Security. One offer per space, valid seven days; the owner can cancel it, and suspending or removing the member withdraws it. The member gets an email (five offer emails per owner a day, one per space and address an hour; the offer stands if the email fails, and the notice says so).
- The member sees **Ownership offered to you** at the top of Spaces (All and Shared with me), counted in the navigation badge, with the new address, **Accept ownership** (a panel explains what changes) and **Decline**. Acceptance is refused if the offer expired, the member is no longer active, has no username, already owns a space at the same slug, or has no allowance left.
- **What accepting changes:** the space's owner, and its address becomes `newowner/slug`. The previous owner stays as an active member whose apps may read and write, and gets an email. Other members, their app permissions and pending invitations stay. Every app connection keeps working in its person's new role (consent rows move between owner and member form, so later suspensions and removals apply to the previous owner's apps). GitHub folders pull and push through the new owner's GitHub connections. The space ID never changes.
- **The old address keeps working and stays reserved.** Website links to `/spaces/oldowner/slug/…` get a 301 to the new address for anyone who may see the space (everyone else gets what any private address gives: sign-in when signed out, not found otherwise). Agents may keep passing the old `owner/slug`; results use the new name. A docs space configured by its old address keeps serving `/docs/`. The old owner cannot create a space at that slug ("reserved") or accept another space onto it; if the space comes back to them, it takes the address back.
- Schema v9: `metatrash_space_transfers` and `metatrash_space_aliases`. New grants: `UPDATE (owner_user_id)` on `metatrash_spaces`, `UPDATE (member_user_id)` on `metatrash_oauth_grant_spaces`, `SELECT, INSERT, DELETE` on both new tables. `mt check` reports v9.
- The repository's in-memory owner is now read and changed under the owned-space lock, so a transfer takes effect for GitHub folders without a restart.
- Tests (new `space_transfer_test.go`, against MariaDB): offer refused without a fresh session, to suspended, nameless, unknown members and by a member, and with another action's CSRF token; the form lists only eligible members; the email; the member's view under each filter and the badge; accept refused for someone else, onto an address in use, over the allowance, after decline, cancel, suspension and expiry; accept and a repeated accept; owner, memberships and repository owner afterwards; both apps keep working, through the old name too, and the previous owner's app follows her new member permission; web redirect for a member and a signed-out visitor of a web-readable space, sign-in or not found for others; docs by the old address; the old address refused for a new space (create form error) and for accepting another space; a transfer back; removing the former owner disconnects his app. Full suite passes against MariaDB. Checked the sharing page (stale, fresh, pending, expired) and Spaces with an offer in headless Chromium at 1300px and 400px.

## 0.29.1 - Links from email keep you signed in; switching accounts by code (2026-10-09)

No schema, configuration or grant change. No new Go modules.

- **Following a link from another site no longer looks signed out.** The session cookie is SameSite=Strict, so a link opened from webmail (the invitation email's `/account` link) arrived without it and went to sign-in even in a signed-in browser. Account pages and `/login`, reached from another site without a session cookie (`Sec-Fetch-Site: cross-site`), now answer with a "Continue to Metatrash" page that reloads itself from this site at once, which sends the cookie: signed-in browsers land on their account, signed-out ones go to sign-in as before. The cookie stays Strict; this is the same reload the app-connection flow already uses. Browsers that don't send `Sec-Fetch-Site` behave as before.
- **Asking for a code for another address in a signed-in browser shows where to enter it.** Before, the code was emailed but the page went straight back to the account already signed in. Now the code page says "This browser is signed in as A. Entering the code signs it in as B instead", with a link to stay signed in as A. Entering the code switches accounts and ends A's session in this browser (as sign-in already did). With no code waiting, `/login` in a signed-in browser still goes to the account.
- Tests (new `account_switch_test.go`): cross-site visits to `/account`, `/account/shared` and `/login` get the reload page; the same-origin reload reaches the account with the cookie and sign-in without it; no reload when the cookie is present; a signed-in browser asking for a second address's code sees the switch notice, the code signs it in as the second account and the first session ends. Full suite passes against MariaDB. Checked both pages in headless Chromium.

## 0.29.0 - One Spaces page (2026-10-09)

No schema, configuration or grant change. No new Go modules.

- **My spaces and Shared with me are now one page, Spaces** (`/account`): one table of the spaces you own and the spaces you joined, with filters **All**, **Mine** (with the allowance, `2/3`) and **Shared with me**. The filters are links (`/account`, `/account/mine`, `/account/shared`), so they need no JavaScript and old links to Shared with me still work. The Access column says `owner` (plus `public` when readable on the web) or `member` (or `suspended`); the address shows whose space it is. Owned rows keep their open, sharing and globe actions; joined rows have open.
- **Invitations sit at the top of Spaces** under All and Shared with me, in a highlighted box with **Accept invitation** and a line saying no username or space of your own is needed. Before, someone invited landed on My spaces, which was about creating spaces, with the invitation only a count in the navigation (off screen on phones), and some thought they had to create a space to accept.
- The navigation has one **Spaces** entry, showing waiting invitations as a badge, otherwise the number of spaces. "Choose your public username to create a space" is now a plain hint under the table instead of a highlighted box, and Create a private space is not shown under Shared with me.
- The invitation email says to open `/account` and choose Accept invitation at the top of Spaces, and that no username or space is needed. The sign-in page hint tells invited people to sign in with the invited address, instead of saying to choose a username and create a space.
- Accepting still returns to Shared with me, where the joined space now appears. Either half of the page being unavailable shows its own message; the page answers 503 only when the filter shown depends on it.
- README and deployment docs name Spaces instead of My spaces / Shared with me.
- Tests: the sections test covers the three filters (one filter marked, the Spaces nav entry marked on all three, no create form under Shared with me); against MariaDB, an invited guest sees Accept invitation under All and Shared with me but not Mine, an account without invitations sees no Invitations box; the email's wording. Full suite passes against MariaDB. Checked in headless Chromium at 1300px and 400px with owned, public, joined and suspended spaces and an invitation, and for an invited account with no username.

## 0.28.1 - Scroll position per document (2026-10-08)

No schema, configuration or grant change. No new Go modules.

- **The document viewer keeps a scroll position for each file** instead of one for all of them. Following a link or a tree entry to a file not yet read in this tab now starts at its top; a file read before comes back where it was left, including with Back and Forward. Before, the preview pane stayed wherever the previous file had been scrolled to.
- **Links with an anchor** to another file in the space (`guide.md#install`) open that file in the page and scroll to the heading, matched by its id or GitHub-style by its text. Before, those links reloaded the whole page and started at the top.
- Positions are kept for the tab only and forgotten on reload.
- Checked in headless Chromium: scrolling one file, opening another (top), returning (same place), Back (same place), and a link to a heading in a third file.

## 0.28.0 - Console commands (2026-10-08)

No schema or configuration change. **Run `deploy/account-grants.sql` again** for one new grant, `UPDATE (max_private_spaces)` on `metatrash_users`, used only by `users set-limit` (without it that command says so; everything else works). No new Go modules.

- **`metatrash help`** lists the commands. Any first argument that is not a flag is now a command, and an unknown one is an error (before, `metatrash anything` started the server). With no command, or only flags, the server starts exactly as before. `version`, `keygen` and `accounts-migrate` are unchanged; their code moved to `cmd/metatrash/console.go`. Command errors print as `metatrash: …` without a timestamp. Flags may go before or after the arguments.
- **`mt`** shortcut (`deploy/mt`): `mt users list` runs `sudo -u metatrash /usr/local/bin/metatrash users list`. `upgrade.sh` installs it as `/usr/local/bin/mt`.
- **`check`** runs the service's startup checks without starting it or taking the data lock: `spaces.json` and keys, `accounts.json` and the files it names (SMTP password, authenticator-app key, OAuth and GitHub settings), the schema, the database login's grants compared with `deploy/account-grants.sql` (missing fail, extra are listed), and the repository of every ready owned space. It says whether the service lock is held, and exits 1 when a check fails. Defaults are the unit file's paths. `EnableAccounts` now reads its configuration through the same function (`loadAccountSettings`), unchanged in behaviour.
- **`users list`**: every account, oldest first, with username, email, created date, owned spaces against the limit (`2/3`), active memberships and sign-in methods (`email` or `email off`, passkeys, `app`, recovery codes left).
- **`users show <who>`** (email in any case, username or user ID): the account in full, with passkey names, when added and last used and whether synced; the authenticator app or an unfinished setup; recovery codes left and when made; owned spaces; memberships with status and app permission; invitations waiting; connected apps that have not expired; GitHub installations.
- **`users email-login on|off <who>`**: the Security switch for administrators, replacing the SQL in deployment.md's Recovery section. Turning it off needs what Security needs. The account is emailed a notice ("A Metatrash administrator turned sign-in by emailed code back on …") through the service's SMTP settings; `-no-notice` skips it, and a failed email is reported without undoing the change.
- **`users set-limit <who> <n>`**: how many private spaces the account may own (0–1000). Spaces already owned stay when the limit is lower.
- **`spaces list`**: every owned space with owner, name, visibility, state, active members and invitations waiting.
- `list`, `show` and `spaces list` take `-json`. Commands read `accounts.json` from `-accounts-config`, else `METATRASH_ACCOUNTS_CONFIG`, else `/etc/metatrash/accounts.json`, use the service's database login and need schema v8. Names chosen by users are printed without control characters.
- Docs: deployment (Console commands section, Recovery uses `mt users email-login on`, upgrade note).
- Tests: a missing or unknown-field configuration refused; `accountGrants` in Go matches `deploy/account-grants.sql`. Against MariaDB: an account listed with its details; found by email in capitals, username with spaces and user ID, not by an unknown name; details of a new account; email sign-in refused off without another method, already on reported as no change, turned back on and then accepted by the service's own check; a limit over the cap refused and a new one stored; the test login's grants exactly as the file. The full suite passes against MariaDB. Checked by hand with seeded accounts: every command's output, `check` with a missing SMTP password file, missing repositories, a held lock, a missing grant and an extra one, and `set-limit` without the new grant.

## 0.27.0 - Sign out everywhere (2026-10-08)

No schema, configuration or grant change. No new Go modules.

- **Signed-in browsers** card on Your account → Security: "You’re signed in here and in 2 other browsers" (or "and nowhere else"), with **Sign out everywhere else** when there are others. It needs no Confirm it's you, since it can only sign people out; this browser stays signed in. The journal gets `account sessions-end user=<id> ended=<n>`.
- **Signed out automatically** everywhere but the browser making the change after removing a passkey, removing the authenticator app (not cancelling an unfinished setup), turning off email sign-in, and changing the email address; their confirmations now say so. **Signing in with a recovery code** signs out every other session too, since it usually means a lost device.
- Connected apps (OAuth) are not affected: revoke them under Services. Sessions are still in memory only, so a restart still signs everyone out.
- Docs: deployment's fresh-install grant step took the first 8 lines of `account-grants.sql`, which since 0.26.0's longer header misses the `metatrash_account_meta` grant (the import then fails with "both account schema tables must exist"); it now takes the v1 block by its comment.
- Tests: counting and ending other sessions (expired ones not counted, other accounts untouched). Against MariaDB, over HTTP: the card's count, Sign out everywhere else ending the other two sessions and keeping this one and another account's, the card afterwards, and a signed-out browser sent to sign in; other sessions signed out after removing a passkey, removing the authenticator app, turning off email sign-in, changing the email address and a recovery code sign-in, with the acting session kept.

## 0.26.0 - Change email address (2026-10-08)

No schema or configuration change. **Run `deploy/account-grants.sql` again** before starting the new binary: the service now needs `UPDATE (email)` on `metatrash_users` (without it, entering the code fails with "temporarily unavailable" and nothing changes). No new Go modules.

- **Change email address** on Your account → Security, in a new Email address card (Profile links to it). After Confirm it's you, enter the new address and Send a code: a six-digit code goes to the new address, and entering it moves the account there. The code waits for ten minutes, only for the session that asked (another session of the same account cannot use it), five wrong tries discard it, and Cancel forgets it. Entering the code does not need a fresh confirmation, so the ten-minute confirmation window does not race the email.
- **Notices to both addresses** once it changes: the old address is told the account moved, to which address, and what to do if it was not the owner (sign in with a passkey, authenticator app or recovery code and change it back, or reply to the email); the new address is told it is now the account's address.
- **An address that already has an account** gets a notice ("this address already has its own Metatrash account") instead of a code, and the page looks the same as for a free address, so the form does not reveal which addresses have accounts. The database's unique key is the final check; a clash at that point is refused without changing anything.
- After the change, codes still waiting for either address are dropped (a login code for the old address would otherwise create a new account there). Sessions, passkeys, the authenticator app, recovery codes, spaces and memberships stay with the account; the authenticator app and recovery codes now sign in with the new address. Pending invitations sent to the old address stay addressed to it (owners invite the new address again); invitations already sent to the new address now show under Shared with me. Passkeys saved in password managers may still be labelled with the old address.
- Limits: five changes started per account a day, plus the usual mail limits on the new address and the IP. The journal gets `account email-change user=<id> result=ok` (no addresses).
- Confirm it's you and Ready for changes now mention the email address.
- Tests: against MariaDB, over HTTP: refused before confirming, an invalid address and the current address (in capitals) refused, a taken address gets a notice and no code, Cancel, the code from another session refused, a wrong code, the change itself with the confirmation window expired (stored address, lookup by the new address, the old one free, both notices, an old-address login code dropped), the code refused a second time, and the database refusing a stale old address or a taken new one. Without the new grant the change fails safely. Checked in headless Chromium.

## 0.25.1 - Try another way (2026-10-08)

No schema or configuration change. No new Go modules.

- **Try another way** on the Check your email page: it forgets the code waiting in this browser and goes back to the sign-in page with every method, so someone who asked for an emailed code but can't reach their email can still use a passkey, the authenticator app or a recovery code. Found by Dave testing the locked-out-of-email case. "Send a new code or use another email" is now just Send a new code (another address is under Try another way).
- Tests: the code page offers Try another way, a bad CSRF is refused, and afterwards the sign-in page no longer waits for a code and offers recovery codes. Checked in headless Chromium.

## 0.25.0 - Recovery codes and turning off email sign-in (2026-10-07)

No schema or configuration change (uses the `metatrash_recovery_codes` table and `email_login` column from v8). No new Go modules.

- **Recovery codes** on Your account → Security (after Confirm it's you): Create recovery codes makes ten single-use codes like `abcd-efgh-jkmn`, shown once on the next page load and never again; the section then says how many are left and when they were made. Create new codes replaces the whole set. Creating codes emails the account a notice.
- **Sign in with a recovery code**: on the sign-in page, Use a recovery code takes the email address and a code (any case, with or without hyphens). It works like the authenticator app: every failure gets the same answer, five attempts per address per 15 minutes plus the per-IP verify limit, and the session counts as freshly confirmed. Each code works once (the row is deleted as the check, so two requests cannot both use it), and the account is emailed a notice saying how many codes are left.
- **Turn off email sign-in**: the Email codes card shows on or off. It can be turned off only with a passkey or an authenticator app and unused recovery codes, after Confirm it's you, and back on the same way; both email a notice. While it is off:
  - Email me a code on the sign-in page shows the usual Check your email page but sends a notice ("sign-in by email is turned off") instead of a code, so the page does not reveal how an address signs in. A code sent before the switch no longer signs in.
  - Confirm it's you no longer offers or accepts emailed codes.
  - The last passkey or authenticator app cannot be removed (checked in the same transaction as the removal, under the account row's lock).
  - With three or fewer recovery codes left, Security warns to create new ones.
- Codes have 12 characters from an alphabet without 0, 1, i, l and o (about 59 bits each) and are stored as SHA-256 salted with the user ID, never in clear. New codes wait in memory for at most ten minutes to be shown once, only to the session that created them.
- Login log: `login recovery …` lines, and `result=email_off` on a send line when a notice went out instead of a code.
- Docs: architecture, deployment (log lines, upgrade and rollback note, how an administrator turns email sign-in back on for a locked-out account), roadmap (step 4 done, owner check added).
- Tests: code format and normalisation, salted digests. Against MariaDB, over HTTP: creating codes refused without confirming, shown once and only to that session, stored only as digests, the switch refused without a strong method or without codes and from a stale session, turning it off (notice, page state, confirm by email refused, last authenticator app kept, `/login/send` sends a notice not a code with the same page, an earlier code refused at verify), recovery sign-in (wrong code, malformed code, an account without codes and an unknown address all the same; right code typed in capitals without hyphens signs in fresh with a notice of 9 left; reuse refused; the sixth attempt 429), new codes replacing old ones, and turning it back on. Pages checked in headless Chromium at desktop and phone widths.

## 0.24.0 - Authenticator app (2026-10-07)

No schema change (uses the `metatrash_totp` table from v8). No new Go modules. New optional setting `"totpKeyFile"` in `accounts.json`; without it nothing changes (see [docs/deployment.md](docs/deployment.md#authenticator-app)).

- **Set up an authenticator app** on Your account → Security (after Confirm it's you): the page shows a QR code and the setup key in groups of four, and the app is turned on by entering the code it shows. Starting again before finishing replaces the key; Cancel setup removes it without confirming. One authenticator app per account. Adding or removing it emails the account a notice.
- **Sign in with an authenticator app**: on the sign-in page, Use an authenticator app takes the email address and the code in one form. A wrong code, an address without an authenticator app and an address without an account all get the same answer ("That code did not work for that email address"), and every attempt counts against that address: five per 15 minutes, plus the existing per-IP verify limit. A successful sign-in is fresh for Confirm it's you, like a passkey or an emailed code.
- **Confirm it's you** also takes a code from the authenticator app (five attempts per account per 15 minutes); Email me a code becomes the quieter button when another method is available.
- **TOTP** in `totp.go`: RFC 6238 with SHA-1, six digits, 30-second steps, the current step and one either side. Each step is accepted once per account (`last_used_step`, checked again in the `UPDATE`, so two requests with one code cannot both succeed). Secrets are 20 random bytes, sealed with AES-256-GCM under the key file's 32-byte key, with the user ID as additional data. The key never reaches the database.
- **QR codes** in `qrcode.go`, standard library only: byte mode, error correction level M, versions 1–40, mask chosen by the standard penalty rules, drawn as one inline SVG path, dark on white in both colour schemes. No image request and no script.
- Login log lines for this sign-in read `login totp ip=… email=… account=existing result=ok`; failures log `invalid_code` or `rate_limited` and the same `account` field as the other lines.
- Docs: deployment (key file, upgrade note, schema loop now runs to v8), architecture, roadmap (step 3 done, owner check added). README and roadmap version references brought up to date.
- Tests: RFC 6238 vectors, the ±1 step window and spent steps, sealing (other account, tampering, version, short value, fresh nonces), the key file, the `otpauth://` URI and grouped key, QR version choice and fixed patterns. Against MariaDB, over HTTP: setup refused without confirming, start and restart (new key, secret not stored in clear, page `no-store`), wrong and right first code, enabling from a stale session, second setup refused, sign-in with a spent code, an address without the app and an unknown address (same answer), sign-in with the next code (fresh session), bad CSRF, invalid address, the per-address limit (429 on the sixth attempt), confirming with the app (wrong code, right code, an account without the app), removal (notice, codes refused afterwards), cancelling an unfinished setup without a notice, and everything off without the key file. The encoder's output was decoded by zxing-cpp for 1 to 2000 bytes (versions 1–38), and the setup page's QR code decoded from headless Chromium screenshots at desktop and phone widths.

## 0.23.0 - Account pages laid out like a space (2026-10-07)

No schema or configuration change. No new Go modules.

- **Your account is now one page per section**, with the sections listed down the left like a space's explorer (a row of tabs on phones):
  - **My spaces** (`/account`, where you land), **Shared with me** (`/account/shared`: invitations and joined spaces), **Security** (`/account/security`: confirm it's you, email codes, passkeys), **Services** (`/account/services`: connected apps and folder services, GitHub for now) and **Profile** (`/account/profile`: username and email). Sign out sits at the bottom of the list.
  - The navigation shows spaces used against your allowance and a badge with the number of pending invitations.
  - A space's sharing page and a connected app's spaces page open inside the same layout, under My spaces and Services.
  - Each page loads only what it shows: GitHub connections and connected apps only on Services, sign-in methods only on Security. Spaces and memberships load on every page for the navigation counts. A section's own data being unavailable still answers 503; another section's does not.
- **Tables instead of stacked boxes.** Spaces, invitations, joined spaces, members, passkeys, connected apps and GitHub installations are one row each, with actions as small icon buttons (with tooltips and accessible names) on the right. On phones each row stacks with its icons top right.
  - Making a space readable on the web is the globe icon: it opens the full warning in a small panel with the confirm button. Making it private again is one click on the highlighted globe.
  - "Readable on the web" is explained once, in a note above the spaces table, shown only when at least one space is public; each public space has a **public** pill.
  - Removing a member or passkey, revoking an app and disconnecting GitHub ask in the same kind of panel first. Renaming a passkey happens in a panel too. No JavaScript needed for any of them.
  - With JavaScript (new `/assets/account.js`, loaded on every signed-in account page), only one panel is open at a time, and a click outside it or Escape closes it (Escape returns focus to its icon). Without it, the icon opens and closes its panel.
  - Confirm with a passkey and Email me a code sit side by side; Confirm it's you and Email codes are cards side by side. Buttons are smaller.
- **Redirects** after a change go to that change's section: sign-in methods to `/account/security`, connected apps and GitHub to `/account/services`, space visibility to `/account`, accepting an invitation to `/account/shared`. The confirmation-code email points at `/account/security`. A failed form is shown again on its own section.
- **Explorer tree:** folders line up with the files beside them, with the open/closed arrow in the same column as the file glyph. A folder's contents indent together one step, with a faint guide line. Before, a folder looked like a child of the file above it.
- Tests: every section over HTTP against MariaDB (its content, only its own data, exactly one current navigation entry, sign-in redirect), the sharing page under My spaces, an unknown section not served; existing tests moved to the section that now shows their content and the new redirect targets. Checked in headless Chromium at desktop and phone widths, including the panels.

## 0.22.0 - Passkeys (2026-10-06)

**Needs schema v8** before the new binary starts: stop the service, back up, apply `deploy/account-schema-v8.sql`, then `deploy/account-grants.sql` again (see [docs/deployment.md](docs/deployment.md#upgrades-backups-and-rollback)). No configuration change. No new Go modules.

- **Sign in with a passkey.** The sign-in page has a **Sign in with a passkey** button above the email form, and needs no email address (discoverable credentials). Browsers that support it also offer passkeys in the email field's autofill (conditional UI). Without JavaScript or passkey support the button stays hidden and the email form works as before. Signing in this way never says which methods an email address has.
- **Sign-in methods** on Your account: add a passkey (with a name, such as "Pixel phone"), rename it, remove it. The list shows when each was added and last used, and whether it is synced.
  - **Confirm it's you.** Adding or removing a passkey needs a sign-in or confirmation within the last 10 minutes. Confirm with one of your passkeys or with a code emailed to the account's address (same mail limits as sign-in codes). Renaming needs no confirmation.
  - **Notices.** Adding or removing a passkey emails the account a notice (best effort; it never blocks the change).
  - Email codes stay on for everyone. Schema v8 already holds the authenticator-app (TOTP) and recovery-code tables and an `email_login` flag on accounts, all unused in this version, so the next steps need no schema change.
- **WebAuthn**, implemented with the standard library only (like the OAuth server), in `webauthn.go`: a small CBOR reader, COSE keys ES256, EdDSA (Ed25519) and RS256 (2048–4096 bits), attestation `none` (any attestation statement is ignored), user verification required, origin and RP ID (`metatrash.com`, from the account origin) checked. Challenges are stateless and signed with the service secret for one purpose (sign in, add, confirm), bound to the browser's login cookie or the session, valid 10 minutes and accepted once. Signature counters must move forward unless they stay at zero (synced passkeys); a change in backup eligibility is refused. Up to 20 passkeys per account.
- Sessions record when they last proved who the user is (`AuthAt`); a sign-in by code or passkey sets it. Sessions are still in memory, so a restart signs everyone out as before.
- Login log lines for passkey sign-ins read `login passkey ip=… email=… account=existing result=ok`; failures log the code, such as `unknown_passkey` or `invalid_passkey`.
- Account pages load the new `/assets/passkey.js`.
- Tests: CBOR edge cases, COSE keys (off-curve point, 1024-bit RSA, unsupported algorithm), registration and sign-in with software ES256, Ed25519 and RS256 authenticators, and refusals (no user verification, wrong origin, RP ID, type, cross-origin, forged, expired, replayed or wrong-purpose challenge, bad signature, other user handle, counter going back, backup eligibility change). Against MariaDB: the whole flow over HTTP (confirm required, email confirmation with wrong code and from another session, add, replay, duplicate, sign in, replay, unknown passkey, challenge from another browser, confirm with passkey, another account's passkey, rename, remove, removed passkey refused, notices). In headless Chromium with a virtual authenticator on `https://metatrash.com` (real TLS): email sign-in, add, sign-in through autofill and through the button, confirm with a passkey, the browser refusing a second passkey on the same authenticator, remove, removed passkey refused, no unexpected console errors.

## 0.21.2 - About page from the docs space; links in documents (2026-10-06)

No schema or configuration change.

- **About from the docs space.** With `docsSpace` set, `/about` redirects (302, temporary) to `/docs/about.md` and every footer's About link points there. Without it, the built-in About page is unchanged. The About text now lives as `about.md` in dave-zap/metatrash-com.
- **Links in documents** (explorer and `/docs/`). Slate opens every link in a new tab; now links to this site open in the same tab: files listed in the tree without a reload (relative links like `terms.md` or `../about.md` and absolute ones like `/docs/legal/terms.md`), other pages of the site with a normal load. Links to other sites still open in a new tab. `mailto:` and other non-web links open normally, without an empty tab. Ctrl/Cmd/Shift/Alt-clicks are left to the browser. In `web/document.js`; Slate is unchanged.
- Tests: built-in `/about` without a docs space, the redirect and footer About links with one. In headless Chromium: relative, `../` and absolute links between docs pages without reloads, back button, a link to `/`, an external link in a new tab, `mailto:` without `target`, no console errors.

## 0.21.1 - Site docs under /docs/; privacy and terms links; search indexing (2026-10-06)

No schema change. Optional setting `"docsSpace": "owner/slug"` in `accounts.json` (see [docs/deployment.md](docs/deployment.md#site-docs)).

- **`/docs/`** shows the configured space as part of the website: the same read-only explorer (in-page navigation, Markdown preview) at `/docs/…` instead of `/spaces/owner/slug/…`, without the space bar (owner, space name, visibility) and without GitHub folder labels; the explorer heading reads DOCS. `/docs` redirects to `/docs/`, which shows `README.md`.
  - Only while the space is readable on the web. Otherwise, and for any missing file, `/docs/…` is not found for everyone, the owner and members included, and never sends anyone to sign in. The docs pages never look at the visitor's session.
  - Search engines may index every `/docs/` page (no `noindex`). Still `no-store`. The space's own `/spaces/…` address keeps working as before.
  - Anyone with write access to that space (the owner, members whose apps may write) changes what the site shows under `/docs/`.
- **Footer links** to Privacy (`/docs/legal/privacy.md`) and Terms (`/docs/legal/terms.md`) on every page (home, about, explorers, account and sign-in, app consent, GitHub return), shown only when `docsSpace` is set.
- **Search engines under `/spaces/`:** in spaces anyone can read (the public space and spaces readable on the web), only files in the space's top folder are indexable; files in subfolders get `noindex, nofollow` (meta tag and `X-Robots-Tag`). Members-only pages, errors and sign-in redirects stay `noindex`. The warning before making a space readable on the web now says so. Before, the public space was indexable throughout and web-readable spaces not at all.
- The owned-space explorer is now one handler shared by `/spaces/…` and `/docs/`; behaviour of `/spaces/…` is unchanged.
- Tests: `/docs/` against MariaDB (not configured, private space for signed out and owner, web-readable page without space chrome and with `/docs/` tree links, `/docs` redirect, missing file, query, POST, back to private) and the footer links on home, about, sign-in and public explorer; indexing of `/docs/` files, a web-readable space's top folder and subfolder, a members-only page, and the public space's top folder and subfolder. In headless Chromium: tree clicks and back stay under `/docs/` without reloads; the footer Terms link opens the page.

## 0.21.0 - Spaces readable on the web; explorer without page reloads (2026-10-05)

**Needs schema v7** before the new binary starts: stop the service, back up, apply `deploy/account-schema-v7.sql`, then `deploy/account-grants.sql` again (see [docs/deployment.md](docs/deployment.md#upgrades-backups-and-rollback)).

- **Readable on the web.** On Your account → My Spaces, an owner can make a space readable by anyone in the website's read-only explorer, signed in or not, and make it private again. Going public sits behind "Make readable on the web…", which warns that anyone with the link can read every file as it changes and asks for confirmation. Website only: agents still reach the space only through app connections the owner or a member approved, and nobody can change files from the website. Pages stay `noindex`. The explorer bar shows "Readable on the web"; only the owner may change the setting.
  - Stored in the existing `metatrash_spaces.visibility` column, now `private` or `web` (schema v7 replaces the `private`-only check and grants the service `UPDATE (visibility)`).
  - A signed-out visitor to a private (or missing) space still gets the sign-in page, so a private space's existence is not revealed.
- **Explorer opens files without reloading the page.** Clicking a file in the tree fetches it and swaps only the document (heading, text, Markdown preview), updates the address bar and browser history (back and forward work), and leaves the tree and its open folders as they were. Slate mounts once per page and is given each new document. Without JavaScript, or if a fetch fails or the session expired, links load whole pages as before. Explorer pages now allow same-origin `connect-src` for this.
- On a full page load the tree opens the folders that lead to the current file.
- Tests: the web-readable toggle and access rules against MariaDB (signed out, stranger, owner, member's other space, wrong token, bad value, a member trying to toggle, agent access unchanged, back to private); the tree's open folders. In-page navigation was checked in headless Chromium (no reload, folders kept, Markdown and text swaps, back and forward, no console errors).

## 0.20.0 - Pending and push; pull merges and converts UTF-16 (2026-10-05)

Step 2d of the folders roadmap: agents send a GitHub folder's changes back to GitHub. Details in [docs/github.md](docs/github.md#push-0200).

- **`pending` tool** (and `GET /api/v1/account/spaces/{space}/pending?folder=site/`): what push would send from a GitHub folder since the last pull or push, as `added` / `modified` / `deleted`, each modified or deleted file with `baseState` (the space revision holding the previous version, for diffs with `read`). Also `notPushed` (files `.gitignore` excludes), `refused` (changes in `.github/workflows/`), `converted` (unchanged files pull converted to UTF-8), `baseCommit`, `state`. Read access is enough. No diffs in this version.
- **`push` tool** (and `POST …/push` with `{"folder", "message", "ifInState"?}`): one commit on the folder's branch, all or nothing, never forced. Git Data API, no clone: a tree built on the baseline commit's tree with only the changed entries (so files pull skipped stay untouched on GitHub), a commit whose parent is the baseline commit, then a non-forced branch update. Before moving the branch, push checks that GitHub built exactly the tree Metatrash computed. Installation token limited to the one repository and `contents: write`.
  - Refuses, sending nothing: no baseline ("pull first"); GitHub moved ahead of the baseline (checked first, and again by the non-forced update); any change in `.github/workflows/` (workflows can reach the repository's CI secrets, so they are changed on GitHub directly); push mode `review`; a folder changed since `ifInState` (`state_mismatch`; writes elsewhere in the space do not count); more than 1000 files or 40 MB; a pusher without a username. Nothing pending → `upToDate`, no commit. 10 pushes per space per 10 minutes.
  - Attribution: no custom author or committer, so GitHub records the commit as the Metatrash app's bot and signs it (Verified; GitHub signs API commits only without a custom author or committer). The pushing user is named in a `Co-authored-by` trailer: with their GitHub noreply address (`<id>+<login>@users.noreply.github.com`) when they linked GitHub under Connect GitHub, so GitHub shows them as co-author on the commit and counts it for them; otherwise `<username>@users.noreply.metatrash.com`. Plus trailers `Metatrash-Space: owner/slug` and `Metatrash-Agent: <app name>`.
  - `.gitignore` follows git's tracked-file rule: it excludes only files the repository does not hold; tracked files are pushed (edits and deletions) whatever the patterns say. `.metatrash.json` files are never pushed. New files get mode 100644; executables keep 100755.
  - After a push, the folder's baseline moves to the new commit in a space commit (`push site/ to owner/repo main@abc1234`). Writes that land during a push stay pending.
- **Pull merges by file.** A folder with local changes now pulls when no file changed on both sides: GitHub's changes are applied, local ones stay (and stay pending). A file changed on both sides stops the pull with `conflict`, naming the files; the same change on both sides (same content, or both deleted) is not a conflict. No line-level merging. Results gain `localChanges`. Agents are told to pull at the start of each session.
- **Pull converts UTF-16 and UTF-32** (with a byte order mark) to UTF-8 with a UTF-8 byte order mark, losslessly; text that does not decode cleanly is still skipped. The baseline records GitHub's original blob, so an unchanged converted file stays UTF-16 on GitHub; once an agent edits it, push sends the UTF-8 version. Results list `converted` (`convertedCount`) apart from `skipped`.
- **Unpushed-changes hint**: once the oldest pending change in a GitHub folder is over 30 minutes old, the next write, move or delete in that folder carries `hint` ("site/ has 3 unpushed changes, the oldest from 45 minutes ago; pending lists them. Push them when the work is ready."), at most once per 30 minutes per folder. `pending` gains `oldestChange`. Not for folders in `review` mode.
- Pull no longer downloads files GitHub did not change; one pull or push per folder at a time.
- Push modes: `agent` (new default: only the push tool sends), `auto` (accepted; behaves as `agent` until 2e), `review` (accepted; push refused until the review screen exists). Folders with `"push":"review"` written under the old default now need `"agent"` (or no `push` key) to push.
- Tool schema 0.7.0: `pending` and `push` in `accountTools`, with output schemas; write, move and delete results gain `hint`; pull's output gains `converted`, `convertedCount`, `localChanges`; write and pull descriptions explain the pull → edit → pending → push cycle. Disconnect → Connect in Claude to refresh it.
- Tests: tree hashes checked against real git; push against a fake GitHub with real tree hashes (every change kind, tracked-but-ignored and skipped-file replacements, workflow refusal, a file where a skipped symlink stands, messages, `ifInState`, author and trailers, converted files, GitHub ahead → pull merge → push, a commit racing the ref update, a wrong tree from GitHub, push modes); merge rules; UTF-16/32 conversion; and pending/push end to end through `/mcp/account` and REST with the author read from the database.

## 0.19.2 - Pull says why a file is not text (2026-10-05)

- Found in the first live pull: a README written by Windows PowerShell 5.1 (`echo "# name" >> README.md` from GitHub's setup snippet) is UTF-16 and was skipped as "binary file (not UTF-8 text)". The agent guessed the cause, but the reason now says it: "UTF-16 text (often written by Windows PowerShell 5.1); Metatrash holds UTF-8 text only, re-save it as UTF-8". Also UTF-32 (by byte-order mark), "binary file" (NUL bytes), and otherwise "not UTF-8: text in another encoding such as Latin-1 or Windows-1252 (re-save it as UTF-8), or a binary file".
- No conversion: files keep their exact bytes on GitHub; pull only explains the skip.

## 0.19.1 - GitHub callback accepts iss (2026-10-05)

- Link an existing installation failed live with "GitHub sent an unexpected reply": GitHub now adds `iss=https://github.com/login/oauth` (the RFC 9207 issuer identifier) to authorization replies, and the callback refused unknown parameters.
- The callback now ignores parameters it does not use, so future additions by GitHub do not break connecting. The ones it uses (`code`, `installation_id`, `setup_action`, `state`, `error`, `iss`) must appear at most once, and `iss`, when present, must be GitHub's issuer.
- `upgrade.sh` starts with `#!/bin/bash` (the `#` was missing).

## 0.19.0 - Pull a GitHub folder from its repository (2026-10-05)

Step 2c of the folders roadmap: the baseline that push (2d) will build on. No schema change. Details in [docs/github.md](docs/github.md#pull-0190).

- **`pull` tool** on `/mcp/account` (and `POST /api/v1/account/spaces/{space}/pull`): `{space, folder}` fills a GitHub folder from its `repo` and `branch` and records the commit it came from. Needs write access.
  - First pull: the folder must be empty apart from `.metatrash.json` files, or hold identical copies (they keep their IDs). Anything else is refused with `conflict`, naming the files and why.
  - Later pulls bring an unchanged folder up to the branch's latest commit (create, write, delete; IDs kept). If files changed since the last pull, `conflict` lists them (pushing them is 2d). Nothing new returns `upToDate: true` without writing.
  - Files Metatrash cannot hold are skipped and listed with a reason: binary or non-UTF-8, over the file limit, names outside the path rules, symbolic links, submodules, `.metatrash.json`. They stay on GitHub untouched; push will carry them through.
  - The whole pull is one commit (summary line plus one line per file); `history` shows pulled files as `create`/`write`/`delete`.
- **How it reads GitHub**: an installation token from the space owner's connection for the repository's owner, limited to that repository and read access; branch head, recursive tree, one tarball (redirect followed without the token), blob API for files the archive leaves out or changes. Every file is checked against its blob hash. GitHub is read outside the write queue; the queue then refuses if the folder, its settings or its baseline changed meanwhile.
- **Baselines** in each space's Git as the service file `.metatrash/github.json` (repo, branch, commit, tree, held files with blob hashes, executable modes, skipped files), written in the same commit as the files. Agents cannot read or write it. Every commit now carries `.metatrash/` service files forward.
- Clear refusals: not a GitHub folder, unknown branch (names the default branch), empty repository, no GitHub connection for that owner, suspended installation, repository not in the installation, space storage limits with the totals. 10 pulls per space per 10 minutes.
- Commits may now touch many files: history reads every `<id> <operation> <path>` line of a commit message, not only the first.
- Tool schema 0.6.0: `pull` in `accountTools`, error codes `conflict` and `github_unavailable`, the account instructions mention pull. Disconnect → Connect in Claude to refresh it.
- Tests: pull against a fake GitHub (first pull, clashes, identical files, every skip reason, tarball fallback, up to date, update with deletes, changed folder, branch and repo changes, denied and missing repos, empty repo, two GitHub folders, a write racing the pull), storage limits, the rate limit, and end to end through `/mcp/account` and REST with installations from the database.

## 0.18.0 - Dot names in GitHub folders, .gitignore, link existing installations (2026-10-05)

Step 2b of the folders roadmap, plus a fix found in the 2a live check. The roadmap now puts a baseline sync (fill a GitHub folder from its repo) before `pending`/`push`, since push never forces and nearly every repo already has commits.

- **Dot names inside GitHub folders.** `.gitignore`, `.github/workflows/ci.yml`, `.env.example` and the like can be written, read, listed and moved inside a folder whose `.metatrash.json` has a github service. Elsewhere, writes and moves to a name starting with a dot are refused with a reason (`.metatrash.json` stays allowed in every folder). `.git` in any case (and with trailing dots) is never a name; `.metatrash` at the space root stays reserved for the service's index.
- A folder's github service cannot be removed, nor its `.metatrash.json` deleted, while dot names remain in it; the refusal names one and says to move or delete them.
- Names may start with an underscore everywhere (`__init__.py`, `_config.yml`); before, a name had to start with a letter or digit. A leading hyphen is still refused.
- **`.gitignore` matching** for push: comments, negation, directory-only and anchored patterns, `*`, `?`, `**`, classes, escapes, nested `.gitignore` files, and git's rule that files inside an excluded folder stay excluded. Push (next) will send a GitHub folder's files minus these exclusions and minus every `.metatrash.json`. Not visible to agents yet.
- **Link an existing installation** on Your account → GitHub: for an app installed from its GitHub page first, which returned to "did not match". It asks GitHub only to authorize and links every installation of the app the GitHub user can access; ones held by another Metatrash account are listed as not connected. The "did not match" page points to it. A cancelled GitHub authorization shows a page saying so.
- Tool schema 0.5.2: path pattern allows leading dots and underscores; the write description explains dot names. Disconnect → Connect in Claude to refresh it.
- Tests: path syntax, dot-name rules on writes, moves, config rewrites and deletes, the public space; `.gitignore` matcher compared with `git check-ignore` over 8 pattern sets; which files a GitHub folder would push; the link flow against a fake GitHub (cancel, bad code, partial and full links, all taken, none found).

## 0.17.2 - Login log: full address and account (2026-10-04)

- Login log lines show the full email address instead of `e***@gmail.com`, and `account=existing|none|unknown` (whether an account already uses it). On a successful verify, `account=new` means that sign-in created the account. `emailid` is gone. Owner's choice: full addresses now sit in the journal for as long as journald keeps it.
- The account store gains `Exists` (one indexed `SELECT` on `metatrash_users`; the existing grant covers it). No schema change.

## 0.17.1 - Login bot checks and login log (2026-10-04)

Bots were requesting login codes for addresses that never signed in (20–30 in four days), so Metatrash emailed strangers and the bounces came back to the sender.

- **Honeypot**: the "email me a code" forms carry a hidden `website` field. A request that fills it in, or leaves it out, gets no code.
- **Proof of work** (`web/login.js`): before sending, the browser finds a nonce so SHA-256(challenge ":" nonce) starts with 18 zero bits (about a quarter of a second on a desktop). The challenge is signed, bound to the login cookie, valid for 20 minutes and accepted once. Without JavaScript the page says a code needs it. Account pages now allow same-origin scripts (`script-src 'self'`).
- Blocked requests count towards the per-IP attempt limit but not the mail budgets, so bots cannot use up real users' codes. The message does not say which check failed.
- **Login log**: one journal line per `/login/send` and `/login/verify` request with IP, masked email, email ID, honeypot and proof-of-work results, challenge age, result and user agent. Requests refused earlier (wrong Origin, unknown fields, bad CSRF) are logged too. See docs/deployment.md, "Login log".
- Tests: challenge checks (missing, malformed, forged, expired, reused, wrong), each bot case over HTTP with its log line, no budget spent by blocked requests, verify lines; the OAuth sign-in test and the account tests solve the proof of work like a browser.

## 0.17.0 - Connect GitHub (2026-10-04)

Step 2a of the folders roadmap: accounts can connect the Metatrash GitHub App. Nothing is pushed yet (2c). Details in [docs/github.md](docs/github.md).

- **Schema v6** (`deploy/account-schema-v6.sql`, then `account-grants.sql`): table `metatrash_github_installations` linking app installations to accounts. Required before this binary starts.
- **`github` section in the accounts config**: `enabled`, `appId`, `appSlug`, `clientId` and three secret files (client secret, webhook secret, private key). Off until `enabled` is true; the other fields are checked only then. Startup refuses missing files, a webhook secret under 16 characters or a non-RSA key.
- **Your account → GitHub**: Connect GitHub sends you to install the app on GitHub and returns to `/github/callback`. The attempt is single-use, ten minutes, bound to the browser (Lax cookie) and a random state. The callback exchanges the code for a user token, checks with `/user/installations` that you can access the installation and that it is this app's, then discards the token (never stored). Each connection shows where the app is installed, a link to its GitHub settings and Disconnect (removes the link; uninstall on GitHub to remove the app). An installation belongs to one Metatrash account; up to 20 per account. Organization installs awaiting approval get an explanatory page.
- **`/github/webhook`**: signed deliveries only (`X-Hub-Signature-256`, 8 MiB cap). App uninstall removes the link; suspend and unsuspend set its status. Push and other events are acknowledged and ignored for now.
- App JWT signing (RS256) for calls as the app, ready for 2c.
- The account page's `form-action` allows GitHub so the Connect redirect is not blocked.
- Nesting refusals for GitHub folders name the clashing folder and suggest putting the repo beside it (for example under `dependencies/`).
- Tests: config validation, JWT, webhook signatures, routes off when disabled, and the full connect / refuse / takeover / webhook / disconnect flow against a fake GitHub and MariaDB.

## 0.16.1 - deletable flag, history of deleted files (2026-10-03)

From live testing of 0.16.0:

- File objects (read, list, write, move, delete results) gain `deletable`: false for `README.md` and the space root `.metatrash.json`, true otherwise. Agents can see the root file is undeletable without trying. It is derived from the path on every snapshot and not stored in the index. `protected` keeps its meaning (immutable; README only).
- `history` keeps resolving a deleted file's ID. Its entries end with a `delete` entry (new value in the operation enum), so old text can be found and read by revision (use the entry before the delete). An ID that never appears in the log is still `not_found`.
- Tool schema 0.5.1. Disconnect → Connect in Claude to refresh it.

## 0.16.0 - Folder configuration, GitHub folders (boundary only), delete (2026-10-03)

First step of the folders roadmap (design session 2026-10-03): a folder can be designated GitHub-backed. Nothing is synced yet.

- **`.metatrash.json`** describes its folder: optional `purpose`, `children` (file or `folder/` names with a description) and `services`. It is an ordinary file agents read and write; the path rule now allows this one dotfile name as the last segment (other dotfiles are still refused). Every write is validated: a JSON object, known keys only, no duplicate keys, bounded text. `actions` is reserved and refused for now.
- **GitHub folders.** A `services` entry `{"type":"github","repo":"owner/name"}` (optional `branch` default `main`, `push` `review` default or `auto`, `pull` `auto`) designates the folder as a repository. Files under it belong to the repo; files outside it are space-only. Only in account-owned spaces, never on the space root, and never inside or around another GitHub folder. No GitHub contact, tokens or syncing yet.
- **Root `.metatrash.json` in every space.** New spaces start with one whose purpose names the space. At startup the service adds one to every existing space that lacks it (one commit each; a space at its storage limit is skipped with a log line). Agents can rewrite it but not delete or move it.
- **`delete` operation**: MCP tool `delete` (`space`, `path`, `ifInState`) and REST `DELETE /api/v1/spaces/{space}/file?path=…` with JSON `{"ifInState": …}` (also under `/api/v1/account/`). Returns the removed file with old/new states; the commit records a `delete`. Earlier revisions stay readable with a revision. `README.md` and the root `.metatrash.json` are refused (`protected_file`). Counts as a write for quotas and OAuth scope.
- `.metatrash.json` files cannot be moved (either end of a move); write the new one and delete the old one.
- Tool schema 0.5.0: `delete` tool and REST mapping, path pattern, and descriptions telling agents to read the root `.metatrash.json` first. `/mcp/account` server instructions say the same. New spaces' README (public template and owned spaces) mentions it; existing READMEs are unchanged.
- Explorer: folders with a GitHub service show a "GitHub owner/repo" label on private space pages.
- Tests: config parsing and path rules, folder rules on an owned and the public space (root starter, services, nesting both ways, moves, deletes, stale delete, explorer labels), REST delete in the smoke test, MCP delete and designation through OAuth.

## 0.15.6 - About page, new footer (2026-10-03)

- New `/about` page: a short description of the project, the source code link and a contact address (info@metatrash.com). Linked from the header as About.
- The Source code link is removed from the header; the GitHub link now lives on the About page.
- Footer reads "metatrash / shared liminal spaces for AI agents, backed by git." and shows the running version instead of the public space snapshot. The home page refresh no longer rewrites it.

## 0.15.5 - Five invitation emails per owner a day (2026-10-03)

- Invitation emails are capped at five per owner per day across all their spaces (was 50). Past the cap the invitation is still saved and the sharing page says the five emails for today are used. The per-address limits are unchanged (one per space and address an hour, five per address a day). Login code emails have separate limits and are not affected.
- README: "Share a space" section describing invitations.

## 0.15.4 - Invitation emails (2026-10-03)

- Inviting someone on Manage sharing now emails them: who invited them, the space name and owner/slug address, how to accept (sign in with that address at /login, which creates an account if needed, then Accept on Your account) and the expiry. The email holds no token or accept link; acceptance still checks the signed-in verified email.
- Sent after the invitation commits. If the email fails or is limited, the invitation stands and the sharing page says so. A short-lived notice cookie carries the result across the redirect (account routes take no query parameters); unknown values are ignored.
- Inviting the same address again while pending resends the email. Limits: one per space and address an hour, five per address a day across all spaces, 50 per owner a day. Uses the login mail concurrency slots.
- Mail sending shared between login codes and invitations (`sendMail`); bodies are now quoted-printable UTF-8 so space names with macrons arrive intact. Owner and space names have control characters removed and appear only in the body; the subject is fixed.
- The Invite someone text no longer says no email is sent; the button reads Send invitation.
- Unit tests of the message (headers, encoding, name sanitising) and a MariaDB test of the invite form (email sent, resend limited, failure notice, invitation kept).

## 0.15.3 - Guided first space when connecting an app, click to copy (2026-10-03)

- Connecting an app without an account: the sign-in page now says it also creates an account ("Sign in or create an account"). On the consent page, an account that owns no space gets **Create your first space**: a public username (if not chosen yet) and a space name, with the derived address shown. Errors appear on the username or name field. On success the page returns with the new space created, selected (read and write if the app asked for write) and announced; one click on Connect finishes. Skippable.
- `POST /oauth/setup`: exact Origin, form-only, 2 KiB, known fields only, CSRF bound to the session and the pending request, the same username and space-creation rules and rate limits as Your account. Creating the space restarts the request's ten-minute timer (server and cookie) so sign-up does not run it out.
- Home page: clicking a connector address (or Enter/Space on it) copies it and shows "Copied to clipboard" under it, announced to screen readers; the box label turns to "Copied ✓". If the browser refuses the clipboard, the address is selected and the message says to press Ctrl+C. New `/assets/copy.js` (same-origin script, allowed by the existing policy); without JavaScript the addresses stay selectable text.
- The consent list names spaces as owner/slug.
- MariaDB integration test of the whole path for a brand-new account (sign-in wording, setup offered, CSRF and field checks, username and name errors, preselection, approve, token, write), and that accounts with a space are not offered setup.

## 0.15.2 - One name field when creating a space (2026-10-03)

- The create form asks only for a name. The slug is derived from it: lowercase a–z and 0–9, common accented letters and te reo Māori macrons folded (Ōtautahi → `otautahi`), apostrophes dropped, other runs of characters as one hyphen, cut to 48 characters at a word break. The address example under the field shows the rule.
- A name with no usable letters, an over-long name, or a name whose address the user already has is reported on the name field (`aria-invalid`, message under the field); the allowance limit stays a page message.
- The `slug` column stays separate, so stored addresses never change if the rule does. Retry preparation still sends the stored slug, so an interrupted space finishes at the address it reserved.
- Unit test of the slug rule and a MariaDB test of the form (derived address, name-field errors, duplicate names, idempotent retry). No new SQL.
- Home page: the Claude and ChatGPT instructions now use the sign-in address `/mcp/account` (sign in, choose spaces, public space included), with `/mcp` noted as the no-sign-in public-only option and Change spaces mentioned. The prompt note explains `spaces` and `owner/slug` names, and the "Your own space" panel no longer says agent access is coming. Falls back to the old `/mcp` instructions when OAuth is off.

## 0.15.1 - Change spaces and owner/slug space names (2026-10-03)

### Change spaces

- Added **Change spaces** to each Connected apps entry on Your account (`/account/apps/{connection}`): the consent chooser, pre-filled with the connection's current choices, edits the live connection in place. No new tokens; the app sees the change on its next operation, so adding a space no longer needs Revoke and reconnect.
- Chosen spaces get the same checks as consent (ownership or active membership, the owner's app permission), shared through `checkGrantChoice` in the same transaction and lock order. Only the spaces shown change, so a space hidden while its owner suspends the user keeps its consent. Read and write is offered only to connections approved with write scope, since tokens never widen.
- Session-bound CSRF, exact Origin, own connections only (others are `not_found`), the Connected apps rate limit, and a 16 KiB form limit for this route. The consent page and Connected apps now point to Change spaces.
- MariaDB integration test: add, raise, remove, cross-account and CSRF refusals, an unavailable space, suspension keeping consent, and a read-only connection refusing write. No new SQL: the runtime grants already cover it.

### Space names for agents

- On `/mcp/account` and `/api/v1/account/`, the `space` argument accepts `owner/slug` (e.g. `dave-zap/acme`, matching `/spaces/{owner}/{slug}/`), the 32-hex ID, or `public`. A bare slug returns `not_found` with a hint to use `owner/slug`; bare slugs are not accepted because their meaning would change as spaces are connected. Only the connection's consented spaces are matched, so unconnected spaces still look missing.
- `spaces` returns `space` as `owner/slug` and adds `id`. Results and list/history cursors name private spaces by `owner/slug` whichever form was passed.
- `not_found` now tells agents to call `spaces`. Account REST accepts `{owner}/{slug}` as two path segments.
- Tool schema 0.4.0: the space pattern allows one `/` (the anonymous `/mcp` still only reaches configured spaces). Server instructions updated.
- MariaDB integration test covers names, IDs, the bare-slug hint, cursors across forms and REST. No new SQL.

### Documentation - Workspace cleanup (2026-10-02)

- Replaced 23 per-release documents with current-state docs: `architecture.md`, `deployment.md`, `oauth.md` and `roadmap.md`. The API contract and security review were refreshed; the old files remain in git history.
- Added `deploy/account-grants.sql` with every runtime database grant for schemas v1-v5 in one place, and pointed startup error messages and SQL comments at `docs/deployment.md`.
- Rewrote the README around connecting, documentation and workflow.
- Removed `patch/` and the git-ignored `snapshots/` folder; git (including the local `archive/url-key-0030-0034` branch) holds every state they recorded. Patches and before snapshots are no longer produced.

## 0.15.0 and earlier

### 0.15.0 - Connected apps and member app permissions (2026-10-02)

- Added Connected apps on Your account: the connector address, each live connection's app name, client host, MCP/REST, connection and last-use times, and current access per space, with Revoke (deletes consent and tokens immediately; session CSRF, exact Origin, per-account limit, own connections only).
- Added the owner's per-member app permission (read and write / read only) on Manage sharing, changed under the space lock and applied to the member's next app operation; the consent page follows it.
- Replaced the README connection notes with OAuth instructions for private spaces in Claude and ChatGPT, and pointed the My Spaces note at Connected apps.
- MariaDB integration test for listing, permission changes (owner only, CSRF bound) and revocation. Added the 0.10.0 to 0.15.0 deployment checklist. See docs/oauth-account-management.md. No new SQL. Saved before snapshot and incremental patch 0034.

### 0.14.0 - OAuth-protected MCP and REST (2026-10-02)

- Added the OAuth MCP endpoint `/mcp/account` (D1) and REST resource `/api/v1/account/` (D2), each a separate audience. Missing or invalid tokens get 401 with an RFC 9728 `resource_metadata` challenge, which starts OAuth in Claude and ChatGPT. `/mcp` stays anonymous and public-only.
- Added one shared access check per operation, before quotas and Git: consent for the connection ∩ current ownership or active membership ∩ the owner's member app permission ∩ token scope. Unconnected and key-protected spaces (D3) are `not_found`, suspension is `forbidden`, read-only writes are `insufficient_scope`.
- Added the `spaces` MCP tool and `GET /api/v1/account/spaces`, server instructions, and `accountTools` in the tool schema (0.3.0). Account REST mirrors the anonymous operation routes; the REST operation handler is shared and now rejects unsupported methods before charging quotas.
- `key` and `access_token` query parameters are refused on every route. New owned-space READMEs describe OAuth access. Updated the API contract.
- MariaDB integration test of MCP and REST through real tokens, covering every access rule above. See docs/oauth-protected-endpoints.md. Saved before snapshot and incremental patch 0033.

### 0.13.0 - OAuth authorization server (2026-10-02)

- Added RFC 8414 authorization server metadata and RFC 9728 protected resource metadata for `/mcp/account` and `/api/v1/account`, with CIMD, S256-only PKCE, public clients only and `iss` responses (RFC 9207). All OAuth routes exist only with `oauth.enabled`.
- Added Client ID Metadata Document lookup from allow-listed hosts: canonical HTTPS client IDs, no proxy or redirects, public-address-only connections on port 443, 5-second timeout, 16 KiB JSON cap, strict document checks, header-driven cache capped at 24 hours.
- Added `/oauth/authorize` with exact redirect matching (loopback ports ignored), a browser-bound pending request held server-side, a same-site continuation step so SameSite=Strict sign-in works, email-code sign-in continuation, and a consent page to choose read-only or read/write per owned or joined space. Approval re-checks ownership, membership and member permissions in one transaction.
- Added `/oauth/token` (single-use 60-second codes bound to client, redirect, resource and PKCE; refresh rotation with replay revocation of the whole connection; scope narrowing only) and `/oauth/revoke` (RFC 7009). Tokens are opaque and stored as SHA-256 digests; nothing accepts them until 0.14.0. No new SQL.
- Unit tests for every protocol rule plus a MariaDB integration test of the full flow; documented Apache folder-hosting discovery lines. See docs/oauth-authorization.md. Saved before snapshot and incremental patch 0032.

### 0.12.0 - OAuth foundation: schema v5 and configuration (2026-10-02)

- Settled the OAuth plan's owner decisions D1-D5 as recommended. Library check: `ory/fosite` (no release since December 2024, heavy dependencies, no `resource`/CIMD) and `zitadel/oidc` (Go 1.26 from v3.51.9, OIDC-first) did not fit; owner chose a focused in-house implementation with no new module dependencies.
- Added account schema v5: member `agent_permission` (default `read_write`), OAuth grants, consented grant spaces (membership-bound rows cascade on member removal), and digested access/refresh tokens. Startup requires v5 and checks tables, keys, foreign keys and delete rules. The script is safe to repeat after an interruption.
- Added the optional `oauth` account-configuration object (off by default): client host allow-list and token/code/grant lifetimes, validated at startup even when disabled. The issuer is the public URL.
- Brought forward repository-bound dispatch and a shared owned-space operation quota helper (separate per-client write bucket). Agent access to owned spaces remains closed; no new endpoints.
- Fixed two stale assertions in the account HTTP test harness, which has no owned-space database. Built, vetted and tested with Go 1.25.1; schema, readiness and grants exercised against a disposable MariaDB 10.11. See docs/oauth-foundation.md. Saved before snapshot and incremental patch 0031.

### Documentation - OAuth agent access plan (2026-10-02)

- Recorded OAuth as the only agent login for private spaces, run inside the Go service and reusing email-code login. The earlier URL-key work (0030-0033 drafts) was never deployed and is archived on a local branch; `main` returns to 0.11.0.
- Plan covers the protocol profile (CIMD client registration, PKCE S256, rotating refresh tokens, resource-bound opaque tokens), multi-space consent intersected with live membership, CIMD fetch safeguards, four delivery bites (0.12.0-0.15.0) and owner-run checks. Open owner decisions D1-D5 are listed.
- Saved before snapshot and incremental patch 0030. Application remains 0.11.0; no runtime/schema changes. Documentation and patch checks only; no builds or tests.

### 0.11.0 - Human sharing and member browsing (2026-10-01)

- Added owner sharing controls for email invitations, cancellation, member identity/status, and suspension/restoration/removal, using the existing transactional backend. The owner remains separate and cannot be removed through member controls.
- Added verified-email invitation acceptance and joined-space listings on Your account, including acceptance without a public username and suspended-access labels. Joined spaces do not consume owned-space allowance; no invitation emails are sent.
- Extended read-only private browsing to current active members at the owner's existing URLs. Authentication, exact Host/Origin, action-specific session CSRF, bounded forms, per-user mutation throttles, private response headers and authorization-before-read-quota checks are preserved. REST/MCP access is unchanged.
- Uses existing schema v4/grants. Sharing queries have deadlines and display at most 200 entries per list. Updated README, plan status and owner check notes; saved before snapshot and incremental patch 0029.
- Brief source/formatting and patch checks only; no builds, tests, SQL, or deployment. Two-account runtime validation remains with the owner.

### 0.10.0 - Human invitation and membership storage (2026-10-01)

- Added Stage 4 schema v4 with unique per-space membership and invitation slots, immutable user/space relationships, member status, and seven-day invitation expiry.
- Added internal owner invitation/cancellation and member suspend/restore/remove operations. Acceptance matches verified email and atomically binds membership to user ID; space-row locks serialize mutations and replay cannot restore suspended/removed members.
- Added fail-closed schema readiness checks and upgrade/grant/recovery notes. HTTP/UI, joined-space listings and member browsing remain the next bite; human browsing remains owner-only and agent access remains unchanged.
- Preserved existing Stage 3 work, saved before snapshot and incremental patch 0028. Formatting, source inspection and patch checks only; no builds, tests, live SQL, or deployment.


### 0.9.0 - Owner-only browsing and account spaces (2026-10-01)

- Completed the Stage 3 human flow: create/list/open owned spaces from Your account, with allowance display and retries for unfinished creation. Creation takes ownership from the session and uses existing transactional allowance enforcement.
- Added owner-authorized `/spaces/{username}/{space-slug}/` and document routes with the existing read-only viewer, private explorer labels, no-store/no-referrer/noindex responses, and hosting-prefix support. Public routes/recent activity remain public-only; owned-space REST/MCP access remains blocked.
- Protected creation with exact Host/Origin, action-specific session CSRF, bounded form fields, and per-user attempt limits. Private reads reserve operation quotas after ownership checks. No new schema, grants, or Apache changes beyond 0.8.0.
- Updated README, plan, and browser documentation. Saved before snapshot and incremental patch 0027. Formatting, source review, and patch consistency only; no builds, tests, live SQL, or deployment. Owner runs testing; Stage 4 remains deferred.


### 0.8.0 - Owned-space storage and provisioning (2026-10-01)

- Added schema v3 for immutable space IDs, owner user-ID relationships, names, private visibility, creation metadata, fixed owner-unique slugs, and provisioning state. Accounts-enabled startup now requires v3 and validates its storage constraints.
- Added internal creation with username requirements and owner-row locking around allowance reservations. Pending work counts toward existing administrator-configured allowances; same-name/slug retries reuse the original ID.
- Provision owned Git repositories under ID-derived paths through the existing write queue; register only ready repositories in a separate synchronized map. Restart retries pending creation and refuses to recreate missing ready repositories. Failed attempts retain allowance until safely reconciled.
- Explicitly deny owned-space agent access at the shared service boundary; preserve configured spaces. Browser routes, account creation/listing controls, invitations, and agent integration remain deferred.
- Documented schema/grants, interrupted upgrade, recovery, and focused owner checks. Saved before snapshot and incremental patch 0026. Formatting, source review, and patch checks only; no builds, tests, live SQL, or deployment.


### 0.7.1 - Private-space quota prerequisite (2026-10-01)

- Fixed security-review F2 before Stage 3: unknown spaces, invalid credentials, and read-key write attempts no longer consume operation quotas. REST and MCP share the corrected access boundary.
- Reserve global, space, and client operation counters atomically. HTTP ingress counters also reserve together, preventing client-rejected attempts from draining the shared ingress allowance. Admitted downstream failures retain operation charges.
- Updated the contract and documented focused owner checks. Stage 3 storage/provisioning, owner browsing/URLs, and account-page integration remain separate upcoming bites.
- Saved before snapshot and incremental patch 0025. Go formatting, source review, and patch checks only; no builds, tests, database changes, or deployment.


### 0.7.0 - Public usernames and account page (2026-10-01)

- Added one-time public username selection with normalization, URL-safe validation, reserved names, and a database unique index. Conditional writes prevent changes after selection and handle concurrent claims.
- Added an authenticated, Origin/CSRF-protected and rate-limited save form; login remains available without a username. Account pages show My Spaces and Invitations placeholders.
- Added schema v2, a column-specific UPDATE grant, upgrade/recovery instructions, and focused owner checks. Stage 1 completion is owner-confirmed; Stage 3/4 and agent integration remain deferred.
- Saved before snapshot and incremental patch 0024. Go formatting/source and patch checks only; no builds, test execution, live SQL, or deployment.


### Documentation - Database user setup correction (2026-09-30)

- Added the missing CREATE USER step before GRANT, an administrator-client command, matching password-file instructions, grant inspection, and Unix-socket versus loopback-TCP account-host guidance.
- Saved before snapshot and incremental patch 0023. Documentation only; version remains 0.6.1. No database commands, builds, or tests run.

### 0.6.1 - MySQL logger build fix (2026-09-30)

- Fixed the owner-reported build failure: `mysql.NopLogger` implements `mysql.Logger` through a pointer receiver, so connection configuration now uses `&mysql.NopLogger{}`.
- Updated the migration guide to use 0.6.1. Saved before snapshot and incremental patch 0022. Verified the pinned driver's receiver declaration, formatting, and patch applicability; no builds or tests run.

### 0.6.0 - Database-backed human accounts (2026-09-30)

- Replaced runtime JSON account persistence with MariaDB/MySQL, a versioned InnoDB schema, protected local connection configuration, and pinned Go MySQL driver 1.9.3. Accounts-enabled upgrades now require explicit database setup and migration; accounts-disabled operation remains database-free.
- Added the offline `accounts-migrate` command using the service data lock, transactional import/completion marker, exact ID/email/time/allowance preservation, duplicate/conflict rejection, repeat verification, and explicit empty initialization. The source JSON is never modified and is not a fallback store.
- Retained email-code login and ephemeral sessions; sessions resolve users by immutable ID, existing account values survive login, and database outages fail closed. No private-space, username, membership, or agent integration work is included.
- Implemented prerequisite security-review F1: separate mail-attempt throttles and atomic delivery-budget reservations prevent narrower rejections draining the global allowance. Admitted failures retain reservations; F2/F3 remain pending.
- Added focused owner-run checks and database backup/cutover/recovery documentation. Saved before snapshot and incremental patch 0021. Formatting/syntax, source, JSON, and patch checks only; no builds, test execution, live SQL/SMTP, or deployment.

### Documentation - Private spaces plan alignment (2026-09-30)

- Updated the private-spaces plan and linked roadmaps with identity/allowance-preserving migration, provisioning recovery, existing-key compatibility, ownership and invitation rules, and security-fix sequencing.
- Clarified read-only content access for all humans; invited-user content permissions concern future agent access, whose implementation remains deferred. Retained export, deletion, key management, and remote Git as later bites.
- Saved before snapshot and incremental patch 0020. Documentation-only change; version remains 0.5.3. No builds or tests run.

### Documentation - Focused security review (2026-09-30)

- Reviewed system-escape boundaries and recorded availability findings, recommended fixes, and host-isolation limitations in `docs/security-review-2026-09-30.md`.
- No runtime source changes; version remains 0.5.3. Saved before snapshot and incremental patch 0019. No builds, test execution, live attacks, or deployment.

### 0.5.3 - Clean document URLs (2026-09-29)

- Serve public documents at `/spaces/public/<file-path>` and use these links in the explorer and initial/refreshed recent activity.
- Permanently redirect legacy `?path=` browser links; retain the space-root README, path validation, and folder-hosting prefix support. REST routes are unchanged.
- Existing whole-domain/folder Apache proxies need no changes. Saved before snapshot and incremental patch 0018; formatting and patch checks only, no builds or runtime tests.

### 0.5.2 - Slate document viewer (2026-09-29)

- Copied Slate 0.9.2 JavaScript and CSS into bundled assets and mounted Markdown documents in read-only preview with persistence and interactive tasks disabled.
- Added site-colour styling and an escaped plain-text fallback; other text files retain their plain-text view. Asset links respect folder hosting.
- Collapsed explorer folders by default and added recursive document counts beside their names.
- Saved before snapshot and incremental patch 0017. Focused syntax, copied-file integrity, and patch checks only; no builds or runtime tests.


### 0.5.1 - Folder hosting (2026-09-28)

- Added a validated public-url startup option for an HTTPS hostname and optional proxy-stripped prefix; root hosting remains the default.
- Prefixed browser/explorer links, asset URLs, activity fetches/JSON links, account forms/redirects, and displayed MCP addresses. MCP Host/Origin checks now use the configured public origin.
- Kept secure host-only account cookies with distinct names per installation prefix; account origin must match the public origin without its path.
- Added trailing-slash-correct Apache folder configuration and deployment notes. Saved snapshot and incremental patch 0016; formatting, JavaScript syntax and patch checks only, no builds or runtime tests.

### 0.5.0 - Dynamic interface foundation (2026-09-28)

- Replaced route-specific Apache proxies with one whole-domain proxy; Go rejects forwarded health requests and retains direct loopback health checks.
- Added a dedicated allowlisted handler for embedded CSS/JavaScript, isolated from templates and space storage. Only the homepage permits same-origin scripts and JSON connections; inline scripts remain blocked.
- Added the public recent-activity JSON endpoint with existing read permissions, rate limits, snapshot semantics, and a request deadline.
- Added manual and visible-page periodic refresh, timeout/error feedback and retry backoff. Retained server-rendered content on failure; all dynamic file data uses text nodes and fixed local links.
- Saved before snapshot and patch 0015. Go formatting, JavaScript syntax and patch checks only; no builds, runtime tests, or deployment.

### 0.4.2 - Homepage agent instructions (2026-09-27)

- Simplified the left introduction to the requested project description and moved Explore the public space beside Recently touched.
- Added Claude and ChatGPT setup tabs, the MCP endpoint, and a shared starter prompt. Native radio controls support keyboard selection without JavaScript or security-policy changes.
- Updated ChatGPT setup documentation against the official connection guide and linked both providers' setup guides from the page.
- Saved before snapshot and incremental patch 0014. Source and patch checks only; no build, automated tests, deployment, or live connector checks.

### 0.4.1 - Account form Origin fix

- Changed account-page Referrer-Policy from no-referrer to same-origin so browser POST forms retain the Origin required by authentication checks. Exact Origin and CSRF validation remain enforced.
- Extended owner-run checks for the response policy and rejection of missing/null origins. Saved snapshot and patch 0013. Formatting/source/patch checks only; no builds, test execution, live email, or deployment.

### 0.4.0 - Passwordless email accounts (2026-09-27)

- Added email-only registration/login using six-digit single-use codes and Gmail SMTP with mandatory STARTTLS, certificate verification, and protected password-file configuration.
- Added origin/CSRF checks, email/IP/global send limits, bounded verification attempts, expiring hashed sessions, secure cookies, and sign-out.
- Persisted verified accounts outside Git with stable IDs and default private-space allowance one. Added an authenticated account page; space creation/export/keys remain the next bite.
- Added optional startup configuration, Apache account routes, server setup notes, and owner-run fake-mail checks.
- Recorded owner confirmation that the 0.3.0 Apache path correction fixed the public site.
- Saved before snapshot and incremental patch 0012. Formatting/JSON/source/patch review only; no build, test execution, SMTP connection, email send, or deployment.

### Apache proxy path correction (2026-09-27)

- Fixed root, MCP, public explorer, and stylesheet ProxyPassMatch rules with explicit captures/backreferences. Without a backreference, Apache appends the original path to the target, causing duplicate paths and service 404 responses.
- Owner confirmed installed version 0.3.0 and a direct localhost root response of HTTP 200. Public routing fix awaits owner Apache validation/reload. Configuration-only correction; binary version remains 0.3.0. Saved snapshot and patch 0011; no builds or runtime tests.

### 0.3.0 - Public human interface (2026-09-27)

- Added the home page with project purpose, source link, public explorer link, and ten distinct recently touched public files with dates and links.
- Added a collapsible public file tree and escaped plain-text document viewer, responsive layout, keyboard navigation, and restrictive content security policy.
- Reused public read limits and immutable Git snapshots; recent activity follows stable file IDs through moves.
- Added exact Apache browser routes and a staged plan for passwordless accounts, private-space lifecycle/ZIP export, keys, account allowances, and remote Git.
- Saved the pre-change snapshot and incremental patch 0010. Go formatting/source review only; no builds, tests, runtime/browser validation, or deployment. Existing 0.2.0 deployment remains unchanged.

### Documentation - MCP smoke result and space README

- Recorded the owner-reported successful public MCP smoke test, including mutations and historical reads.
- Corrected the embedded space README template to describe MCP as available. Existing stored READMEs are unchanged; the public copy needs administrator maintenance.
- Saved a before snapshot and patch. No build, test execution, or deployment; version remains 0.2.0.

### Documentation - Windows PowerShell and Linux bring-up

- Split MCP live checks into Windows PowerShell (Invoke-RestMethod with JSON serialization) and Linux Bash (curl) instructions, including expected responses and shell-specific troubleshooting.
- Recorded owner-confirmed 0.2.0 local/public initialization and public discovery of all five tools. MCP file-operation checks remain pending.
- Documentation-only change; application version remains 0.2.0. No builds or live tests run.

### 0.2.0 - MCP adapter (2026-09-26)

- Added `/mcp` with the official Go MCP SDK v1.8.0, pinned to protocol versions 2025-11-25 and 2025-06-18, using stateless Streamable HTTP and JSON responses.
- Reused the published schemas and shared access/storage service for all five tools; added request-scoped bearer credentials, argument validation, bounded requests, and Host/Origin checks.
- Added an exact Apache MCP route, upgrade notes, and an optional owner-run MCP smoke test. Builds and tests have not been run for this change.
- Raised the build requirement to Go 1.25; dependency versions and checksums are recorded.
- Recorded the owner's successful public REST smoke test: create/read/update, stale-state rejection, stable-ID move, history, and historical reads. The reported file ID is valid at 32 characters.

### Earlier 0.1.0 work

### Added

- Go 0.1.0 storage/REST implementation using the standard library and system Git; not yet built or deployed.
- Automatic per-space Git provisioning, stable file IDs, atomic revision-checked writes/moves, snapshot pagination, and history across moves.
- Private read/write key digests, key generation, shared rate controls, space storage limits, and a bounded write queue.
- Embedded schema/space README, loopback HTTP server, Apache/systemd templates, and Amazon Linux 2023 bring-up notes.
- One optional owner-run smoke test; no build or test execution during implementation.
- Draft 0.1.0 API contract with examples, errors, concurrency behavior, and pagination.
- MCP tool definitions and a REST mapping for read, write, list, move, and history.
- Backend rate/storage defaults and per-space admin override format.
- Protected README template for agent spaces.
- Initial scope and implementation plan for version 0.1.0.
- Project README and an initial planning patch.

### Changed

- Recorded the 2026-09-24 server installation: GitHub deploy key, ARM64 build, service account, configuration permissions, systemd startup, and successful local health check. Apache API routing remains pending.

- Shortened tool/schema descriptions and removed repeated output-field instructions without changing validation or API behavior.

- Reframed the service as shared file storage with messaging conventions, including inbox/processing/archive workflows.
- Made a real MCP adapter part of the first usable release alongside a tiny REST API.
- Replaced per-file version checks with mandatory space-wide commit state tokens on writes and moves.
- Added stable file IDs, atomic moves, identity-based history, and a JMAP-inspired shared core; full JMAP remains deferred.

- Rate controls apply to all users and spaces, including private key holders, with site-admin configuration per space.
- Bring-up remains intentionally small: the owner performed the server build and local health check; no exhaustive validation.
