# Core 0.141.0: the graph

Prepared 2026-12-13 by Claude (thread "Build Obsidian release H graph canvas slides"). Tier: Core (seeing how
one person's own notes link together). On top of 0.140.0; in Company 0.96.130 with Slate Viewer 0.98.0 (Graph
View, local graph, canvas boards, slides) and Slate 0.39.0 (slides, `renderInto`). Previous guide:
[docs/released/release-0.140.0.md](released/release-0.140.0.md).

## What changes

- **`GET /api/v1/spaces/{space}/graph`** and the website's `GET /api/v1/site/spaces/{space}/graph`
  (`internal/service/graph.go`): every Markdown note as a node, every resolved Markdown or wiki link between
  notes as an edge (`from`, `to`, `links`), plus the files notes link to (pictures, PDFs) and wiki links that find
  no note yet (`missing`, id `?` + lower-case name). Nodes carry `tags` and `links` (lines touching them).
  Query keys: `prefix` (a folder; only nodes inside it), `hidden` (`true` takes dot files). Folders' AGENTS.md are
  never nodes. At most 5,000 nodes (the most linked kept, `truncated: true`).
- Read ability like `links` and `tags` (`app_abilities.go`); allowed on the site API (`site_api.go`); the
  router passes only `prefix` and `hidden` (`http.go`).

No database step, no settings. The answer comes from the links index already on disk (0.129.0).

**Tested**: `go test ./internal/service -run TestGraphFixture` (shared fixture `testdata/graph.json`: three cases,
whole space, `prefix=people`, `hidden=true`); the desktop app's `notes.rs graph` passes the same fixture.
`go test ./...` passes. Browser check `h-check.mjs` (35 checks) on a scratch server.

Released by Company's `scripts/release-laptop.ps1 -Version 0.96.130`, which tags v0.141.0 and waits for CI.
