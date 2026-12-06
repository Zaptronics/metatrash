# Core 0.121.0: security sweep fixes (SQL in safe mode, what a public space shows)

Prepared 2026-12-07 by Claude (thread "Adversary data-exfiltration sweep"). Tier: Core (one person running their own
instance needs to know, and decide, what sharing a space on the web gives away). Built on Core 0.120.1; for Company
0.96.111 with Slate Viewer 0.70.0. Report: the Company repo's notes/security-sweep-2026-12-06.md.

- **S-01, SQL runs in DuckDB's safe mode** (`data_sql.go`): the sources are loaded into a database file by a run that
  holds no query text; the query then runs on that file alone with `-safe -readonly`, where the DuckDB program's own
  dot-commands (`.read`, `.output`, `.shell` ...) and all file access are off. Query text (or a grid page's search or
  filter text) with a line starting with `.` is refused before anything runs.
- **S-02, tables are hidden from visitors unless opened** (`public_access.go`, new): someone who reads a space only
  because it is shared on the web, and everyone in a spaces.json public space, sees a table only when the space root's
  `.metatrash.json` says so: `"public": {"tables": {"visits": "read", "sales.orders": "write"}}`. Hidden is the default,
  for every table that exists now and every new one. Visitors change rows only of a `write` table and only where they
  may change files (the public space), never create, change or drop tables, lock them, or read a hidden table through a
  write.
- **S-03, History is the members' unless opened**: `"public": {"history": true}` lets visitors read History and older
  versions; without it they get 403 `history_hidden`, and the file list answers `"history": false` so the site app hides
  its History buttons. Members and owners are never affected.
- **Only a person, and only a member, changes `public`** (`locks.go`): agents are refused, and so is a visitor changing
  the public space. `public` belongs on the space root only, and is never inherited.
- **Share on the web summary**: `GET .../publishing` (the website, the space's owner) counts files, uploaded files and
  saved versions and lists each table with its rows and level; `POST .../publishing` with
  `{"ifInState", "history", "tables"}` writes the root's `public` key, keeping its other keys in order.
- **S-04, activity**: visitors of a space shared on the web no longer see who else is reading or the agents' jobs, and
  are not shown to others as reading.

**Behaviour change to know about:** tables of spaces already shared on the web, and of the public space, are hidden
from visitors after this release until opened (a dashboard card reading one shows nothing to visitors), and History is
hidden from visitors of those spaces. For the public demo, set `public` in `dave-zap/grandiose-bridges`' root settings
(Settings > Spaces > grandiose-bridges, Share on the web); the nightly reset copies it.

**Database**, **grants**, **config**: no change. The DuckDB program needs `-safe` (1.4 has it).

**Tested** (Linux, Go 1.25, MariaDB 10.11, DuckDB 1.4.4): `go test ./...` with the MariaDB-backed tests and DuckDB, all
pass. New: `TestExecuteSQLDotLines`, `TestPublicConfig`, `TestPublicTablesForOutsiders`,
`TestPublicAccessAgainstDatabase`.
