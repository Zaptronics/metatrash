# Metatrash 0.146.1: drawings get their own font on sites with their own build

Prepared 2026-12-20 by Claude (thread "Build Excalidraw, calendar, tasks, Gantt and reporting"). Tier: **Core**. On
top of 0.146.0. Previous: [release-0.146.0.md](released/release-0.146.0.md).

## What changes

- A site that brings its own Slate Viewer build (`SetFrontend`, as Collumii does) now also serves Excalidraw's fonts
  under `/app/assets/excalidraw/` (`.woff2` only). Slate Viewer's build copies them there itself, so its manifest
  never named them: since Slate Viewer 0.101.0 they answered 404 and drawings fell back to a plain font. Sites that
  use the build embedded in Core were not affected.
- No configuration, no database change, no new route. Rollback to 0.146.0 is safe.

## Check

`curl -s -o /dev/null -w '%{http_code} %{content_type}\n' https://<site>/app/assets/excalidraw/fonts/Excalifont/Excalifont-Regular-349fac6ca4700ffec595a7150a0d1e1d.woff2`
prints `200 font/woff2`.
