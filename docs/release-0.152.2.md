# Metatrash 0.152.2: one file the space can't give no longer stops a folder's sync

Prepared 2026-12-23 by Claude (thread "Fix desktop sync error"). Tier: **Core**: anyone syncing a folder with their own
instance can meet a file whose content is gone. On top of 0.152.1. Goes with Slate Viewer 0.110.2.

## What changes

Dave 2026-12-23: the desktop sync chip showed "Sync error" on dave-zap/metatrash, repeating "The file's content could
not be fetched; try again later. (503 unavailable)". Twelve virtual files there lost their content to the old staging
server's sweep in November (`mt virtual-files check dave-zap/metatrash`). mtsync failed the whole pass on the first of
them, so the folder's first download never finished. Dave: skip the files that fail, don't stop the entire run, flag
them.

- `cmd/mtsync`: a download the server answers with 503 `unavailable` is tried twice more, then skipped. The pass goes
  on and completes. The file is logged once, kept in `.mtsync/state.json` under `unavailable`, tried again after an
  hour (at once for a new version), and dropped when it downloads or is deleted in the space.
- `mtsync list` adds `  skipped <path>: <reason> (since <RFC 3339>)` lines under a folder; `mtsync list -json` adds
  `skipped: [{path, key, reason, since}]`. The folder's state stays `in sync` / `in-sync`.
- Other download errors still fail the pass, now with the file's path.

## Install

Nothing special: a normal release. mtsync is rebuilt with the release; people get it through Slate Viewer's update or
`mtsync` from the release. No server, settings or data change.

## Check after release

On Dave's laptop with the new mtsync: the dave-zap/metatrash folder finishes its first download, the chip shows
"Synced · … · 12 not downloaded", and `mtsync list` lists the 12 files as skipped.

## Tested

`go vet ./cmd/mtsync`, `gofmt`, `go test ./cmd/mtsync` (whole package) on Linux.
