# Core 0.108.0: folders stay until deleted, and the delete lock

Prepared 2026-11-29 by Claude (thread "Fix the small bugs batch", Dave
testing 0.96.83: deleting the last file in a folder deleted the folder),
for release with Slate Viewer 0.54.0 in Company 0.96.84. Tier: Core (one
self-hoster needs folders that behave, and a way to stop accidents).

The new rule: deleting or moving away the last file in a folder no longer
deletes the folder. Its AGENTS.md and .metatrash.json stay, and so does the
folder, until someone deletes the folder itself. Before, a folder went with
its last other file, parent folders it left empty too, so instructions and
settings vanished without anyone asking.

What changed:

- File deletes, moves, extension changes and folder deletes no longer remove
  emptied folders (`removeEmptyFolderFiles` is gone). A folder delete leaves
  its parent.
- `move` with `from` naming a folder moves the whole folder, subfolders too,
  in one commit, keeping IDs and history (REST, site, MCP, folder actions).
  Slate Viewer's Rename and drag on the website used to fail on folders.
  Refused: into itself, onto an existing file or folder, GitHub folders at
  either end, files locked against the writer, and for agents a move that
  changes the locks the folder takes from around it or leaves a folder
  locked "all".
- `delete` with `path` naming a folder that holds only its AGENTS.md and
  .metatrash.json deletes it (so agents can tidy an empty folder); a folder
  with files answers `folder_not_empty`.
- `deleteLock` in a folder's .metatrash.json: `"folder"` stops deleting the
  folder itself (and any folder holding it); `"all"` stops deleting anything
  in it too, files at any depth and subfolders. It applies to people and
  agents; only people set or lift it (for agents it is always locked). Not
  inherited. Refusals answer `delete_locked` (403). Moves and writes stay
  allowed.
- mtsync: a folder deleted or renamed on the computer is deleted in the
  space as one folder delete (`DELETE .../folder`), so it doesn't come back
  with its AGENTS.md and .metatrash.json. On a refusal (a server before
  0.107.0, a lock) it deletes file by file as before; a file a delete lock
  keeps comes back.
- The tool schema's write, move and delete descriptions; `move` and
  `delete` results may hold `folder` ({path, from?, files}).
- New spaces' AGENTS.md template says folders stay until deleted. Existing
  spaces keep the old sentence in their root AGENTS.md until someone edits
  it.

Upgrade: nothing to apply. Existing empty folders don't exist (they went
with their last file before), so nothing changes on disk.

Rollback: to 0.107.0. Folders emptied while on 0.108.0 stay (0.107.0 only
removed them at the moment the last file went). A .metatrash.json holding
deleteLock no longer validates on 0.107.0 ("unknown key"): it counts as no
settings until deleteLock is removed. Remove deleteLock first if a rollback
is likely.

Tests: `TestFolderMoveAndDeleteLock` (new), `TestFolderFiles`,
`TestDeleteFolder`, `TestFolderConfigRules` updated; mtsync
`TestSyncDeletesGoneFolders` (new), `TestSyncBothWays` updated. All of Core
passes without a database (cloud copy, 2026-11-29).
