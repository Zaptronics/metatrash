# Core 0.120.1: history of a file no commit names answers empty, not 404

Prepared 2026-12-06 by Claude (thread "Zap the next small bugs batch"). Tier: Core. Built on Core 0.120.0; ships in
Company 0.96.110 with Slate Viewer 0.68.2.

- `internal/service/service.go`: history of a file whose ID no commit names (after a reset, or a wipe, both of which
  make one commit naming no file) answers 200 with no entries instead of 404 "File or revision not found". An ID that
  isn't in the space is still 404.

**Database**, **grants**, **config**: no change.

**Tested** (Linux, Go 1.25): `go test ./...` (without the MariaDB-backed tests); the new checks in `TestSpaceReset`
fail without the fix and pass with it.
