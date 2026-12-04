# Metatrash 0.112.0: data sources, SQL and a database per space

Prepared 2026-12-04 by Claude (thread "Plan Collumii data sources architecture"). Tier: Core.
Slices 1 to 3 of the data sources architecture: finding structured data and its fields,
read-only SQL over it through the DuckDB program, and a SQLite database in every space that
people and agents change through execute_sql.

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
- Databases count toward the space's storage and the account's allowance; Settings shows them.
- The space's owner adds more databases (up to 10 with main) and removes them; agents write to one by
  naming it in `database`, and read its tables as `<database>.<table>`.
- Slate Viewer 0.63.0 has the Settings page for it: Settings → Spaces → a space → Data sources.
- Every space has a database, `main`, made on its first write. `execute_sql` with one INSERT,
  UPDATE, DELETE or REPLACE, or CREATE/ALTER/DROP of a TABLE or INDEX, changes it (needs write
  access; works with SQL off). Its tables are data sources of kind `table`, readable with SELECT
  when SQL is on.
- A table a person creates is locked against agents: they may change its rows but not alter,
  rename or drop it. Agents' own tables are theirs. People release a lock with
  `POST .../table-lock` `{"table": "...", "locked": false}` (a settings page comes later).

## Files

- `internal/service/data_sources.go` (new): catalog, names, schema, type guessing.
- `internal/service/data_sql.go` (new): execute_sql, DuckDB lockdown; `config.go` (`global.sql`),
  `dashboard_http.go` (`serveSQL`), `types.go`.
- `internal/service/service.go` (dispatch, caches), `mcp.go`, `http.go`, `site_api.go`.
- `internal/service/runner_tools.go`, `agent_runner.go`, `actions.go`: runner tools, pinning, opt-in.
- `internal/service/storage.go`, `site_account.go`, `admin_storage.go`: databases in storage.
- `.github/workflows/ci.yml`: DuckDB for the SQL tests (see CI below).
- `internal/service/data_db.go`, `data_sql_parse.go` (new): the space databases, statement
  sorting, writes and locks; `space_delete.go` removes a purged space's database.
- `go.mod`, `go.sum`: modernc.org/sqlite v1.59.0 (pure Go; the binary grows about 6 MB).
- `api/tool-schema.json` (0.23.0), `assets.go` (0.112.0), `CHANGELOG.md`, `docs/data-sources.md`
  (new), `docs/dashboards.md`.
- Tests: `data_sources_test.go`, `data_sql_test.go`, `data_db_test.go` (new), `mcp_test.go`,
  `oauth_resource_test.go`.

## Space databases: nothing to set up

The databases live in the service's data folder, under `databases/` (one folder per space,
`c-<name>` or `o-<id>`, holding `main.sqlite` and, while it is open, its `-wal` and `-shm`
files). They are not in Git, so they are not in a space's history or export. Each is capped at
1 GB. The service makes the folder itself on the first write; nothing to install or configure.
Check that the server's backup covers the data folder's `databases/` (a copy taken while the
service runs can miss the last seconds of changes still in the `-wal` file).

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
- Space database, with an agent connected read-write: ask it to create a table `visits` (day,
  people) and add two rows; list_data_sources shows `visits`, kind `table`, created by an agent,
  not locked. Ask it to drop the table: it can.
- On the site (signed in), run `CREATE TABLE prices (item TEXT, price REAL)` through the site API
  `POST .../sql`; then ask the agent to add a column to `prices`: it is told the table is
  locked, and can still add rows. `POST .../table-lock` `{"table": "prices", "locked": false}`,
  then the agent can add the column.
- With a read-only connection, an INSERT is refused for access; a SELECT still works.
- Settings → Spaces → a space → Data sources: the tables are listed with their locks; Release and
  Lock work; add a database `sales`, ask the agent to create a table in it (`database: sales`) and
  to join it with a main table; remove `sales`.
- Settings → Spaces: Storage names the databases once a space has one.

## CI

`.github/workflows/ci.yml` gains a DuckDB step so the SQL tests run in CI. The device tools can't
write under `.github/`, so the new file is at `C:\Claude\zt\wt\metatrash-data-sources-ci.yml`.
Before committing, in PowerShell:

```powershell
Copy-Item 'C:\Claude\zt\wt\metatrash-data-sources-ci.yml' 'C:\Claude\zt\wt\metatrash-data-sources\.github\workflows\ci.yml'
git -C 'C:\Claude\zt\wt\metatrash-data-sources' add .github/workflows/ci.yml
git -C 'C:\Claude\zt\wt\metatrash-data-sources' commit -m 'CI: DuckDB for the SQL tests'

```
