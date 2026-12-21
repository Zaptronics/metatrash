# Metatrash 0.148.0: changing data without editing the page

Prepared 2026-12-20 by Claude (thread "Let people change data without editing the page"). Tier: **Core**: anyone
running their own instance and sharing a space needs members who work with the data without changing the pages.
Assigning the level by organisation policy (Microsoft tenants, groups, app roles) is Collumii Enterprise (Company).
On top of 0.147.0 ([release-0.147.0.md](release-0.147.0.md)) and 0.146.1; all three ride the same site release.
Design: https://claude.ai/artifact/KdzQBbtaLGy7GNsDEkqNxK (Dave's decision of 2026-12-19).

## What changes

- **A third level, `read_data`**, between `read_only` and `read_write`: a membership's or invitation's
  `agent_permission`, and an extension's `SpaceLevels` answer. Someone with it changes notes' properties and adds
  notes that hold only properties, through the new data route, and nothing else. Every other write route still needs
  `read_write` and answers 403 as before. Their connected apps (OAuth, MCP, mtsync) only read. `lowerLevel` orders
  the three; an unknown value reads only. `/api/v1/site/session` lists such a space with `access: "read_data"`.
- **`POST /api/v1/site/spaces/{space}/data`** (`internal/service/data_changes.go`):
  `{"action": "properties", "path", "set", "remove"}` or `{"action": "create", "folder", "name", "properties"}`.
  The service reads the note as it is now (live documents committed first), changes only those front matter keys,
  as Slate's `setProperties` writes them, and commits as the person; a note that changed meanwhile is changed again
  as it is then (twice at most). Editors may use it too. For `read_data` it also refuses anything that isn't a
  Markdown note (and AGENTS.md, dot names), templates, forms and filed form copies, the keys Collumii reads itself
  (`form`, `template`, `submittedAt`, `properties`, `show-properties`, `cssclasses`, `workflow`, `publish`...) and
  keys a folder's template marks read-only. The route is its own clearance door for that one commit (clearance.go).
- **Database**: `deploy/account-data-level.sql` lets `agent_permission` hold `read_data` (the CHECK constraints of
  `metatrash_memberships` and `metatrash_invitations`). Additive; `deploy/account-schema.sql` has it for fresh
  installations. Without it, choosing "Can change data" answers 503 with the file's name; everything else works.
- Settings' member choice is the person's level, not only their apps' (Slate Viewer 0.102.0 shows Can read, Can
  change data, Can edit).

## Deploy

As schema administrator, before or after the new executable (older executables treat `read_data` as `read_only`):

```bash
sudo mariadb metatrash < deploy/account-data-level.sql
```

Rollback to 0.147.0 is safe: members left at `read_data` then read only, and the data route answers "not found".

## Check

`sudo mariadb -N metatrash -e "SELECT CHECK_CLAUSE FROM information_schema.CHECK_CONSTRAINTS WHERE CONSTRAINT_NAME = 'metatrash_memberships_agent_permission'"`
mentions `read_data`. In a browser: a member set to "Can change data" ticks and moves cards on a base while reading,
cannot switch Editing on, and gets "You can read this space but not change it." from any other change.

## Tested

`go test ./...` with a MariaDB test database (`TestDataChangesAgainstDatabase`: levels, the route, every refusal,
other write routes closed, apps read only; `TestSetNoteProperties` matches Slate's writer), gofmt, go vet.
