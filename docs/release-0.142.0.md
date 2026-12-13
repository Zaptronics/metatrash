# Core 0.142.0: SQL can't fill the server

Prepared 2026-12-13 by Claude (thread "Check SQL and DuckDB query safety"; report Company
`notes/sql-duckdb-safety-2026-12-13.md`). Tier: Core. On top of 0.141.0; in Company 0.96.130. Previous guide:
[docs/released/release-0.141.0.md](released/release-0.141.0.md).

## What changes

- One SQL change adds at most 64 MB to a space's database, one value is at most 32 MB, and the WAL file is
  trimmed to 64 MB after a checkpoint (`data_db.go`: `capWrite`, `uncapWrite`, `journal_size_limit`).
- DuckDB writes at most `memoryMB` to its temp folder (`max_temp_directory_size` in `lockdown()` and `limits()`).
- SQL rate limit: 60 statements a minute per client, 30 for web visitors (`http.go`), 60 per MCP connection
  (`mcp.go`); at most 10 s waiting for a free query slot (`data_sql.go`).
- Write SQL with parameters (`?`, `:name`, `@name`, `$name`, `#name`) is refused, and so is a write that leaves
  a temporary object (`data_sql_parse.go`, `data_db.go`).

No database step. No new settings: `global.sql` keeps its keys.

## Server step (recommended where `/tmp` is tmpfs)

Point `global.sql.tempDir` in the spaces configuration at a folder on disk that the service user owns, for
example `/var/lib/metatrash/sql-tmp` (mode 0700). The key exists since 0.112.0, so an older binary still starts
with it. The service reads it at start, so restart after adding it. Company's release guide carries the exact
block for its servers.

## Tested

`go test ./...` passes (Linux, DuckDB CLI 1.4.4 via `METATRASH_TEST_DUCKDB`). New: `TestSQLWriteCaps`
(900 MB zeroblob and 100 MB randomblob refused, 200 MB in one change refused, three 30 MB changes pass,
database + WAL under 400 MB, caps put back, parameters and the `$a(...)` trick refused) and `TestSQLReadTempCap`
(the 30-million-row sort stops at the temp cap and leaves nothing behind).

Released by Company's `scripts/release-laptop.ps1 -Version 0.96.130`, which tags v0.142.0 and waits for CI.
