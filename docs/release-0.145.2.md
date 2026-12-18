# Metatrash 0.145.2: the home page with a query is a missing page

Prepared 2026-12-18 by Claude (thread "Build Excalidraw, calendar, tasks, Gantt and reporting"). On top of 0.145.1.
Ships in Collumii 0.96.137. Previous: [release-0.145.1.md](released/release-0.145.1.md).

## What changes

- `/` with any query (`/?rdt_cid=...`, `/?anything`) now answers the styled "This page isn't here" page (404), as
  every other page does with a query it doesn't know (0.125.1). Before, it redirected to `/spaces/public/`, so every
  visitor from a Reddit ad landed on the public space's dashboard instead of the home page. Ads should link to a page
  that takes their tags (Collumii's /intro).
- Plain `/` is unchanged (the home page; the public space when there is no docs space).
- No configuration, no database change, no new route. Rollback to 0.145.1 is safe.

## Server step

None beyond installing the binary.

## Check

`curl -s -o /dev/null -w '%{http_code}\n' 'https://<site>/?rdt_cid=test'` prints `404` (it printed `302`), and
`curl -s -o /dev/null -w '%{http_code}\n' 'https://<site>/'` still prints `200`.
