# Core 0.131.1: a sign-in test that still expected one-day sessions

Prepared 2026-12-11 by Claude (thread "Build Obsidian release D importer"). In Company 0.96.120, the same release as
0.131.0 (see `docs/released/release-0.131.0.md` for what it brings: Obsidian vault import and vault-report, the
service lock taken over after a reboot, sign-ins that last while they are used).

## What changes

- 0.131.0 was tagged, but its CI stopped: `TestSessionsSurviveRestart` (a database test, so it runs only in CI) made an
  "expired" session two days old, which since 0.131.0's seven-day sessions isn't expired yet. The test now makes it
  older than a session's lifetime. No program code changed; v0.131.0 stays as it is.

## Tested (cloud)

Go 1.27.5: gofmt, `go vet ./...`, and `go test ./...` with the database tests against MariaDB (as CI runs them), all
passing; the race regression set too.

## Release

Tag `v0.131.1`, as in Company 0.96.120's guide. No database, grant or config change.
