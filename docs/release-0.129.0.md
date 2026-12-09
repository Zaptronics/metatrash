# Core 0.129.0: links and finding

Prepared 2026-12-09 by Claude (thread "Build Obsidian release B links and finding"). Tier: Core (anyone running their
own instance needs to find notes by name or content, see what links where, list tags, and keep `[[links]]` whole when
notes move). Obsidian parity release B, the Core part; goes with Slate 0.34.0 and Slate Viewer 0.86.0 in Company
0.96.118. Built on Core 0.127.0 (c28dd37) plus the sign-in test fix (36c4ebd, branch `login-test-flake`), branch
`obsidian-b`. 0.128.0 is kept for rename release 2.

## What changes

- `internal/service/note_facts.go` (new): `parseNote` gives one note's Markdown links (as `parseLinks`), wiki links
  (`[[name#place|label]]`, `![[embed]]`; not in code), tags (`#tag` in the body, `tags:` in front matter; not in
  code, links, headings' `#`, or numbers) and `aliases:`. `wikiResolver` mirrors Slate Viewer's `wiki.ts`
  (`resolve`, and `wikiNameFor`, the shortest name that still finds a file from a folder). `legacySlug` folds
  accents (`golang.org/x/text`, now a direct dependency in go.mod).
- `internal/service/links_store.go` (new): per-space `linksStore`, facts by Git blob, file
  `<data>/links/<searchIndexName>.json.gz` (gzip JSON), loaded once, saved in the background (temp file + rename)
  keeping only the blobs the space still has; `linksBackground` lets `Close` wait for a write in flight. Owned
  spaces and the public space both get one; `space_delete.go` removes the file with the space.
- `internal/service/links.go`: the global in-memory `linkCache` is gone (the store replaces it; `warmLinks` saves
  after warming). `linksTo` counts wiki links, adds `lines`, `outgoing` and (`unlinked=true`) `unlinked`.
  Moves rewrite wiki links (`wikiLinkEdits`, with resolvers for before and after the move built by `moveResolvers`)
  as well as Markdown links (`markdownLinkEdits`); edits apply from the end (`applyLinkEdits`).
- `internal/service/finder.go` (new): `find` (names by `fuzzyScore`, nearness by `folderDistance`, then aliases,
  then text through `search`), `tags`, `parseSearchOperators` / `keepPath` / `keepText` / `phraseLines`.
- `internal/service/search_rank.go`: ranked search applies the operators; operators alone list the passing files.
- Routes: `find` and `tags` are GET resources on the site API (`site_api.go`), REST (`http.go`: query `query`,
  `path`, `limit`, `hidden`; `tags` takes `hidden`; `links` takes `unlinked`) and app abilities (read access).
  `types.go` Input `Hidden`, `Unlinked`. `service.go` dispatch, `linksDir`, `linksBG`.
- `internal/service/testdata/wikilinks.json` (new): the wiki-link fixture shared with Slate Viewer
  (`tests/fixtures/wikilinks.json`, same bytes) and its Rust twin.
- `assets.go` Version 0.129.0. docs/search-index.md: "Search operators" and "The links index and the finder".

No database, grant or config change. The service makes `<data>/links/` on first write (mode 0700, beside `repos/`);
on a server with SELinux the folder takes the data folder's context. Deleting a links file is safe: the next request
reads the notes again.

## Tested (cloud)

`gofmt -l .` clean, `go vet ./internal/service/`, `go test ./...` passes (database tests are skipped here without
MariaDB; CI runs them on the tag). New: `TestWikiLinkFixture`, `TestParseNoteFacts`, `TestMoveUpdatesWikiLinks`,
`TestLinksBacklinksOutgoingUnlinked`, `TestFindAndTags`, `TestLinksStoreOnDisk`.

## Release

Tag `v0.129.0` on the `obsidian-b` head, as in Company 0.96.118's guide (`release-laptop.ps1` pins it).
