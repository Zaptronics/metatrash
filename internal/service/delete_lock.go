package service

import (
	"context"
	"fmt"
	"strings"
)

// Delete locks (0.108.0). A folder's .metatrash.json may hold deleteLock, to
// stop accidental deletes, for people and agents alike:
//
//   - "folder": the folder itself can't be deleted (a folder delete of it or
//     of a folder holding it is refused); its files and subfolders can.
//   - "all": nothing in it can be deleted either: no file, at any depth, and
//     no subfolder.
//
// It is a switch, not a permission: a person turns it off again in the
// folder's properties (Slate Viewer) or by editing the file. Agents can
// neither set nor lift it (checkLocks), so an agent never removes the
// protection a person set. It is never inherited through inherit: like
// readOnly it covers what lies under its own folder. Moves and writes are not
// deletes and stay allowed; GitHub pulls follow the repository.
const (
	deleteLockFolder = "folder"
	deleteLockAll    = "all"
)

// deleteLocks returns each folder's deleteLock ("" for the root).
func (r *repository) deleteLocks(ctx context.Context, files map[string]record) (map[string]string, error) {
	var hashes []string
	for p, f := range files {
		if isFolderConfig(p) {
			hashes = append(hashes, f.Blob)
		}
	}
	configs, err := r.cachedConfigs(ctx, hashes)
	if err != nil {
		return nil, err
	}
	locks := map[string]string{}
	for p, f := range files {
		if !isFolderConfig(p) {
			continue
		}
		if l := configs[f.Blob].config.DeleteLock; l != "" {
			locks[configFolder(p)] = l
		}
	}
	return locks, nil
}

// fileDeleteLock returns the folder whose "all" lock stops deleting the file
// p, or nil.
func fileDeleteLock(locks map[string]string, p string) *string {
	for _, folder := range folderChain(p) {
		if locks[folder] == deleteLockAll {
			return &folder
		}
	}
	return nil
}

// folderDeleteLock returns the folder whose lock stops deleting the folder
// prefix (ending in /) with everything in it: the folder or one it holds
// locked at all, or a folder around it locked "all". nil when none does.
func folderDeleteLock(locks map[string]string, prefix string) *string {
	for _, folder := range folderChain(prefix) {
		if locks[folder] == deleteLockAll || folder == prefix && locks[folder] != "" {
			return &folder
		}
	}
	var inner *string
	for folder := range locks {
		if strings.HasPrefix(folder, prefix) && (inner == nil || folder < *inner) {
			f := folder
			inner = &f
		}
	}
	return inner
}

// checkDeleteLock refuses deleting the file p when a folder around it is
// locked "all".
func (r *repository) checkDeleteLock(ctx context.Context, files map[string]record, p string) error {
	locks, err := r.deleteLocks(ctx, files)
	if err != nil {
		return err
	}
	if folder := fileDeleteLock(locks, p); folder != nil {
		return deleteLocked(p, *folder)
	}
	return nil
}

// deleteLocked is the refusal of a delete a deleteLock stops: what (a file,
// or a folder ending in /) is or lies in folder, locked in its settings.
func deleteLocked(what, folder string) *Error {
	where := "the top folder of the space"
	if folder != "" {
		where = folder
	}
	return problem(403, "delete_locked", fmt.Sprintf("%s can't be deleted: %s is locked against deleting (deleteLock in its %s). A person can turn the lock off in the folder's properties in Slate Viewer, then delete it.", what, where, folderConfigName))
}
