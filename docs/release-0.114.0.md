# Core 0.114.0: grid cards, SQL cards for visitors, clearer table locks

Prepared 2026-12-05 by Claude (thread "Plan Collumii data sources architecture"). Tier: Core.
With Slate 0.30.0 and Slate Viewer 0.64.0.

- `POST .../sql` `"page"` for grid cards (paging, sorting, search, filters, a column's values).
- Signed out, SQL card reads on spaces shared on the web.
- `locked` on every listed table; `table_locked` says "is locked by a person".

**Database**: no change. **Config**: no change.

**Tested** (Linux, MariaDB, DuckDB 1.4.4): the full suite; `gofmt -l` clean on CR-stripped files.
