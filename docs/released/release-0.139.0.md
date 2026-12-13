# Core 0.139.0: settings kept with the account

Prepared 2026-12-13 by Claude (thread "Fix findings from the 0.96.126 test run"). Tier: Core (one person running their
own instance, signing in from a laptop and a work PC, wants the same tools in both). On top of 0.138.1. With Slate
Viewer 0.96.0, in Company 0.96.127.

- `internal/service/account_settings.go` (new): `GET /api/v1/site/settings` answers `{"settings": {name: value}}`
  for the signed-in account; `PUT /api/v1/site/settings` with `{"name": "toolLayout", "value": {...}}` keeps one
  (`value: null` forgets it). Names are letters and digits starting with a small letter, at most 40; a value is any
  JSON up to 16 KiB; an account keeps at most 32 (`409 too_many_settings`). Signed out: 401. The usual CSRF header for
  PUT (the site API checks it for every write). The service only stores them; Slate Viewer 0.96.0 keeps the tool
  layout there.
- Table `metatrash_account_settings` (user, name, data, updated_at): `deploy/account-settings.sql` for existing
  databases (additive; schema stays v25; kept on rollback), also in `deploy/account-schema.sql`; grants in
  `deploy/account-grants.sql` (SELECT, INSERT, DELETE, UPDATE of data and updated_at; `mt check` knows them).
  Until both run the routes answer `404 settings_unavailable`, the log says "account settings: kept in each browser
  until deploy/account-settings.sql is applied", and the website keeps the layout in the browser as before.
- Deleting an account deletes its settings.

**Database**: one new table and its grants (above). **Config**: none. **Behaviour change**: none until the website uses
the route.

**Tested** (Linux, Go 1.27.5): `TestAccountSettingsAgainstDatabase` (signed out, CSRF, keep, replace, someone else's,
bad names, not JSON, too big, the 32 cap, forget) and the full `go test ./...` with MariaDB.
