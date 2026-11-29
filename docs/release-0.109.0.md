# Core 0.109.0: converting again, safer sweeps, settings that follow moves

Prepared 2026-11-30 by Claude (thread "Build small bugs items 9 to 17", Dave's
small bugs batch). Ships in Company 0.96.88 with Slate Viewer 0.57.0 and
Slate 0.28.0. It folds in 0.108.1 (a missing page opens somewhere you can
carry on), which was never tagged on its own.

**What changed** (details in CHANGELOG.md):

- `metatrash virtual-files check`: a read-only list of current virtual files
  whose content is missing from the bucket (item 9).
- The daily sweep deletes only from a bucket whose `files/owner.json` names
  this server's origin; `virtual-files claim`, `owner` and `sweep -dry-run`
  (item 10).
- `POST`/`GET .../convert?path=`: convert a file again with Docling, and how
  it goes; activity's failed conversions carry `reason` (items 12 and 13).
- Moves update the paths in folder settings (`templates`, `defaultTemplate`,
  `home`, `children`, `readOnly`) in the same commit (item 17).
- From 0.108.1: a browser opening a page that has gone is redirected to the
  space's home page or the public space instead of a bare JSON 404.

**Database**: no change. **Config**: no new setting.

**The one step a server needs**: until the bucket has its owner marker the
sweep deletes nothing (it logs why once a day). On the server that owns the
bucket, run once:

```bash
sudo mt virtual-files claim
sudo mt virtual-files owner
```

Don't claim on a test clone: it shares the live bucket (with a key that
can't delete), and its own origin keeps its sweep refusing.

**Tested**: `go vet ./...` and the full Core suite on Linux (`go test ./...
-count=1`), without MariaDB (DB tests skip there; Core's GitHub Actions run
them with MariaDB). New: `TestVirtualBucketOwnerAndCheck`,
`TestDoclingConvertAgain`, `TestMoveUpdatesSettingsPaths`,
`TestMoveKeepsLockedSettingsPaths`, `TestRelativePath`.
