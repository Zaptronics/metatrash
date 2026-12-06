# App permissions (0.122.0)

Each app connected to an account (an AI assistant over MCP, or a REST client) has, on each space it may use, a set of
switches saying what it may do there. They narrow what the app was given when it was connected (read only, or read and
write); they never widen it, and the space owner's choice for a member's apps (read only or read and write) still caps
them. Folder locks (`locked`, `readOnly` in `.metatrash.json`) still apply on top.

| Switch | Lets the app |
|---|---|
| `readFiles` | read, list, search, History, export |
| `writeFiles` | write, edit, append, upload, templates, conversion, GitHub pull and push |
| `deleteFiles` | delete files and folders, move and rename |
| `readTables` | read databases and data sources |
| `changeRows` | add, change and delete rows (INSERT, UPDATE, DELETE, REPLACE) |
| `manageTables` | create, change or drop tables, add or remove databases, lock tables |
| `folderSettings` | change `.metatrash.json` keys other than the ones below, a virtual file's source, re-run folder actions |
| `spaceSettings` | change locks (`locked`, `deleteLock`) and what web visitors see (`public`); for the owner's apps also sharing on the web and the time zone (`space_settings` tool). A lock at `everyone` stays a person's to lift. |
| `appPermissions` | change the person's other apps' switches on the space (`app_permissions` tool), the first seven only, never its own |

An app connected read only has `readFiles` and `readTables`; read and write has the first seven. `spaceSettings` and
`appPermissions` start off for every app and only a person turns them on, in Settings → Services on the website, after
signing in within the last 10 minutes; doing so emails the person. Turning any switch on needs that recent sign-in;
turning switches off does not. An app with `appPermissions` that changes another app emails the person too, and an app
making a space readable on the web emails the owner.

Sending a form needs only `readFiles` (the folder's `fillForms` lock decides).

**Where it's kept**: `metatrash_oauth_grant_spaces.abilities` (bit set; NULL = the defaults of the row's permission).
Change spaces keeps the switches while an app's access stays, narrows them to reading when it drops to read only, and
resets them to the defaults when it rises to read and write. Connecting the app again keeps the ordinary switches and
drops `spaceSettings` and `appPermissions`.

**Tools**: `spaces` lists each space's `permissions`. `space_settings {space, visibility?, timezone?}` and
`app_permissions {space, app?, permissions?}` are on `/mcp/account`. A refusal is 403 `app_permission`.

**Deploy**: `deploy/account-app-permissions.sql` as schema administrator, then `deploy/account-grants.sql`. Until then
every app keeps its defaults and the switches can't be changed (the server logs "apps: app permission switches are off").
