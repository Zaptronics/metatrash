# Metatrash 0.153.0: failed agent runs you can find and fix

Prepared 2026-12-23 by Claude (thread "Help users resolve errors themselves"). Tier: **Core**: anyone running their
own Collumii needs to see why their own folder actions fail and put them right. On top of 0.152.2 (mtsync skips lost
files, thread "Fix desktop sync error"), which is on top of 0.152.1. Goes with Slate Viewer 0.111.0.

## What changes

Dave 2026-12-22: the account menu said "6 failed agent runs (see the activity line in Files)", but the line showed
nothing. 0.152.0 counts a failed run for 7 days, until its action works again; the activity line dropped every result
after 15 minutes.

- **Failed runs stay on the activity line** (`activity.go` `jobActivity`): the activity answer now looks back 7 days
  (`failingRunsWindow`), and a failed run that no later run of its action has put right (`stillFailing`, the rule
  `failingRuns` already used) stays listed, with two new fields: `job` (its ID) and `hint`, what to do in plain words
  (`failureHint`: out of credit, key refused, unknown model, provider busy, action removed, too big, model declined,
  server restarted, else "check the action on the folder's Automation page and runner.md"). Queued and running jobs
  still show for 24 hours, other results for 15 minutes, as before.
- **Try again and dismiss** (`failed_runs.go`): `POST /api/v1/site/spaces/{owner}/{slug}/failed-runs`
  `{"jobs": [up to 50 IDs], "do": "retry"|"dismiss"}` answers `{"retried", "dismissed", "left": [why not, ...]}`.
  Website only, a person with the right to change folder settings (ability `folderSettings`, as `rerun`).
  - `dismiss` sets the run's status to `dismissed`: it stops counting and nothing runs.
  - `retry` queues the same file for the same action again (a re-run's job, `rerunCommit`, so it doesn't use up the
    folder's hourly allowance) and sets the old run to `retried`, so it isn't counted twice; the new job's outcome
    counts. Only whoever pays for the action may (the re-run rules, now `actionPayer` in `rerun.go`, shared by both).
    One re-run allowance (`rerun:space:`, 10 an hour) per call. A run whose file was moved or deleted, a scheduled
    run, an action that no longer covers the file, or one the person can't pay for is left, with the reason in `left`.
  - No schema change: `dismissed` and `retried` are new words in `metatrash_agent_jobs.status` (varchar 16); the
    runner's existing UPDATE grant covers them.
- `failingRuns` and the activity line now share one rule (`stillFailing`).

## Install

A normal upgrade. No settings, no database change. Rollback to 0.152.x is safe: it treats `dismissed` and `retried`
runs as neither failed nor done (they just stop counting).

## Check after release

1. In a space whose account menu says "N agent runs failed", open Files: the red "N agent runs failed" on the activity
   line lists each run with its error and a hint, however long ago it failed (within a week).
2. **Dismiss** one: it goes from the list and the account menu's count drops by one.
3. Once the cause is fixed (e.g. agent credit topped up), **Try Again** one: it shows as waiting, then running; when it
   finishes well, the rest of that action's failures go too (the action works again).

## Tested

`go test ./...`, `gofmt`, `go vet`. New: `TestFailedRuns` (listed hours later with hint; only the payer retries; a
moved file is left with a reason; a good retry clears the action; dismiss stops the count; twice is "already dealt
with"), `TestFailureHint`. `TestFailingRuns` and `TestRerunAction` unchanged and passing.
