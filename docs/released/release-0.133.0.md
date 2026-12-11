# Core 0.133.0: folder settings are .mt.json, new files go to .mt.assets/ (rename, release 2 of 2)

Prepared 2026-12-07 by Claude (thread "Rename to hidden .mt system files"). Tier: Core. Rebuilt 2026-12-11 on Core 0.132.0
(branch `mtnames-r2` in `C:\Claude\zt\wt\metatrash-mtnames`). With Slate Viewer 0.90.0, in Company 0.96.122.

**Order matters.** Core 0.124.0 (with Viewer 0.76.0, in Company 0.96.112) must be running on the test server and ip-172-31-16-53
first; Dave's plan installs 0.96.121 (which carries it) and then 0.96.122 straight after, 13 Dec. Only then this release. Rolling back from 0.133.0 to any release from 0.124.0 on, 0.132.0 (Company 0.96.121) included, is safe (they read `.mt.json`); rolling back to
0.123.0 or older is not: those see folders without settings and use defaults (locks, actions and email addresses
would look gone until 0.124.0 or newer runs again; nothing is deleted, the files are still in each space).

- `internal/service/git.go` `provision`: `renameFolderConfigs` before `addMissingFolderFiles`, each time a space
  opens; one commit per space the first time, none afterwards.
- `internal/service/folder_config.go`: `folderConfigName` is `.mt.json`. `internal/service/docling.go`:
  `assetsFolderName` is `.mt.assets` (pairing originals and figures, email attachments, form photos).
  `docling_pair.go` `doclingPairLink` links into it.
- `cmd/mtsync/sync.go`: `newConfigName` is `.mt.json`.
- `api/tool-schema.json` 0.24.0: `.mt.json` in descriptions; `clients.mtsync.minVersion` 0.124.0.
  `docs/space-AGENTS.template.md`, README, `cmd/mtsync/README.md`, `docs/email.md` and other docs: new names.

**Database**: none. **Config**: none.

**Behaviour change**: on first start every space gets one commit renaming its settings files (the space's history
shows it; file IDs stay). mtsync clients see each `.metatrash.json` go and a `.mt.json` arrive (a move in the space);
an mtsync older than 0.124.0 keeps working (the space answers the old name), but update it. Slate Viewer older than
0.72.0 on the desktop finds no `.metatrash.json` in synced folders and shows default Properties: update it.

**Tested** (Linux, Go 1.25): `go test ./...`, all pass. `TestRenamedFolderConfigs` (old names renamed on opening, a
folder with both keeps `.mt.json`, IDs kept, once only, either name reaches the file and its lock).

## Checks after release

- `journalctl -u 'metatrash*' | grep 'renamed .* folder settings files to .mt.json'`: one line per space on the
  first start, none on the next.
- `journalctl -u 'metatrash*' | grep 'settings files not renamed'`: none.
- On the website, a folder's Properties show its settings as before (locks, actions, email address).
- Paste a picture into a note in Slate Viewer 0.90.0: it lands in `.mt.assets/` beside the note and shows.
- Convert a PDF: its original moves to `.mt.assets/`, the page links to it.
