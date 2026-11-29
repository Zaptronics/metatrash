package service

import (
	"context"
	"strings"
	"testing"
)

// 0.109.0: moving files or folders updates the paths folder settings name
// (templates, defaultTemplate, home, children, readOnly) in the same commit.
func TestMoveUpdatesSettingsPaths(t *testing.T) {
	_, owned, do := folderFilesHarness(t)
	agent := context.Background()
	person := context.WithValue(agent, personWriteKey{}, true)
	text := func(s string) *string { return &s }
	config := func(p string) folderConfig {
		t.Helper()
		b, err := owned.blob(context.Background(), mustFiles(t, owned)[p].Blob)
		if err != nil {
			t.Fatal(err)
		}
		c, err := parseFolderConfig(string(b))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	do(agent, "write", Input{Path: "templates/meeting.md", Text: text("# Meeting\n")}, "")
	do(agent, "write", Input{Path: "templates/decision.md", Text: text("# Decision\n")}, "")
	do(agent, "write", Input{Path: "meetings/notes.md", Text: text("n\n")}, "")
	do(agent, "write", Input{Path: "meetings/local.md", Text: text("l\n")}, "")
	do(agent, "write", Input{Path: "meetings/old/a.md", Text: text("a\n")}, "")
	do(person, "write", Input{Path: "meetings/.metatrash.json", Text: text(`{"inherit":true,"templates":["/templates/meeting.md","../templates/decision.md","local.md"],"defaultTemplate":"/templates/meeting.md","home":"notes.md","children":{"old":"Old meetings"},"readOnly":{"notes.md":"agents","*.pdf":"agents"}}`)}, "")

	// The templates folder moves into another folder (Dave's case): both
	// entries follow, absolute stays absolute, relative stays relative.
	m := do(agent, "move", Input{From: "templates", To: "shared/templates"}, "").(Mutation)
	c := config("meetings/.metatrash.json")
	if strings.Join(c.Templates, " ") != "/shared/templates/meeting.md ../shared/templates/decision.md local.md" || *c.DefaultTemplate != "/shared/templates/meeting.md" {
		t.Fatalf("after the templates move: %v %v", c.Templates, *c.DefaultTemplate)
	}
	hist := do(agent, "history", Input{ID: mustFiles(t, owned)["meetings/.metatrash.json"].ID}, "").(HistoryResult)
	if hist.Entries[0].Revision != m.NewState {
		t.Fatalf("settings changed in another commit: %+v", hist.Entries[0])
	}

	// A file renamed in its folder: home and readOnly follow; patterns stay.
	do(person, "move", Input{From: "meetings/notes.md", To: "meetings/index.md"}, "")
	c = config("meetings/.metatrash.json")
	if *c.Home != "index.md" || c.ReadOnly["index.md"] != "agents" || c.ReadOnly["*.pdf"] != "agents" || c.ReadOnly["notes.md"] != "" {
		t.Fatalf("after the rename: %v %v", *c.Home, c.ReadOnly)
	}
	// A subfolder renamed: its children entry follows.
	do(agent, "move", Input{From: "meetings/old", To: "meetings/archive"}, "")
	if c = config("meetings/.metatrash.json"); c.Children["archive"] != "Old meetings" || c.Children["old"] != "" {
		t.Fatalf("children: %v", c.Children)
	}
	// A single template file moved elsewhere.
	do(agent, "move", Input{From: "shared/templates/meeting.md", To: "forms/meeting.md"}, "")
	if c = config("meetings/.metatrash.json"); c.Templates[0] != "/forms/meeting.md" || *c.DefaultTemplate != "/forms/meeting.md" {
		t.Fatalf("file move: %v %v", c.Templates, *c.DefaultTemplate)
	}

	// The folder with the settings moves: its relative entry to a file that
	// stayed behind is rewritten from the new place; its own files move with it.
	do(person, "move", Input{From: "meetings", To: "team/meetings"}, "")
	c = config("team/meetings/.metatrash.json")
	if strings.Join(c.Templates, " ") != "/forms/meeting.md ../../shared/templates/decision.md local.md" || *c.Home != "index.md" {
		t.Fatalf("after the folder move: %v %v", c.Templates, *c.Home)
	}
}

// An agent's move leaves a templates entry locked against agents as it was.
func TestMoveKeepsLockedSettingsPaths(t *testing.T) {
	_, owned, do := folderFilesHarness(t)
	agent := context.Background()
	person := context.WithValue(agent, personWriteKey{}, true)
	text := func(s string) *string { return &s }
	do(agent, "write", Input{Path: "t/m.md", Text: text("# M\n")}, "")
	do(person, "write", Input{Path: "w/.metatrash.json", Text: text(`{"inherit":true,"templates":["/t/m.md"],"locked":{"templates":"agents"}}`)}, "")
	do(agent, "move", Input{From: "t/m.md", To: "u/m.md"}, "")
	b, _ := owned.blob(context.Background(), mustFiles(t, owned)["w/.metatrash.json"].Blob)
	if !strings.Contains(string(b), `"/t/m.md"`) {
		t.Fatalf("locked entry changed by an agent: %s", b)
	}
	do(person, "move", Input{From: "u/m.md", To: "v/m.md"}, "")
	b, _ = owned.blob(context.Background(), mustFiles(t, owned)["w/.metatrash.json"].Blob)
	if !strings.Contains(string(b), `"/t/m.md"`) {
		t.Fatalf("an entry that no longer named the moved file changed: %s", b)
	}
}

func TestRelativePath(t *testing.T) {
	for _, tc := range [][3]string{
		{"", "a/b.md", "a/b.md"},
		{"a/", "a/b.md", "b.md"},
		{"a/", "c/b.md", "../c/b.md"},
		{"team/meetings/", "shared/t/d.md", "../../shared/t/d.md"},
		{"a/b/", "a/c.md", "../c.md"},
	} {
		if got := relativePath(tc[0], tc[1]); got != tc[2] {
			t.Errorf("%q %q: %s", tc[0], tc[1], got)
		}
	}
}
