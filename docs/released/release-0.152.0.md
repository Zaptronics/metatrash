# Metatrash 0.152.0: text PDFs read on the server, failed agent runs under your account

Prepared 2026-12-22 by Claude (thread "Let people change data without editing the page") from Dave's checks of
Collumii 0.96.145. Tier: **Core**: anyone running their own server with a converter or agents needs both. On top of
0.151.0.

## What changes

- **PDFs with a text layer are read on this server.** With a converter extension (the Runpod compactor), every PDF
  went to it, a plain text PDF too: waiting for a worker to start, paying for it, and "the converter was busy" when
  the endpoint had no workers. Now a PDF with text on every page (at least 20 letters or digits a page) and no
  pictures (`pdfimages -list` finds none) is read with `pdftotext` straight away, the same Markdown the site already
  uses for PDF text (pages marked `<!-- page N -->`). Scanned pages, PDFs with pictures, and **Convert again** still
  go to the converter: someone asking again wants its reading (headings, tables, figures). The journal says
  `docling: space ..., file ...: read on this server from its text layer (N pages, Xs)`.
  Needs poppler-utils (`pdftotext`, `pdfimages`). Without them every PDF goes to the converter, as before, and the
  start logs `docling: every PDF goes to the converter extension (install poppler-utils ...)`.
  The page's front matter still names the converter (`converter:`); the stored Markdown key is unchanged.
- **Failed agent runs under your account.** `GET /api/v1/site/todo` gives each space `failedRuns`: folder action
  runs that failed and haven't worked since (a later good run of the same action in the same folder puts them
  right), in the last 7 days, for people who can change the space. They count in `total`, the red number on the
  account icon. Before, a failed run (an agent out of credit, say) showed only on the activity line in Files, for 15
  minutes. Slate Viewer 0.110.0 lists them in the account menu.

## Server notes

- Install poppler-utils if it isn't there (`dnf install -y poppler-utils` on Amazon Linux). No configuration or
  database change. Rollback to 0.151.0 is safe.

## Tests

`TestTextPages`, `TestTextLayerPDF` (a text PDF read here, a PDF with a page without text and Convert again sent to
the converter; skipped without poppler-utils), `TestFailingRuns`; the whole `internal/service` suite against
MariaDB.

## Checks on a server

- `command -v pdftotext pdfimages`.
- Upload a text-only PDF to a space: converted within seconds; journal line above. Upload a scan: it goes to the
  converter.
- An action whose agent fails: the account icon's red number and "N failed agent runs" in the account menu.
