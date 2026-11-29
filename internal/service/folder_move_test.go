package service

import (
	"context"
	"testing"
)

// 0.108.0: a folder moves as a whole through move, and deleteLock stops
// deletes in a folder for everyone until a person turns it off.
func TestFolderMoveAndDeleteLock(t *testing.T) {
	_, owned, do := folderFilesHarness(t)
	agent := context.Background()
	person := context.WithValue(agent, personWriteKey{}, true)
	text := func(s string) *string { return &s }

	// A folder move keeps IDs and history, adds the new parent's folder
	// files and leaves the old parent in place.
	do(agent, "write", Input{Path: "a/x.md", Text: text("x\n")}, "")
	do(agent, "write", Input{Path: "a/sub/y.md", Text: text("y\n")}, "")
	id := mustFiles(t, owned)["a/sub/y.md"].ID
	m := do(agent, "move", Input{From: "a", To: "b/c"}, "").(Mutation)
	if m.Folder == nil || m.Folder.Path != "b/c/" || m.Folder.From != "a/" || m.Folder.Files != 6 || m.File.Path != "b/c/.metatrash.json" {
		t.Fatalf("folder move: %+v %+v", m, m.Folder)
	}
	if got := paths(t, owned); got != ".metatrash.json AGENTS.md b/.metatrash.json b/AGENTS.md b/c/.metatrash.json b/c/AGENTS.md b/c/sub/.metatrash.json b/c/sub/AGENTS.md b/c/sub/y.md b/c/x.md" {
		t.Fatalf("after folder move: %s", got)
	}
	if mustFiles(t, owned)["b/c/sub/y.md"].ID != id {
		t.Fatal("ID not kept")
	}
	hist := do(agent, "history", Input{ID: id}, "").(HistoryResult)
	if len(hist.Entries) != 2 || hist.Entries[0].Operation != "move" {
		t.Fatalf("history: %+v", hist.Entries)
	}
	do(agent, "move", Input{From: "b", To: "b/c/d"}, "invalid_request")
	do(agent, "write", Input{Path: "e/z.md", Text: text("z\n")}, "")
	do(agent, "move", Input{From: "e", To: "b/c"}, "destination_exists")
	do(agent, "move", Input{From: "e", To: "b/c/x.md"}, "destination_exists")
	do(agent, "move", Input{From: "e", To: "b/c/x.md/f"}, "invalid_request")

	// An agent can't move a folder out from under its parent's locks; a
	// person can.
	do(person, "write", Input{Path: "p/.metatrash.json", Text: text(`{"inherit":true,"purpose":"P","locked":{"purpose":"agents"}}`)}, "")
	do(agent, "write", Input{Path: "p/q/n.md", Text: text("n\n")}, "")
	do(agent, "move", Input{From: "p/q", To: "r"}, "locked_setting")
	do(agent, "move", Input{From: "p/q", To: "p/q2"}, "")
	do(person, "move", Input{From: "p/q2", To: "r"}, "")

	// deleteLock: only a person sets or lifts it; checked values.
	do(agent, "write", Input{Path: "keep/.metatrash.json", Text: text(`{"inherit":true,"deleteLock":"all"}`)}, "locked_setting")
	do(person, "write", Input{Path: "keep/.metatrash.json", Text: text(`{"inherit":true,"deleteLock":"some"}`)}, "invalid_request")
	do(person, "write", Input{Path: "keep/.metatrash.json", Text: text(`{"inherit":true,"deleteLock":"all"}`)}, "")
	do(agent, "write", Input{Path: "keep/.metatrash.json", Text: text(`{"inherit":true,"deleteLock":"all","purpose":"Kept"}`)}, "")
	do(agent, "write", Input{Path: "keep/.metatrash.json", Text: text(`{"inherit":true,"purpose":"Kept"}`)}, "locked_setting")
	do(agent, "write", Input{Path: "keep/a.md", Text: text("a\n")}, "")
	do(agent, "write", Input{Path: "keep/in/b.md", Text: text("b\n")}, "")
	// "all": no file at any depth, no subfolder, not the folder, not a
	// folder around it; not for people either. Writes and moves inside go on.
	do(agent, "delete", Input{Path: "keep/a.md"}, "delete_locked")
	do(person, "delete", Input{Path: "keep/in/b.md"}, "delete_locked")
	do(person, "deleteFolder", Input{Path: "keep/in"}, "delete_locked")
	do(person, "deleteFolder", Input{Path: "keep"}, "delete_locked")
	do(agent, "write", Input{Path: "keep/a.md", Text: text("a2\n")}, "")
	do(agent, "move", Input{From: "keep/a.md", To: "keep/in/a.md"}, "")
	// An agent can't move a folder out of it to delete it there.
	do(agent, "move", Input{From: "keep/in", To: "out"}, "delete_locked")

	// "folder": its files and subfolders go, the folder doesn't, nor does
	// a folder holding it.
	do(person, "write", Input{Path: "top/box/.metatrash.json", Text: text(`{"inherit":true,"deleteLock":"folder"}`)}, "")
	do(agent, "write", Input{Path: "top/box/a.md", Text: text("a\n")}, "")
	do(agent, "write", Input{Path: "top/box/in/b.md", Text: text("b\n")}, "")
	do(agent, "delete", Input{Path: "top/box/a.md"}, "")
	do(person, "deleteFolder", Input{Path: "top/box/in"}, "")
	do(person, "deleteFolder", Input{Path: "top/box"}, "delete_locked")
	do(person, "deleteFolder", Input{Path: "top"}, "delete_locked")
	do(agent, "delete", Input{Path: "top/box"}, "delete_locked")

	// A person turns it off, and the folder goes.
	do(person, "write", Input{Path: "top/box/.metatrash.json", Text: text(`{"inherit":true}`)}, "")
	do(person, "deleteFolder", Input{Path: "top"}, "")
	do(person, "write", Input{Path: "keep/.metatrash.json", Text: text(`{"inherit":true}`)}, "")
	do(agent, "delete", Input{Path: "keep/in/b.md"}, "")
	if _, ok := mustFiles(t, owned)["top/AGENTS.md"]; ok {
		t.Fatal("top/ not deleted")
	}
}
