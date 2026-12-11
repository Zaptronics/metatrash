package service

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"metatrash.com/metatrash"
)

// Both settings file names and both assets folder names (0.124.0).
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

// legacyConfigs puts every folder's settings file back under the old name
// .metatrash.json, as a space last opened by Core 0.122.0 or older has them,
// and gives the extra folder a second file of the old name beside its .mt.json.
func legacyConfigs(t *testing.T, r *repository, extra string) {
	t.Helper()
	ctx := context.Background()
	head, files, err := r.snapshot(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	var changes []commitChange
	for p, f := range files {
		if path.Base(p) != folderConfigNewName || configFolder(p) == extra {
			continue
		}
		dest := configFolder(p) + folderConfigLegacyName
		delete(files, p)
		f.Path = dest
		files[dest] = f
		changes = append(changes, commitChange{f.ID, "move", dest})
	}
	texts := map[string]string{}
	if extra != "" {
		p := extra + folderConfigLegacyName
		texts[p] = "{\"inherit\": true, \"purpose\": \"stale\"}\n"
		files[p] = record{File: File{ID: "0123456789abcdef0123456789abcdef", Path: p, Bytes: int64(len(texts[p]))}}
		changes = append(changes, commitChange{"0123456789abcdef0123456789abcdef", "create", p})
	}
	if _, err := r.commitFiles(ctx, head, files, texts, nil, changes, "back to .metatrash.json"); err != nil {
		t.Fatal(err)
	}
}

// A space from before the rename has its settings files renamed to .mt.json
// when it opens (0.133.0), keeping each file's ID, locks and history; both
// names keep reaching the one file afterwards.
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
	spacePath := filepath.Join(dir, "acme.git")
	r, err := provision(ctx, spacePath, s.config.Defaults.Storage, []byte("# Agents\n"), "Acme", true)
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

	// A new space and a new folder start with .mt.json.
	do(person, "write", Input{Path: "notes/locked.md", Text: text("# Locked\n")}, "")
	do(person, "write", Input{Path: "notes/.mt.json", Text: text(`{"inherit": true, "readOnly": {"locked.md": "agents"}}` + "\n")}, "")
	do(person, "write", Input{Path: "other/a.md", Text: text("# A\n")}, "")
	before := mustFiles(t, r)
	for _, p := range []string{".mt.json", "notes/.mt.json", "other/.mt.json"} {
		if _, ok := before[p]; !ok {
			t.Fatalf("%s missing", p)
		}
	}

	// The same space as Core 0.122.0 left it, other/ with both names.
	legacyConfigs(t, r, "other/")
	files := mustFiles(t, r)
	if _, ok := files["notes/.metatrash.json"]; !ok {
		t.Fatal("legacy setup failed")
	}
	// While it still has the old names, they are read (0.124.0 behaviour).
	if read := do(person, "read", Input{Path: "notes/.mt.json"}, "").(ReadResult); read.File.Path != "notes/.metatrash.json" {
		t.Fatalf("read by the new name: %+v", read.File.File)
	}
	do(ctx, "write", Input{Path: "notes/locked.md", Text: text("# Changed\n")}, "read_only_file")

	// Opening it renames them all, once.
	if r, err = provision(ctx, spacePath, s.config.Defaults.Storage, nil, "Acme", true); err != nil {
		t.Fatal(err)
	}
	files = mustFiles(t, r)
	for p, f := range files {
		if path.Base(p) == folderConfigLegacyName {
			t.Fatalf("%s still there", p)
		}
		if old, ok := before[p]; ok && isFolderConfig(p) && old.ID != f.ID {
			t.Fatalf("%s changed ID", p)
		}
	}
	if read := do(person, "read", Input{Path: "other/.mt.json"}, "").(ReadResult); read.File.Text != folderConfigInherit {
		t.Fatalf("other/.mt.json lost to the stale copy: %q", read.File.Text)
	}
	if n, err := r.renameFolderConfigs(ctx); err != nil || n != 0 {
		t.Fatalf("second rename: %d, %v", n, err)
	}
	log, err := gitLog(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log, "rename every folder's .metatrash.json to .mt.json") {
		t.Fatalf("no rename commit: %s", log)
	}

	// Either name reads the folder's file, and its lock holds for agents.
	read := do(person, "read", Input{Path: "notes/.metatrash.json"}, "").(ReadResult)
	if read.File.Path != "notes/.mt.json" || len(read.Effective) == 0 {
		t.Fatalf("read by the old name: %+v", read.File.File)
	}
	do(ctx, "write", Input{Path: "notes/locked.md", Text: text("# Changed\n")}, "read_only_file")
	// Writing the old name changes the new file; no second file appears.
	do(person, "write", Input{Path: "notes/.metatrash.json", Text: text(`{"inherit": true}` + "\n")}, "")
	if _, ok := mustFiles(t, r)["notes/.metatrash.json"]; ok {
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
}
