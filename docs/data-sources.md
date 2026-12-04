# Data sources

Core 0.112.0. Tool schema 0.23.0.

A **data source** is structured data in a space: rows with named fields.
Agents and people find them without browsing every folder, and see what
fields each one has before they write a dashboard card or a query. Three
kinds are found automatically, at the space's head, every time they are
asked for, so a new, moved or renamed file is found at its new place:

| Kind | What it is | Rows |
| --- | --- | --- |
| `csv` | A `.csv` file whose first line names the fields. | One per line. |
| `forms` | A folder holding filed form copies (front matter with `form` and `submittedAt`). | One per file; the answers are fields. |
| `notes` | A folder of two or more Markdown files that all have front matter and share at least one field besides common page keys (title, description, tags, date and the like). | One per file; front matter keys are fields. |

Files and folders whose names start with a dot are never sources, nor are
folders with more files than a dashboard reads (5,000). A folder that is
none of these kinds can still be described by its path.

Each source has a **name**: its path in lower case with every other
character as `_`, without `.csv` or the trailing `/` (`Sales 2026.csv` is
`sales_2026`, `service/jobs/` is `service_jobs`; a name starting with a digit
gets `t_` in front). Names are unique in a space: when two paths make the
same name, the later path (A to Z) gets `_2`, `_3` and so on.

## Tools

**list_data_sources** (`space`, optional `prefix`): every source, or those in
one folder, with its name, kind, path, a short description (a forms folder
names its forms) and capabilities: `query` means dashboard cards and the
`query` tool can read it, `sql` that `execute_sql` can (when the server has
SQL turned on).

**get_schema** (`space`, `source`): one source, by name or by path (a `.csv`
file or a folder ending in `/`). Returns the source, its number of rows, and
each field's name, type, how many rows fill it and up to three example
values. Types are guessed from the values: `date` (YYYY-MM-DD, with or
without a time), `time` (HH:MM), `number`, `boolean` (true/false, yes/no),
`list` (a field with several values in a row) or `text`. `file` and `folder`
give no examples.

**execute_sql** (`space`, `sql`): one read-only SQL `SELECT` (DuckDB's
dialect: `WITH`, joins, `GROUP BY`, window functions) over the sources, which
are tables by their names. A query may read up to 10 sources. It returns the
columns with their types and up to 500 rows, each an array in column order,
with `truncated` when there were more. Lists of values are joined with `; `.
It needs SQL turned on for the server (below); otherwise it answers
`sql_unavailable` (503) and `query` reads the same sources.

```sql
SELECT j.type, count(*) AS jobs, sum(j.hours * r.rate) AS cost
FROM service_jobs j JOIN service_rates r ON r.type = j.type
GROUP BY j.type ORDER BY cost DESC
```

Errors: `sql_error` (400, DuckDB's message: a typo, an unknown table, or
anything but one SELECT), `sql_timeout` (408), `result_too_large` (413),
`sql_busy` (503).

REST, on a space's API (key, OAuth or site session):

- `GET .../data-sources?prefix=<folder/>`
- `GET .../schema?source=<name or path>`
- `POST .../sql` with `{"sql": "SELECT ..."}`

## Turning on SQL

execute_sql runs the [DuckDB](https://duckdb.org) command-line program, 1.4
or later (1.4 is DuckDB's long-term support line), as a separate process for
each query, so the Metatrash build doesn't change. Install the program for
the server's platform (one file, for example from DuckDB's release
`duckdb_cli-linux-arm64.zip`) where the service can run it, then add `sql`
to `global` in the spaces configuration:

```json
"global": {
  "sql": {"enabled": true, "duckdb": "/usr/local/bin/duckdb"}
}
```

Optional: `maxRunning` (queries at once, default 2), `timeoutSeconds`
(default 20), `memoryMB` (DuckDB's memory for one query, default 256) and
`tempDir` (absolute; the system's temporary folder by default). The service
checks the program's version when it starts and won't start with a wrong
path or an older DuckDB. Without `sql`, nothing changes.

What each query is allowed: DuckDB on its own is not a sandbox, so every run
is locked down before the query starts. The sources the query names are
written as CSV files into a new folder (from the files at head, only sources
the caller may read) and become views; DuckDB may touch files only in that
folder, can't install or load extensions, has its memory and threads capped,
and can't change those settings (`lock_configuration`). DuckDB's own parser
checks, in a run of its own, that the SQL is one SELECT. The process gets an
empty environment and a time limit, its output is capped, and the folder is
removed afterwards. Nothing a query does changes the space.

## Folder actions

An agent running a folder action is pinned to its folder: it sees only the
sources in that folder and below, with paths from its folder; `get_schema`
refuses a name or path outside it (`not_found`) and `execute_sql` has no
tables for them. The three tools are offered only to actions that list them
in `tools`, as `submit` is, so other jobs don't pay for their definitions:

```json
{"actions": [{"name": "summarise", "on": "inbound/*.md", "do": "summary.md", "tools": ["read", "list", "list_data_sources", "get_schema", "execute_sql", "write"]}]}
```
