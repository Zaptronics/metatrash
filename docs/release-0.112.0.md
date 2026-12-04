# Metatrash 0.112.0: data sources

Prepared 2026-12-04 by Claude (thread "Plan Collumii data sources architecture"). Tier: Core.
Slice 1 of the data sources architecture: finding structured data and its fields. No SQL yet.

## What changes for people

- Agents connected to a space get two read-only tools: `list_data_sources` lists the CSV files,
  folders of filed form copies and folders of Markdown notes in a space, each with a logical name;
  `get_schema` describes one: rows, fields, guessed types and examples. Guide: docs/data-sources.md.
- REST and the site API: `GET .../data-sources` and `GET .../schema?source=`.
- Folder actions can list the two tools in `tools`. They only see their own folder.
- An action without a `tools` list that tries an opt-in tool is told it doesn't list it.

## Files

- `internal/service/data_sources.go` (new): catalog, names, schema, type guessing.
- `internal/service/service.go` (dispatch, caches), `mcp.go`, `http.go`, `site_api.go`.
- `internal/service/runner_tools.go`, `agent_runner.go`, `actions.go`: runner tools, pinning, opt-in.
- `api/tool-schema.json` (0.23.0), `assets.go` (0.112.0), `CHANGELOG.md`, `docs/data-sources.md`
  (new), `docs/dashboards.md`.
- Tests: `data_sources_test.go` (new), `mcp_test.go`, `oauth_resource_test.go`.

## Checks

- Claude ran `go vet ./...` and `go test ./...` on Linux with MariaDB: all pass.
- On the test server, with an agent connected (Claude or ChatGPT): ask it to list the data
  sources in a space with a dashboard (for example the docs space's examples/dashboards/): the CSVs
  and form folders appear with names. Ask for the schema of one: fields and types look right.
- A folder action with `"tools": ["list_data_sources", "get_schema", "write"]` that writes a
  summary of its folder's sources: it lists only its own folder's sources.
