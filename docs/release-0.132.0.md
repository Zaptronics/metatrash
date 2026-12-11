# Core 0.132.0: typed properties for a folder's notes

Prepared 2026-12-11 by Claude (thread "Build Obsidian release F Lenses and properties"). Tier: Core (seeing and editing
your own notes' properties is what anyone running their own instance needs). Obsidian parity release F; goes with
Slate 0.36.0 and Slate Viewer 0.89.0 in Company 0.96.121. Branch `obsidian-f` from 0.131.1 (17f6b97).

## What changes

- `internal/service/properties.go` (new): property specs from a template's `properties:` block, the `properties` route
  (declared types for a folder from its templates, names the space's notes use with guessed types), a small cache.
- `internal/service/templates.go`: `properties` is a template-only key, stripped like `newName`.
- `http.go`, `app_abilities.go` (read ability), `site_api.go`, `api/tool-schema.json`: the route.
- `cmd/mtsync/dashboards.go`, `main.go`: `mtsync properties FOLDER` (`-json`) for the desktop Slate Viewer; test
  `cmd/mtsync/properties_test.go`.
- `internal/service/testdata/properties.json` (new, shared with Slate and Slate Viewer), `properties_test.go` (new).
- `assets.go` 0.132.0, CHANGELOG.

## Tested (cloud)

Go: gofmt, `go vet ./...`, and `go test ./...` with the database tests against MariaDB (as CI runs them).

## Release

Tag `v0.132.0`, as in Company 0.96.121's guide. No database, grant or config change. Company's site must pass the new
`properties` site route (checked in the guide).
