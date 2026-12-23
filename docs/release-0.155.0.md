# Metatrash 0.155.0: uploads the space refused don't hide in the log

Prepared 2026-12-23 by Claude (thread "Help users resolve errors themselves"). Tier: **Core**: anyone syncing a folder
to a space with a storage limit (or a file too large) meets this and has to be able to see it and fix it. On top of
0.154.0. Goes with Slate Viewer 0.113.0. Report: Company `notes/dead-end-errors-sweep-2026-12-23.md` (item 9).

Found from Dave's sync log, 23 Dec: "... was not uploaded: This space is limited to 1.0 GB by its owner and holds
1023.0 MB ...". The line was written once per version, kept in memory only, and `mtsync list` and the desktop app still
said "in sync", so nothing told him files were missing from the space.

Two commits, either can be left out:

| Commit subject starts | What |
|----------------------|------|
| "mtsync: refused uploads are listed and tried again" | mtsync keeps and shows refused files |
| "Core: email the owner when the space limit refuses a change" | owner email |

## What changes

1. **mtsync keeps refused uploads** (`cmd/mtsync/not_uploaded.go`): a local file the space refuses (any refusal that
   isn't a stale state, a lost connection, a read-only key or a locked file: e.g. `space_limit`, `payload_too_large`,
   and the local "a space reached with a key holds text only" and "larger than 100 MB") is kept in
   `.mtsync/state.json` (`notUploaded: {path: {blob, code, reason, since, tried}}`).
   - Named once in the log per version: `<path> was not uploaded: <reason>. It stays on this computer; mtsync tries it
     again every 15 minutes and at mtsync sync`.
   - Offered again every 15 minutes (a quiet folder now runs a pass for it), at once on `mtsync sync` (the desktop's
     Sync Now), and as soon as the file changes. Cleared when it uploads, or when the local file goes.
   - `mtsync list`: each file is listed under its folder as `  not uploaded <path>: <reason> (since <RFC3339>)`.
     The folder's line still reads `in sync, checked ...` (Slate Viewer reads the time from it). `mtsync list -json`:
     each folder gets `notUploaded: [{path, key, code, reason, since}]`; `state` stays `in-sync`.
2. **The owner hears about it** (`internal/service/space_full_mail.go`): when a space's own storage limit refuses a
   change by anyone but its owner (a member, a contributor, a form, an agent, or a folder synced with a member's
   sign-in), the owner gets "A Collumii space is at its storage limit", once a day per space, with the limit, what it
   holds, and a link to the space's settings (`/spaces/#settings/spaces/<space id>`). Same mail budget as the action
   notices (`mail:action-notice:day`, 5 a day per account).

## Install

A normal upgrade. No settings, no database change. mtsync 0.155.0 adds `notUploaded` to each synced folder's
`.mtsync/state.json`; an older mtsync ignores it, so rolling back is safe.

## Check after release

1. On a test space, set a storage limit just above what it holds (Settings, Spaces, the space, General), then copy a
   file into a folder synced with mtsync 0.155.0. Within a few seconds `mtsync list` shows the `  not uploaded` line
   with the limit's message.
2. Raise the limit and run `mtsync sync`: the file uploads and the line goes.
3. Do step 1 signed in as someone other than the owner: the owner gets the "at its storage limit" email, once.
4. Desktop app 0.113.0: the sync chip says "1 not uploaded" and its menu lists the file with the reason.

## Tested

`go test ./cmd/mtsync/` and `go test ./internal/service` with MariaDB 10.11 (`METATRASH_TEST_DB_CONFIG`), `gofmt`,
`go vet`. New: `TestSyncKeepsRefusedUploads`, `notUploaded` in `TestListFoldersJSON`,
`TestSyncBinaryWithKeyStaysLocal` now expects the file listed, owner email in `TestSpaceStorageLimitAgainstDatabase`,
`TestSpaceFullMailSkipsOwner`.
