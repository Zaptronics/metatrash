# Export notes as Word, PDF and HTML

Since Core 0.143.0 a note can be downloaded as a Word document (`.docx`), a PDF or a single web page (`.html`, pictures inside it). Slate Viewer 0.99.0 offers it under **File > Export As** and the export button in the top bar; the desktop app does the same with Pandoc on your own computer.

## Turn it on

The server uses two programs: [Pandoc](https://pandoc.org) (GPL-2.0-or-later) for every format and [Typst](https://typst.app) (Apache-2.0) for PDF. Both run as separate programs; nothing of them is built into Metatrash.

```bash
sudo bash deploy/pandoc/install.sh
sudo install -d -m 0700 -o metatrash -g metatrash /var/lib/metatrash/export-tmp
```

Then add to `global` in the spaces configuration and restart:

```json
"export": {
  "enabled": true,
  "pandoc": "/usr/local/bin/pandoc",
  "typst": "/usr/local/bin/typst",
  "tempDir": "/var/lib/metatrash/export-tmp"
}
```

| Key | Default | What it does |
| --- | --- | --- |
| `enabled` | false | Turns the route on. |
| `pandoc` | | Absolute path of pandoc 3.1 or later. Checked at start. |
| `typst` | | Absolute path of typst 0.12 or later. Without it, PDF is refused and Word and HTML still work. |
| `maxRunning` | 1 | Exports at once (1 to 8). Others wait. |
| `timeoutSeconds` | 60 | One export is stopped after this (5 to 300). |
| `memoryMB` | 512 | Pandoc's heap (64 to 4096). |
| `tempDir` | system | Where each export's own folder is made and removed. Use a folder on disk where `/tmp` is in memory. |

`sudo bash deploy/pandoc/install.sh --check` says what is installed. An older Metatrash refuses a configuration with `export` in it, so take the key out before going back to one.

## The route

`POST /api/v1/spaces/{space}/export-note` with `{"path": "Notes/Plan.md", "format": "docx"}` (`pdf`, `html`). The answer is the file as an attachment named after the note. `markdown` may carry the text to export (Slate Viewer sends the note as shown, with Obsidian syntax such as callouts, embeds and `%%comments%%` already turned into plain Markdown); without it the note as saved is used. Needs the Read files ability.

| Answer | When |
| --- | --- |
| 404 `export_unavailable` | Export is off, or PDF without Typst. |
| 400 | Not a Markdown note (records and virtual notes too), or a bad path or format. |
| 404 `not_found` | No such note. |
| 413 | More than 2 MB of Markdown. |
| 429 | More than 30 exports a client or 120 a space in 10 minutes. |
| 422 `export_failed` | Pandoc or Typst stopped (too big, too slow, or a broken document). |

## What can't happen

A note is written by whoever can edit the space, so the export treats it as hostile:

- Pandoc first only reads the Markdown into a document tree, with raw HTML, raw TeX and raw blocks off and in its sandbox.
- Metatrash walks that tree, drops anything raw that is left, and replaces every picture with a copy of a picture file of the same space, read from Git or the space's bucket. A picture that names anything else (a web address, a path outside the space, a non-picture file) becomes its words.
- Only then does Pandoc write the file, in a fresh folder holding just those pictures. HTML pictures are put inside the page, so it opens anywhere. Typst draws the PDF with that folder as its root, so it can read nothing else.
- The folder is removed afterwards, the download carries `Content-Security-Policy: sandbox`, and each run is stopped after `timeoutSeconds`.
