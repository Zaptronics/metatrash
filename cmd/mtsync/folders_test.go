package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 0.108.0: a folder stays in the space when its last other file goes, so a
// folder deleted or renamed here is deleted in the space as a whole and does
// not come back with its AGENTS.md and .metatrash.json.
func TestSyncDeletesGoneFolders(t *testing.T) {
	server, _ := testSpace(t)
	h := newHarness(t, server, "writer", t.TempDir())
	h.sync()
	h.put("notes/plan.txt", "plan\n")
	h.put("notes/deep/idea.txt", "idea\n")
	h.put("keep/a.txt", "a\n")
	h.sync()
	h.sync() // the folder files the space added come down
	if h.remoteText("notes/AGENTS.md") == "" || h.remoteText("notes/deep/AGENTS.md") == "" {
		t.Fatal("folder files not added")
	}

	// A deleted folder, subfolder and all, goes in the space too.
	if err := os.RemoveAll(filepath.Join(h.dir, "notes")); err != nil {
		t.Fatal(err)
	}
	h.sync()
	h.sync()
	_, files := h.remote()
	for p := range files {
		if strings.HasPrefix(p, "notes/") {
			t.Fatalf("%s left in the space: %v", p, h.logs)
		}
	}
	if _, err := os.Stat(filepath.Join(h.dir, "notes")); !os.IsNotExist(err) {
		t.Fatal("deleted folder came back")
	}

	// A renamed folder moves its files, and the old folder goes.
	_, files = h.remote()
	id := files["keep/a.txt"].ID
	if err := os.Rename(filepath.Join(h.dir, "keep"), filepath.Join(h.dir, "kept")); err != nil {
		t.Fatal(err)
	}
	h.sync()
	h.sync()
	_, files = h.remote()
	if files["kept/a.txt"].ID != id {
		t.Fatalf("rename not a move: %v", files)
	}
	for p := range files {
		if strings.HasPrefix(p, "keep/") {
			t.Fatalf("%s left in the space: %v", p, h.logs)
		}
	}
	if _, err := os.Stat(filepath.Join(h.dir, "keep")); !os.IsNotExist(err) {
		t.Fatal("renamed folder came back")
	}
}
