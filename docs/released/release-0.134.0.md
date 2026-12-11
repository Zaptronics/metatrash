# Core 0.134.0: converted pages, deleted files, owners wipe history (Obsidian parity release E)

Prepared 2026-12-11 by Claude (thread "Build Obsidian releases F and E"). Tier: Core. Built on Core 0.133.0 (rename release 2,
branch `obsidian-e` from `mtnames-r2`). With Slate Viewer 0.91.0, in Company 0.96.122 (installed straight after 0.96.121).

- `internal/service/converted_pages.go` (new): the front matter a converted page starts with, reading it back (and the
  old `> [Open original ...]` line), `redirectLinks`, and POST `reconvert`.
- `internal/service/docling_pair.go`: pairing writes the front matter and redirects links to the upload to the page.
- `internal/service/space_history.go` (new): GET `deleted`, POST `restore`, GET `usage`, GET/POST `wipe-history`
  (website only; the owner or someone acting for the owner). `wipe_history.go`: `wipeHistoryAs` names an owner's backup
  `<space>-owner-<time>.git`; `wipeLoop` removes those after 7 days.
- Routes in `http.go`, `site_api.go`, `app_abilities.go` (`deleted`, `usage`: read; `restore`, `reconvert`: write;
  `wipe-history` POST: space settings). `deleted` and `usage` are History: visitors of a space shared on the web get
  403 `history_hidden` unless it opens its History (`public_access_test.go`). `api/tool-schema.json`: `restMappings` for the five.
- `internal/service/testdata/converted-pages.json` (new), shared with Slate Viewer `tests/fixtures/`.

**Database**: none. **Config**: none.

**Behaviour change**: new converted pages start with front matter (`original:`, `converter:`, `converted:`, `hash:`)
in place of the "Open original" line; Slate Viewer 0.91.0 shows a Converted / Original switch from it (older Viewers
show the front matter as properties, and the page still works). Links to an upload that gets a page now go to the page.

**Disk**: an owner's wipe keeps the old repository in `/var/lib/metatrash/history-backups/` for 7 days. On a full
disk the wipe fails before changing anything (it writes the new repository beside the old one first).

**Tested** (Linux, Go 1.25): gofmt, vet, `go test ./...` (all pass). `TestSpaceHistoryOnTheWebsite`,
`TestConvertedPagesFixture`, `TestConvertedPageFrontMatter`, the pairing and reconvert tests.

## Checks after release

- Upload a PDF to a folder on the website: its page starts with `original: .mt.assets/<name>.pdf`; a note that linked
  to the PDF now links to the page.
- `curl` as a signed-in owner: GET `/api/v1/site/spaces/<owner>/<slug>/usage` answers `current`, `history`,
  `databases`; GET `.../deleted` answers a list; GET `.../wipe-history` answers `{"running":false}`.
- `journalctl -u 'metatrash*' | grep 'wipe history: space'`: a line for each owner's wipe, with where the backup is.
