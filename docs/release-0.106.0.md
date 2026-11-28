# Core 0.106.0: bigger list pages and versioned Slate addresses

Prepared 2026-11-28 by Claude (thread "Fix the small bugs batch"), released
with Company 0.96.82 and Slate Viewer 0.52.0; Slate stays 0.26.2. Built on
Core 0.105.0 (record pointers, Company 0.96.81). Tier: Core.

The site's Files list fetched a whole space 100 files a request: 28 requests
one after another (3.1 s) for dave-zap/metatrash's 2,787 files. `files`
now takes `limit` up to 1,000 (`maxListLimit`), so the same space is 3
requests. Each list page already sorted the full snapshot, so fewer pages is
less server work too. History stays at 100 a page, search at its own limit.
With `since=` nothing changes (all changes in one answer, as before).

Slate's `slate.js` and `slate.css` had fixed addresses, so a cache in
front of the site could keep an old Slate after a release (small ideas item
15). The app page now links them as `?v=<hash>` (16 hex digits of the
SHA-256 of what this server sends). That address is cached for a year
(`immutable`); the plain address and any other hash answer `no-cache` with
an `ETag`, so an unchanged file is a 304. Files Slate loads itself
(`mermaid/`, `languages/`, `charts/`) are found next to its address and are
unaffected.

Upgrade: nothing to apply. Rollback: to 0.105.0 as it was (Slate Viewer
0.52.0 then gets a 400 for 1,000 and asks 100 a page again).

Tests: `TestListPageLimit`, `TestSlateVersionedAddresses`; all of Core passes without a database (cloud
copy, 2026-11-28). Database tests run in step 0 of Company's
docs/release-0.96.82.md.
