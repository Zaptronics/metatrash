# Core 0.119.2: small bugs (move answer, upload wording, links ready sooner, mtsync saves during a pass)

Prepared 2026-12-06 by Claude (thread "Zap the next small bugs batch"). Tier: Core. Built on Core 0.119.1
(autosave in the public space), which is not released on its own; both ship in the Company release after 0.96.108,
with Slate Viewer 0.68.1 and Slate 0.31.1.

- `internal/service/service.go`: a move with `updateLinks` that rewrote the moved file's own links answers its new
  blob and size.
- `internal/service/mcp_upload.go`, `api/tool-schema.json`: the `upload` tool and its ticket note say the PUT must
  come from a computer that can reach the site (a cloud sandbox often can't), and offer inline base64 only up to
  about 300 KB.
- `internal/service/links.go`, `service.go`, `git.go`: listing a space warms the links index in the background
  (`warmLinks`, once per state, one space at a time).
- `cmd/mtsync/watch.go`, `sync.go`: the watch loop compares later scans with what the last pass saw and wrote
  (`pass.seen`), not with a fresh scan taken after it, so a save made during a pass still goes up. This is the
  cause of the `TestLoopUploadsLocalSaves` CI failures on Windows and macOS.

**Database**, **grants**, **config**: no change.

**Tested** (Linux, Go 1.25): `go test ./...` (without the MariaDB-backed tests, which these changes don't touch);
the new `TestSaveDuringPassStillCounts`, `TestListWarmsLinks` and the extended `TestMoveUpdatesMarkdownLinks`;
`go test -race` on the service tests named; `gofmt` and `go vet` clean. Watch the Windows and macOS CI runs of the
release: `TestLoopUploadsLocalSaves` should now pass there.
