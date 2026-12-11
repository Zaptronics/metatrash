package service

import (
	"context"
	"log"
	"path"
	"sort"
)

// renameFolderConfigs renames every folder's .metatrash.json to .mt.json in
// one commit (a move, so each file keeps its ID and history follows). Where a
// folder already has a .mt.json (written while a server that knows only the
// new name ran), that one wins and the old file goes; history keeps it. It
// returns how many files changed. provision calls it each time a space opens
// (0.133.0); after the first time there is nothing left to rename.
//
// Core 0.124.0 reads both names, so a space renamed here still works after a
// rollback to it.
func (r *repository) renameFolderConfigs(ctx context.Context) (int, error) {
	head, files, err := r.snapshot(ctx, "")
	if err != nil {
		return 0, err
	}
	var old []string
	for p := range files {
		if path.Base(p) == folderConfigLegacyName {
			old = append(old, p)
		}
	}
	if len(old) == 0 {
		return 0, nil
	}
	sort.Strings(old)
	changes := make([]commitChange, 0, len(old))
	for _, p := range old {
		f := files[p]
		dest := configFolder(p) + folderConfigNewName
		delete(files, p)
		if _, both := files[dest]; both {
			changes = append(changes, commitChange{f.ID, "delete", p})
			continue
		}
		f.Path = dest
		files[dest] = f
		changes = append(changes, commitChange{f.ID, "move", dest})
	}
	if _, err := r.commitFiles(ctx, head, files, nil, nil, changes, "rename every folder's "+folderConfigLegacyName+" to "+folderConfigNewName); err != nil {
		return 0, err
	}
	log.Printf("space %s: renamed %d folder settings files to %s", r.path, len(changes), folderConfigNewName)
	return len(changes), nil
}
