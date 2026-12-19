# Metatrash 0.146.0: a second check that a request stays in its own spaces

Prepared 2026-12-19 by Claude (thread "Show first users their data is safe"). Tier: **Core** (anyone running a
server for more than one person gains it). On top of 0.145.2. Before the outside penetration test booked for
January 2027.

## What changes

- **Space clearance** (`internal/service/clearance.go`). Every HTTP request now carries a list of the spaces it was
  let into. The three doors to a space write to it once they say yes: the site API (`siteSpaceLevel`), apps and
  Sync (`agentSpaceAccess`) and the space's own pages and files (`serveOwnedBrowser`). The repository's read and
  write entry points (`head`, `loadSnapshot`, `blob`, `blobBatch`, `commitFilesLocked`) then check the list: an
  owned space that isn't on it, or a write where only reading was granted, is a breach. Work that doesn't come from
  a request (schedules, the agent runner, mail in, GitHub pulls) carries no list and isn't checked.
- **What a breach does** is set by the new optional `global.clearance` in the spaces configuration:
  - `"log"` (the default, and what this release ships with): a journal line
    `SECURITY space-clearance breach: op=... space=<id> write=... cleared=N enforce=false`, nothing refused;
  - `"enforce"`: the same line, and the request is answered "not found";
  - `"off"`: no check.
- **Features that work across spaces now say so** where they already checked: form copies filed into another of the
  same owner's spaces (`resolveSubmitTo`), a reviewer reading the form a copy came from (`reviews.go`), and the
  account to-do list (`forms_account.go`).
- **Fix: folder-action offers check current access** (`agent_http.go` `actionOfferFor`, new
  `siteSpaceLevelByID`). Someone who started a folder action and later lost access to the space could still see the
  action's details (folder, action and file name, not file contents) on their account page. Now they need to be
  able to read the space today.
- No database change, no new route. Rollback to 0.145.2 is safe (remove `global.clearance` first if you set it:
  0.145.2 refuses unknown configuration keys).

## Server steps

1. Install as usual. Leave `global.clearance` out (log mode).
2. After about a week, look for breach lines:
   `sudo journalctl -u 'metatrash*' --since '-7 days' | grep 'space-clearance breach' | head`
3. None: add `"clearance": "enforce"` to `global` in the spaces configuration and restart. Some: send them to
   Claude first; each names the operation and the space ID.

## Tests

- `TestClearanceListRules`: the list on its own (one space, one level, never lowered, modes).
- `TestClearanceEnforcedDoorsAgainstDatabase`: with enforce on, the app, the site API (owner read and write, member
  read) and the space's zip still work; a stranger still gets 404.
- `TestNoRouteReachesAnotherCustomersSpaceAgainstDatabase`: a second customer, signed in and with their own app,
  tries **every** site API resource (from `siteResources`, every method, bare and with each common query) and
  **every** MCP tool that takes a space (from `tools/list`, with the arguments its schema takes) against the first
  customer's space, by name and by ID. Nothing may answer 2xx or show the space's text. New resources and tools are
  covered automatically. Checked by planting a door bug (a stranger let in read-only): the test failed on 7
  resources, as it should.
- `TestMain` (`clearance_main_test.go`) runs the **whole package** with the check watching: any breach anywhere
  fails the run and names the code path. Full suite with MariaDB and DuckDB: no breaches.
