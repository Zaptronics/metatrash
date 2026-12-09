# Core 0.125.2

Formatting only: `gofmt -w internal/service/oauth_server.go` (the `oauthPage` struct's field alignment after 0.125.1 added `HomeURL`). v0.125.1 is tagged but its CI stopped at the gofmt step, so it was never released; Company 0.96.114 uses 0.125.2 instead. Everything 0.125.1 describes (docs/released/release-0.125.1.md) ships here.

No database, grant or config change.

Checks run before tagging: `gofmt -l .` (empty), `go vet ./...`, `go build ./...`, `go test -count=1 ./...` (without the MariaDB-only tests).
