# Core 0.145.0: agents learn the drawing, canvas and base formats

Prepared 2026-12-17 by Claude (thread "Build Excalidraw, calendar, tasks, Gantt and reporting"). Tier: Core. On top
of 0.144.0; in Company 0.96.134 with Slate Viewer 0.101.0 and Slate 0.42.0. Previous guide:
[docs/released/release-0.144.0.md](released/release-0.144.0.md).

## What changes

- A new MCP account tool, `file_formats` (read-only): guides to writing Excalidraw drawings, JSON Canvas boards and
  bases (with Slate Viewer 0.101.0's calendar, tasks, timeline, gantt and chart views, links between notes, and task
  notes). An agent connected to an account calls it before making one of these files.
- A link property (`client: "[[Acme]]"`, as Obsidian writes it) is one value in `query` rows, not a list holding
  `[Acme]` (bases showed "[Acme]" and couldn't follow the link; `dashboard_query.go`).
- No configuration, no database change, no new route.

## Server step

None beyond installing the binary. Rollback to 0.144.0 is safe: nothing is stored differently.

## Check

An account MCP connection lists 23 tools, `file_formats` among them; `file_formats` with `kind: "drawing"` answers
the drawing guide, with `kind: "nope"` it refuses and names the kinds.
