# Core 0.125.1: a proper "page not found" page instead of the JSON 404

Prepared 2026-12-08 by Claude (thread "Fix missing-file JSON page trapping users"). Tier: Core (anyone running their
own instance wants people who open a missing page to get a page they can read and leave). Built on Core 0.125.0;
goes with Slate Viewer 0.77.1. For Company 0.96.114.

Dave on testserver (0.96.113): opening the site's home page sent him back to his last place, a public-space page
the test cases had since removed, which answered the bare JSON `{"error":{"code":"not_found","message":"File or
revision not found."}}`. Every visit to `/` did the same, so he could not get out.

Why: 0.108.1 sent browsers opening a missing page of an owned space (or the docs space) somewhere else, but the
public space (`browser.go serveBrowser`, nightly reset, test cases) never had that, and a few other owned-space
answers (an unknown query, a malformed space name, a space whose repository isn't loaded) still sent JSON.

- `owned_space_http.go leaveMissingPage`: a browser navigation (`Sec-Fetch-Mode: navigate`, not `?format=md`,
  `?raw`, `?download` or `?export`) to a missing file, folder or space now gets a **404 page** in the sign-in pages'
  look (`web/oauth.html`, new mode `missing`): "This page isn't here", why that may be, and buttons **Go to the
  space's home page** (when that space's home page exists and isn't the missing page), **Your spaces** (signed in;
  "Browse spaces" signed out) to `/spaces/`, and **Home**. It no longer redirects: people see what happened, and
  the page is a 404 so the site app never remembers it. Signed out, a private space still asks for sign-in first,
  so the page reveals nothing new. `oauthPage.HomeURL` is new (not `ContinueURL`, which refreshes the page).
- `browser.go serveBrowser`: the public space's missing files and folders get the same page (space home =
  `/spaces/public/`).
- `serveSpacePage`: an unknown query, a malformed owner/space name, or a space whose repository isn't loaded also
  get the page when a browser opens them.
- Programs (no `Sec-Fetch-Mode: navigate`, or asking for the file's text or bytes) still get the JSON 404.

Test: `missing_page_test.go TestMissingPageShowsPage` (was TestMissingPageRedirects; MariaDB): owned missing file
and folder (offers the space home), unknown query, a space that isn't there, a space the person can't open (no
home link), the public space's missing file and folder (offers `/spaces/public/`); the real page still opens and
programs still get JSON. Full Core suite with MariaDB passed in the cloud (DuckDB tests skipped).

No database, grant or config change.

## Checks for Dave (testserver)

1. Open `https://testserver/spaces/public/no-such-page.md`: a "This page isn't here" page with **Go to the space's
   home page**, **Your spaces** and **Home**; each button works.
2. Open a missing file in one of your own spaces, e.g. `https://testserver/spaces/<you>/<space>/no-such-page.md`:
   the same page; **Go to the space's home page** opens that space.
3. Open that missing page, then type `https://testserver/` in the address bar: the home page opens (with Viewer
   0.77.1 it never sends you back to the missing page).
