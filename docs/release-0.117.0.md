# Core 0.117.0: agents upload pictures, PDFs and other files

Prepared 2026-12-05 by Claude (thread "Build the remaining small bugs", Dave's small bugs item 26).
Tier: Core. Built on Core 0.116.0; Company 0.96.105 carries it.

- `upload` tool on `/mcp/account`: `{space, path, ifInState, content?, type?}`. With `content` (base64, up to the
  space's request limit) the file is stored at once, answered like `write`. Without it the answer is a one-time
  ticket for `PUT /api/v1/uploads` with `Authorization: Bearer mtu_...` (up to 100 MB).
- A ticket works once, for 15 minutes, only for the connection, space, path and ifInState it names. Only its
  SHA-256 is kept, in memory. The PUT checks the connection again (it must still exist and may still write the
  space); requests with an Origin header are refused. 20 open tickets per connection, 60 per 10 minutes,
  10,000 on the server; normal write rates and storage limits apply too.
- The public space keeps no virtual files, so uploads there are refused.

**Database**: no change. **Config**: no change. **Grants**: no change. **Proxy**: `/api/v1/uploads` is under
`/api/`, which the server already receives; PUT bodies up to 100 MB, as for `.../content` uploads.

**Tested** (Linux, Go 1.25, MariaDB 10): `go test ./...` with `METATRASH_TEST_DB_CONFIG` passed, including the
new `TestMCPUpload`; `go vet`, `gofmt` clean.
