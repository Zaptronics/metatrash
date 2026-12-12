# Core 0.138.0: when files last changed, for sorting Files by date

Prepared 2026-12-12 by Claude (thread "Build Obsidian release G"). Tier: Core (one person sorting their own notes by
date needs it). Built on Core 0.137.0 (thread "Stay signed in as several accounts"). With Slate 0.38.0 and Slate Viewer
0.94.0, in Company 0.96.126.

- `internal/service/file_times.go` (new): `GET /api/v1/spaces/{owner}/{space}/times?folder=Jobs` answers
  `{space, state, folder, times, truncated}`: for each file and folder directly in the folder (folders end in `/`), the
  time of the last commit that changed it, RFC 3339. It reads `git log --first-parent --name-only` from the newest
  commit back, at most 3000 commits (`truncated: true` when it stopped there; what it hasn't seen is left out and
  sorts last). Any other query parameter, or a folder with `..`, answers 400.
- `http.go`: op `times` (GET only). Outsiders get the same check as history (`403 history_hidden` where history is
  hidden). `app_abilities.go`: `times` counts as reading. `site_api.go`: the website may call it.
- Slate Viewer 0.94.0 uses it for Files' **Sort by Date** on the website (newest or oldest first); the desktop app
  reads the files' own times instead.

**Database**: none. **Config**: none. **Behaviour change**: none for anything that doesn't call `times`.

**Tested** (Linux, Go 1.27.5): `TestFileTimesOverREST` (order, folders, nothing deeper, bad folder, unknown parameter)
and the full `go test ./...` with MariaDB and DuckDB.
