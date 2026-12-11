package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Deleted files, Restore, the usage split and an owner's wipe (0.134.0).
func TestSpaceHistoryOnTheWebsite(t *testing.T) {
	w := newRunnerWorld(t)
	ctx := context.Background()
	s, r := w.s, w.repo
	s.resets.dir = filepath.Join(t.TempDir(), "resets")

	w.write("notes/keep.md", "keep\n")
	w.write("notes/gone.md", "first\n")
	w.write("notes/gone.md", "last words\n")
	w.write("top.md", "top\n")
	w.do(ctx, "delete", Input{Path: "notes/gone.md"}, "")
	w.do(ctx, "delete", Input{Path: "top.md"}, "")

	list, err := s.deletedFiles(ctx, r, r.id, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Files) != 2 || list.Files[0].Path != "top.md" || list.Files[1].Path != "notes/gone.md" || list.Files[1].Bytes != int64(len("last words\n")) {
		t.Fatalf("deleted: %+v", list.Files)
	}
	inNotes, err := s.deletedFiles(ctx, r, r.id, "notes/")
	if err != nil || len(inNotes.Files) != 1 {
		t.Fatalf("deleted in notes/: %+v %v", inNotes, err)
	}
	if _, err := s.deletedFiles(ctx, r, r.id, "notes"); err == nil {
		t.Fatal("folder without / accepted")
	}

	gone := list.Files[1]
	// A revision that didn't delete it is refused.
	if _, err := s.restoreFile(ctx, r, r.id, restoreRequest{Path: gone.Path, Revision: list.Files[0].Revision, IfInState: list.State}); err == nil {
		t.Fatal("restored from the wrong revision")
	}
	if _, err := s.restoreFile(ctx, r, r.id, restoreRequest{Path: ".metatrash/files.json", Revision: gone.Revision, IfInState: list.State}); err == nil {
		t.Fatal("restored a service file")
	}
	res, err := s.restoreFile(ctx, r, r.id, restoreRequest{Path: gone.Path, Revision: gone.Revision, IfInState: list.State})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.read("notes/gone.md"); got != "last words\n" || res.NewState == "" {
		t.Fatalf("restored text %q (%+v)", got, res)
	}
	// Back, so no longer listed; restoring again finds it there.
	if list, _ = s.deletedFiles(ctx, r, r.id, ""); len(list.Files) != 1 || list.Files[0].Path != "top.md" {
		t.Fatalf("deleted after restore: %+v", list.Files)
	}
	if _, err := s.restoreFile(ctx, r, r.id, restoreRequest{Path: gone.Path, Revision: gone.Revision, IfInState: list.State}); err == nil || !strings.Contains(err.Error(), "xists") {
		t.Fatalf("restore over an existing file: %v", err)
	}

	usage, err := s.usageSplit(ctx, r, r.id)
	if err != nil {
		t.Fatal(err)
	}
	if usage.Current <= 0 || usage.History <= 0 || usage.Current+usage.History+usage.Databases != usage.Total {
		t.Fatalf("usage: %+v", usage)
	}

	// Only the owner may wipe, and only when they confirm.
	if _, err := s.startOwnerWipe(r, aliceID, wipeHistoryRequest{Confirm: true}); err == nil {
		t.Fatal("someone else wiped the history")
	}
	if _, err := s.startOwnerWipe(r, r.owner, wipeHistoryRequest{}); err == nil {
		t.Fatal("wiped without confirm")
	}
	if _, err := s.startOwnerWipe(r, r.owner, wipeHistoryRequest{Before: "not a date", Confirm: true}); err == nil {
		t.Fatal("bad date accepted")
	}
	started, err := s.startOwnerWipe(r, r.owner, wipeHistoryRequest{Confirm: true})
	if err != nil || !started.Running {
		t.Fatalf("start: %+v %v", started, err)
	}
	deadline := time.Now().Add(20 * time.Second)
	var done ownerWipe
	for done = s.wipes.get(r.id); done.Running && time.Now().Before(deadline); done = s.wipes.get(r.id) {
		time.Sleep(50 * time.Millisecond)
	}
	if done.Running || done.Error != "" || done.CommitsAfter != 1 || done.CommitsBefore < 6 {
		t.Fatalf("wipe: %+v", done)
	}
	// Files stay; deleted files are gone for good.
	if w.read("notes/keep.md") != "keep\n" || w.read("notes/gone.md") != "last words\n" {
		t.Fatal("files changed by the wipe")
	}
	if list, _ = s.deletedFiles(ctx, r, r.id, ""); len(list.Files) != 0 {
		t.Fatalf("deleted after wipe: %+v", list.Files)
	}

	// The backup is named as an owner's and goes after ownerWipeBackupDays.
	backups := filepath.Join(filepath.Dir(s.resets.dir), "history-backups")
	entries, err := os.ReadDir(backups)
	if err != nil || len(entries) != 1 || !strings.Contains(entries[0].Name(), ownerWipeMark) {
		t.Fatalf("backups: %v %v", entries, err)
	}
	s.pruneOwnerWipeBackups()
	if entries, _ = os.ReadDir(backups); len(entries) != 1 {
		t.Fatal("a fresh backup was pruned")
	}
	old := time.Now().Add(-(ownerWipeBackupDays + 1) * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(backups, entries[0].Name()), old, old); err != nil {
		t.Fatal(err)
	}
	s.pruneOwnerWipeBackups()
	if entries, _ = os.ReadDir(backups); len(entries) != 0 {
		t.Fatalf("old backup kept: %v", entries)
	}
}
