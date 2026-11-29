package service

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"metatrash.com/metatrash"
)

// 0.107.0 (small bugs item 7): DELETE .../folder removes a whole folder in one
// commit, its own AGENTS.md and .metatrash.json and subfolders included.
func TestDeleteFolder(t *testing.T) {
	s := openPublicTestService(t)
	h, err := s.Handler(metatrash.ToolSchema, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, url string, body any) (int, map[string]any) {
		t.Helper()
		var payload []byte
		if body != nil {
			payload, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, url, bytes.NewReader(payload))
		r.RemoteAddr = "127.0.0.1:1"
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	state := func() string {
		_, out := call("GET", "/api/v1/spaces/public/files?limit=1", nil)
		return out["state"].(string)
	}
	paths := func(prefix string) []string {
		_, out := call("GET", "/api/v1/spaces/public/files?limit=1000&prefix="+prefix, nil)
		var got []string
		for _, f := range out["files"].([]any) {
			got = append(got, f.(map[string]any)["path"].(string))
		}
		return got
	}
	write := func(path, text string) string {
		t.Helper()
		code, out := call("PUT", "/api/v1/spaces/public/file?path="+path, map[string]any{"text": text, "ifInState": state()})
		if code != 200 && code != 201 {
			t.Fatalf("write %s: %d %v", path, code, out)
		}
		return out["newState"].(string)
	}
	write("Top/A/note.md", "# a\n")
	write("Top/A/Deep/other.md", "# b\n")
	write("Top/B/keep.md", "# keep\n")
	// An empty folder: only its own two files (as the website's New Folder makes it).
	write("Top/Empty/AGENTS.md", "# Agent instructions\n")
	if got := paths("Top/Empty/"); len(got) != 2 {
		t.Fatalf("empty folder holds %v", got)
	}

	// A file delete of an empty folder's name deletes the folder (0.108.0);
	// of a folder with files in it, it is refused.
	code, out := call("DELETE", "/api/v1/spaces/public/file?path=Top/Empty", map[string]any{"ifInState": state()})
	if folder, _ := out["folder"].(map[string]any); code != 200 || folder["path"] != "Top/Empty/" || folder["files"] != float64(2) || out["file"].(map[string]any)["path"] != "Top/Empty/.metatrash.json" {
		t.Fatalf("file delete of an empty folder: %d %v", code, out)
	}
	if got := paths("Top/Empty/"); len(got) != 0 {
		t.Fatalf("left behind: %v", got)
	}
	if code, out = call("DELETE", "/api/v1/spaces/public/file?path=Top/A", map[string]any{"ifInState": state()}); code != 409 || out["error"].(map[string]any)["code"] != "folder_not_empty" {
		t.Fatalf("file delete of a full folder: %d %v", code, out)
	}
	write("Top/Empty/AGENTS.md", "# Agent instructions\n")
	code, out = call("DELETE", "/api/v1/spaces/public/folder?path=Top/Empty", map[string]any{"ifInState": state(), "strict": false})
	if code != 200 || out["deleted"] != float64(2) || out["folder"] != "Top/Empty/" {
		t.Fatalf("delete empty folder: %d %v", code, out)
	}

	// A folder with notes and a subfolder goes in one commit.
	before := state()
	code, out = call("DELETE", "/api/v1/spaces/public/folder?path=Top/A", map[string]any{"ifInState": before, "strict": false})
	if code != 200 || out["oldState"] != before || out["deleted"].(float64) < 6 {
		t.Fatalf("delete folder: %d %v", code, out)
	}
	if got := paths("Top/A/"); len(got) != 0 {
		t.Fatalf("left behind: %v", got)
	}
	if got := paths("Top/B/"); len(got) != 3 {
		t.Fatalf("Top/B/ changed: %v", got)
	}

	// An older state is fine when nothing in the folder changed, refused when a file was added.
	write("Top/C/one.md", "# one\n")
	stale := state()
	write("Top/C/two.md", "# two\n")
	if code, out = call("DELETE", "/api/v1/spaces/public/folder?path=Top/C", map[string]any{"ifInState": stale, "strict": false}); code != 409 || out["error"].(map[string]any)["code"] != "state_mismatch" {
		t.Fatalf("added file: %d %v", code, out)
	}
	cState := state()
	write("Top/elsewhere.md", "# x\n")
	if code, out = call("DELETE", "/api/v1/spaces/public/folder?path=Top/C", map[string]any{"ifInState": cState, "strict": false}); code != 200 || out["rebased"] != true {
		t.Fatalf("rebased delete: %d %v", code, out)
	}
	// strict (the REST default) refuses any change since.
	write("Top/D/one.md", "# one\n")
	dState := state()
	write("Top/elsewhere2.md", "# y\n")
	if code, _ = call("DELETE", "/api/v1/spaces/public/folder?path=Top/D", map[string]any{"ifInState": dState}); code != 409 {
		t.Fatalf("strict: %d", code)
	}

	// A locked file keeps the whole folder.
	write("Top/B/.metatrash.json", `{"inherit": true, "readOnly": {"keep.md": "everyone"}}`)
	if code, out = call("DELETE", "/api/v1/spaces/public/folder?path=Top/B", map[string]any{"ifInState": state(), "strict": false}); code != 403 {
		t.Fatalf("locked file: %d %v", code, out)
	}
	if got := paths("Top/B/"); len(got) != 3 {
		t.Fatalf("Top/B/ changed: %v", got)
	}

	// Missing, the root, bad paths and the method.
	for _, c := range []struct {
		target string
		want   int
	}{
		{"folder?path=Top/Nope", 404},
		{"folder?path=", 400},
		{"folder", 400},
		{"folder?path=Top/D/", 400},
		{"folder?path=../x", 400},
	} {
		if code, out := call("DELETE", "/api/v1/spaces/public/"+c.target, map[string]any{"ifInState": state(), "strict": false}); code != c.want {
			t.Errorf("%s: %d %v", c.target, code, out)
		}
	}
	if code, _ := call("GET", "/api/v1/spaces/public/folder?path=Top/D", nil); code != 405 {
		t.Fatalf("GET: %d", code)
	}
	if siteResources["folder"] != "DELETE" {
		t.Fatalf("site API lacks folder: %q", siteResources["folder"])
	}
	// Deleting the last subfolder leaves its parent, with its own files (0.108.0).
	write("Top/E/Only/one.md", "# one\n")
	if code, out = call("DELETE", "/api/v1/spaces/public/folder?path=Top/E/Only", map[string]any{"ifInState": state(), "strict": false}); code != 200 {
		t.Fatalf("nested: %d %v", code, out)
	}
	if got := paths("Top/E/"); len(got) != 2 {
		t.Fatalf("parent: %v", got)
	}
}
