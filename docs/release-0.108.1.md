# Core 0.108.1: a missing page opens somewhere you can carry on

Prepared 2026-11-29 by Claude (thread "Build collaborative forms and
workflows", from Dave's report after releasing Company 0.96.87). Ships in
Company 0.96.88.

**What changed**: a browser opening a site page that isn't there (a deleted
file or folder, a space that went away or that the account can't open) is
redirected (302) instead of shown the bare JSON 404: to the space's top
folder when its home page is there and isn't the missing page, else to
`/spaces/` (the public space). Only navigations (`Sec-Fetch-Mode: navigate`)
without `?format=md`, `?raw` or `?export` are redirected; programs still get
`404 not_found`. Signed-out visitors to a private space still go to sign-in.

**Database**: no change. **Config**: no change.

**Tested**: the full Core suite with MariaDB (`go test ./... -count=1` with
`METATRASH_TEST_DB_CONFIG`), including the new `TestMissingPageRedirects`,
on a Linux copy of v0.108.0 plus this change. `go vet ./...` clean.
