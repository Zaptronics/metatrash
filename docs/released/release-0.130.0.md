# Core 0.130.0: daily notes and template dates

Prepared 2026-12-10 by Claude (thread "Build Obsidian release C keyboard and daily notes"). Tier: Core (anyone running
their own instance wants a daily note and dated templates). Obsidian parity release C, the Core part; goes with Slate
0.35.0 and Slate Viewer 0.87.0 in Company 0.96.119. Built on Core 0.129.0 (9b1cad5), branch `obsidian-c`. 0.128.0 is
still kept for rename release 2. Today's note in a person's Private space on collumii.com is the Viewer preferring
Core's solo space (`siteSpace.privateSpace`): no Company code.

## What changes

- `internal/service/template_dates.go` (new): `formatTemplateDate(day, clock, format)`, Moment tokens, `[literal]`.
- `internal/service/templates.go`: placeholders `{{@today:FMT}}` and `{{@now:FMT}}` (a format after a colon).
- `internal/service/daily.go` (new): `serveToday` (strict JSON, 4 KB), `openToday` (queued; reads the folder's
  `defaultTemplate`; refuses a form template; `CreateOnly` with `IfInState`), `unfinishedTodos`, `dailyText`
  (`{{@todos}}` or `## Carried over`, duplicates skipped), `previousDailyNote` (newest `YYYY-MM-DD.md` before today in
  the folder).
- Wiring: `http.go` resource `today` (POST, a write), `app_abilities.go` (`today` needs write files),
  `site_api.go` (`today` allowed on the site API).
- `internal/service/testdata/template-dates.json`, `daily.json` (new; Slate Viewer copies them byte for byte) and
  `daily_test.go`.
- Go toolchain (security sweep 2026-12-10, SW-01, commit by the security sweep thread): `go.mod` keeps `go 1.25.0` and
  names `toolchain go1.27.5`; `ci.yml` checks the toolchain it built with is go.mod's and runs a new `vulncheck` job
  (`govulncheck@latest ./...`), which release.yml runs first. Not yet compiled with 1.27 anywhere (the cloud can't
  download it): the CI run on the tag is the first real build. Watch for new `go vet` checks and govulncheck findings
  in modules (bump the module and retag if one shows).
- `assets.go` Version 0.130.0, CHANGELOG.

## Tested (cloud)

- `go build ./...`, `go vet ./internal/service/`, `go test ./...` (database tests are skipped without MariaDB; CI runs
  them on the tag).
- A scratch server built from this branch with Slate 0.35.0 and Slate Viewer 0.87.0's website build: the release C
  browser check (16/16) made `Daily/<today>.md` with yesterday's open to-dos, opened it again unchanged, and left the
  old note alone.

## Release

Tag `v0.130.0` on the `obsidian-c` head, as in Company 0.96.119's guide (`release-laptop.ps1` pins it).
