# Core 0.110.0: download files and folders

Prepared 2026-11-30 by Claude (thread "You Code, I test.", Dave testing
Company 0.96.89). Ships in Company 0.96.90 with Slate Viewer 0.59.0, whose
Files menu has the Download items. Tier: Core: anyone running their own
instance downloads files.

**What changed** (details in CHANGELOG.md):

- `path?download`: any file of an owned space as an attachment; a virtual
  file as its content.
- `folder/?export`: that folder as a zip (its files at their paths inside it,
  no manifest).
- Who may: anyone who may read the space (members; anyone for a space
  readable on the web). The whole-space `/?export` stays members only, and
  the docs space answers neither.

**Database**: no change. **Config**: no new setting.

**Tested**: `go build ./...` and `go vet ./internal/service/` only. Written,
not run (yours, or Core's GitHub Actions with MariaDB):
`TestDownloadFileAndFolderAgainstDatabase`; `TestDownloadSpaceAgainstDatabase`
and the virtual-file export tests cover the unchanged whole-space export.

**Release**: by Company 0.96.90's laptop helper (it commits these files, tags
**v0.110.0** and pushes); see `metatrash.com/docs/release-0.96.90.md`.

**Rollback**: Core 0.109.0 (Company 0.96.89) answers `?download` and
`folder/?export` with 404; nothing is stored.
