package service

import (
	"context"
	"sort"
	"strings"

	"metatrash.com/metatrash/internal/filenames"
)

// Folder moves and empty folder deletes through move and delete (0.108.0).
// Folders stay when their last other file goes, so a folder is moved, renamed
// or removed as a whole: move with from naming a folder (no file of that
// name, files under it) moves every file under it, subfolders too, keeping
// their IDs and history, in one commit; delete with path naming a folder
// removes it when it holds nothing but its own AGENTS.md and .metatrash.json
// (a folder with files in it is deleted with DELETE .../folder, which agents
// don't have, or by a person in Slate Viewer or on the website).
//
// A folder move is refused: into itself, onto an existing file or folder, for
// a folder that is, holds or is inside a GitHub folder or lands in one, for a
// file locked against the writer at either end, and, for agents, when the
// move would change the locks its settings take from the folders around it,
// or take it out of a folder locked against deleting ("all").

// FolderChange names the folder a move or delete of a folder changed.
type FolderChange struct {
	Path  string `json:"path"`
	From  string `json:"from,omitempty"`
	Files int    `json:"files"`
}

// folderUnder reports whether files holds a folder at path: no file of that
// name and files under it.
func folderUnder(files map[string]record, path string) bool {
	if _, isFile := files[path]; isFile {
		return false
	}
	prefix := path + "/"
	for p := range files {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// deleteEmptyFolder deletes the folder at in.Path when it holds only its own
// folder files.
func (s *Service) deleteEmptyFolder(ctx context.Context, r *repository, space string, in Input, files map[string]record) (any, error) {
	prefix := in.Path + "/"
	var config record
	for p, f := range files {
		if !strings.HasPrefix(p, prefix) {
			continue
		}
		if !isFolderFile(p) || strings.Contains(p[len(prefix):], "/") {
			return nil, problem(409, "folder_not_empty", in.Path+"/ holds files: delete them first. A person can delete the whole folder at once in Slate Viewer or on the website.")
		}
		if isFolderConfig(p) {
			config = f
		}
	}
	value, err := s.deleteFolder(ctx, r, space, in)
	if err != nil {
		return nil, err
	}
	d := value.(FolderDeletion)
	return Mutation{Space: space, OldState: d.OldState, NewState: d.NewState, File: withBlob(config), Rebased: d.Rebased,
		Folder: &FolderChange{Path: prefix, Files: d.Deleted}}, nil
}

// moveFolder moves the folder at in.From to in.To.
func (s *Service) moveFolder(ctx context.Context, r *repository, space string, in Input, head string, files map[string]record) (any, error) {
	from, to := in.From+"/", in.To+"/"
	if strings.HasPrefix(to, from) {
		return nil, invalid("A folder can't move into itself.")
	}
	var paths []string
	for p := range files {
		if strings.HasPrefix(p, from) {
			paths = append(paths, p)
		}
	}
	if len(paths) > maxFolderDelete {
		return nil, invalid("That folder holds more than 5,000 files; move its subfolders first.")
	}
	sort.Strings(paths)
	if folderUnder(files, in.To) {
		return nil, problem(409, "destination_exists", "A folder "+to+" exists already.")
	}
	if _, exists := files[in.To]; exists {
		return nil, problem(409, "destination_exists", "Destination exists.")
	}
	for p := range files {
		if strings.HasPrefix(in.To, p+"/") {
			return nil, invalid("File/directory path collision.")
		}
	}
	rebased := false
	if head != in.IfInState {
		if in.Strict || !r.folderUnchangedSince(ctx, in.IfInState, files, from) || !r.folderUnchangedSince(ctx, in.IfInState, files, to) || !r.unchangedSince(ctx, in.IfInState, files, in.To) {
			message := "Space changed; re-read before retrying."
			if !in.Strict {
				message = "Something in the folder or at its new place changed since that state; list it again before retrying."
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
		for _, end := range []string{from, to} {
			if strings.HasPrefix(end, g) || strings.HasPrefix(g, end) {
				return nil, problem(403, "protected_file", "The folder "+strings.TrimSuffix(g, "/")+"/ mirrors a GitHub repository: move its files there, or here one by one and push.")
			}
		}
	}
	moved := make(map[string]record, len(files))
	for p, f := range files {
		if strings.HasPrefix(p, from) {
			dest := to + p[len(from):]
			if !validPath(dest) {
				return nil, invalid("Moving it there would make " + dest + " too long or too deep.")
			}
			if reason := filenames.NewName(dest); reason != "" {
				return nil, invalid("Invalid path " + dest + ": " + reason + ".")
			}
			f.Path = dest
			moved[dest] = f
			continue
		}
		moved[p] = f
	}
	person := writerOf(ctx)
	readOnly, err := r.readOnlyRules(ctx, files, nil)
	if err != nil {
		return nil, err
	}
	readOnlyAfter, err := r.readOnlyRules(ctx, moved, nil)
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		if level := fileLock(readOnly, p); blocks(level, person) {
			return nil, readOnlyFile(p, level)
		}
		dest := to + p[len(from):]
		if level := fileLock(readOnlyAfter, dest); blocks(level, person) {
			return nil, readOnlyFile(dest, level)
		}
	}
	if person != writerPerson {
		if err := r.checkFolderMoveLocks(ctx, files, moved, from, to, paths); err != nil {
			return nil, err
		}
	}
	changes := make([]commitChange, 0, len(paths)+2)
	var dests []string
	for _, p := range paths {
		dest := to + p[len(from):]
		f := moved[dest]
		f.Protected = protectedFolderFile(github, dest)
		f.Deletable = !f.Protected
		f.ReadOnly = fileLock(readOnlyAfter, dest)
		moved[dest] = f
		changes = append(changes, commitChange{f.ID, "move", dest})
		dests = append(dests, dest)
	}
	texts := map[string]string{}
	added, err := addFolderFiles(moved, texts, github, r.rootAgents, dests...)
	if err != nil {
		return nil, err
	}
	// Settings naming moved paths follow them (0.109.0, folder_refs.go).
	followed, err := r.moveSettingsPaths(ctx, moved, pathMoves{from: from, to: to, folder: true}, texts, github)
	if err != nil {
		return nil, err
	}
	added = append(added, followed...)
	var linkChange *LinkChange
	if in.UpdateLinks {
		// Markdown links it would break follow it too (0.116.0, links.go).
		was := make(map[string]string, len(paths))
		for _, p := range paths {
			was[to+p[len(from):]] = p
		}
		written, links, err := r.moveLinks(ctx, moved, pathMoves{from: from, to: to, folder: true}, was, texts, github)
		if err != nil {
			return nil, err
		}
		added, linkChange = append(added, written...), links
	}
	state, err := r.commitFiles(ctx, head, moved, texts, nil, append(changes, added...), "")
	if err != nil {
		return nil, err
	}
	file, ok := moved[configPath(moved, to)]
	if !ok {
		file = moved[dests[0]]
	}
	return Mutation{Space: space, OldState: head, NewState: state, File: withBlob(file), Rebased: rebased, Links: linkChange,
		Folder: &FolderChange{Path: to, From: from, Files: len(paths)}}, nil
}

// checkFolderMoveLocks refuses an agent's folder move that would change the
// locks (locked) any folder in it takes from its settings, inherited ones
// included, or take it out of a folder locked against deleting everything.
func (r *repository) checkFolderMoveLocks(ctx context.Context, files, moved map[string]record, from, to string, paths []string) error {
	folders := []string{from}
	for _, p := range paths {
		if isFolderConfig(p) && configFolder(p) != from {
			folders = append(folders, configFolder(p))
		}
	}
	for _, folder := range folders {
		before, err := r.effectiveSettings(ctx, files, folder, nil)
		if err != nil {
			return err
		}
		after, err := r.effectiveSettings(ctx, moved, to+folder[len(from):], nil)
		if err != nil {
			return err
		}
		if before["locked"] != after["locked"] {
			return problem(403, "locked_setting", "Moving "+from+" to "+to+" would change the locks "+folder+" takes from the folders around it; agents can't. A person can move it in Slate Viewer or on the website.")
		}
	}
	locks, err := r.deleteLocks(ctx, files)
	if err != nil {
		return err
	}
	if around := fileDeleteLock(locks, parentFolder(from)+"x"); around != nil && fileDeleteLock(locks, parentFolder(to)+"x") == nil {
		return deleteLocked(from, *around)
	}
	return nil
}
