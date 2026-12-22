# Metatrash 0.152.1: lenses, not bases

Prepared 2026-12-22 by Claude (thread "Rename bases to lenses in Collumii"). Tier: **Core**: wording everyone running
Collumii and their agents see. On top of 0.152.0. Goes with Slate 0.43.1 and Slate Viewer 0.110.1.

## What changes

Dave 2026-12-22: Collumii calls every view of notes a lens, and says "base" only about Obsidian.

- **The agents' guide** (`file_formats`, `internal/service/formats/lens.md`, was `base.md`): kind `lens`, headed
  "Lenses". It tells agents a lens is saved in Obsidian's base format (`.base` files, ```` ```base ```` blocks) and to
  call it a lens when talking to people. Kind `base` still answers with the same guide, for agents that learnt it.
- `api/tool-schema.json`: `file_formats` names lenses (kept as Obsidian bases) and lists `lens` as a kind.
- README and docs/dashboards.md say lenses.
- Unchanged on purpose: the `.base` format, the query's `base` key (the dashboard's path, not a lens), the vault
  report's `base` kind (it counts Obsidian's files).

## Install

Nothing special: a normal upgrade. No settings, no data change.

## Check after release

An agent's `file_formats` with `kind: "lens"` and with `kind: "base"` both return the guide headed "# Lenses".

## Tested

`go test ./...` with MariaDB and DuckDB, `gofmt`.
