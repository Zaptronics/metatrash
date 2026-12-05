# Core 0.114.0: grid cards, SQL cards for visitors, clearer table locks, database rules

Prepared 2026-12-05 by Claude (thread "Plan Collumii data sources architecture"). Tier: Core.
With Slate 0.30.0 and Slate Viewer 0.64.0.

- `POST .../sql` `"page"` for grid cards (paging, sorting, search, filters, a column's values).
- Signed out, SQL card reads on spaces shared on the web.
- `locked` on every listed table; `table_locked` says "is locked by a person".
- `Hooks.DatabaseRules`: an extension may turn an owner's space databases off, allow fewer or smaller ones, and stop agents changing tables or writing. No module sets it in Core alone, so nothing changes there.
- Uploads (and Convert again) now go ahead of background re-conversion in the converter queue; no config change.

**Database**: no change. **Config**: no change.

**Tested** (Linux, MariaDB, DuckDB 1.4.4): the full suite, and again with the converter queue fix; `gofmt -l` clean on CR-stripped files.
