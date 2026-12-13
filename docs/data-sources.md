# Data sources

Core 0.112.0. Tool schema 0.23.0.

A **data source** is structured data in a space: rows with named fields.
Agents and people find them without browsing every folder, and see what
fields each one has before they write a dashboard card or a query. Three
kinds are found automatically in the space's files, at its head, every time
they are asked for, so a new, moved or renamed file is found at its new
place. The fourth is the tables of the space's own database:

| Kind | What it is | Rows |
| --- | --- | --- |
| `csv` | A `.csv` file whose first line names the fields. | One per line. |
| `forms` | A folder holding filed form copies (front matter with `form` and `submittedAt`). | One per file; the answers are fields. |
| `notes` | A folder of two or more Markdown files that all have front matter and share at least one field besides common page keys (title, description, tags, date and the like). | One per file; front matter keys are fields. |
| `table` | A table of the space's database (below). | Its rows. |

Files and folders whose names start with a dot are never sources, nor are
folders with more files than a dashboard reads (5,000). A folder that is
none of these kinds can still be described by its path.

Each source has a **name**: its path in lower case with every other
character as `_`, without `.csv` or the trailing `/` (`Sales 2026.csv` is
`sales_2026`, `service/jobs/` is `service_jobs`; a name starting with a digit
gets `t_` in front). Names are unique in a space: when two paths make the
same name, the later path (A to Z) gets `_2`, `_3` and so on. A table keeps
its own name; a file source with the same name gets `_file` added.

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

**execute_sql** (`space`, `sql`): one SQL statement. A `SELECT` reads; a
change goes to the space's database (below). A `SELECT` (DuckDB's dialect:
`WITH`, joins, `GROUP BY`, window functions) reads the sources, which are
tables by their names, files and database tables alike. A query may read up to 10 sources. It returns the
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
anything but one SELECT), `sql_timeout` (408), `result_too_large` (413; also
a table of more than 200,000 rows), `sql_busy` (503).

REST, on a space's API (key, OAuth or site session):

- `GET .../data-sources?prefix=<folder/>`
- `GET .../schema?source=<name or path>`
- `POST .../sql` with `{"sql": "SELECT ..."}` (or a change; `"read": true`
  refuses a change, as dashboard cards send). With `"read": true`, `"page"`
  asks for one page of the result (0.114.0, grid cards): `{"size": 25,
  "offset": 0, "sort": "day", "desc": true, "search": "north", "columns":
  ["place"], "filters": {"place": "North"}}` answers that page's rows and
  `total`, the rows before paging (`size` 1 to 200; search ignores case;
  a filter keeps rows whose column, as text, is the value). `{"values":
  "place"}` instead answers the column's different values (up to 200), for
  a filter's choices. Column names are quoted as names and values as text,
  so a page can't change the query, which runs as any other read.
  Signed out, the site API runs a read on a space shared on the web, as a
  query card's (0.114.0); a change still needs signing in. Visitors see only
  the tables the space opens to them (below, 0.121.0).
- `POST .../table-lock` with `{"table": "visits", "locked": false}` (people
  only; `"database"` for a database other than main)
