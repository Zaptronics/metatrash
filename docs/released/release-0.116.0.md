# Core 0.116.0: "private" kept for Private spaces, links index, moves that keep links working

Prepared 2026-12-05 by Claude (thread "Build the remaining small bugs", Dave's small bugs items 24, 17b, 17c).
Tier: Core. Built on Core 0.115.0 (the compactor release); with Slate Viewer 0.66.0 and Slate 0.31.0.

- Ordinary create, administrator rename and move to another account refuse the addresses `private` and
  `private-N`, which solo (Private) spaces use. Existing spaces at those addresses keep them.
- `GET .../links?path=` (REST and site API): the files whose Markdown links reach a file or folder.
- `POST .../move` takes `"updateLinks": true`: links the move would break are rewritten in the same commit;
  the answer's `links` names the files updated and any skipped (read-only for the writer, GitHub folders).
  The MCP `move` tool takes `updateLinks` too (`api/tool-schema.json`).
- Originals in `assets/` aren't converted by themselves (uploads, reads, search, activity); Convert to Markdown still
  converts them (compactor thread's fix, cherry-picked from its branch `compactor`, commit 3d48463).

**Database**: no change. **Config**: no change. **Grants**: no change.

**Tested** (Linux, Go 1.25): `go test ./... -timeout 30m` passed (database tests skip without a test database);
the new tests by name. Run the database suite on the laptop or CI as usual.
