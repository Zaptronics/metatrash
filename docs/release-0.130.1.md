# Core 0.130.1: newer golang.org/x/net and x/text

Prepared 2026-12-10 by Claude (thread "Build Obsidian release C keyboard and daily notes"). Tier: Core. Core 0.130.0
(tag v0.130.0, ae3a5f1) stopped at its release's new govulncheck job (security sweep SW-01) with two vulnerabilities
the code calls:

- GO-2026-6860, `golang.org/x/net/html` (from `htmlToMarkdown`, web_markdown.go): fixed in x/net v0.62.0.
- GO-2026-5970, `golang.org/x/text` (from `legacySlug`, note_facts.go): fixed in x/text v0.39.0.

## What changes

- `go.mod` / `go.sum`: x/net v0.62.0, x/text v0.43.0 (x/net v0.62.0's own requirement; now a direct dependency, as it
  is used directly), x/sync v0.24.0, x/sys v0.49.0; `go 1.26.0` (x/net v0.62.0 asks for it). Toolchain stays go1.27.5.
- `assets.go` Version 0.130.1, CHANGELOG. Everything else is 0.130.0 (docs/released/release-0.130.0.md).

## Tested (cloud)

With Go 1.27.5: `go build ./...`, `go vet ./...`, `go test ./...` (database tests run in CI). The cloud can't reach
vuln.go.dev, so govulncheck itself runs in CI.

## Release

Tag `v0.130.1` on the `obsidian-c` head, as in Company 0.96.119's guide (`release-laptop.ps1` pins it). Company 0.96.119
ships Core 0.130.1; v0.130.0 stays as it is (tags are never moved).
