# Metatrash 0.145.1: a link property is one value

Prepared 2026-12-18 by Claude (thread "Build Excalidraw, calendar, tasks, Gantt and reporting"). On top of 0.145.0.
Ships in Collumii 0.96.135. Previous: [release-0.145.0.md](released/release-0.145.0.md).

## What changes

- `query` rows: a link property written the way Obsidian writes it (`client: "[[Acme]]"`) is one value, `[[Acme]]`.
  It was a list holding `[Acme]`, so bases showed "[Acme]" and a formula such as `client.asFile()` found nothing.
  Lists of links (`["[[a]]", "[[b]]"]`) stay lists.
- No configuration, no database change, no new route.

## Server step

None beyond installing the binary.

## Check

A base over notes with `client: "[[Acme]]"` shows Acme (a link in Slate 0.42.1) and `client.asFile().properties.x`
fills.
