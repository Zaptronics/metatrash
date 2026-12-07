package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"metatrash.com/metatrash"
)

// Both settings file names and both assets folder names (0.123.0).
func TestFolderConfigNames(t *testing.T) {
	for p, want := range map[string]bool{".mt.json": true, "a/.mt.json": true, ".metatrash.json": true, "a/b/.metatrash.json": true, "a/mt.json": false, ".mt.json/x": false, "a/.mt.jsonx": false} {
		if isFolderConfig(p) != want {
			t.Errorf("isFolderConfig(%s) = %v", p, !want)
		}
	}
	for p, want := range map[string]string{".mt.json": "", "a/.mt.json": "a/", "a/b/.metatrash.json": "a/b/"} {
		if got := configFolder(p); got != want {
			t.Errorf("configFolder(%s) = %q", p, got)
		}
	}
	files := map[string]record{"a/.metatrash.json": {}, "b/.mt.json": {}, "c/.mt.json": {}, "c/.metatrash.json": {}}
	for in, want := range map[string]string{
		"a/.mt.json": "a/.metatrash.json", "a/.metatrash.json": "a/.metatrash.json",
		"b/.metatrash.json": "b/.mt.json", "c/.metatrash.json": "c/.mt.json",
		"d/.mt.json": "d/" + folderConfigName, "d/x.md": "d/x.md",
	} {
		if got := configAlias(files, in); got != want {
			t.Errorf("configAlias(%s) = %s, want %s", in, got, want)
		}
	}
	for p, want := range map[string]bool{".mt.json": false, "a/.mt.json": false, ".mt.assets/a.png": true, "a/.mt.assets/b.png": true, "a/.mt.json/b": true} {
		if hasDotName(p) != want {
			t.Errorf("hasDotName(%s) = %v", p, !want)
		}
	}
	for p, want := range map[string]bool{"assets/a.pdf": true, "n/assets/a.pdf": true, ".mt.assets/a.pdf": true, "n/.mt.assets/x/a.png": true, "assets": false, "n/my-assets/a.pdf": false, "n/.mt.assets": false} {
		if inAssetsFolder(p) != want {
			t.Errorf("inAssetsFolder(%s) = %v", p, !want)
		}
	}
}

// A space whose settings files are already .mt.json (renamed by the next
// release, then rolled back to this one) keeps working: both names reach the
// one file, its locks hold, and it stays protected.
func TestRenamedFolderConfigs(t *testing.T) {
	dir := t.TempDir()
	b, err := os.ReadFile("../../config/spaces.example.json")
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "spaces.json")
	if err = os.WriteFile(configPath, b, 0600); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "keys.json")
	if err = os.WriteFile(keyPath, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), configPath, keyPath, filepath.Join(dir, "data"), metatrash.SpaceAGENTS)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	r, err := provision(ctx, filepath.Join(dir, "acme.git"), s.config.Defaults.Storage, []byte("# Agents\n"), "Acme", true)
	if err != nil {
		t.Fatal(err)
	}
	person := context.WithValue(ctx, personWriteKey{}, true)
	do := func(c context.Context, op string, in Input, code string) any {
		t.Helper()
		head, err := r.head(ctx)
		if err != nil {
			t.Fatal(err)
		}
		in.IfInState = head
		value, err := s.dispatchRepository(c, r, "test", op, in)
		if code == "" && err != nil {
			t.Fatalf("%s %s%s: %v", op, in.Path, in.From, err)
		}
		if code != "" {
			if p, ok := err.(*Error); !ok || p.Code != code {
				t.Fatalf("%s %s%s: got %v, want %s", op, in.Path, in.From, err, code)
			}
		}
		return value
	}
	text := func(s string) *string { return &s }

	do(person, "write", Input{Path: "notes/locked.md", Text: text("# Locked\n")}, "")
	do(person, "write", Input{Path: "notes/.metatrash.json", Text: text(`{"inherit": true, "readOnly": {"locked.md": "agents"}}` + "\n")}, "")
	n, err := r.renameFolderConfigs(ctx)
	if err != nil || n != 2 {
		t.Fatalf("rename: %d, %v", n, err)
	}
	files := mustFiles(t, r)
	for _, p := range []string{".metatrash.json", "notes/.metatrash.json"} {
		if _, ok := files[p]; ok {
			t.Fatalf("%s still there", p)
		}
	}
	for _, p := range []string{".mt.json", "notes/.mt.json"} {
		if f, ok := files[p]; !ok || f.ID == "" {
			t.Fatalf("%s missing", p)
		}
	}
	if n, err := r.renameFolderConfigs(ctx); err != nil || n != 0 {
		t.Fatalf("second rename: %d, %v", n, err)
	}

	// Either name reads the folder's file.
	read := do(person, "read", Input{Path: "notes/.metatrash.json"}, "").(ReadResult)
	if read.File.Path != "notes/.mt.json" || len(read.Effective) == 0 {
		t.Fatalf("read by the old name: %+v", read.File.File)
	}
	// Its lock holds for agents.
	do(ctx, "write", Input{Path: "notes/locked.md", Text: text("# Changed\n")}, "read_only_file")
	// Writing the old name changes the new file; no second file appears.
	do(person, "write", Input{Path: "notes/.metatrash.json", Text: text(`{"inherit": true}` + "\n")}, "")
	files = mustFiles(t, r)
	if _, ok := files["notes/.metatrash.json"]; ok {
		t.Fatal("a second settings file appeared")
	}
	do(ctx, "write", Input{Path: "notes/locked.md", Text: text("# Changed\n")}, "")
	do(person, "edit", Input{Path: "notes/.metatrash.json", Edits: []Edit{{OldText: `{"inherit": true}`, NewText: `{"inherit": true, "purpose": "Notes"}`}}}, "")
	if read := do(person, "read", Input{Path: "notes/.mt.json"}, "").(ReadResult); read.File.Text != `{"inherit": true, "purpose": "Notes"}`+"\n" {
		t.Fatalf("edit by the old name: %q", read.File.Text)
	}
	// Still kept and never moved, under either name.
	do(person, "delete", Input{Path: "notes/.mt.json"}, "protected_file")
	do(person, "delete", Input{Path: "notes/.metatrash.json"}, "protected_file")
	do(person, "move", Input{From: "notes/.mt.json", To: "notes/x.json"}, "protected_file")
	// A new folder still gets the old name in this release.
	do(person, "write", Input{Path: "other/a.md", Text: text("# A\n")}, "")
	files = mustFiles(t, r)
	if _, ok := files["other/"+folderConfigName]; !ok {
		t.Fatalf("new folder has no %s", folderConfigName)
	}
}
