# Core 0.115.0: pictures converted when asked

Prepared 2026-12-05 by Claude (thread "Switch Collumii conversions to the Runpod compactor"). Tier: Core.
With Slate Viewer 0.65.0.

- JPEG, PNG and TIFF uploads are no longer converted by themselves. Convert again (Convert to Markdown in the Viewer) converts one when the converter extension lists the format, and the Viewer pairs it like a PDF.
- Convert again refuses spaces a converter extension doesn't take (`Converter.Spaces`).

**Database**: no change. **Config**: no change.

**Tested** (Linux): the full suite; `TestDocling*` and `TestConverter*` with `-race`; `gofmt -l` clean on CR-stripped files.
