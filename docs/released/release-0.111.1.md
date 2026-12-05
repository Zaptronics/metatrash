# Core 0.111.1: the docs stay out of Visited

Prepared 2026-12-04 by Claude (thread "Build small bugs items 9 to 17", small bugs item 21).

- `GET /api/v1/site/session` answers `docsSpace` (owner/slug of accounts.json `docsSpace`) beside `docs`, so the site app (Slate Viewer 0.62.1) lists the docs only under Help, never under Visited or Recent.

**Database**: no change. **Config**: no new setting.

**Tested**: `go vet ./...` and `go test ./internal/service -run TestSiteAPI` (the site session test now checks `docsSpace`); Core's GitHub Actions run the full suite with MariaDB.
