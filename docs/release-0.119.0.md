# Core 0.119.0: autosave and private drafts on the website

Prepared 2026-12-06 by Claude (thread "Discuss Collumii autosave and collaboration"). Tier: Core (one person on
their own instance wants their edits kept and saved for them as much as a hosted customer does). Step 1 of
Company docs/collumii-autosave-live-editing.md (sections 2a and 14). Built on Core 0.118.1; the next Company
release carries it, with Slate Viewer 0.68.0.

- **Working files** (`internal/service/working_files.go`): what a person is editing on the website is kept in the
  account database between their keystrokes and Git, one row per person, space and file (at most 50 each).
- **Autosave**: a row in `autosave` mode is committed as its person 10 seconds after the last change, or at most
  60 seconds after the first unsaved one. Timers are in memory and are set again from the table at start, so a
  restart loses nothing. Keystroke saves don't use up a space's write operations.
- **Drafts**: with autosave off a row is a private `draft`: nothing commits it, only its person sees it.
- **Never over someone else's change**: the commit is a write with the row's base state. If the file changed
  since, the row stops with a note and the website asks the person to compare.
- **Site API**: `GET`/`DELETE /api/v1/site/working`, `GET`/`PUT`/`POST /api/v1/site/spaces/{space}/working`.
  They answer 404 `working_unavailable` until the table is there, and the website then works as before.

**Database**: new table `metatrash_working_files` from `deploy/account-working-files.sql` (additive; schema stays
v25; an older executable ignores it). Run it as schema administrator, then `deploy/account-grants.sql`
(new grants on that table). Fresh installations get it from `deploy/account-schema.sql`. An account's rows are
removed when the account is deleted.

**Config**: no change.

**Tested** (Linux, Go 1.25, MariaDB 10.11): `go test ./...` including `TestWorkingFilesAgainstDatabase`;
`gofmt`, `go vet` clean.
