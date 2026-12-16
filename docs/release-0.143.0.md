# Core 0.143.0: export notes as Word, PDF and HTML

Prepared 2026-12-16 by Claude (thread "Continue small fixes and Obsidian release I"). Tier: Core. On top of
0.142.0; in Company 0.96.131 with Slate Viewer 0.99.0 and Slate 0.40.0. Previous guide:
[docs/released/release-0.142.0.md](released/release-0.142.0.md).

## What changes

- `POST .../export-note` exports a note as Word, PDF or HTML with Pandoc (and Typst for PDF), off unless
  `global.export` is set ([export.md](export.md)).
- Website boot scripts (`web/app-start.js`, `web/theme.js`) start the `custom` theme on its base colours.

## Server step

```bash
sudo bash deploy/pandoc/install.sh
sudo install -d -m 0700 -o metatrash -g metatrash /var/lib/metatrash/export-tmp
```

Add `global.export` (the block install.sh prints) to the spaces configuration and restart. Without it nothing
changes and the website says export isn't turned on. An older binary refuses the key: remove it before a
rollback. Company's release guide carries the exact block for its servers.

## Tested

`go test ./...` passes (Linux, pandoc 3.14 and typst 0.15.1 on PATH for `TestExportNoteWithPandoc`, which makes
Word, HTML and PDF from a note with a picture, a raw HTML block, raw TeX and pictures pointing at `/etc/passwd`
and a web address, and checks none of them get through).

Released by Company's `scripts/release-laptop.ps1 -Version 0.96.131`, which tags v0.143.0 and waits for CI.
