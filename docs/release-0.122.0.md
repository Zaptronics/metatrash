# Core 0.122.0: app permissions (what each connected app may do in each space)

Prepared 2026-12-07 by Claude (thread "Adversary data-exfiltration sweep"). Tier: Core (anyone running their own
instance who connects an AI assistant needs to limit what it can do; an organisation-wide ceiling set by an admin would
be Enterprise, later). Built on Core 0.121.0 (branch security-sweep); ships in Company 0.96.111 (folded in 2026-12-07), with Slate Viewer
0.71.0. Design: docs/app-permissions.md.

- **Switches** (`internal/service/app_abilities.go`, new): readFiles, writeFiles, deleteFiles, readTables, changeRows,
  manageTables, folderSettings (ordinary), spaceSettings (privileged), appPermissions (highest). The access check
  (`agentSpaceAccess`) works out the app's switches on the space and leaves them in the request's context; each entry
  point asks for what its operation needs (`opAbility`): MCP tools (`mcp.go`), REST (`http.go`), module tools
  (`extension_tools.go`), uploads (`mcp_upload.go`), search across spaces (`search_rank.go`). Writes in SQL ask
  changeRows for rows and manageTables for anything else (`data_db.go`); `.metatrash.json` writes ask folderSettings,
  and `locked`, `deleteLock`, `public` ask spaceSettings (`locks.go`), never lifting an `everyone` lock.
- **New tools on /mcp/account** (`app_permissions.go`): `space_settings` (read; the owner's app with spaceSettings
  changes `visibility` private/web and `timezone`; making a space public emails the owner) and `app_permissions` (list
  the person's apps on the space; set another app's ordinary switches; emails the person). `spaces` lists each space's
  `permissions`. Tool schema: api/tool-schema.json.
- **Settings → Services**: the services answer gives each app space `id`, `permissions`, `allowed` and
  `appPermissions: true` when the server can change them; `POST /api/v1/site/account/services/apps/{id}/permissions`
  `{"space": "<id>", "permissions": [...]}` saves. Turning anything on needs a sign-in within 10 minutes (403
  `step_up_needed` otherwise); turning on spaceSettings or appPermissions emails the person.
- **Keeping switches**: Change spaces keeps them while the access stays, narrows them when it drops to read only,
  defaults when it rises; connecting the app again keeps the ordinary ones and drops the privileged ones.
- **Security headers on every answer** (`http.go`, from the ZAP scan of 2026-12-07): `X-Frame-Options: SAMEORIGIN`
  (answers that set DENY or `frame-ancestors 'none'` keep them) and `Strict-Transport-Security: max-age=31536000` (no
  includeSubDomains, no preload).
- A read-only app can still send forms (readFiles; the `fillForms` lock decides), as before.

**Database** (production, before starting the new binary; additive, the old binary runs with it):

```bash
sudo mariadb metatrash < deploy/account-app-permissions.sql
sudo mariadb < deploy/account-grants.sql
```

Without them the server starts, logs `apps: app permission switches are off until deploy/account-app-permissions.sql
is applied`, and every app keeps its defaults.

**Config**: none. **Behaviour change**: none for existing apps (NULL = defaults). The website's Settings → Services
answer has new fields; Slate Viewer 0.71.0 shows them.

**Tested** (Linux, Go 1.25, MariaDB 10.11, DuckDB 1.4.4): `go test ./...` with the MariaDB-backed tests and DuckDB, all
pass. New: `TestAbilityBasics`, `TestAppPermissionsAgainstDatabase` (narrowing, SQL rows vs tables, folder vs
privileged settings, space_settings for owner vs member, app_permissions limits, recent sign-in, Change spaces and
reconnecting keep switches, REST and MCP).
