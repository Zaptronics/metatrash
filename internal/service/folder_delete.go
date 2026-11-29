package service

import (
	"context"
	"sort"
	"strings"
)

// Deleting a folder (0.107.0, small bugs batch item 7). A folder is the files
// under its path, with its own AGENTS.md and .metatrash.json, which a file
// delete never removes: since 0.108.0 a folder stays when its last other file
// goes, so this is the only way a folder goes (and with it a file delete or
// move of the folder's path, for a folder holding only those two files, see
// folder_move.go).
//
// DELETE .../folder?path=<folder> {"ifInState", "strict"?} removes every file
// under the folder, subfolders too, in one commit. Parent folders stay, empty
// or not. Refused: the space root (no path), a folder that is, holds or is
// inside a GitHub folder (its files belong to the repository: delete them
// there), any folder holding a file locked against the writer, and a folder a
// deleteLock covers (delete_lock.go); the folder then stays as it was. With an
// older ifInState it goes ahead only when nothing under the folder changed
// since, no file added either.

// FolderDeletion is the answer to a folder delete.
type FolderDeletion struct {
	Space    string `json:"space"`
	OldState string `json:"oldState"`
	NewState string `json:"newState"`
	Folder   string `json:"folder"`
	// Deleted is how many files went, the folder's own files included.
	Deleted int  `json:"deleted"`
	Rebased bool `json:"rebased,omitempty"`
}

// maxFolderDelete bounds one folder delete; a bigger folder is deleted a part at a time.
const maxFolderDelete = 5000

func (s *Service) deleteFolder(ctx context.Context, r *repository, space string, in Input) (any, error) {
	head, files, err := r.snapshot(ctx, "")
	if err != nil {
		return nil, err
	}
	prefix := in.Path + "/"
	paths := []string{}
	for p := range files {
		if strings.HasPrefix(p, prefix) {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return nil, problem(404, "not_found", "There is no folder "+in.Path+"/ in this space.")
	}
	if len(paths) > maxFolderDelete {
		return nil, invalid("That folder holds more than 5,000 files; delete its subfolders first.")
	}
	sort.Strings(paths)
	rebased := false
	if head != in.IfInState {
		if in.Strict || !r.folderUnchangedSince(ctx, in.IfInState, files, prefix) {
			message := "Space changed; re-read before retrying."
			if !in.Strict {
				message = "Something in the folder changed since that state; list it again before retrying."
			}
			return nil, &Error{Status: 409, Code: "state_mismatch", Message: message, CurrentState: head}
		}
		rebased = true
	}
	github, err := r.githubFolders(ctx, files, nil)
	if err != nil {
		return nil, err
	}
	for g := range github {
		if strings.HasPrefix(prefix, g) || strings.HasPrefix(g, prefix) {
			return nil, problem(403, "protected_file", "The folder "+strings.TrimSuffix(g, "/")+"/ mirrors a GitHub repository: delete its files there, or delete files here one by one and push.")
		}
	}
	person := writerOf(ctx)
	readOnly, err := r.readOnlyRules(ctx, files, nil)
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		if level := fileLock(readOnly, p); blocks(level, person) {
			return nil, readOnlyFile(p, level)
		}
	}
	locks, err := r.deleteLocks(ctx, files)
	if err != nil {
		return nil, err
	}
	if folder := folderDeleteLock(locks, prefix); folder != nil {
		return nil, deleteLocked(prefix, *folder)
	}
	changes := make([]commitChange, 0, len(paths))
	for _, p := range paths {
		changes = append(changes, commitChange{files[p].ID, "delete", p})
		delete(files, p)
	}
	state, err := r.commitFiles(ctx, head, files, nil, nil, changes, "")
	if err != nil {
		return nil, err
	}
	return FolderDeletion{Space: space, OldState: head, NewState: state, Folder: prefix, Deleted: len(changes), Rebased: rebased}, nil
}

// folderUnchangedSince reports whether the files under prefix are the same
// (the same paths, IDs and text) at state as in files, the head.
func (r *repository) folderUnchangedSince(ctx context.Context, state string, files map[string]record, prefix string) bool {
	_, old, err := r.snapshot(ctx, state)
	if err != nil {
		return false
	}
	for p, was := range old {
		if !strings.HasPrefix(p, prefix) {
			continue
		}
		if now, ok := files[p]; !ok || now.ID != was.ID || now.Blob != was.Blob {
			return false
		}
	}
	for p := range files {
		if _, ok := old[p]; strings.HasPrefix(p, prefix) && !ok {
			return false
		}
	}
	return true
}
