# Core 0.144.0: rows for whole Obsidian bases and Kanban boards

Prepared 2026-12-17 by Claude (thread "Build Obsidian releases J and K"). Tier: Core. On top of 0.143.1; in
Company 0.96.133 with Slate Viewer 0.100.0 and Slate 0.41.0. Previous guide:
[docs/released/release-0.143.0.md](released/release-0.143.0.md).

## What changes

- `POST .../query` takes `lists: true` (rows add `lists` and `size`; limit up to 2000) and, with it, `times: true`
  (rows add `modified` and `created` from the space's Git history). See [dashboards.md](dashboards.md).
- No configuration, no database change, no new route. An older Core refuses `lists`, so install this Core before
  (or with) Slate Viewer 0.100.0.

## Server step

None beyond installing the binary. Rollback to 0.143.1 is safe: nothing is stored differently.

## Check

A query with `lists: true` and `limit: 2001` is refused with `limit must be 1..2000.` on 0.144.0; an older Core
refuses the unknown `lists` key with its "Send {...}" hint instead. The Company check script for 0.96.133 asks the
server this way.
