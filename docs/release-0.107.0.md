# Core 0.107.0: deleting a folder

Prepared 2026-11-29 by Claude (thread "Fix the small bugs batch", bug 7,
found by Dave testing Company 0.96.82 on testserver), released with Slate
Viewer 0.53.0; Slate stays 0.26.2. Tier: Core.

There was no way to delete a folder: the website sent a file delete with the
folder's name (404), and a folder's AGENTS.md and .metatrash.json go only
with its last other file, so a folder holding nothing else could not be
removed at all. `DELETE .../folder?path=<folder>` removes everything under
it in one commit (and any parent it leaves empty). It refuses the space
root, GitHub folders (their files belong to the repository), folders with a
file locked against the writer, and folders of more than 5,000 files. With
`strict: false` an older ifInState works unless something in the folder
changed.

Who may: anyone who may delete files there, as with deleting its files one
by one (which already removed the folder with its last file).

Upgrade: nothing to apply. Rollback: to 0.106.0 (the route goes away; Slate
Viewer 0.53.0 then says the server can't delete folders yet).

Tests: `TestDeleteFolder`; all of Core passes without a database (cloud
copy, 2026-11-29).
