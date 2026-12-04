# Core 0.112.1: Go formatting fix

Prepared 2026-12-05 by Claude. Core 0.112.0 was tagged and pushed, then its CI stopped on the
`gofmt` check for `internal/service/types.go` (two struct fields aligned by hand). This release
only re-aligns them; it carries all of 0.112.0 (see docs/release-0.112.0.md).

**Database**: no change. **Config**: no change beyond 0.112.0's optional `global.sql`.

**Tested**: `gofmt -l .` is empty on every Go file (checked by Claude on Linux, line endings
as committed).
