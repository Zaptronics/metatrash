# Core 0.124.0: folder settings read as .mt.json too (rename, release 1 of 2)

Prepared 2026-12-07 by Claude (thread "Rename to hidden .mt system files"). Tier: Core (every instance keeps
settings files and pictures in its spaces; hiding them is for everyone). Built on Core 0.122.0 (branch `mtnames` in
`C:\Claude\zt\wt\metatrash-mtnames`). After Core 0.123.0 (live editing), in Company 0.96.112, with Slate Viewer 0.76.0. Plan: Dave, 2026-11-16 (`.metatrash.json` becomes
`.mt.json`, `assets/` becomes `.mt.assets/`, two releases, existing `assets/` folders stay).

Why two releases: release 2 (a later Core release) renames every folder's settings file at startup. A server that knew
only `.metatrash.json` would then see folders without settings and fall back to defaults, losing locks, actions and
email addresses. This release reads both names, so rolling back from release 2 to it is safe. **Release 0.124.0
everywhere first, and let it run before release 2.**

- `internal/service/folder_config.go`: `folderConfigNewName` (`.mt.json`), `folderConfigLegacyName`
  (`.metatrash.json`); `folderConfigName` stays the name new folders get (`.metatrash.json` in this release).
  `isFolderConfig` and `configFolder` take either name; `configPath(files, folder)` finds the folder's file
  (`.mt.json` first); `configAlias(files, path)` sends a path under either name to that file.
- Lookups by name now use `configPath`: `agent_http.go`, `agent_runner.go`, `browser.go`, `github_pull.go`,
  `publish.go`, `rerun.go`, `folder_files.go`, `folder_move.go`, `public_access.go`; root checks use
  `configFolder(p) == ""`. `types.go` `hasDotName` allows either final name.
- `service.go` (read, `mutate`), `edit.go` (edit, append), `extension_tools.go` (module reads): `configAlias` right
  after the snapshot.
- `docling.go`: `assetsFolderName` (`assets`, where new files go in this release), `isAssetsFolderName`
  (`assets` or `.mt.assets`), `inAssetsFolder` at any depth; `docling_pair.go`, `docling_converter.go`,
  `email_file.go`, `forms_photo.go` use `assetsFolderName`.
- `folder_config_rename.go` (new): `renameFolderConfigs`, not called in this release.
- `cmd/mtsync/sync.go`: `configName` (either name) for folder files; a new local folder still gets
  `.metatrash.json`.

**Database**: none. **Config**: none. **Behaviour change**: none for existing spaces (they hold only
`.metatrash.json`). A space that already has `.mt.json` files (after release 2, rolled back) works as before.

**Tested** (Linux, Go 1.25): `go test ./...`, all pass. New: `TestFolderConfigNames` (names, alias, dot names,
assets folders), `TestRenamedFolderConfigs` (rename, read and write under the old name reach `.mt.json`, its lock
holds, both names protected, a new folder still gets `.metatrash.json`).

## Checks after release

- Open a folder's Properties on the website and in Slate Viewer, change a setting, save: the folder still has one
  `.metatrash.json`.
- `mtsync` in a synced folder: no new files, no deletes.