- `GET .../databases`: the space's databases and their tables; `POST
  .../databases` with `{"name": "sales"}` or `{"name": "sales", "remove":
  true}` (the space's owner, signed in)

## The space's database

Every space has a database called `main`: SQLite, kept by the service under
its data folder (`databases/`), outside the space's Git history. It is made
the first time something writes to it. Its tables are data sources of the
whole space (not of a folder), listed with kind `table`, `database: main`,
who made them (`createdBy`: person or agent) and whether they are `locked`.

execute_sql changes it with one statement in SQLite's dialect, and needs
write access to the space (a read-only key or connection is refused):

- `INSERT`, `UPDATE`, `DELETE` or `REPLACE` changes rows (also after `WITH`).
- `CREATE TABLE`, `ALTER TABLE` and `DROP TABLE` change tables;
  `CREATE [UNIQUE] INDEX` and `DROP INDEX` indexes. No temporary or virtual
  tables, views or triggers.

```sql
CREATE TABLE visits (day TEXT, people INTEGER, note TEXT)
INSERT INTO visits VALUES ('2026-12-04', 12, 'market day')
```

It answers with `changed` (rows inserted, updated or deleted) and the
tables `created`, `altered` or `dropped`. Names starting with `_metatrash` or
`sqlite_` are reserved. A change runs alone, in a transaction, with a time
limit.

**Storage.** A space's databases count toward its storage, with its Git
history and files: the owner's limit for the space and the account's
allowance apply to them as to files (`space_limit`, or the plan's own
refusal), and Settings shows them. A change that only removes (`DELETE`,
`DROP`) is always let through. Each database also stops at 1 GB
(`storage_limit`, 507). One change may add at most 64 MB, and one value
(a text or blob) is at most 32 MB, so a single statement can't add more than
that past the allowance; split bigger loads into several changes. Parameters
(`?`, `:name`, `@name`, `$name`) are refused: write the values into the
statement.

**More databases.** The space's owner can add up to nine more next to main
(Settings → Spaces → the space → Data sources, or `POST .../databases`), and
remove them with all their tables. A name is 1 to 32 lower-case letters,
digits and `_`, starting with a letter. A change goes to one by naming it in
execute_sql's `database` (`{"database": "sales", "sql": "INSERT ..."}`;
`not_found` when there is none); reads name its tables `sales.orders` and may
join them with main's tables and the space's files. Its tables are listed as
`sales.orders` with `database` and `table`.

**Who may change tables.** Anyone who may write to the space, person or
agent, may create tables and change their rows. A table a **person** creates
is locked against agents: an agent can still add, change and delete its rows
and index it, but altering its columns, renaming it or dropping it answers
`table_locked` (403) and nothing changes. Tables an **agent** creates stay
free for agents to alter and drop, as scratch tables. A person releases a
table's lock (or sets it again) with `POST .../table-lock`; a renamed table
keeps its lock.

Reads see the database through DuckDB like the other sources: each table
the query names is copied, typed, into the query's folder first, so reads
need SQL turned on; changes don't. Agents running folder actions can read
tables only when their folder is the whole space, and can't change the
database from inside a folder.

### Rules from an extension

A module may narrow these rules for the spaces of some owners
(`extension.Hooks.DatabaseRules`, 0.114.0); Collumii organisations on
Enterprise set them on their settings page. The rules can turn the
databases off (`databases_off`: tables aren't listed or readable, nothing
writes to them, their files are kept, and the space's files stay readable as
sources), allow fewer databases than 10, cap each database below 1 GB
(`storage_limit`, the change is undone), stop agents creating, altering or
dropping tables (`agent_no_schema`), or stop agents changing the databases
at all (`agent_read_only`). People keep Core's rules. `GET .../databases`
answers the space's current `max`, `maxBytes`, `off`, `agentNoSchema` and
`agentReadOnly`.

## Spaces shared on the web (0.121.0)

Someone who reads a space only because it is shared on the web (not its
owner or a member), and everyone in a spaces.json public space, sees a
table only when the space root's `.mt.json` opens it:

```json
"public": {"history": false, "tables": {"visits": "read", "sales.orders": "write"}}
```

Tables are named as in SQL (`table` for main's, `database.table` for the
others). `hidden`, the default for any table not named, means visitors can't
see it exists: it isn't in `databases`, data sources or SQL. `read` lets
anyone read its rows. `write` also lets signed-in visitors add, change and
delete its rows where they may change files (only the public space lets
them); a write naming a hidden table, or changing a `read` one, is refused,
and visitors never create, change, drop or lock tables. `history` does the
same for History (see the space settings). Only a person who is a member
changes `public`; the website's Settings > Spaces > a space > Share on the
web shows what is shared and sets it.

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
`tempDir` (absolute; the system's temporary folder by default; use a folder on
disk where the system's is in memory, tmpfs). A query that outgrows its
memory may also write as much again to `tempDir`, and no more. Each client
may send 60 SQL statements a minute (30 for visitors of a space shared on the
web; each MCP connection 60), and a query waits at most 10 seconds for a free
turn (`sql_busy`, 503). The service
checks the program's version when it starts and won't start with a wrong
path or an older DuckDB. Without `sql`, nothing changes.

What each query is allowed: DuckDB on its own is not a sandbox, so every run
is locked down before the query starts. The sources the query names are
written as CSV files into a new folder (from the files at head, only sources
the caller may read) and loaded into a database file there, by a run that
holds no query text and may touch files only in that folder. The query then
runs on that database file alone, read-only, in DuckDB's safe mode
(`-safe`, 0.121.0): no file or shell access, and none of the program's own
dot-commands (`.read`, `.output`, `.shell` ...). Query text with a line that
starts with `.` is refused before anything runs. DuckDB can't install or
load extensions, has its memory and threads capped, and can't change those
settings (`lock_configuration`). DuckDB's own parser checks, in a safe-mode
run of its own, that the SQL is one SELECT. The process gets an
empty environment and a time limit, its output is capped, and the folder is
removed afterwards. Nothing a SELECT does changes the space. DuckDB never
opens the space's database: Go copies the tables a query names into the
folder.

## Dashboard cards

A card can read with SQL (Slate 0.29.0, Slate Viewer 0.63.0): `sql:` in place of `source:`, one
SELECT on one line. A chart takes the first column as its label and the second as its number; a count
shows the first value of a one-row answer; a table or list shows the rows. The website sends it with
`"read": true`, so a card can never change anything. The desktop app doesn't run SQL cards yet.

A grid (Slate 0.30.0, Slate Viewer 0.64.0, Metatrash 0.114.0) is a table to browse: `show: grid`
with `sql:` or `source:`, `page-size` (25; up to 200), `search` (the columns the search box looks
in) and `filters` (columns with a drop-down of their values). Click a header to sort. A `sql:` grid
asks for each page (`page` above), so it suits big tables; a `source:` grid pages up to 500 rows in
the browser and works without SQL.

````markdown
```card
title: Visits
size: full
show: grid
sql: SELECT day, people, place FROM visits ORDER BY day DESC
search: place
filters: place
```
````

````markdown
```card
title: Hours by type
show: bar
sql: SELECT type, sum(hours) AS hours FROM service_jobs GROUP BY type ORDER BY hours DESC
```
````

## Folder actions

An agent running a folder action is pinned to its folder: it sees only the
sources in that folder and below, with paths from its folder; `get_schema`
refuses a name or path outside it (`not_found`) and `execute_sql` has no
tables for them. A pinned agent sees no database tables and can't change the
database (`forbidden`). The three tools are offered only to actions that list them
in `tools`, as `submit` is, so other jobs don't pay for their definitions:

```json
{"actions": [{"name": "summarise", "on": "inbound/*.md", "do": "summary.md", "tools": ["read", "list", "list_data_sources", "get_schema", "execute_sql", "write"]}]}
```
