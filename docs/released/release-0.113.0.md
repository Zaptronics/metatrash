# Core 0.113.0: a converter extension, figures beside paired pages, photos read for text

Prepared 2026-12-05 by Claude (thread "Switch Collumii conversions to the Runpod compactor"). Ships with
Company 0.96.100, which plugs in the Runpod compactor. Tier: Core for the hook; the Runpod client is Company.

- `extension/converter.go` (new): `Converter`, `ConvertDocument`, `Converted`, `ConvertedFigure`,
  `ErrConvertLater` and the figure limits; `Hooks.Converter`. `Converter.Spaces` (optional) limits it to some
  spaces; files in the others aren't converted at all.
- `internal/service/docling_converter.go` (new): checks the hook, runs it through the docling queue, stores and
  checks figures, rewrites figure links and writes the figures when a page is paired.
- `internal/service/docling.go`, `docling_pair.go`, `docling_fresh.go`, `virtual.go`, `agent_runner.go`,
  `admin.go`, `extensions.go`: the queue uses the hook when there is one; JPEG/PNG/TIFF as pictures (read, never
  paired); the admin page names the converter.
- `docs/docling.md`: "A converter extension instead".
- `LICENSE` (new, Elastic License 2.0) and the README's opening lines.

**Without a converter extension nothing changes**: `agents.docling` works as before, and pictures stay
unconverted unless its version line lists them.

**Database**: no change. **Config**: no change.

**Tested**: the full Core suite on Linux after rebasing onto 0.112.1 (all pass), and `gofmt -l .` is empty.
