# Metatrash 0.112.0: data sources and SQL

Prepared 2026-12-04 by Claude (thread "Plan Collumii data sources architecture"). Tier: Core.
Slices 1 and 2 of the data sources architecture: finding structured data and its fields, and
read-only SQL over it through the DuckDB program.

## What changes for people

- Agents connected to a space get two read-only tools: `list_data_sources` lists the CSV files,
  folders of filed form copies and folders of Markdown notes in a space, each with a logical name;
  `get_schema` describes one: rows, fields, guessed types and examples. Guide: docs/data-sources.md.
- REST and the site API: `GET .../data-sources` and `GET .../schema?source=`.
- `execute_sql` runs one read-only SELECT over the sources, by their names, when the server has
  `global.sql` on: joins across CSVs and form folders, grouping, up to 500 rows.
  REST `POST .../sql`.
- Folder actions can list the three tools in `tools`. They only see their own folder.
- An action without a `tools` list that tries an opt-in tool is told it doesn't list it.

## Files

- `internal/service/data_sources.go` (new): catalog, names, schema, type guessing.
- `internal/service/data_sql.go` (new): execute_sql, DuckDB lockdown; `config.go` (`global.sql`),
  `dashboard_http.go` (`serveSQL`), `types.go`.
- `internal/service/service.go` (dispatch, caches), `mcp.go`, `http.go`, `site_api.go`.
- `internal/service/runner_tools.go`, `agent_runner.go`, `actions.go`: runner tools, pinning, opt-in.
- `api/tool-schema.json` (0.23.0), `assets.go` (0.112.0), `CHANGELOG.md`, `docs/data-sources.md`
  (new), `docs/dashboards.md`.
- Tests: `data_sources_test.go`, `data_sql_test.go` (new), `mcp_test.go`, `oauth_resource_test.go`.

## Server setup for SQL (optional)

Install DuckDB 1.4.4 (long-term support line) for arm64 from PyPI's `duckdb-cli` wheel, which
holds the plain program, then name it in `global.sql`. Each server, as a user with sudo:

```bash
bash -euo pipefail <<'EOF2'
cd /tmp
rm -rf duckdb-cli
python3 -m pip download --no-deps --only-binary=:all: --platform manylinux2014_aarch64 duckdb-cli==1.4.4 -d duckdb-cli
python3 -m zipfile -e duckdb-cli/duckdb_cli-1.4.4-py3-none-manylinux_2_17_aarch64.manylinux2014_aarch64.whl duckdb-cli/x
sudo install -m 0755 duckdb-cli/x/duckdb_cli-1.4.4.data/scripts/duckdb /usr/local/bin/duckdb
/usr/local/bin/duckdb --version
EOF2
```

Then in the spaces configuration, inside `global`:
`"sql": {"enabled": true, "duckdb": "/usr/local/bin/duckdb"}`, and restart. The service refuses
to start if the path is wrong or DuckDB is older than 1.4. Without `sql`, execute_sql answers
`sql_unavailable` and nothing else changes. Each query's folder goes in the service's `/tmp`
(private with `PrivateTmp=true`). On a server with SELinux enforcing, if the service won't start
or queries fail with "permission denied", check `sudo ausearch -m avc -ts recent` for denials of
`/usr/local/bin/duckdb` before changing anything.

## Checks

- Claude ran `go vet ./...` and `go test ./...` on Linux with MariaDB and DuckDB 1.4.4
  (`METATRASH_TEST_DUCKDB`); the SQL tests also pass with DuckDB 2.0.1. CI has no DuckDB, so
  the SQL tests skip there.
- On the test server, with an agent connected (Claude or ChatGPT): ask it to list the data
  sources in a space with a dashboard (for example the docs space's examples/dashboards/): the CSVs
  and form folders appear with names. Ask for the schema of one: fields and types look right.
- A folder action with `"tools": ["list_data_sources", "get_schema", "write"]` that writes a
  summary of its folder's sources: it lists only its own folder's sources.
- With SQL on: ask the agent "how many open jobs of each type, using SQL" on a space with a jobs
  folder or CSV. Ask it to read /etc/passwd with SQL: it gets an error.
