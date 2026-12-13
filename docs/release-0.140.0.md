# Core 0.140.0: no tags from links to headings

Prepared 2026-12-13 by Claude (thread "Fix findings from the 0.96.126 test run"), from Dave's report of fake tags in
the Tags panel. Tier: Core (how one person finds things in their own notes). On top of 0.139.1; in Company 0.96.129
with Slate Viewer 0.97.1 (which carries the same fix for the desktop app). Previous guide:
[docs/released/release-0.139.1.md](released/release-0.139.1.md).

## What changes

- **Links to headings are not tags** (`internal/service/note_facts.go` `tagAt`): a link to a heading,
  `[4. AI apps](#4-ai-apps-and-agents)`, or a reference definition, `[r]: #anchor`, no longer adds a tag such as
  `4-ai-apps-and-agents` to the Tags panel, `tag:` searches or the finder. A `#tag` after a space or an opening
  bracket that is not a link target, `(#home)`, still counts.

No database step, no settings. Tags are worked out when a note is read, so the fake tags go away on their own.

**Tested**: `go test ./internal/service -run TestFindAndTags` (a note with `[tools](#garden-tools)` and
`[r]: #shopping-list` must not add tags; it fails on 0.139.1).

Released by Company's `scripts/release-laptop.ps1 -Version 0.96.129`, which tags v0.140.0 and waits for CI.
