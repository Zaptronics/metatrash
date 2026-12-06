# Core 0.119.1: autosave works in the public space

Prepared 2026-12-06 by Claude (thread "Build Collumii autosave and live editing"). Tier: Core. Built on Core 0.119.0.

- `siteSpaceLevel` (`internal/service/site_api.go`) gave a spaces.json space no level when asked for one, so the
  working files routes refused every keep in the public space as read only: the website's dot turned red and
  leaving the file asked to save. Anyone signed in now gets `read_write` there; signed out stays `read_only`.
  Commits still go through the space's ordinary write check.

**Database**, **grants**, **config**: no change.

**Tested** (Linux, Go 1.25, MariaDB 10.11): `go test ./...` including `TestWorkingFilesAgainstDatabase`
(public space keep, commit, signed-out refusal); `gofmt` clean.
