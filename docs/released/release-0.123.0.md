# Core 0.123.0: live editing on the website, agents see live text

Prepared 2026-12-07 by Claude (thread "Build Collumii autosave and live editing"; Dave 2026-12-07: build the rest of the
design, steps 3 live editing, 4 agents on the timer and 5 hardening, in the Company repo's
docs/collumii-autosave-live-editing.md). Tier: Core (one person on their own instance, with two browsers or a family
member, needs edits that don't overwrite each other and agents that see the latest text). Built on Core 0.122.0; ships
with Slate 0.32.0 and the Slate Viewer release that turns live mode on, in one Company release.

- **Live documents** (`internal/service/live_documents.go`, new): one shared copy per space and file for everyone
  editing it on the website with autosave on. The service puts every change in order (CodeMirror's collab protocol):
  an editor sends its changes with the version it has seen; on an old version they are refused (409
  `version_mismatch`), the editor fetches what came first and sends again. Changes are CodeMirror change sets, applied
  in UTF-16 units as the editor counts (`live_text.go`); a "\r\n" file is edited with "\n" and committed with "\r\n".
- **Nothing acknowledged is lost**: each change is stored in `metatrash_live_updates` before the answer; the text
  every 100 changes and at each commit in `metatrash_live_documents`. After a restart a document is its last text
  plus the changes after it, and documents with uncommitted changes are committed on the usual timer.
- **Commits**: the autosave timer (10 seconds quiet, at most 60 seconds), as the first person who changed it since the
  last commit and can still change the space; the others are named in `Co-authored-by:` trailers, and history returns
  them as `with`. Ctrl+S (`{"commit": true}`) commits at once.
- **Changes from outside** (an agent, mtsync, a person saving with autosave off): when the space's branch moves, the
  file's new text is merged line by line into the live text and sent to the editors as a change from `metatrash`.
  A clash stops the commits (`conflict` and a note) until someone chooses `{"resolve": "ours"}` (the live text over
  the file) or `"theirs"` (the file's text). A move or delete outside ends the document (`closed`: `moved:<path>` or
  `deleted`).
- **Agents see live text** (step 4): an agent's read (any non-website read), and any write, edit, append, move or
  delete of a file with uncommitted live changes, first commits them (`liveFlush` in the MCP, REST and agent runner
  entry points); a folder delete and a GitHub push commit the space's. The agent's own change then reaches the editors
  live. Deviation from the design's "agent edits ride the same timer": an agent's change is committed when it makes
  it, as before, so its `ifInState` and history stay as they were; editors still see it at once.
- **Site API**: `GET /api/v1/site/spaces/{space}/live?path=P` (join: text, version, people), `GET ...&client=C&version=N
  [&seen=S]` (changes after N; waits up to 25 seconds for one, or for people to move), `POST` `{clientID, version,
  changes, cursor}`, `{clientID, cursor}`, `{commit: true}`, `{resolve}`; `DELETE ...&client=C` (leave). Signed in,
  write access to the space, the site's CSRF token on POST and DELETE.
- **Limits** (step 5): 20 editors per file (409 `limit_reached`), 2,000 live documents per server (503), 1 MB and 1,000
  changes per request, the file's own size limit (and 4 MB) for the text, 2,000 recent changes kept in memory (an editor
  further behind gets 410 `resync` and opens the file again), editors gone after 60 seconds without a request,
  documents dropped from memory (and their rows deleted) 10 minutes after the last editor when nothing is waiting.
  An hourly log line counts joins, changes, refused changes, fetches, commits, outside changes, clashes and resyncs.

**Database** (production, before starting the new binary; additive, the old binary runs with it):

```bash
sudo mariadb metatrash < deploy/account-live-documents.sql
sudo mariadb < deploy/account-grants.sql
```

Without them the server starts, logs `live editing: off until deploy/account-live-documents.sql is applied`, the live
routes answer 404 `live_unavailable`, and the website autosaves as in 0.119.0.

**Config**: none. **Behaviour change**: agents' reads of a file being edited live commit the editors' changes first
(so a read can make a commit). `Co-authored-by:` trailers in commit messages.

**Account deletion**: a person's changes stay in `metatrash_live_updates` only until the next commit of that file (at
most a minute); `authors` lists user IDs until then too.

**Tested**: `TestLiveChanges` (change sets, UTF-16, line diff, three-way merge), `TestLiveDocumentsAgainstDatabase`
(access and CSRF, join, ordering and refusal, a waiting fetch woken, reload from the database as after a restart, the
timer's commit with a co-author, an agent's edit reaching the editors, an agent's read committing live text, a clash
held until resolved, Ctrl+S, cursors, the editor limit, resync, a move ending the document);
`TestHistoryNamesAuthors`, `TestAccountGrantsMatchSQL`. Full suite passes against MariaDB 10.11, and the live and
working-files tests under `-race`.
