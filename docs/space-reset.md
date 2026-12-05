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
- Not copied: record pointers an extension keeps for the source's owner, and the source's history.

The space gets a new history of one commit ("Reset from owner/slug at <state>"), so nothing visitors wrote stays
in History and the space's Git storage doesn't grow night after night. The daily virtual files sweep removes
content only visitors' copies named a day later. Anyone in the middle of an edit at reset time gets a conflict
and reads the space again.
