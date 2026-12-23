# Metatrash 0.154.0: errors people can do something about

Prepared 2026-12-23 by Claude (thread "Help users resolve errors themselves"). Tier: **Core**: everyone running their
own Collumii meets these errors and needs to put them right themselves. On top of 0.153.0 (failed agent runs you can
find, try again or dismiss). Goes with Slate Viewer 0.112.0. Report: Company `notes/dead-end-errors-sweep-2026-12-23.md`
(items 1 to 6; items 7 and 8 are Company wording, not here).

Each item is its own commit, so one can be left out (revert it) without touching the others:

| Item | Commit subject starts | What |
|------|----------------------|------|
| 1 | "Core: unexpected server errors carry a reference" | error references |
| 4 | "Core: runs skipped for the agent's daily cap" | skips that need a person |
| 3 | "Core: a virtual file whose stored copy is gone" | lost content |
| 6 | "Core: conversion failures outlive a restart" | conversion failures kept |
| 5 | "Core: a failed folder action emails whoever pays" | daily email |
| 2 | "mtsync: activity FOLDER" | the desktop's activity line |

## What changes

1. **Unexpected errors carry a reference** (`error_ref.go`): an error that isn't a known problem used to reach people
   as "Service operation failed." (about 318 places can end there). Now: "Something went wrong on the server (reference
   K7QX2M). Try again; if it keeps happening, give this reference to whoever runs this server." The answer has
   `"ref"`, and the journal has `request failed ref=K7QX2M: <the real error>` (also `MCP operation failed ref=`,
   `tool <name> ref=`, `agent runner: tool <name> ref=`). The real error never goes to the person.
2. **mtsync `activity FOLDER`** (`-json`): the space's activity answer for the synced folder (paths relative to it),
   so Slate Viewer's desktop app shows the same activity line as the website.
3. **Lost file content says what to do** (`lost_content.go`): when the bucket answers 404 for a virtual file's
   content, the answer (still 503 `unavailable`, which mtsync 0.152.2 skips on) says "This file's stored copy is
   missing, so it can't be opened. Upload the file again under the same name to put it back, or delete it." A missing
   text object says the same. The file shows on the activity line (kind `file`, state `failed`, with a hint) until its
   content changes or it is deleted. In memory per process: after a restart the next fetch finds it again. Transient
   failures say "could not be fetched just now; try again in a few minutes".
4. **Skips that need a person count as failures** (`skipNeedsAction`): a run skipped because the agent used its daily
   token cap, the folder ran its jobs for the hour, or there's no agent for the action now counts in the account menu
   and shows on the activity line (state `failed`) with a hint and Try Again. Moved files, a member's own action and a
   contributor who hasn't opted in still don't.
5. **An email when an action fails** (`failed_runs_mail.go`): whoever pays (the space's owner, or the contributor who
   paid) gets one email a day per action while it fails: the error, what to do (`failureHint`) and a link to
   `/spaces/<owner>/<space>/#failed-runs`. Same budget as the action notices (`mail:action-notice:day` 100, 5 a day per
   account); skips the payer was already emailed about aren't sent twice.
6. **Conversion failures are kept** (`conversion_failures.go`): at a clean stop they go to
   `conversion-failures.json` in the data folder and come back at the start (the file is then removed); a file the
   converter gave up on (3 tries) stays listed with why and "Right-click it and choose Convert to Markdown to try
   again", instead of going quiet. Other failures carry a hint too.

## Install

A normal upgrade. No settings, no database change. New file in the data folder at stop: `conversion-failures.json`
(0600). Rollback to 0.153.0 is safe (it ignores that file).

## Check after release

1. `journalctl -u 'metatrash*' | grep ' ref='` shows nothing odd; any line there is an unexpected error, with its ref.
2. Open a virtual file known to be lost (`sudo mt virtual-files check <space>` lists them): the page says it's missing
   and to upload it again or delete it; Files' activity line lists it under "missing its stored copy".
3. Make an action fail (e.g. an agent with a wrong key): within a minute the payer gets "A Collumii folder action
   failed" with the hint and a link that opens Files' list of failed runs.
4. Restart the service with a failed conversion listed: it's still listed afterwards.
5. Desktop app with mtsync 0.154.0: the activity line shows in Files.

## Tested

`go test ./...` with MariaDB 10.11 (`METATRASH_TEST_DB_CONFIG`), `gofmt`, `go vet`. New: `TestUnexpectedErrorHasRef`,
`TestSkipsThatNeedAction`, `TestFailedRunEmail`, `TestConversionFailuresSurviveRestart`, lost content in
`TestVirtualFilesAgainstDatabase`, `TestActivityCommand` (mtsync); `TestDoclingRemote` now expects a given-up file to
stay listed.
