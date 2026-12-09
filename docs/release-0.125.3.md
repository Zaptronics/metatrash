# Core 0.125.3

Two live editing fixes and one for guided tours. No database, grant or config change.

- **An editor that left stays gone** (`internal/service/live_documents.go`): `DELETE .../live?client=` records the
  editor in `left` (kept for a minute, like a quiet editor); `touch` refuses it with `410 left`. Before, a long poll
  the browser had given up on was still waiting on the server; the leave woke it and its loop put the editor back,
  so the others (and the person's own window, after rejoining) saw a second cursor of theirs for about a minute.
- **A newcomer wakes the others' long polls** (`touch` broadcasts), so they see the new person at once instead of
  at the end of their 25-second wait.
- **Guided tours past the missing page** (`internal/service/web/tour-return.js`, `browser.go`, `web/oauth.html`; from
  the thread "Plan the Collumii interactive demo"): the missing page loads `/assets/tour-return.js` when it offers a
  space home; if the address is one of the tab's tour-only pages (`slate-viewer.tour-pages` in sessionStorage) it
  goes to the space home, where Slate Viewer 0.83.0 reopens the tour's step.

Tested: `go test ./...` (the MariaDB tests too), gofmt, go vet; and an automated browser run with Slate Viewer 0.82.0
(two signed-in people in headless Chrome on a local server).
