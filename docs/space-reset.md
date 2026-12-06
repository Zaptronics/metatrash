# Space resets

A spaces.json space, such as the public space, can be put back every night (or on any schedule) to a copy of
one of your own spaces. Use it for a demo anyone may play in: whatever visitors change, delete or add is gone
at the next reset. Core 0.118.0.

## Turning it on

Add `reset` to the space in spaces.json, then restart the service:

```json
"public": {
  "visibility": "public",
  "reset": {"from": "dave-zap/grandiose-bridges", "every": "day 03:00", "timezone": "Pacific/Auckland"}
}
```

- `from`: the owned space to copy, as owner/slug.
- `every`: when, in the same words as folder actions' schedules: `day 03:00`, `weekday 03:00`, `monday 03:00`,
  `month 1 03:00`, `hour` or `hour :30`.
- `timezone`: an IANA time zone for `every`; UTC when left out.
- `history` (0.120.0): `true` copies the source's history too, so visitors can open a file's History and compare
  versions. Left out, the space gets one commit.

A binary older than 0.118.0 refuses to start with an unknown key, so add `reset` only after the new binary is
installed. The log says when the next reset is: `journalctl -u 'metatrash*' | grep 'space reset'`.

To reset now instead of at the next time: `metatrash spaces reset public` (the running service does it within a
minute). A reset missed while the service was down runs when it starts.

## What a reset copies

- Every file and folder, as the source is at that moment, with the same file IDs.
- Folder settings (`.metatrash.json`) without `actions` and `services`: a spaces.json space has no owner to run
  folder actions for, and refuses settings that hold them. Locks, readOnly, forms, dashboards and the rest stay.
- Virtual files (pictures, PDFs, Word files): their content is copied in the bucket from the source's place to
  `files/c-<name>/`, once; later resets copy only what is new. Visitors still can't upload virtual files to a
  spaces.json space. PDFs read with the text stored at upload (Docling conversions are kept for owned spaces).
- Every database of the space (main and any others), as a consistent copy, with its table locks.
- Not copied: record pointers an extension keeps for the source's owner, and, unless `history` is on, the
  source's history.

The space gets a new history of one commit ("Reset from owner/slug at <state>"), so nothing visitors wrote stays
in History and the space's Git storage doesn't grow night after night. With `history` on, that commit goes on
top of the source's own commits instead (and nothing visitors wrote stays either). Virtual files' earlier versions
in that history show only their pointer: the content copied is the current one's.

## Wiping history

Before turning on `history`, the source's own history may hold work visitors shouldn't see. On the server
(0.120.0), for any space (owner/slug, or a spaces.json name such as public):

    mt spaces wipe-history dave-zap/grandiose-bridges
    mt spaces wipe-history dave-zap/grandiose-bridges -before '2026-12-06 09:00' -timezone Pacific/Auckland
    mt spaces wipe-history dave-zap/grandiose-bridges -files 'Board,*.pdf'

- No options: one commit holding the files as they are now.
- `-before TIME` (`2026-12-06`, `2026-12-06 09:00`, or RFC 3339; in `-timezone`, UTC by default): commits before
  then become one commit, the space as it was at that time; later commits stay with their authors, times and
  messages.
- `-files PATTERN` (comma-separated: a folder such as `Board`, a glob on the path such as `Board/*.md`, or a glob
  on the name in any folder such as `*.pdf`): only those files lose their history (before `-before`, or all of
  it). In earlier commits they hold the version they had at the cut; commits left with nothing else go.
  Files deleted before the cut leave history entirely.

The running service does it within a minute; the log says `wipe history: ...`. Files, file IDs and text stay as
they are now. History is followed along first parents (a merge becomes a plain commit). The old repository goes
to `<data>/history-backups/<space ID or c-name>-<time>.git`; to undo, stop the service and move it back over the
space's repository. Delete the backup once you're sure: the daily virtual files sweep removes content only earlier
versions named, so pictures in a backup restored later may be missing. Clients that remembered a state of the
space (MT Sync, an open editor) read it again.
